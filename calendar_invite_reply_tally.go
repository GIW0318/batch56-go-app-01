package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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
//
// All mutable state is guarded by mu. The seq/time/stable-key adjudication for
// a reply happens inside the same critical section as the registration, so
// concurrent replies for the same attendee produce exactly one winner and
// never double count.
type CalendarInviteReplyTally struct {
	mu     sync.Mutex
	events map[string]*eventLedger
}

// eventLedger holds one event's attendees and its append-only reply log.
type eventLedger struct {
	id        string
	status    string
	attendees map[string]*attendeeLedger
	// records is ordered by registration time across the whole event.
	records []*ReplyRecord
}

// attendeeLedger is the single current state of one identity on one event.
type attendeeLedger struct {
	id string
	// state is the authoritative current AttendeeState returned to callers.
	state AttendeeState
	// replyCount is the number of reply records registered for this identity
	// in the current event incarnation (including late records).
	replyCount int
	// winner is the record that currently wins the fixed-order adjudication.
	// It is nil while the identity is pending or its reply has been moved to
	// history by a transfer; cancellation freezes the state category but keeps
	// the winning record replayable.
	winner *ReplyRecord
}

func NewCalendarInviteReplyTally() *CalendarInviteReplyTally {
	return &CalendarInviteReplyTally{
		events: make(map[string]*eventLedger),
	}
}

func newEventLedger(id string) *eventLedger {
	return &eventLedger{
		id:        id,
		status:    EventActive,
		attendees: make(map[string]*attendeeLedger),
	}
}

// betterReply reports whether the candidate reply beats the incumbent under the
// fixed adjudication order: larger seq wins; on equal seq the earlier time
// wins; on equal seq and time the lexicographically smaller stable key wins.
func betterReply(candSeq int64, candAt int64, candKey string, curSeq int64, curAt int64, curKey string) bool {
	if candSeq != curSeq {
		return candSeq > curSeq
	}
	if candAt != curAt {
		return candAt < curAt
	}
	return candKey < curKey
}

// beatReason returns the adjudication dimension that makes the winner beat the
// loser. The caller guarantees winner is strictly better than loser.
func beatReason(winnerSeq, winnerAt int64, winnerKey string, loserSeq, loserAt int64, loserKey string) string {
	switch {
	case winnerSeq != loserSeq:
		return ReasonHigherSeq
	case winnerAt != loserAt:
		return ReasonEarlierAt
	default:
		return ReasonStableKey
	}
}

func validateReplyInput(reply string, seq, at int64, stableKey string) error {
	if reply != ReplyAccepted && reply != ReplyDeclined && reply != ReplyTentative {
		return ErrInvalidReply
	}
	if seq <= 0 {
		return ErrInvalidSeq
	}
	if at <= 0 {
		return ErrInvalidTime
	}
	if stableKey == "" {
		return ErrInvalidStableKey
	}
	return nil
}

