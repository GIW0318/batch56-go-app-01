package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidDriver    = errors.New("invalid driver id")
	ErrInvalidShift     = errors.New("invalid shift window")
	ErrInvalidTime      = errors.New("invalid timestamp")
	ErrInvalidOrder     = errors.New("invalid order id")
	ErrInvalidEvent     = errors.New("invalid event")
	ErrInvalidEventKind = errors.New("invalid event kind")
	ErrDriverNotFound   = errors.New("driver not found")
	ErrShiftNotFound    = errors.New("shift window not configured")
	ErrOutsideShift     = errors.New("driver is outside the shift window")
	ErrHeartbeatStale   = errors.New("heartbeat is stale")
	ErrNoHeartbeat      = errors.New("driver has no heartbeat")
	ErrNotInPool        = errors.New("driver is not in the dispatch pool")
	ErrOrderActive      = errors.New("driver already has an active order")
	ErrNoOrder          = errors.New("driver has no active order")
	ErrNotOnTrip        = errors.New("order is not on trip")
)

// Composed availability states.
const (
	StateOffShift          = "off_shift"
	StateOffline           = "offline"
	StateHeartbeatLost     = "heartbeat_lost"
	StateInPool            = "in_pool"
	StateAssigned          = "assigned"
	StateOnTrip            = "on_trip"
	StateAwaitingHeartbeat = "awaiting_heartbeat"
)

// Event kinds.
const (
	EventShift     = "shift"
	EventHeartbeat = "heartbeat"
	EventEnterPool = "enter_pool"
	EventLeavePool = "leave_pool"
	EventAssign    = "assign"
	EventComplete  = "complete"
)

// ShiftWindow is one driver duty window.
type ShiftWindow struct {
	Start int64
	End   int64
}

// DriverState is the raw stored state of one driver.
type DriverState struct {
	DriverID      string
	Shift         ShiftWindow
	LastHeartbeat int64
	CurrentOrder  string
	Pool          bool
	LastSeq       int64
}

// Event is one ordered availability change for a driver.
type Event struct {
	DriverID string
	Seq      int64
	Kind     string
	At       int64
	Shift    ShiftWindow
	OrderID  string
}

// DriverAvailability composes shift, heartbeat and order state.
type DriverAvailability struct {
	mu               sync.Mutex
	heartbeatTimeout int64
	drivers          map[string]*driverRecord
}

type driverRecord struct {
	DriverState

	onTrip          bool
	awaitingReentry bool
	heartbeatGen    int64
	reentryAfterGen int64
}

// NewAvailabilityBoard builds a board with the given heartbeat timeout.
func NewAvailabilityBoard(heartbeatTimeout int64) *DriverAvailability {
	return &DriverAvailability{
		heartbeatTimeout: heartbeatTimeout,
		drivers:          make(map[string]*driverRecord),
	}
}

// SetShift configures the duty window of one driver.
func (d *DriverAvailability) SetShift(driverID string, start, end int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.setShiftLocked(driverID, ShiftWindow{Start: start, End: end})
}

// Heartbeat records one online heartbeat of a driver.
func (d *DriverAvailability) Heartbeat(driverID string, at int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if at <= 0 {
		return ErrInvalidTime
	}
	rec, ok := d.drivers[driverID]
	if !ok {
		return ErrDriverNotFound
	}
	d.recordHeartbeatLocked(rec, at, true)
	return nil
}

// ComposeState combines shift, heartbeat and current order into one state.
func (d *DriverAvailability) ComposeState(driverID string, now int64) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return "", ErrDriverNotFound
	}
	return d.composeStateLocked(rec, now), nil
}

// EnterPool adds one driver to the dispatch pool.
func (d *DriverAvailability) EnterPool(driverID string, now int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return ErrDriverNotFound
	}
	return d.enterPoolLocked(rec, now)
}

// LeavePool removes one driver from the dispatch pool.
func (d *DriverAvailability) LeavePool(driverID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return ErrDriverNotFound
	}
	return d.leavePoolLocked(rec)
}

