package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-payment-08"
)

func newReconciler(t *testing.T, maxAttempts int, backoff []int64) *impl.RefundRetryReconciler {
	t.Helper()
	r, err := impl.NewRefundRetryReconciler(maxAttempts, backoff)
	if err != nil {
		t.Fatalf("NewRefundRetryReconciler(%d, %v) failed: %v", maxAttempts, backoff, err)
	}
	return r
}

func submitRefund(t *testing.T, r *impl.RefundRetryReconciler, refundID string, amount int64, at int64) impl.RefundOrder {
	t.Helper()
	order, err := r.SubmitRefund(refundID, "ord-"+refundID, "chan-a", amount, at)
	if err != nil {
		t.Fatalf("SubmitRefund(%q) failed: %v", refundID, err)
	}
	return order
}

func reportOutcome(t *testing.T, r *impl.RefundRetryReconciler, refundID, attemptID string, success bool, code string, at int64) impl.RefundAttempt {
	t.Helper()
	attempt, err := r.ReportOutcome(refundID, attemptID, success, code, at)
	if err != nil {
		t.Fatalf("ReportOutcome(%q) failed: %v", attemptID, err)
	}
	return attempt
}

func firstAttempt(t *testing.T, r *impl.RefundRetryReconciler, refundID string) impl.RefundAttempt {
	t.Helper()
	attempts := r.AttemptsOf(refundID)
	if len(attempts) == 0 {
		t.Fatalf("refund %q has no attempts", refundID)
	}
	return attempts[0]
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	if _, err := impl.NewRefundRetryReconciler(0, []int64{100}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero max attempts error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewRefundRetryReconciler(3, nil); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("empty backoff error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewRefundRetryReconciler(3, []int64{0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero delay error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewRefundRetryReconciler(3, []int64{200, 100}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("shrinking ladder error = %v, want ErrInvalidConfig", err)
	}
}

func TestSubmitRefundCreatesFirstAttempt(t *testing.T) {
	r := newReconciler(t, 3, []int64{100, 200})
	order := submitRefund(t, r, "rf-1", 500, 1000)
	if order.State != impl.RefundExecuting || order.AttemptCount != 1 || order.Amount != 500 {
		t.Fatalf("order = %+v, want executing with one attempt of 500", order)
	}
	attempt := firstAttempt(t, r, "rf-1")
	if attempt.Seq != 1 || attempt.State != impl.AttemptInitiated || attempt.RefundID != "rf-1" || attempt.AttemptID == "" {
		t.Fatalf("attempt = %+v, want first initiated attempt", attempt)
	}
}

func TestSubmitRefundRejectsInvalid(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	if _, err := r.SubmitRefund("", "ord-1", "chan-a", 100, 1); !errors.Is(err, impl.ErrInvalidRefund) {
		t.Fatalf("empty refund id error = %v, want ErrInvalidRefund", err)
	}
	if _, err := r.SubmitRefund("rf-1", "ord-1", "chan-a", 0, 1); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount error = %v, want ErrInvalidAmount", err)
	}
	submitRefund(t, r, "rf-1", 100, 1)
	if _, err := r.SubmitRefund("rf-1", "ord-2", "chan-a", 100, 2); !errors.Is(err, impl.ErrRefundExists) {
		t.Fatalf("duplicate refund error = %v, want ErrRefundExists", err)
	}
}

func TestClassifyFailureGroupsChannelCodes(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	cases := []struct {
		code string
		want string
	}{
		{"rate_limited", impl.ClassRetryable},
		{"channel_busy", impl.ClassRetryable},
		{"account_closed", impl.ClassPermanent},
		{"invalid_request", impl.ClassPermanent},
		{"timeout", impl.ClassUnknown},
		{"connection_reset", impl.ClassUnknown},
	}
	for _, tc := range cases {
		got, err := r.ClassifyFailure(tc.code)
		if err != nil {
			t.Fatalf("ClassifyFailure(%q) failed: %v", tc.code, err)
		}
		if got != tc.want {
			t.Fatalf("ClassifyFailure(%q) = %q, want %q", tc.code, got, tc.want)
		}
	}
	if _, err := r.ClassifyFailure("mystery_code"); !errors.Is(err, impl.ErrUnknownChannelCode) {
		t.Fatalf("unknown code error = %v, want ErrUnknownChannelCode", err)
	}
}

