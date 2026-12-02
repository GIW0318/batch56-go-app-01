// Package selfcheck contains the agent-added acceptance self-checks for
// batch56-go-app-onboarding-08. The canonical suite lives in ../tests and must
// remain unchanged; these checks exercise the two recovery gaps called out in
// the task brief (snapshot restore and mid-compensation failure) plus the
// late-success receipt and concurrency serialization rules.
package selfcheck

import (
	"bytes"
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-onboarding-08"
)

// scExhaust drives the standard retry loop until every listed failed package
// has reached the limit and moved to pending compensation.
func scExhaust(t *testing.T, rec *impl.OnboardingProvisionRecovery, failed []string, maxAttempts int) {
	t.Helper()

	first, err := rec.RetryFailed(maxAttempts)
	if err != nil {
		t.Fatalf("first RetryFailed(%d) failed: %v", maxAttempts, err)
	}
	if len(first) != len(failed) {
		t.Fatalf("first RetryFailed = %v, want %v", first, failed)
	}
	for _, name := range failed {
		if err := rec.Provision(name, false); err != nil {
			t.Fatalf("Provision(%q, false) failed: %v", name, err)
		}
	}
	second, err := rec.RetryFailed(maxAttempts)
	if err != nil {
		t.Fatalf("second RetryFailed(%d) failed: %v", maxAttempts, err)
	}
	if len(second) != 0 {
		t.Fatalf("second RetryFailed = %v, want an empty retry list", second)
	}
}

func scStatus(t *testing.T, rec *impl.OnboardingProvisionRecovery, name string) impl.CapabilityStatus {
	t.Helper()
	status, ok := rec.CapabilityOf(name)
	if !ok {
		t.Fatalf("CapabilityOf(%q) not found", name)
	}
	return status
}

// scAssertCompensationRejected records that a repeated/late compensation action
// is refused by the order or phase guard and therefore cannot duplicate work.
func scAssertCompensationRejected(t *testing.T, rec *impl.OnboardingProvisionRecovery, name string) {
	t.Helper()
	err := rec.Compensate(name, true)
	if err == nil {
		t.Fatalf("Compensate(%q) was accepted after compensation finished; duplicate compensation", name)
	}
	if !errors.Is(err, impl.ErrCompensationOrder) && !errors.Is(err, impl.ErrNotCompensating) {
		t.Fatalf("Compensate(%q) err = %v want ErrCompensationOrder or ErrNotCompensating", name, err)
	}
}

