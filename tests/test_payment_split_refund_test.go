package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-payment-02"
)

func newAllocator(t *testing.T) *impl.SplitRefundAllocator {
	t.Helper()
	return impl.NewSplitRefundAllocator()
}

func splitLine(seq int, payee string, amount int64) impl.SplitLine {
	return impl.SplitLine{LineSeq: seq, PayeeID: payee, Amount: amount}
}

func registerPlan(t *testing.T, a *impl.SplitRefundAllocator, paymentID string, lines []impl.SplitLine) impl.SplitPlan {
	t.Helper()
	plan, err := a.RegisterSplitPlan(paymentID, lines)
	if err != nil {
		t.Fatalf("RegisterSplitPlan(%q) failed: %v", paymentID, err)
	}
	return plan
}

func requestRefund(t *testing.T, a *impl.SplitRefundAllocator, refundID, paymentID string, amount int64) impl.Refund {
	t.Helper()
	refund, err := a.RequestRefund(refundID, paymentID, amount)
	if err != nil {
		t.Fatalf("RequestRefund(%q) failed: %v", refundID, err)
	}
	return refund
}

func planAt(t *testing.T, a *impl.SplitRefundAllocator, paymentID string) impl.SplitPlan {
	t.Helper()
	plan, ok := a.PlanAt(paymentID)
	if !ok {
		t.Fatalf("PlanAt(%q) missing", paymentID)
	}
	return plan
}

func refundable(t *testing.T, a *impl.SplitRefundAllocator, paymentID string) int64 {
	t.Helper()
	amount, err := a.QueryRefundable(paymentID)
	if err != nil {
		t.Fatalf("QueryRefundable(%q) failed: %v", paymentID, err)
	}
	return amount
}

func TestRegisterSplitPlanRejectsInvalidInput(t *testing.T) {
	a := impl.NewSplitRefundAllocator()
	if _, err := a.RegisterSplitPlan("p1", nil); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("empty plan error = %v, want ErrInvalidPlan", err)
	}
	if _, err := a.RegisterSplitPlan("", []impl.SplitLine{splitLine(1, "payee-a", 100)}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("empty payment id error = %v, want ErrInvalidPlan", err)
	}
	if _, err := a.RegisterSplitPlan("p1", []impl.SplitLine{splitLine(0, "payee-a", 100)}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("zero line sequence error = %v, want ErrInvalidPlan", err)
	}
	if _, err := a.RegisterSplitPlan("p1", []impl.SplitLine{splitLine(1, "", 100)}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("empty payee error = %v, want ErrInvalidPlan", err)
	}
	if _, err := a.RegisterSplitPlan("p1", []impl.SplitLine{splitLine(1, "payee-a", 0)}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("zero line amount error = %v, want ErrInvalidPlan", err)
	}
}

func TestRegisterSplitPlanRejectsDuplicatePayment(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{splitLine(1, "payee-a", 100)})
	if _, err := a.RegisterSplitPlan("p1", []impl.SplitLine{splitLine(1, "payee-a", 100)}); !errors.Is(err, impl.ErrPlanExists) {
		t.Fatalf("duplicate plan error = %v, want ErrPlanExists", err)
	}
}

func TestRegisterSplitPlanRejectsDuplicateLineSequence(t *testing.T) {
	a := newAllocator(t)
	lines := []impl.SplitLine{splitLine(1, "payee-a", 100), splitLine(1, "payee-b", 50)}
	if _, err := a.RegisterSplitPlan("p1", lines); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("duplicate line sequence error = %v, want ErrInvalidPlan", err)
	}
}

