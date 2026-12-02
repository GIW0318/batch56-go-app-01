package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-onboarding-10"
)

func mustObligation(t *testing.T, b *impl.OnboardingDepositBridge, accountID, obligationID string, amount int) {
	t.Helper()
	if err := b.RecordObligation(accountID, obligationID, amount); err != nil {
		t.Fatalf("record obligation %s/%s: %v", accountID, obligationID, err)
	}
}

func mustCredit(t *testing.T, b *impl.OnboardingDepositBridge, accountID string, limit int) {
	t.Helper()
	if err := b.GrantCredit(accountID, limit); err != nil {
		t.Fatalf("grant credit %s: %v", accountID, err)
	}
}

func mustActivate(t *testing.T, b *impl.OnboardingDepositBridge, accountID string) impl.ActivationOutcome {
	t.Helper()
	outcome, err := b.ActivateOnCredit(accountID)
	if err != nil {
		t.Fatalf("activate %s: %v", accountID, err)
	}
	return outcome
}

func TestRecordObligationValidates(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	if err := b.RecordObligation("", "ob1", 100); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty account: got %v", err)
	}
	if err := b.RecordObligation("acc", "", 100); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty obligation: got %v", err)
	}
	if err := b.RecordObligation("acc", "ob1", 0); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero amount: got %v", err)
	}
	mustObligation(t, b, "acc", "ob1", 800)
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Obligations != 800 || state.Paid != 0 || state.CreditUsed != 0 {
		t.Fatalf("state = %+v, want obligation 800 with nothing paid", state)
	}
	if state.Status != impl.StatusPending || state.Activated {
		t.Fatalf("state = %+v, want pending", state)
	}
}

func TestActivateUsesCreditNotPayment(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 800)
	mustCredit(t, b, "acc", 1000)
	outcome := mustActivate(t, b, "acc")
	if !outcome.Activated || outcome.AlreadyActive {
		t.Fatalf("outcome = %+v, want first activation", outcome)
	}
	if outcome.CreditUsed != 800 || outcome.Shortfall != 0 {
		t.Fatalf("outcome = %+v, want credit used 800", outcome)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Status != impl.StatusActive || state.Activations != 1 || state.CreditUsed != 800 {
		t.Fatalf("state = %+v", state)
	}
}

func TestActivateBeyondCreditStaysPending(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 800)
	mustCredit(t, b, "acc", 500)
	outcome := mustActivate(t, b, "acc")
	if outcome.Activated {
		t.Fatalf("activated beyond credit: %+v", outcome)
	}
	if outcome.Shortfall != 300 || outcome.CreditUsed != 0 {
		t.Fatalf("outcome = %+v, want shortfall 300 and no hold", outcome)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Status != impl.StatusPending || state.Activations != 0 {
		t.Fatalf("state = %+v, want pending", state)
	}
}

func TestActivateWithoutCreditStaysPending(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 800)
	outcome := mustActivate(t, b, "acc")
	if outcome.Activated || outcome.Shortfall != 800 {
		t.Fatalf("outcome = %+v, want pending with shortfall 800", outcome)
	}
	if used, err := b.CreditUsage("acc"); err != nil || used != 0 {
		t.Fatalf("credit usage = %d, %v", used, err)
	}
}

func TestDepositReleasesHoldWithoutReactivating(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 800)
	mustCredit(t, b, "acc", 800)
	mustActivate(t, b, "acc")
	result, err := b.ApplyDeposit("acc", 300)
	if err != nil {
		t.Fatalf("apply deposit: %v", err)
	}
	if result.Applied != 300 || result.Released != 300 || result.CreditUsed != 500 || result.Outstanding != 500 || result.Deductible != 0 {
		t.Fatalf("apply result = %+v", result)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if !state.Activated || state.Activations != 1 || state.Paid != 300 || state.CreditUsed != 500 {
		t.Fatalf("state after deposit = %+v", state)
	}
}

func TestExcessDepositBecomesDeductible(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 1000)
	mustCredit(t, b, "acc", 1000)
	mustActivate(t, b, "acc")
	result, err := b.ApplyDeposit("acc", 1200)
	if err != nil {
		t.Fatalf("apply deposit: %v", err)
	}
	if result.Applied != 1000 || result.Released != 1000 || result.CreditUsed != 0 || result.Outstanding != 0 || result.Deductible != 200 {
		t.Fatalf("apply result = %+v", result)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Paid != 1000 || state.Deductible != 200 || !state.Activated {
		t.Fatalf("state = %+v", state)
	}
}

func TestFullPaymentKeepsSingleActivation(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 500)
	mustCredit(t, b, "acc", 500)
	mustActivate(t, b, "acc")
	if _, err := b.ApplyDeposit("acc", 500); err != nil {
		t.Fatalf("apply deposit: %v", err)
	}
	again := mustActivate(t, b, "acc")
	if !again.Activated || !again.AlreadyActive {
		t.Fatalf("second activation = %+v, want already active", again)
	}
	if again.CreditUsed != 0 {
		t.Fatalf("second activation held credit: %+v", again)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Activations != 1 {
		t.Fatalf("activations = %d, want 1", state.Activations)
	}
}