func TestTimeoutOutcomeIsUnknownAndBlocksRetry(t *testing.T) {
	r := newReconciler(t, 3, []int64{100, 200})
	submitRefund(t, r, "rf-1", 500, 1000)
	attempt := reportOutcome(t, r, "rf-1", firstAttempt(t, r, "rf-1").AttemptID, false, "timeout", 1050)
	if attempt.State != impl.AttemptUnknownResult {
		t.Fatalf("attempt state = %q, want %q", attempt.State, impl.AttemptUnknownResult)
	}
	if _, err := r.ScheduleRetry("rf-1", attempt.AttemptID, 1100); !errors.Is(err, impl.ErrUnknownResultMustQuery) {
		t.Fatalf("retry before query error = %v, want ErrUnknownResultMustQuery", err)
	}
	if got := len(r.AttemptsOf("rf-1")); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}

func TestQuerySuccessSettlesRefund(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	submitRefund(t, r, "rf-1", 500, 1000)
	attemptID := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", attemptID, false, "timeout", 1050)
	order, err := r.QueryChannelResult("rf-1", attemptID, impl.TerminalSuccess, 1200)
	if err != nil {
		t.Fatalf("QueryChannelResult failed: %v", err)
	}
	if order.State != impl.RefundSucceeded || order.ChannelTerminal != impl.TerminalSuccess {
		t.Fatalf("order = %+v, want succeeded with channel terminal success", order)
	}
	if attempt := r.AttemptsOf("rf-1")[0]; attempt.State != impl.AttemptConfirmedSuccess {
		t.Fatalf("attempt state = %q, want %q", attempt.State, impl.AttemptConfirmedSuccess)
	}
	if _, err := r.ScheduleRetry("rf-1", attemptID, 1300); !errors.Is(err, impl.ErrRefundSettled) {
		t.Fatalf("retry after success error = %v, want ErrRefundSettled", err)
	}
}

func TestQueryTerminalOverridesLocalRetryRecord(t *testing.T) {
	r := newReconciler(t, 3, []int64{100, 200})
	submitRefund(t, r, "rf-1", 500, 1000)
	attemptID := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", attemptID, false, "rate_limited", 1000)
	plan, err := r.ScheduleRetry("rf-1", attemptID, 1100)
	if err != nil {
		t.Fatalf("ScheduleRetry failed: %v", err)
	}
	if plan.Seq != 2 || plan.Delay != 100 || plan.ScheduledAt != 1200 {
		t.Fatalf("plan = %+v, want second attempt at 1200 after 100 ms", plan)
	}
	if _, err := r.QueryChannelResult("rf-1", attemptID, impl.TerminalSuccess, 1300); err != nil {
		t.Fatalf("QueryChannelResult failed: %v", err)
	}
	order, _ := r.GetRefund("rf-1")
	if order.State != impl.RefundSucceeded {
		t.Fatalf("refund state = %q, want channel success to win", order.State)
	}
	result, err := r.ReconcileTerminal("rf-1")
	if err != nil {
		t.Fatalf("ReconcileTerminal failed: %v", err)
	}
	if result.Terminal != impl.TerminalSuccess || len(result.Discrepancies) != 1 {
		t.Fatalf("reconcile = %+v, want one discrepancy over success", result)
	}
	discrepancy := result.Discrepancies[0]
	if discrepancy.AttemptID != attemptID || discrepancy.LocalState != impl.AttemptFailedRetryable || discrepancy.ChannelState != impl.TerminalSuccess {
		t.Fatalf("discrepancy = %+v, want local retryable overridden by channel success", discrepancy)
	}
	if _, err := r.ScheduleRetry("rf-1", plan.AttemptID, 1400); !errors.Is(err, impl.ErrRefundSettled) {
		t.Fatalf("retry after reconcile error = %v, want ErrRefundSettled", err)
	}
}

