package task

import (
	"encoding/json"
	"errors"
	"fmt"
)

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

// Snapshot format marker and schema version for the serialized reversal book.
const (
	snapshotMagic  = "gsb/batch56-go-app-billing-04/refund-tier-recalc/v1"
	snapshotSchema = 1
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
	bills       map[string]*Bill
	billOrder   []string
	refunds     map[string]*Refund
	refundOrder []string
	adjustments map[string]*Adjustment
	adjOrder    []string
	adjSeq      int64
}

// NewReversalBook builds an empty reversal book.
func NewReversalBook() *RefundTierRecalc {
	return &RefundTierRecalc{
		bills:       make(map[string]*Bill),
		refunds:     make(map[string]*Refund),
		adjustments: make(map[string]*Adjustment),
	}
}

// OpenBill creates one draft billing period.
func (r *RefundTierRecalc) OpenBill(billID string, version int) error {
	if billID == "" || version <= 0 {
		return ErrInvalidBill
	}
	if _, exists := r.bills[billID]; exists {
		return ErrBillExists
	}
	r.bills[billID] = &Bill{ID: billID, Version: version}
	r.billOrder = append(r.billOrder, billID)
	return nil
}

// AddUsageLine appends one usage line to an open bill.
func (r *RefundTierRecalc) AddUsageLine(billID, lineID string, units int, amountCents int64) error {
	bill := r.bills[billID]
	if bill == nil {
		return ErrBillNotFound
	}
	if bill.Closed {
		return ErrBillAlreadyClosed
	}
	if lineID == "" || units <= 0 || amountCents < 0 {
		return ErrInvalidLine
	}
	for i := range bill.Lines {
		if bill.Lines[i].ID == lineID {
			return ErrLineExists
		}
	}
	bill.Lines = append(bill.Lines, UsageLine{
		ID:          lineID,
		Units:       units,
		AmountCents: amountCents,
	})
	return nil
}

// CloseBill freezes the snapshot and builds the tier segments.
func (r *RefundTierRecalc) CloseBill(billID string) (Bill, error) {
	bill := r.bills[billID]
	if bill == nil {
		return Bill{}, ErrBillNotFound
	}
	if bill.Closed {
		return Bill{}, ErrBillAlreadyClosed
	}

	var totalUnits int
	var totalCents int64
	for _, line := range bill.Lines {
		totalUnits += line.Units
		totalCents += line.AmountCents
	}

	bill.TotalUnits = totalUnits
	bill.TotalCents = totalCents
	bill.Segments = buildTierSegments(totalUnits)
	bill.Closed = true
	return cloneBill(bill), nil
}

// Bill returns a copy of one bill.
func (r *RefundTierRecalc) Bill(billID string) (Bill, error) {
	bill := r.bills[billID]
	if bill == nil {
		return Bill{}, ErrBillNotFound
	}
	return cloneBill(bill), nil
}

// SubmitRefund accepts one refund against a closed bill.
func (r *RefundTierRecalc) SubmitRefund(billID, refundID string, units int, amountCents int64) (Refund, error) {
	bill := r.bills[billID]
	if bill == nil {
		return Refund{}, ErrBillNotFound
	}
	if !bill.Closed {
		return Refund{}, ErrBillOpen
	}
	if refundID == "" {
		return Refund{}, ErrInvalidRefund
	}
	if _, exists := r.refunds[refundID]; exists {
		return Refund{}, ErrRefundExists
	}
	if units <= 0 || amountCents <= 0 {
		return Refund{}, ErrInvalidRefund
	}

	// The units and cents quotas are tracked independently and never offset
	// against each other.
	remainingUnits := bill.TotalUnits - bill.RefundedUnits
	remainingCents := bill.TotalCents - bill.RefundedCents
	if units > remainingUnits || amountCents > remainingCents {
		return Refund{}, ErrInvalidRefund
	}

	refund := &Refund{
		ID:          refundID,
		BillID:      billID,
		Units:       units,
		AmountCents: amountCents,
	}
	r.refunds[refundID] = refund
	r.refundOrder = append(r.refundOrder, refundID)
	bill.RefundedUnits += units
	bill.RefundedCents += amountCents
	return *refund, nil
}

