package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidEventID      = errors.New("invalid event id")
	ErrEventExists         = errors.New("event already exists")
	ErrEventNotFound       = errors.New("event not found")
	ErrInvalidSlot         = errors.New("invalid time slot")
	ErrSlotConflict        = errors.New("time slot is already occupied")
	ErrVersionNotFound     = errors.New("event version not found")
	ErrVersionNotActive    = errors.New("event version is not active")
	ErrVersionNotPending   = errors.New("event version is not pending release")
	ErrReleaseAlreadyAcked = errors.New("release was already acknowledged")
	ErrRescheduleNotFound  = errors.New("reschedule not found")
)

// Event version states.
const (
	VersionActive         = "active"
	VersionPendingRelease = "pending_release"
	VersionReleased       = "released"
	VersionSuperseded     = "superseded"
	VersionCancelled      = "cancelled"
)

// Interval is a half-open time slot [Start, End).
type Interval struct {
	Start int64
	End   int64
}

// EventVersion is one derived version of a calendar event.
type EventVersion struct {
	EventID       string
	Version       int
	Slot          Interval
	State         string
	RescheduleSeq int
}

// PendingRelease is one old version waiting for its release acknowledgement.
type PendingRelease struct {
	EventID string
	Version int
	Slot    Interval
	Acked   bool
}

// Occupancy is one version holding a time slot for conflict purposes.
type Occupancy struct {
	EventID string
	Version int
	Slot    Interval
	State   string
}

// TimelineEntry records one reschedule action.
type TimelineEntry struct {
	Seq        int
	EventID    string
	From       Interval
	To         Interval
	NewVersion int
	Action     string
}

// RescheduleResult reports the versions touched by one reschedule.
type RescheduleResult struct {
	EventID        string
	Seq            int
	Active         EventVersion
	PendingRelease PendingRelease
}

// CalendarRescheduleReleaseLedger derives new schedule versions and keeps old
// versions occupied until their release acknowledgements arrive.
type CalendarRescheduleReleaseLedger struct {
	mu     sync.Mutex
	events map[string]*calendarEventState
}

// calendarEventState is the append-only ledger of one event.
type calendarEventState struct {
	id          string
	nextVersion int
	nextSeq     int
	versions    map[int]*EventVersion
	reschedules []*rescheduleRecord
}

// rescheduleRecord is one serialised reschedule step.
type rescheduleRecord struct {
	seq         int
	fromVersion int
	newVersion  int
	fromSlot    Interval
	toSlot      Interval
	action      string
}

const actionReschedule = "reschedule"

func validInterval(slot Interval) bool {
	return slot.Start < slot.End
}

func intervalsOverlap(a, b Interval) bool {
	return a.Start < b.End && b.Start < a.End
}

// busyVersionsLocked returns every version that still holds occupancy: active
// versions and versions waiting for a release acknowledgement. When
// ignoreEvent is non-empty, that event's own versions are skipped so a
// reschedule/preempt reserves its new slot against other events only.
func (l *CalendarRescheduleReleaseLedger) busyVersionsLocked(ignoreEvent string) []*EventVersion {
	occupied := make([]*EventVersion, 0)
	for _, event := range l.events {
		if event.id == ignoreEvent {
			continue
		}
		for _, version := range event.versions {
			if version.State == VersionActive || version.State == VersionPendingRelease {
				occupied = append(occupied, version)
			}
		}
	}
	return occupied
}

func (l *CalendarRescheduleReleaseLedger) slotConflictLocked(slot Interval, ignoreEvent string) bool {
	for _, version := range l.busyVersionsLocked(ignoreEvent) {
		if intervalsOverlap(slot, version.Slot) {
			return true
		}
	}
	return false
}

func latestActiveVersion(event *calendarEventState) *EventVersion {
	var latest *EventVersion
	for _, version := range event.versions {
		if version.State != VersionActive {
			continue
		}
		if latest == nil || version.Version > latest.Version {
			latest = version
		}
	}
	return latest
}

func pendingReleaseSnapshot(version *EventVersion) PendingRelease {
	return PendingRelease{
		EventID: version.EventID,
		Version: version.Version,
		Slot:    version.Slot,
		Acked:   false,
	}
}

func sortOccupancies(items []Occupancy) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Slot.Start != items[j].Slot.Start {
			return items[i].Slot.Start < items[j].Slot.Start
		}
		if items[i].Slot.End != items[j].Slot.End {
			return items[i].Slot.End < items[j].Slot.End
		}
		if items[i].EventID != items[j].EventID {
			return items[i].EventID < items[j].EventID
		}
		return items[i].Version < items[j].Version
	})
}

