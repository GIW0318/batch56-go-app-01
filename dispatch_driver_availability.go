package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewAvailabilityBoard builds a board with the given heartbeat timeout.
func NewAvailabilityBoard(heartbeatTimeout int64) *DriverAvailability {
	return &DriverAvailability{}
}

// SetShift configures the duty window of one driver.
func (d *DriverAvailability) SetShift(driverID string, start, end int64) error {
	return errNotImplemented
}

// Heartbeat records one online heartbeat of a driver.
func (d *DriverAvailability) Heartbeat(driverID string, at int64) error {
	return errNotImplemented
}

// ComposeState combines shift, heartbeat and current order into one state.
func (d *DriverAvailability) ComposeState(driverID string, now int64) (string, error) {
	return "", errNotImplemented
}

// EnterPool adds one driver to the dispatch pool.
func (d *DriverAvailability) EnterPool(driverID string, now int64) error {
	return errNotImplemented
}

// LeavePool removes one driver from the dispatch pool.
func (d *DriverAvailability) LeavePool(driverID string) error {
	return errNotImplemented
}

// AssignOrder dispatches one order to a pooled driver.
func (d *DriverAvailability) AssignOrder(driverID, orderID string, now int64) error {
	return errNotImplemented
}

// AcceptOrder moves one assigned order into fulfilment.
func (d *DriverAvailability) AcceptOrder(driverID string) error {
	return errNotImplemented
}

// CompleteOrder finishes the active order of one driver.
func (d *DriverAvailability) CompleteOrder(driverID string, now int64) error {
	return errNotImplemented
}

// ApplyEvent applies one sequenced availability event.
func (d *DriverAvailability) ApplyEvent(event Event) error {
	return errNotImplemented
}

// Driver returns the raw stored state of one driver.
func (d *DriverAvailability) Driver(driverID string) (DriverState, bool) {
	return DriverState{}, false
}

// PoolDrivers lists drivers currently in the dispatch pool.
func (d *DriverAvailability) PoolDrivers(now int64) []string {
	return nil
}

// HeartbeatAge returns how old the last heartbeat of one driver is.
func (d *DriverAvailability) HeartbeatAge(driverID string, now int64) (int64, error) {
	return 0, errNotImplemented
}

// Shift returns the configured duty window of one driver.
func (d *DriverAvailability) Shift(driverID string) (ShiftWindow, error) {
	return ShiftWindow{}, errNotImplemented
}