// TestSelfCheckSnapshotRestoreNoDuplicateCompensation is the requested snapshot
// self-check: a snapshot taken halfway through reverse-order compensation must
// restore item-for-item, and the restored instance must finish only the
// remaining queue without ever compensating the already-done package again.
func TestSelfCheckSnapshotRestoreNoDuplicateCompensation(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-self-snapshot")
	if err := rec.PlanCapabilities([]string{"pkg-a", "pkg-b", "pkg-c"}); err != nil {
		t.Fatalf("PlanCapabilities: %v", err)
	}
	if err := rec.Provision("pkg-a", true); err != nil {
		t.Fatalf("Provision pkg-a: %v", err)
	}
	if err := rec.Provision("pkg-b", false); err != nil {
		t.Fatalf("Provision pkg-b: %v", err)
	}
	if err := rec.Provision("pkg-c", false); err != nil {
		t.Fatalf("Provision pkg-c: %v", err)
	}
	scExhaust(t, rec, []string{"pkg-b", "pkg-c"}, 2)

	if err := rec.BeginCompensation(); err != nil {
		t.Fatalf("BeginCompensation: %v", err)
	}
	if next, ok := rec.NextCompensation(); !ok || next != "pkg-c" {
		t.Fatalf("NextCompensation before snapshot = %q,%v want pkg-c,true", next, ok)
	}
	if err := rec.Compensate("pkg-c", true); err != nil {
		t.Fatalf("Compensate(pkg-c, true): %v", err)
	}

	data, err := rec.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	restored := impl.NewOnboardingProvisionRecovery("app-self-snapshot")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	if got := restored.Capabilities(); !reflect.DeepEqual(got, []string{"pkg-a", "pkg-b", "pkg-c"}) {
		t.Fatalf("restored Capabilities = %v", got)
	}
	if got := restored.RecoveryState(); got != impl.OnboardingCompensating {
		t.Fatalf("restored state = %q want %q", got, impl.OnboardingCompensating)
	}
	if next, ok := restored.NextCompensation(); !ok || next != "pkg-b" {
		t.Fatalf("restored NextCompensation = %q,%v want pkg-b,true", next, ok)
	}
	wantStatus := map[string]impl.CapabilityStatus{
		"pkg-a": {Name: "pkg-a", State: impl.CapProvisioned, Attempts: 1},
		"pkg-b": {Name: "pkg-b", State: impl.CapPendingCompensation, Attempts: 2},
		"pkg-c": {Name: "pkg-c", State: impl.CapCompensated, Attempts: 2},
	}
	for name, want := range wantStatus {
		if got := scStatus(t, restored, name); got != want {
			t.Fatalf("restored %s status = %+v want %+v", name, got, want)
		}
	}

	// The image must serialize identically after restore (states, attempts, queue).
	dataAgain, err := restored.Snapshot()
	if err != nil {
		t.Fatalf("restored Snapshot: %v", err)
	}
	if !bytes.Equal(data, dataAgain) {
		t.Fatalf("snapshot bytes differ after restore:\nbefore: %s\nafter:  %s", data, dataAgain)
	}

	// Re-driving the already-compensated head is an order violation and must
	// not create a second compensation effect.
	if err := restored.Compensate("pkg-c", true); !errors.Is(err, impl.ErrCompensationOrder) {
		t.Fatalf("repeat Compensate(pkg-c) err = %v want ErrCompensationOrder", err)
	}
	if got := scStatus(t, restored, "pkg-c").State; got != impl.CapCompensated {
		t.Fatalf("pkg-c state after repeat = %q want compensated", got)
	}
	if next, ok := restored.NextCompensation(); !ok || next != "pkg-b" {
		t.Fatalf("queue changed after rejected repeat: %q,%v", next, ok)
	}

	// Idempotency keys stay stable and action/package independent after restore.
	if key := restored.CompensationKey("pkg-c"); key == "" || key != restored.CompensationKey("pkg-c") {
		t.Fatalf("compensation key for pkg-c unstable: %q", key)
	}
	if restored.CompensationKey("pkg-c") == restored.ProvisionKey("pkg-c") {
		t.Fatalf("provision/compensation keys collide for pkg-c")
	}
	if restored.CompensationKey("pkg-b") == restored.CompensationKey("pkg-c") {
		t.Fatalf("different packages share compensation key")
	}

	// Finish the single remaining queue item exactly once.
	if err := restored.Compensate("pkg-b", true); err != nil {
		t.Fatalf("final Compensate(pkg-b): %v", err)
	}
	if got := restored.RecoveryState(); got != impl.OnboardingCompensated {
		t.Fatalf("final state = %q want %q", got, impl.OnboardingCompensated)
	}
	if _, ok := restored.NextCompensation(); ok {
		t.Fatal("compensation queue not empty after full completion")
	}
	if allowed, err := restored.AllowResubmit(); err != nil || !allowed {
		t.Fatalf("AllowResubmit after completed compensation = %v,%v want true,nil", allowed, err)
	}
	scAssertCompensationRejected(t, restored, "pkg-b")
	scAssertCompensationRejected(t, restored, "pkg-c")
	if got := scStatus(t, restored, "pkg-b").State; got != impl.CapCompensated {
		t.Fatalf("pkg-b state after post-completion calls = %q want compensated", got)
	}
}