// AllocateByLine distributes the refund amount across original usage lines.
func (r *RefundTierRecalc) AllocateByLine(refundID string) (map[string]int64, error) {
	refund := r.refunds[refundID]
	if refund == nil {
		return nil, ErrRefundNotFound
	}
	if refund.Allocated {
		return cloneStringInt64Map(refund.Allocation), nil
	}

	bill := r.bills[refund.BillID]
	if bill == nil {
		return nil, ErrBillNotFound
	}
	if bill.TotalCents <= 0 || len(bill.Lines) == 0 {
		return nil, ErrInvalidRefund
	}

	// Proportional shares against the frozen snapshot line amounts, truncated
	// to whole cents.
	allocation := make(map[string]int64, len(bill.Lines))
	var allocatedCents int64
	maxLineIndex := -1
	for i, line := range bill.Lines {
		if maxLineIndex == -1 || line.AmountCents > bill.Lines[maxLineIndex].AmountCents {
			maxLineIndex = i
		}
		share := refund.AmountCents * line.AmountCents / bill.TotalCents
		allocation[line.ID] = share
		allocatedCents += share
	}

	// Every cent left by truncation is handed to the single largest original
	// line, exactly once. The result is cached on the refund so repeated
	// calls return the same allocation without a second deduction.
	if maxLineIndex >= 0 {
		remainder := refund.AmountCents - allocatedCents
		maxLineID := bill.Lines[maxLineIndex].ID
		allocation[maxLineID] += remainder
	}

	refund.Allocation = allocation
	refund.Allocated = true
	return cloneStringInt64Map(allocation), nil
}

// FreezeSettledTiers marks tier segments as settled and frozen.
func (r *RefundTierRecalc) FreezeSettledTiers(billID string, tiers []int) error {
	bill := r.bills[billID]
	if bill == nil {
		return ErrBillNotFound
	}
	for _, index := range tiers {
		if index < 0 || index >= len(bill.Segments) {
			return ErrTierIndex
		}
	}
	for _, index := range tiers {
		bill.Segments[index].Settled = true
	}
	return nil
}

// RecalcOpenTiers recomputes only unsettled tier segments and returns the delta.
func (r *RefundTierRecalc) RecalcOpenTiers(billID string) (int64, error) {
	bill := r.bills[billID]
	if bill == nil {
		return 0, ErrBillNotFound
	}

	remainingUnits := bill.TotalUnits - bill.RefundedUnits
	if remainingUnits < 0 {
		remainingUnits = 0
	}
	bandUnits := tierBandUnits(remainingUnits)

	// The delta is incremental against the current working segment amounts,
	// so triggering recalculation again with no new refund yields zero.
	var delta int64
	for i := range bill.Segments {
		segment := &bill.Segments[i]
		if segment.Settled {
			continue
		}
		targetUnits := bandUnits[i]
		targetAmount := int64(targetUnits) * segment.UnitPrice
		delta += targetAmount - segment.AmountCents
		segment.Units = targetUnits
		segment.AmountCents = targetAmount
	}

	bill.PendingDelta = delta
	return delta, nil
}

// PostAdjustment turns the pending recalc delta into one adjustment line.
func (r *RefundTierRecalc) PostAdjustment(billID string) (Adjustment, error) {
	bill := r.bills[billID]
	if bill == nil {
		return Adjustment{}, ErrBillNotFound
	}
	if bill.PendingDelta == 0 {
		return Adjustment{}, ErrNoAdjustment
	}

	r.adjSeq++
	adjustment := &Adjustment{
		ID:         fmt.Sprintf("adjustment-%d", r.adjSeq),
		BillID:     billID,
		DeltaCents: bill.PendingDelta,
	}
	r.adjustments[adjustment.ID] = adjustment
	r.adjOrder = append(r.adjOrder, adjustment.ID)
	bill.PendingDelta = 0
	return *adjustment, nil
}

// LinkBillVersion binds an adjustment to the original bill version.
func (r *RefundTierRecalc) LinkBillVersion(adjustmentID string, version int) error {
	adjustment := r.adjustments[adjustmentID]
	if adjustment == nil {
		return ErrAdjustmentNotFound
	}
	if adjustment.Posted {
		return ErrAdjustmentPosted
	}
	bill := r.bills[adjustment.BillID]
	if bill == nil {
		return ErrBillNotFound
	}
	if version != bill.Version {
		return ErrVersionMismatch
	}

	adjustment.BillVersion = version
	adjustment.Posted = true
	return nil
}

// AuditDelta sums every linked adjustment of one bill.
func (r *RefundTierRecalc) AuditDelta(billID string) (int64, error) {
	if _, ok := r.bills[billID]; !ok {
		return 0, ErrBillNotFound
	}
	var total int64
	for _, adjustmentID := range r.adjOrder {
		adjustment := r.adjustments[adjustmentID]
		if adjustment.BillID == billID && adjustment.Posted {
			total += adjustment.DeltaCents
		}
	}
	return total, nil
}

