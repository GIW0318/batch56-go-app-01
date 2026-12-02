package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidPartition  = errors.New("invalid partition")
	ErrAlreadyBound      = errors.New("partition is already bound to another calendar")
	ErrPartitionNotFound = errors.New("partition not found")
	ErrInvalidEvent      = errors.New("invalid calendar event")
	ErrEventExists       = errors.New("calendar event already exists")
	ErrEventNotFound     = errors.New("calendar event not found")
	ErrInvalidSnapshot   = errors.New("invalid external snapshot")
)

// Ownership sources and query vocabulary.
const (
	sourceMirrored = "mirrored"
	sourceLocal    = "local"

	partitionStateSynced = "synced"

	reasonMirrored          = "mirrored"
	reasonLocalOnly         = "local_only"
	reasonExternallyDeleted = "externally_deleted"
)

// Classification of one external-event application.
const (
	upsertCreated = iota
	upsertUpdated
	upsertSkipped
)

// Event is one event stored in a mirror partition.
type Event struct {
	LocalID    string
	ExternalID string
	Revision   int64
	Source     string
	Title      string
	StartUnix  int64
	EndUnix    int64
	Notes      string
	Color      string
	Reminder   int
	Deleted    bool
}

// ExternalEvent is one event pulled from the external calendar.
type ExternalEvent struct {
	ExternalID string
	Revision   int64
	Title      string
	StartUnix  int64
	EndUnix    int64
	Notes      string
}

// LocalEvent is one locally created event.
type LocalEvent struct {
	LocalID    string
	ExternalID string
	Title      string
	StartUnix  int64
	EndUnix    int64
	Notes      string
	Color      string
	Reminder   int
}

// SyncState summarizes one mirror partition.
type SyncState struct {
	PartitionID      string
	ExternalCalendar string
	State            string
	Mirrored         int
	LocalOnly        int
	Tombstones       int
}

// ImportReport summarizes one snapshot import.
type ImportReport struct {
	Created int
	Updated int
	Skipped int
	Total   int
}

// ApplyReport summarizes one delta application.
type ApplyReport struct {
	Created    int
	Updated    int
	Tombstoned int
	Skipped    int
}

// OwnershipReport explains which side owns one event.
type OwnershipReport struct {
	LocalID    string
	Source     string
	ExternalID string
	Revision   int64
	Deleted    bool
	Reason     string
}

// RebuildReport summarizes one mirror rebuild.
type RebuildReport struct {
	Mirrored  int
	LocalKept int
	Removed   int
}

type partitionRecord struct {
	id         string
	external   string
	state      string
	events     map[string]Event
	mirrorByID map[string]string
	nextSeq    int64
}

// CalendarMirrorPartitionSync owns mirror partitions and their events.
type CalendarMirrorPartitionSync struct {
	mu         sync.RWMutex
	partitions map[string]*partitionRecord
}

// NewCalendarMirrorPartitionSync builds an empty sync service.
func NewCalendarMirrorPartitionSync() *CalendarMirrorPartitionSync {
	return &CalendarMirrorPartitionSync{partitions: make(map[string]*partitionRecord)}
}

func (s *CalendarMirrorPartitionSync) partitionLocked(partitionID string) (*partitionRecord, error) {
	rec, ok := s.partitions[partitionID]
	if !ok {
		return nil, ErrPartitionNotFound
	}
	return rec, nil
}

// validateExternalBatch checks the per-event identity/time invariants used by
// import and delta paths. The whole batch is validated before any write so a
// caller can replay the batch unchanged.
func validateExternalBatch(events []ExternalEvent) error {
	for _, event := range events {
		if event.ExternalID == "" || event.EndUnix < event.StartUnix {
			return ErrInvalidEvent
		}
	}
	return nil
}

// validateSnapshot performs the full pre-rebuild validation. It never mutates
// the partition; a failure leaves the previous partition untouched.
func validateSnapshot(snapshot []ExternalEvent) error {
	for _, event := range snapshot {
		if event.ExternalID == "" || event.EndUnix < event.StartUnix {
			return ErrInvalidSnapshot
		}
	}
	return nil
}

// normalizeSnapshot collapses a full snapshot to one entry per external id,
// keeping the highest revision when an id appears more than once.
func normalizeSnapshot(snapshot []ExternalEvent) []ExternalEvent {
	order := make([]string, 0, len(snapshot))
	byID := make(map[string]ExternalEvent, len(snapshot))
	for _, event := range snapshot {
		existing, seen := byID[event.ExternalID]
		if !seen {
			byID[event.ExternalID] = event
			order = append(order, event.ExternalID)
			continue
		}
		if event.Revision > existing.Revision {
			byID[event.ExternalID] = event
		}
	}
	normalized := make([]ExternalEvent, 0, len(order))
	for _, externalID := range order {
		normalized = append(normalized, byID[externalID])
	}
	return normalized
}

