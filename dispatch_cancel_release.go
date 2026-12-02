package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sync"
)

var (
	ErrAreaExists          = errors.New("cancel book: area already registered")
	ErrAreaNotFound        = errors.New("cancel book: area not found")
	ErrInvalidArea         = errors.New("cancel book: invalid area or capacity")
	ErrAreaFull            = errors.New("cancel book: area is at capacity")
	ErrInvalidOrder        = errors.New("cancel book: invalid order or driver")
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
	mu             sync.Mutex
	cfg            CancelConfig
	areas          map[string]int
	free           map[string]int
	overCapacity   map[string]int
	orders         map[string]*Order
	tripRecords    map[string]float64
	cancellations  map[string]*Cancellation
	compensations  map[string]*Compensation
	compensationOf map[string]string
	compOrder      []string
	released       map[string]bool
	seq            int
}

// NewCancelBook creates an empty cancel book.
func NewCancelBook(cfg CancelConfig) *CancelRelease {
	return &CancelRelease{
		cfg:            cfg,
		areas:          make(map[string]int),
		free:           make(map[string]int),
		overCapacity:   make(map[string]int),
		orders:         make(map[string]*Order),
		tripRecords:    make(map[string]float64),
		cancellations:  make(map[string]*Cancellation),
		compensations:  make(map[string]*Compensation),
		compensationOf: make(map[string]string),
		released:       make(map[string]bool),
	}
}

