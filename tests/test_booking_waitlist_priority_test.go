package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-booking-07"
)

func mustJoin(t *testing.T, w *impl.WaitlistPriority, candidate string, tier int, expiresAt int64) impl.WaitlistEntry {
	t.Helper()
	entry, err := w.Join(candidate, tier, expiresAt)
	if err != nil {
		t.Fatalf("Join(%q,%d,%d) failed: %v", candidate, tier, expiresAt, err)
	}
	return entry
}

func mustRelease(t *testing.T, w *impl.WaitlistPriority, batchID string, seats int) impl.ReleaseBatch {
	t.Helper()
	batch, err := w.ReleaseSeat(batchID, seats)
	if err != nil {
		t.Fatalf("ReleaseSeat(%q,%d) failed: %v", batchID, seats, err)
	}
	return batch
}

func mustOffer(t *testing.T, w *impl.WaitlistPriority, batchID string, now int64) impl.Offer {
	t.Helper()
	offer, err := w.OfferNext(batchID, now)
	if err != nil {
		t.Fatalf("OfferNext(%q,%d) failed: %v", batchID, now, err)
	}
	return offer
}

func TestJoinAssignsSequenceAndState(t *testing.T) {
	w := impl.NewWaitlist()
	alice := mustJoin(t, w, "alice", 2, 1000)
	bob := mustJoin(t, w, "bob", 1, 2000)
	if alice.Seq != 1 || bob.Seq != 2 {
		t.Fatalf("sequences = %d,%d want 1,2", alice.Seq, bob.Seq)
	}
	if alice.State != impl.EntryStateQueued || bob.State != impl.EntryStateQueued {
		t.Fatalf("states = %q,%q want queued", alice.State, bob.State)
	}
	if alice.Candidate != "alice" || alice.Tier != 2 || alice.ExpiresAt != 1000 {
		t.Fatalf("alice entry = %+v", alice)
	}
	if bob.Candidate != "bob" || bob.Tier != 1 || bob.ExpiresAt != 2000 {
		t.Fatalf("bob entry = %+v", bob)
	}
}

func TestJoinRejectsInvalidAndDuplicateCandidates(t *testing.T) {
	w := impl.NewWaitlist()
	cases := []struct {
		name      string
		candidate string
		tier      int
		expiresAt int64
		want      error
	}{
		{"empty", "", 1, 10, impl.ErrInvalidCandidate},
		{"blank", "   ", 1, 10, impl.ErrInvalidCandidate},
		{"tier zero", "carol", 0, 10, impl.ErrInvalidTier},
		{"tier negative", "carol", -2, 10, impl.ErrInvalidTier},
		{"expiry zero", "carol", 1, 0, impl.ErrInvalidExpiry},
		{"expiry negative", "carol", 1, -5, impl.ErrInvalidExpiry},
	}
	for _, tc := range cases {
		_, err := w.Join(tc.candidate, tc.tier, tc.expiresAt)
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: error = %v want %v", tc.name, err, tc.want)
		}
	}
	mustJoin(t, w, "alice", 1, 1000)
	if _, err := w.Join("alice", 2, 2000); !errors.Is(err, impl.ErrDuplicateCandidate) {
		t.Fatalf("duplicate join error = %v want ErrDuplicateCandidate", err)
	}
	mustRelease(t, w, "batch-a", 1)
	if _, err := w.OfferNext("batch-a", 100); err != nil {
		t.Fatalf("OfferNext failed: %v", err)
	}
	if _, err := w.Join("alice", 1, 3000); !errors.Is(err, impl.ErrDuplicateCandidate) {
		t.Fatalf("join while holding offer error = %v want ErrDuplicateCandidate", err)
	}
}

func TestTierQuotaIsPerTierAndValidated(t *testing.T) {
	w := impl.NewWaitlist()
	if got := w.TierQuota(3); got != impl.UnlimitedQuota {
		t.Fatalf("unset quota = %d want %d", got, impl.UnlimitedQuota)
	}
	if err := w.SetTierQuota(2, 1); err != nil {
		t.Fatalf("SetTierQuota(2,1) failed: %v", err)
	}
	if err := w.SetTierQuota(1, 5); err != nil {
		t.Fatalf("SetTierQuota(1,5) failed: %v", err)
	}
	if got := w.TierQuota(2); got != 1 {
		t.Fatalf("tier 2 quota = %d want 1", got)
	}
	if got := w.TierQuota(1); got != 5 {
		t.Fatalf("tier 1 quota = %d want 5", got)
	}
	if err := w.SetTierQuota(2, impl.UnlimitedQuota); err != nil {
		t.Fatalf("reset quota failed: %v", err)
	}
	if got := w.TierQuota(2); got != impl.UnlimitedQuota {
		t.Fatalf("reset quota = %d want unlimited", got)
	}
	if err := w.SetTierQuota(0, 1); !errors.Is(err, impl.ErrInvalidTier) {
		t.Fatalf("tier zero error = %v want ErrInvalidTier", err)
	}
	if err := w.SetTierQuota(1, -2); !errors.Is(err, impl.ErrInvalidQuota) {
		t.Fatalf("quota -2 error = %v want ErrInvalidQuota", err)
	}
}