// sortedEventCopy returns a value copy of the partition events ordered by the
// stable local identifier. Event contains only scalar fields, so copying the
// slice elements fully decouples callers from stored state.
func sortedEventCopy(events map[string]Event) []Event {
	out := make([]Event, 0, len(events))
	for _, event := range events {
		out = append(out, event)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].LocalID < out[j].LocalID
	})
	return out
}

// allocLocalID mints a stable local card id that does not collide with any id
// already present in the target event map.
func (r *partitionRecord) allocLocalID(storage map[string]Event) string {
	for {
		r.nextSeq++
		localID := fmt.Sprintf("mirror-%d", r.nextSeq)
		if _, exists := storage[localID]; !exists {
			return localID
		}
	}
}

// claimExternal applies one external event under the identity rule
// (ExternalID, Revision): the same revision is idempotent, only a larger
// revision overwrites the four external-owned whitelisted fields, and a
// smaller revision is discarded. It never creates a second card for an
// identity that is already owned by a local-only event. The caller holds the
// service write lock.
func (r *partitionRecord) claimExternal(event ExternalEvent) int {
	if localID, ok := r.mirrorByID[event.ExternalID]; ok {
		current := r.events[localID]
		if event.Revision <= current.Revision {
			return upsertSkipped
		}
		current.Title = event.Title
		current.StartUnix = event.StartUnix
		current.EndUnix = event.EndUnix
		current.Notes = event.Notes
		current.Revision = event.Revision
		r.events[localID] = current
		return upsertUpdated
	}

	// No active mirror for this external identity. A local-only event that
	// was hand-built against the id or converted from a mirror now owns the
	// identity: external sync must neither overwrite it nor mint a duplicate
	// card.
	for _, existing := range r.events {
		if existing.Source == sourceLocal && existing.ExternalID == event.ExternalID {
			return upsertSkipped
		}
	}

	// A tombstone may still carry the last mirror revision for the id. Keep
	// the identity on that single record instead of duplicating it; a newer
	// revision revives the same card.
	for localID, existing := range r.events {
		if existing.Source == sourceMirrored && existing.ExternalID == event.ExternalID {
			if event.Revision <= existing.Revision {
				return upsertSkipped
			}
			current := existing
			current.Title = event.Title
			current.StartUnix = event.StartUnix
			current.EndUnix = event.EndUnix
			current.Notes = event.Notes
			current.Revision = event.Revision
			current.Deleted = false
			r.events[localID] = current
			r.mirrorByID[event.ExternalID] = localID
			return upsertUpdated
		}
	}

	localID := r.allocLocalID(r.events)
	r.events[localID] = Event{
		LocalID:    localID,
		ExternalID: event.ExternalID,
		Revision:   event.Revision,
		Source:     sourceMirrored,
		Title:      event.Title,
		StartUnix:  event.StartUnix,
		EndUnix:    event.EndUnix,
		Notes:      event.Notes,
	}
	r.mirrorByID[event.ExternalID] = localID
	return upsertCreated
}