// TestSelfCheckMidCompensationFailureRecovery is the requested mid-failure
// self-check: a failed compensation action fans the remaining queue into manual
// handling while preserving already-compensated packages; the freeze survives a
// snapshot/restore; human release then restarts the original list from the
// first package with fresh attempt counters and never reopens/recompensates the
// compensated package.
func TestSelfCheckMidCompensationFailureRecovery(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-self-manual")
	if err := rec.PlanCapabilities([]string{"pkg-a", "pkg-b", "pkg-c"}); err != nil {
		t.Fatalf("PlanCapabilities: %v", err)
	}
	for _, name := range []string{"pkg-a", "pkg-b", "pkg-c"} {
		if err := rec.Provision(name, false); err != nil {
			t.Fatalf("Provision(%q,false): %v", name, err)
		}
	}
	scExhaust(t, rec, []string{"pkg-a", "pkg-b", "pkg-c"}, 2)

	if err := rec.BeginCompensation(); err != nil {
		t.Fatalf("BeginCompensation: %v", err)
	}
	if err := rec.Compensate("pkg-c", true); err != nil {
		t.Fatalf("Compensate(pkg-c, true): %v", err)
	}

	// A failed compensation outcome is a recorded result, not a call error.
	if err := rec.Compensate("pkg-b", false); err != nil {
		t.Fatalf("Compensate(pkg-b, false) returned error: %v", err)
	}
	if got := rec.RecoveryState(); got != impl.OnboardingManual {
		t.Fatalf("state after comp failure = %q want %q", got, impl.OnboardingManual)
	}
	if got := scStatus(t, rec, "pkg-c").State; got != impl.CapCompensated {
		t.Fatalf("already compensated pkg-c = %q, must stay compensated", got)
	}
	if got := scStatus(t, rec, "pkg-b").State; got != impl.CapManual {
		t.Fatalf("failed pkg-b = %q want manual", got)
	}
	if got := scStatus(t, rec, "pkg-a").State; got != impl.CapManual {
		t.Fatalf("still-queued pkg-a = %q want manual", got)
	}
	if _, ok := rec.NextCompensation(); ok {
		t.Fatal("manual state must not expose a residual compensation item")
	}
	if allowed, err := rec.AllowResubmit(); err != nil || allowed {
		t.Fatalf("AllowResubmit in manual = %v,%v want false,nil", allowed, err)
	}

	// The freeze blocks every recovery entry point until human release.
	if err := rec.Compensate("pkg-a", true); !errors.Is(err, impl.ErrManualFrozen) {
		t.Fatalf("Compensate while frozen err = %v want ErrManualFrozen", err)
	}
	if _, err := rec.RetryFailed(2); !errors.Is(err, impl.ErrManualFrozen) {
		t.Fatalf("RetryFailed while frozen err = %v want ErrManualFrozen", err)
	}
	if err := rec.Provision("pkg-a", true); !errors.Is(err, impl.ErrManualFrozen) {
		t.Fatalf("Provision while frozen err = %v want ErrManualFrozen", err)
	}
	if err := rec.BeginCompensation(); !errors.Is(err, impl.ErrManualFrozen) {
		t.Fatalf("BeginCompensation while frozen err = %v want ErrManualFrozen", err)
	}

	// The manual image survives snapshot/restore with no resurrected queue.
	manualData, err := rec.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot manual: %v", err)
	}
	restored := impl.NewOnboardingProvisionRecovery("app-self-manual")
	if err := restored.Restore(manualData); err != nil {
		t.Fatalf("Restore manual snapshot: %v", err)
	}
	if got := restored.RecoveryState(); got != impl.OnboardingManual {
		t.Fatalf("restored manual state = %q want manual", got)
	}
	if _, ok := restored.NextCompensation(); ok {
		t.Fatal("restored manual snapshot resurrected a compensation queue")
	}
	if got := scStatus(t, restored, "pkg-c").State; got != impl.CapCompensated {
		t.Fatalf("restored pkg-c = %q want compensated", got)
	}
	if err := restored.Compensate("pkg-c", true); !errors.Is(err, impl.ErrManualFrozen) {
		t.Fatalf("restored Compensate while frozen err = %v want ErrManualFrozen", err)
	}

	// Human release opens the channel; the original list is re-walked from the
	// first package with fresh attempt counters and compensated pkg-c is skipped.
	if err := restored.ReleaseManual(); err != nil {
		t.Fatalf("ReleaseManual: %v", err)
	}
	if allowed, err := restored.AllowResubmit(); err != nil || !allowed {
		t.Fatalf("AllowResubmit after release = %v,%v want true,nil", allowed, err)
	}
	for _, name := range restored.Capabilities() {
		if scStatus(t, restored, name).State == impl.CapCompensated {
			continue // already compensated packages are never reopened
		}
		if err := restored.Provision(name, true); err != nil {
			t.Fatalf("resubmit Provision(%q): %v", name, err)
		}
	}
	if got := scStatus(t, restored, "pkg-a"); got.State != impl.CapProvisioned || got.Attempts != 1 {
		t.Fatalf("pkg-a after fresh resubmit = %+v want provisioned attempts 1", got)
	}
	if got := scStatus(t, restored, "pkg-b"); got.State != impl.CapProvisioned || got.Attempts != 1 {
		t.Fatalf("pkg-b after fresh resubmit = %+v want provisioned attempts 1", got)
	}
	if got := scStatus(t, restored, "pkg-c"); got.State != impl.CapCompensated || got.Attempts != 2 {
		t.Fatalf("pkg-c must remain compensated with old provision attempts: %+v", got)
	}
	if got := restored.RecoveryState(); got != impl.OnboardingProvisioned {
		t.Fatalf("final state after sanctioned resubmit = %q want %q", got, impl.OnboardingProvisioned)
	}
	if _, ok := restored.NextCompensation(); ok {
		t.Fatal("resubmit must not leave a compensation queue")
	}
	if err := restored.Compensate("pkg-c", true); !errors.Is(err, impl.ErrNotCompensating) {
		t.Fatalf("post-resubmit Compensate(pkg-c) err = %v want ErrNotCompensating (no duplicate compensation)", err)
	}
}

