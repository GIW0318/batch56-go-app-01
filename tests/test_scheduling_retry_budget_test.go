package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch56-go-app-scheduler-02"
)

func mustBudget(t *testing.T, spec impl.RetryBudgetSpec) *impl.SchedulingRetryBudget {
	t.Helper()
	b, err := impl.NewSchedulingRetryBudget(spec)
	if err != nil {
		t.Fatalf("new budget: %v", err)
	}
	return b
}

func TestNewSchedulingRetryBudgetRejectsInvalidSpec(t *testing.T) {
	cases := []impl.RetryBudgetSpec{
		{MaxAttempts: 0, Deadline: 1000, BaseDelay: 10, MaxDelay: 100},
		{MaxAttempts: 3, Deadline: 0, BaseDelay: 10, MaxDelay: 100},
		{MaxAttempts: 3, Deadline: 1000, BaseDelay: 0, MaxDelay: 100},
		{MaxAttempts: 3, Deadline: 1000, BaseDelay: 200, MaxDelay: 100},
	}
	for i, spec := range cases {
		if _, err := impl.NewSchedulingRetryBudget(spec); !errors.Is(err, impl.ErrInvalidBudgetSpec) {
			t.Fatalf("case %d: want ErrInvalidBudgetSpec, got %v", i, err)
		}
	}
	if _, err := impl.NewSchedulingRetryBudget(impl.RetryBudgetSpec{MaxAttempts: 1, Deadline: 1000, BaseDelay: 10, MaxDelay: 10}); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}
}

func TestPlanAttemptAssignsSequentialAttempts(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 3, Deadline: 10000, BaseDelay: 100, MaxDelay: 800})
	first, err := b.PlanAttempt(100)
	if err != nil {
		t.Fatalf("plan first: %v", err)
	}
	if first.Seq != 1 || first.StartAt != 100 || first.Status != impl.AttemptRunning {
		t.Fatalf("first attempt = %+v", first)
	}
	if got := b.TotalAttempts(); got != 1 {
		t.Fatalf("want 1 attempt, got %d", got)
	}
	if got := b.BudgetState(); got != impl.BudgetActive {
		t.Fatalf("want active budget, got %s", got)
	}
	if _, err := b.RecordFailure(100, "timeout"); err != nil {
		t.Fatalf("settle first: %v", err)
	}
	second, err := b.PlanAttempt(250)
	if err != nil {
		t.Fatalf("plan second: %v", err)
	}
	if second.Seq != 2 || second.StartAt != 250 || second.Status != impl.AttemptRunning {
		t.Fatalf("second attempt = %+v", second)
	}
	if got := b.TotalAttempts(); got != 2 {
		t.Fatalf("want 2 attempts, got %d", got)
	}
}

func TestRecordFailureRejectsWithoutRunningAttempt(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 3, Deadline: 10000, BaseDelay: 100, MaxDelay: 800})
	if _, err := b.RecordFailure(100, "timeout"); !errors.Is(err, impl.ErrNoActiveAttempt) {
		t.Fatalf("want ErrNoActiveAttempt, got %v", err)
	}
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if _, err := b.PlanAttempt(120); !errors.Is(err, impl.ErrAttemptInFlight) {
		t.Fatalf("want ErrAttemptInFlight, got %v", err)
	}
	if got := b.TotalAttempts(); got != 1 {
		t.Fatalf("want 1 attempt, got %d", got)
	}
}

