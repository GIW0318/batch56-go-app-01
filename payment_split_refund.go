package task

import (
	"errors"
	"sort"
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
	mu         sync.Mutex
	plans      map[string]*SplitPlan
	refunds    map[string]*Refund
	reversals  map[string][]Reversal
	recoveries map[string][]RecoveryOrder
}

// NewSplitRefundAllocator builds an empty refund allocator.
func NewSplitRefundAllocator() *SplitRefundAllocator {
	return &SplitRefundAllocator{
		plans:      make(map[string]*SplitPlan),
		refunds:    make(map[string]*Refund),
		reversals:  make(map[string][]Reversal),
		recoveries: make(map[string][]RecoveryOrder),
	}
}

// lineRemaining returns the capacity of one line for further reversals.
// Direct reversals book into Refunded; shares routed to settled lines book
// into Recovered as pending recovery claims.
func lineRemaining(line *SplitLine) int64 {
	return line.Amount - line.Refunded - line.Recovered
}

func cloneLines(lines []SplitLine) []SplitLine {
	if lines == nil {
		return nil
	}
	cloned := make([]SplitLine, len(lines))
	copy(cloned, lines)
	return cloned
}

func clonePlan(plan *SplitPlan) SplitPlan {
	return SplitPlan{PaymentID: plan.PaymentID, Lines: cloneLines(plan.Lines)}
}

func cloneReversals(reversals []Reversal) []Reversal {
	cloned := make([]Reversal, len(reversals))
	copy(cloned, reversals)
	return cloned
}

func cloneRecoveryOrders(orders []RecoveryOrder) []RecoveryOrder {
	cloned := make([]RecoveryOrder, len(orders))
	copy(cloned, orders)
	return cloned
}

// validPlanLines enforces the registration rules: non-empty payment id and at
// least one line, with positive unique sequences, non-empty payees and
// positive amounts.
func validPlanLines(paymentID string, lines []SplitLine) bool {
	if paymentID == "" || len(lines) == 0 {
		return false
	}
	seenSeq := make(map[int]struct{}, len(lines))
	for _, line := range lines {
		if line.LineSeq <= 0 || line.PayeeID == "" || line.Amount <= 0 {
			return false
		}
		if _, duplicated := seenSeq[line.LineSeq]; duplicated {
			return false
		}
		seenSeq[line.LineSeq] = struct{}{}
	}
	return true
}

// validSnapshot enforces the snapshot balance rules.
func validSnapshot(snapshot SplitSnapshot) bool {
	if !validPlanLines(snapshot.PaymentID, snapshot.Lines) {
		return false
	}
	for _, line := range snapshot.Lines {
		if line.Refunded < 0 || line.Recovered < 0 {
			return false
		}
		if line.Refunded+line.Recovered > line.Amount {
			return false
		}
	}
	return true
}

// orderedLineIndexes returns plan line indexes sorted by ascending LineSeq.
func orderedLineIndexes(lines []SplitLine) []int {
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return lines[order[i]].LineSeq < lines[order[j]].LineSeq
	})
	return order
}

// refundableLocked sums line capacities and subtracts the occupancy of
// refunds still in the reserved (unallocated) state. The caller holds mu.
func (a *SplitRefundAllocator) refundableLocked(paymentID string, plan *SplitPlan) int64 {
	var lineTotal int64
	for i := range plan.Lines {
		lineTotal += lineRemaining(&plan.Lines[i])
	}

	var pendingOccupancy int64
	for _, refund := range a.refunds {
		if refund.PaymentID == paymentID && refund.Status == RefundReserved {
			pendingOccupancy += refund.Amount
		}
	}
	return lineTotal - pendingOccupancy
}

// apportionReversal splits amount across capacities proportional to their
// size. Each line first receives the floor of its exact quota; the leftover
// minimal units are assigned one per line in ascending sequence order. Lines
// already at their cap are skipped, so every share stays within capacity and
// the shares always sum exactly to amount.
func apportionReversal(amount int64, capacities []int64) []int64 {
	lineCount := len(capacities)
	shares := make([]int64, lineCount)

	var totalCapacity int64
	for _, capacity := range capacities {
		totalCapacity += capacity
	}

	var flooredTotal int64
	for i, capacity := range capacities {
		if totalCapacity > 0 {
			shares[i] = amount * capacity / totalCapacity
		}
		flooredTotal += shares[i]
	}

	remainder := amount - flooredTotal
	for i := 0; i < lineCount && remainder > 0; i++ {
		if shares[i] < capacities[i] {
			shares[i]++
			remainder--
		}
	}
	return shares
}

