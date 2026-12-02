package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-survey-01"
)

func newBook(t *testing.T, ttl int64) *impl.SurveyQuotaReservationBook {
	t.Helper()
	b := impl.NewSurveyQuotaReservationBook(ttl)
	if b == nil {
		t.Fatal("NewSurveyQuotaReservationBook returned nil")
	}
	return b
}

func mustOpenQuota(t *testing.T, b *impl.SurveyQuotaReservationBook, quotaID string, total int) impl.QuotaState {
	t.Helper()
	state, err := b.OpenQuota(quotaID, total)
	if err != nil {
		t.Fatalf("OpenQuota(%q, %d) failed: %v", quotaID, total, err)
	}
	return state
}

func mustGroupLimit(t *testing.T, b *impl.SurveyQuotaReservationBook, quotaID, group string, limit int) {
	t.Helper()
	if err := b.SetGroupLimit(quotaID, group, limit); err != nil {
		t.Fatalf("SetGroupLimit(%q, %q, %d) failed: %v", quotaID, group, limit, err)
	}
}

func mustReserve(t *testing.T, b *impl.SurveyQuotaReservationBook, quotaID, group string, at int64) impl.Reservation {
	t.Helper()
	res, err := b.ReserveQuota(quotaID, group, at)
	if err != nil {
		t.Fatalf("ReserveQuota(%q, %q, %d) failed: %v", quotaID, group, at, err)
	}
	return res
}

func mustComplete(t *testing.T, b *impl.SurveyQuotaReservationBook, id string, at int64) impl.Reservation {
	t.Helper()
	res, err := b.CompleteResponse(id, at)
	if err != nil {
		t.Fatalf("CompleteResponse(%q, %d) failed: %v", id, at, err)
	}
	return res
}

func mustJoin(t *testing.T, b *impl.SurveyQuotaReservationBook, quotaID, respondent, group string, at int64) impl.WaitEntry {
	t.Helper()
	entry, err := b.JoinWaitlist(quotaID, respondent, group, at)
	if err != nil {
		t.Fatalf("JoinWaitlist(%q, %q, %d) failed: %v", quotaID, respondent, at, err)
	}
	return entry
}

func mustState(t *testing.T, b *impl.SurveyQuotaReservationBook, quotaID string) impl.QuotaState {
	t.Helper()
	state, err := b.GetQuotaState(quotaID)
	if err != nil {
		t.Fatalf("GetQuotaState(%q) failed: %v", quotaID, err)
	}
	return state
}

func TestOpenQuotaCreatesEmptyQuota(t *testing.T) {
	b := newBook(t, 100)
	state := mustOpenQuota(t, b, "svc", 2)
	if state.QuotaID != "svc" || state.TotalLimit != 2 {
		t.Fatalf("opened quota = %+v, want svc with limit 2", state)
	}
	if state.TotalUsed != 0 || state.TotalReserved != 0 || state.TotalRemaining != 2 {
		t.Fatalf("new quota counters = %+v, want all empty", state)
	}
	if _, err := b.OpenQuota("svc", 3); !errors.Is(err, impl.ErrQuotaExists) {
		t.Fatalf("duplicate quota error = %v, want ErrQuotaExists", err)
	}
	if _, err := b.OpenQuota("bad", 0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("zero limit error = %v, want ErrInvalidLimit", err)
	}
}

func TestTotalLayerBlocksWhenGroupHasRoom(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 2)
	mustGroupLimit(t, b, "q", "A", 5)
	mustGroupLimit(t, b, "q", "B", 5)
	mustComplete(t, b, mustReserve(t, b, "q", "B", 10).ID, 11)
	mustComplete(t, b, mustReserve(t, b, "q", "B", 12).ID, 13)
	if state := mustState(t, b, "q"); state.TotalRemaining != 0 || state.TotalUsed != 2 {
		t.Fatalf("quota after two completions = %+v, want used 2 and nothing remaining", state)
	}
	decision, err := b.SubmitResponse("q", "r1", "A", 20)
	if err != nil {
		t.Fatalf("SubmitResponse failed: %v", err)
	}
	if decision.Admitted || decision.Layer != impl.LayerTotal {
		t.Fatalf("decision = %+v, want rejection on the total layer", decision)
	}
	if decision.Reservation.ID != "" {
		t.Fatalf("rejected submission created reservation %q", decision.Reservation.ID)
	}
	info, err := b.ExplainReject("q", "A")
	if err != nil {
		t.Fatalf("ExplainReject failed: %v", err)
	}
	if info.Layer != impl.LayerTotal || info.TotalRemaining != 0 {
		t.Fatalf("reject info = %+v, want the total layer out of room", info)
	}
}

