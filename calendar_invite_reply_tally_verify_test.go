package task_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-calendar-04"
)

func newTally(t *testing.T) *impl.CalendarInviteReplyTally {
	t.Helper()
	v := impl.NewCalendarInviteReplyTally()
	if v == nil {
		t.Fatal("NewCalendarInviteReplyTally returned nil")
	}
	return v
}

func TestVerifyConcurrentRepliesSingleWinnerBySeq(t *testing.T) {
	v := newTally(t)
	if _, err := v.Invite("evt-race", "p-1"); err != nil {
		t.Fatal(err)
	}

	const n = 128
	var wg sync.WaitGroup
	for i := 1; i <= n; i++ {
		wg.Add(1)
		go func(seq int64) {
			defer wg.Done()
			reply := impl.ReplyAccepted
			if seq%2 == 0 {
				reply = impl.ReplyDeclined
			}
			_, _ = v.Respond("evt-race", "p-1", reply, seq, 1000+seq, fmt.Sprintf("key-%03d", seq))
		}(int64(i))
	}
	wg.Wait()

	st, err := v.GetAttendeeState("evt-race", "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if st.Seq != n || st.At != 1000+n || st.StableKey != fmt.Sprintf("key-%03d", n) {
		t.Fatalf("winner state = %+v, want seq %d coordinates", st, n)
	}
	if st.Reply != impl.ReplyDeclined {
		t.Fatalf("winner reply = %q, want declined (seq %d even)", st.Reply, n)
	}

	tally, err := v.TallyResponses("evt-race")
	if err != nil {
		t.Fatal(err)
	}
	if tally.Declined != 1 || tally.Accepted != 0 || tally.Pending != 0 {
		t.Fatalf("tally = %+v, want exactly one declined", tally)
	}

	records, err := v.ReplayResponses("evt-race")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != n {
		t.Fatalf("records = %d, want %d retained", len(records), n)
	}
	bySeq := make(map[int64]impl.ReplyRecord, n)
	for _, rec := range records {
		bySeq[rec.Seq] = rec
	}
	for seq := int64(1); seq <= n; seq++ {
		rec, ok := bySeq[seq]
		if !ok {
			t.Fatalf("missing record for seq %d", seq)
		}
		if rec.At != 1000+seq || rec.StableKey != fmt.Sprintf("key-%03d", seq) {
			t.Fatalf("losing/registered record seq %d lost original coordinates: %+v", seq, rec)
		}
	}
}

func TestVerifyConcurrentTieBreakDeterministicUnderContention(t *testing.T) {
	v := newTally(t)
	if _, err := v.Invite("evt-tie", "p-1"); err != nil {
		t.Fatal(err)
	}

	const n = 64
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = v.Respond("evt-tie", "p-1", impl.ReplyTentative, 5, 100, fmt.Sprintf("k-%03d", i))
		}(i)
	}
	wg.Wait()

	st, err := v.GetAttendeeState("evt-tie", "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if st.Seq != 5 || st.At != 100 || st.StableKey != "k-000" {
		t.Fatalf("tie winner = %+v, want stable key k-000", st)
	}
	explain, err := v.ExplainWinner("evt-tie", "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if explain.Reason != impl.ReasonStableKey || explain.StableKey != "k-000" {
		t.Fatalf("explain = %+v, want stable_key/k-000", explain)
	}
}

