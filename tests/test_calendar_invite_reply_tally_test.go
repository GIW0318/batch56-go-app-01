package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-calendar-04"
)

func mustTally(t *testing.T) *impl.CalendarInviteReplyTally {
	t.Helper()
	v := impl.NewCalendarInviteReplyTally()
	if v == nil {
		t.Fatalf("NewCalendarInviteReplyTally returned nil")
	}
	return v
}

func mustInvite(t *testing.T, v *impl.CalendarInviteReplyTally, eventID, attendeeID string) impl.AttendeeState {
	t.Helper()
	st, err := v.Invite(eventID, attendeeID)
	if err != nil {
		t.Fatalf("Invite(%q, %q): %v", eventID, attendeeID, err)
	}
	return st
}

func mustRespond(t *testing.T, v *impl.CalendarInviteReplyTally, eventID, attendeeID, reply string, seq, at int64, key string) impl.AttendeeState {
	t.Helper()
	st, err := v.Respond(eventID, attendeeID, reply, seq, at, key)
	if err != nil {
		t.Fatalf("Respond(%q, %q, %s, %d, %d, %q): %v", eventID, attendeeID, reply, seq, at, key, err)
	}
	return st
}

func TestInviteValidatesIdentifiers(t *testing.T) {
	v := mustTally(t)
	if _, err := v.Invite("", "p-1"); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("empty event: got %v, want ErrInvalidEvent", err)
	}
	if _, err := v.Invite("evt-1", ""); !errors.Is(err, impl.ErrInvalidAttendee) {
		t.Fatalf("empty attendee: got %v, want ErrInvalidAttendee", err)
	}
}

func TestInviteAddsPendingAttendee(t *testing.T) {
	v := mustTally(t)
	st := mustInvite(t, v, "evt-1", "p-1")
	if st.Reply != impl.ReplyPending || st.Seq != 0 {
		t.Fatalf("new attendee = %+v, want pending with seq 0", st)
	}
	event, err := v.EventState("evt-1")
	if err != nil {
		t.Fatalf("EventState: %v", err)
	}
	if event.Status != impl.EventActive || event.Attendees != 1 {
		t.Fatalf("event = %+v, want active with one attendee", event)
	}
}

func TestRespondValidatesReplyInput(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	if _, err := v.Respond("evt-1", "p-1", "maybe", 1, 10, "k1"); !errors.Is(err, impl.ErrInvalidReply) {
		t.Fatalf("bad reply: got %v, want ErrInvalidReply", err)
	}
	if _, err := v.Respond("evt-1", "p-1", impl.ReplyAccepted, 0, 10, "k1"); !errors.Is(err, impl.ErrInvalidSeq) {
		t.Fatalf("bad seq: got %v, want ErrInvalidSeq", err)
	}
	if _, err := v.Respond("evt-1", "p-1", impl.ReplyAccepted, 1, 0, "k1"); !errors.Is(err, impl.ErrInvalidTime) {
		t.Fatalf("bad time: got %v, want ErrInvalidTime", err)
	}
	if _, err := v.Respond("evt-1", "p-1", impl.ReplyAccepted, 1, 10, ""); !errors.Is(err, impl.ErrInvalidStableKey) {
		t.Fatalf("empty key: got %v, want ErrInvalidStableKey", err)
	}
}

func TestRespondRejectsUnknownAttendee(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	if _, err := v.Respond("evt-1", "p-9", impl.ReplyAccepted, 1, 10, "k1"); !errors.Is(err, impl.ErrUnknownAttendee) {
		t.Fatalf("unknown attendee: got %v, want ErrUnknownAttendee", err)
	}
	if _, err := v.Respond("evt-404", "p-1", impl.ReplyAccepted, 1, 10, "k1"); !errors.Is(err, impl.ErrUnknownEvent) {
		t.Fatalf("unknown event: got %v, want ErrUnknownEvent", err)
	}
}

func TestLaterSeqOverwritesReply(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 1, 100, "k1")
	st := mustRespond(t, v, "evt-1", "p-1", impl.ReplyDeclined, 2, 110, "k2")
	if st.Reply != impl.ReplyDeclined || st.Seq != 2 {
		t.Fatalf("state after later reply = %+v, want declined at seq 2", st)
	}
	tally, err := v.TallyResponses("evt-1")
	if err != nil {
		t.Fatalf("TallyResponses: %v", err)
	}
	if tally.Accepted != 0 || tally.Declined != 1 {
		t.Fatalf("tally = %+v, want accepted 0 declined 1", tally)
	}
	records, err := v.ReplayResponses("evt-1")
	if err != nil {
		t.Fatalf("ReplayResponses: %v", err)
	}
	if len(records) != 2 || !records[0].Applied || records[1].Applied {
		t.Fatalf("records = %+v, want first applied and second superseded", records)
	}
}