func TestGroupLayerBlocksWhenTotalHasRoom(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 10)
	mustGroupLimit(t, b, "q", "A", 1)
	mustReserve(t, b, "q", "A", 10)
	decision, err := b.SubmitResponse("q", "r2", "A", 20)
	if err != nil {
		t.Fatalf("SubmitResponse failed: %v", err)
	}
	if decision.Admitted || decision.Layer != impl.LayerGroup {
		t.Fatalf("decision = %+v, want rejection on the group layer", decision)
	}
	other, err := b.SubmitResponse("q", "r3", "B", 30)
	if err != nil {
		t.Fatalf("SubmitResponse for a free group failed: %v", err)
	}
	if !other.Admitted || other.Layer != "" {
		t.Fatalf("decision for a free group = %+v, want an admission with no layer", other)
	}
	if other.Reservation.State != impl.ReservationReserved {
		t.Fatalf("reservation state = %q, want %q", other.Reservation.State, impl.ReservationReserved)
	}
	info, err := b.ExplainReject("q", "A")
	if err != nil {
		t.Fatalf("ExplainReject failed: %v", err)
	}
	if info.Layer != impl.LayerGroup {
		t.Fatalf("reject info for group A = %+v, want the group layer", info)
	}
	info, err = b.ExplainReject("q", "B")
	if err != nil {
		t.Fatalf("ExplainReject for group B failed: %v", err)
	}
	if info.Layer != "" || info.TotalRemaining != 8 {
		t.Fatalf("reject info for group B = %+v, want room left on the total layer", info)
	}
}

func TestAdmittedSubmissionHoldsReservationNotUsage(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 2)
	decision, err := b.SubmitResponse("q", "r1", "G", 10)
	if err != nil {
		t.Fatalf("SubmitResponse failed: %v", err)
	}
	if !decision.Admitted {
		t.Fatalf("decision = %+v, want an admission", decision)
	}
	res := decision.Reservation
	if res.State != impl.ReservationReserved {
		t.Fatalf("reservation state = %q, want %q", res.State, impl.ReservationReserved)
	}
	if res.RespondentID != "r1" || res.Group != "G" || res.CreatedAt != 10 {
		t.Fatalf("reservation = %+v, want respondent r1 in group G created at 10", res)
	}
	if res.ExpiresAt != 110 {
		t.Fatalf("reservation expiry = %d, want 110 from ttl 100 and arrival 10", res.ExpiresAt)
	}
	state := mustState(t, b, "q")
	if state.TotalReserved != 1 || state.TotalUsed != 0 || state.TotalRemaining != 1 {
		t.Fatalf("quota state = %+v, want one reservation and no usage", state)
	}
	if state.WaitlistCount != 0 {
		t.Fatalf("waitlist count = %d, want 0", state.WaitlistCount)
	}
}

func TestCompleteTurnsReservationIntoUsage(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 2)
	res := mustReserve(t, b, "q", "G", 10)
	done := mustComplete(t, b, res.ID, 50)
	if done.State != impl.ReservationUsed {
		t.Fatalf("completed reservation state = %q, want %q", done.State, impl.ReservationUsed)
	}
	state := mustState(t, b, "q")
	if state.TotalUsed != 1 || state.TotalReserved != 0 || state.TotalRemaining != 1 {
		t.Fatalf("quota state = %+v, want one used unit", state)
	}
	if _, err := b.CompleteResponse(res.ID, 60); !errors.Is(err, impl.ErrReservationState) {
		t.Fatalf("second completion error = %v, want ErrReservationState", err)
	}
	group, err := b.GetGroupState("q", "G")
	if err != nil {
		t.Fatalf("GetGroupState failed: %v", err)
	}
	if group.Used != 1 || group.Reserved != 0 {
		t.Fatalf("group state = %+v, want one used unit in the group", group)
	}
}

