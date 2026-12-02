package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidEvent     = errors.New("invalid event")
	ErrEventExists      = errors.New("event already exists")
	ErrEventNotFound    = errors.New("event not found")
	ErrEventCancelled   = errors.New("event is cancelled")
	ErrInvalidZone      = errors.New("invalid time zone")
	ErrInvalidAttendee  = errors.New("invalid attendee")
	ErrAttendeeExists   = errors.New("attendee already added")
	ErrAttendeeNotFound = errors.New("attendee not found")
	ErrInvalidRuleSet   = errors.New("invalid rule set version")
	ErrUnknownRuleSet   = errors.New("rule set version is not available")
	ErrInvalidWindow    = errors.New("invalid query window")
)

// Event states.
const (
	EventConfirmed = "confirmed"
	EventCancelled = "cancelled"
)

// Projection disambiguation codes.
const (
	DisambiguationNormal           = "normal"
	DisambiguationGapForward       = "gap_forward"
	DisambiguationAmbiguousEarlier = "ambiguous_earlier"
)

// Event is one calendar event pinned to the organizer zone ruleset version
// that was current when the event was created.
type Event struct {
	EventID        string
	StartUTC       time.Time
	OrganizerZone  string
	RuleSetVersion int
	State          string
}

// Attendee is one participant with an own display zone.
type Attendee struct {
	EventID    string
	AttendeeID string
	Zone       string
}

// Projection is one attendee-specific local view of an event.
type Projection struct {
	EventID        string
	AttendeeID     string
	Zone           string
	UTC            time.Time
	LocalTime      time.Time
	LocalText      string
	OffsetSeconds  int
	Disambiguation string
	RuleSetVersion int
	Version        int
	Valid          bool
}

// OffsetExplanation explains the offset and disambiguation of one projection.
type OffsetExplanation struct {
	EventID        string
	AttendeeID     string
	Zone           string
	OffsetSeconds  int
	Disambiguation string
	LocalText      string
}

// CalendarZoneProjectionLedger stores events with absolute start times and
// projects them into attendee zones using the ruleset version pinned at event
// creation.
type CalendarZoneProjectionLedger struct {
}

// NewCalendarZoneProjectionLedger creates an empty projection ledger.
func NewCalendarZoneProjectionLedger() *CalendarZoneProjectionLedger {
	return &CalendarZoneProjectionLedger{}
}

// CreateEvent creates one event and pins the current ruleset version of its
// organizer zone.
func (l *CalendarZoneProjectionLedger) CreateEvent(eventID string, startUTC time.Time, organizerZone string) (Event, error) {
	return Event{}, errNotImplemented
}

// AddAttendee adds one attendee with a display zone to an event.
func (l *CalendarZoneProjectionLedger) AddAttendee(eventID, attendeeID, zone string) (Attendee, error) {
	return Attendee{}, errNotImplemented
}

// ChangeAttendeeZone changes the display zone of one attendee.
func (l *CalendarZoneProjectionLedger) ChangeAttendeeZone(eventID, attendeeID, zone string) (Attendee, error) {
	return Attendee{}, errNotImplemented
}

// PinRuleSet advances the current ruleset version of one zone.
func (l *CalendarZoneProjectionLedger) PinRuleSet(zone string, version int) error {
	return errNotImplemented
}

// ProjectLocal returns the idempotent local projection of one attendee.
func (l *CalendarZoneProjectionLedger) ProjectLocal(eventID, attendeeID string) (Projection, error) {
	return Projection{}, errNotImplemented
}

// RepinRuleSet explicitly rebuilds all projections of an event on a newer
// ruleset version.
func (l *CalendarZoneProjectionLedger) RepinRuleSet(eventID string, version int) ([]Projection, error) {
	return nil, errNotImplemented
}

// ExplainOffset explains the offset and disambiguation code of one
// projection.
func (l *CalendarZoneProjectionLedger) ExplainOffset(eventID, attendeeID string) (OffsetExplanation, error) {
	return OffsetExplanation{}, errNotImplemented
}

// QueryDayWindow returns the projections of an event whose start falls inside
// the given UTC window.
func (l *CalendarZoneProjectionLedger) QueryDayWindow(eventID string, fromUTC, toUTC time.Time) ([]Projection, error) {
	return nil, errNotImplemented
}

// ListProjections lists the current valid projections of an event.
func (l *CalendarZoneProjectionLedger) ListProjections(eventID string) []Projection {
	return nil
}

// CancelEvent cancels one event and blocks any later projection work.
func (l *CalendarZoneProjectionLedger) CancelEvent(eventID string) error {
	return errNotImplemented
}
