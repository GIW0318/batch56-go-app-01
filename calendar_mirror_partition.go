package task

import "errors"

var (
	errNotImplemented = errors.New("calendar mirror partition: not implemented")

	ErrInvalidPartition  = errors.New("invalid partition")
	ErrAlreadyBound      = errors.New("partition is already bound to another calendar")
	ErrPartitionNotFound = errors.New("partition not found")
	ErrInvalidEvent      = errors.New("invalid calendar event")
	ErrEventExists       = errors.New("calendar event already exists")
	ErrEventNotFound     = errors.New("calendar event not found")
	ErrInvalidSnapshot   = errors.New("invalid external snapshot")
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
}

// CalendarMirrorPartitionSync owns mirror partitions and their events.
type CalendarMirrorPartitionSync struct {
	partitions map[string]*partitionRecord
}

// NewCalendarMirrorPartitionSync builds an empty sync service.
func NewCalendarMirrorPartitionSync() *CalendarMirrorPartitionSync {
	return &CalendarMirrorPartitionSync{partitions: make(map[string]*partitionRecord)}
}

// BindCalendar binds one partition to an external calendar.
func (s *CalendarMirrorPartitionSync) BindCalendar(partitionID, externalCalendarID string) error {
	return errNotImplemented
}

// AddLocalEvent creates one local-only event inside a partition.
func (s *CalendarMirrorPartitionSync) AddLocalEvent(partitionID string, event LocalEvent) (Event, error) {
	return Event{}, errNotImplemented
}

// SetLocalFields stores the locally owned display fields of one event.
func (s *CalendarMirrorPartitionSync) SetLocalFields(partitionID, localID, color string, reminder int) error {
	return errNotImplemented
}

// ImportSnapshot imports one full external snapshot without touching local-only events.
func (s *CalendarMirrorPartitionSync) ImportSnapshot(partitionID string, events []ExternalEvent) (ImportReport, error) {
	return ImportReport{}, errNotImplemented
}

// ApplyDelta applies incremental external changes.
func (s *CalendarMirrorPartitionSync) ApplyDelta(partitionID string, deltas []ExternalEvent) (ApplyReport, error) {
	return ApplyReport{}, errNotImplemented
}

// DeleteMirrored turns one mirrored event into a tombstone.
func (s *CalendarMirrorPartitionSync) DeleteMirrored(partitionID, externalID string) error {
	return errNotImplemented
}

// ConvertToLocal makes one mirrored event local-only.
func (s *CalendarMirrorPartitionSync) ConvertToLocal(partitionID, localID string) error {
	return errNotImplemented
}

// ListLocalOnly lists the local-only events of a partition.
func (s *CalendarMirrorPartitionSync) ListLocalOnly(partitionID string) []Event {
	return nil
}

// ListEvents lists every event of a partition, tombstones included.
func (s *CalendarMirrorPartitionSync) ListEvents(partitionID string) []Event {
	return nil
}

// RebuildMirror atomically replaces the mirrored set from a full snapshot.
func (s *CalendarMirrorPartitionSync) RebuildMirror(partitionID string, snapshot []ExternalEvent) (RebuildReport, error) {
	return RebuildReport{}, errNotImplemented
}

// ExplainOwnership explains which side owns one event.
func (s *CalendarMirrorPartitionSync) ExplainOwnership(partitionID, localID string) (OwnershipReport, error) {
	return OwnershipReport{}, errNotImplemented
}

// GetSyncState summarizes one mirror partition.
func (s *CalendarMirrorPartitionSync) GetSyncState(partitionID string) (SyncState, error) {
	return SyncState{}, errNotImplemented
}