func TestQueueLimitRejectsExtraJoin(t *testing.T) {
	w := impl.NewWaitlist()
	if err := w.SetQueueLimit(2); err != nil {
		t.Fatalf("SetQueueLimit(2) failed: %v", err)
	}
	if err := w.SetQueueLimit(0); !errors.Is(err, impl.ErrInvalidQueueLimit) {
		t.Fatalf("SetQueueLimit(0) error = %v want ErrInvalidQueueLimit", err)
	}
	mustJoin(t, w, "alice", 1, 100)
	mustJoin(t, w, "bob", 1, 100)
	if _, err := w.Join("carol", 1, 100); !errors.Is(err, impl.ErrQueueFull) {
		t.Fatalf("third join error = %v want ErrQueueFull", err)
	}
}

func TestReleaseSeatOpensAndExtendsBatch(t *testing.T) {
	w := impl.NewWaitlist()
	batch := mustRelease(t, w, "batch-9", 3)
	if batch.BatchID != "batch-9" || batch.Seats != 3 || batch.Remaining != 3 || batch.State != impl.BatchStatePending {
		t.Fatalf("new batch = %+v", batch)
	}
	extended := mustRelease(t, w, "batch-9", 2)
	if extended.Seats != 5 || extended.Remaining != 5 || extended.State != impl.BatchStatePending {
		t.Fatalf("extended batch = %+v", extended)
	}
	if _, err := w.ReleaseSeat("", 1); !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("empty batch error = %v want ErrInvalidBatch", err)
	}
	if _, err := w.ReleaseSeat("batch-9", 0); !errors.Is(err, impl.ErrInvalidSeats) {
		t.Fatalf("zero seats error = %v want ErrInvalidSeats", err)
	}
	if _, err := w.ReleaseSeat("batch-9", impl.MaxBatchSeats+1); !errors.Is(err, impl.ErrInvalidSeats) {
		t.Fatalf("oversized batch error = %v want ErrInvalidSeats", err)
	}
	if stored, ok := w.Batch("batch-9"); !ok || stored.Seats != 5 {
		t.Fatalf("stored batch = %+v ok=%v", stored, ok)
	}
}

func TestOfferNextPrefersHighestTier(t *testing.T) {
	w := impl.NewWaitlist()
	mustJoin(t, w, "silver", 1, 1000)
	gold := mustJoin(t, w, "gold", 3, 1000)
	mustRelease(t, w, "batch-a", 5)
	offer := mustOffer(t, w, "batch-a", 100)
	if offer.Candidate != "gold" || offer.Tier != 3 || offer.Seq != gold.Seq {
		t.Fatalf("first offer = %+v want gold tier 3", offer)
	}
	if offer.State != impl.OfferStatePending || offer.BatchID != "batch-a" || offer.OfferID == 0 {
		t.Fatalf("offer fields = %+v", offer)
	}
}

func TestOfferNextKeepsFIFOWithinTier(t *testing.T) {
	w := impl.NewWaitlist()
	first := mustJoin(t, w, "first", 2, 1000)
	second := mustJoin(t, w, "second", 2, 1000)
	mustRelease(t, w, "batch-a", 5)
	one := mustOffer(t, w, "batch-a", 100)
	two := mustOffer(t, w, "batch-a", 100)
	if one.Seq != first.Seq || one.Candidate != "first" {
		t.Fatalf("first offer = %+v want seq %d", one, first.Seq)
	}
	if two.Seq != second.Seq || two.Candidate != "second" {
		t.Fatalf("second offer = %+v want seq %d", two, second.Seq)
	}
}

