package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-billing-04"
)

func mustOpenBill(t *testing.T, r *impl.RefundTierRecalc, billID string, version int) {
	t.Helper()
	if err := r.OpenBill(billID, version); err != nil {
		t.Fatalf("OpenBill(%q, %d) failed: %v", billID, version, err)
	}
}

func mustAddUsageLine(t *testing.T, r *impl.RefundTierRecalc, billID, lineID string, units int, amountCents int64) {
	t.Helper()
	if err := r.AddUsageLine(billID, lineID, units, amountCents); err != nil {
		t.Fatalf("AddUsageLine(%q, %q) failed: %v", billID, lineID, err)
	}
}

func mustCloseBill(t *testing.T, r *impl.RefundTierRecalc, billID string) impl.Bill {
	t.Helper()
	bill, err := r.CloseBill(billID)
	if err != nil {
		t.Fatalf("CloseBill(%q) failed: %v", billID, err)
	}
	return bill
}

func mustSubmitRefund(t *testing.T, r *impl.RefundTierRecalc, billID, refundID string, units int, amountCents int64) impl.Refund {
	t.Helper()
	refund, err := r.SubmitRefund(billID, refundID, units, amountCents)
	if err != nil {
		t.Fatalf("SubmitRefund(%q, %q) failed: %v", billID, refundID, err)
	}
	return refund
}

func mustAllocate(t *testing.T, r *impl.RefundTierRecalc, refundID string) map[string]int64 {
	t.Helper()
	allocation, err := r.AllocateByLine(refundID)
	if err != nil {
		t.Fatalf("AllocateByLine(%q) failed: %v", refundID, err)
	}
	return allocation
}

func mustRecalc(t *testing.T, r *impl.RefundTierRecalc, billID string) int64 {
	t.Helper()
	delta, err := r.RecalcOpenTiers(billID)
	if err != nil {
		t.Fatalf("RecalcOpenTiers(%q) failed: %v", billID, err)
	}
	return delta
}

func mustPostAdjustment(t *testing.T, r *impl.RefundTierRecalc, billID string) impl.Adjustment {
	t.Helper()
	adjustment, err := r.PostAdjustment(billID)
	if err != nil {
		t.Fatalf("PostAdjustment(%q) failed: %v", billID, err)
	}
	return adjustment
}

func mustLinkVersion(t *testing.T, r *impl.RefundTierRecalc, adjustmentID string, version int) {
	t.Helper()
	if err := r.LinkBillVersion(adjustmentID, version); err != nil {
		t.Fatalf("LinkBillVersion(%q, %d) failed: %v", adjustmentID, version, err)
	}
}

func singleLineBill(t *testing.T, r *impl.RefundTierRecalc) {
	t.Helper()
	mustOpenBill(t, r, "b1", 1)
	mustAddUsageLine(t, r, "b1", "l1", 300, 26000)
	mustCloseBill(t, r, "b1")
}

func TestOpenBillRejectsDuplicateAndInvalid(t *testing.T) {
	r := impl.NewReversalBook()
	mustOpenBill(t, r, "b1", 1)

	if err := r.OpenBill("b1", 2); !errors.Is(err, impl.ErrBillExists) {
		t.Fatalf("duplicate bill error = %v, want ErrBillExists", err)
	}
	if err := r.OpenBill("b2", 0); !errors.Is(err, impl.ErrInvalidBill) {
		t.Fatalf("zero version error = %v, want ErrInvalidBill", err)
	}
	if err := r.OpenBill("", 1); !errors.Is(err, impl.ErrInvalidBill) {
		t.Fatalf("empty bill id error = %v, want ErrInvalidBill", err)
	}
}

