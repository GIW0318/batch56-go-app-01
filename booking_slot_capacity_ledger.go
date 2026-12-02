package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSlotID      = errors.New("invalid slot id")
	ErrSlotExists         = errors.New("slot already exists")
	ErrSlotNotFound       = errors.New("slot not found")
	ErrInvalidCapacity    = errors.New("invalid capacity")
	ErrInvalidRequest     = errors.New("invalid request")
	ErrRequestNotFound    = errors.New("request not found")
	ErrRequestState       = errors.New("request state does not allow the operation")
	ErrDuplicateRequest   = errors.New("request fingerprint reused with a different payload")
	ErrSlotCapacityExceed = errors.New("requested units exceed slot capacity")
	ErrNoWaitlistHead     = errors.New("slot has no waitlisted request")
	ErrHeadNotGrantable   = errors.New("waitlist head cannot be granted")
)

// Slot states.
const (
	SlotOpen   = "open"
	SlotClosed = "closed"
)

// Request states.
const (
	RequestWaitlisted = "waitlisted"
	RequestGranted    = "granted"
	RequestConfirmed  = "confirmed"
	RequestCancelled  = "cancelled"
	RequestExpired    = "expired"
)

// ResourceSlot is one bookable resource window with a whole-unit capacity.
type ResourceSlot struct {
	SlotID   string
	Capacity int64
	Used     int64
	State    string
}

// CapacityRequest is one application for a block of units in a slot.
type CapacityRequest struct {
	RequestID   string
	SlotID      string
	Fingerprint string
	Units       int64
	Seq         int64
	State       string
	Position    int
}

// DecideResult reports one decision round on the head of a slot waitlist.
type DecideResult struct {
	SlotID   string
	Granted  bool
	Waitlist int
	Request  CapacityRequest
}

// ReleaseResult reports a cancellation and the capacity returned to the slot.
type ReleaseResult struct {
	SlotID   string
	Released int64
	Used     int64
	Head     CapacityRequest
	Woken    bool
}

// SlotCapacityLedger owns resource slots and their capacity request queues.
type SlotCapacityLedger struct {
}

// NewSlotLedger builds an empty slot ledger.
func NewSlotLedger() *SlotCapacityLedger {
	return &SlotCapacityLedger{}
}

// OpenSlot opens one capacity window for a resource.
func (l *SlotCapacityLedger) OpenSlot(slotID string, capacity int64) (ResourceSlot, error) {
	return ResourceSlot{}, errNotImplemented
}

// SubmitRequest records one capacity application against a slot.
func (l *SlotCapacityLedger) SubmitRequest(slotID, requestID, fingerprint string, units int64) (CapacityRequest, error) {
	return CapacityRequest{}, errNotImplemented
}

// DecideNext runs one decision round and grants only the waitlist head when it fits.
func (l *SlotCapacityLedger) DecideNext(slotID string) (DecideResult, error) {
	return DecideResult{}, errNotImplemented
}

// GrantHead grants the waitlist head when its declared units fit the remaining capacity.
func (l *SlotCapacityLedger) GrantHead(slotID string) (CapacityRequest, error) {
	return CapacityRequest{}, errNotImplemented
}

// ConfirmGrant confirms a granted request before it is fulfilled.
func (l *SlotCapacityLedger) ConfirmGrant(slotID, requestID string) (CapacityRequest, error) {
	return CapacityRequest{}, errNotImplemented
}

// ReleaseCapacity cancels a granted or confirmed request and returns its units.
func (l *SlotCapacityLedger) ReleaseCapacity(slotID, requestID string) (ReleaseResult, error) {
	return ReleaseResult{}, errNotImplemented
}

// PeekWaitlist returns the waitlisted requests in arrival order.
func (l *SlotCapacityLedger) PeekWaitlist(slotID string) []CapacityRequest {
	return nil
}

// ExpireGrant reclaims a granted request that was not confirmed in time.
func (l *SlotCapacityLedger) ExpireGrant(slotID, requestID string) (CapacityRequest, error) {
	return CapacityRequest{}, errNotImplemented
}

// SlotStatus returns a copy of one slot record.
func (l *SlotCapacityLedger) SlotStatus(slotID string) (ResourceSlot, error) {
	return ResourceSlot{}, errNotImplemented
}

// WaitlistPosition returns the one-based queue position of a request, or zero.
func (l *SlotCapacityLedger) WaitlistPosition(slotID, requestID string) (int, error) {
	return 0, errNotImplemented
}

// RequestOf returns a copy of one request record.
func (l *SlotCapacityLedger) RequestOf(slotID, requestID string) (CapacityRequest, bool) {
	return CapacityRequest{}, false
}