func TestReleaseReturnsRoomAndIsIdempotent(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 2)
	res := mustReserve(t, b, "q", "G", 10)
	out, err := b.ReleaseReservation(res.ID, 20)
	if err != nil {
		t.Fatalf("ReleaseReservation failed: %v", err)
	}
	if !out.Released {
		t.Fatalf("release outcome = %+v, want Released true", out)
	}
	if out.Reservation.State != impl.ReservationReleased {
		t.Fatalf("released reservation state = %q, want %q", out.Reservation.State, impl.ReservationReleased)
	}
	state := mustState(t, b, "q")
	if state.TotalReserved != 0 || state.TotalRemaining != 2 {
		t.Fatalf("quota state after release = %+v, want the full limit back", state)
	}
	again, err := b.ReleaseReservation(res.ID, 30)
	if err != nil {
		t.Fatalf("second ReleaseReservation failed: %v", err)
	}
	if again.Released {
		t.Fatalf("second release outcome = %+v, want Released false", again)
	}
	if state := mustState(t, b, "q"); state.TotalRemaining != 2 {
		t.Fatalf("quota state after repeated release = %+v, want no extra room", state)
	}
}

func TestReleasePromotesWaitlistHeadInArrivalOrder(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 1)
	res := mustReserve(t, b, "q", "G", 0)
	w1 := mustJoin(t, b, "q", "w1", "G", 1)
	mustJoin(t, b, "q", "w2", "G", 2)
	mustJoin(t, b, "q", "w3", "G", 3)
	if w1.Seq != 1 || w1.State != impl.WaitQueued {
		t.Fatalf("first wait entry = %+v, want seq 1 queued", w1)
	}
	out, err := b.ReleaseReservation(res.ID, 10)
	if err != nil {
		t.Fatalf("ReleaseReservation failed: %v", err)
	}
	if !out.Released || out.Promoted.RespondentID != "w1" || out.Promoted.Seq != 1 {
		t.Fatalf("release outcome = %+v, want w1 promoted with seq 1", out)
	}
	if out.Promoted.State != impl.WaitPromoted {
		t.Fatalf("promoted entry state = %q, want %q", out.Promoted.State, impl.WaitPromoted)
	}
	state := mustState(t, b, "q")
	if state.TotalReserved != 1 || state.TotalUsed != 0 || state.TotalRemaining != 0 {
		t.Fatalf("quota state after promotion = %+v, want w1 holding the only slot", state)
	}
	waiting := b.ListWaitlist("q")
	if len(waiting) != 2 {
		t.Fatalf("waitlist length = %d, want the two remaining entries", len(waiting))
	}
	if waiting[0].RespondentID != "w2" || waiting[0].Seq != 2 || waiting[1].RespondentID != "w3" || waiting[1].Seq != 3 {
		t.Fatalf("remaining waitlist = %+v, want w2 then w3 with their original sequence", waiting)
	}
	held := b.ListReservations("q")
	if len(held) != 1 || held[0].RespondentID != "w1" || held[0].State != impl.ReservationReserved {
		t.Fatalf("reservations after promotion = %+v, want w1 holding a reserved slot", held)
	}
}

func TestDuplicateWaitlistJoinKeepsOnePosition(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 1)
	first := mustJoin(t, b, "q", "w1", "G", 1)
	second := mustJoin(t, b, "q", "w1", "G", 9)
	if second.Seq != first.Seq {
		t.Fatalf("second join seq = %d, want the original %d", second.Seq, first.Seq)
	}
	if waiting := b.ListWaitlist("q"); len(waiting) != 1 {
		t.Fatalf("waitlist length = %d, want one entry for one respondent", len(waiting))
	}
	mustOpenQuota(t, b, "q2", 1)
	if _, err := b.JoinWaitlist("q2", "w1", "G", 10); !errors.Is(err, impl.ErrWaitlistHeld) {
		t.Fatalf("cross quota join error = %v, want ErrWaitlistHeld", err)
	}
}

