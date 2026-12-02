package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-dispatch-08"
)

var dispatchBase = time.Date(2026, 4, 10, 8, 0, 0, 0, time.UTC)

func mustPromise(t *testing.T, d *impl.DelayLiability, orderID string, at time.Time) {
	t.Helper()
	if err := d.RecordPromise(orderID, at); err != nil {
		t.Fatalf("RecordPromise(%q) failed: %v", orderID, err)
	}
}

func mustArrival(t *testing.T, d *impl.DelayLiability, orderID string, at time.Time) {
	t.Helper()
	if err := d.RecordArrival(orderID, at); err != nil {
		t.Fatalf("RecordArrival(%q) failed: %v", orderID, err)
	}
}

func mustForce(t *testing.T, d *impl.DelayLiability, orderID, windowID string, start, end time.Time) {
	t.Helper()
	if err := d.RegisterForceWindow(orderID, windowID, start, end); err != nil {
		t.Fatalf("RegisterForceWindow(%q, %q) failed: %v", orderID, windowID, err)
	}
	if err := d.ConfirmForce(orderID, windowID); err != nil {
		t.Fatalf("ConfirmForce(%q, %q) failed: %v", orderID, windowID, err)
	}
}

func mustJudge(t *testing.T, d *impl.DelayLiability, orderID string) impl.Verdict {
	t.Helper()
	verdict, err := d.CloseAndJudge(orderID)
	if err != nil {
		t.Fatalf("CloseAndJudge(%q) failed: %v", orderID, err)
	}
	return verdict
}

func TestRecordPromiseAndArrivalSetsDelay(t *testing.T) {
	d := impl.NewDelayCase("order-1", 30*time.Minute)
	mustPromise(t, d, "order-1", dispatchBase)
	mustArrival(t, d, "order-1", dispatchBase.Add(2*time.Hour))

	delay, err := d.DelayOf("order-1")
	if err != nil {
		t.Fatalf("DelayOf failed: %v", err)
	}
	if delay != 2*time.Hour {
		t.Fatalf("DelayOf = %v, want 2h", delay)
	}
}

func TestCloseWithoutArrivalRejected(t *testing.T) {
	d := impl.NewDelayCase("order-2", 30*time.Minute)
	mustPromise(t, d, "order-2", dispatchBase)

	if _, err := d.CloseAndJudge("order-2"); !errors.Is(err, impl.ErrIncompleteCase) {
		t.Fatalf("CloseAndJudge error = %v, want ErrIncompleteCase", err)
	}
	if _, ok := d.LiabilityOf("order-2"); ok {
		t.Fatalf("LiabilityOf returned a verdict for an incomplete case")
	}
}

func TestCloseWithoutPromiseRejected(t *testing.T) {
	d := impl.NewDelayCase("order-3", 30*time.Minute)
	mustArrival(t, d, "order-3", dispatchBase.Add(time.Hour))

	if _, err := d.CloseAndJudge("order-3"); !errors.Is(err, impl.ErrIncompleteCase) {
		t.Fatalf("CloseAndJudge error = %v, want ErrIncompleteCase", err)
	}
}

func TestOnTimeArrivalNotCarrier(t *testing.T) {
	d := impl.NewDelayCase("order-4", 30*time.Minute)
	mustPromise(t, d, "order-4", dispatchBase)
	mustArrival(t, d, "order-4", dispatchBase.Add(-10*time.Minute))

	verdict := mustJudge(t, d, "order-4")
	if verdict.Carrier {
		t.Fatalf("on-time arrival marked as carrier responsibility")
	}
	if verdict.Original != 0 || verdict.Effective != 0 {
		t.Fatalf("on-time verdict = %+v, want zero original and effective delay", verdict)
	}
}

func TestDelayWithinToleranceNotCarrier(t *testing.T) {
	d := impl.NewDelayCase("order-5", 30*time.Minute)
	mustPromise(t, d, "order-5", dispatchBase)
	mustArrival(t, d, "order-5", dispatchBase.Add(20*time.Minute))

	verdict := mustJudge(t, d, "order-5")
	if verdict.Original != 20*time.Minute {
		t.Fatalf("Original = %v, want 20m", verdict.Original)
	}
	if verdict.Deducted != 0 {
		t.Fatalf("Deducted = %v, want 0", verdict.Deducted)
	}
	if verdict.Effective != 20*time.Minute {
		t.Fatalf("Effective = %v, want 20m", verdict.Effective)
	}
	if verdict.Carrier {
		t.Fatalf("delay inside tolerance marked as carrier responsibility")
	}
}

