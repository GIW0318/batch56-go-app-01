package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidEvent     = errors.New("event id must not be empty")
	ErrInvalidAttendee  = errors.New("attendee id must not be empty")
	ErrUnknownEvent     = errors.New("unknown event")
	ErrUnknownAttendee  = errors.New("attendee is not invited to the event")
	ErrAttendeeExists   = errors.New("attendee is already invited")
	ErrInvalidReply     = errors.New("reply must be accepted, declined or tentative")
	ErrInvalidSeq       = errors.New("reply sequence must be positive")
	ErrInvalidTime      = errors.New("reply time must be positive")
	ErrInvalidStableKey = errors.New("stable key must not be empty")
	ErrEventCancelled   = errors.New("event is cancelled")
	ErrNoReply          = errors.New("attendee has no reply")
)

const (
	EventActive    = "active"
	EventCancelled = "cancelled"

	ReplyPending     = "pending"
	ReplyAccepted    = "accepted"
	ReplyDeclined    = "declined"
	ReplyTentative   = "tentative"
	ReplyInvalidated = "invalidated"
	ReplyHistorical  = "historical"

	ReasonHigherSeq = "higher_seq"
	ReasonEarlierAt = "earlier_at"
	ReasonStableKey = "stable_key"
	ReasonLate      = "late"
	ReasonRejected  = "rejected"
)

// AttendeeState is the single current state of one attendee on one event.
type AttendeeState struct {
	EventID    string
	AttendeeID string
	Reply      string
	Seq        int64
	At         int64
	StableKey  string
}

// Tally counts current replies of one event.
type Tally struct {
	Accepted    int
	Declined    int
	Tentative   int
	Pending     int
	Invalidated int
	Historical  int
}

// ReplyRecord is one registered reply, winning or losing.
type ReplyRecord struct {
	EventID    string
	AttendeeID string
	Reply      string
	Seq        int64
	At         int64
	StableKey  string
	Applied    bool
	Cause      string
}

// EventState is the status and attendee count of one event.
type EventState struct {
	EventID   string
	Status    string
	Attendees int
}

// TransferResult is the outcome of moving an attendee identity.
type TransferResult struct {
	EventID           string
	From              string
	To                string
	HistoricalRecords int
	NewState          AttendeeState
}

// WinnerExplanation explains the winning reply of one attendee.
type WinnerExplanation struct {
	AttendeeID string
	Seq        int64
	At         int64
	StableKey  string
	Reason     string
}

// CalendarInviteReplyTally collects invitation replies per attendee.
type CalendarInviteReplyTally struct {
	events map[string]*eventLedger
}

type eventLedger struct{}

func NewCalendarInviteReplyTally() *CalendarInviteReplyTally {
	return nil
}

func (t *CalendarInviteReplyTally) Invite(eventID, attendeeID string) (AttendeeState, error) {
	return AttendeeState{}, errNotImplemented
}

func (t *CalendarInviteReplyTally) Respond(eventID, attendeeID, reply string, seq int64, at int64, stableKey string) (AttendeeState, error) {
	return AttendeeState{}, errNotImplemented
}

func (t *CalendarInviteReplyTally) TransferAttendee(eventID, fromAttendee, toAttendee string) (TransferResult, error) {
	return TransferResult{}, errNotImplemented
}

func (t *CalendarInviteReplyTally) CancelEvent(eventID string) (EventState, error) {
	return EventState{}, errNotImplemented
}

func (t *CalendarInviteReplyTally) TallyResponses(eventID string) (Tally, error) {
	return Tally{}, errNotImplemented
}

func (t *CalendarInviteReplyTally) GetAttendeeState(eventID, attendeeID string) (AttendeeState, error) {
	return AttendeeState{}, errNotImplemented
}

func (t *CalendarInviteReplyTally) ReplayResponses(eventID string) ([]ReplyRecord, error) {
	return nil, errNotImplemented
}

func (t *CalendarInviteReplyTally) ExplainWinner(eventID, attendeeID string) (WinnerExplanation, error) {
	return WinnerExplanation{}, errNotImplemented
}

func (t *CalendarInviteReplyTally) ListAttendees(eventID string) ([]AttendeeState, error) {
	return nil, errNotImplemented
}

func (t *CalendarInviteReplyTally) EventState(eventID string) (EventState, error) {
	return EventState{}, errNotImplemented
}