func TestCloseBillBuildsTierSegments(t *testing.T) {
	r := impl.NewReversalBook()
	mustOpenBill(t, r, "b1", 1)
	mustAddUsageLine(t, r, "b1", "l1", 300, 26000)
	bill := mustCloseBill(t, r, "b1")

	if bill.TotalUnits != 300 || bill.TotalCents != 26000 || !bill.Closed {
		t.Fatalf("bill totals = units %d cents %d closed %v", bill.TotalUnits, bill.TotalCents, bill.Closed)
	}
	if len(bill.Segments) != 3 {
		t.Fatalf("segments = %d, want 3", len(bill.Segments))
	}
	want := []impl.TierSegment{
		{Index: 0, Units: 100, UnitPrice: impl.UnitPriceTierOne, AmountCents: 10000},
		{Index: 1, Units: 200, UnitPrice: impl.UnitPriceTierTwo, AmountCents: 16000},
		{Index: 2, Units: 0, UnitPrice: impl.UnitPriceTierThree, AmountCents: 0},
	}
	for i := range want {
		if bill.Segments[i].Index != want[i].Index || bill.Segments[i].Units != want[i].Units ||
			bill.Segments[i].UnitPrice != want[i].UnitPrice || bill.Segments[i].AmountCents != want[i].AmountCents {
			t.Fatalf("segment[%d] = %+v, want %+v", i, bill.Segments[i], want[i])
		}
	}
	if _, err := r.CloseBill("b1"); !errors.Is(err, impl.ErrBillAlreadyClosed) {
		t.Fatalf("second CloseBill error = %v, want ErrBillAlreadyClosed", err)
	}
}

func TestRefundRequiresClosedBill(t *testing.T) {
	r := impl.NewReversalBook()
	mustOpenBill(t, r, "b1", 1)
	mustAddUsageLine(t, r, "b1", "l1", 300, 26000)

	if _, err := r.SubmitRefund("b1", "rf1", 50, 4000); !errors.Is(err, impl.ErrBillOpen) {
		t.Fatalf("refund on open bill error = %v, want ErrBillOpen", err)
	}
	if _, err := r.SubmitRefund("missing", "rf1", 50, 4000); !errors.Is(err, impl.ErrBillNotFound) {
		t.Fatalf("refund on missing bill error = %v, want ErrBillNotFound", err)
	}
}

func TestSubmitRefundValidatesAmountAndUnits(t *testing.T) {
	r := impl.NewReversalBook()
	mustOpenBill(t, r, "b1", 1)
	mustAddUsageLine(t, r, "b1", "l1", 300, 26000)
	mustCloseBill(t, r, "b1")

	if _, err := r.SubmitRefund("b1", "rf0", 0, 100); !errors.Is(err, impl.ErrInvalidRefund) {
		t.Fatalf("zero units error = %v, want ErrInvalidRefund", err)
	}
	if _, err := r.SubmitRefund("b1", "rf1", 301, 100); !errors.Is(err, impl.ErrInvalidRefund) {
		t.Fatalf("over units error = %v, want ErrInvalidRefund", err)
	}
	if _, err := r.SubmitRefund("b1", "rf2", 10, 0); !errors.Is(err, impl.ErrInvalidRefund) {
		t.Fatalf("zero amount error = %v, want ErrInvalidRefund", err)
	}
	if _, err := r.SubmitRefund("b1", "rf3", 10, 26001); !errors.Is(err, impl.ErrInvalidRefund) {
		t.Fatalf("over amount error = %v, want ErrInvalidRefund", err)
	}
	mustSubmitRefund(t, r, "b1", "rf4", 10, 1000)
	if _, err := r.SubmitRefund("b1", "rf4", 10, 1000); !errors.Is(err, impl.ErrRefundExists) {
		t.Fatalf("duplicate refund error = %v, want ErrRefundExists", err)
	}
}

func TestAllocateByLineUsesOriginalAmounts(t *testing.T) {
	r := impl.NewReversalBook()
	mustOpenBill(t, r, "b1", 1)
	mustAddUsageLine(t, r, "b1", "l1", 100, 10000)
	mustAddUsageLine(t, r, "b1", "l2", 200, 16000)
	mustCloseBill(t, r, "b1")
	refund := mustSubmitRefund(t, r, "b1", "rf1", 150, 13000)

	allocation := mustAllocate(t, r, refund.ID)
	if allocation["l1"] != 5000 || allocation["l2"] != 8000 {
		t.Fatalf("allocation = %+v, want l1=5000 l2=8000", allocation)
	}
	if len(allocation) != 2 {
		t.Fatalf("allocation size = %d, want 2", len(allocation))
	}
}