// RegisterSplitPlan registers the per-payee lines of one successful payment.
func (a *SplitRefundAllocator) RegisterSplitPlan(paymentID string, lines []SplitLine) (SplitPlan, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !validPlanLines(paymentID, lines) {
		return SplitPlan{}, ErrInvalidPlan
	}
	if _, exists := a.plans[paymentID]; exists {
		return SplitPlan{}, ErrPlanExists
	}

	plan := SplitPlan{PaymentID: paymentID, Lines: cloneLines(lines)}
	a.plans[paymentID] = &plan
	return clonePlan(&plan), nil
}

// PlanAt returns the current split plan of one payment.
func (a *SplitRefundAllocator) PlanAt(paymentID string) (SplitPlan, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	plan, ok := a.plans[paymentID]
	if !ok {
		return SplitPlan{}, false
	}
	return clonePlan(plan), true
}

// RequestRefund creates a refund request and reserves its amount.
func (a *SplitRefundAllocator) RequestRefund(refundID, paymentID string, amount int64) (Refund, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if amount <= 0 {
		return Refund{}, ErrInvalidAmount
	}
	if _, exists := a.refunds[refundID]; exists {
		return Refund{}, ErrRefundExists
	}
	plan, ok := a.plans[paymentID]
	if !ok {
		return Refund{}, ErrPlanNotFound
	}
	if amount > a.refundableLocked(paymentID, plan) {
		return Refund{}, ErrRefundExceeds
	}

	refund := Refund{
		RefundID:  refundID,
		PaymentID: paymentID,
		Amount:    amount,
		Reserved:  amount,
		Allocated: 0,
		Status:    RefundReserved,
	}
	a.refunds[refundID] = &refund
	return refund, nil
}

// QueryRefundable returns the payment refundable balance.
func (a *SplitRefundAllocator) QueryRefundable(paymentID string) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	plan, ok := a.plans[paymentID]
	if !ok {
		return 0, ErrPlanNotFound
	}
	return a.refundableLocked(paymentID, plan), nil
}

// QueryLineRefundable returns the remaining refundable amount of one line.
func (a *SplitRefundAllocator) QueryLineRefundable(paymentID string, lineSeq int) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	plan, ok := a.plans[paymentID]
	if !ok {
		return 0, ErrPlanNotFound
	}
	for i := range plan.Lines {
		if plan.Lines[i].LineSeq == lineSeq {
			return lineRemaining(&plan.Lines[i]), nil
		}
	}
	return 0, ErrLineNotFound
}

// AllocateReversal splits a reserved refund across the split lines.
func (a *SplitRefundAllocator) AllocateReversal(refundID string) ([]Reversal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	refund, ok := a.refunds[refundID]
	if !ok {
		return nil, ErrRefundNotFound
	}
	if refund.Status == RefundClosed {
		return nil, ErrRefundClosed
	}
	if cached, exists := a.reversals[refundID]; exists {
		return cloneReversals(cached), nil
	}
	if refund.Status != RefundReserved {
		return nil, ErrRefundNotAllocated
	}

	plan, ok := a.plans[refund.PaymentID]
	if !ok {
		return nil, ErrPlanNotFound
	}

	order := orderedLineIndexes(plan.Lines)
	capacities := make([]int64, len(order))
	for rank, lineIndex := range order {
		capacities[rank] = lineRemaining(&plan.Lines[lineIndex])
	}
	shares := apportionReversal(refund.Amount, capacities)

	reversals := make([]Reversal, 0, len(order))
	recoveryOrders := make([]RecoveryOrder, 0)
	for rank, lineIndex := range order {
		line := &plan.Lines[lineIndex]
		share := shares[rank]

		if line.Settled {
			// Money already reached the payee: the line is not debited as a
			// refund; the share is booked as a pending recovery claim.
			line.Recovered += share
			recoveryOrders = append(recoveryOrders, RecoveryOrder{
				RefundID: refundID,
				LineSeq:  line.LineSeq,
				PayeeID:  line.PayeeID,
				Amount:   share,
			})
		} else {
			line.Refunded += share
		}

		reversals = append(reversals, Reversal{
			LineSeq: line.LineSeq,
			PayeeID: line.PayeeID,
			Amount:  share,
		})
	}

	a.reversals[refundID] = cloneReversals(reversals)
	a.recoveries[refundID] = cloneRecoveryOrders(recoveryOrders)

	refund.Status = RefundAllocated
	refund.Allocated = refund.Amount
	return cloneReversals(reversals), nil
}