func TestDelayBeyondToleranceCarrier(t *testing.T) {
	d := impl.NewDelayCase("order-6", 30*time.Minute)
	mustPromise(t, d, "order-6", dispatchBase)
	mustArrival(t, d, "order-6", dispatchBase.Add(2*time.Hour))

	verdict := mustJudge(t, d, "order-6")
	if !verdict.Carrier {
		t.Fatalf("two-hour delay not marked as carrier responsibility")
	}
	if verdict.Original != 2*time.Hour {
		t.Fatalf("Original = %v, want 2h", verdict.Original)
	}
	if verdict.Effective != 2*time.Hour {
		t.Fatalf("Effective = %v, want 2h", verdict.Effective)
	}
}

func TestUnconfirmedWindowNotDeducted(t *testing.T) {
	d := impl.NewDelayCase("order-7", 30*time.Minute)
	mustPromise(t, d, "order-7", dispatchBase)
	mustArrival(t, d, "order-7", dispatchBase.Add(2*time.Hour))
	if err := d.RegisterForceWindow("order-7", "force-1", dispatchBase.Add(30*time.Minute), dispatchBase.Add(90*time.Minute)); err != nil {
		t.Fatalf("RegisterForceWindow failed: %v", err)
	}

	verdict := mustJudge(t, d, "order-7")
	if verdict.Deducted != 0 {
		t.Fatalf("Deducted = %v, want 0 for an unconfirmed window", verdict.Deducted)
	}
	if verdict.Effective != 2*time.Hour {
		t.Fatalf("Effective = %v, want 2h", verdict.Effective)
	}
	if !verdict.Carrier {
		t.Fatalf("unconfirmed window exempted the carrier")
	}
}

func TestConfirmedWindowDeducted(t *testing.T) {
	d := impl.NewDelayCase("order-8", 30*time.Minute)
	mustPromise(t, d, "order-8", dispatchBase)
	mustArrival(t, d, "order-8", dispatchBase.Add(2*time.Hour))
	mustForce(t, d, "order-8", "force-1", dispatchBase.Add(30*time.Minute), dispatchBase.Add(90*time.Minute))

	verdict := mustJudge(t, d, "order-8")
	if verdict.Deducted != time.Hour {
		t.Fatalf("Deducted = %v, want 1h", verdict.Deducted)
	}
	if verdict.Effective != time.Hour {
		t.Fatalf("Effective = %v, want 1h", verdict.Effective)
	}
	if !verdict.Carrier {
		t.Fatalf("one-hour effective delay not marked as carrier responsibility")
	}
}

func TestOverlappingWindowsDeductOnce(t *testing.T) {
	d := impl.NewDelayCase("order-9", 30*time.Minute)
	mustPromise(t, d, "order-9", dispatchBase)
	mustArrival(t, d, "order-9", dispatchBase.Add(2*time.Hour))
	mustForce(t, d, "order-9", "force-1", dispatchBase.Add(30*time.Minute), dispatchBase.Add(90*time.Minute))
	mustForce(t, d, "order-9", "force-2", dispatchBase.Add(60*time.Minute), dispatchBase.Add(120*time.Minute))

	verdict := mustJudge(t, d, "order-9")
	if verdict.Deducted != 90*time.Minute {
		t.Fatalf("Deducted = %v, want 90m for the window union", verdict.Deducted)
	}
	if verdict.Effective != 30*time.Minute {
		t.Fatalf("Effective = %v, want 30m", verdict.Effective)
	}
	if verdict.Carrier {
		t.Fatalf("effective delay equal to tolerance marked as carrier responsibility")
	}
}

func TestUnionWindowsMergesOverlap(t *testing.T) {
	d := impl.NewDelayCase("order-10", 30*time.Minute)
	mustForce(t, d, "order-10", "force-1", dispatchBase.Add(30*time.Minute), dispatchBase.Add(90*time.Minute))
	mustForce(t, d, "order-10", "force-2", dispatchBase.Add(60*time.Minute), dispatchBase.Add(120*time.Minute))

	windows, err := d.UnionWindows("order-10")
	if err != nil {
		t.Fatalf("UnionWindows failed: %v", err)
	}
	if len(windows) != 1 {
		t.Fatalf("len(UnionWindows) = %d, want 1 merged window", len(windows))
	}
	if !windows[0].Start.Equal(dispatchBase.Add(30*time.Minute)) || !windows[0].End.Equal(dispatchBase.Add(120*time.Minute)) {
		t.Fatalf("merged window = [%v, %v)", windows[0].Start, windows[0].End)
	}
}

