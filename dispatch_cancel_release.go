package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrAreaExists          = errors.New("cancel book: area already registered")
	ErrAreaNotFound        = errors.New("cancel book: area not found")
	ErrInvalidArea         = errors.New("cancel book: invalid area or capacity")
	ErrAreaFull            = errors.New("cancel book: area is at capacity")
	ErrOrderExists         = errors.New("cancel book: order already registered")
	ErrOrderNotFound       = errors.New("cancel book: order not found")
	ErrOrderNotCancelled   = errors.New("cancel book: order is not cancelled")
	ErrTripRecordMissing   = errors.New("cancel book: trip record missing")
	ErrMileageExceedsTrip  = errors.New("cancel book: reported mileage exceeds the trip record")
	ErrInvalidUsage        = errors.New("cancel book: invalid mileage or wait time")
	ErrNoCompensation      = errors.New("cancel book: no compensation for order")
	ErrCompensationSettled = errors.New("cancel book: compensation already settled")
)

// Cancellation stages.
const (
	CancelStageBeforeAccept = "before_accept"
	CancelStageAfterAccept  = "after_accept"
)

// Compensation states.
const (
	CompensationPending = "pending"
	CompensationSettled = "settled"
	CompensationWaived  = "waived"
)

// CancelConfig carries the compensation rates in minor currency units.
type CancelConfig struct {
	PerKMMinor         int64
	PerWaitMinuteMinor int64
}

// Order is one dispatched order that may be cancelled.
type Order struct {
	ID       string
	AreaID   string
	DriverID string
}

// Cancellation is the record of one cancelled order.
type Cancellation struct {
	OrderID        string
	Key            string
	Stage          string
	CompensationID string
	Released       bool
}

// Compensation is the driver compensation created by one after-accept cancellation.
type Compensation struct {
	ID           string
	OrderID      string
	DriverID     string
	MileageMinor int64
	WaitMinor    int64
	TotalMinor   int64
	State        string
}

// Settlement is one merged payout batch.
type Settlement struct {
	CycleID         string
	CompensationIDs []string
	TotalMinor      int64
}

// CancelRelease keeps area capacity, orders, cancellations and compensations.
type CancelRelease struct {
	cfg            CancelConfig
	areas          map[string]int
	active         map[string]int
	orders         map[string]*Order
	tripRecords    map[string]float64
	cancellations  map[string]*Cancellation
	compensations  map[string]*Compensation
	compensationOf map[string]string
	seq            int
}

// NewCancelBook creates an empty cancel book.
func NewCancelBook(cfg CancelConfig) *CancelRelease {
	return &CancelRelease{
		cfg:            cfg,
		areas:          make(map[string]int),
		active:         make(map[string]int),
		orders:         make(map[string]*Order),
		tripRecords:    make(map[string]float64),
		cancellations:  make(map[string]*Cancellation),
		compensations:  make(map[string]*Compensation),
		compensationOf: make(map[string]string),
	}
}

// RegisterArea registers one dispatch area and its capacity.
func (c *CancelRelease) RegisterArea(areaID string, capacity int) error {
	return errNotImplemented
}

// SetAreaCapacity rewrites the capacity of one area.
func (c *CancelRelease) SetAreaCapacity(areaID string, capacity int) error {
	return errNotImplemented
}

// RegisterOrder registers one order and takes one capacity slot in its area.
func (c *CancelRelease) RegisterOrder(order Order) error {
	return errNotImplemented
}

// SetTripRecord stores the recorded trip distance used as the mileage upper bound.
func (c *CancelRelease) SetTripRecord(orderID string, kilometers float64) error {
	return errNotImplemented
}

// CancelKey returns the idempotency key of one cancellation request.
func (c *CancelRelease) CancelKey(orderID, requestID string) string {
	return ""
}

// CancelBeforeAccept cancels an order that no driver has accepted yet.
func (c *CancelRelease) CancelBeforeAccept(orderID, requestID string) (Cancellation, error) {
	return Cancellation{}, errNotImplemented
}

// CancelAfterAccept cancels an order after acceptance and evaluates compensation.
func (c *CancelRelease) CancelAfterAccept(orderID, requestID string, reportedKM float64, waitMinutes int) (Cancellation, error) {
	return Cancellation{}, errNotImplemented
}

// ReleaseCapacity returns one cancelled order slot to its area.
func (c *CancelRelease) ReleaseCapacity(orderID string) error {
	return errNotImplemented
}

// EvaluateCompensation returns the compensation of one cancelled order.
func (c *CancelRelease) EvaluateCompensation(orderID string) (Compensation, error) {
	return Compensation{}, errNotImplemented
}

// MergeForSettlement settles every pending compensation in one batch.
func (c *CancelRelease) MergeForSettlement(cycleID string) (Settlement, error) {
	return Settlement{}, errNotImplemented
}

// WaiveCompensation withdraws one compensation that has not been settled.
func (c *CancelRelease) WaiveCompensation(orderID, reason string) error {
	return errNotImplemented
}

// CapacityInArea returns the number of free capacity slots in one area.
func (c *CancelRelease) CapacityInArea(areaID string) int {
	return 0
}

// Cancellation returns the cancellation record of one order.
func (c *CancelRelease) Cancellation(orderID string) (Cancellation, bool) {
	return Cancellation{}, false
}

// Compensation returns the compensation record of one order.
func (c *CancelRelease) Compensation(orderID string) (Compensation, bool) {
	return Compensation{}, false
}
