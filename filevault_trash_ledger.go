package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidConfig    = errors.New("quota, retention and batch size must be positive")
	ErrInvalidDir       = errors.New("directory path must not be empty")
	ErrDirExists        = errors.New("directory already exists")
	ErrDirNotFound      = errors.New("directory not found")
	ErrDirNotEmpty      = errors.New("directory still holds active objects")
	ErrParentNotFound   = errors.New("parent directory not found")
	ErrObjectExists     = errors.New("object already exists")
	ErrObjectNotFound   = errors.New("object not found")
	ErrObjectState      = errors.New("object is not in the required state")
	ErrQuotaExceed      = errors.New("vault quota would be exceeded")
	ErrBatchExists      = errors.New("delete batch already exists")
	ErrBatchNotFound    = errors.New("delete batch not found")
	ErrBatchTooLarge    = errors.New("delete batch exceeds the object limit")
	ErrBatchExpired     = errors.New("delete batch is no longer open")
	ErrInvalidBatch     = errors.New("batch id and object list must not be empty")
	ErrInvalidObjectArg = errors.New("object id must not be empty and size must be positive")
)

// VaultObject is one stored object and the lifecycle state it sits in.
type VaultObject struct {
	ID         string
	ParentPath string
	Size       int64
	BatchID    string
	State      string
	ShadowPath string
}

// DeleteBatch is one trash batch with a shared expiry.
type DeleteBatch struct {
	BatchID       string
	DeletedAt     int64
	ExpiresAt     int64
	State         string
	ObjectCount   int
	ReleasedBytes int64
}

// TrashEntry is one line of the trash listing.
type TrashEntry struct {
	ObjectID   string
	BatchID    string
	ParentPath string
	Size       int64
	ExpiresAt  int64
	ShadowPath string
}

// QuotaState breaks the vault usage into active and trash parts.
type QuotaState struct {
	Total      int64
	Used       int64
	ActiveUsed int64
	TrashUsed  int64
}

// TrashReceipt is the result of one batch move into the trash.
type TrashReceipt struct {
	BatchID     string
	ObjectCount int
	ExpiresAt   int64
}

// RestoreResult reports where an object was restored to.
type RestoreResult struct {
	Object        VaultObject
	RebuiltParent bool
	ShadowPath    string
}

// PurgeResult reports how many bytes a single purge released.
type PurgeResult struct {
	ObjectID        string
	ReleasedBytes   int64
	AlreadyReleased bool
}

// PurgeReport reports how many bytes a batch purge released.
type PurgeReport struct {
	BatchID         string
	ReleasedBytes   int64
	Remaining       int
	AlreadyReleased bool
}

// BatchExpiry is one batch handled by an expiry scan.
type BatchExpiry struct {
	BatchID       string
	ReleasedBytes int64
	Objects       int
}

// ExpireReport lists the batches handled by one expiry scan.
type ExpireReport struct {
	Batches []BatchExpiry
}

// FilevaultTrashLedger owns the objects, trash batches and quota accounting.
type FilevaultTrashLedger struct {
}

// NewFilevaultTrashLedger builds a ledger with a hard quota, a retention
// period and a per-batch object limit.
func NewFilevaultTrashLedger(totalQuota, retention int64, maxBatch int) (*FilevaultTrashLedger, error) {
	return nil, errNotImplemented
}

// CreateDir registers one directory path.
func (l *FilevaultTrashLedger) CreateDir(path string) error {
	return errNotImplemented
}

// DeleteDir removes one directory that no longer holds active objects.
func (l *FilevaultTrashLedger) DeleteDir(path string) error {
	return errNotImplemented
}

// DirExists reports whether a directory path is registered.
func (l *FilevaultTrashLedger) DirExists(path string) bool {
	return false
}

// AddObject registers one active object under an existing parent directory.
func (l *FilevaultTrashLedger) AddObject(id, parentPath string, size int64) error {
	return errNotImplemented
}

// MoveToTrash moves a whole batch of active objects into the trash.
func (l *FilevaultTrashLedger) MoveToTrash(batchID string, objectIDs []string, at int64) (TrashReceipt, error) {
	return TrashReceipt{}, errNotImplemented
}

// Restore brings one trashed object back, rebuilding a missing parent first.
func (l *FilevaultTrashLedger) Restore(objectID string) (RestoreResult, error) {
	return RestoreResult{}, errNotImplemented
}

// RebuildParent recreates the parent path of a trashed object in the shadow
// area.
func (l *FilevaultTrashLedger) RebuildParent(objectID string) (string, error) {
	return "", errNotImplemented
}

// Purge permanently deletes one trashed object and releases its quota.
func (l *FilevaultTrashLedger) Purge(objectID string) (PurgeResult, error) {
	return PurgeResult{}, errNotImplemented
}

// PurgeBatch permanently deletes the remaining objects of one batch.
func (l *FilevaultTrashLedger) PurgeBatch(batchID string) (PurgeReport, error) {
	return PurgeReport{}, errNotImplemented
}

// ExpireBatch scans the open batches that reached their expiry.
func (l *FilevaultTrashLedger) ExpireBatch(now int64) (ExpireReport, error) {
	return ExpireReport{}, errNotImplemented
}

// ListTrash lists the trashed objects.
func (l *FilevaultTrashLedger) ListTrash() []TrashEntry {
	return nil
}

// GetQuota reports the vault quota usage.
func (l *FilevaultTrashLedger) GetQuota() QuotaState {
	return QuotaState{}
}

// BatchState returns one delete batch.
func (l *FilevaultTrashLedger) BatchState(batchID string) (DeleteBatch, error) {
	return DeleteBatch{}, errNotImplemented
}

// ObjectState returns one object.
func (l *FilevaultTrashLedger) ObjectState(objectID string) (VaultObject, error) {
	return VaultObject{}, errNotImplemented
}