// TestSelfCheckLateSuccessAfterLimitBeforeCompensation verifies requirement 5:
// a success receipt arriving after the retry ceiling but before compensation
// starts belongs to the original package, creates no second record and removes
// the package from the compensation scope.
func TestSelfCheckLateSuccessAfterLimitBeforeCompensation(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-self-late")
	if err := rec.PlanCapabilities([]string{"pkg-a", "pkg-b"}); err != nil {
		t.Fatalf("PlanCapabilities: %v", err)
	}
	if err := rec.Provision("pkg-a", true); err != nil {
		t.Fatalf("Provision pkg-a: %v", err)
	}
	if err := rec.Provision("pkg-b", false); err != nil {
		t.Fatalf("Provision pkg-b: %v", err)
	}
	scExhaust(t, rec, []string{"pkg-b"}, 2)

	if got := scStatus(t, rec, "pkg-b"); got.State != impl.CapPendingCompensation || got.Attempts != 2 {
		t.Fatalf("pkg-b after exhaustion = %+v want pending_compensation attempts 2", got)
	}

	if err := rec.Provision("pkg-b", true); err != nil {
		t.Fatalf("late success Provision(pkg-b,true): %v", err)
	}
	if got := scStatus(t, rec, "pkg-b"); got.State != impl.CapProvisioned {
		t.Fatalf("late receipt state = %q want provisioned", got.State)
	}
	if got := scStatus(t, rec, "pkg-b"); got.Attempts != 2 {
		t.Fatalf("late receipt must not add an attempt: got %d want 2", got.Attempts)
	}
	if got := rec.RecoveryState(); got != impl.OnboardingProvisioned {
		t.Fatalf("state after late success = %q want provisioned", got)
	}
	if err := rec.BeginCompensation(); !errors.Is(err, impl.ErrNothingToCompensate) {
		t.Fatalf("BeginCompensation after late success err = %v want ErrNothingToCompensate", err)
	}
	if err := rec.Provision("pkg-b", true); !errors.Is(err, impl.ErrAlreadyProvisioned) {
		t.Fatalf("duplicate late success err = %v want ErrAlreadyProvisioned", err)
	}
	if got := scStatus(t, rec, "pkg-b"); got.Attempts != 2 {
		t.Fatalf("duplicate success changed attempts to %d", got.Attempts)
	}
}