func TestQueryRefundableSumsSplitLines(t *testing.T) {
	a := newAllocator(t)
	plan := registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 150),
		splitLine(3, "payee-c", 50),
	})
	if len(plan.Lines) != 3 || plan.Lines[0].LineSeq != 1 || plan.Lines[2].LineSeq != 3 {
		t.Fatalf("plan lines = %+v, want three lines in sequence order", plan.Lines)
	}
	if got := refundable(t, a, "p1"); got != 300 {
		t.Fatalf("refundable = %d, want 300", got)
	}
	lineAmount, err := a.QueryLineRefundable("p1", 2)
	if err != nil {
		t.Fatalf("QueryLineRefundable(p1, 2) failed: %v", err)
	}
	if lineAmount != 150 {
		t.Fatalf("line 2 refundable = %d, want 150", lineAmount)
	}
	if _, err := a.QueryLineRefundable("p1", 9); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("unknown line error = %v, want ErrLineNotFound", err)
	}
	if _, err := a.QueryRefundable("missing"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestRequestRefundReservesAvailable(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 200),
	})
	refund := requestRefund(t, a, "r1", "p1", 120)
	if refund.Status != impl.RefundReserved || refund.Reserved != 120 || refund.Allocated != 0 {
		t.Fatalf("refund = %+v, want reserved 120", refund)
	}
	if got := refundable(t, a, "p1"); got != 180 {
		t.Fatalf("refundable after reservation = %d, want 180", got)
	}
	total := int64(0)
	for seq := 1; seq <= 2; seq++ {
		amount, err := a.QueryLineRefundable("p1", seq)
		if err != nil {
			t.Fatalf("QueryLineRefundable(p1, %d) failed: %v", seq, err)
		}
		total += amount
	}
	if total != 300 {
		t.Fatalf("line refundable total = %d, want 300 before allocation", total)
	}
}

func TestRequestRefundRejectsInvalidAmounts(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{splitLine(1, "payee-a", 100)})
	if _, err := a.RequestRefund("r1", "p1", 101); !errors.Is(err, impl.ErrRefundExceeds) {
		t.Fatalf("over refund error = %v, want ErrRefundExceeds", err)
	}
	if _, err := a.RequestRefund("r1", "p1", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero refund error = %v, want ErrInvalidAmount", err)
	}
	requestRefund(t, a, "r1", "p1", 40)
	if _, err := a.RequestRefund("r1", "p1", 40); !errors.Is(err, impl.ErrRefundExists) {
		t.Fatalf("duplicate refund error = %v, want ErrRefundExists", err)
	}
	if _, err := a.RequestRefund("r2", "missing", 10); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("refund on unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestAllocateReversalRemainderByLineSequence(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 100),
		splitLine(3, "payee-c", 100),
	})
	requestRefund(t, a, "r1", "p1", 100)
	reversals, err := a.AllocateReversal("r1")
	if err != nil {
		t.Fatalf("AllocateReversal(r1) failed: %v", err)
	}
	want := []int64{34, 33, 33}
	if len(reversals) != len(want) {
		t.Fatalf("reversal count = %d, want %d: %+v", len(reversals), len(want), reversals)
	}
	sum := int64(0)
	for i, reversal := range reversals {
		if reversal.LineSeq != i+1 || reversal.Amount != want[i] {
			t.Fatalf("reversal %d = %+v, want line %d amount %d", i, reversal, i+1, want[i])
		}
		sum += reversal.Amount
	}
	if sum != 100 {
		t.Fatalf("reversal sum = %d, want 100", sum)
	}
	refund, ok := a.RefundAt("r1")
	if !ok || refund.Status != impl.RefundAllocated || refund.Allocated != 100 {
		t.Fatalf("refund after allocation = %+v, want allocated 100", refund)
	}
	if got := refundable(t, a, "p1"); got != 200 {
		t.Fatalf("refundable after allocation = %d, want 200", got)
	}
	wantLines := []int64{66, 67, 67}
	for i, wantAmount := range wantLines {
		amount, err := a.QueryLineRefundable("p1", i+1)
		if err != nil {
			t.Fatalf("QueryLineRefundable(p1, %d) failed: %v", i+1, err)
		}
		if amount != wantAmount {
			t.Fatalf("line %d refundable = %d, want %d", i+1, amount, wantAmount)
		}
	}
}

func TestAllocateReversalCapsAtLineRemaining(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 3),
		splitLine(2, "payee-b", 197),
	})
	requestRefund(t, a, "r1", "p1", 100)
	reversals, err := a.AllocateReversal("r1")
	if err != nil {
		t.Fatalf("AllocateReversal(r1) failed: %v", err)
	}
	if len(reversals) != 2 || reversals[0].Amount != 2 || reversals[1].Amount != 98 {
		t.Fatalf("reversals = %+v, want 2 and 98", reversals)
	}
	plan := planAt(t, a, "p1")
	for _, line := range plan.Lines {
		if line.Refunded > line.Amount {
			t.Fatalf("line %d refunded %d exceeds amount %d", line.LineSeq, line.Refunded, line.Amount)
		}
	}
}

