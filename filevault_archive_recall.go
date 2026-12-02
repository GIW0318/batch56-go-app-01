package task

import "errors"

var errNotImplemented = errors.New("not implemented")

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

// FilevaultArchiveRecall owns archived objects and recall requests.
type FilevaultArchiveRecall struct {
}

// NewFilevaultArchiveRecall builds a store with a per-account in-flight cap.
func NewFilevaultArchiveRecall(maxInFlight int) (*FilevaultArchiveRecall, error) {
	return &FilevaultArchiveRecall{}, nil
}

// PutObject registers one online object.
func (f *FilevaultArchiveRecall) PutObject(objectID, accountID string, size int64) (VaultObject, error) {
	return VaultObject{}, errNotImplemented
}

// Archive moves an online object to the archive tier.
func (f *FilevaultArchiveRecall) Archive(objectID string) (VaultObject, error) {
	return VaultObject{}, errNotImplemented
}

// RequestRecall submits a strict recall request for one priority.
func (f *FilevaultArchiveRecall) RequestRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	return RecallRequest{}, errNotImplemented
}

// MergeRecall merges one recall intent into the active request at the same priority.
func (f *FilevaultArchiveRecall) MergeRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	return RecallRequest{}, errNotImplemented
}

// GetRecallState reports the active or last request at one priority.
func (f *FilevaultArchiveRecall) GetRecallState(objectID string, priority int) (RecallRequest, error) {
	return RecallRequest{}, errNotImplemented
}

// CompleteRecall finishes the request and opens the readable window.
func (f *FilevaultArchiveRecall) CompleteRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	return RecallRequest{}, errNotImplemented
}

// FailRecall marks the request failed while keeping its record.
func (f *FilevaultArchiveRecall) FailRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	return RecallRequest{}, errNotImplemented
}

// RetryRecall requeues a failed request once.
func (f *FilevaultArchiveRecall) RetryRecall(objectID string, priority int, now int64) (RecallRequest, error) {
	return RecallRequest{}, errNotImplemented
}

// CancelRecall cancels one request and releases its in-flight slot.
func (f *FilevaultArchiveRecall) CancelRecall(objectID string, priority int) (RecallRequest, error) {
	return RecallRequest{}, errNotImplemented
}

// ReadWindow reports whether an archived object may be read right now.
func (f *FilevaultArchiveRecall) ReadWindow(objectID string, priority int, now int64) (ReadResult, error) {
	return ReadResult{}, errNotImplemented
}

// DeleteArchived removes an archived object with no outstanding recall.
func (f *FilevaultArchiveRecall) DeleteArchived(objectID string) (VaultObject, error) {
	return VaultObject{}, errNotImplemented
}

// ListRecalls lists every recall request.
func (f *FilevaultArchiveRecall) ListRecalls() []RecallRequest {
	return nil
}

// ListObjects lists every registered object.
func (f *FilevaultArchiveRecall) ListObjects() []VaultObject {
	return nil
}