// RegisterArea registers one dispatch area and its capacity.
func (c *CancelRelease) RegisterArea(areaID string, capacity int) error {
	if areaID == "" || capacity <= 0 {
		return ErrInvalidArea
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.areas[areaID]; ok {
		return ErrAreaExists
	}
	c.areas[areaID] = capacity
	c.free[areaID] = capacity
	return nil
}

// SetAreaCapacity rewrites the capacity of one area.
func (c *CancelRelease) SetAreaCapacity(areaID string, capacity int) error {
	if areaID == "" || capacity <= 0 {
		return ErrInvalidArea
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.areas[areaID]; !ok {
		return ErrAreaNotFound
	}
	c.areas[areaID] = capacity
	return nil
}

// RegisterOrder registers one order and takes one capacity slot in its area.
func (c *CancelRelease) RegisterOrder(order Order) error {
	if order.ID == "" || order.DriverID == "" {
		return ErrInvalidOrder
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.orders[order.ID]; ok {
		return ErrOrderExists
	}
	if _, ok := c.areas[order.AreaID]; !ok {
		return ErrAreaNotFound
	}
	if c.free[order.AreaID] <= 0 {
		return ErrAreaFull
	}
	c.free[order.AreaID]--
	stored := order
	c.orders[order.ID] = &stored
	return nil
}

// SetTripRecord stores the recorded trip distance used as the mileage upper bound.
func (c *CancelRelease) SetTripRecord(orderID string, kilometers float64) error {
	if kilometers < 0 {
		return ErrInvalidUsage
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.orders[orderID]; !ok {
		return ErrOrderNotFound
	}
	c.tripRecords[orderID] = kilometers
	return nil
}

// CancelKey returns the idempotency key of one cancellation request.
func (c *CancelRelease) CancelKey(orderID, requestID string) string {
	sum := sha256.Sum256([]byte(orderID + "\x00" + requestID))
	return "cancel-" + hex.EncodeToString(sum[:16])
}

// CancelBeforeAccept cancels an order that no driver has accepted yet.
func (c *CancelRelease) CancelBeforeAccept(orderID, requestID string) (Cancellation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.cancellations[orderID]; ok {
		return *existing, nil
	}
	if _, ok := c.orders[orderID]; !ok {
		return Cancellation{}, ErrOrderNotFound
	}
	cancel := &Cancellation{
		OrderID: orderID,
		Key:     c.CancelKey(orderID, requestID),
		Stage:   CancelStageBeforeAccept,
	}
	c.cancellations[orderID] = cancel
	c.releaseLocked(orderID)
	return *cancel, nil
}

// CancelAfterAccept cancels an order after acceptance and evaluates compensation.
func (c *CancelRelease) CancelAfterAccept(orderID, requestID string, reportedKM float64, waitMinutes int) (Cancellation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.cancellations[orderID]; ok {
		return *existing, nil
	}
	order, ok := c.orders[orderID]
	if !ok {
		return Cancellation{}, ErrOrderNotFound
	}
	record, ok := c.tripRecords[orderID]
	if !ok {
		return Cancellation{}, ErrTripRecordMissing
	}
	if reportedKM < 0 || waitMinutes < 0 {
		return Cancellation{}, ErrInvalidUsage
	}
	if reportedKM > record {
		return Cancellation{}, ErrMileageExceedsTrip
	}
	cancel := &Cancellation{
		OrderID: orderID,
		Key:     c.CancelKey(orderID, requestID),
		Stage:   CancelStageAfterAccept,
	}
	c.cancellations[orderID] = cancel
	c.releaseLocked(orderID)
	comp := c.newCompensationLocked(order, reportedKM, waitMinutes)
	cancel.CompensationID = comp.ID
	return *cancel, nil
}

// newCompensationLocked builds the pending compensation of one after-accept
// cancellation from the reported mileage and wait time. The trip record only
// bounds the reported mileage; it never re-prices the compensation.
func (c *CancelRelease) newCompensationLocked(order *Order, reportedKM float64, waitMinutes int) *Compensation {
	mileage := roundToMinor(reportedKM * float64(c.cfg.PerKMMinor))
	wait := saturatingMul(int64(waitMinutes), c.cfg.PerWaitMinuteMinor)
	total := saturatingAdd(mileage, wait)
	c.seq++
	comp := &Compensation{
		ID:           fmt.Sprintf("comp-%d", c.seq),
		OrderID:      order.ID,
		DriverID:     order.DriverID,
		MileageMinor: mileage,
		WaitMinor:    wait,
		TotalMinor:   total,
		State:        CompensationPending,
	}
	c.compensations[comp.ID] = comp
	c.compensationOf[order.ID] = comp.ID
	c.compOrder = append(c.compOrder, comp.ID)
	return comp
}

// roundToMinor rounds a minor-unit amount to the nearest minor unit, half away
// from zero, and clamps it to the int64 hard limit instead of wrapping.
func roundToMinor(amount float64) int64 {
	if amount >= math.MaxInt64 {
		return math.MaxInt64
	}
	if amount <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(math.Round(amount))
}

func saturatingMul(a, b int64) int64 {
	if a > 0 && b > 0 && a > math.MaxInt64/b {
		return math.MaxInt64
	}
	if a < 0 && b < 0 && a < math.MaxInt64/b {
		return math.MaxInt64
	}
	if a > 0 && b < 0 && b < math.MinInt64/a {
		return math.MinInt64
	}
	if a < 0 && b > 0 && a < math.MinInt64/b {
		return math.MinInt64
	}
	return a * b
}

func saturatingAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

// releaseLocked returns the order slot to its area exactly once. Releasing
// never fails: when the area pool already exceeds its capacity the slot is
// still returned and the excess is recorded.
func (c *CancelRelease) releaseLocked(orderID string) {
	if c.released[orderID] {
		return
	}
	order, ok := c.orders[orderID]
	if !ok {
		return
	}
	c.released[orderID] = true
	c.free[order.AreaID]++
	if c.free[order.AreaID] > c.areas[order.AreaID] {
		c.overCapacity[order.AreaID]++
	}
	if cancel, ok := c.cancellations[orderID]; ok {
		cancel.Released = true
	}
}

// ReleaseCapacity returns one cancelled order slot to its area.
func (c *CancelRelease) ReleaseCapacity(orderID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.orders[orderID]; !ok {
		return ErrOrderNotFound
	}
	if _, ok := c.cancellations[orderID]; !ok {
		return ErrOrderNotCancelled
	}
	c.releaseLocked(orderID)
	return nil
}

// EvaluateCompensation returns the compensation of one cancelled order.
func (c *CancelRelease) EvaluateCompensation(orderID string) (Compensation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.orders[orderID]; !ok {
		return Compensation{}, ErrOrderNotFound
	}
	compID, ok := c.compensationOf[orderID]
	if !ok {
		return Compensation{}, ErrNoCompensation
	}
	return *c.compensations[compID], nil
}

// MergeForSettlement settles every pending compensation in one batch.
func (c *CancelRelease) MergeForSettlement(cycleID string) (Settlement, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	settlement := Settlement{CycleID: cycleID}
	for _, compID := range c.compOrder {
		comp := c.compensations[compID]
		if comp.State != CompensationPending {
			continue
		}
		comp.State = CompensationSettled
		settlement.CompensationIDs = append(settlement.CompensationIDs, comp.ID)
		settlement.TotalMinor = saturatingAdd(settlement.TotalMinor, comp.TotalMinor)
	}
	return settlement, nil
}

// WaiveCompensation withdraws one compensation that has not been settled.
func (c *CancelRelease) WaiveCompensation(orderID, reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.orders[orderID]; !ok {
		return ErrOrderNotFound
	}
	compID, ok := c.compensationOf[orderID]
	if !ok {
		return ErrNoCompensation
	}
	comp := c.compensations[compID]
	switch comp.State {
	case CompensationSettled:
		return ErrCompensationSettled
	case CompensationWaived:
		return nil
	}
	comp.State = CompensationWaived
	return nil
}

// CapacityInArea returns the number of free capacity slots in one area.
func (c *CancelRelease) CapacityInArea(areaID string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.free[areaID]
}

// Cancellation returns the cancellation record of one order.
func (c *CancelRelease) Cancellation(orderID string) (Cancellation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cancel, ok := c.cancellations[orderID]
	if !ok {
		return Cancellation{}, false
	}
	return *cancel, true
}

// Compensation returns the compensation record of one order.
func (c *CancelRelease) Compensation(orderID string) (Compensation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	compID, ok := c.compensationOf[orderID]
	if !ok {
		return Compensation{}, false
	}
	return *c.compensations[compID], true
}