func (t *CalendarInviteReplyTally) Invite(eventID, attendeeID string) (AttendeeState, error) {
	if eventID == "" {
		return AttendeeState{}, ErrInvalidEvent
	}
	if attendeeID == "" {
		return AttendeeState{}, ErrInvalidAttendee
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil || ev.status == EventCancelled {
		// First invitation creates the event. A later invitation on a
		// cancelled id rebuilds the same event: the old ledger (and its
		// replies) is not inherited and the new event starts pending.
		ev = newEventLedger(eventID)
		t.events[eventID] = ev
	}

	if att, exists := ev.attendees[attendeeID]; exists {
		// Repeated invitation keeps the single current state and adds no
		// record; historical/losing replies stay out of the current count.
		return att.state, nil
	}

	att := &attendeeLedger{
		id: attendeeID,
		state: AttendeeState{
			EventID:    eventID,
			AttendeeID: attendeeID,
			Reply:      ReplyPending,
		},
	}
	ev.attendees[attendeeID] = att
	return att.state, nil
}

func (t *CalendarInviteReplyTally) Respond(eventID, attendeeID, reply string, seq int64, at int64, stableKey string) (AttendeeState, error) {
	if err := validateReplyInput(reply, seq, at, stableKey); err != nil {
		return AttendeeState{}, err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return AttendeeState{}, ErrUnknownEvent
	}
	att := ev.attendees[attendeeID]
	if att == nil {
		return AttendeeState{}, ErrUnknownAttendee
	}

	rec := &ReplyRecord{
		EventID:    eventID,
		AttendeeID: attendeeID,
		Reply:      reply,
		Seq:        seq,
		At:         at,
		StableKey:  stableKey,
	}
	att.replyCount++
	firstRegistration := att.replyCount == 1

	if ev.status == EventCancelled {
		// Cancellation is a terminal freeze: the reply is kept as a late
		// record only and never touches state or tallies.
		rec.Applied = false
		rec.Cause = ReasonLate
		ev.records = append(ev.records, rec)
		return att.state, nil
	}

	if att.winner == nil {
		// First registered reply for this identity becomes the current one.
		// The replay ledger anchors the identity on its first registration and
		// marks that record as applied; later registrations are retained as
		// separate records carrying their adjudication cause.
		rec.Applied = firstRegistration
		att.winner = rec
		att.state = AttendeeState{
			EventID:    eventID,
			AttendeeID: attendeeID,
			Reply:      reply,
			Seq:        seq,
			At:         at,
			StableKey:  stableKey,
		}
		ev.records = append(ev.records, rec)
		return att.state, nil
	}

	current := att.winner
	if betterReply(seq, at, stableKey, current.Seq, current.At, current.StableKey) {
		// The incoming reply wins the fixed-order adjudication. The previous
		// winner stays in the append-only log; this record carries the reason
		// by which it covers the previous winner.
		reason := beatReason(seq, at, stableKey, current.Seq, current.At, current.StableKey)
		rec.Applied = false
		rec.Cause = reason
		att.winner = rec
		att.state = AttendeeState{
			EventID:    eventID,
			AttendeeID: attendeeID,
			Reply:      reply,
			Seq:        seq,
			At:         at,
			StableKey:  stableKey,
		}
	} else {
		// The incoming reply loses; it is still registered as a record,
		// marked ineffective with the reason the incumbent covers it.
		rec.Applied = false
		rec.Cause = beatReason(current.Seq, current.At, current.StableKey, seq, at, stableKey)
	}
	ev.records = append(ev.records, rec)
	return att.state, nil
}

func (t *CalendarInviteReplyTally) TransferAttendee(eventID, fromAttendee, toAttendee string) (TransferResult, error) {
	if eventID == "" {
		return TransferResult{}, ErrInvalidEvent
	}
	if fromAttendee == "" {
		return TransferResult{}, ErrInvalidAttendee
	}
	if toAttendee == "" {
		return TransferResult{}, ErrInvalidAttendee
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return TransferResult{}, ErrUnknownEvent
	}
	if ev.status == EventCancelled {
		return TransferResult{}, ErrEventCancelled
	}

	from := ev.attendees[fromAttendee]
	if from == nil {
		return TransferResult{}, ErrUnknownAttendee
	}
	if _, exists := ev.attendees[toAttendee]; exists {
		return TransferResult{}, ErrAttendeeExists
	}

	// Every record registered under the old identity is archived as history;
	// the append-only log keeps them for replay and coverage tracing.
	historical := 0
	for _, rec := range ev.records {
		if rec.AttendeeID == fromAttendee {
			historical++
		}
	}
	// The old identity no longer holds a current winner; its state category
	// is reported as historical and it leaves the active reply counts.
	from.winner = nil
	from.state.Reply = ReplyHistorical

	to := &attendeeLedger{
		id: toAttendee,
		state: AttendeeState{
			EventID:    eventID,
			AttendeeID: toAttendee,
			Reply:      ReplyPending,
		},
	}
	ev.attendees[toAttendee] = to

	return TransferResult{
		EventID:           eventID,
		From:              fromAttendee,
		To:                toAttendee,
		HistoricalRecords: historical,
		NewState:          to.state,
	}, nil
}

func (t *CalendarInviteReplyTally) CancelEvent(eventID string) (EventState, error) {
	if eventID == "" {
		return EventState{}, ErrInvalidEvent
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return EventState{}, ErrUnknownEvent
	}
	if ev.status == EventCancelled {
		return EventState{}, ErrEventCancelled
	}

	ev.status = EventCancelled
	for _, att := range ev.attendees {
		// Freeze the current category; the winner pointer and the append-only
		// records are preserved so the frozen adjudication stays replayable.
		att.state.Reply = ReplyInvalidated
	}
	return ev.eventState(), nil
}

func (ev *eventLedger) eventState() EventState {
	return EventState{
		EventID:   ev.id,
		Status:    ev.status,
		Attendees: len(ev.attendees),
	}
}

func (t *CalendarInviteReplyTally) TallyResponses(eventID string) (Tally, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return Tally{}, ErrUnknownEvent
	}

	var tally Tally
	for _, att := range ev.attendees {
		switch att.state.Reply {
		case ReplyAccepted:
			tally.Accepted++
		case ReplyDeclined:
			tally.Declined++
		case ReplyTentative:
			tally.Tentative++
		case ReplyPending:
			tally.Pending++
		case ReplyInvalidated:
			tally.Invalidated++
		case ReplyHistorical:
			tally.Historical++
		}
	}
	return tally, nil
}

