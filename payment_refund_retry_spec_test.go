package task

import (
	"errors"
	"testing"
)

func specReconciler(t *testing.T, maxAttempts int, backoff []int64) *RefundRetryReconciler {
	t.Helper()
	r, err := NewRefundRetryReconciler(maxAttempts, backoff)
	if err != nil {
		t.Fatalf("NewRefundRetryReconciler(%d, %v): %v", maxAttempts, backoff, err)
	}
	return r
}

func TestSpecConfigBoundaries(t *testing.T) {
	if _, err := NewRefundRetryReconciler(-1, []int64{100}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("negative max attempts: %v", err)
	}
	if _, err := NewRefundRetryReconciler(3, []int64{-1}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("negative delay: %v", err)
	}
	if _, err := NewRefundRetryReconciler(3, []int64{100, 100}); err != nil {
		t.Fatalf("equal-tier ladder should be accepted, got %v", err)
	}
	if _, err := NewRefundRetryReconciler(1, []int64{50}); err != nil {
		t.Fatalf("single attempt with one tier should be accepted, got %v", err)
	}
}

func TestSpecAmountLedgerRestoresOnlyAfterChannelFailure(t *testing.T) {
	r := specReconciler(t, 3, []int64{100, 200})
	order, err := r.SubmitRefund("rf-amt", "ord-amt", "chan-a", 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	first := r.AttemptsOf("rf-amt")[0]

	if _, err := r.ReportOutcome("rf-amt", first.AttemptID, false, "rate_limited", 10); err != nil {
		t.Fatal(err)
	}
	st := r.refunds["rf-amt"]
	if st.restoredAmount != 0 || st.settledAmount != 0 {
		t.Fatalf("local retryable report mutated ledger: restored=%d settled=%d", st.restoredAmount, st.settledAmount)
	}

	plan, err := r.ScheduleRetry("rf-amt", first.AttemptID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReportOutcome("rf-amt", plan.AttemptID, false, "account_closed", 20); err != nil {
		t.Fatal(err)
	}
	st = r.refunds["rf-amt"]
	if st.restoredAmount != 0 {
		t.Fatalf("permanent failure report must not restore balance immediately, restored=%d", st.restoredAmount)
	}
	if order.State != RefundExecuting {
		t.Fatalf("local order snapshot stale? order returned earlier was %+v", order)
	}

	queryOrder, err := r.QueryChannelResult("rf-amt", plan.AttemptID, TerminalFailed, 30)
	if err != nil {
		t.Fatal(err)
	}
	if queryOrder.State != RefundFailed || queryOrder.ChannelTerminal != TerminalFailed {
		t.Fatalf("query failed order = %+v", queryOrder)
	}
	st = r.refunds["rf-amt"]
	if st.restoredAmount != 1000 {
		t.Fatalf("balance should be restored only after channel confirmed failure, restored=%d", st.restoredAmount)
	}
	if got := r.AttemptsOf("rf-amt")[1].State; got != AttemptConfirmedFailed {
		t.Fatalf("attempt2 state = %q, want confirmed_failed", got)
	}
}

func TestSpecDoubleSuccessCannotExceedOriginalAmount(t *testing.T) {
	r := specReconciler(t, 3, []int64{100})
	if _, err := r.SubmitRefund("rf-dup", "ord-dup", "chan-a", 500, 0); err != nil {
		t.Fatal(err)
	}
	first := r.AttemptsOf("rf-dup")[0]
	if _, err := r.ReportOutcome("rf-dup", first.AttemptID, false, "rate_limited", 1); err != nil {
		t.Fatal(err)
	}
	plan, err := r.ScheduleRetry("rf-dup", first.AttemptID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.QueryChannelResult("rf-dup", first.AttemptID, TerminalSuccess, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReportOutcome("rf-dup", plan.AttemptID, true, "", 3); !errors.Is(err, ErrRefundSettled) {
		t.Fatalf("second confirmed success on settled refund error = %v, want ErrRefundSettled", err)
	}
	st := r.refunds["rf-dup"]
	if st.settledAmount != 500 {
		t.Fatalf("settledAmount = %d, want exactly original 500", st.settledAmount)
	}
}

func TestSpecQueryInconclusiveAtCapGoesManual(t *testing.T) {
	r := specReconciler(t, 2, []int64{100})
	if _, err := r.SubmitRefund("rf-bound", "ord-bound", "chan-a", 200, 0); err != nil {
		t.Fatal(err)
	}
	first := r.AttemptsOf("rf-bound")[0]
	if _, err := r.ReportOutcome("rf-bound", first.AttemptID, false, "rate_limited", 10); err != nil {
		t.Fatal(err)
	}
	plan, err := r.ScheduleRetry("rf-bound", first.AttemptID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReportOutcome("rf-bound", plan.AttemptID, false, "timeout", 20); err != nil {
		t.Fatal(err)
	}
	capInfo, err := r.CapAttempts("rf-bound")
	if err != nil || capInfo.Used != 2 || !capInfo.Exhausted {
		t.Fatalf("cap = %+v err=%v", capInfo, err)
	}
	order, err := r.QueryChannelResult("rf-bound", plan.AttemptID, "", 30)
	if err != nil {
		t.Fatal(err)
	}
	if order.State != RefundManual || order.ManualReason == "" {
		t.Fatalf("inconclusive query at cap order = %+v, want manual with reason", order)
	}
	last := r.AttemptsOf("rf-bound")[1]
	if last.State != AttemptUnknownResult {
		t.Fatalf("last attempt state = %q, want unknown_result kept for verification", last.State)
	}
	if _, err := r.ScheduleRetry("rf-bound", plan.AttemptID, 40); !errors.Is(err, ErrManualRequired) {
		t.Fatalf("retry after boundary manual error = %v, want ErrManualRequired", err)
	}
	exhausted := r.ListExhausted()
	if len(exhausted) != 1 || exhausted[0].RefundID != "rf-bound" {
		t.Fatalf("ListExhausted = %+v, want rf-bound", exhausted)
	}
	// A later concrete channel terminal settles the unknown attempt and the
	// refund leaves the exhausted manual queue.
	settled, err := r.QueryChannelResult("rf-bound", plan.AttemptID, TerminalSuccess, 50)
	if err != nil {
		t.Fatal(err)
	}
	if settled.State != RefundSucceeded {
		t.Fatalf("boundary refund after later query = %q, want succeeded", settled.State)
	}
	if got := r.ListExhausted(); len(got) != 0 {
		t.Fatalf("settled refund should leave ListExhausted, got %+v", got)
	}
}

func TestSpecReturnedValuesAreCopies(t *testing.T) {
	r := specReconciler(t, 3, []int64{100})
	if _, err := r.SubmitRefund("rf-copy", "ord-copy", "chan-a", 100, 0); err != nil {
		t.Fatal(err)
	}
	attempts := r.AttemptsOf("rf-copy")
	attempts[0].State = "tampered"
	attempts[0].ChannelCode = "tampered"
	again := r.AttemptsOf("rf-copy")
	if again[0].State != AttemptInitiated || again[0].ChannelCode != "" {
		t.Fatalf("AttemptsOf did not return a copy: %+v", again[0])
	}
	order, ok := r.GetRefund("rf-copy")
	if !ok {
		t.Fatal("GetRefund missing")
	}
	order.State = "tampered"
	order.ManualReason = "tampered"
	fresh, _ := r.GetRefund("rf-copy")
	if fresh.State != RefundExecuting || fresh.ManualReason != "" {
		t.Fatalf("GetRefund did not return a copy: %+v", fresh)
	}
	exhausted := r.ListExhausted()
	if len(exhausted) != 0 {
		t.Fatalf("fresh refund must not be exhausted: %+v", exhausted)
	}
}

func TestSpecReconcileIsStableAndCarriesLocalChannelStates(t *testing.T) {
	r := specReconciler(t, 3, []int64{100, 200})
	if _, err := r.SubmitRefund("rf-rec", "ord-rec", "chan-a", 500, 1000); err != nil {
		t.Fatal(err)
	}
	first := r.AttemptsOf("rf-rec")[0]
	if _, err := r.ReportOutcome("rf-rec", first.AttemptID, false, "rate_limited", 1000); err != nil {
		t.Fatal(err)
	}
	plan, err := r.ScheduleRetry("rf-rec", first.AttemptID, 1100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.QueryChannelResult("rf-rec", first.AttemptID, TerminalSuccess, 1300); err != nil {
		t.Fatal(err)
	}
	result1, err := r.ReconcileTerminal("rf-rec")
	if err != nil {
		t.Fatal(err)
	}
	result2, err := r.ReconcileTerminal("rf-rec")
	if err != nil || len(result2.Discrepancies) != 1 {
		t.Fatalf("repeated reconcile = %+v err=%v", result2, err)
	}
	d := result1.Discrepancies[0]
	if d.AttemptID != first.AttemptID || d.LocalState != AttemptFailedRetryable || d.ChannelState != TerminalSuccess || d.Reason == "" {
		t.Fatalf("discrepancy = %+v", d)
	}
	// The already-scheduled next attempt must be blocked from executing.
	if _, err := r.ScheduleRetry("rf-rec", plan.AttemptID, 1400); !errors.Is(err, ErrRefundSettled) {
		t.Fatalf("scheduled next attempt retry error = %v, want ErrRefundSettled", err)
	}
}

func TestSpecListExhaustedKeepsSubmissionOrder(t *testing.T) {
	r := specReconciler(t, 2, []int64{100})
	for _, id := range []string{"rf-zeta", "rf-alpha", "rf-mid"} {
		if _, err := r.SubmitRefund(id, "ord-"+id, "chan-a", 10, 0); err != nil {
			t.Fatal(err)
		}
		first := r.AttemptsOf(id)[0]
		if _, err := r.ReportOutcome(id, first.AttemptID, false, "rate_limited", 1); err != nil {
			t.Fatal(err)
		}
		plan, err := r.ScheduleRetry(id, first.AttemptID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.ReportOutcome(id, plan.AttemptID, false, "channel_busy", 2); err != nil {
			t.Fatal(err)
		}
		if _, err := r.ScheduleRetry(id, plan.AttemptID, 2); !errors.Is(err, ErrAttemptsExhausted) {
			t.Fatalf("%s exhaustion error = %v", id, err)
		}
	}
	got := r.ListExhausted()
	if len(got) != 3 {
		t.Fatalf("ListExhausted len = %d, want 3", len(got))
	}
	want := []string{"rf-zeta", "rf-alpha", "rf-mid"}
	for i, id := range want {
		if got[i].RefundID != id {
			t.Fatalf("ListExhausted[%d] = %q, want %q (full=%+v)", i, got[i].RefundID, id, got)
		}
	}
}

func TestSpecReportUnknownAttemptAndCrossRefundIsolation(t *testing.T) {
	r := specReconciler(t, 3, []int64{100})
	if _, err := r.SubmitRefund("rf-a", "ord-a", "chan-a", 100, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReportOutcome("rf-a", "att-does-not-exist", false, "timeout", 1); !errors.Is(err, ErrAttemptNotFound) {
		t.Fatalf("unknown attempt report error = %v, want ErrAttemptNotFound", err)
	}
	if _, err := r.ReportOutcome("rf-missing", "att-x-1", true, "", 1); !errors.Is(err, ErrRefundNotFound) {
		t.Fatalf("unknown refund report error = %v, want ErrRefundNotFound", err)
	}
	if _, err := r.ManualTakeover("rf-a", "   "); !errors.Is(err, ErrInvalidReason) {
		t.Fatalf("whitespace reason error = %v, want ErrInvalidReason", err)
	}
}

// TestRetrospectiveTimelines replays the three incident timelines from the
// postmortem and logs the exact tables used by docs/retrospective.md.
func TestRetrospectiveTimelines(t *testing.T) {
	const base01 int64 = 1796234400000 // 2026-12-03 02:00:00 +08:00

	r1 := specReconciler(t, 3, []int64{1000, 2000})
	o1, err := r1.SubmitRefund("RF-20261203-01", "ORD-20261203-7781", "wechat", 50000, base01)
	if err != nil {
		t.Fatal(err)
	}
	a1 := r1.AttemptsOf("RF-20261203-01")[0]
	t.Logf("RETRO section=01 submit order=%+v attempt=%+v", o1, a1)
	rep1, err := r1.ReportOutcome("RF-20261203-01", a1.AttemptID, false, "timeout", base01+32000)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("RETRO section=01 report seq=1 code=timeout class=%s state=%s", rep1.Classification, rep1.State)
	if _, err := r1.ScheduleRetry("RF-20261203-01", a1.AttemptID, base01+33000); !errors.Is(err, ErrUnknownResultMustQuery) {
		t.Fatalf("section01 blocked retry: %v", err)
	}
	q1, err := r1.QueryChannelResult("RF-20261203-01", a1.AttemptID, TerminalSuccess, base01+41000)
	if err != nil {
		t.Fatal(err)
	}
	rec1, err := r1.ReconcileTerminal("RF-20261203-01")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("RETRO section=01 query order.state=%s terminal=%s reconcile=%+v", q1.State, q1.ChannelTerminal, rec1)
	for _, a := range r1.AttemptsOf("RF-20261203-01") {
		t.Logf("RETRO section=01 row seq=%d code=%q class=%s nextAt=%d state=%s", a.Seq, a.ChannelCode, a.Classification, a.NextRetryAt, a.State)
	}
	if q1.State != RefundSucceeded || len(rec1.Discrepancies) != 1 {
		t.Fatalf("section01 final = %s rec=%+v", q1.State, rec1)
	}

	const base02 int64 = 1796234460000 // 02:01:00 +08:00
	r2 := specReconciler(t, 5, []int64{60000, 120000, 300000, 600000})
	o2, err := r2.SubmitRefund("RF-20261203-02", "ORD-20261203-7782", "alipay", 12800, base02)
	if err != nil {
		t.Fatal(err)
	}
	b1 := r2.AttemptsOf("RF-20261203-02")[0]
	rep2, err := r2.ReportOutcome("RF-20261203-02", b1.AttemptID, false, "account_closed", base02+1500)
	if err != nil {
		t.Fatal(err)
	}
	o2Now, _ := r2.GetRefund("RF-20261203-02")
	t.Logf("RETRO section=02 submit=%+v report=%+v order=%+v", o2, rep2, o2Now)
	if _, err := r2.ScheduleRetry("RF-20261203-02", b1.AttemptID, base02+2000); !errors.Is(err, ErrManualRequired) {
		t.Fatalf("section02 retry: %v", err)
	}
	for _, a := range r2.AttemptsOf("RF-20261203-02") {
		t.Logf("RETRO section=02 row seq=%d code=%q class=%s nextAt=%d state=%s", a.Seq, a.ChannelCode, a.Classification, a.NextRetryAt, a.State)
	}
	if o2Now.State != RefundManual || len(r2.AttemptsOf("RF-20261203-02")) != 1 {
		t.Fatalf("section02 final order=%+v attempts=%d", o2Now, len(r2.AttemptsOf("RF-20261203-02")))
	}

	const base03 int64 = 1796234520000 // 02:02:00 +08:00
	r3 := specReconciler(t, 3, []int64{1000, 2000})
	if _, err := r3.SubmitRefund("RF-20261203-03", "ORD-20261203-7783", "wechat", 39900, base03); err != nil {
		t.Fatal(err)
	}
	c1 := r3.AttemptsOf("RF-20261203-03")[0]
	rep3a, err := r3.ReportOutcome("RF-20261203-03", c1.AttemptID, false, "rate_limited", base03+800)
	if err != nil {
		t.Fatal(err)
	}
	rep3b, err := r3.ReportOutcome("RF-20261203-03", c1.AttemptID, false, "rate_limited", base03+1500)
	if err != nil {
		t.Fatal(err)
	}
	dupOrder, _ := r3.GetRefund("RF-20261203-03")
	t.Logf("RETRO section=03 duplicate reports same id=%v states=%s/%s attemptCount=%d", rep3a.AttemptID == rep3b.AttemptID, rep3a.State, rep3b.State, dupOrder.AttemptCount)
	planA, err := r3.ScheduleRetry("RF-20261203-03", c1.AttemptID, base03+1500)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r3.ReportOutcome("RF-20261203-03", planA.AttemptID, false, "channel_busy", base03+2600); err != nil {
		t.Fatal(err)
	}
	c2 := r3.AttemptsOf("RF-20261203-03")[1]
	planB, err := r3.ScheduleRetry("RF-20261203-03", c2.AttemptID, base03+2600)
	if err != nil {
		t.Fatal(err)
	}
	finalRep, err := r3.ReportOutcome("RF-20261203-03", planB.AttemptID, true, "", base03+4700)
	if err != nil {
		t.Fatal(err)
	}
	o3, _ := r3.GetRefund("RF-20261203-03")
	rec3, _ := r3.ReconcileTerminal("RF-20261203-03")
	t.Logf("RETRO section=03 planA=%+v planB=%+v finalReport=%+v order=%+v reconcile=%+v", planA, planB, finalRep, o3, rec3)
	for _, a := range r3.AttemptsOf("RF-20261203-03") {
		t.Logf("RETRO section=03 row seq=%d code=%q class=%s nextAt=%d state=%s", a.Seq, a.ChannelCode, a.Classification, a.NextRetryAt, a.State)
	}
	if o3.State != RefundSucceeded || len(r3.AttemptsOf("RF-20261203-03")) != 3 {
		t.Fatalf("section03 final order=%+v attempts=%d", o3, len(r3.AttemptsOf("RF-20261203-03")))
	}
}