func TestRefundKeepsActivation(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 500)
	mustCredit(t, b, "acc", 500)
	mustActivate(t, b, "acc")
	if _, err := b.ApplyDeposit("acc", 600); err != nil {
		t.Fatalf("apply deposit: %v", err)
	}
	refund, err := b.RefundDeposit("acc", 60)
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if refund.Refunded != 60 || !refund.Activated {
		t.Fatalf("refund = %+v", refund)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Deductible != 40 || !state.Activated {
		t.Fatalf("state after refund = %+v", state)
	}
}

func TestRefundBeyondDeductibleFails(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 500)
	mustCredit(t, b, "acc", 500)
	mustActivate(t, b, "acc")
	if _, err := b.ApplyDeposit("acc", 500); err != nil {
		t.Fatalf("apply deposit: %v", err)
	}
	if _, err := b.RefundDeposit("acc", 10); !errors.Is(err, impl.ErrInsufficientDeposit) {
		t.Fatalf("refund beyond deductible: got %v", err)
	}
}

func TestReleaseHoldLowersUsage(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 800)
	mustCredit(t, b, "acc", 800)
	mustActivate(t, b, "acc")
	remaining, err := b.ReleaseHold("acc", 300)
	if err != nil {
		t.Fatalf("release hold: %v", err)
	}
	if remaining != 500 {
		t.Fatalf("remaining usage = %d, want 500", remaining)
	}
	used, err := b.CreditUsage("acc")
	if err != nil {
		t.Fatalf("credit usage: %v", err)
	}
	if used != 500 {
		t.Fatalf("credit usage = %d, want 500", used)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Status != impl.StatusActive || !state.Activated {
		t.Fatalf("release cancelled activation: %+v", state)
	}
}

func TestGrantCreditBelowUsageRejected(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 800)
	mustCredit(t, b, "acc", 800)
	mustActivate(t, b, "acc")
	if err := b.GrantCredit("acc", 500); !errors.Is(err, impl.ErrCreditLimitBelowUsage) {
		t.Fatalf("lower credit below usage: got %v", err)
	}
	used, err := b.CreditUsage("acc")
	if err != nil {
		t.Fatalf("credit usage: %v", err)
	}
	if used != 800 {
		t.Fatalf("credit usage changed to %d, want 800", used)
	}
}

func TestCloseAccountSettlesNet(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 500)
	if _, err := b.ApplyDeposit("acc", 600); err != nil {
		t.Fatalf("apply deposit: %v", err)
	}
	settlement, err := b.CloseAccount("acc")
	if err != nil {
		t.Fatalf("close account: %v", err)
	}
	if settlement.Refundable != 100 || settlement.Outstanding != 0 || settlement.Net != 100 || settlement.Shortfall != 0 {
		t.Fatalf("settlement = %+v, want net 100", settlement)
	}
	if _, err := b.CloseAccount("acc"); !errors.Is(err, impl.ErrAccountClosed) {
		t.Fatalf("second close: got %v", err)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 900)
	mustCredit(t, b, "acc", 1000)
	mustActivate(t, b, "acc")
	if _, err := b.ApplyDeposit("acc", 200); err != nil {
		t.Fatalf("apply deposit: %v", err)
	}
	before, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewOnboardingDepositBridge()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	after, err := restored.DepositState("acc")
	if err != nil {
		t.Fatalf("restored state: %v", err)
	}
	if after != before {
		t.Fatalf("restored state = %+v, want %+v", after, before)
	}
	used, err := restored.CreditUsage("acc")
	if err != nil {
		t.Fatalf("restored usage: %v", err)
	}
	if used != before.CreditUsed {
		t.Fatalf("restored usage = %d, want %d", used, before.CreditUsed)
	}
}

func TestConcurrentActivateSingleHold(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 900)
	mustCredit(t, b, "acc", 1000)
	const workers = 8
	outcomes := make([]impl.ActivationOutcome, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			outcomes[idx], errs[idx] = b.ActivateOnCredit("acc")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	firsts := 0
	for _, outcome := range outcomes {
		if !outcome.Activated {
			t.Fatalf("activation failed under concurrency: %+v", outcome)
		}
		if !outcome.AlreadyActive {
			firsts++
		}
	}
	if firsts != 1 {
		t.Fatalf("first activations = %d, want 1", firsts)
	}
	state, err := b.DepositState("acc")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.CreditUsed != 900 || state.Activations != 1 {
		t.Fatalf("state = %+v, want single 900 hold", state)
	}
}

func TestApplyDepositRejectsInvalid(t *testing.T) {
	b := impl.NewOnboardingDepositBridge()
	mustObligation(t, b, "acc", "ob1", 100)
	if _, err := b.ApplyDeposit("acc", 0); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero deposit: got %v", err)
	}
	if _, err := b.ApplyDeposit("nope", 100); !errors.Is(err, impl.ErrAccountUnknown) {
		t.Fatalf("unknown account: got %v", err)
	}
	if _, err := b.ActivateOnCredit("nope"); !errors.Is(err, impl.ErrAccountUnknown) {
		t.Fatalf("activate unknown account: got %v", err)
	}
}