func TestAllocateReversalIsIdempotent(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 100),
		splitLine(3, "payee-c", 100),
	})
	requestRefund(t, a, "r1", "p1", 100)
	first, err := a.AllocateReversal("r1")
	if err != nil {
		t.Fatalf("first AllocateReversal failed: %v", err)
	}
	second, err := a.AllocateReversal("r1")
	if err != nil {
		t.Fatalf("second AllocateReversal failed: %v", err)
	}
	if len(first) != len(second) {
		t.Fatalf("reversal count changed: %d then %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("reversal %d changed: %+v then %+v", i, first[i], second[i])
		}
	}
	if got := refundable(t, a, "p1"); got != 200 {
		t.Fatalf("refundable = %d, want 200 after repeated allocation", got)
	}
	plan := planAt(t, a, "p1")
	if plan.Lines[0].Refunded != 34 || plan.Lines[1].Refunded != 33 || plan.Lines[2].Refunded != 33 {
		t.Fatalf("line refunded values = %d/%d/%d, want 34/33/33", plan.Lines[0].Refunded, plan.Lines[1].Refunded, plan.Lines[2].Refunded)
	}
}

func TestSettledLineGetsRecoveryNotReduction(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 100),
	})
	settled, err := a.SettleLine("p1", 2)
	if err != nil {
		t.Fatalf("SettleLine(p1, 2) failed: %v", err)
	}
	if !settled.Settled {
		t.Fatalf("line after settle = %+v, want settled", settled)
	}
	if _, err := a.SettleLine("p1", 2); !errors.Is(err, impl.ErrLineAlreadySettled) {
		t.Fatalf("repeated settle error = %v, want ErrLineAlreadySettled", err)
	}
	requestRefund(t, a, "r1", "p1", 100)
	if _, err := a.AllocateReversal("r1"); err != nil {
		t.Fatalf("AllocateReversal(r1) failed: %v", err)
	}
	plan := planAt(t, a, "p1")
	line2 := plan.Lines[1]
	if line2.Refunded != 0 || line2.Recovered != 50 || line2.Amount != 100 {
		t.Fatalf("settled line = %+v, want refunded 0 recovered 50 amount 100", line2)
	}
	orders, err := a.IssueRecovery("r1")
	if err != nil {
		t.Fatalf("IssueRecovery(r1) failed: %v", err)
	}
	if len(orders) != 1 || orders[0].LineSeq != 2 || orders[0].Amount != 50 || orders[0].RefundID != "r1" {
		t.Fatalf("recovery orders = %+v, want one 50 unit order on line 2", orders)
	}
	if planAt(t, a, "p1").Lines[1].Refunded != 0 {
		t.Fatalf("settled line refunded balance changed after recovery")
	}
}

func TestIssueRecoveryIsIdempotent(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 100),
	})
	if _, err := a.SettleLine("p1", 2); err != nil {
		t.Fatalf("SettleLine(p1, 2) failed: %v", err)
	}
	requestRefund(t, a, "r1", "p1", 100)
	if _, err := a.AllocateReversal("r1"); err != nil {
		t.Fatalf("AllocateReversal(r1) failed: %v", err)
	}
	first, err := a.IssueRecovery("r1")
	if err != nil {
		t.Fatalf("first IssueRecovery failed: %v", err)
	}
	second, err := a.IssueRecovery("r1")
	if err != nil {
		t.Fatalf("second IssueRecovery failed: %v", err)
	}
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("recovery order count = %d then %d, want 1 and 1", len(first), len(second))
	}
	if first[0] != second[0] {
		t.Fatalf("recovery order changed: %+v then %+v", first[0], second[0])
	}
	if planAt(t, a, "p1").Lines[1].Recovered != 50 {
		t.Fatalf("recovered amount = %d, want 50 after repeated issue", planAt(t, a, "p1").Lines[1].Recovered)
	}
}

func TestCloseRefundReleasesReservation(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 100),
	})
	requestRefund(t, a, "r1", "p1", 80)
	if got := refundable(t, a, "p1"); got != 120 {
		t.Fatalf("refundable after reservation = %d, want 120", got)
	}
	closed, err := a.CloseRefund("r1")
	if err != nil {
		t.Fatalf("CloseRefund(r1) failed: %v", err)
	}
	if closed.Status != impl.RefundClosed {
		t.Fatalf("closed refund status = %q, want %q", closed.Status, impl.RefundClosed)
	}
	if got := refundable(t, a, "p1"); got != 200 {
		t.Fatalf("refundable after close = %d, want 200", got)
	}
	if _, err := a.AllocateReversal("r1"); !errors.Is(err, impl.ErrRefundClosed) {
		t.Fatalf("allocate closed refund error = %v, want ErrRefundClosed", err)
	}
	if _, err := a.CloseRefund("r1"); !errors.Is(err, impl.ErrRefundClosed) {
		t.Fatalf("repeated close error = %v, want ErrRefundClosed", err)
	}
}

