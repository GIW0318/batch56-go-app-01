package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch56-go-app-onboarding-08"
)

func mustPlan(t *testing.T, rec *impl.OnboardingProvisionRecovery, names ...string) {
	t.Helper()
	if err := rec.PlanCapabilities(names); err != nil {
		t.Fatalf("PlanCapabilities(%v) failed: %v", names, err)
	}
}

func mustProvision(t *testing.T, rec *impl.OnboardingProvisionRecovery, name string, ok bool) {
	t.Helper()
	if err := rec.Provision(name, ok); err != nil {
		t.Fatalf("Provision(%q, %v) failed: %v", name, ok, err)
	}
}

func mustCapability(t *testing.T, rec *impl.OnboardingProvisionRecovery, name string) impl.CapabilityStatus {
	t.Helper()
	status, ok := rec.CapabilityOf(name)
	if !ok {
		t.Fatalf("CapabilityOf(%q) did not find the capability", name)
	}
	return status
}

func exhaustRetries(t *testing.T, rec *impl.OnboardingProvisionRecovery, names []string, maxAttempts int) {
	t.Helper()
	retry, err := rec.RetryFailed(maxAttempts)
	if err != nil {
		t.Fatalf("RetryFailed(%d) failed: %v", maxAttempts, err)
	}
	if len(retry) != len(names) {
		t.Fatalf("first RetryFailed = %v, want %v", retry, names)
	}
	for _, name := range names {
		mustProvision(t, rec, name, false)
	}
	empty, err := rec.RetryFailed(maxAttempts)
	if err != nil {
		t.Fatalf("second RetryFailed(%d) failed: %v", maxAttempts, err)
	}
	if len(empty) != 0 {
		t.Fatalf("second RetryFailed = %v, want no capabilities", empty)
	}
}

func TestPlanPreservesDeclarationOrder(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-1")
	mustPlan(t, rec, "pkg-a", "pkg-b", "pkg-c")

	want := []string{"pkg-a", "pkg-b", "pkg-c"}
	if got := rec.Capabilities(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Capabilities = %v, want %v", got, want)
	}
	if got := rec.RecoveryState(); got != impl.OnboardingPending {
		t.Fatalf("RecoveryState = %q, want %q", got, impl.OnboardingPending)
	}
}

func TestPlanRejectsDuplicateCapability(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-2")

	if err := rec.PlanCapabilities([]string{"pkg-a", "pkg-a"}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("duplicate plan error = %v, want ErrInvalidPlan", err)
	}
	if err := rec.PlanCapabilities(nil); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("empty plan error = %v, want ErrInvalidPlan", err)
	}
}

func TestProvisionSuccessMarksCapability(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-3")
	mustPlan(t, rec, "pkg-a", "pkg-b")
	mustProvision(t, rec, "pkg-a", true)

	status := mustCapability(t, rec, "pkg-a")
	if status.State != impl.CapProvisioned {
		t.Fatalf("capability state = %q, want %q", status.State, impl.CapProvisioned)
	}
	if status.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", status.Attempts)
	}
	if got := rec.RecoveryState(); got != impl.OnboardingPartial {
		t.Fatalf("RecoveryState = %q, want %q", got, impl.OnboardingPartial)
	}
	if rec.Provisioned() {
		t.Fatalf("Provisioned = true with one capability still pending")
	}
}

func TestAllProvisionedBecomesReady(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-4")
	mustPlan(t, rec, "pkg-a", "pkg-b")
	mustProvision(t, rec, "pkg-a", true)
	mustProvision(t, rec, "pkg-b", true)

	if !rec.Provisioned() {
		t.Fatalf("Provisioned = false after every capability succeeded")
	}
	if got := rec.RecoveryState(); got != impl.OnboardingProvisioned {
		t.Fatalf("RecoveryState = %q, want %q", got, impl.OnboardingProvisioned)
	}
}

func TestProvisionTwiceRejected(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-5")
	mustPlan(t, rec, "pkg-a")
	mustProvision(t, rec, "pkg-a", true)

	if err := rec.Provision("pkg-a", true); !errors.Is(err, impl.ErrAlreadyProvisioned) {
		t.Fatalf("second Provision error = %v, want ErrAlreadyProvisioned", err)
	}
	if status := mustCapability(t, rec, "pkg-a"); status.Attempts != 1 {
		t.Fatalf("attempts after rejected second provision = %d, want 1", status.Attempts)
	}
}

func TestRetryOnlyFailedCapabilities(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-6")
	mustPlan(t, rec, "pkg-a", "pkg-b")
	mustProvision(t, rec, "pkg-a", true)
	mustProvision(t, rec, "pkg-b", false)

	retry, err := rec.RetryFailed(2)
	if err != nil {
		t.Fatalf("RetryFailed failed: %v", err)
	}
	if !reflect.DeepEqual(retry, []string{"pkg-b"}) {
		t.Fatalf("RetryFailed = %v, want [pkg-b]", retry)
	}
	if status := mustCapability(t, rec, "pkg-a"); status.State != impl.CapProvisioned || status.Attempts != 1 {
		t.Fatalf("successful capability changed: %+v", status)
	}
	if status := mustCapability(t, rec, "pkg-b"); status.State != impl.CapFailed || status.Attempts != 2 {
		t.Fatalf("failed capability = %+v, want failed with 2 attempts", status)
	}
}