func TestAttemptCapStopsRetryAndRegistersExhaustion(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 2, Deadline: 100000, BaseDelay: 10, MaxDelay: 100})
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	first, err := b.RecordFailure(100, "timeout")
	if err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if !first.Retryable || first.Reason != "" {
		t.Fatalf("first failure = %+v", first)
	}
	if _, err := b.PlanAttempt(120); err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	second, err := b.RecordFailure(120, "timeout")
	if err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	if second.Retryable {
		t.Fatalf("second failure must not be retryable: %+v", second)
	}
	if second.Reason != impl.ReasonAttempts {
		t.Fatalf("want reason %s, got %s", impl.ReasonAttempts, second.Reason)
	}
	if second.Consecutive != 2 {
		t.Fatalf("want consecutive 2, got %d", second.Consecutive)
	}
	if got := b.BudgetState(); got != impl.BudgetExhausted {
		t.Fatalf("want exhausted budget, got %s", got)
	}
	if got := b.FailedCount(); got != 2 {
		t.Fatalf("want 2 failures, got %d", got)
	}
	if got := b.ExhaustedCount(); got != 1 {
		t.Fatalf("want 1 exhaustion record, got %d", got)
	}
	if got := b.TotalAttempts(); got != 2 {
		t.Fatalf("attempts must stay 2, got %d", got)
	}
	attempts := b.Attempts()
	if len(attempts) != 3 {
		t.Fatalf("want 3 attempt records, got %d", len(attempts))
	}
	if attempts[2].Status != impl.AttemptExhausted {
		t.Fatalf("last record status = %s", attempts[2].Status)
	}
	if _, err := b.PlanAttempt(200); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("want ErrBudgetExhausted, got %v", err)
	}
}

func TestAbsoluteDeadlineStopsRetry(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 5, Deadline: 1000, BaseDelay: 100, MaxDelay: 100})
	if _, err := b.PlanAttempt(999); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := b.RecordSuccess("timeout"); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if _, err := b.PlanAttempt(1000); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("want ErrBudgetExhausted at deadline, got %v", err)
	}
	if got := b.BudgetState(); got != impl.BudgetExhausted {
		t.Fatalf("want exhausted, got %s", got)
	}
	if got := b.ExhaustedReason(); got != impl.ReasonDeadline {
		t.Fatalf("want reason %s, got %s", impl.ReasonDeadline, got)
	}
	if got := b.ExhaustedCount(); got != 1 {
		t.Fatalf("want 1 exhaustion record, got %d", got)
	}
	if got := b.Deadline(); got != 1000 {
		t.Fatalf("deadline must stay 1000, got %d", got)
	}
}

func TestNextDelayDoublesAndCaps(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 8, Deadline: 100000, BaseDelay: 100, MaxDelay: 800})
	want := map[int]int64{0: 100, 1: 100, 2: 200, 3: 400, 4: 800, 5: 800, 10: 800}
	for consecutive, delay := range want {
		if got := b.NextDelay(consecutive); got != delay {
			t.Fatalf("NextDelay(%d) = %d, want %d", consecutive, got, delay)
		}
	}
}

func TestRecordFailureReportsDelayAndConsecutive(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 4, Deadline: 100000, BaseDelay: 100, MaxDelay: 800})
	if _, err := b.PlanAttempt(1000); err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	first, err := b.RecordFailure(1000, "timeout")
	if err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if first.Class != "timeout" || first.Consecutive != 1 || first.Delay != 100 || first.NextAt != 1100 || !first.Retryable {
		t.Fatalf("first failure = %+v", first)
	}
	if _, err := b.PlanAttempt(1100); err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	second, err := b.RecordFailure(1100, "timeout")
	if err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	if second.Consecutive != 2 || second.Delay != 200 || second.NextAt != 1300 {
		t.Fatalf("second failure = %+v", second)
	}
	if got := b.FailedCount(); got != 2 {
		t.Fatalf("want 2 failures, got %d", got)
	}
}

func TestRecordSuccessResetsOnlyItsOwnClass(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 8, Deadline: 100000, BaseDelay: 10, MaxDelay: 100})
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	if _, err := b.RecordFailure(100, "gateway"); err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if _, err := b.PlanAttempt(110); err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	if _, err := b.RecordFailure(110, "gateway"); err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	if got := b.ContinuousFailures("gateway"); got != 2 {
		t.Fatalf("want 2 consecutive gateway failures, got %d", got)
	}
	if _, err := b.PlanAttempt(200); err != nil {
		t.Fatalf("plan 3: %v", err)
	}
	if err := b.RecordSuccess("storage"); err != nil {
		t.Fatalf("settle 3: %v", err)
	}
	if got := b.ContinuousFailures("gateway"); got != 2 {
		t.Fatalf("success of another class must not reset gateway, got %d", got)
	}
	if _, err := b.PlanAttempt(210); err != nil {
		t.Fatalf("plan 4: %v", err)
	}
	if err := b.RecordSuccess("gateway"); err != nil {
		t.Fatalf("settle 4: %v", err)
	}
	if got := b.ContinuousFailures("gateway"); got != 0 {
		t.Fatalf("want gateway reset to 0, got %d", got)
	}
}

