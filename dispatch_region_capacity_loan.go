package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRegion       = errors.New("invalid region")
	ErrRegionExists        = errors.New("region already exists")
	ErrRegionNotFound      = errors.New("region not found")
	ErrInvalidReservation  = errors.New("invalid capacity reservation")
	ErrReservationExists   = errors.New("reservation already exists")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrCapacityExceeded    = errors.New("region capacity exceeded")
	ErrInvalidLoan         = errors.New("invalid support loan")
	ErrLoanCapExceeded     = errors.New("support loan cap exceeded")
	ErrLoanKeyConflict     = errors.New("loan key already used with different terms")
	ErrLoanNotFound        = errors.New("support loan not found")
	ErrLoanClosed          = errors.New("support loan already closed")
	ErrLoanExhausted       = errors.New("support loan units exhausted")
	ErrOrderExists         = errors.New("order already dispatched")
	ErrOrderNotFound       = errors.New("order not found")
	ErrOrderNotOverflow    = errors.New("order is not in overflow state")
	ErrBadSnapshot         = errors.New("malformed region capacity snapshot")
)

// Reservation state values.
const (
	ReservationStateHeld = "held"
)

// Support loan state values.
const (
	LoanPending   = "pending"
	LoanBorrowed  = "borrowed"
	LoanReturning = "returning"
	LoanReturned  = "returned"
	LoanOverflow  = "overflow"
)

// Support order state values.
const (
	OrderDispatched = "dispatched"
	OrderOverflow   = "overflow"
)

// RegionUsage is the capacity picture of one region.
type RegionUsage struct {
	RegionID string
	Limit    int
	InFlight int
	Reserved int
	Overflow int
}

// CapacityReservation is one held unit inside a region.
type CapacityReservation struct {
	ID       string
	RegionID string
	OrderID  string
	State    string
}

// SupportLoan is one cross-region capacity loan.
type SupportLoan struct {
	Key        string
	FromRegion string
	ToRegion   string
	Units      int
	Used       int
	DueAt      int64
	State      string
}

// DispatchResult is the outcome of one cross-region dispatch.
type DispatchResult struct {
	OrderID    string
	HomeRegion string
	Region     string
	LoanKey    string
	Overflow   bool
}

// ReturnResult is the outcome of returning one support order.
type ReturnResult struct {
	OrderID  string
	LoanKey  string
	Region   string
	Returned bool
	Overflow bool
	Reason   string
}

// OverflowRecord is one recorded overflow of a support order.
type OverflowRecord struct {
	OrderID string
	Region  string
	Reason  string
}

// RegionState is the exported form of one region.
type RegionState struct {
	ID    string
	Limit int
}

// OrderState is the exported form of one dispatched order.
type OrderState struct {
	ID         string
	HomeRegion string
	Region     string
	LoanKey    string
	State      string
	Reason     string
}

// RegionSnapshot is the recoverable picture of the whole region book.
type RegionSnapshot struct {
	Regions      []RegionState
	Reservations []CapacityReservation
	Loans        []SupportLoan
	Orders       []OrderState
}

// RegionCapacityLoan keeps region capacity, reservations and support loans.
type RegionCapacityLoan struct {
}

// NewRegionBook starts an empty region book.
func NewRegionBook() *RegionCapacityLoan {
	return &RegionCapacityLoan{}
}

// AddRegion registers one region with a hard capacity limit.
func (b *RegionCapacityLoan) AddRegion(regionID string, limit int) error {
	return errNotImplemented
}

// AdjustCapacity changes the limit used by new dispatches.
func (b *RegionCapacityLoan) AdjustCapacity(regionID string, newLimit int) error {
	return errNotImplemented
}

// ReserveCapacity holds one unit of a region for an order.
func (b *RegionCapacityLoan) ReserveCapacity(regionID, reservationID string) (CapacityReservation, error) {
	return CapacityReservation{}, errNotImplemented
}

// ReleaseReservation releases a held capacity unit.
func (b *RegionCapacityLoan) ReleaseReservation(reservationID string) error {
	return errNotImplemented
}

// CapLoan sets the maximum borrowed units for one ordered region pair.
func (b *RegionCapacityLoan) CapLoan(fromRegion, toRegion string, cap int) error {
	return errNotImplemented
}

// RequestLoan borrows capacity from the target region.
func (b *RegionCapacityLoan) RequestLoan(fromRegion, toRegion, loanKey string, units int, dueAt int64) (SupportLoan, error) {
	return SupportLoan{}, errNotImplemented
}

// DispatchCrossRegion dispatches an order into the borrowed region.
func (b *RegionCapacityLoan) DispatchCrossRegion(orderID, fromRegion, toRegion, loanKey string) (DispatchResult, error) {
	return DispatchResult{}, errNotImplemented
}

// ReturnLoan attempts to return every order carried by one loan.
func (b *RegionCapacityLoan) ReturnLoan(loanKey string) ([]ReturnResult, error) {
	return nil, errNotImplemented
}

// ReturnDue attempts the return of every loan whose due time has passed.
func (b *RegionCapacityLoan) ReturnDue(at int64) ([]ReturnResult, error) {
	return nil, errNotImplemented
}

// MarkOverflow records why a support order stays in its home region.
func (b *RegionCapacityLoan) MarkOverflow(orderID, reason string) (OverflowRecord, error) {
	return OverflowRecord{}, errNotImplemented
}

// RegionUsage reports in-flight, reserved and overflow counts of a region.
func (b *RegionCapacityLoan) RegionUsage(regionID string) (RegionUsage, error) {
	return RegionUsage{}, errNotImplemented
}

// OrdersIn returns the orders currently counted in a region.
func (b *RegionCapacityLoan) OrdersIn(regionID string) []string {
	return nil
}

// LoansFor returns the loans registered for one ordered region pair.
func (b *RegionCapacityLoan) LoansFor(fromRegion, toRegion string) []SupportLoan {
	return nil
}

// Snapshot exports the recoverable state of the region book.
func (b *RegionCapacityLoan) Snapshot() RegionSnapshot {
	return RegionSnapshot{}
}

// Restore replaces the region book with a validated snapshot.
func (b *RegionCapacityLoan) Restore(snap RegionSnapshot) error {
	return errNotImplemented
}
