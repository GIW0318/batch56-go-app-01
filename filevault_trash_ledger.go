package task

import (
	"errors"
	"path"
	"sort"
	"sync"
)

var (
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

const (
	stateActive  = "active"
	stateTrashed = "trashed"
	statePurged  = "purged"

	batchOpen    = "open"
	batchPurged  = "purged"
	batchExpired = "expired"

	shadowRoot = "/.filevault-shadow"

	flowMoveToTrash = "move_to_trash"
	flowRestore     = "restore"
	flowPurge       = "purge"
	flowPurgeBatch  = "purge_batch"
	flowExpire      = "expire"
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

// QuotaFlowEntry is one auditable quota movement or idempotent replay.
type QuotaFlowEntry struct {
	Sequence        int
	Operation       string
	BatchID         string
	ObjectCount     int
	ReleasedBytes   int64
	UsedBytes       int64
	AvailableBytes  int64
	AlreadyReleased bool
}

// FilevaultTrashLedger owns the objects, trash batches and quota accounting.
type FilevaultTrashLedger struct {
	mu         sync.Mutex
	totalQuota int64
	retention  int64
	maxBatch   int
	dirs       map[string]struct{}
	objects    map[string]*VaultObject
	batches    map[string]*DeleteBatch
	activeUsed int64
	trashUsed  int64
	flow       []QuotaFlowEntry
	flowSeq    int
}

// NewFilevaultTrashLedger builds a ledger with a hard quota, a retention
// period and a per-batch object limit.
func NewFilevaultTrashLedger(totalQuota, retention int64, maxBatch int) (*FilevaultTrashLedger, error) {
	if totalQuota <= 0 || retention <= 0 || maxBatch <= 0 {
		return nil, ErrInvalidConfig
	}
	return &FilevaultTrashLedger{
		totalQuota: totalQuota,
		retention:  retention,
		maxBatch:   maxBatch,
		dirs:       make(map[string]struct{}),
		objects:    make(map[string]*VaultObject),
		batches:    make(map[string]*DeleteBatch),
	}, nil
}

// CreateDir registers one directory path.
func (l *FilevaultTrashLedger) CreateDir(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if path == "" {
		return ErrInvalidDir
	}
	if _, exists := l.dirs[path]; exists {
		return ErrDirExists
	}
	l.dirs[path] = struct{}{}
	return nil
}

// DeleteDir removes one directory that no longer holds active objects.
func (l *FilevaultTrashLedger) DeleteDir(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.dirs[path]; !exists {
		return ErrDirNotFound
	}
	for _, object := range l.objects {
		if object.ParentPath == path && object.State == stateActive {
			return ErrDirNotEmpty
		}
	}
	delete(l.dirs, path)
	return nil
}

// DirExists reports whether a directory path is registered.
func (l *FilevaultTrashLedger) DirExists(path string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, exists := l.dirs[path]
	return exists
}

// AddObject registers one active object under an existing parent directory.
func (l *FilevaultTrashLedger) AddObject(id, parentPath string, size int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if id == "" || size <= 0 {
		return ErrInvalidObjectArg
	}
	if _, exists := l.objects[id]; exists {
		return ErrObjectExists
	}
	if _, exists := l.dirs[parentPath]; !exists {
		return ErrParentNotFound
	}
	quota := l.quotaStateLocked()
	if size > l.totalQuota-quota.Used {
		return ErrQuotaExceed
	}

	l.objects[id] = &VaultObject{
		ID:         id,
		ParentPath: parentPath,
		Size:       size,
		State:      stateActive,
	}
	l.activeUsed += size
	return nil
}

// MoveToTrash moves a whole batch of active objects into the trash.
func (l *FilevaultTrashLedger) MoveToTrash(batchID string, objectIDs []string, at int64) (TrashReceipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if batchID == "" || len(objectIDs) == 0 {
		return TrashReceipt{}, ErrInvalidBatch
	}
	if _, exists := l.batches[batchID]; exists {
		return TrashReceipt{}, ErrBatchExists
	}
	if len(objectIDs) > l.maxBatch {
		return TrashReceipt{}, ErrBatchTooLarge
	}

	seen := make(map[string]struct{}, len(objectIDs))
	for _, objectID := range objectIDs {
		if _, duplicated := seen[objectID]; duplicated {
			return TrashReceipt{}, ErrInvalidBatch
		}
		seen[objectID] = struct{}{}

		object, exists := l.objects[objectID]
		if !exists {
			return TrashReceipt{}, ErrObjectNotFound
		}
		if object.State != stateActive {
			return TrashReceipt{}, ErrObjectState
		}
	}

	expiresAt := at + l.retention
	l.batches[batchID] = &DeleteBatch{
		BatchID:     batchID,
		DeletedAt:   at,
		ExpiresAt:   expiresAt,
		State:       batchOpen,
		ObjectCount: len(objectIDs),
	}

	for _, objectID := range objectIDs {
		object := l.objects[objectID]
		object.State = stateTrashed
		object.BatchID = batchID
		l.activeUsed -= object.Size
		l.trashUsed += object.Size
	}

	l.appendFlowLocked(QuotaFlowEntry{
		Operation:   flowMoveToTrash,
		BatchID:     batchID,
		ObjectCount: len(objectIDs),
	})
	return TrashReceipt{
		BatchID:     batchID,
		ObjectCount: len(objectIDs),
		ExpiresAt:   expiresAt,
	}, nil
}

// Restore brings one trashed object back, rebuilding a missing parent first.
func (l *FilevaultTrashLedger) Restore(objectID string) (RestoreResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	object, exists := l.objects[objectID]
	if !exists {
		return RestoreResult{}, ErrObjectNotFound
	}
	if batch := l.batches[object.BatchID]; batch != nil && batch.State == batchExpired {
		return RestoreResult{}, ErrBatchExpired
	}
	if object.State != stateTrashed {
		return RestoreResult{}, ErrObjectState
	}

	rebuiltParent := false
	shadowPath := ""
	parentPath := object.ParentPath
	if _, exists := l.dirs[parentPath]; !exists {
		shadowPath = l.ensureShadowParentLocked(object)
		parentPath = shadowPath
		rebuiltParent = true
	} else {
		object.ShadowPath = ""
	}

	l.trashUsed -= object.Size
	l.activeUsed += object.Size
	object.State = stateActive
	object.ParentPath = parentPath

	l.appendFlowLocked(QuotaFlowEntry{
		Operation:   flowRestore,
		BatchID:     object.BatchID,
		ObjectCount: 1,
	})
	return RestoreResult{
		Object:        *object,
		RebuiltParent: rebuiltParent,
		ShadowPath:    shadowPath,
	}, nil
}

// RebuildParent recreates the parent path of a trashed object in the shadow
// area.
func (l *FilevaultTrashLedger) RebuildParent(objectID string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	object, exists := l.objects[objectID]
	if !exists {
		return "", ErrObjectNotFound
	}
	if object.State != stateTrashed {
		return "", ErrObjectState
	}
	if _, exists := l.dirs[object.ParentPath]; exists {
		return object.ParentPath, nil
	}
	return l.ensureShadowParentLocked(object), nil
}

// Purge permanently deletes one trashed object and releases its quota.
func (l *FilevaultTrashLedger) Purge(objectID string) (PurgeResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	object, exists := l.objects[objectID]
	if !exists {
		return PurgeResult{}, ErrObjectNotFound
	}
	if object.State == statePurged {
		l.appendFlowLocked(QuotaFlowEntry{
			Operation:       flowPurge,
			BatchID:         object.BatchID,
			ObjectCount:     1,
			AlreadyReleased: true,
		})
		return PurgeResult{
			ObjectID:        objectID,
			ReleasedBytes:   0,
			AlreadyReleased: true,
		}, nil
	}
	if object.State != stateTrashed {
		return PurgeResult{}, ErrObjectState
	}

	releasedBytes := l.releaseObjectLocked(object)
	if batch := l.batches[object.BatchID]; batch != nil {
		batch.ReleasedBytes += releasedBytes
		l.closeBatchIfNoTrashLocked(batch)
	}
	l.appendFlowLocked(QuotaFlowEntry{
		Operation:     flowPurge,
		BatchID:       object.BatchID,
		ObjectCount:   1,
		ReleasedBytes: releasedBytes,
	})
	return PurgeResult{
		ObjectID:      objectID,
		ReleasedBytes: releasedBytes,
	}, nil
}

// PurgeBatch permanently deletes the remaining objects of one batch.
func (l *FilevaultTrashLedger) PurgeBatch(batchID string) (PurgeReport, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	batch, exists := l.batches[batchID]
	if !exists {
		return PurgeReport{}, ErrBatchNotFound
	}

	objects := l.trashObjectsLocked(batchID)
	if len(objects) == 0 {
		l.appendFlowLocked(QuotaFlowEntry{
			Operation:       flowPurgeBatch,
			BatchID:         batchID,
			ObjectCount:     0,
			AlreadyReleased: true,
		})
		return PurgeReport{
			BatchID:         batchID,
			ReleasedBytes:   0,
			Remaining:       0,
			AlreadyReleased: true,
		}, nil
	}

	releasedBytes := int64(0)
	for _, object := range objects {
		releasedBytes += l.releaseObjectLocked(object)
	}
	batch.ReleasedBytes += releasedBytes
	batch.State = batchPurged

	l.appendFlowLocked(QuotaFlowEntry{
		Operation:     flowPurgeBatch,
		BatchID:       batchID,
		ObjectCount:   len(objects),
		ReleasedBytes: releasedBytes,
	})
	return PurgeReport{
		BatchID:       batchID,
		ReleasedBytes: releasedBytes,
		Remaining:     0,
	}, nil
}

// ExpireBatch scans the open batches that reached their expiry.
func (l *FilevaultTrashLedger) ExpireBatch(now int64) (ExpireReport, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	dueBatches := make([]*DeleteBatch, 0)
	for _, batch := range l.batches {
		if batch.State == batchOpen && now >= batch.ExpiresAt {
			dueBatches = append(dueBatches, batch)
		}
	}
	sort.Slice(dueBatches, func(i, j int) bool {
		if dueBatches[i].ExpiresAt != dueBatches[j].ExpiresAt {
			return dueBatches[i].ExpiresAt < dueBatches[j].ExpiresAt
		}
		return dueBatches[i].BatchID < dueBatches[j].BatchID
	})

	report := ExpireReport{Batches: make([]BatchExpiry, 0, len(dueBatches))}
	for _, batch := range dueBatches {
		objects := l.trashObjectsLocked(batch.BatchID)
		releasedBytes := int64(0)
		for _, object := range objects {
			releasedBytes += l.releaseObjectLocked(object)
		}
		batch.ReleasedBytes += releasedBytes
		batch.State = batchExpired

		report.Batches = append(report.Batches, BatchExpiry{
			BatchID:       batch.BatchID,
			ReleasedBytes: releasedBytes,
			Objects:       len(objects),
		})
		l.appendFlowLocked(QuotaFlowEntry{
			Operation:     flowExpire,
			BatchID:       batch.BatchID,
			ObjectCount:   len(objects),
			ReleasedBytes: releasedBytes,
		})
	}
	return report, nil
}

// ListTrash lists the trashed objects.
func (l *FilevaultTrashLedger) ListTrash() []TrashEntry {
	l.mu.Lock()
	defer l.mu.Unlock()

	entries := make([]TrashEntry, 0, len(l.objects))
	for _, object := range l.objects {
		if object.State != stateTrashed {
			continue
		}
		expiresAt := int64(0)
		if batch := l.batches[object.BatchID]; batch != nil {
			expiresAt = batch.ExpiresAt
		}
		entries = append(entries, TrashEntry{
			ObjectID:   object.ID,
			BatchID:    object.BatchID,
			ParentPath: object.ParentPath,
			Size:       object.Size,
			ExpiresAt:  expiresAt,
			ShadowPath: object.ShadowPath,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].BatchID != entries[j].BatchID {
			return entries[i].BatchID < entries[j].BatchID
		}
		return entries[i].ObjectID < entries[j].ObjectID
	})
	return entries
}

// GetQuota reports the vault quota usage.
func (l *FilevaultTrashLedger) GetQuota() QuotaState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.quotaStateLocked()
}

// BatchState returns one delete batch.
func (l *FilevaultTrashLedger) BatchState(batchID string) (DeleteBatch, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	batch, exists := l.batches[batchID]
	if !exists {
		return DeleteBatch{}, ErrBatchNotFound
	}
	return *batch, nil
}

// ObjectState returns one object.
func (l *FilevaultTrashLedger) ObjectState(objectID string) (VaultObject, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	object, exists := l.objects[objectID]
	if !exists {
		return VaultObject{}, ErrObjectNotFound
	}
	return *object, nil
}

// QuotaFlowEntries returns the sequence of quota flow rows.
func (l *FilevaultTrashLedger) QuotaFlowEntries() []QuotaFlowEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append(make([]QuotaFlowEntry, 0, len(l.flow)), l.flow...)
}