func TestPermanentFailureGoesManual(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	submitRefund(t, r, "rf-1", 500, 1000)
	attemptID := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", attemptID, false, "account_closed", 1050)
	order, _ := r.GetRefund("rf-1")
	if order.State != impl.RefundManual || order.ManualReason == "" {
		t.Fatalf("order = %+v, want manual with a reason", order)
	}
	if _, err := r.ScheduleRetry("rf-1", attemptID, 1100); !errors.Is(err, impl.ErrManualRequired) {
		t.Fatalf("retry of permanent failure error = %v, want ErrManualRequired", err)
	}
	if got := len(r.AttemptsOf("rf-1")); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}

func TestRetryLadderUsesFixedDelays(t *testing.T) {
	r := newReconciler(t, 3, []int64{100, 200})
	submitRefund(t, r, "rf-1", 500, 1000)
	first := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", first, false, "rate_limited", 1000)
	plan1, err := r.ScheduleRetry("rf-1", first, 1000)
	if err != nil {
		t.Fatalf("first ScheduleRetry failed: %v", err)
	}
	if plan1.Delay != 100 || plan1.ScheduledAt != 1100 || plan1.Seq != 2 {
		t.Fatalf("plan1 = %+v, want delay 100 at 1100 for seq 2", plan1)
	}
	reportOutcome(t, r, "rf-1", plan1.AttemptID, false, "rate_limited", 1150)
	plan2, err := r.ScheduleRetry("rf-1", plan1.AttemptID, 1200)
	if err != nil {
		t.Fatalf("second ScheduleRetry failed: %v", err)
	}
	if plan2.Delay != 200 || plan2.ScheduledAt != 1400 || plan2.Seq != 3 {
		t.Fatalf("plan2 = %+v, want delay 200 at 1400 for seq 3", plan2)
	}
}

func TestAttemptCapExhaustsAndGoesManual(t *testing.T) {
	r := newReconciler(t, 3, []int64{100, 200})
	submitRefund(t, r, "rf-1", 500, 1000)
	first := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", first, false, "rate_limited", 1000)
	plan1, _ := r.ScheduleRetry("rf-1", first, 1000)
	reportOutcome(t, r, "rf-1", plan1.AttemptID, false, "channel_busy", 1100)
	plan2, _ := r.ScheduleRetry("rf-1", plan1.AttemptID, 1100)
	reportOutcome(t, r, "rf-1", plan2.AttemptID, false, "network_error", 1300)
	if _, err := r.ScheduleRetry("rf-1", plan2.AttemptID, 1400); !errors.Is(err, impl.ErrAttemptsExhausted) {
		t.Fatalf("retry past cap error = %v, want ErrAttemptsExhausted", err)
	}
	order, _ := r.GetRefund("rf-1")
	if order.State != impl.RefundManual {
		t.Fatalf("refund state = %q, want manual after exhaustion", order.State)
	}
	if got := len(r.AttemptsOf("rf-1")); got != 3 {
		t.Fatalf("attempts = %d, want 3", got)
	}
	exhausted := r.ListExhausted()
	if len(exhausted) != 1 || exhausted[0].RefundID != "rf-1" {
		t.Fatalf("exhausted = %+v, want rf-1", exhausted)
	}
}

func TestManualTakeoverBlocksRetry(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	submitRefund(t, r, "rf-1", 500, 1000)
	attemptID := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", attemptID, false, "rate_limited", 1050)
	order, err := r.ManualTakeover("rf-1", "ops-review")
	if err != nil {
		t.Fatalf("ManualTakeover failed: %v", err)
	}
	if order.State != impl.RefundManual || order.ManualReason != "ops-review" {
		t.Fatalf("order = %+v, want manual with ops-review", order)
	}
	if _, err := r.ScheduleRetry("rf-1", attemptID, 1100); !errors.Is(err, impl.ErrManualRequired) {
		t.Fatalf("retry after takeover error = %v, want ErrManualRequired", err)
	}
	if _, err := r.ManualTakeover("rf-1", ""); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("empty reason error = %v, want ErrInvalidReason", err)
	}
}

