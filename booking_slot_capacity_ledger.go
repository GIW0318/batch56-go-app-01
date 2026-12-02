package task

import (
	"errors"
	"sync"
)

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

type slotAccount struct {
	slot     ResourceSlot
	requests map[string]*CapacityRequest
	waitlist []string
	nextSeq  int64
}

type fingerprintBinding struct {
	slotID    string
	requestID string
	units     int64
}

// SlotCapacityLedger owns resource slots and their capacity request queues.
type SlotCapacityLedger struct {
	mu           sync.Mutex
	slots        map[string]*slotAccount
	fingerprints map[string]fingerprintBinding
}

// NewSlotLedger builds an empty slot ledger.
func NewSlotLedger() *SlotCapacityLedger {
	return &SlotCapacityLedger{
		slots:        make(map[string]*slotAccount),
		fingerprints: make(map[string]fingerprintBinding),
	}
}

// OpenSlot opens one capacity window for a resource.
func (l *SlotCapacityLedger) OpenSlot(slotID string, capacity int64) (ResourceSlot, error) {
	if slotID == "" {
		return ResourceSlot{}, ErrInvalidSlotID
	}
	if capacity <= 0 {
		return ResourceSlot{}, ErrInvalidCapacity
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	if _, exists := l.slots[slotID]; exists {
		return ResourceSlot{}, ErrSlotExists
	}

	account := &slotAccount{
		slot: ResourceSlot{
			SlotID:   slotID,
			Capacity: capacity,
			Used:     0,
			State:    SlotOpen,
		},
		requests: make(map[string]*CapacityRequest),
	}
	l.slots[slotID] = account
	return account.slot, nil
}

// SubmitRequest records one capacity application against a slot.
func (l *SlotCapacityLedger) SubmitRequest(slotID, requestID, fingerprint string, units int64) (CapacityRequest, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	account, exists := l.slots[slotID]
	if !exists {
		return CapacityRequest{}, ErrSlotNotFound
	}
	if requestID == "" || fingerprint == "" {
		return CapacityRequest{}, ErrInvalidRequest
	}
	if units <= 0 {
		return CapacityRequest{}, ErrInvalidCapacity
	}

	if binding, exists := l.fingerprints[fingerprint]; exists {
		original := l.requestFromBindingLocked(binding)
		if binding.slotID != slotID || original == nil || binding.units != units {
			return CapacityRequest{}, ErrDuplicateRequest
		}
		return l.snapshotRequestLocked(account, original), nil
	}

	if units > account.slot.Capacity {
		return CapacityRequest{}, ErrSlotCapacityExceed
	}
	if _, exists := account.requests[requestID]; exists {
		return CapacityRequest{}, ErrInvalidRequest
	}

	account.nextSeq++
	request := &CapacityRequest{
		RequestID:   requestID,
		SlotID:      slotID,
		Fingerprint: fingerprint,
		Units:       units,
		Seq:         account.nextSeq,
		State:       RequestWaitlisted,
	}
	account.requests[requestID] = request
	account.waitlist = append(account.waitlist, requestID)
	l.fingerprints[fingerprint] = fingerprintBinding{
		slotID:    slotID,
		requestID: requestID,
		units:     units,
	}
	refreshPositionsLocked(account)
	return l.snapshotRequestLocked(account, request), nil
}

// DecideNext runs one decision round and grants only the waitlist head when it fits.
func (l *SlotCapacityLedger) DecideNext(slotID string) (DecideResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, exists := l.slots[slotID]
	if !exists {
		return DecideResult{}, ErrSlotNotFound
	}

	result := DecideResult{
		SlotID:   slotID,
		Waitlist: len(account.waitlist),
	}
	if len(account.waitlist) == 0 {
		return result, nil
	}

	head := account.requests[account.waitlist[0]]
	if !headFitsLocked(account, head) {
		result.Request = l.snapshotRequestLocked(account, head)
		return result, nil
	}

	granted := grantHeadLocked(account)
	result.Granted = true
	result.Request = l.snapshotRequestLocked(account, granted)
	result.Waitlist = len(account.waitlist)
	return result, nil
}

// GrantHead grants the waitlist head when its declared units fit the remaining capacity.
func (l *SlotCapacityLedger) GrantHead(slotID string) (CapacityRequest, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, exists := l.slots[slotID]
	if !exists {
		return CapacityRequest{}, ErrSlotNotFound
	}
	if len(account.waitlist) == 0 {
		return CapacityRequest{}, ErrNoWaitlistHead
	}

	head := account.requests[account.waitlist[0]]
	if !headFitsLocked(account, head) {
		return CapacityRequest{}, ErrHeadNotGrantable
	}

	granted := grantHeadLocked(account)
	return l.snapshotRequestLocked(account, granted), nil
}

// ConfirmGrant confirms a granted request before it is fulfilled.
func (l *SlotCapacityLedger) ConfirmGrant(slotID, requestID string) (CapacityRequest, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, request, err := l.lookupLocked(slotID, requestID)
	if err != nil {
		return CapacityRequest{}, err
	}
	if request.State != RequestGranted {
		return CapacityRequest{}, ErrRequestState
	}

	request.State = RequestConfirmed
	return l.snapshotRequestLocked(account, request), nil
}

// ReleaseCapacity cancels a granted or confirmed request and returns its units.
func (l *SlotCapacityLedger) ReleaseCapacity(slotID, requestID string) (ReleaseResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, request, err := l.lookupLocked(slotID, requestID)
	if err != nil {
		return ReleaseResult{}, err
	}
	if request.State != RequestGranted && request.State != RequestConfirmed {
		return ReleaseResult{}, ErrRequestState
	}

	released := request.Units
	account.slot.Used -= released
	if account.slot.Used < 0 {
		account.slot.Used = 0
	}
	request.State = RequestCancelled
	request.Position = 0

	result := ReleaseResult{
		SlotID:   slotID,
		Released: released,
		Used:     account.slot.Used,
	}
	if len(account.waitlist) > 0 {
		head := account.requests[account.waitlist[0]]
		result.Head = l.snapshotRequestLocked(account, head)
		result.Woken = true
	}
	return result, nil
}

// PeekWaitlist returns the waitlisted requests in arrival order.
func (l *SlotCapacityLedger) PeekWaitlist(slotID string) []CapacityRequest {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, exists := l.slots[slotID]
	if !exists {
		return nil
	}

	queue := make([]CapacityRequest, 0, len(account.waitlist))
	for position, requestID := range account.waitlist {
		request := l.snapshotRequestLocked(account, account.requests[requestID])
		request.Position = position + 1
		queue = append(queue, request)
	}
	return queue
}

// ExpireGrant reclaims a granted request that was not confirmed in time.
func (l *SlotCapacityLedger) ExpireGrant(slotID, requestID string) (CapacityRequest, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, request, err := l.lookupLocked(slotID, requestID)
	if err != nil {
		return CapacityRequest{}, err
	}
	if request.State != RequestGranted {
		return CapacityRequest{}, ErrRequestState
	}

	account.slot.Used -= request.Units
	if account.slot.Used < 0 {
		account.slot.Used = 0
	}
	request.State = RequestExpired
	request.Position = 0
	return l.snapshotRequestLocked(account, request), nil
}

// SlotStatus returns a copy of one slot record.
func (l *SlotCapacityLedger) SlotStatus(slotID string) (ResourceSlot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, exists := l.slots[slotID]
	if !exists {
		return ResourceSlot{}, ErrSlotNotFound
	}
	return account.slot, nil
}

// WaitlistPosition returns the one-based queue position of a request, or zero.
func (l *SlotCapacityLedger) WaitlistPosition(slotID, requestID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, exists := l.slots[slotID]
	if !exists {
		return 0, ErrSlotNotFound
	}
	if _, exists := account.requests[requestID]; !exists {
		return 0, ErrRequestNotFound
	}

	for position, queuedID := range account.waitlist {
		if queuedID == requestID {
			return position + 1, nil
		}
	}
	return 0, nil
}

// RequestOf returns a copy of one request record.
func (l *SlotCapacityLedger) RequestOf(slotID, requestID string) (CapacityRequest, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	account, exists := l.slots[slotID]
	if !exists {
		return CapacityRequest{}, false
	}
	request, exists := account.requests[requestID]
	if !exists {
		return CapacityRequest{}, false
	}
	return l.snapshotRequestLocked(account, request), true
}

func (l *SlotCapacityLedger) initLocked() {
	if l.slots == nil {
		l.slots = make(map[string]*slotAccount)
	}
	if l.fingerprints == nil {
		l.fingerprints = make(map[string]fingerprintBinding)
	}
}

func (l *SlotCapacityLedger) lookupLocked(slotID, requestID string) (*slotAccount, *CapacityRequest, error) {
	account, exists := l.slots[slotID]
	if !exists {
		return nil, nil, ErrSlotNotFound
	}
	request, exists := account.requests[requestID]
	if !exists {
		return nil, nil, ErrRequestNotFound
	}
	return account, request, nil
}

func (l *SlotCapacityLedger) requestFromBindingLocked(binding fingerprintBinding) *CapacityRequest {
	account, exists := l.slots[binding.slotID]
	if !exists {
		return nil
	}
	return account.requests[binding.requestID]
}

func (l *SlotCapacityLedger) snapshotRequestLocked(account *slotAccount, request *CapacityRequest) CapacityRequest {
	snapshot := *request
	for position, requestID := range account.waitlist {
		if requestID == request.RequestID {
			snapshot.Position = position + 1
			break
		}
	}
	if snapshot.State != RequestWaitlisted {
		snapshot.Position = 0
	}
	return snapshot
}

func headFitsLocked(account *slotAccount, request *CapacityRequest) bool {
	return request.Units <= account.slot.Capacity-account.slot.Used
}

func grantHeadLocked(account *slotAccount) *CapacityRequest {
	headID := account.waitlist[0]
	head := account.requests[headID]

	account.slot.Used += head.Units
	head.State = RequestGranted
	head.Position = 0
	account.waitlist = account.waitlist[1:]
	refreshPositionsLocked(account)
	return head
}

func refreshPositionsLocked(account *slotAccount) {
	for position, requestID := range account.waitlist {
		account.requests[requestID].Position = position + 1
	}
}
