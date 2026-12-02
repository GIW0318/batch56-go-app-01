package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewCalendarRescheduleReleaseLedger builds an empty ledger.
func NewCalendarRescheduleReleaseLedger() *CalendarRescheduleReleaseLedger {
	return &CalendarRescheduleReleaseLedger{}
}

// CreateEvent books the first version of one event.
func (l *CalendarRescheduleReleaseLedger) CreateEvent(eventID string, slot Interval) (EventVersion, error) {
	return EventVersion{}, errNotImplemented
}

// Reschedule preempts the new slot and moves the old version to pending release.
func (l *CalendarRescheduleReleaseLedger) Reschedule(eventID string, newSlot Interval) (RescheduleResult, error) {
	return RescheduleResult{}, errNotImplemented
}

// PreemptSlot derives and reserves a new version without touching the old one.
func (l *CalendarRescheduleReleaseLedger) PreemptSlot(eventID string, slot Interval) (EventVersion, error) {
	return EventVersion{}, errNotImplemented
}

// ReleaseSlot moves one active version to pending release.
func (l *CalendarRescheduleReleaseLedger) ReleaseSlot(eventID string, version int) (PendingRelease, error) {
	return PendingRelease{}, errNotImplemented
}

// AckRelease acknowledges the release of one pending version.
func (l *CalendarRescheduleReleaseLedger) AckRelease(eventID string, version int) (PendingRelease, error) {
	return PendingRelease{}, errNotImplemented
}

// ListPendingReleases lists the versions still waiting for an acknowledgement.
func (l *CalendarRescheduleReleaseLedger) ListPendingReleases(eventID string) []PendingRelease {
	return nil
}

// GetEventTimeline lists every reschedule action of one event.
func (l *CalendarRescheduleReleaseLedger) GetEventTimeline(eventID string) []TimelineEntry {
	return nil
}

// CancelReschedule cancels one unacknowledged reschedule.
func (l *CalendarRescheduleReleaseLedger) CancelReschedule(eventID string, seq int) error {
	return errNotImplemented
}

// ExplainOccupancy lists the versions occupying a time range.
func (l *CalendarRescheduleReleaseLedger) ExplainOccupancy(slot Interval) []Occupancy {
	return nil
}

// BusyIntervals lists every occupied slot.
func (l *CalendarRescheduleReleaseLedger) BusyIntervals() []Occupancy {
	return nil
}

// EventVersions lists every version of one event in version order.
func (l *CalendarRescheduleReleaseLedger) EventVersions(eventID string) []EventVersion {
	return nil
}