func TestCompleteRefundRequiresAllocation(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{splitLine(1, "payee-a", 100)})
	requestRefund(t, a, "r1", "p1", 50)
	if _, err := a.CompleteRefund("r1"); !errors.Is(err, impl.ErrRefundNotAllocated) {
		t.Fatalf("complete before allocation error = %v, want ErrRefundNotAllocated", err)
	}
	if _, err := a.AllocateReversal("r1"); err != nil {
		t.Fatalf("AllocateReversal(r1) failed: %v", err)
	}
	completed, err := a.CompleteRefund("r1")
	if err != nil {
		t.Fatalf("CompleteRefund(r1) failed: %v", err)
	}
	if completed.Status != impl.RefundCompleted {
		t.Fatalf("completed refund status = %q, want %q", completed.Status, impl.RefundCompleted)
	}
	if _, err := a.CloseRefund("r1"); !errors.Is(err, impl.ErrRefundClosed) {
		t.Fatalf("close completed refund error = %v, want ErrRefundClosed", err)
	}
	if _, ok := a.RefundAt("r1"); !ok {
		t.Fatalf("completed refund missing from lookup")
	}
}

func TestRebuildFromSnapshotRestoresLines(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{
		splitLine(1, "payee-a", 100),
		splitLine(2, "payee-b", 100),
	})
	requestRefund(t, a, "r1", "p1", 80)
	if _, err := a.AllocateReversal("r1"); err != nil {
		t.Fatalf("AllocateReversal(r1) failed: %v", err)
	}
	if got := refundable(t, a, "p1"); got != 120 {
		t.Fatalf("refundable before rebuild = %d, want 120", got)
	}
	snapshot := impl.SplitSnapshot{PaymentID: "p1", Lines: []impl.SplitLine{
		{LineSeq: 1, PayeeID: "payee-a", Amount: 100},
		{LineSeq: 2, PayeeID: "payee-b", Amount: 100},
	}}
	if err := a.RebuildFromSnapshot(snapshot); err != nil {
		t.Fatalf("RebuildFromSnapshot failed: %v", err)
	}
	if got := refundable(t, a, "p1"); got != 200 {
		t.Fatalf("refundable after rebuild = %d, want 200", got)
	}
	lineAmount, err := a.QueryLineRefundable("p1", 1)
	if err != nil {
		t.Fatalf("QueryLineRefundable after rebuild failed: %v", err)
	}
	if lineAmount != 100 {
		t.Fatalf("line 1 refundable after rebuild = %d, want 100", lineAmount)
	}
	if got := planAt(t, a, "p1").Lines[0].Refunded; got != 0 {
		t.Fatalf("line 1 refunded after rebuild = %d, want 0", got)
	}
	if _, ok := a.RefundAt("r1"); ok {
		t.Fatalf("refund record still visible after rebuild")
	}
	bad := impl.SplitSnapshot{PaymentID: "p1", Lines: []impl.SplitLine{{LineSeq: 1, PayeeID: "payee-a", Amount: 0}}}
	if err := a.RebuildFromSnapshot(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("invalid snapshot error = %v, want ErrInvalidSnapshot", err)
	}
}

func TestConcurrentRefundReservationsRespectAvailable(t *testing.T) {
	a := newAllocator(t)
	registerPlan(t, a, "p1", []impl.SplitLine{splitLine(1, "payee-a", 100)})
	const workers = 10
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := a.RequestRefund(fmt.Sprintf("r-%d", n), "p1", 30)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	accepted := 0
	rejected := 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrRefundExceeds):
			rejected++
		default:
			t.Fatalf("unexpected concurrent refund error: %v", err)
		}
	}
	if accepted != 3 || rejected != 7 {
		t.Fatalf("accepted = %d rejected = %d, want 3 and 7", accepted, rejected)
	}
	if got := refundable(t, a, "p1"); got != 10 {
		t.Fatalf("refundable after concurrent reservations = %d, want 10", got)
	}
}