func TestExpiredReservationsReleaseAndPromote(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 1)
	mustReserve(t, b, "q", "G", 0)
	mustJoin(t, b, "q", "w1", "G", 1)
	if n, err := b.ExpireReservations(99); err != nil || n != 0 {
		t.Fatalf("ExpireReservations(99) = %d, %v; want 0, nil before expiry", n, err)
	}
	if state := mustState(t, b, "q"); state.TotalReserved != 1 {
		t.Fatalf("quota state before expiry = %+v, want the reservation still held", state)
	}
	n, err := b.ExpireReservations(100)
	if err != nil {
		t.Fatalf("ExpireReservations(100) failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("expired reservations = %d, want 1", n)
	}
	state := mustState(t, b, "q")
	if state.TotalReserved != 1 || state.TotalRemaining != 0 {
		t.Fatalf("quota state after expiry = %+v, want the waitlist head to take the slot", state)
	}
	if waiting := b.ListWaitlist("q"); len(waiting) != 0 {
		t.Fatalf("waitlist length = %d, want the head promoted out of the queue", len(waiting))
	}
}

func TestExplainRejectNamesLayer(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q1", 1)
	mustComplete(t, b, mustReserve(t, b, "q1", "G", 1).ID, 2)
	info, err := b.ExplainReject("q1", "G")
	if err != nil {
		t.Fatalf("ExplainReject failed: %v", err)
	}
	if info.Layer != impl.LayerTotal || info.TotalRemaining != 0 {
		t.Fatalf("reject info = %+v, want the total layer", info)
	}
	mustOpenQuota(t, b, "q2", 5)
	mustGroupLimit(t, b, "q2", "A", 1)
	mustReserve(t, b, "q2", "A", 3)
	info, err = b.ExplainReject("q2", "A")
	if err != nil {
		t.Fatalf("ExplainReject failed: %v", err)
	}
	if info.Layer != impl.LayerGroup || info.GroupRemaining != 0 || info.TotalRemaining != 4 {
		t.Fatalf("reject info = %+v, want the group layer with four units left overall", info)
	}
	if _, err := b.ExplainReject("ghost", "A"); !errors.Is(err, impl.ErrQuotaNotFound) {
		t.Fatalf("unknown quota error = %v, want ErrQuotaNotFound", err)
	}
}

func TestReserveQuotaReportsRejectingLayer(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q1", 1)
	mustComplete(t, b, mustReserve(t, b, "q1", "G", 1).ID, 2)
	_, err := b.ReserveQuota("q1", "G", 3)
	if !errors.Is(err, impl.ErrQuotaLayerFull) {
		t.Fatalf("exhausted reserve error = %v, want ErrQuotaLayerFull", err)
	}
	var layerErr *impl.QuotaLayerError
	if !errors.As(err, &layerErr) || layerErr.Layer != impl.LayerTotal {
		t.Fatalf("layer error = %+v, want the total layer", err)
	}
	mustOpenQuota(t, b, "q2", 5)
	mustGroupLimit(t, b, "q2", "A", 1)
	mustReserve(t, b, "q2", "A", 4)
	_, err = b.ReserveQuota("q2", "A", 5)
	if !errors.As(err, &layerErr) || layerErr.Layer != impl.LayerGroup {
		t.Fatalf("group layer error = %v, want the group layer", err)
	}
}

func TestSnapshotRestorePreservesQuotaAndWaitlist(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 2)
	mustComplete(t, b, mustReserve(t, b, "q", "G", 10).ID, 20)
	held := mustReserve(t, b, "q", "G", 30)
	mustJoin(t, b, "q", "w1", "G", 40)
	mustJoin(t, b, "q", "w2", "G", 50)
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBook(t, 100)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state := mustState(t, restored, "q")
	if state.TotalUsed != 1 || state.TotalReserved != 1 || state.TotalRemaining != 0 || state.WaitlistCount != 2 {
		t.Fatalf("restored quota state = %+v, want one used, one held and two waiting", state)
	}
	waiting := restored.ListWaitlist("q")
	if len(waiting) != 2 || waiting[0].Seq != 1 || waiting[1].Seq != 2 {
		t.Fatalf("restored waitlist = %+v, want seq 1 then 2", waiting)
	}
	out, err := restored.ReleaseReservation(held.ID, 60)
	if err != nil {
		t.Fatalf("release after restore failed: %v", err)
	}
	if out.Promoted.RespondentID != "w1" || out.Promoted.Seq != 1 {
		t.Fatalf("promotion after restore = %+v, want w1 first", out.Promoted)
	}
}