// BindCalendar binds one partition to an external calendar.
func (s *CalendarMirrorPartitionSync) BindCalendar(partitionID, externalCalendarID string) error {
	if partitionID == "" || externalCalendarID == "" {
		return ErrInvalidPartition
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, exists := s.partitions[partitionID]
	if !exists {
		s.partitions[partitionID] = &partitionRecord{
			id:         partitionID,
			external:   externalCalendarID,
			state:      partitionStateSynced,
			events:     make(map[string]Event),
			mirrorByID: make(map[string]string),
		}
		return nil
	}
	if rec.external == externalCalendarID {
		return nil
	}
	return ErrAlreadyBound
}

// AddLocalEvent creates one local-only event inside a partition.
func (s *CalendarMirrorPartitionSync) AddLocalEvent(partitionID string, event LocalEvent) (Event, error) {
	if partitionID == "" {
		return Event{}, ErrInvalidPartition
	}
	if event.LocalID == "" {
		return Event{}, ErrInvalidEvent
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.partitionLocked(partitionID)
	if err != nil {
		return Event{}, err
	}
	if _, exists := rec.events[event.LocalID]; exists {
		return Event{}, ErrEventExists
	}
	stored := Event{
		LocalID:    event.LocalID,
		ExternalID: event.ExternalID,
		Source:     sourceLocal,
		Title:      event.Title,
		StartUnix:  event.StartUnix,
		EndUnix:    event.EndUnix,
		Notes:      event.Notes,
		Color:      event.Color,
		Reminder:   event.Reminder,
	}
	rec.events[event.LocalID] = stored
	return stored, nil
}

// SetLocalFields stores the locally owned display fields of one event.
func (s *CalendarMirrorPartitionSync) SetLocalFields(partitionID, localID, color string, reminder int) error {
	if partitionID == "" {
		return ErrInvalidPartition
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.partitionLocked(partitionID)
	if err != nil {
		return err
	}
	event, exists := rec.events[localID]
	if !exists {
		return ErrEventNotFound
	}
	event.Color = color
	event.Reminder = reminder
	rec.events[localID] = event
	return nil
}

// ImportSnapshot imports one full external snapshot without touching local-only events.
func (s *CalendarMirrorPartitionSync) ImportSnapshot(partitionID string, events []ExternalEvent) (ImportReport, error) {
	if partitionID == "" {
		return ImportReport{}, ErrInvalidPartition
	}
	if err := validateExternalBatch(events); err != nil {
		return ImportReport{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.partitionLocked(partitionID)
	if err != nil {
		return ImportReport{}, err
	}
	report := ImportReport{}
	for _, event := range events {
		switch rec.claimExternal(event) {
		case upsertCreated:
			report.Created++
		case upsertUpdated:
			report.Updated++
		default:
			report.Skipped++
		}
	}
	report.Total = report.Created + report.Updated + report.Skipped
	return report, nil
}

// ApplyDelta applies incremental external changes.
func (s *CalendarMirrorPartitionSync) ApplyDelta(partitionID string, deltas []ExternalEvent) (ApplyReport, error) {
	if partitionID == "" {
		return ApplyReport{}, ErrInvalidPartition
	}
	if err := validateExternalBatch(deltas); err != nil {
		return ApplyReport{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.partitionLocked(partitionID)
	if err != nil {
		return ApplyReport{}, err
	}
	report := ApplyReport{}
	for _, delta := range deltas {
		switch rec.claimExternal(delta) {
		case upsertCreated:
			report.Created++
		case upsertUpdated:
			report.Updated++
		default:
			report.Skipped++
		}
	}
	return report, nil
}

// DeleteMirrored turns one active mirrored event into a tombstone. The
// operation is idempotent: repeated deletes, unknown external ids and
// identities owned by local-only events are no-ops that return nil.
func (s *CalendarMirrorPartitionSync) DeleteMirrored(partitionID, externalID string) error {
	if partitionID == "" {
		return ErrInvalidPartition
	}
	if externalID == "" {
		return ErrInvalidEvent
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.partitionLocked(partitionID)
	if err != nil {
		return err
	}
	localID, ok := rec.mirrorByID[externalID]
	if !ok {
		return nil
	}
	event := rec.events[localID]
	event.Deleted = true
	rec.events[localID] = event
	delete(rec.mirrorByID, externalID)
	return nil
}

// ConvertToLocal makes one mirrored event local-only. The stable local id and
// local display fields are kept; the external identity is detached from the
// mirror index so later syncs and deletes cannot touch the record.
func (s *CalendarMirrorPartitionSync) ConvertToLocal(partitionID, localID string) error {
	if partitionID == "" {
		return ErrInvalidPartition
	}
	if localID == "" {
		return ErrEventNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.partitionLocked(partitionID)
	if err != nil {
		return err
	}
	event, exists := rec.events[localID]
	if !exists {
		return ErrEventNotFound
	}
	if event.Source == sourceLocal {
		return nil
	}
	if event.Deleted {
		return ErrInvalidEvent
	}
	event.Source = sourceLocal
	rec.events[localID] = event
	if mappedID, ok := rec.mirrorByID[event.ExternalID]; ok && mappedID == localID {
		delete(rec.mirrorByID, event.ExternalID)
	}
	return nil
}

// ListLocalOnly lists the local-only events of a partition.
func (s *CalendarMirrorPartitionSync) ListLocalOnly(partitionID string) []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.partitions[partitionID]
	if !ok {
		return nil
	}
	localOnly := make(map[string]Event)
	for localID, event := range rec.events {
		if event.Source == sourceLocal {
			localOnly[localID] = event
		}
	}
	return sortedEventCopy(localOnly)
}

// ListEvents lists every event of a partition, tombstones included.
func (s *CalendarMirrorPartitionSync) ListEvents(partitionID string) []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.partitions[partitionID]
	if !ok {
		return nil
	}
	return sortedEventCopy(rec.events)
}

// RebuildMirror atomically replaces the mirrored set from a full snapshot.
// All local-only events are carried over untouched; mirror records absent
// from the snapshot are removed. The snapshot is fully validated first and
// the replacement is assembled in private maps before the single swap, so a
// failed validation or any concurrent reader never observes a half-built
// partition. Concurrent deltas serialize on the same lock and are applied
// either before or after the swap, never into the staging state.
func (s *CalendarMirrorPartitionSync) RebuildMirror(partitionID string, snapshot []ExternalEvent) (RebuildReport, error) {
	if partitionID == "" {
		return RebuildReport{}, ErrInvalidPartition
	}
	if err := validateSnapshot(snapshot); err != nil {
		return RebuildReport{}, err
	}
	normalized := normalizeSnapshot(snapshot)

	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.partitionLocked(partitionID)
	if err != nil {
		return RebuildReport{}, err
	}

	nextEvents := make(map[string]Event, len(rec.events)+len(normalized))
	nextMirror := make(map[string]string, len(normalized))

	localKept := 0
	localExternalIDs := make(map[string]bool)
	for localID, event := range rec.events {
		if event.Source != sourceLocal {
			continue
		}
		nextEvents[localID] = event
		localKept++
		if event.ExternalID != "" {
			localExternalIDs[event.ExternalID] = true
		}
	}

	mirrored := 0
	for _, snapshotEvent := range normalized {
		if localExternalIDs[snapshotEvent.ExternalID] {
			// A hand-built or converted local event owns this external id;
			// the authoritative snapshot must not resurrect a mirror card.
			continue
		}
		if oldLocalID, ok := rec.mirrorByID[snapshotEvent.ExternalID]; ok {
			carried := rec.events[oldLocalID]
			carried.Source = sourceMirrored
			carried.Deleted = false
			carried.ExternalID = snapshotEvent.ExternalID
			carried.Revision = snapshotEvent.Revision
			carried.Title = snapshotEvent.Title
			carried.StartUnix = snapshotEvent.StartUnix
			carried.EndUnix = snapshotEvent.EndUnix
			carried.Notes = snapshotEvent.Notes
			nextEvents[oldLocalID] = carried
			nextMirror[snapshotEvent.ExternalID] = oldLocalID
			mirrored++
			continue
		}
		localID := rec.allocLocalID(nextEvents)
		nextEvents[localID] = Event{
			LocalID:    localID,
			ExternalID: snapshotEvent.ExternalID,
			Revision:   snapshotEvent.Revision,
			Source:     sourceMirrored,
			Title:      snapshotEvent.Title,
			StartUnix:  snapshotEvent.StartUnix,
			EndUnix:    snapshotEvent.EndUnix,
			Notes:      snapshotEvent.Notes,
		}
		nextMirror[snapshotEvent.ExternalID] = localID
		mirrored++
	}

	removed := 0
	for localID, event := range rec.events {
		if event.Source == sourceMirrored {
			if _, retained := nextEvents[localID]; !retained {
				removed++
			}
		}
	}

	rec.events = nextEvents
	rec.mirrorByID = nextMirror
	rec.state = partitionStateSynced

	return RebuildReport{Mirrored: mirrored, LocalKept: localKept, Removed: removed}, nil
}

// ExplainOwnership explains which side owns one event.
func (s *CalendarMirrorPartitionSync) ExplainOwnership(partitionID, localID string) (OwnershipReport, error) {
	if partitionID == "" || localID == "" {
		return OwnershipReport{}, ErrInvalidPartition
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.partitions[partitionID]
	if !ok {
		return OwnershipReport{}, ErrPartitionNotFound
	}
	event, exists := rec.events[localID]
	if !exists {
		return OwnershipReport{}, ErrEventNotFound
	}
	report := OwnershipReport{
		LocalID:    event.LocalID,
		Source:     event.Source,
		ExternalID: event.ExternalID,
		Revision:   event.Revision,
		Deleted:    event.Deleted,
	}
	switch {
	case event.Deleted:
		report.Reason = reasonExternallyDeleted
	case event.Source == sourceLocal:
		report.Reason = reasonLocalOnly
	default:
		report.Reason = reasonMirrored
	}
	return report, nil
}

// GetSyncState summarizes one mirror partition.
func (s *CalendarMirrorPartitionSync) GetSyncState(partitionID string) (SyncState, error) {
	if partitionID == "" {
		return SyncState{}, ErrInvalidPartition
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.partitions[partitionID]
	if !ok {
		return SyncState{}, ErrPartitionNotFound
	}
	state := SyncState{
		PartitionID:      rec.id,
		ExternalCalendar: rec.external,
		State:            rec.state,
	}
	for _, event := range rec.events {
		switch {
		case event.Deleted:
			state.Tombstones++
		case event.Source == sourceLocal:
			state.LocalOnly++
		default:
			state.Mirrored++
		}
	}
	return state, nil
}
