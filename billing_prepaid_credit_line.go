package task

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
)

var (
	ErrInvalidAccount         = errors.New("invalid prepaid account")
	ErrInvalidService         = errors.New("invalid service")
	ErrInvalidAmount          = errors.New("invalid amount")
	ErrUnknownReservation     = errors.New("unknown reservation")
	ErrReservationSettled     = errors.New("reservation already settled")
	ErrCreditLimitReached     = errors.New("credit limit reached")
	ErrBalanceNotEmpty        = errors.New("balance must be exhausted before drawing credit")
	ErrAccountStopped         = errors.New("account is stopped")
	ErrStopNotAllowed         = errors.New("stop is not allowed")
	ErrAlreadyStopped         = errors.New("account is already stopped")
	ErrNotRestoring           = errors.New("account is not restoring")
	ErrInvalidSettlementPoint = errors.New("invalid settlement point")
	ErrBadSnapshot            = errors.New("malformed prepaid account snapshot")
)

// Account state values.
const (
	AccountNormal    = "normal"
	AccountCredit    = "credit"
	AccountArrears   = "arrears_observation"
	AccountStopped   = "stopped"
	AccountRestoring = "restoring"
)

// Reservation state values.
const (
	ReservationHeld    = "held"
	ReservationSettled = "settled"
)

// Credit advance state values.
const (
	CreditOpen    = "open"
	CreditRepaid  = "repaid"
	CreditExpired = "expired"
)

// Request outcome values.
const (
	RequestServed         = "served"
	RequestRejectedOutage = "rejected_outage"
)

// Reservation is one estimate held before actual usage is settled.
type Reservation struct {
	ID        string
	ServiceID string
	Estimated int64
	State     string

	// heldBalance and heldCredit record the exact split of the estimate
	// hold across the cash balance and the credit line. Settlement releases
	// this hold before charging the actual amount.
	heldBalance int64
	heldCredit  int64
}

// Settlement is the result of settling one reservation against actual usage.
type Settlement struct {
	ReservationID string
	ServiceID     string
	Estimated     int64
	Actual        int64
	FromBalance   int64
	FromCredit    int64
	Refund        int64
	Arrears       int64
}

// CreditAdvance is one draw against the credit line.
type CreditAdvance struct {
	ID     string
	Amount int64
	Period int
	State  string
}

// StopDecision is the verdict of one settlement point.
type StopDecision struct {
	Point        int
	Insufficient bool
	Consecutive  int
	ShouldStop   bool
	Reason       string
}

// ArrearItem is one unpaid amount attributed to a service.
type ArrearItem struct {
	ServiceID string
	Amount    int64
	Sequence  int
}

// RestoreOrder says which service comes back at which position.
type RestoreOrder struct {
	ServiceID string
	Sequence  int
}

// TopUpResult reports how a top-up was applied.
type TopUpResult struct {
	Amount    int64
	Applied   int64
	Remaining int64
	Cleared   []string
	State     string
}

// PeriodStatement is the closing picture of one billing period.
type PeriodStatement struct {
	Period          int
	UsageTotal      int64
	CarryOverCredit int64
}

// AccountSnapshot is the recoverable picture of one prepaid account.
type AccountSnapshot struct {
	Balance      int64
	CreditUsed   int64
	CreditLimit  int64
	Period       int
	State        string
	LastPoint    int
	Consecutive  int
	Reservations []Reservation
	Arrears      []ArrearItem
	Advances     []CreditAdvance
}

// PrepaidCreditLine links a prepaid balance with a bounded credit line.
type PrepaidCreditLine struct {
	mu sync.Mutex

	accountID   string
	balance     int64
	creditLimit int64
	creditUsed  int64
	period      int
	state       string
	stopReason  string

	reservations map[string]Reservation
	resOrder     []string

	arrears   []ArrearItem
	arrearSeq int

	advances []CreditAdvance

	// restoreQueue holds cleared services in arrear-creation order until
	// RestoreInOrder hands the orders back.
	restoreQueue []RestoreOrder

	lastPoint   int
	consecutive int

	// periodUsage accumulates settled actual usage inside the open period.
	periodUsage int64
}