func TestReservationStateAndInputErrors(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 2)
	res := mustReserve(t, b, "q", "G", 10)
	mustComplete(t, b, res.ID, 20)
	if _, err := b.ReleaseReservation(res.ID, 30); !errors.Is(err, impl.ErrReservationState) {
		t.Fatalf("release of a used reservation error = %v, want ErrReservationState", err)
	}
	if _, err := b.CompleteResponse("ghost", 30); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("completion of an unknown reservation error = %v, want ErrReservationNotFound", err)
	}
	if _, err := b.ReleaseReservation("ghost", 30); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("release of an unknown reservation error = %v, want ErrReservationNotFound", err)
	}
	if _, err := b.SubmitResponse("q", "", "G", 40); !errors.Is(err, impl.ErrInvalidRespondent) {
		t.Fatalf("blank respondent error = %v, want ErrInvalidRespondent", err)
	}
}

func TestGroupLimitsAreIndependent(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 5)
	mustGroupLimit(t, b, "q", "A", 1)
	mustGroupLimit(t, b, "q", "B", 2)
	mustReserve(t, b, "q", "A", 1)
	if _, err := b.ReserveQuota("q", "A", 2); !errors.Is(err, impl.ErrQuotaLayerFull) {
		t.Fatalf("second group A reserve error = %v, want ErrQuotaLayerFull", err)
	}
	mustReserve(t, b, "q", "B", 3)
	mustReserve(t, b, "q", "B", 4)
	if _, err := b.ReserveQuota("q", "B", 5); !errors.Is(err, impl.ErrQuotaLayerFull) {
		t.Fatalf("third group B reserve error = %v, want ErrQuotaLayerFull", err)
	}
	groupA, err := b.GetGroupState("q", "A")
	if err != nil {
		t.Fatalf("GetGroupState A failed: %v", err)
	}
	if groupA.Limit != 1 || groupA.Reserved != 1 || groupA.Remaining != 0 {
		t.Fatalf("group A state = %+v, want its single slot reserved", groupA)
	}
	groupB, err := b.GetGroupState("q", "B")
	if err != nil {
		t.Fatalf("GetGroupState B failed: %v", err)
	}
	if groupB.Limit != 2 || groupB.Reserved != 2 || groupB.Remaining != 0 {
		t.Fatalf("group B state = %+v, want both slots reserved", groupB)
	}
	if state := mustState(t, b, "q"); state.TotalRemaining != 2 {
		t.Fatalf("total remaining = %d, want 2 shared units still free", state.TotalRemaining)
	}
}

func TestListReservationsShowsHeldAndUsedOnly(t *testing.T) {
	b := newBook(t, 100)
	mustOpenQuota(t, b, "q", 3)
	first := mustReserve(t, b, "q", "G", 10)
	second := mustReserve(t, b, "q", "G", 20)
	third := mustReserve(t, b, "q", "G", 30)
	mustComplete(t, b, first.ID, 40)
	if _, err := b.ReleaseReservation(third.ID, 50); err != nil {
		t.Fatalf("ReleaseReservation failed: %v", err)
	}
	held := b.ListReservations("q")
	if len(held) != 2 {
		t.Fatalf("reservation list length = %d, want the used and the held records", len(held))
	}
	if held[0].ID != first.ID || held[0].State != impl.ReservationUsed {
		t.Fatalf("first listed reservation = %+v, want the used record", held[0])
	}
	if held[1].ID != second.ID || held[1].State != impl.ReservationReserved {
		t.Fatalf("second listed reservation = %+v, want the held record", held[1])
	}
	if state := mustState(t, b, "q"); state.TotalUsed != 1 || state.TotalReserved != 1 {
		t.Fatalf("quota state = %+v, want one used and one held", state)
	}
}
