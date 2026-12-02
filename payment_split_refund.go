package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPlan        = errors.New("invalid split plan")
	ErrPlanExists         = errors.New("split plan already registered")
	ErrPlanNotFound       = errors.New("split plan not found")
	ErrInvalidAmount      = errors.New("amount must be positive")
	ErrInvalidSnapshot    = errors.New("invalid split snapshot")
	ErrRefundExists       = errors.New("refund already exists")
	ErrRefundNotFound     = errors.New("refund not found")
	ErrRefundExceeds      = errors.New("refund exceeds refundable balance")
	ErrRefundClosed       = errors.New("refund is closed")
	ErrRefundNotAllocated = errors.New("refund has not been allocated")
	ErrLineNotFound       = errors.New("split line not found")
	ErrLineAlreadySettled = errors.New("split line already settled")
)

const (
	RefundReserved  = "reserved"
	RefundAllocated = "allocated"
	RefundCompleted = "completed"
	RefundClosed    = "closed"
)

// SplitLine is one payee line of a payment split plan, in minor currency units.
type SplitLine struct {
	LineSeq   int
	PayeeID   string
	Amount    int64
	Refunded  int64
	Recovered int64
	Settled   bool
}

// SplitPlan is the split plan registered for one successful payment.
type SplitPlan struct {
	PaymentID string
	Lines     []SplitLine
}

// Refund is one refund request against a payment.
type Refund struct {
	RefundID  string
	PaymentID string
	Amount    int64
	Reserved  int64
	Allocated int64
	Status    string
}

// Reversal is the allocated share of one refund on one split line.
type Reversal struct {
	LineSeq int
	PayeeID string
	Amount  int64
}

// RecoveryOrder is a recovery order raised against an already settled line.
type RecoveryOrder struct {
	RefundID string
	LineSeq  int
	PayeeID  string
	Amount   int64
}

// SplitSnapshot carries the line balances used to rebuild a split plan.
type SplitSnapshot struct {
	PaymentID string
	Lines     []SplitLine
}

// SplitRefundAllocator owns split plans, refund reservations and line reversals.
type SplitRefundAllocator struct {
	mu sync.Mutex
}

// NewSplitRefundAllocator builds an empty refund allocator.
func NewSplitRefundAllocator() *SplitRefundAllocator {
	return &SplitRefundAllocator{}
}

// RegisterSplitPlan registers the per-payee lines of one successful payment.
func (a *SplitRefundAllocator) RegisterSplitPlan(paymentID string, lines []SplitLine) (SplitPlan, error) {
	return SplitPlan{}, errNotImplemented
}

// PlanAt returns the current split plan of one payment.
func (a *SplitRefundAllocator) PlanAt(paymentID string) (SplitPlan, bool) {
	return SplitPlan{}, false
}

// RequestRefund creates a refund request and reserves its amount.
func (a *SplitRefundAllocator) RequestRefund(refundID, paymentID string, amount int64) (Refund, error) {
	return Refund{}, errNotImplemented
}

// QueryRefundable returns the payment refundable balance.
func (a *SplitRefundAllocator) QueryRefundable(paymentID string) (int64, error) {
	return 0, errNotImplemented
}

// QueryLineRefundable returns the remaining refundable amount of one line.
func (a *SplitRefundAllocator) QueryLineRefundable(paymentID string, lineSeq int) (int64, error) {
	return 0, errNotImplemented
}

// AllocateReversal splits a reserved refund across the split lines.
func (a *SplitRefundAllocator) AllocateReversal(refundID string) ([]Reversal, error) {
	return nil, errNotImplemented
}

// SettleLine marks one split line as settled to its payee.
func (a *SplitRefundAllocator) SettleLine(paymentID string, lineSeq int) (SplitLine, error) {
	return SplitLine{}, errNotImplemented
}

// IssueRecovery raises recovery orders for the settled lines of a refund.
func (a *SplitRefundAllocator) IssueRecovery(refundID string) ([]RecoveryOrder, error) {
	return nil, errNotImplemented
}

// CompleteRefund closes an allocated refund as completed.
func (a *SplitRefundAllocator) CompleteRefund(refundID string) (Refund, error) {
	return Refund{}, errNotImplemented
}

// CloseRefund closes a refund and releases any unused reservation.
func (a *SplitRefundAllocator) CloseRefund(refundID string) (Refund, error) {
	return Refund{}, errNotImplemented
}

// RebuildFromSnapshot rebuilds the line balances of one payment from a snapshot.
func (a *SplitRefundAllocator) RebuildFromSnapshot(snapshot SplitSnapshot) error {
	return errNotImplemented
}

// RefundAt returns one refund record.
func (a *SplitRefundAllocator) RefundAt(refundID string) (Refund, bool) {
	return Refund{}, false
}