func TestEarlierSeqDoesNotOverwrite(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 5, 100, "k1")
	st := mustRespond(t, v, "evt-1", "p-1", impl.ReplyDeclined, 3, 90, "k2")
	if st.Reply != impl.ReplyAccepted || st.Seq != 5 {
		t.Fatalf("state after lower seq = %+v, want accepted at seq 5", st)
	}
	tally, err := v.TallyResponses("evt-1")
	if err != nil {
		t.Fatalf("TallyResponses: %v", err)
	}
	if tally.Accepted != 1 || tally.Declined != 0 {
		t.Fatalf("tally = %+v, want accepted 1 declined 0", tally)
	}
}

func TestSameSeqEarlierTimeWins(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 3, 100, "kb")
	st := mustRespond(t, v, "evt-1", "p-1", impl.ReplyDeclined, 3, 90, "ka")
	if st.Reply != impl.ReplyDeclined || st.At != 90 {
		t.Fatalf("state after same seq earlier time = %+v, want declined at 90", st)
	}
	explain, err := v.ExplainWinner("evt-1", "p-1")
	if err != nil {
		t.Fatalf("ExplainWinner: %v", err)
	}
	if explain.Reason != impl.ReasonEarlierAt {
		t.Fatalf("winner reason = %q, want %q", explain.Reason, impl.ReasonEarlierAt)
	}
}

func TestSameSeqSameTimeStableKeyBreaksTie(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 3, 100, "kb")
	st := mustRespond(t, v, "evt-1", "p-1", impl.ReplyDeclined, 3, 100, "ka")
	if st.Reply != impl.ReplyDeclined || st.StableKey != "ka" {
		t.Fatalf("state after stable key tie break = %+v, want declined by key ka", st)
	}
	explain, err := v.ExplainWinner("evt-1", "p-1")
	if err != nil {
		t.Fatalf("ExplainWinner: %v", err)
	}
	if explain.Reason != impl.ReasonStableKey || explain.StableKey != "ka" {
		t.Fatalf("explanation = %+v, want stable_key by ka", explain)
	}
}

func TestExplainWinnerReportsHigherSeq(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyTentative, 1, 50, "k1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 4, 60, "k2")
	explain, err := v.ExplainWinner("evt-1", "p-1")
	if err != nil {
		t.Fatalf("ExplainWinner: %v", err)
	}
	if explain.Reason != impl.ReasonHigherSeq || explain.Seq != 4 {
		t.Fatalf("explanation = %+v, want higher_seq at 4", explain)
	}
	if _, err := v.ExplainWinner("evt-1", "p-9"); !errors.Is(err, impl.ErrUnknownAttendee) {
		t.Fatalf("unknown attendee: got %v, want ErrUnknownAttendee", err)
	}
}

func TestReplayResponsesKeepsRegistrationOrder(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustInvite(t, v, "evt-1", "p-2")
	mustRespond(t, v, "evt-1", "p-2", impl.ReplyAccepted, 1, 10, "k1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyDeclined, 1, 11, "k2")
	records, err := v.ReplayResponses("evt-1")
	if err != nil {
		t.Fatalf("ReplayResponses: %v", err)
	}
	if len(records) != 2 || records[0].AttendeeID != "p-2" || records[1].AttendeeID != "p-1" {
		t.Fatalf("records = %+v, want p-2 then p-1", records)
	}
	if !records[0].Applied || !records[1].Applied {
		t.Fatalf("records applied flags = %v/%v, want both applied", records[0].Applied, records[1].Applied)
	}
}

func TestCancelEventInvalidatesReplies(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustInvite(t, v, "evt-1", "p-2")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 1, 10, "k1")
	mustRespond(t, v, "evt-1", "p-2", impl.ReplyDeclined, 1, 11, "k2")
	event, err := v.CancelEvent("evt-1")
	if err != nil {
		t.Fatalf("CancelEvent: %v", err)
	}
	if event.Status != impl.EventCancelled {
		t.Fatalf("event status = %q, want cancelled", event.Status)
	}
	for _, id := range []string{"p-1", "p-2"} {
		st, err := v.GetAttendeeState("evt-1", id)
		if err != nil {
			t.Fatalf("GetAttendeeState(%q): %v", id, err)
		}
		if st.Reply != impl.ReplyInvalidated {
			t.Fatalf("attendee %q after cancel = %+v, want invalidated", id, st)
		}
	}
	tally, err := v.TallyResponses("evt-1")
	if err != nil {
		t.Fatalf("TallyResponses: %v", err)
	}
	if tally.Invalidated != 2 || tally.Accepted != 0 || tally.Declined != 0 {
		t.Fatalf("tally after cancel = %+v, want invalidated 2 and no accepted/declined", tally)
	}
	if _, err := v.CancelEvent("evt-1"); !errors.Is(err, impl.ErrEventCancelled) {
		t.Fatalf("second cancel: got %v, want ErrEventCancelled", err)
	}
}

