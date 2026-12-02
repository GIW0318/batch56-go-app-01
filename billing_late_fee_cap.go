package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Dispute status values.
const (
	DisputeOpen     = "open"
	DisputeResolved = "resolved"
)

// Errors returned by LateFeeCap.
var (
	ErrUnknownBill     = errors.New("unknown bill")
	ErrUnknownDispute  = errors.New("unknown dispute")
	ErrDisputeResolved = errors.New("dispute already resolved")
	ErrInvalidAmount   = errors.New("invalid amount")
)

// DisputeWindow is one dispute interval opened on a bill. End stays zero while
// the dispute is still open.
type DisputeWindow struct {
	ID     string
	Start  time.Time
	End    time.Time
	Status string
}

// DisputeRange is a merged interval produced by DisputeUnion.
type DisputeRange struct {
	Start time.Time
	End   time.Time
}

// LateFeeCap tracks daily late-fee accrual, its cap and the dispute intervals of
// one bill.
type LateFeeCap struct {
	mu sync.Mutex
}

// NewLateFeeBook creates a late-fee book for one bill.
func NewLateFeeBook(billID string, principal, dailyRate int64, capRatio float64) *LateFeeCap {
	return &LateFeeCap{}
}

// AccrueDaily adds one day of late fee unless the day is disputed or the cap is
// already reached, and returns the total accrued so far.
func (b *LateFeeCap) AccrueDaily(billID string, day time.Time) (int64, error) {
	return 0, errNotImplemented
}

// CapAtRatio returns the absolute late-fee cap of the bill.
func (b *LateFeeCap) CapAtRatio(billID string) (int64, error) {
	return 0, errNotImplemented
}

// OpenDispute starts a dispute interval at the given time.
func (b *LateFeeCap) OpenDispute(billID, disputeID string, at time.Time) error {
	return errNotImplemented
}

// PauseAccrual reports whether accrual on the given day is paused by a dispute.
func (b *LateFeeCap) PauseAccrual(billID, disputeID string, day time.Time) (bool, error) {
	return false, errNotImplemented
}

// ResolveDispute closes a dispute interval at the given time.
func (b *LateFeeCap) ResolveDispute(billID, disputeID string, at time.Time) error {
	return errNotImplemented
}

// WaiveDisputedDays waives charged days that fall inside the union of resolved
// dispute intervals and returns the waived amount.
func (b *LateFeeCap) WaiveDisputedDays(billID string) (int64, error) {
	return 0, errNotImplemented
}

// DisputeUnion returns the merged dispute intervals of the bill ordered by start.
func (b *LateFeeCap) DisputeUnion(billID string) ([]DisputeRange, error) {
	return nil, errNotImplemented
}

// Pay records an amount collected from the customer.
func (b *LateFeeCap) Pay(billID string, amount int64) error {
	return errNotImplemented
}

// AccruedOf returns the total late fee accrued so far.
func (b *LateFeeCap) AccruedOf(billID string) (int64, error) {
	return 0, errNotImplemented
}

// PrincipalOf returns the bill principal.
func (b *LateFeeCap) PrincipalOf(billID string) (int64, error) {
	return 0, errNotImplemented
}

// PaidOf returns the amount already collected.
func (b *LateFeeCap) PaidOf(billID string) (int64, error) {
	return 0, errNotImplemented
}

// DisputeOf returns a dispute window by ID.
func (b *LateFeeCap) DisputeOf(billID, disputeID string) (DisputeWindow, bool) {
	return DisputeWindow{}, false
}

// CloseBillingPeriod records the moment the billing period was closed.
func (b *LateFeeCap) CloseBillingPeriod(billID string, at time.Time) error {
	return errNotImplemented
}
