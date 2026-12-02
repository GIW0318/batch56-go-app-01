package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidLimit    = errors.New("in-flight recall limit must be positive")
	ErrInvalidObject   = errors.New("invalid object")
	ErrObjectExists    = errors.New("object already exists")
	ErrObjectNotFound  = errors.New("object not found")
	ErrObjectState     = errors.New("object is not in the required state")
	ErrInvalidPriority = errors.New("invalid recall priority")
	ErrRecallPending   = errors.New("object already has an active recall at this priority")
	ErrNoRecall        = errors.New("no recall request at this priority")
	ErrRecallState     = errors.New("recall request is not in the required state")
	ErrRecallLimit     = errors.New("account in-flight recall limit reached")
	ErrRetryExhausted  = errors.New("recall retry already used")
)

const (
	// ReadWindowTTL is how long one completed recall stays readable.
	ReadWindowTTL = 100

	ObjectOnline   = "online"
	ObjectArchived = "archived"
	ObjectReadable = "readable"
	ObjectDeleted  = "deleted"

	RecallQueued    = "queued"
	RecallCompleted = "completed"
	RecallFailed    = "failed"
	RecallCancelled = "cancelled"

	ReadStateRecalling = "recalling"
)

// VaultObject is one stored object that can move to the archive tier.
type VaultObject struct {
	ObjectID  string
	AccountID string
	Size      int64
	State     string
}

// RecallRequest is one recall queue entry keyed by object and priority.
type RecallRequest struct {
	ObjectID    string
	Priority    int
	Count       int
	State       string
	Attempts    int
	RequestedAt int64
	CompletedAt int64
}

// ReadResult reports what an archived object read may expose.
type ReadResult struct {
	ObjectID        string
	State           string
	Readable        bool
	WindowExpiresAt int64
}

type recallKey struct {
	objectID string
	priority int
}

// FilevaultArchiveRecall owns archived objects and recall requests.
// All state lives behind one mutex so concurrent merge, complete, cancel
// and delete calls always observe one consistent snapshot.
type FilevaultArchiveRecall struct {
	mu sync.Mutex

	maxInFlight int
	objects     map[string]*VaultObject
	recalls     map[recallKey]*RecallRequest
	inFlight    map[string]int
}

// NewFilevaultArchiveRecall builds a store with a per-account in-flight cap.
func NewFilevaultArchiveRecall(maxInFlight int) (*FilevaultArchiveRecall, error) {
	if maxInFlight <= 0 {
		return nil, ErrInvalidLimit
	}
	return &FilevaultArchiveRecall{
		maxInFlight: maxInFlight,
		objects:     make(map[string]*VaultObject),
		recalls:     make(map[recallKey]*RecallRequest),
		inFlight:    make(map[string]int),
	}, nil
}

// PutObject registers one online object.
func (f *FilevaultArchiveRecall) PutObject(objectID, accountID string, size int64) (VaultObject, error) {
	if objectID == "" || accountID == "" || size <= 0 {
		return VaultObject{}, ErrInvalidObject
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.objects[objectID]; ok {
		return VaultObject{}, ErrObjectExists
	}
	obj := VaultObject{
		ObjectID:  objectID,
		AccountID: accountID,
		Size:      size,
		State:     ObjectOnline,
	}
	f.objects[objectID] = &obj
	return obj, nil
}

// Archive moves an online object to the archive tier.
func (f *FilevaultArchiveRecall) Archive(objectID string) (VaultObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	obj, ok := f.objects[objectID]
	if !ok || obj.State == ObjectDeleted {
		return VaultObject{}, ErrObjectNotFound
	}
	if obj.State != ObjectOnline {
		return VaultObject{}, ErrObjectState
	}
	obj.State = ObjectArchived
	return *obj, nil
}

// RequestRecall submits a strict recall request for one priority.
func (f *FilevaultArchiveRecall) RequestRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	return f.submitRecall(objectID, priority, now, false)
}

// MergeRecall merges one recall intent into the active request at the same priority.
func (f *FilevaultArchiveRecall) MergeRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	return f.submitRecall(objectID, priority, now, true)
}

// GetRecallState reports the active or last request at one priority.
func (f *FilevaultArchiveRecall) GetRecallState(objectID string, priority int) (RecallRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	req, ok := f.recalls[recallKey{objectID: objectID, priority: priority}]
	if !ok {
		return RecallRequest{}, ErrNoRecall
	}
	return *req, nil
}

// CompleteRecall finishes the request and opens the readable window.
func (f *FilevaultArchiveRecall) CompleteRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	req, ok := f.recalls[recallKey{objectID: objectID, priority: priority}]
	if !ok {
		return RecallRequest{}, ErrNoRecall
	}
	if req.State != RecallQueued {
		return RecallRequest{}, ErrRecallState
	}
	req.State = RecallCompleted
	req.CompletedAt = now
	f.releaseSlot(f.objects[objectID])
	if obj, exists := f.objects[objectID]; exists && obj.State != ObjectDeleted {
		obj.State = ObjectReadable
	}
	return *req, nil
}

// FailRecall marks the request failed while keeping its record.
func (f *FilevaultArchiveRecall) FailRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	req, ok := f.recalls[recallKey{objectID: objectID, priority: priority}]
	if !ok {
		return RecallRequest{}, ErrNoRecall
	}
	if req.State != RecallQueued {
		return RecallRequest{}, ErrRecallState
	}
	req.State = RecallFailed
	return *req, nil
}