// entityIDSeq mints ids that stay unique across accounts and snapshot restores.
var entityIDSeq atomic.Int64

func newEntityID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, entityIDSeq.Add(1))
}

// NewPrepaidAccount validates the opening picture of a prepaid account.
func NewPrepaidAccount(accountID string, balance, creditLimit int64, billingPeriod int) (*PrepaidCreditLine, error) {
	if accountID == "" || balance < 0 || creditLimit < 0 || billingPeriod <= 0 {
		return nil, ErrInvalidAccount
	}
	return &PrepaidCreditLine{
		accountID:    accountID,
		balance:      balance,
		creditLimit:  creditLimit,
		period:       billingPeriod,
		state:        AccountNormal,
		reservations: make(map[string]Reservation),
	}, nil
}

// ReserveEstimate holds an estimated amount before usage is known. The hold
// is taken from the cash balance first and then from the available credit
// line; if both pools are exhausted the reservation still succeeds and only
// the collectible part is held, with the gap deferred to settlement.
func (p *PrepaidCreditLine) ReserveEstimate(serviceID string, amount int64) (Reservation, error) {
	if serviceID == "" {
		return Reservation{}, ErrInvalidService
	}
	if amount <= 0 {
		return Reservation{}, ErrInvalidAmount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state == AccountStopped {
		return Reservation{}, ErrAccountStopped
	}

	heldBalance := min(amount, p.balance)
	p.balance -= heldBalance

	heldCredit := int64(0)
	if need := amount - heldBalance; need > 0 {
		availableCredit := p.creditLimit - p.creditUsed
		heldCredit = min(need, availableCredit)
		p.creditUsed += heldCredit
	}

	reservation := Reservation{
		ID:          newEntityID("res"),
		ServiceID:   serviceID,
		Estimated:   amount,
		State:       ReservationHeld,
		heldBalance: heldBalance,
		heldCredit:  heldCredit,
	}
	p.reservations[reservation.ID] = reservation
	p.resOrder = append(p.resOrder, reservation.ID)
	p.refreshState()

	return reservation, nil
}

// SettleActual settles one reservation against the real amount. The estimate
// hold is released first; the actual charge then runs balance-first and
// credit-next. Over-estimates become a refund difference, under-estimates
// are topped up from the same pools, and any residual becomes a numbered
// arrear item on the reservation's service.
func (p *PrepaidCreditLine) SettleActual(reservationID string, actual int64) (Settlement, error) {
	if actual < 0 {
		return Settlement{}, ErrInvalidAmount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	reservation, ok := p.reservations[reservationID]
	if !ok {
		return Settlement{}, ErrUnknownReservation
	}
	if reservation.State == ReservationSettled {
		return Settlement{}, ErrReservationSettled
	}

	// Release the exact hold that ReserveEstimate placed.
	p.balance += reservation.heldBalance
	p.creditUsed -= reservation.heldCredit

	fromBalance := min(actual, p.balance)
	p.balance -= fromBalance

	fromCredit := int64(0)
	if remaining := actual - fromBalance; remaining > 0 {
		availableCredit := p.creditLimit - p.creditUsed
		fromCredit = min(remaining, availableCredit)
		p.creditUsed += fromCredit
	}

	arrears := actual - fromBalance - fromCredit
	refund := int64(0)
	if reservation.Estimated > actual {
		refund = reservation.Estimated - actual
	}

	reservation.State = ReservationSettled
	p.reservations[reservationID] = reservation
	p.periodUsage += actual

	if arrears > 0 {
		p.arrearSeq++
		p.arrears = append(p.arrears, ArrearItem{
			ServiceID: reservation.ServiceID,
			Amount:    arrears,
			Sequence:  p.arrearSeq,
		})
	}

	p.refreshState()

	return Settlement{
		ReservationID: reservation.ID,
		ServiceID:     reservation.ServiceID,
		Estimated:     reservation.Estimated,
		Actual:        actual,
		FromBalance:   fromBalance,
		FromCredit:    fromCredit,
		Refund:        refund,
		Arrears:       arrears,
	}, nil
}

// DrawCredit takes an explicit advance from the credit line. A draw is only
// possible once the cash balance is exhausted, and the single draw plus the
// cumulative credit usage must stay within the credit limit.
func (p *PrepaidCreditLine) DrawCredit(amount int64) (CreditAdvance, error) {
	if amount <= 0 {
		return CreditAdvance{}, ErrInvalidAmount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.balance != 0 {
		return CreditAdvance{}, ErrBalanceNotEmpty
	}

	availableCredit := p.creditLimit - p.creditUsed
	if amount > availableCredit {
		return CreditAdvance{}, ErrCreditLimitReached
	}

	advance := CreditAdvance{
		ID:     newEntityID("adv"),
		Amount: amount,
		Period: p.period,
		State:  CreditOpen,
	}
	p.creditUsed += amount
	p.advances = append(p.advances, advance)
	p.refreshState()

	return advance, nil
}

// CheckStop evaluates the account at one strictly increasing settlement
// point. Insufficiency requires zero balance, zero available credit and at
// least one open arrear. Only two numerically adjacent points that are both
// insufficient build the consecutive streak that warrants a stop; a skipped
// point or a sufficient evaluation restarts the count.
func (p *PrepaidCreditLine) CheckStop(settlementPoint int) (StopDecision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if settlementPoint <= 0 || settlementPoint <= p.lastPoint {
		return StopDecision{}, ErrInvalidSettlementPoint
	}

	insufficient := p.balance == 0 &&
		(p.creditLimit-p.creditUsed) == 0 &&
		len(p.arrears) > 0

	if !insufficient {
		p.consecutive = 0
		p.lastPoint = settlementPoint
		return StopDecision{
			Point:        settlementPoint,
			Insufficient: false,
			Consecutive:  0,
			ShouldStop:   false,
			Reason:       "balance or credit still available, or no open arrears",
		}, nil
	}

	if p.lastPoint > 0 && settlementPoint == p.lastPoint+1 {
		p.consecutive++
	} else {
		p.consecutive = 1
	}
	p.lastPoint = settlementPoint

	decision := StopDecision{
		Point:        settlementPoint,
		Insufficient: true,
		Consecutive:  p.consecutive,
		ShouldStop:   p.consecutive >= 2,
	}
	if decision.ShouldStop {
		decision.Reason = "two adjacent settlement points reported insufficient"
	} else {
		decision.Reason = "insufficient at a single settlement point"
	}
	return decision, nil
}

// StopService suspends the account only after the two-point stop verdict.
// A second stop on an already stopped account is an error.
func (p *PrepaidCreditLine) StopService(reason string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state == AccountStopped {
		return ErrAlreadyStopped
	}
	if p.consecutive < 2 {
		return ErrStopNotAllowed
	}

	p.state = AccountStopped
	p.stopReason = reason
	return nil
}

// TopUp adds funds and offsets open arrears starting from the earliest
// numbered item. Any money left after all arrears are cleared stays on the
// balance; clearing the last arrear moves the account into restoring.
func (p *PrepaidCreditLine) TopUp(amount int64) (TopUpResult, error) {
	if amount <= 0 {
		return TopUpResult{}, ErrInvalidAmount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	leftover := amount
	applied := int64(0)
	var cleared []string
	hadArrears := len(p.arrears) > 0

	openArrears := make([]ArrearItem, 0, len(p.arrears))
	for _, item := range p.arrears {
		if leftover <= 0 {
			openArrears = append(openArrears, item)
			continue
		}

		payment := min(item.Amount, leftover)
		item.Amount -= payment
		leftover -= payment
		applied += payment

		if item.Amount == 0 {
			cleared = append(cleared, item.ServiceID)
			p.restoreQueue = append(p.restoreQueue, RestoreOrder{
				ServiceID: item.ServiceID,
				Sequence:  item.Sequence,
			})
		} else {
			openArrears = append(openArrears, item)
		}
	}
	p.arrears = openArrears

	// Unapplied top-up funds are prepaid balance, not arrear repayment.
	p.balance += leftover

	result := TopUpResult{
		Amount:    amount,
		Applied:   applied,
		Remaining: leftover,
		Cleared:   cleared,
	}

	if hadArrears && len(p.arrears) == 0 {
		p.state = AccountRestoring
	} else {
		p.refreshState()
	}
	result.State = p.state

	return result, nil
}

// RestoreInOrder returns the services to bring back in the order their arrear
// items were created (Sequence ascending) and moves the account back to
// normal. It is only valid while the account is in the restoring stage.
func (p *PrepaidCreditLine) RestoreInOrder() ([]RestoreOrder, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state != AccountRestoring {
		return nil, ErrNotRestoring
	}

	orders := make([]RestoreOrder, len(p.restoreQueue))
	copy(orders, p.restoreQueue)
	p.restoreQueue = nil
	p.consecutive = 0
	p.state = AccountNormal

	return orders, nil
}

// Balance reports the current available cash balance (estimate holds already
// deducted).
func (p *PrepaidCreditLine) Balance() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.balance
}

// CreditAvailable reports the unused part of the credit line.
func (p *PrepaidCreditLine) CreditAvailable() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.creditLimit - p.creditUsed
}

// State reports the account state.
func (p *PrepaidCreditLine) State() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Arrears returns the open arrear items in creation order as a defensive
// copy; mutating the returned slice never touches the account.
func (p *PrepaidCreditLine) Arrears() []ArrearItem {
	p.mu.Lock()
	defer p.mu.Unlock()
	items := make([]ArrearItem, len(p.arrears))
	copy(items, p.arrears)
	return items
}

// CreditAdvances returns the credit advances in creation order as a copy.
func (p *PrepaidCreditLine) CreditAdvances() []CreditAdvance {
	p.mu.Lock()
	defer p.mu.Unlock()
	advances := make([]CreditAdvance, len(p.advances))
	copy(advances, p.advances)
	return advances
}

// HandleRequest answers one service request under the current state. While
// stopped the request is rejected outright and is never queued.
func (p *PrepaidCreditLine) HandleRequest(serviceID string) (string, error) {
	if serviceID == "" {
		return "", ErrInvalidService
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state == AccountStopped {
		return RequestRejectedOutage, nil
	}
	return RequestServed, nil
}

// CloseBillingPeriod closes the open period. Usage for the period is reported
// as UsageTotal; unrepaid single-period credit advances are listed separately
// as CarryOverCredit and are never folded into the usage total or charged
// in-period interest.
func (p *PrepaidCreditLine) CloseBillingPeriod() (PeriodStatement, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	statement := PeriodStatement{
		Period:     p.period,
		UsageTotal: p.periodUsage,
	}

	carryOverCredit := int64(0)
	for i := range p.advances {
		advance := &p.advances[i]
		if advance.Period == p.period && advance.State == CreditOpen {
			carryOverCredit += advance.Amount
			advance.State = CreditExpired
		}
	}
	statement.CarryOverCredit = carryOverCredit

	p.periodUsage = 0
	p.period++
	return statement, nil
}

// Snapshot exports the recoverable state of the account. Slices are copied so
// the caller cannot mutate the live ledger through the snapshot.
func (p *PrepaidCreditLine) Snapshot() AccountSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()

	reservations := make([]Reservation, 0, len(p.resOrder))
	for _, id := range p.resOrder {
		reservations = append(reservations, p.reservations[id])
	}

	arrears := make([]ArrearItem, len(p.arrears))
	copy(arrears, p.arrears)

	advances := make([]CreditAdvance, len(p.advances))
	copy(advances, p.advances)

	return AccountSnapshot{
		Balance:      p.balance,
		CreditUsed:   p.creditUsed,
		CreditLimit:  p.creditLimit,
		Period:       p.period,
		State:        p.state,
		LastPoint:    p.lastPoint,
		Consecutive:  p.consecutive,
		Reservations: reservations,
		Arrears:      arrears,
		Advances:     advances,
	}
}

// Restore replaces the account state with a validated snapshot. All validation
// and candidate construction happens before the live account is touched, so a
// malformed snapshot leaves the current state intact.
func (p *PrepaidCreditLine) Restore(snap AccountSnapshot) error {
	if err := validateSnapshot(snap); err != nil {
		return err
	}

	reservations := make(map[string]Reservation, len(snap.Reservations))
	resOrder := make([]string, 0, len(snap.Reservations))
	for _, reservation := range snap.Reservations {
		reservation := reservation
		reservations[reservation.ID] = reservation
		resOrder = append(resOrder, reservation.ID)
	}

	arrears := make([]ArrearItem, len(snap.Arrears))
	copy(arrears, snap.Arrears)

	advances := make([]CreditAdvance, len(snap.Advances))
	copy(advances, snap.Advances)

	arrearSeq := 0
	for _, item := range arrears {
		if item.Sequence > arrearSeq {
			arrearSeq = item.Sequence
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.balance = snap.Balance
	p.creditUsed = snap.CreditUsed
	p.creditLimit = snap.CreditLimit
	p.period = snap.Period
	p.state = snap.State
	p.stopReason = ""
	p.lastPoint = snap.LastPoint
	p.consecutive = snap.Consecutive
	p.reservations = reservations
	p.resOrder = resOrder
	p.arrears = arrears
	p.arrearSeq = arrearSeq
	p.advances = advances
	p.restoreQueue = nil
	p.periodUsage = 0

	return nil
}

// refreshState derives the observation state from the ledger. The stopped and
// restoring workflow stages are owned by StopService and TopUp/RestoreInOrder
// and are not overwritten by ordinary money movements.
func (p *PrepaidCreditLine) refreshState() {
	switch p.state {
	case AccountStopped, AccountRestoring:
		return
	}
	switch {
	case len(p.arrears) > 0:
		p.state = AccountArrears
	case p.creditUsed > 0:
		p.state = AccountCredit
	default:
		p.state = AccountNormal
	}
}

func validateSnapshot(snap AccountSnapshot) error {
	switch snap.State {
	case AccountNormal, AccountCredit, AccountArrears, AccountStopped, AccountRestoring:
	default:
		return fmt.Errorf("%w: unknown state %q", ErrBadSnapshot, snap.State)
	}

	if snap.Balance < 0 || snap.CreditUsed < 0 || snap.CreditLimit < 0 || snap.CreditUsed > snap.CreditLimit {
		return fmt.Errorf("%w: balance or credit amounts are inconsistent", ErrBadSnapshot)
	}
	if snap.Period <= 0 || snap.LastPoint < 0 || snap.Consecutive < 0 {
		return fmt.Errorf("%w: period or settlement point is invalid", ErrBadSnapshot)
	}

	seenSequences := make(map[int]bool, len(snap.Arrears))
	previousSequence := 0
	for _, item := range snap.Arrears {
		if item.ServiceID == "" || item.Amount <= 0 || item.Sequence <= 0 {
			return fmt.Errorf("%w: invalid arrear item", ErrBadSnapshot)
		}
		if seenSequences[item.Sequence] || item.Sequence <= previousSequence {
			return fmt.Errorf("%w: arrear sequences must be unique and ordered", ErrBadSnapshot)
		}
		seenSequences[item.Sequence] = true
		previousSequence = item.Sequence
	}

	seenReservations := make(map[string]bool, len(snap.Reservations))
	for _, reservation := range snap.Reservations {
		if reservation.ID == "" || reservation.ServiceID == "" || reservation.Estimated <= 0 {
			return fmt.Errorf("%w: invalid reservation", ErrBadSnapshot)
		}
		if reservation.State != ReservationHeld && reservation.State != ReservationSettled {
			return fmt.Errorf("%w: invalid reservation state", ErrBadSnapshot)
		}
		if seenReservations[reservation.ID] {
			return fmt.Errorf("%w: duplicate reservation id", ErrBadSnapshot)
		}
		seenReservations[reservation.ID] = true
	}

	seenAdvances := make(map[string]bool, len(snap.Advances))
	for _, advance := range snap.Advances {
		if advance.ID == "" || advance.Amount <= 0 || advance.Period <= 0 {
			return fmt.Errorf("%w: invalid credit advance", ErrBadSnapshot)
		}
		switch advance.State {
		case CreditOpen, CreditRepaid, CreditExpired:
		default:
			return fmt.Errorf("%w: invalid credit advance state", ErrBadSnapshot)
		}
		if seenAdvances[advance.ID] {
			return fmt.Errorf("%w: duplicate credit advance id", ErrBadSnapshot)
		}
		seenAdvances[advance.ID] = true
	}

	return nil
}
