package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBoard      = errors.New("invalid board capacity")
	ErrInvalidRatio      = errors.New("invalid reserved ratio")
	ErrRatioConflict     = errors.New("reserved ratio squeezes occupied normal slots")
	ErrInvalidOrder      = errors.New("invalid order id")
	ErrOrderExists       = errors.New("order already queued")
	ErrOrderNotFound     = errors.New("order not found")
	ErrInvalidPriority   = errors.New("invalid insert priority")
	ErrPriorityQuotaFull = errors.New("priority quota is full")
	ErrReservedFull      = errors.New("reserved capacity is full")
	ErrAlreadyOccupied   = errors.New("insert slot already occupied")
	ErrInsertReleased    = errors.New("insert slot already released")
	ErrBadSnapshot       = errors.New("malformed dispatch board snapshot")
)

// Insert states.
const (
	InsertAdmitted = "admitted"
	InsertOccupied = "occupied"
	InsertReleased = "released"
)

// Insert priorities.
const (
	MinInsertPriority = 1
	MaxInsertPriority = 3
)

// Insert is one priority insert request.
type Insert struct {
	ID       string
	OrderID  string
	Key      string
	Priority int
	State    string
}

// BoardState is a read-only view of the priority board.
type BoardState struct {
	Total          int
	RatioPercent   int
	Reserved       int
	NormalCapacity int
	NormalUsed     int
	ReservedUsed   int
	Queue          []string
	Accepted       []string
}

// PriorityInsert owns the normal queue, reserved slots and insert requests.
type PriorityInsert struct {
}

// NewPriorityBoard builds a board with one total capacity and the default ratio.
func NewPriorityBoard(total int) (*PriorityInsert, error) {
	return &PriorityInsert{}, errNotImplemented
}

// SetReservedRatio changes the reserved share of the total capacity.
func (p *PriorityInsert) SetReservedRatio(percent int) error {
	return errNotImplemented
}

// EnqueueNormal appends one normal order and returns its queue sequence.
func (p *PriorityInsert) EnqueueNormal(orderID string) (int, error) {
	return 0, errNotImplemented
}

// NormalQueue lists normal orders in queue sequence.
func (p *PriorityInsert) NormalQueue() []string {
	return nil
}

// DispatchNormal takes the normal queue head when a normal slot is free.
func (p *PriorityInsert) DispatchNormal() (string, bool) {
	return "", false
}

// AcceptedOrders lists normal orders already taken by drivers.
func (p *PriorityInsert) AcceptedOrders() []string {
	return nil
}

// RequestInsert admits one priority insert request.
func (p *PriorityInsert) RequestInsert(orderID string, priority int) (Insert, error) {
	return Insert{}, errNotImplemented
}

// CheckPreemptable reports whether one normal order can be preempted.
func (p *PriorityInsert) CheckPreemptable(orderID string) (bool, error) {
	return false, errNotImplemented
}

// OccupySlot moves one admitted insert into an occupied reserved slot.
func (p *PriorityInsert) OccupySlot(orderID string) error {
	return errNotImplemented
}

// ReleaseSlot frees the reserved slot of one insert.
func (p *PriorityInsert) ReleaseSlot(orderID string) error {
	return errNotImplemented
}

// ResumeNormalQueue returns the normal queue in its original sequence.
func (p *PriorityInsert) ResumeNormalQueue() []string {
	return nil
}

// InsertKey normalizes one insert key.
func (p *PriorityInsert) InsertKey(orderID string) string {
	return ""
}

// CancelAccepted cancels one accepted normal order and frees its normal slot.
func (p *PriorityInsert) CancelAccepted(orderID string) error {
	return errNotImplemented
}

// InsertOf returns one insert request by order id.
func (p *PriorityInsert) InsertOf(orderID string) (Insert, bool) {
	return Insert{}, false
}

// State returns a read-only copy of the board state.
func (p *PriorityInsert) State() BoardState {
	return BoardState{}
}

// Snapshot exports the whole board.
func (p *PriorityInsert) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the board with an exported snapshot.
func (p *PriorityInsert) Restore(data []byte) error {
	return errNotImplemented
}