// Refunds lists refunds of one bill in submission order.
func (r *RefundTierRecalc) Refunds(billID string) []Refund {
	result := make([]Refund, 0)
	for _, refundID := range r.refundOrder {
		refund := r.refunds[refundID]
		if refund.BillID != billID {
			continue
		}
		copied := *refund
		copied.Allocation = cloneStringInt64Map(refund.Allocation)
		result = append(result, copied)
	}
	return result
}

// snapshotEnvelope is the portable JSON representation of the whole book.
type snapshotEnvelope struct {
	Magic       string        `json:"magic"`
	Schema      int           `json:"schema"`
	AdjSeq      int64         `json:"adj_seq"`
	BillOrder   []string      `json:"bill_order"`
	Bills       []*Bill       `json:"bills"`
	RefundOrder []string      `json:"refund_order"`
	Refunds     []*Refund     `json:"refunds"`
	AdjOrder    []string      `json:"adjustment_order"`
	Adjustments []*Adjustment `json:"adjustments"`
}

// Snapshot exports the whole reversal book.
func (r *RefundTierRecalc) Snapshot() ([]byte, error) {
	envelope := snapshotEnvelope{
		Magic:       snapshotMagic,
		Schema:      snapshotSchema,
		AdjSeq:      r.adjSeq,
		BillOrder:   append([]string(nil), r.billOrder...),
		RefundOrder: append([]string(nil), r.refundOrder...),
		AdjOrder:    append([]string(nil), r.adjOrder...),
	}
	for _, billID := range r.billOrder {
		envelope.Bills = append(envelope.Bills, r.bills[billID])
	}
	for _, refundID := range r.refundOrder {
		envelope.Refunds = append(envelope.Refunds, r.refunds[refundID])
	}
	for _, adjustmentID := range r.adjOrder {
		envelope.Adjustments = append(envelope.Adjustments, r.adjustments[adjustmentID])
	}

	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode billing snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the reversal book with an exported snapshot.
func (r *RefundTierRecalc) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if envelope.Magic != snapshotMagic || envelope.Schema != snapshotSchema {
		return ErrBadSnapshot
	}

	bills := make(map[string]*Bill, len(envelope.Bills))
	for _, bill := range envelope.Bills {
		if bill != nil {
			bills[bill.ID] = bill
		}
	}

	refunds := make(map[string]*Refund, len(envelope.Refunds))
	for _, refund := range envelope.Refunds {
		if refund == nil {
			continue
		}
		if refund.Allocation == nil {
			refund.Allocation = make(map[string]int64)
		}
		refunds[refund.ID] = refund
	}

	adjustments := make(map[string]*Adjustment, len(envelope.Adjustments))
	for _, adjustment := range envelope.Adjustments {
		if adjustment != nil {
			adjustments[adjustment.ID] = adjustment
		}
	}

	r.bills = bills
	r.billOrder = append([]string(nil), envelope.BillOrder...)
	r.refunds = refunds
	r.refundOrder = append([]string(nil), envelope.RefundOrder...)
	r.adjustments = adjustments
	r.adjOrder = append([]string(nil), envelope.AdjOrder...)
	r.adjSeq = envelope.AdjSeq
	return nil
}

// tierBandUnits returns the occupied units of each fixed tier band for the
// given shared cumulative usage.
func tierBandUnits(totalUnits int) [3]int {
	return [3]int{
		min(max(totalUnits, 0), UsageTierOneLimit),
		min(max(totalUnits-UsageTierOneLimit, 0), UsageTierTwoLimit-UsageTierOneLimit),
		max(totalUnits-UsageTierTwoLimit, 0),
	}
}

// buildTierSegments prices every band from the shared cumulative usage and
// the fixed snapshot tier prices.
func buildTierSegments(totalUnits int) []TierSegment {
	bandUnits := tierBandUnits(totalUnits)
	prices := [3]int64{UnitPriceTierOne, UnitPriceTierTwo, UnitPriceTierThree}
	segments := make([]TierSegment, 3)
	for i := 0; i < len(segments); i++ {
		segments[i] = TierSegment{
			Index:       i,
			Units:       bandUnits[i],
			UnitPrice:   prices[i],
			AmountCents: int64(bandUnits[i]) * prices[i],
		}
	}
	return segments
}

func cloneBill(bill *Bill) Bill {
	copied := *bill
	copied.Lines = append([]UsageLine(nil), bill.Lines...)
	copied.Segments = append([]TierSegment(nil), bill.Segments...)
	return copied
}

func cloneStringInt64Map(source map[string]int64) map[string]int64 {
	copied := make(map[string]int64, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}