func TestTierQuotaSkipsExhaustedTier(t *testing.T) {
	w := impl.NewWaitlist()
	if err := w.SetTierQuota(2, 1); err != nil {
		t.Fatalf("SetTierQuota failed: %v", err)
	}
	mustJoin(t, w, "high-a", 2, 1000)
	mustJoin(t, w, "high-b", 2, 1000)
	mustJoin(t, w, "low-a", 1, 1000)
	mustRelease(t, w, "batch-a", 5)
	if got := mustOffer(t, w, "batch-a", 100); got.Tier != 2 || got.Candidate != "high-a" {
		t.Fatalf("first offer = %+v want high-a tier 2", got)
	}
	if got := mustOffer(t, w, "batch-a", 100); got.Tier != 1 || got.Candidate != "low-a" {
		t.Fatalf("second offer = %+v want low-a tier 1", got)
	}
}

func TestConsecutiveOffersYieldToLowerTier(t *testing.T) {
	w := impl.NewWaitlist()
	if err := w.SetRotationThreshold(2); err != nil {
		t.Fatalf("SetRotationThreshold(2) failed: %v", err)
	}
	if err := w.SetRotationThreshold(0); !errors.Is(err, impl.ErrInvalidRotation) {
		t.Fatalf("threshold zero error = %v want ErrInvalidRotation", err)
	}
	mustJoin(t, w, "high-a", 2, 1000)
	mustJoin(t, w, "high-b", 2, 1000)
	mustJoin(t, w, "high-c", 2, 1000)
	mustJoin(t, w, "low-a", 1, 1000)
	mustRelease(t, w, "batch-a", 6)
	tiers := make([]int, 0, 4)
	candidates := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		offer := mustOffer(t, w, "batch-a", 100)
		tiers = append(tiers, offer.Tier)
		candidates = append(candidates, offer.Candidate)
	}
	wantTiers := []int{2, 2, 1, 2}
	wantCandidates := []string{"high-a", "high-b", "low-a", "high-c"}
	for i := range wantTiers {
		if tiers[i] != wantTiers[i] {
			t.Fatalf("offer %d tier = %d want %d (all tiers %v)", i, tiers[i], wantTiers[i], tiers)
		}
		if candidates[i] != wantCandidates[i] {
			t.Fatalf("offer %d candidate = %q want %q (all %v)", i, candidates[i], wantCandidates[i], candidates)
		}
	}
}

func TestOfferConsumesRemainingSeat(t *testing.T) {
	w := impl.NewWaitlist()
	mustJoin(t, w, "alice", 1, 1000)
	mustJoin(t, w, "bob", 1, 1000)
	mustRelease(t, w, "batch-a", 1)
	if got := mustOffer(t, w, "batch-a", 100); got.Candidate != "alice" {
		t.Fatalf("offer = %+v want alice", got)
	}
	if _, err := w.OfferNext("batch-a", 100); !errors.Is(err, impl.ErrBatchExhausted) {
		t.Fatalf("second offer error = %v want ErrBatchExhausted", err)
	}
	if batch, ok := w.Batch("batch-a"); !ok || batch.Remaining != 0 {
		t.Fatalf("batch = %+v ok=%v want remaining 0", batch, ok)
	}
}

func TestAcceptOfferConvertsEntry(t *testing.T) {
	w := impl.NewWaitlist()
	entry := mustJoin(t, w, "alice", 1, 1000)
	mustRelease(t, w, "batch-a", 2)
	offer := mustOffer(t, w, "batch-a", 100)
	accepted, err := w.AcceptOffer(offer.OfferID, 100)
	if err != nil {
		t.Fatalf("AcceptOffer failed: %v", err)
	}
	if accepted.State != impl.OfferStateAccepted {
		t.Fatalf("offer state = %q want accepted", accepted.State)
	}
	stored, ok := w.Entry(entry.Seq)
	if !ok || stored.State != impl.EntryStateConverted {
		t.Fatalf("entry = %+v ok=%v want converted", stored, ok)
	}
	if batch, _ := w.Batch("batch-a"); batch.Remaining != 1 {
		t.Fatalf("remaining = %d want 1", batch.Remaining)
	}
	if _, err := w.AcceptOffer(offer.OfferID, 100); !errors.Is(err, impl.ErrOfferNotPending) {
		t.Fatalf("second accept error = %v want ErrOfferNotPending", err)
	}
}

