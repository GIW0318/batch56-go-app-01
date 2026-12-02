package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewPrepaidAccount validates the opening picture of a prepaid account.
func NewPrepaidAccount(accountID string, balance, creditLimit int64, billingPeriod int) (*PrepaidCreditLine, error) {
	return &PrepaidCreditLine{}, errNotImplemented
}

// ReserveEstimate holds an estimated amount before usage is known.
func (p *PrepaidCreditLine) ReserveEstimate(serviceID string, amount int64) (Reservation, error) {
	return Reservation{}, errNotImplemented
}

// SettleActual settles one reservation against the real amount.
func (p *PrepaidCreditLine) SettleActual(reservationID string, actual int64) (Settlement, error) {
	return Settlement{}, errNotImplemented
}

// DrawCredit takes an explicit advance from the credit line.
func (p *PrepaidCreditLine) DrawCredit(amount int64) (CreditAdvance, error) {
	return CreditAdvance{}, errNotImplemented
}

// CheckStop evaluates the account at one settlement point.
func (p *PrepaidCreditLine) CheckStop(settlementPoint int) (StopDecision, error) {
	return StopDecision{}, errNotImplemented
}

// StopService suspends an account that passed the two-point check.
func (p *PrepaidCreditLine) StopService(reason string) error {
	return errNotImplemented
}

// TopUp adds funds and offsets open arrears from the earliest service.
func (p *PrepaidCreditLine) TopUp(amount int64) (TopUpResult, error) {
	return TopUpResult{}, errNotImplemented
}

// RestoreInOrder brings services back in the order their arrears were created.
func (p *PrepaidCreditLine) RestoreInOrder() ([]RestoreOrder, error) {
	return nil, errNotImplemented
}

// Balance reports the unencumbered balance.
func (p *PrepaidCreditLine) Balance() int64 {
	return 0
}

// CreditAvailable reports the unused part of the credit line.
func (p *PrepaidCreditLine) CreditAvailable() int64 {
	return 0
}

// State reports the account state.
func (p *PrepaidCreditLine) State() string {
	return ""
}

// Arrears returns the open arrear items in creation order.
func (p *PrepaidCreditLine) Arrears() []ArrearItem {
	return nil
}

// CreditAdvances returns the credit advances in creation order.
func (p *PrepaidCreditLine) CreditAdvances() []CreditAdvance {
	return nil
}

// HandleRequest answers one service request under the current state.
func (p *PrepaidCreditLine) HandleRequest(serviceID string) (string, error) {
	return "", errNotImplemented
}

// CloseBillingPeriod closes the period and reports carried credit.
func (p *PrepaidCreditLine) CloseBillingPeriod() (PeriodStatement, error) {
	return PeriodStatement{}, errNotImplemented
}

// Snapshot exports the recoverable state of the account.
func (p *PrepaidCreditLine) Snapshot() AccountSnapshot {
	return AccountSnapshot{}
}

// Restore replaces the account state with a validated snapshot.
func (p *PrepaidCreditLine) Restore(snap AccountSnapshot) error {
	return errNotImplemented
}