func TestLateReplyAfterCancelIsRecordedOnly(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyDeclined, 1, 10, "k1")
	if _, err := v.CancelEvent("evt-1"); err != nil {
		t.Fatalf("CancelEvent: %v", err)
	}
	if _, err := v.Respond("evt-1", "p-1", impl.ReplyAccepted, 2, 20, "k2"); err != nil {
		t.Fatalf("late Respond should be recorded, not rejected: %v", err)
	}
	records, err := v.ReplayResponses("evt-1")
	if err != nil {
		t.Fatalf("ReplayResponses: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %d, want 2", len(records))
	}
	late := records[1]
	if late.Applied || late.Cause != impl.ReasonLate {
		t.Fatalf("late record = %+v, want not applied with cause late", late)
	}
	event, err := v.EventState("evt-1")
	if err != nil {
		t.Fatalf("EventState: %v", err)
	}
	if event.Status != impl.EventCancelled {
		t.Fatalf("event status after late reply = %q, want cancelled", event.Status)
	}
}

func TestTransferAttendeeMovesReplyToHistory(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustInvite(t, v, "evt-1", "p-2")
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 1, 10, "k1")
	res, err := v.TransferAttendee("evt-1", "p-1", "p-3")
	if err != nil {
		t.Fatalf("TransferAttendee: %v", err)
	}
	if res.HistoricalRecords != 1 || res.NewState.Reply != impl.ReplyPending {
		t.Fatalf("transfer result = %+v, want one historical record and pending new attendee", res)
	}
	old, err := v.GetAttendeeState("evt-1", "p-1")
	if err != nil {
		t.Fatalf("GetAttendeeState old: %v", err)
	}
	if old.Reply != impl.ReplyHistorical {
		t.Fatalf("old attendee = %+v, want historical", old)
	}
	tally, err := v.TallyResponses("evt-1")
	if err != nil {
		t.Fatalf("TallyResponses: %v", err)
	}
	if tally.Accepted != 0 || tally.Historical != 1 || tally.Pending != 2 {
		t.Fatalf("tally after transfer = %+v, want accepted 0 historical 1 pending 2", tally)
	}
}

func TestTransferRejectsUnknownAndExistingTarget(t *testing.T) {
	v := mustTally(t)
	mustInvite(t, v, "evt-1", "p-1")
	mustInvite(t, v, "evt-1", "p-2")
	if _, err := v.TransferAttendee("evt-1", "p-9", "p-3"); !errors.Is(err, impl.ErrUnknownAttendee) {
		t.Fatalf("unknown source: got %v, want ErrUnknownAttendee", err)
	}
	if _, err := v.TransferAttendee("evt-1", "p-1", "p-2"); !errors.Is(err, impl.ErrAttendeeExists) {
		t.Fatalf("existing target: got %v, want ErrAttendeeExists", err)
	}
	if _, err := v.TransferAttendee("evt-1", "p-1", ""); !errors.Is(err, impl.ErrInvalidAttendee) {
		t.Fatalf("empty target: got %v, want ErrInvalidAttendee", err)
	}
}

func TestListAttendeesSortedWithTally(t *testing.T) {
	v := mustTally(t)
	for _, id := range []string{"p-3", "p-1", "p-4", "p-2"} {
		mustInvite(t, v, "evt-1", id)
	}
	mustRespond(t, v, "evt-1", "p-1", impl.ReplyAccepted, 1, 10, "k1")
	mustRespond(t, v, "evt-1", "p-2", impl.ReplyDeclined, 1, 11, "k2")
	mustRespond(t, v, "evt-1", "p-3", impl.ReplyTentative, 1, 12, "k3")
	states, err := v.ListAttendees("evt-1")
	if err != nil {
		t.Fatalf("ListAttendees: %v", err)
	}
	if len(states) != 4 || states[0].AttendeeID != "p-1" || states[3].AttendeeID != "p-4" {
		t.Fatalf("attendee order = %+v, want p-1..p-4 sorted", states)
	}
	tally, err := v.TallyResponses("evt-1")
	if err != nil {
		t.Fatalf("TallyResponses: %v", err)
	}
	if tally.Accepted != 1 || tally.Declined != 1 || tally.Tentative != 1 || tally.Pending != 1 {
		t.Fatalf("tally = %+v, want one of each current reply", tally)
	}
}