func TestContinuousFailuresAreTrackedPerClass(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 8, Deadline: 100000, BaseDelay: 10, MaxDelay: 100})
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	if _, err := b.RecordFailure(100, "alpha"); err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if got := b.ContinuousFailures("alpha"); got != 1 {
		t.Fatalf("want alpha 1, got %d", got)
	}
	if got := b.ContinuousFailures("beta"); got != 0 {
		t.Fatalf("want beta 0, got %d", got)
	}
	if _, err := b.PlanAttempt(110); err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	if _, err := b.RecordFailure(110, "beta"); err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	if got := b.ContinuousFailures("beta"); got != 1 {
		t.Fatalf("want beta 1, got %d", got)
	}
	if got := b.ContinuousFailures("gamma"); got != 0 {
		t.Fatalf("want gamma 0, got %d", got)
	}
}

func TestTotalsNeverRollBackOnSuccess(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 6, Deadline: 100000, BaseDelay: 10, MaxDelay: 100})
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	if _, err := b.RecordFailure(100, "io"); err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if _, err := b.PlanAttempt(110); err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	if _, err := b.RecordFailure(110, "io"); err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	if _, err := b.PlanAttempt(120); err != nil {
		t.Fatalf("plan 3: %v", err)
	}
	if err := b.RecordSuccess("io"); err != nil {
		t.Fatalf("settle 3: %v", err)
	}
	if got := b.TotalAttempts(); got != 3 {
		t.Fatalf("totals must not roll back, got %d", got)
	}
	if got := b.FailedCount(); got != 2 {
		t.Fatalf("want 2 failures, got %d", got)
	}
	attempts := b.Attempts()
	if len(attempts) != 3 {
		t.Fatalf("want 3 records, got %d", len(attempts))
	}
	for i, status := range []string{impl.AttemptFailed, impl.AttemptFailed, impl.AttemptSucceeded} {
		if attempts[i].Seq != i+1 || attempts[i].Status != status {
			t.Fatalf("record %d = %+v", i, attempts[i])
		}
	}
	if got := b.ContinuousFailures("io"); got != 0 {
		t.Fatalf("want io reset to 0, got %d", got)
	}
}

func TestCancelRejectsFurtherRetries(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 3, Deadline: 10000, BaseDelay: 100, MaxDelay: 800})
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := b.Cancel(150); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if got := b.BudgetState(); got != impl.BudgetCancelled {
		t.Fatalf("want cancelled, got %s", got)
	}
	attempts := b.Attempts()
	if len(attempts) != 1 || attempts[0].Status != impl.AttemptCancelled {
		t.Fatalf("attempt records = %+v", attempts)
	}
	if _, err := b.PlanAttempt(200); !errors.Is(err, impl.ErrBudgetCancelled) {
		t.Fatalf("want ErrBudgetCancelled, got %v", err)
	}
	if _, err := b.RecordFailure(200, "io"); !errors.Is(err, impl.ErrBudgetCancelled) {
		t.Fatalf("want ErrBudgetCancelled on failure, got %v", err)
	}
}

func TestCanRetryFollowsBudget(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 2, Deadline: 1000, BaseDelay: 10, MaxDelay: 10})
	if !b.CanRetry(999) {
		t.Fatalf("fresh budget must allow retry before deadline")
	}
	if b.CanRetry(1000) {
		t.Fatalf("deadline reached must refuse retry")
	}
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	if _, err := b.RecordFailure(100, "io"); err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if !b.CanRetry(200) {
		t.Fatalf("one attempt left must allow retry")
	}
	if _, err := b.PlanAttempt(200); err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	if _, err := b.RecordFailure(200, "io"); err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	if b.CanRetry(300) {
		t.Fatalf("exhausted budget must refuse retry")
	}
}