func TestVerifyConcurrentManyAttendeesCountOnceEach(t *testing.T) {
	v := newTally(t)
	const attendees = 24
	const repliesPerAttendee = 16
	for a := 0; a < attendees; a++ {
		if _, err := v.Invite("evt-many", fmt.Sprintf("p-%02d", a)); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	for a := 0; a < attendees; a++ {
		attendee := fmt.Sprintf("p-%02d", a)
		for s := 1; s <= repliesPerAttendee; s++ {
			wg.Add(1)
			go func(attendee string, seq int64) {
				defer wg.Done()
				_, _ = v.Respond("evt-many", attendee, impl.ReplyAccepted, seq, 10+seq, fmt.Sprintf("%s-k%d", attendee, seq))
			}(attendee, int64(s))
		}
	}
	wg.Wait()

	tally, err := v.TallyResponses("evt-many")
	if err != nil {
		t.Fatal(err)
	}
	if tally.Accepted != attendees {
		t.Fatalf("accepted = %d, want %d (one per attendee)", tally.Accepted, attendees)
	}
	if tally.Declined+tally.Tentative+tally.Pending != 0 {
		t.Fatalf("unexpected extra buckets: %+v", tally)
	}
	records, err := v.ReplayResponses("evt-many")
	if err != nil {
		t.Fatal(err)
	}
	if want := attendees * repliesPerAttendee; len(records) != want {
		t.Fatalf("records = %d, want %d", len(records), want)
	}
	event, err := v.EventState("evt-many")
	if err != nil {
		t.Fatal(err)
	}
	if event.Attendees != attendees {
		t.Fatalf("event attendees = %d, want %d", event.Attendees, attendees)
	}
}

func TestVerifyDuplicateInviteKeepsSingleStateAndHistory(t *testing.T) {
	v := newTally(t)
	if st, err := v.Invite("evt-dup", "p-1"); err != nil || st.Reply != impl.ReplyPending {
		t.Fatalf("first invite = %+v, %v", st, err)
	}
	mustRespondVerify(t, v, "evt-dup", "p-1", impl.ReplyAccepted, 1, 100, "k1")

	st, err := v.Invite("evt-dup", "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if st.Reply != impl.ReplyAccepted || st.Seq != 1 {
		t.Fatalf("duplicate invite state = %+v, want original accepted seq1", st)
	}
	event, _ := v.EventState("evt-dup")
	if event.Attendees != 1 {
		t.Fatalf("attendees = %d, want 1", event.Attendees)
	}

	mustRespondVerify(t, v, "evt-dup", "p-1", impl.ReplyDeclined, 2, 110, "k2")
	if _, err := v.Invite("evt-dup", "p-1"); err != nil {
		t.Fatal(err)
	}
	tally, err := v.TallyResponses("evt-dup")
	if err != nil {
		t.Fatal(err)
	}
	if tally.Declined != 1 || tally.Accepted != 0 {
		t.Fatalf("tally after re-invite = %+v, want declined 1 accepted 0", tally)
	}
	records, _ := v.ReplayResponses("evt-dup")
	if len(records) != 2 {
		t.Fatalf("records = %d, want only the two replies (invite adds none)", len(records))
	}
}

func TestVerifyTransferThenReinviteOldIdentityStaysHistorical(t *testing.T) {
	v := newTally(t)
	mustInviteVerify(t, v, "evt-tr", "p-old")
	mustInviteVerify(t, v, "evt-tr", "p-other")
	mustRespondVerify(t, v, "evt-tr", "p-old", impl.ReplyAccepted, 1, 10, "k1")

	res, err := v.TransferAttendee("evt-tr", "p-old", "p-new")
	if err != nil {
		t.Fatal(err)
	}
	if res.HistoricalRecords != 1 || res.NewState.Reply != impl.ReplyPending {
		t.Fatalf("transfer = %+v", res)
	}

	st, err := v.Invite("evt-tr", "p-old")
	if err != nil {
		t.Fatal(err)
	}
	if st.Reply != impl.ReplyHistorical {
		t.Fatalf("re-invited old identity = %+v, want historical", st)
	}
	event, _ := v.EventState("evt-tr")
	if event.Attendees != 3 {
		t.Fatalf("attendees = %d, want old/other/new = 3", event.Attendees)
	}
	tally, _ := v.TallyResponses("evt-tr")
	if tally.Historical != 1 || tally.Pending != 2 || tally.Accepted != 0 {
		t.Fatalf("tally = %+v, want historical 1 pending 2 accepted 0", tally)
	}
}

func TestVerifyRebuildSameEventAfterCancelStartsFresh(t *testing.T) {
	v := newTally(t)
	mustInviteVerify(t, v, "evt-rebuild", "p-1")
	mustRespondVerify(t, v, "evt-rebuild", "p-1", impl.ReplyAccepted, 1, 10, "k1")
	if _, err := v.CancelEvent("evt-rebuild"); err != nil {
		t.Fatal(err)
	}

	st, err := v.Invite("evt-rebuild", "p-1")
	if err != nil {
		t.Fatalf("rebuild invite: %v", err)
	}
	if st.Reply != impl.ReplyPending || st.Seq != 0 {
		t.Fatalf("rebuilt attendee = %+v, want pending seq0", st)
	}
	event, err := v.EventState("evt-rebuild")
	if err != nil {
		t.Fatal(err)
	}
	if event.Status != impl.EventActive || event.Attendees != 1 {
		t.Fatalf("rebuilt event = %+v, want active with 1 attendee", event)
	}
	tally, err := v.TallyResponses("evt-rebuild")
	if err != nil {
		t.Fatal(err)
	}
	if tally.Pending != 1 || tally.Accepted != 0 || tally.Invalidated != 0 || tally.Historical != 0 {
		t.Fatalf("rebuilt tally = %+v, want pending 1 only", tally)
	}
	records, _ := v.ReplayResponses("evt-rebuild")
	if len(records) != 0 {
		t.Fatalf("rebuilt event inherited %d old records", len(records))
	}

	mustRespondVerify(t, v, "evt-rebuild", "p-1", impl.ReplyDeclined, 1, 20, "k-new")
	tally, _ = v.TallyResponses("evt-rebuild")
	if tally.Declined != 1 || tally.Pending != 0 {
		t.Fatalf("new event tally = %+v, want declined 1", tally)
	}
	if _, err := v.CancelEvent("evt-rebuild"); err != nil {
		t.Fatalf("cancel rebuilt event should succeed: %v", err)
	}
}

func TestVerifyTransferRejectedOnCancelledEvent(t *testing.T) {
	v := newTally(t)
	mustInviteVerify(t, v, "evt-cancel-tr", "p-1")
	if _, err := v.CancelEvent("evt-cancel-tr"); err != nil {
		t.Fatal(err)
	}
	_, err := v.TransferAttendee("evt-cancel-tr", "p-1", "p-2")
	if !errors.Is(err, impl.ErrEventCancelled) {
		t.Fatalf("transfer after cancel: got %v, want ErrEventCancelled", err)
	}
}

func TestVerifyExplainWinnerNoReplyAndUnknowns(t *testing.T) {
	v := newTally(t)
	mustInviteVerify(t, v, "evt-ex", "p-pending")
	if _, err := v.ExplainWinner("evt-ex", "p-pending"); !errors.Is(err, impl.ErrNoReply) {
		t.Fatalf("pending explain: got %v, want ErrNoReply", err)
	}
	if _, err := v.ExplainWinner("evt-ex", "p-ghost"); !errors.Is(err, impl.ErrUnknownAttendee) {
		t.Fatalf("unknown attendee explain: got %v, want ErrUnknownAttendee", err)
	}
	if _, err := v.ExplainWinner("evt-missing", "p-pending"); !errors.Is(err, impl.ErrUnknownEvent) {
		t.Fatalf("unknown event explain: got %v, want ErrUnknownEvent", err)
	}
}

func TestVerifyLosingRecordKeepsCoordinatesAndCause(t *testing.T) {
	v := newTally(t)
	mustInviteVerify(t, v, "evt-lose", "p-1")
	mustRespondVerify(t, v, "evt-lose", "p-1", impl.ReplyAccepted, 5, 100, "k-hi")
	mustRespondVerify(t, v, "evt-lose", "p-1", impl.ReplyDeclined, 3, 90, "k-lo")

	st, _ := v.GetAttendeeState("evt-lose", "p-1")
	if st.Reply != impl.ReplyAccepted || st.Seq != 5 {
		t.Fatalf("current winner = %+v, want accepted seq5", st)
	}
	records, _ := v.ReplayResponses("evt-lose")
	if len(records) != 2 {
		t.Fatalf("records = %d, want 2", len(records))
	}
	loser := records[1]
	if loser.Seq != 3 || loser.At != 90 || loser.StableKey != "k-lo" || loser.Reply != impl.ReplyDeclined {
		t.Fatalf("loser coordinates changed: %+v", loser)
	}
	if loser.Cause != impl.ReasonHigherSeq {
		t.Fatalf("loser cause = %q, want higher_seq (covered by seq5)", loser.Cause)
	}
	explain, _ := v.ExplainWinner("evt-lose", "p-1")
	if explain.Seq != 5 || explain.Reason != impl.ReasonHigherSeq {
		t.Fatalf("winner explain = %+v, want seq5 higher_seq", explain)
	}
}

func mustInviteVerify(t *testing.T, v *impl.CalendarInviteReplyTally, eventID, attendeeID string) impl.AttendeeState {
	t.Helper()
	st, err := v.Invite(eventID, attendeeID)
	if err != nil {
		t.Fatalf("Invite(%q,%q): %v", eventID, attendeeID, err)
	}
	return st
}

func mustRespondVerify(t *testing.T, v *impl.CalendarInviteReplyTally, eventID, attendeeID, reply string, seq, at int64, key string) impl.AttendeeState {
	t.Helper()
	st, err := v.Respond(eventID, attendeeID, reply, seq, at, key)
	if err != nil {
		t.Fatalf("Respond(%q,%q,%s,%d,%d,%q): %v", eventID, attendeeID, reply, seq, at, key, err)
	}
	return st
}