// AssignOrder dispatches one order to a pooled driver.
func (d *DriverAvailability) AssignOrder(driverID, orderID string, now int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return ErrDriverNotFound
	}
	return d.assignOrderLocked(rec, orderID, now)
}

// AcceptOrder moves one assigned order into fulfilment.
func (d *DriverAvailability) AcceptOrder(driverID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return ErrDriverNotFound
	}
	return d.acceptOrderLocked(rec)
}

// CompleteOrder finishes the active order of one driver.
func (d *DriverAvailability) CompleteOrder(driverID string, now int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return ErrDriverNotFound
	}
	return d.completeOrderLocked(rec)
}

// ApplyEvent applies one sequenced availability event.
func (d *DriverAvailability) ApplyEvent(event Event) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if event.Seq <= 0 || event.DriverID == "" {
		return ErrInvalidEvent
	}
	if !validEventKind(event.Kind) {
		return ErrInvalidEventKind
	}
	if err := validateEventPayload(event); err != nil {
		return err
	}

	rec, ok := d.drivers[event.DriverID]
	if ok && event.Seq <= rec.LastSeq {
		if event.Kind == EventHeartbeat && event.At > rec.LastHeartbeat {
			rec.LastHeartbeat = event.At
		}
		return nil
	}

	if !ok {
		if event.Kind != EventShift {
			return ErrDriverNotFound
		}
		rec = &driverRecord{DriverState: DriverState{DriverID: event.DriverID}}
		d.drivers[event.DriverID] = rec
	}

	var err error
	switch event.Kind {
	case EventShift:
		rec.Shift = event.Shift
	case EventHeartbeat:
		d.recordHeartbeatLocked(rec, event.At, true)
	case EventEnterPool:
		err = d.enterPoolLocked(rec, event.At)
	case EventLeavePool:
		err = d.leavePoolLocked(rec)
	case EventAssign:
		err = d.assignOrderLocked(rec, event.OrderID, event.At)
	case EventComplete:
		err = d.completeOrderLocked(rec)
	}
	if err != nil {
		return err
	}
	rec.LastSeq = event.Seq
	return nil
}

// Driver returns the raw stored state of one driver.
func (d *DriverAvailability) Driver(driverID string) (DriverState, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return DriverState{}, false
	}
	return rec.DriverState, true
}

// PoolDrivers lists drivers currently in the dispatch pool.
func (d *DriverAvailability) PoolDrivers(now int64) []string {
	d.mu.Lock()
	defer d.mu.Unlock()

	pool := make([]string, 0)
	for driverID, rec := range d.drivers {
		if d.isPoolableLocked(rec, now) {
			pool = append(pool, driverID)
		}
	}
	sort.Strings(pool)
	return pool
}

// HeartbeatAge returns how old the last heartbeat of one driver is.
func (d *DriverAvailability) HeartbeatAge(driverID string, now int64) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return 0, ErrDriverNotFound
	}
	if rec.LastHeartbeat == 0 {
		return 0, ErrNoHeartbeat
	}
	return now - rec.LastHeartbeat, nil
}

// Shift returns the configured duty window of one driver.
func (d *DriverAvailability) Shift(driverID string) (ShiftWindow, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rec, ok := d.drivers[driverID]
	if !ok {
		return ShiftWindow{}, ErrDriverNotFound
	}
	return rec.Shift, nil
}

func (d *DriverAvailability) setShiftLocked(driverID string, shift ShiftWindow) error {
	if driverID == "" {
		return ErrInvalidDriver
	}
	if shift.Start >= shift.End {
		return ErrInvalidShift
	}

	rec, ok := d.drivers[driverID]
	if !ok {
		rec = &driverRecord{DriverState: DriverState{DriverID: driverID}}
		d.drivers[driverID] = rec
	}
	rec.Shift = shift
	return nil
}