func TestAllocateByLineIsIdempotent(t *testing.T) {
	r := impl.NewReversalBook()
	mustOpenBill(t, r, "b1", 1)
	mustAddUsageLine(t, r, "b1", "l1", 100, 10000)
	mustAddUsageLine(t, r, "b1", "l2", 200, 16000)
	mustCloseBill(t, r, "b1")
	refund := mustSubmitRefund(t, r, "b1", "rf1", 150, 13000)

	first := mustAllocate(t, r, refund.ID)
	second := mustAllocate(t, r, refund.ID)
	if first["l1"] != second["l1"] || first["l2"] != second["l2"] {
		t.Fatalf("second allocation = %+v, want %+v", second, first)
	}
	bill, err := r.Bill("b1")
	if err != nil {
		t.Fatalf("Bill(b1) failed: %v", err)
	}
	if bill.RefundedCents != 13000 || bill.RefundedUnits != 150 {
		t.Fatalf("refunded = units %d cents %d, want 150 and 13000", bill.RefundedUnits, bill.RefundedCents)
	}
}

func TestRecalcOpenTiersReducesOpenSegment(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)
	refund := mustSubmitRefund(t, r, "b1", "rf1", 50, 4000)
	mustAllocate(t, r, refund.ID)

	if delta := mustRecalc(t, r, "b1"); delta != -4000 {
		t.Fatalf("delta = %d, want -4000", delta)
	}
	bill, err := r.Bill("b1")
	if err != nil {
		t.Fatalf("Bill(b1) failed: %v", err)
	}
	if bill.Segments[0].AmountCents != 10000 || bill.Segments[1].AmountCents != 12000 {
		t.Fatalf("segments after recalc = %+v", bill.Segments)
	}
	if bill.TotalCents != 26000 {
		t.Fatalf("bill total = %d, want original 26000", bill.TotalCents)
	}
}

func TestRecalcKeepsSettledTierAmount(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)
	if err := r.FreezeSettledTiers("b1", []int{0}); err != nil {
		t.Fatalf("FreezeSettledTiers failed: %v", err)
	}
	refund := mustSubmitRefund(t, r, "b1", "rf1", 50, 4000)
	mustAllocate(t, r, refund.ID)

	if delta := mustRecalc(t, r, "b1"); delta != -4000 {
		t.Fatalf("delta = %d, want -4000", delta)
	}
	bill, err := r.Bill("b1")
	if err != nil {
		t.Fatalf("Bill(b1) failed: %v", err)
	}
	if bill.Segments[0].AmountCents != 10000 || !bill.Segments[0].Settled {
		t.Fatalf("settled segment = %+v", bill.Segments[0])
	}
	if bill.Segments[1].AmountCents != 12000 {
		t.Fatalf("open segment = %+v", bill.Segments[1])
	}
}

func TestRecalcTwiceSecondDeltaZero(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)
	refund := mustSubmitRefund(t, r, "b1", "rf1", 50, 4000)
	mustAllocate(t, r, refund.ID)

	if delta := mustRecalc(t, r, "b1"); delta != -4000 {
		t.Fatalf("first delta = %d, want -4000", delta)
	}
	if delta := mustRecalc(t, r, "b1"); delta != 0 {
		t.Fatalf("second delta = %d, want 0", delta)
	}
}

func TestFullRefundDeltaEqualsOriginalAmount(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)
	refund := mustSubmitRefund(t, r, "b1", "rf1", 300, 26000)
	mustAllocate(t, r, refund.ID)

	if delta := mustRecalc(t, r, "b1"); delta != -26000 {
		t.Fatalf("full refund delta = %d, want -26000", delta)
	}
	adjustment := mustPostAdjustment(t, r, "b1")
	if adjustment.DeltaCents != -26000 {
		t.Fatalf("adjustment delta = %d, want -26000", adjustment.DeltaCents)
	}
}