func TestExhaustMarkedSeparatelyFromFailures(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 3, Deadline: 10000, BaseDelay: 100, MaxDelay: 800})
	if err := b.Exhaust(500, "operator_stop"); err != nil {
		t.Fatalf("exhaust: %v", err)
	}
	if got := b.BudgetState(); got != impl.BudgetExhausted {
		t.Fatalf("want exhausted, got %s", got)
	}
	if got := b.ExhaustedReason(); got != "operator_stop" {
		t.Fatalf("want operator_stop, got %s", got)
	}
	if got := b.ExhaustedCount(); got != 1 {
		t.Fatalf("want 1 exhaustion record, got %d", got)
	}
	if got := b.FailedCount(); got != 0 {
		t.Fatalf("exhaustion must not count as failure, got %d", got)
	}
	if got := b.TotalAttempts(); got != 0 {
		t.Fatalf("want 0 attempts, got %d", got)
	}
	if _, err := b.PlanAttempt(600); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("want ErrBudgetExhausted, got %v", err)
	}
	if err := b.Exhaust(700, "again"); !errors.Is(err, impl.ErrBudgetState) {
		t.Fatalf("want ErrBudgetState, got %v", err)
	}
}

func TestSnapshotRestoreKeepsRemainingBudget(t *testing.T) {
	spec := impl.RetryBudgetSpec{MaxAttempts: 3, Deadline: 5000, BaseDelay: 100, MaxDelay: 200}
	b := mustBudget(t, spec)
	if _, err := b.PlanAttempt(100); err != nil {
		t.Fatalf("plan 1: %v", err)
	}
	if _, err := b.RecordFailure(100, "net"); err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if _, err := b.PlanAttempt(200); err != nil {
		t.Fatalf("plan 2: %v", err)
	}
	if _, err := b.RecordFailure(200, "net"); err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := mustBudget(t, spec)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.TotalAttempts(); got != 2 {
		t.Fatalf("want 2 attempts after restore, got %d", got)
	}
	if got := restored.FailedCount(); got != 2 {
		t.Fatalf("want 2 failures after restore, got %d", got)
	}
	if got := restored.ContinuousFailures("net"); got != 2 {
		t.Fatalf("want 2 consecutive net failures, got %d", got)
	}
	if got := restored.Deadline(); got != 5000 {
		t.Fatalf("want deadline 5000, got %d", got)
	}
	if got := restored.BudgetState(); got != impl.BudgetActive {
		t.Fatalf("want active after restore, got %s", got)
	}
	third, err := restored.PlanAttempt(300)
	if err != nil {
		t.Fatalf("plan after restore: %v", err)
	}
	if third.Seq != 3 {
		t.Fatalf("want seq 3 after restore, got %d", third.Seq)
	}
	res, err := restored.RecordFailure(300, "net")
	if err != nil {
		t.Fatalf("fail after restore: %v", err)
	}
	if res.Retryable || res.Reason != impl.ReasonAttempts {
		t.Fatalf("restored budget must exhaust on third attempt: %+v", res)
	}
}

func TestConcurrentPlanAndFailureKeepsSingleRecordSet(t *testing.T) {
	b := mustBudget(t, impl.RetryBudgetSpec{MaxAttempts: 5, Deadline: 1000000, BaseDelay: 1, MaxDelay: 1})
	var settled int32
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 60; i++ {
				if _, err := b.PlanAttempt(100); err != nil {
					if errors.Is(err, impl.ErrBudgetExhausted) {
						return
					}
					continue
				}
				res, err := b.RecordFailure(100, "burst")
				if err != nil {
					continue
				}
				atomic.AddInt32(&settled, 1)
				if !res.Retryable {
					return
				}
			}
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&settled); got != 5 {
		t.Fatalf("want 5 settled failures, got %d", got)
	}
	if got := b.TotalAttempts(); got != 5 {
		t.Fatalf("want 5 attempts, got %d", got)
	}
	if got := b.FailedCount(); got != 5 {
		t.Fatalf("want 5 failures, got %d", got)
	}
	if got := b.ExhaustedCount(); got != 1 {
		t.Fatalf("want exactly 1 exhaustion record, got %d", got)
	}
	if got := len(b.Attempts()); got != 6 {
		t.Fatalf("want 6 records, got %d", got)
	}
	if got := b.BudgetState(); got != impl.BudgetExhausted {
		t.Fatalf("want exhausted, got %s", got)
	}
}