func (d *DriverAvailability) composeStateLocked(rec *driverRecord, now int64) string {
	if !withinShift(rec.Shift, now) {
		return StateOffShift
	}
	if rec.LastHeartbeat == 0 {
		return StateOffline
	}
	if rec.CurrentOrder != "" {
		if rec.onTrip {
			return StateOnTrip
		}
		return StateAssigned
	}
	if now-rec.LastHeartbeat > d.heartbeatTimeout {
		return StateHeartbeatLost
	}
	if rec.Pool {
		return StateInPool
	}
	return StateAwaitingHeartbeat
}

func (d *DriverAvailability) enterPoolLocked(rec *driverRecord, now int64) error {
	if !withinShift(rec.Shift, now) {
		return ErrOutsideShift
	}
	if rec.LastHeartbeat == 0 {
		return ErrNoHeartbeat
	}
	if now-rec.LastHeartbeat > d.heartbeatTimeout {
		return ErrHeartbeatStale
	}
	if rec.CurrentOrder != "" {
		return ErrOrderActive
	}
	if rec.awaitingReentry && rec.heartbeatGen <= rec.reentryAfterGen {
		return ErrHeartbeatStale
	}

	rec.Pool = true
	rec.awaitingReentry = false
	return nil
}

func (d *DriverAvailability) leavePoolLocked(rec *driverRecord) error {
	if !rec.Pool {
		return ErrNotInPool
	}
	rec.Pool = false
	rec.awaitingReentry = false
	return nil
}

func (d *DriverAvailability) assignOrderLocked(rec *driverRecord, orderID string, now int64) error {
	if orderID == "" {
		return ErrInvalidOrder
	}
	if rec.CurrentOrder != "" {
		return ErrOrderActive
	}
	if !d.isPoolableLocked(rec, now) {
		return ErrNotInPool
	}

	rec.CurrentOrder = orderID
	rec.onTrip = false
	rec.Pool = false
	rec.awaitingReentry = false
	return nil
}

func (d *DriverAvailability) acceptOrderLocked(rec *driverRecord) error {
	if rec.CurrentOrder == "" {
		return ErrNoOrder
	}
	if rec.onTrip {
		return ErrOrderActive
	}

	rec.onTrip = true
	rec.Pool = false
	return nil
}

func (d *DriverAvailability) completeOrderLocked(rec *driverRecord) error {
	if rec.CurrentOrder == "" {
		return ErrNoOrder
	}
	if !rec.onTrip {
		return ErrNotOnTrip
	}

	rec.CurrentOrder = ""
	rec.onTrip = false
	rec.Pool = false
	rec.awaitingReentry = true
	rec.reentryAfterGen = rec.heartbeatGen
	return nil
}

func (d *DriverAvailability) recordHeartbeatLocked(rec *driverRecord, at int64, advance bool) {
	if at > rec.LastHeartbeat {
		rec.LastHeartbeat = at
	}
	if !advance {
		return
	}

	rec.heartbeatGen++
	if rec.Pool && !withinShift(rec.Shift, at) {
		rec.Pool = false
	}
	if rec.awaitingReentry && rec.CurrentOrder == "" && withinShift(rec.Shift, at) {
		rec.Pool = true
		rec.awaitingReentry = false
	}
}

func (d *DriverAvailability) isPoolableLocked(rec *driverRecord, now int64) bool {
	return rec.Pool &&
		withinShift(rec.Shift, now) &&
		rec.LastHeartbeat != 0 &&
		now-rec.LastHeartbeat <= d.heartbeatTimeout &&
		rec.CurrentOrder == ""
}

func withinShift(shift ShiftWindow, at int64) bool {
	return shift.Start <= at && at < shift.End
}

func validEventKind(kind string) bool {
	switch kind {
	case EventShift, EventHeartbeat, EventEnterPool, EventLeavePool, EventAssign, EventComplete:
		return true
	default:
		return false
	}
}

func validateEventPayload(event Event) error {
	switch event.Kind {
	case EventShift:
		if event.Shift.Start >= event.Shift.End {
			return ErrInvalidShift
		}
	case EventHeartbeat:
		if event.At <= 0 {
			return ErrInvalidTime
		}
	case EventAssign:
		if event.OrderID == "" {
			return ErrInvalidOrder
		}
	}
	return nil
}