// TestSelfCheckActionsBeforePlan verifies the ErrNotPlanned gate and unknown
// capability handling for every entry point.
func TestSelfCheckActionsBeforePlan(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-self-unplanned")

	if err := rec.Provision("pkg-a", true); !errors.Is(err, impl.ErrNotPlanned) {
		t.Fatalf("Provision before plan err = %v want ErrNotPlanned", err)
	}
	if _, err := rec.RetryFailed(2); !errors.Is(err, impl.ErrNotPlanned) {
		t.Fatalf("RetryFailed before plan err = %v want ErrNotPlanned", err)
	}
	if err := rec.MarkRetained("pkg-a"); !errors.Is(err, impl.ErrNotPlanned) {
		t.Fatalf("MarkRetained before plan err = %v want ErrNotPlanned", err)
	}
	if err := rec.BeginCompensation(); !errors.Is(err, impl.ErrNotPlanned) {
		t.Fatalf("BeginCompensation before plan err = %v want ErrNotPlanned", err)
	}
	if err := rec.Compensate("pkg-a", true); !errors.Is(err, impl.ErrNotPlanned) {
		t.Fatalf("Compensate before plan err = %v want ErrNotPlanned", err)
	}
	if _, err := rec.AllowResubmit(); !errors.Is(err, impl.ErrNotPlanned) {
		t.Fatalf("AllowResubmit before plan err = %v want ErrNotPlanned", err)
	}
	if err := rec.ReleaseManual(); !errors.Is(err, impl.ErrNotPlanned) {
		t.Fatalf("ReleaseManual before plan err = %v want ErrNotPlanned", err)
	}
	if err := rec.Restore([]byte("{not-json")); err == nil {
		t.Fatal("Restore of garbage data must fail")
	}

	if err := rec.PlanCapabilities([]string{"pkg-a"}); err != nil {
		t.Fatalf("PlanCapabilities: %v", err)
	}
	if err := rec.Provision("ghost", true); !errors.Is(err, impl.ErrUnknownCapability) {
		t.Fatalf("Provision unknown err = %v want ErrUnknownCapability", err)
	}
	if err := rec.Compensate("ghost", true); !errors.Is(err, impl.ErrNotCompensating) {
		t.Fatalf("Compensate outside compensation err = %v want ErrNotCompensating", err)
	}
	if _, err := rec.RetryFailed(0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("RetryFailed(0) err = %v want ErrInvalidLimit", err)
	}
}

// TestSelfCheckConcurrentSerialAccess hammers one package with concurrent
// success receipts while readers observe the state. The mutex must serialize
// registration/provision/recovery so exactly one provisioning record exists
// and the race detector stays quiet.
func TestSelfCheckConcurrentSerialAccess(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-self-concurrency")
	if err := rec.PlanCapabilities([]string{"p1", "p2", "p3"}); err != nil {
		t.Fatalf("PlanCapabilities: %v", err)
	}

	var writers sync.WaitGroup
	var mu sync.Mutex
	successes, already, unexpected := 0, 0, 0
	for i := 0; i < 64; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			err := rec.Provision("p1", true)
			mu.Lock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrAlreadyProvisioned):
				already++
			default:
				unexpected++
				t.Errorf("concurrent Provision unexpected error: %v", err)
			}
			mu.Unlock()
		}()
	}

	stop := make(chan struct{})
	var readers sync.WaitGroup
	for i := 0; i < 8; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = rec.RecoveryState()
					_, _ = rec.CapabilityOf("p1")
					_ = rec.Capabilities()
					_, _ = rec.AllowResubmit()
					_ = rec.ProvisionKey("p2")
				}
			}
		}()
	}

	writers.Wait()
	close(stop)
	readers.Wait()

	if successes != 1 || already != 63 || unexpected != 0 {
		t.Fatalf("concurrent provision tally success=%d already=%d unexpected=%d", successes, already, unexpected)
	}
	if got := scStatus(t, rec, "p1"); got.State != impl.CapProvisioned || got.Attempts != 1 {
		t.Fatalf("p1 final = %+v want provisioned attempts 1 (single record)", got)
	}
	if got := rec.Capabilities(); !reflect.DeepEqual(got, []string{"p1", "p2", "p3"}) {
		t.Fatalf("order changed under concurrency: %v", got)
	}
}
