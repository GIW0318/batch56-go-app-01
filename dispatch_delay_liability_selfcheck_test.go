package task

import (
	"errors"
	"sync"
	"testing"
	"time"
)

var selfcheckBase = time.Date(2026, 4, 10, 8, 0, 0, 0, time.UTC)

// Concurrent register/confirm/close/review on one order must serialize and
// settle exactly one verdict.
func TestSelfcheckConcurrentSettlesOneVerdict(t *testing.T) {
	d := NewDelayCase("self-1", 30*time.Minute)
	if err := d.RecordPromise("self-1", selfcheckBase); err != nil {
		t.Fatalf("RecordPromise failed: %v", err)
	}
	if err := d.RecordArrival("self-1", selfcheckBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("RecordArrival failed: %v", err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	closed := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := d.CloseAndJudge("self-1"); err == nil {
				mu.Lock()
				closed++
				mu.Unlock()
			} else if !errors.Is(err, ErrAlreadyClosed) {
				t.Errorf("unexpected CloseAndJudge error: %v", err)
			}
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = d.OpenReview("self-1", "review-x", "concurrent appeal")
		}()
	}
	wg.Wait()

	if closed != 1 {
		t.Fatalf("successful closes = %d, want 1", closed)
	}
	if history := d.VerdictHistory("self-1"); len(history) != 1 {
		t.Fatalf("verdict versions = %d, want exactly 1 settled conclusion", len(history))
	}
}

// Overlapping confirmed windows deduct once via the union; parts outside the
// promise-to-arrival interval never count.
func TestSelfcheckWindowUnionClipsToServiceInterval(t *testing.T) {
	d := NewDelayCase("self-2", 30*time.Minute)
	if err := d.RecordPromise("self-2", selfcheckBase); err != nil {
		t.Fatalf("RecordPromise failed: %v", err)
	}
	if err := d.RecordArrival("self-2", selfcheckBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("RecordArrival failed: %v", err)
	}
	// Starts 30m before the promise: only the part inside counts.
	if err := d.RegisterForceWindow("self-2", "w1", selfcheckBase.Add(-30*time.Minute), selfcheckBase.Add(45*time.Minute)); err != nil {
		t.Fatalf("RegisterForceWindow w1 failed: %v", err)
	}
	// Overlaps w1 and extends past the arrival: tail is clipped.
	if err := d.RegisterForceWindow("self-2", "w2", selfcheckBase.Add(30*time.Minute), selfcheckBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("RegisterForceWindow w2 failed: %v", err)
	}
	// Registered but never confirmed: must not deduct.
	if err := d.RegisterForceWindow("self-2", "w3", selfcheckBase, selfcheckBase.Add(time.Hour)); err != nil {
		t.Fatalf("RegisterForceWindow w3 failed: %v", err)
	}
	for _, id := range []string{"w1", "w2"} {
		if err := d.ConfirmForce("self-2", id); err != nil {
			t.Fatalf("ConfirmForce %s failed: %v", id, err)
		}
	}
	// Re-confirming is idempotent and must not change the union.
	if err := d.ConfirmForce("self-2", "w1"); err != nil {
		t.Fatalf("re-confirm failed: %v", err)
	}

	windows, err := d.UnionWindows("self-2")
	if err != nil {
		t.Fatalf("UnionWindows failed: %v", err)
	}
	if len(windows) != 1 {
		t.Fatalf("len(UnionWindows) = %d, want 1 merged window", len(windows))
	}
	if !windows[0].Start.Equal(selfcheckBase.Add(-30*time.Minute)) || !windows[0].End.Equal(selfcheckBase.Add(3*time.Hour)) {
		t.Fatalf("merged window = [%v, %v)", windows[0].Start, windows[0].End)
	}

	verdict, err := d.CloseAndJudge("self-2")
	if err != nil {
		t.Fatalf("CloseAndJudge failed: %v", err)
	}
	if verdict.Deducted != 2*time.Hour {
		t.Fatalf("Deducted = %v, want 2h (union clipped to service interval)", verdict.Deducted)
	}
	if verdict.Effective != 0 {
		t.Fatalf("Effective = %v, want 0", verdict.Effective)
	}
	if verdict.Carrier {
		t.Fatalf("fully deducted delay marked as carrier responsibility")
	}
}

// A resolved review appends a new verdict version; the original stays in
// history and deductions never change during review.
func TestSelfcheckReviewVersionsKeepHistory(t *testing.T) {
	d := NewDelayCase("self-3", 30*time.Minute)
	if err := d.RecordPromise("self-3", selfcheckBase); err != nil {
		t.Fatalf("RecordPromise failed: %v", err)
	}
	if err := d.RecordArrival("self-3", selfcheckBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("RecordArrival failed: %v", err)
	}
	original, err := d.CloseAndJudge("self-3")
	if err != nil {
		t.Fatalf("CloseAndJudge failed: %v", err)
	}
	if !original.Carrier {
		t.Fatalf("original verdict = %+v, want carrier responsibility", original)
	}

	if err := d.OpenReview("self-3", "review-1", "elevated traffic"); err != nil {
		t.Fatalf("OpenReview failed: %v", err)
	}
	// While the review is pending the settled verdict must not move.
	current, ok := d.LiabilityOf("self-3")
	if !ok || current != original {
		t.Fatalf("verdict moved during pending review: %+v", current)
	}

	overturned, err := d.ResolveReview("self-3", "review-1", false)
	if err != nil {
		t.Fatalf("ResolveReview failed: %v", err)
	}
	if overturned.Carrier {
		t.Fatalf("overturned verdict still carrier responsibility")
	}
	if overturned.Original != original.Original || overturned.Deducted != original.Deducted || overturned.Effective != original.Effective {
		t.Fatalf("review changed deduction amounts: %+v vs %+v", overturned, original)
	}

	history := d.VerdictHistory("self-3")
	if len(history) != 2 {
		t.Fatalf("verdict versions = %d, want 2", len(history))
	}
	if history[0] != original {
		t.Fatalf("original verdict not preserved in history: %+v", history[0])
	}
	latest, ok := d.LiabilityOf("self-3")
	if !ok || latest != overturned {
		t.Fatalf("LiabilityOf = %+v, want the overturned version %+v", latest, overturned)
	}
	review, ok := d.ReviewOf("self-3", "review-1")
	if !ok || review.Status != ReviewResolved {
		t.Fatalf("review status = %+v, want resolved", review)
	}
}