// SettleLine marks one split line as settled to its payee.
func (a *SplitRefundAllocator) SettleLine(paymentID string, lineSeq int) (SplitLine, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	plan, ok := a.plans[paymentID]
	if !ok {
		return SplitLine{}, ErrPlanNotFound
	}
	for i := range plan.Lines {
		if plan.Lines[i].LineSeq == lineSeq {
			line := &plan.Lines[i]
			if line.Settled {
				return SplitLine{}, ErrLineAlreadySettled
			}
			line.Settled = true
			return *line, nil
		}
	}
	return SplitLine{}, ErrLineNotFound
}

// IssueRecovery raises recovery orders for the settled lines of a refund.
func (a *SplitRefundAllocator) IssueRecovery(refundID string) ([]RecoveryOrder, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.refunds[refundID]; !ok {
		return nil, ErrRefundNotFound
	}
	if orders, exists := a.recoveries[refundID]; exists {
		return cloneRecoveryOrders(orders), nil
	}
	return []RecoveryOrder{}, nil
}

// CompleteRefund closes an allocated refund as completed.
func (a *SplitRefundAllocator) CompleteRefund(refundID string) (Refund, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	refund, ok := a.refunds[refundID]
	if !ok {
		return Refund{}, ErrRefundNotFound
	}
	switch refund.Status {
	case RefundAllocated, RefundCompleted:
		refund.Status = RefundCompleted
		return *refund, nil
	case RefundReserved:
		return Refund{}, ErrRefundNotAllocated
	case RefundClosed:
		return Refund{}, ErrRefundClosed
	default:
		return Refund{}, ErrRefundNotAllocated
	}
}

// CloseRefund closes a refund and releases any unused reservation.
func (a *SplitRefundAllocator) CloseRefund(refundID string) (Refund, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	refund, ok := a.refunds[refundID]
	if !ok {
		return Refund{}, ErrRefundNotFound
	}
	switch refund.Status {
	case RefundReserved, RefundAllocated:
		// A reserved refund still holds occupancy that QueryRefundable derives
		// from its status, so flipping to closed releases it. An allocated
		// refund already reduced line balances, so closing it releases nothing.
		refund.Status = RefundClosed
		return *refund, nil
	case RefundClosed, RefundCompleted:
		return Refund{}, ErrRefundClosed
	default:
		return Refund{}, ErrRefundClosed
	}
}

// RebuildFromSnapshot rebuilds the line balances of one payment from a snapshot.
func (a *SplitRefundAllocator) RebuildFromSnapshot(snapshot SplitSnapshot) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !validSnapshot(snapshot) {
		return ErrInvalidSnapshot
	}

	plan := SplitPlan{PaymentID: snapshot.PaymentID, Lines: cloneLines(snapshot.Lines)}
	a.plans[snapshot.PaymentID] = &plan

	// The snapshot becomes the new source of truth: every refund, reversal
	// and recovery tied to the rebuilt payment is discarded.
	for refundID, refund := range a.refunds {
		if refund.PaymentID == snapshot.PaymentID {
			delete(a.refunds, refundID)
			delete(a.reversals, refundID)
			delete(a.recoveries, refundID)
		}
	}
	return nil
}

// RefundAt returns one refund record.
func (a *SplitRefundAllocator) RefundAt(refundID string) (Refund, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	refund, ok := a.refunds[refundID]
	if !ok {
		return Refund{}, false
	}
	return *refund, true
}