func sortPendingReleases(items []PendingRelease) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Version != items[j].Version {
			return items[i].Version < items[j].Version
		}
		return items[i].EventID < items[j].EventID
	})
}

// NewCalendarRescheduleReleaseLedger builds an empty ledger.
func NewCalendarRescheduleReleaseLedger() *CalendarRescheduleReleaseLedger {
	return &CalendarRescheduleReleaseLedger{
		events: make(map[string]*calendarEventState),
	}
}

// CreateEvent books the first version of one event.
func (l *CalendarRescheduleReleaseLedger) CreateEvent(eventID string, slot Interval) (EventVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if eventID == "" {
		return EventVersion{}, ErrInvalidEventID
	}
	if !validInterval(slot) {
		return EventVersion{}, ErrInvalidSlot
	}
	if _, exists := l.events[eventID]; exists {
		return EventVersion{}, ErrEventExists
	}
	if l.slotConflictLocked(slot, "") {
		return EventVersion{}, ErrSlotConflict
	}

	version := &EventVersion{
		EventID: eventID,
		Version: 1,
		Slot:    slot,
		State:   VersionActive,
	}
	l.events[eventID] = &calendarEventState{
		id:          eventID,
		nextVersion: 2,
		versions:    map[int]*EventVersion{1: version},
	}
	return *version, nil
}

// Reschedule preempts the new slot and moves the old version to pending release.
func (l *CalendarRescheduleReleaseLedger) Reschedule(eventID string, newSlot Interval) (RescheduleResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return RescheduleResult{}, ErrEventNotFound
	}
	if !validInterval(newSlot) {
		return RescheduleResult{}, ErrInvalidSlot
	}

	// Reserve the new slot first. Only after the preemption succeeds may the
	// former effective version enter pending release.
	if l.slotConflictLocked(newSlot, eventID) {
		return RescheduleResult{}, ErrSlotConflict
	}

	seq := event.nextSeq + 1
	newVersionNo := event.nextVersion
	base := latestActiveVersion(event)

	fromSlot := Interval{}
	fromVersionNo := 0
	if base != nil {
		fromSlot = base.Slot
		fromVersionNo = base.Version
	}

	newVersion := &EventVersion{
		EventID:       eventID,
		Version:       newVersionNo,
		Slot:          newSlot,
		State:         VersionActive,
		RescheduleSeq: seq,
	}
	event.versions[newVersionNo] = newVersion
	event.nextVersion++
	event.nextSeq = seq

	// A previous pending release is superseded by this serial reschedule and
	// leaves the busy view immediately; at most the newest pending survives.
	for _, version := range event.versions {
		if version.State == VersionPendingRelease {
			version.State = VersionSuperseded
		}
	}

	var pending PendingRelease
	if base != nil {
		base.State = VersionPendingRelease
		pending = pendingReleaseSnapshot(base)
	}

	event.reschedules = append(event.reschedules, &rescheduleRecord{
		seq:         seq,
		fromVersion: fromVersionNo,
		newVersion:  newVersionNo,
		fromSlot:    fromSlot,
		toSlot:      newSlot,
		action:      actionReschedule,
	})

	return RescheduleResult{
		EventID:        eventID,
		Seq:            seq,
		Active:         *newVersion,
		PendingRelease: pending,
	}, nil
}

// PreemptSlot derives and reserves a new version without touching the old one.
func (l *CalendarRescheduleReleaseLedger) PreemptSlot(eventID string, slot Interval) (EventVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return EventVersion{}, ErrEventNotFound
	}
	if !validInterval(slot) {
		return EventVersion{}, ErrInvalidSlot
	}
	if l.slotConflictLocked(slot, eventID) {
		return EventVersion{}, ErrSlotConflict
	}

	version := &EventVersion{
		EventID: eventID,
		Version: event.nextVersion,
		Slot:    slot,
		State:   VersionActive,
	}
	event.versions[version.Version] = version
	event.nextVersion++
	return *version, nil
}

// ReleaseSlot moves one active version to pending release.
func (l *CalendarRescheduleReleaseLedger) ReleaseSlot(eventID string, version int) (PendingRelease, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return PendingRelease{}, ErrEventNotFound
	}
	target, ok := event.versions[version]
	if !ok {
		return PendingRelease{}, ErrVersionNotFound
	}
	if target.State != VersionActive {
		return PendingRelease{}, ErrVersionNotActive
	}

	target.State = VersionPendingRelease
	return pendingReleaseSnapshot(target), nil
}