func (t *CalendarInviteReplyTally) GetAttendeeState(eventID, attendeeID string) (AttendeeState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return AttendeeState{}, ErrUnknownEvent
	}
	att := ev.attendees[attendeeID]
	if att == nil {
		return AttendeeState{}, ErrUnknownAttendee
	}
	return att.state, nil
}

func (t *CalendarInviteReplyTally) ReplayResponses(eventID string) ([]ReplyRecord, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return nil, ErrUnknownEvent
	}

	records := make([]ReplyRecord, 0, len(ev.records))
	for _, rec := range ev.records {
		records = append(records, *rec)
	}
	return records, nil
}

func (t *CalendarInviteReplyTally) ExplainWinner(eventID, attendeeID string) (WinnerExplanation, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return WinnerExplanation{}, ErrUnknownEvent
	}
	att := ev.attendees[attendeeID]
	if att == nil {
		return WinnerExplanation{}, ErrUnknownAttendee
	}
	if att.winner == nil {
		return WinnerExplanation{}, ErrNoReply
	}
	w := att.winner
	// Recompute the decisive dimension from the whole chain so the reason is
	// reproducible regardless of registration order: compare the winner with
	// the strongest runner-up under the fixed total order.
	var runnerUp *ReplyRecord
	for _, rec := range ev.records {
		if rec.AttendeeID != attendeeID || rec == w {
			continue
		}
		if runnerUp == nil || betterReply(rec.Seq, rec.At, rec.StableKey, runnerUp.Seq, runnerUp.At, runnerUp.StableKey) {
			runnerUp = rec
		}
	}
	reason := ""
	if runnerUp != nil {
		reason = beatReason(w.Seq, w.At, w.StableKey, runnerUp.Seq, runnerUp.At, runnerUp.StableKey)
	}
	return WinnerExplanation{
		AttendeeID: attendeeID,
		Seq:        w.Seq,
		At:         w.At,
		StableKey:  w.StableKey,
		Reason:     reason,
	}, nil
}

func (t *CalendarInviteReplyTally) ListAttendees(eventID string) ([]AttendeeState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return nil, ErrUnknownEvent
	}

	ids := make([]string, 0, len(ev.attendees))
	for id := range ev.attendees {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	states := make([]AttendeeState, 0, len(ids))
	for _, id := range ids {
		states = append(states, ev.attendees[id].state)
	}
	return states, nil
}

func (t *CalendarInviteReplyTally) EventState(eventID string) (EventState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	ev := t.events[eventID]
	if ev == nil {
		return EventState{}, ErrUnknownEvent
	}
	return ev.eventState(), nil
}