// RetryRecall requeues a failed request once.
func (f *FilevaultArchiveRecall) RetryRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	req, ok := f.recalls[recallKey{objectID: objectID, priority: priority}]
	if !ok {
		return RecallRequest{}, ErrNoRecall
	}
	if req.State != RecallFailed {
		return RecallRequest{}, ErrRecallState
	}
	if req.Attempts > 0 {
		return RecallRequest{}, ErrRetryExhausted
	}
	req.Attempts++
	req.State = RecallQueued
	return *req, nil
}

// CancelRecall cancels one request and releases its in-flight slot.
func (f *FilevaultArchiveRecall) CancelRecall(objectID string, priority int) (RecallRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	req, ok := f.recalls[recallKey{objectID: objectID, priority: priority}]
	if !ok {
		return RecallRequest{}, ErrNoRecall
	}
	if req.State != RecallQueued && req.State != RecallFailed {
		return RecallRequest{}, ErrRecallState
	}
	f.releaseSlot(f.objects[objectID])
	req.State = RecallCancelled
	req.Count = 0
	return *req, nil
}

// ReadWindow reports whether an archived object may be read right now.
func (f *FilevaultArchiveRecall) ReadWindow(objectID string, priority int, now int64) (ReadResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	obj, ok := f.objects[objectID]
	if !ok || obj.State == ObjectDeleted {
		return ReadResult{}, ErrObjectNotFound
	}
	f.refreshWindow(objectID, now)
	result := ReadResult{ObjectID: objectID, State: obj.State}
	req, ok := f.recalls[recallKey{objectID: objectID, priority: priority}]
	switch {
	case ok && req.State == RecallCompleted && now <= req.CompletedAt+ReadWindowTTL:
		result.State = ObjectReadable
		result.Readable = true
		result.WindowExpiresAt = req.CompletedAt + ReadWindowTTL
	case ok && req.State == RecallQueued:
		result.State = ReadStateRecalling
	default:
		result.State = ObjectArchived
	}
	return result, nil
}

// DeleteArchived removes an archived object with no outstanding recall.
func (f *FilevaultArchiveRecall) DeleteArchived(objectID string) (VaultObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	obj, ok := f.objects[objectID]
	if !ok || obj.State == ObjectDeleted {
		return VaultObject{}, ErrObjectNotFound
	}
	if f.objectHasInFlight(objectID) {
		return VaultObject{}, ErrRecallPending
	}
	if obj.State != ObjectArchived && obj.State != ObjectReadable {
		return VaultObject{}, ErrObjectState
	}
	obj.State = ObjectDeleted
	return *obj, nil
}

// ListRecalls lists every recall request.
func (f *FilevaultArchiveRecall) ListRecalls() []RecallRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	requests := make([]RecallRequest, 0, len(f.recalls))
	for _, req := range f.recalls {
		requests = append(requests, *req)
	}
	sort.Slice(requests, func(i, j int) bool {
		if requests[i].ObjectID != requests[j].ObjectID {
			return requests[i].ObjectID < requests[j].ObjectID
		}
		return requests[i].Priority < requests[j].Priority
	})
	return requests
}

// ListObjects lists every registered object.
func (f *FilevaultArchiveRecall) ListObjects() []VaultObject {
	f.mu.Lock()
	defer f.mu.Unlock()
	objects := make([]VaultObject, 0, len(f.objects))
	for _, obj := range f.objects {
		objects = append(objects, *obj)
	}
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].ObjectID < objects[j].ObjectID
	})
	return objects
}

func (f *FilevaultArchiveRecall) submitRecall(objectID string, priority int, now int64, merge bool) (RecallRequest, error) {
	if priority <= 0 {
		return RecallRequest{}, ErrInvalidPriority
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	obj, ok := f.objects[objectID]
	if !ok || obj.State == ObjectDeleted {
		return RecallRequest{}, ErrObjectNotFound
	}
	f.refreshWindow(objectID, now)
	if obj.State != ObjectArchived {
		return RecallRequest{}, ErrObjectState
	}
	key := recallKey{objectID: objectID, priority: priority}
	if req, exists := f.recalls[key]; exists && isInFlight(req.State) {
		if !merge {
			return RecallRequest{}, ErrRecallPending
		}
		req.Count++
		return *req, nil
	}
	if f.inFlight[obj.AccountID] >= f.maxInFlight {
		return RecallRequest{}, ErrRecallLimit
	}
	req := RecallRequest{
		ObjectID:    objectID,
		Priority:    priority,
		Count:       1,
		State:       RecallQueued,
		RequestedAt: now,
	}
	f.recalls[key] = &req
	f.inFlight[obj.AccountID]++
	return req, nil
}

// refreshWindow lazily reclaims a readable window whose TTL has elapsed.
// Window expiry is anchored at completion time and is never extended by reads.
func (f *FilevaultArchiveRecall) refreshWindow(objectID string, now int64) {
	obj, ok := f.objects[objectID]
	if !ok || obj.State != ObjectReadable {
		return
	}
	if !f.objectHasOpenWindow(objectID, now) {
		obj.State = ObjectArchived
	}
}

func (f *FilevaultArchiveRecall) objectHasOpenWindow(objectID string, now int64) bool {
	for key, req := range f.recalls {
		if key.objectID == objectID &&
			req.State == RecallCompleted &&
			now <= req.CompletedAt+ReadWindowTTL {
			return true
		}
	}
	return false
}

func (f *FilevaultArchiveRecall) objectHasInFlight(objectID string) bool {
	for key, req := range f.recalls {
		if key.objectID == objectID && isInFlight(req.State) {
			return true
		}
	}
	return false
}

func (f *FilevaultArchiveRecall) releaseSlot(obj *VaultObject) {
	if obj == nil || f.inFlight[obj.AccountID] == 0 {
		return
	}
	f.inFlight[obj.AccountID]--
}

func isInFlight(state string) bool {
	return state == RecallQueued || state == RecallFailed
}