func TestLinkAdjustmentBindsOriginalVersion(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)
	refund := mustSubmitRefund(t, r, "b1", "rf1", 50, 4000)
	mustAllocate(t, r, refund.ID)
	mustRecalc(t, r, "b1")
	adjustment := mustPostAdjustment(t, r, "b1")

	if err := r.LinkBillVersion(adjustment.ID, 2); !errors.Is(err, impl.ErrVersionMismatch) {
		t.Fatalf("wrong version error = %v, want ErrVersionMismatch", err)
	}
	if delta, err := r.AuditDelta("b1"); err != nil || delta != 0 {
		t.Fatalf("audit before link = %d, %v, want 0", delta, err)
	}
	mustLinkVersion(t, r, adjustment.ID, 1)
	if delta, err := r.AuditDelta("b1"); err != nil || delta != -4000 {
		t.Fatalf("audit after link = %d, %v, want -4000", delta, err)
	}
	if err := r.LinkBillVersion(adjustment.ID, 1); !errors.Is(err, impl.ErrAdjustmentPosted) {
		t.Fatalf("second link error = %v, want ErrAdjustmentPosted", err)
	}
}

func TestPostAdjustmentWithoutDeltaRejected(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)

	if delta := mustRecalc(t, r, "b1"); delta != 0 {
		t.Fatalf("recalc without refund = %d, want 0", delta)
	}
	if _, err := r.PostAdjustment("b1"); !errors.Is(err, impl.ErrNoAdjustment) {
		t.Fatalf("post without delta error = %v, want ErrNoAdjustment", err)
	}
}

func TestAuditDeltaSumsMultipleAdjustments(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)

	first := mustSubmitRefund(t, r, "b1", "rf1", 50, 4000)
	mustAllocate(t, r, first.ID)
	if delta := mustRecalc(t, r, "b1"); delta != -4000 {
		t.Fatalf("first delta = %d, want -4000", delta)
	}
	firstAdjustment := mustPostAdjustment(t, r, "b1")
	mustLinkVersion(t, r, firstAdjustment.ID, 1)

	second := mustSubmitRefund(t, r, "b1", "rf2", 50, 4000)
	mustAllocate(t, r, second.ID)
	if delta := mustRecalc(t, r, "b1"); delta != -4000 {
		t.Fatalf("second delta = %d, want -4000", delta)
	}
	secondAdjustment := mustPostAdjustment(t, r, "b1")
	mustLinkVersion(t, r, secondAdjustment.ID, 1)

	if delta, err := r.AuditDelta("b1"); err != nil || delta != -8000 {
		t.Fatalf("audit delta = %d, %v, want -8000", delta, err)
	}
}

func TestRefundsKeepSubmissionOrder(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)

	first := mustSubmitRefund(t, r, "b1", "rf1", 50, 4000)
	second := mustSubmitRefund(t, r, "b1", "rf2", 30, 2400)
	refunds := r.Refunds("b1")
	if len(refunds) != 2 {
		t.Fatalf("refund count = %d, want 2", len(refunds))
	}
	if refunds[0].ID != first.ID || refunds[1].ID != second.ID {
		t.Fatalf("refund order = %q, %q", refunds[0].ID, refunds[1].ID)
	}
	if refunds[1].AmountCents != 2400 || refunds[1].Units != 30 {
		t.Fatalf("second refund = %+v", refunds[1])
	}
}

func TestSnapshotRestoresBillAndAdjustment(t *testing.T) {
	r := impl.NewReversalBook()
	singleLineBill(t, r)
	refund := mustSubmitRefund(t, r, "b1", "rf1", 50, 4000)
	mustAllocate(t, r, refund.ID)
	mustRecalc(t, r, "b1")
	adjustment := mustPostAdjustment(t, r, "b1")
	mustLinkVersion(t, r, adjustment.ID, 1)

	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewReversalBook()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	bill, err := restored.Bill("b1")
	if err != nil {
		t.Fatalf("restored Bill(b1) failed: %v", err)
	}
	if bill.TotalCents != 26000 || bill.RefundedCents != 4000 || bill.Segments[1].AmountCents != 12000 {
		t.Fatalf("restored bill = %+v", bill)
	}
	if delta, err := restored.AuditDelta("b1"); err != nil || delta != -4000 {
		t.Fatalf("restored audit = %d, %v, want -4000", delta, err)
	}
	if refunds := restored.Refunds("b1"); len(refunds) != 1 || !refunds[0].Allocated {
		t.Fatalf("restored refunds = %+v", refunds)
	}
}
