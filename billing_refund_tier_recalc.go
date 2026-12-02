package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBill        = errors.New("invalid bill")
	ErrBillExists         = errors.New("bill already exists")
	ErrBillNotFound       = errors.New("bill not found")
	ErrBillOpen           = errors.New("bill is still open")
	ErrBillAlreadyClosed  = errors.New("bill already closed")
	ErrInvalidLine        = errors.New("invalid usage line")
	ErrLineExists         = errors.New("usage line already exists")
	ErrInvalidRefund      = errors.New("invalid refund")
	ErrRefundExists       = errors.New("refund already exists")
	ErrRefundNotFound     = errors.New("refund not found")
	ErrTierIndex          = errors.New("tier index out of range")
	ErrNoAdjustment       = errors.New("no adjustment delta to post")
	ErrAdjustmentNotFound = errors.New("adjustment not found")
	ErrVersionMismatch    = errors.New("bill version mismatch")
	ErrAdjustmentPosted   = errors.New("adjustment already posted")
	ErrBadSnapshot        = errors.New("malformed billing snapshot")
)

// Tier boundaries in usage units and their unit prices in cents.
const (
	UsageTierOneLimit  = 100
	UsageTierTwoLimit  = 500
	UnitPriceTierOne   = 100
	UnitPriceTierTwo   = 80
	UnitPriceTierThree = 60
)

// UsageLine is one original usage line inside a bill snapshot.
type UsageLine struct {
	ID          string
	Units       int
	AmountCents int64
}

// TierSegment is one tier band of the shared cumulative usage.
type TierSegment struct {
	Index       int
	Units       int
	UnitPrice   int64
	AmountCents int64
	Settled     bool
}

// Bill is one closed billing period with its snapshot lines and tier segments.
type Bill struct {
	ID            string
	Version       int
	Lines         []UsageLine
	Segments      []TierSegment
	TotalUnits    int
	TotalCents    int64
	RefundedUnits int
	RefundedCents int64
	Closed        bool
	PendingDelta  int64
}

// Refund is one refund request against a closed bill.
type Refund struct {
	ID          string
	BillID      string
	Units       int
	AmountCents int64
	Allocated   bool
	Allocation  map[string]int64
}

// Adjustment is one delta line produced by recalculating open tier segments.
type Adjustment struct {
	ID          string
	BillID      string
	BillVersion int
	DeltaCents  int64
	Posted      bool
}

// RefundTierRecalc owns bills, refunds and tier adjustments.
type RefundTierRecalc struct {
}

// NewReversalBook builds an empty reversal book.
func NewReversalBook() *RefundTierRecalc {
	return &RefundTierRecalc{}
}

// OpenBill creates one draft billing period.
func (r *RefundTierRecalc) OpenBill(billID string, version int) error {
	return errNotImplemented
}

// AddUsageLine appends one usage line to an open bill.
func (r *RefundTierRecalc) AddUsageLine(billID, lineID string, units int, amountCents int64) error {
	return errNotImplemented
}

// CloseBill freezes the snapshot and builds the tier segments.
func (r *RefundTierRecalc) CloseBill(billID string) (Bill, error) {
	return Bill{}, errNotImplemented
}

// Bill returns a copy of one bill.
func (r *RefundTierRecalc) Bill(billID string) (Bill, error) {
	return Bill{}, errNotImplemented
}

// SubmitRefund accepts one refund against a closed bill.
func (r *RefundTierRecalc) SubmitRefund(billID, refundID string, units int, amountCents int64) (Refund, error) {
	return Refund{}, errNotImplemented
}

// AllocateByLine distributes the refund amount across original usage lines.
func (r *RefundTierRecalc) AllocateByLine(refundID string) (map[string]int64, error) {
	return nil, errNotImplemented
}

// FreezeSettledTiers marks tier segments as settled and frozen.
func (r *RefundTierRecalc) FreezeSettledTiers(billID string, tiers []int) error {
	return errNotImplemented
}

// RecalcOpenTiers recomputes only unsettled tier segments and returns the delta.
func (r *RefundTierRecalc) RecalcOpenTiers(billID string) (int64, error) {
	return 0, errNotImplemented
}

// PostAdjustment turns the pending recalc delta into one adjustment line.
func (r *RefundTierRecalc) PostAdjustment(billID string) (Adjustment, error) {
	return Adjustment{}, errNotImplemented
}

// LinkBillVersion binds an adjustment to the original bill version.
func (r *RefundTierRecalc) LinkBillVersion(adjustmentID string, version int) error {
	return errNotImplemented
}

// AuditDelta sums every posted adjustment of one bill.
func (r *RefundTierRecalc) AuditDelta(billID string) (int64, error) {
	return 0, errNotImplemented
}

// Refunds lists refunds of one bill in submission order.
func (r *RefundTierRecalc) Refunds(billID string) []Refund {
	return nil
}

// Snapshot exports the whole reversal book.
func (r *RefundTierRecalc) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the reversal book with an exported snapshot.
func (r *RefundTierRecalc) Restore(data []byte) error {
	return errNotImplemented
}