func TestUnionWindowsKeepsDisjoint(t *testing.T) {
	d := impl.NewDelayCase("order-11", 30*time.Minute)
	mustForce(t, d, "order-11", "force-1", dispatchBase.Add(10*time.Minute), dispatchBase.Add(20*time.Minute))
	mustForce(t, d, "order-11", "force-2", dispatchBase.Add(50*time.Minute), dispatchBase.Add(70*time.Minute))

	windows, err := d.UnionWindows("order-11")
	if err != nil {
		t.Fatalf("UnionWindows failed: %v", err)
	}
	if len(windows) != 2 {
		t.Fatalf("len(UnionWindows) = %d, want 2 windows", len(windows))
	}
	if !windows[0].Start.Equal(dispatchBase.Add(10*time.Minute)) || !windows[0].End.Equal(dispatchBase.Add(20*time.Minute)) {
		t.Fatalf("first window = [%v, %v)", windows[0].Start, windows[0].End)
	}
	if !windows[1].Start.Equal(dispatchBase.Add(50*time.Minute)) || !windows[1].End.Equal(dispatchBase.Add(70*time.Minute)) {
		t.Fatalf("second window = [%v, %v)", windows[1].Start, windows[1].End)
	}
}

func TestRegisterWindowRejectsReversedRange(t *testing.T) {
	d := impl.NewDelayCase("order-12", 30*time.Minute)

	err := d.RegisterForceWindow("order-12", "force-bad", dispatchBase.Add(2*time.Hour), dispatchBase.Add(time.Hour))
	if !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("RegisterForceWindow error = %v, want ErrInvalidWindow", err)
	}
	if _, ok := d.ForceWindowOf("order-12", "force-bad"); ok {
		t.Fatalf("invalid window was stored")
	}
}

func TestConfirmUnknownWindowRejected(t *testing.T) {
	d := impl.NewDelayCase("order-13", 30*time.Minute)

	err := d.ConfirmForce("order-13", "force-missing")
	if !errors.Is(err, impl.ErrWindowNotFound) {
		t.Fatalf("ConfirmForce error = %v, want ErrWindowNotFound", err)
	}
}

func TestOpenReviewKeepsVerdict(t *testing.T) {
	d := impl.NewDelayCase("order-14", 30*time.Minute)
	mustPromise(t, d, "order-14", dispatchBase)
	mustArrival(t, d, "order-14", dispatchBase.Add(2*time.Hour))
	original := mustJudge(t, d, "order-14")

	if err := d.OpenReview("order-14", "review-1", "traffic jam"); err != nil {
		t.Fatalf("OpenReview failed: %v", err)
	}
	current, ok := d.LiabilityOf("order-14")
	if !ok {
		t.Fatalf("LiabilityOf lost the verdict after opening a review")
	}
	if current != original {
		t.Fatalf("verdict changed after opening a review: got %+v, want %+v", current, original)
	}
	review, ok := d.ReviewOf("order-14", "review-1")
	if !ok {
		t.Fatalf("ReviewOf did not find the review ticket")
	}
	if review.Status != impl.ReviewPending {
		t.Fatalf("review status = %q, want %q", review.Status, impl.ReviewPending)
	}
	if review.Reason != "traffic jam" {
		t.Fatalf("review reason = %q, want %q", review.Reason, "traffic jam")
	}
}

func TestConcurrentCloseJudgesOnce(t *testing.T) {
	d := impl.NewDelayCase("order-15", 30*time.Minute)
	mustPromise(t, d, "order-15", dispatchBase)
	mustArrival(t, d, "order-15", dispatchBase.Add(2*time.Hour))

	var wg sync.WaitGroup
	var mu sync.Mutex
	closed := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := d.CloseAndJudge("order-15")
			if err == nil {
				mu.Lock()
				closed++
				mu.Unlock()
				return
			}
			if !errors.Is(err, impl.ErrAlreadyClosed) {
				t.Errorf("unexpected CloseAndJudge error: %v", err)
			}
		}()
	}
	wg.Wait()

	if closed != 1 {
		t.Fatalf("successful closes = %d, want 1", closed)
	}
	verdict, ok := d.LiabilityOf("order-15")
	if !ok {
		t.Fatalf("LiabilityOf missing after close")
	}
	if !verdict.Carrier {
		t.Fatalf("verdict = %+v, want carrier responsibility", verdict)
	}
}