func TestRetryStopsAtLimit(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-7")
	mustPlan(t, rec, "pkg-b")
	mustProvision(t, rec, "pkg-b", false)

	retry, err := rec.RetryFailed(2)
	if err != nil {
		t.Fatalf("first RetryFailed failed: %v", err)
	}
	if !reflect.DeepEqual(retry, []string{"pkg-b"}) {
		t.Fatalf("first RetryFailed = %v, want [pkg-b]", retry)
	}
	mustProvision(t, rec, "pkg-b", false)

	second, err := rec.RetryFailed(2)
	if err != nil {
		t.Fatalf("second RetryFailed failed: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("second RetryFailed = %v, want no capabilities", second)
	}
	if status := mustCapability(t, rec, "pkg-b"); status.State != impl.CapPendingCompensation {
		t.Fatalf("capability state = %q, want %q", status.State, impl.CapPendingCompensation)
	}
}

func TestRetryExhaustedMovesToCompensation(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-8")
	mustPlan(t, rec, "pkg-b")
	mustProvision(t, rec, "pkg-b", false)
	exhaustRetries(t, rec, []string{"pkg-b"}, 2)

	if err := rec.BeginCompensation(); err != nil {
		t.Fatalf("BeginCompensation failed: %v", err)
	}
	if got := rec.RecoveryState(); got != impl.OnboardingCompensating {
		t.Fatalf("RecoveryState = %q, want %q", got, impl.OnboardingCompensating)
	}
	if next, ok := rec.NextCompensation(); !ok || next != "pkg-b" {
		t.Fatalf("NextCompensation = %q, %v, want pkg-b, true", next, ok)
	}
}

func TestRetainedCapabilityLeavesRetryAndCompensation(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-9")
	mustPlan(t, rec, "pkg-a", "pkg-b")
	mustProvision(t, rec, "pkg-a", true)
	mustProvision(t, rec, "pkg-b", false)

	if err := rec.MarkRetained("pkg-b"); err != nil {
		t.Fatalf("MarkRetained failed: %v", err)
	}
	retry, err := rec.RetryFailed(2)
	if err != nil {
		t.Fatalf("RetryFailed failed: %v", err)
	}
	if len(retry) != 0 {
		t.Fatalf("RetryFailed returned retained capability: %v", retry)
	}
	if status := mustCapability(t, rec, "pkg-b"); status.State != impl.CapRetained {
		t.Fatalf("capability state = %q, want %q", status.State, impl.CapRetained)
	}
	if !rec.Provisioned() {
		t.Fatalf("Provisioned = false with one provisioned and one retained capability")
	}
	if err := rec.BeginCompensation(); !errors.Is(err, impl.ErrNothingToCompensate) {
		t.Fatalf("BeginCompensation error = %v, want ErrNothingToCompensate", err)
	}
}

func TestBeginCompensationRequiresExhaustedRetries(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-10")
	mustPlan(t, rec, "pkg-a", "pkg-b")
	mustProvision(t, rec, "pkg-a", true)
	mustProvision(t, rec, "pkg-b", false)

	retry, err := rec.RetryFailed(3)
	if err != nil {
		t.Fatalf("RetryFailed failed: %v", err)
	}
	if !reflect.DeepEqual(retry, []string{"pkg-b"}) {
		t.Fatalf("RetryFailed = %v, want [pkg-b]", retry)
	}
	if err := rec.BeginCompensation(); !errors.Is(err, impl.ErrRetriesRemaining) {
		t.Fatalf("BeginCompensation error = %v, want ErrRetriesRemaining", err)
	}
}

func TestCompensationRunsInReverseOrder(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-11")
	mustPlan(t, rec, "pkg-a", "pkg-b", "pkg-c")
	mustProvision(t, rec, "pkg-a", false)
	mustProvision(t, rec, "pkg-b", false)
	mustProvision(t, rec, "pkg-c", false)
	exhaustRetries(t, rec, []string{"pkg-a", "pkg-b", "pkg-c"}, 2)

	if err := rec.BeginCompensation(); err != nil {
		t.Fatalf("BeginCompensation failed: %v", err)
	}
	if next, ok := rec.NextCompensation(); !ok || next != "pkg-c" {
		t.Fatalf("NextCompensation = %q, %v, want pkg-c, true", next, ok)
	}
	if err := rec.Compensate("pkg-a", true); !errors.Is(err, impl.ErrCompensationOrder) {
		t.Fatalf("out-of-order Compensate error = %v, want ErrCompensationOrder", err)
	}
	for _, name := range []string{"pkg-c", "pkg-b", "pkg-a"} {
		if err := rec.Compensate(name, true); err != nil {
			t.Fatalf("Compensate(%q) failed: %v", name, err)
		}
	}
	if got := rec.RecoveryState(); got != impl.OnboardingCompensated {
		t.Fatalf("RecoveryState = %q, want %q", got, impl.OnboardingCompensated)
	}
	allowed, err := rec.AllowResubmit()
	if err != nil {
		t.Fatalf("AllowResubmit failed: %v", err)
	}
	if !allowed {
		t.Fatalf("AllowResubmit = false after every compensation succeeded")
	}
}

func TestResubmitBlockedDuringCompensation(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-12")
	mustPlan(t, rec, "pkg-a", "pkg-b")
	mustProvision(t, rec, "pkg-a", false)
	mustProvision(t, rec, "pkg-b", false)
	exhaustRetries(t, rec, []string{"pkg-a", "pkg-b"}, 2)

	allowed, err := rec.AllowResubmit()
	if err != nil {
		t.Fatalf("AllowResubmit failed: %v", err)
	}
	if allowed {
		t.Fatalf("AllowResubmit = true while failed capabilities are unresolved")
	}
	if err := rec.BeginCompensation(); err != nil {
		t.Fatalf("BeginCompensation failed: %v", err)
	}
	allowed, err = rec.AllowResubmit()
	if err != nil {
		t.Fatalf("AllowResubmit failed: %v", err)
	}
	if allowed {
		t.Fatalf("AllowResubmit = true before compensation finished")
	}
}

func TestCompensationFailureFreezesResubmit(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-13")
	mustPlan(t, rec, "pkg-a", "pkg-b")
	mustProvision(t, rec, "pkg-a", false)
	mustProvision(t, rec, "pkg-b", false)
	exhaustRetries(t, rec, []string{"pkg-a", "pkg-b"}, 2)

	if err := rec.BeginCompensation(); err != nil {
		t.Fatalf("BeginCompensation failed: %v", err)
	}
	if err := rec.Compensate("pkg-b", false); err != nil {
		t.Fatalf("Compensate with failure outcome returned error: %v", err)
	}
	if got := rec.RecoveryState(); got != impl.OnboardingManual {
		t.Fatalf("RecoveryState = %q, want %q", got, impl.OnboardingManual)
	}
	allowed, err := rec.AllowResubmit()
	if err != nil {
		t.Fatalf("AllowResubmit failed: %v", err)
	}
	if allowed {
		t.Fatalf("AllowResubmit = true after a compensation action failed")
	}
}

func TestSnapshotRestorePreservesRecovery(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-14")
	mustPlan(t, rec, "pkg-a", "pkg-b", "pkg-c")
	mustProvision(t, rec, "pkg-a", true)
	mustProvision(t, rec, "pkg-b", false)
	mustProvision(t, rec, "pkg-c", false)
	exhaustRetries(t, rec, []string{"pkg-b", "pkg-c"}, 2)
	if err := rec.BeginCompensation(); err != nil {
		t.Fatalf("BeginCompensation failed: %v", err)
	}
	if err := rec.Compensate("pkg-c", true); err != nil {
		t.Fatalf("Compensate(pkg-c) failed: %v", err)
	}

	data, err := rec.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewOnboardingProvisionRecovery("app-14")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}

	if got := restored.RecoveryState(); got != impl.OnboardingCompensating {
		t.Fatalf("restored state = %q, want %q", got, impl.OnboardingCompensating)
	}
	if next, ok := restored.NextCompensation(); !ok || next != "pkg-b" {
		t.Fatalf("restored NextCompensation = %q, %v, want pkg-b, true", next, ok)
	}
	if status := mustCapability(t, restored, "pkg-c"); status.State != impl.CapCompensated {
		t.Fatalf("restored pkg-c state = %q, want %q", status.State, impl.CapCompensated)
	}
	if status := mustCapability(t, restored, "pkg-b"); status.State != impl.CapPendingCompensation {
		t.Fatalf("restored pkg-b state = %q, want %q", status.State, impl.CapPendingCompensation)
	}
}

func TestIdempotencyKeysIndependent(t *testing.T) {
	rec := impl.NewOnboardingProvisionRecovery("app-15")

	provisionKey := rec.ProvisionKey("pkg-a")
	compensationKey := rec.CompensationKey("pkg-a")
	if provisionKey == "" || compensationKey == "" {
		t.Fatalf("idempotency keys must not be empty: provision=%q compensation=%q", provisionKey, compensationKey)
	}
	if provisionKey == compensationKey {
		t.Fatalf("provision and compensation share key %q", provisionKey)
	}
	if again := rec.ProvisionKey("pkg-a"); again != provisionKey {
		t.Fatalf("provision key is unstable: %q then %q", provisionKey, again)
	}
	if other := rec.ProvisionKey("pkg-b"); other == provisionKey {
		t.Fatalf("different capabilities share provision key %q", other)
	}
}