// AckRelease acknowledges the release of one pending version.
func (l *CalendarRescheduleReleaseLedger) AckRelease(eventID string, version int) (PendingRelease, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return PendingRelease{}, ErrEventNotFound
	}
	target, ok := event.versions[version]
	if !ok {
		return PendingRelease{}, ErrVersionNotFound
	}

	switch target.State {
	case VersionPendingRelease:
		target.State = VersionReleased
		return PendingRelease{
			EventID: target.EventID,
			Version: target.Version,
			Slot:    target.Slot,
			Acked:   true,
		}, nil
	case VersionReleased:
		// Duplicate receipt: idempotent. It never releases twice and never
		// changes any other event's occupancy.
		return PendingRelease{
			EventID: target.EventID,
			Version: target.Version,
			Slot:    target.Slot,
			Acked:   true,
		}, nil
	default:
		return PendingRelease{}, ErrVersionNotPending
	}
}

// ListPendingReleases lists the versions still waiting for an acknowledgement.
func (l *CalendarRescheduleReleaseLedger) ListPendingReleases(eventID string) []PendingRelease {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return []PendingRelease{}
	}
	pending := make([]PendingRelease, 0)
	for _, version := range event.versions {
		if version.State == VersionPendingRelease {
			pending = append(pending, pendingReleaseSnapshot(version))
		}
	}
	sortPendingReleases(pending)
	return pending
}

// GetEventTimeline lists every reschedule action of one event.
func (l *CalendarRescheduleReleaseLedger) GetEventTimeline(eventID string) []TimelineEntry {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return []TimelineEntry{}
	}
	timeline := make([]TimelineEntry, 0, len(event.reschedules))
	for _, record := range event.reschedules {
		timeline = append(timeline, TimelineEntry{
			Seq:        record.seq,
			EventID:    eventID,
			From:       record.fromSlot,
			To:         record.toSlot,
			NewVersion: record.newVersion,
			Action:     record.action,
		})
	}
	return timeline
}

// CancelReschedule cancels one unacknowledged reschedule.
func (l *CalendarRescheduleReleaseLedger) CancelReschedule(eventID string, seq int) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return ErrEventNotFound
	}

	var record *rescheduleRecord
	for _, candidate := range event.reschedules {
		if candidate.seq == seq {
			record = candidate
			break
		}
	}
	if record == nil {
		return ErrRescheduleNotFound
	}
	// Only the most recent reschedule whose release is still unconfirmed can
	// be cancelled; older sequence numbers are already superseded.
	if len(event.reschedules) == 0 || event.reschedules[len(event.reschedules)-1].seq != seq {
		return ErrRescheduleNotFound
	}

	displaced := event.versions[record.fromVersion]
	if displaced == nil {
		return ErrRescheduleNotFound
	}
	switch displaced.State {
	case VersionReleased:
		return ErrReleaseAlreadyAcked
	case VersionPendingRelease:
		// The reschedule is still reversible.
	default:
		return ErrRescheduleNotFound
	}

	if cancelled := event.versions[record.newVersion]; cancelled != nil {
		cancelled.State = VersionCancelled
	}
	displaced.State = VersionActive
	return nil
}

// ExplainOccupancy lists the versions occupying a time range.
func (l *CalendarRescheduleReleaseLedger) ExplainOccupancy(slot Interval) []Occupancy {
	l.mu.Lock()
	defer l.mu.Unlock()

	occupancy := make([]Occupancy, 0)
	for _, version := range l.busyVersionsLocked("") {
		if intervalsOverlap(slot, version.Slot) {
			occupancy = append(occupancy, Occupancy{
				EventID: version.EventID,
				Version: version.Version,
				Slot:    version.Slot,
				State:   version.State,
			})
		}
	}
	sortOccupancies(occupancy)
	return occupancy
}

// BusyIntervals lists every occupied slot.
func (l *CalendarRescheduleReleaseLedger) BusyIntervals() []Occupancy {
	l.mu.Lock()
	defer l.mu.Unlock()

	occupancy := make([]Occupancy, 0)
	for _, version := range l.busyVersionsLocked("") {
		occupancy = append(occupancy, Occupancy{
			EventID: version.EventID,
			Version: version.Version,
			Slot:    version.Slot,
			State:   version.State,
		})
	}
	sortOccupancies(occupancy)
	return occupancy
}

// EventVersions lists every version of one event in version order.
func (l *CalendarRescheduleReleaseLedger) EventVersions(eventID string) []EventVersion {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, ok := l.events[eventID]
	if !ok {
		return []EventVersion{}
	}
	versions := make([]EventVersion, 0, len(event.versions))
	for _, version := range event.versions {
		versions = append(versions, *version)
	}
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].Version < versions[j].Version
	})
	return versions
}