func TestDuplicateOutcomeReportKeepsOneAttempt(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	submitRefund(t, r, "rf-1", 500, 1000)
	attemptID := firstAttempt(t, r, "rf-1").AttemptID
	first := reportOutcome(t, r, "rf-1", attemptID, false, "rate_limited", 1050)
	second := reportOutcome(t, r, "rf-1", attemptID, false, "rate_limited", 1060)
	if first.AttemptID != second.AttemptID || second.State != impl.AttemptFailedRetryable {
		t.Fatalf("second report = %+v, want same attempt still retryable", second)
	}
	if got := len(r.AttemptsOf("rf-1")); got != 1 {
		t.Fatalf("attempts = %d, want 1 after duplicate report", got)
	}
	order, _ := r.GetRefund("rf-1")
	if order.AttemptCount != 1 {
		t.Fatalf("attempt count = %d, want 1", order.AttemptCount)
	}
}

func TestConflictingReportAfterSettleRejected(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	submitRefund(t, r, "rf-1", 500, 1000)
	attemptID := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", attemptID, true, "", 1050)
	if _, err := r.ReportOutcome("rf-1", attemptID, false, "rate_limited", 1060); !errors.Is(err, impl.ErrAttemptSettled) {
		t.Fatalf("conflicting report error = %v, want ErrAttemptSettled", err)
	}
	order, _ := r.GetRefund("rf-1")
	if order.State != impl.RefundSucceeded {
		t.Fatalf("refund state = %q, want succeeded", order.State)
	}
	if got := len(r.AttemptsOf("rf-1")); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}

func TestCapAttemptsReportsUsage(t *testing.T) {
	r := newReconciler(t, 3, []int64{100, 200})
	submitRefund(t, r, "rf-1", 500, 1000)
	cap1, err := r.CapAttempts("rf-1")
	if err != nil {
		t.Fatalf("CapAttempts failed: %v", err)
	}
	if cap1.Used != 1 || cap1.Max != 3 || cap1.Exhausted {
		t.Fatalf("cap = %+v, want 1 of 3 not exhausted", cap1)
	}
	first := firstAttempt(t, r, "rf-1").AttemptID
	reportOutcome(t, r, "rf-1", first, false, "rate_limited", 1000)
	plan1, _ := r.ScheduleRetry("rf-1", first, 1000)
	reportOutcome(t, r, "rf-1", plan1.AttemptID, false, "rate_limited", 1100)
	if _, err := r.ScheduleRetry("rf-1", plan1.AttemptID, 1100); err != nil {
		t.Fatalf("second retry failed: %v", err)
	}
	cap2, _ := r.CapAttempts("rf-1")
	if cap2.Used != 3 || !cap2.Exhausted {
		t.Fatalf("cap = %+v, want 3 of 3 exhausted", cap2)
	}
}

func TestReconcileWithoutTerminalFails(t *testing.T) {
	r := newReconciler(t, 3, []int64{100})
	submitRefund(t, r, "rf-1", 500, 1000)
	if _, err := r.ReconcileTerminal("rf-1"); !errors.Is(err, impl.ErrTerminalUnknown) {
		t.Fatalf("reconcile before query error = %v, want ErrTerminalUnknown", err)
	}
	if _, err := r.QueryChannelResult("rf-1", firstAttempt(t, r, "rf-1").AttemptID, "pending", 1100); !errors.Is(err, impl.ErrInvalidTerminal) {
		t.Fatalf("invalid terminal error = %v, want ErrInvalidTerminal", err)
	}
	if _, ok := r.GetRefund("rf-404"); ok {
		t.Fatal("GetRefund reported an unknown refund")
	}
	if got := len(r.AttemptsOf("rf-404")); got != 0 {
		t.Fatalf("attempts of unknown refund = %d, want 0", got)
	}
}