func (l *FilevaultTrashLedger) quotaStateLocked() QuotaState {
	return QuotaState{
		Total:      l.totalQuota,
		Used:       l.activeUsed + l.trashUsed,
		ActiveUsed: l.activeUsed,
		TrashUsed:  l.trashUsed,
	}
}

func (l *FilevaultTrashLedger) appendFlowLocked(entry QuotaFlowEntry) {
	l.flowSeq++
	entry.Sequence = l.flowSeq
	quota := l.quotaStateLocked()
	entry.UsedBytes = quota.Used
	entry.AvailableBytes = l.totalQuota - quota.Used
	l.flow = append(l.flow, entry)
}

func (l *FilevaultTrashLedger) ensureShadowParentLocked(object *VaultObject) string {
	shadowPath := object.ShadowPath
	if shadowPath == "" {
		shadowPath = shadowParentPath(object.ParentPath)
	}
	if _, exists := l.dirs[shadowPath]; !exists {
		l.dirs[shadowPath] = struct{}{}
	}
	object.ShadowPath = shadowPath
	return shadowPath
}

func (l *FilevaultTrashLedger) trashObjectsLocked(batchID string) []*VaultObject {
	objects := make([]*VaultObject, 0)
	for _, object := range l.objects {
		if object.BatchID == batchID && object.State == stateTrashed {
			objects = append(objects, object)
		}
	}
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].ID < objects[j].ID
	})
	return objects
}

func (l *FilevaultTrashLedger) releaseObjectLocked(object *VaultObject) int64 {
	if object.State != stateTrashed {
		return 0
	}
	releasedBytes := object.Size
	l.trashUsed -= releasedBytes
	object.State = statePurged
	return releasedBytes
}

func (l *FilevaultTrashLedger) closeBatchIfNoTrashLocked(batch *DeleteBatch) {
	if batch.State != batchOpen {
		return
	}
	for _, object := range l.objects {
		if object.BatchID == batch.BatchID && object.State == stateTrashed {
			return
		}
	}
	batch.State = batchPurged
}

func shadowParentPath(parentPath string) string {
	return path.Join(shadowRoot, parentPath)
}