func TestAcceptOfferRejectsExpiredDeadline(t *testing.T) {
	w := impl.NewWaitlist()
	if err := w.SetResponseWindow(10); err != nil {
		t.Fatalf("SetResponseWindow(10) failed: %v", err)
	}
	if err := w.SetResponseWindow(0); !errors.Is(err, impl.ErrInvalidResponse) {
		t.Fatalf("zero window error = %v want ErrInvalidResponse", err)
	}
	entry := mustJoin(t, w, "alice", 1, 1000)
	mustRelease(t, w, "batch-a", 1)
	offer := mustOffer(t, w, "batch-a", 100)
	if offer.ExpiresAt != 110 {
		t.Fatalf("offer expiry = %d want 110", offer.ExpiresAt)
	}
	if _, err := w.AcceptOffer(offer.OfferID, 110); !errors.Is(err, impl.ErrOfferExpired) {
		t.Fatalf("late accept error = %v want ErrOfferExpired", err)
	}
	stored, _ := w.Entry(entry.Seq)
	if stored.State != impl.EntryStateExpired {
		t.Fatalf("entry state = %q want expired", stored.State)
	}
	if batch, _ := w.Batch("batch-a"); batch.Remaining != 1 {
		t.Fatalf("remaining = %d want 1 after expiry", batch.Remaining)
	}
}

func TestDeclineOfferReturnsSeat(t *testing.T) {
	w := impl.NewWaitlist()
	entry := mustJoin(t, w, "alice", 1, 1000)
	mustJoin(t, w, "bob", 1, 1000)
	mustRelease(t, w, "batch-a", 1)
	offer := mustOffer(t, w, "batch-a", 100)
	declined, err := w.DeclineOffer(offer.OfferID)
	if err != nil {
		t.Fatalf("DeclineOffer failed: %v", err)
	}
	if declined.State != impl.OfferStateDeclined {
		t.Fatalf("offer state = %q want declined", declined.State)
	}
	if stored, _ := w.Entry(entry.Seq); stored.State != impl.EntryStateDeclined {
		t.Fatalf("entry state = %q want declined", stored.State)
	}
	if batch, _ := w.Batch("batch-a"); batch.Remaining != 1 {
		t.Fatalf("remaining = %d want 1 after decline", batch.Remaining)
	}
	if _, err := w.DeclineOffer(offer.OfferID); !errors.Is(err, impl.ErrOfferNotPending) {
		t.Fatalf("second decline error = %v want ErrOfferNotPending", err)
	}
	next := mustOffer(t, w, "batch-a", 100)
	if next.Candidate != "bob" {
		t.Fatalf("next offer = %+v want bob", next)
	}
}

func TestExpireEntriesRemovesQueuedEntries(t *testing.T) {
	w := impl.NewWaitlist()
	mustJoin(t, w, "alice", 1, 50)
	mustJoin(t, w, "bob", 1, 500)
	mustRelease(t, w, "batch-a", 5)
	if n := w.ExpireEntries(100); n != 1 {
		t.Fatalf("expired count = %d want 1", n)
	}
	if stored, ok := w.Entry(1); !ok || stored.State != impl.EntryStateExpired {
		t.Fatalf("alice = %+v ok=%v want expired", stored, ok)
	}
	queue := w.Queue(1)
	if len(queue) != 1 || queue[0].Candidate != "bob" {
		t.Fatalf("queue = %+v want only bob", queue)
	}
	if n := w.ExpireEntries(100); n != 0 {
		t.Fatalf("second expire count = %d want 0", n)
	}
	if offer := mustOffer(t, w, "batch-a", 100); offer.Candidate != "bob" {
		t.Fatalf("offer = %+v want bob", offer)
	}
}

func TestCloseBatchAndUnknownIDsRejected(t *testing.T) {
	w := impl.NewWaitlist()
	mustJoin(t, w, "alice", 1, 1000)
	mustRelease(t, w, "batch-a", 2)
	if err := w.CloseBatch("batch-a"); err != nil {
		t.Fatalf("CloseBatch failed: %v", err)
	}
	if batch, ok := w.Batch("batch-a"); !ok || batch.State != impl.BatchStateClosed {
		t.Fatalf("batch = %+v ok=%v want closed", batch, ok)
	}
	if _, err := w.OfferNext("batch-a", 100); !errors.Is(err, impl.ErrBatchClosed) {
		t.Fatalf("offer on closed batch error = %v want ErrBatchClosed", err)
	}
	if _, err := w.ReleaseSeat("batch-a", 1); !errors.Is(err, impl.ErrBatchClosed) {
		t.Fatalf("release on closed batch error = %v want ErrBatchClosed", err)
	}
	if err := w.CloseBatch("missing"); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("close missing error = %v want ErrBatchNotFound", err)
	}
	if _, err := w.AcceptOffer(42, 100); !errors.Is(err, impl.ErrOfferNotFound) {
		t.Fatalf("accept missing error = %v want ErrOfferNotFound", err)
	}
	if _, ok := w.Entry(42); ok {
		t.Fatalf("Entry(42) reported present")
	}
	if _, ok := w.Batch("missing"); ok {
		t.Fatalf("Batch(missing) reported present")
	}
}
