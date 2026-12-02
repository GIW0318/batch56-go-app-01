package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidVersion   = errors.New("invalid object version")
	ErrDuplicateVersion = errors.New("object version already registered")
	ErrInvalidEntry     = errors.New("invalid audit entry")
	ErrDuplicateEntry   = errors.New("audit entry id already used")
	ErrUnknownObject    = errors.New("object has no registered versions")
	ErrSnapshotMoved    = errors.New("snapshot advanced during reconciliation")
	ErrInvalidBackfill  = errors.New("invalid backfill note")
	ErrSealed           = errors.New("period is sealed against backfills")
	ErrInvalidSeal      = errors.New("invalid seal range")
	ErrAlreadySealed    = errors.New("object already sealed")
)

// ObjectVersion 是业务对象在某一版本上的发生记录。
type ObjectVersion struct {
	ObjectID   string
	Version    int
	OccurredAt int64
}

// AuditEntry 是写入时声明锚定对象与版本的审计条目。
type AuditEntry struct {
	EntryID  string
	ObjectID string
	Version  int
	EntryAt  int64
}

// VersionRef 指向一个业务对象版本。
type VersionRef struct {
	ObjectID string
	Version  int
}

// EntryRef 指向一条审计条目。
type EntryRef struct {
	EntryID  string
	ObjectID string
	Version  int
}

// ReconcileReport 是一次双向差集的结论。
type ReconcileReport struct {
	SnapshotSeq int64
	Missing     []VersionRef
	Dangling    []EntryRef
	Matched     int
	Backfilled  int
}

// BackfillRecord 是一次补记登记。
type BackfillRecord struct {
	EntryID    string
	ObjectID   string
	Version    int
	RecordedAt int64
	Applied    bool
}

// Coverage 是某个对象的覆盖区间与缺口统计。
type Coverage struct {
	ObjectID string
	From     int64
	To       int64
	Anchored int
	Missing  int
	Sealed   bool
}

// AuditAnchorReconciler 把业务对象版本与审计条目双向对齐。
type AuditAnchorReconciler struct{}

// NewAuditAnchorReconciler 建立一个空的对账器。
func NewAuditAnchorReconciler() *AuditAnchorReconciler { return &AuditAnchorReconciler{} }

// RegisterVersion 登记一个业务对象版本。
func (r *AuditAnchorReconciler) RegisterVersion(objectID string, version int, occurredAt int64) (ObjectVersion, error) {
	return ObjectVersion{}, errNotImplemented
}

// AnchorEntry 写入一条声明锚定对象与版本的条目。
func (r *AuditAnchorReconciler) AnchorEntry(entryID, objectID string, version int, entryAt int64) (AuditEntry, error) {
	return AuditEntry{}, errNotImplemented
}

// Reconcile 在指定快照版本上做双向差集。
func (r *AuditAnchorReconciler) Reconcile(snapshotSeq int64) (ReconcileReport, error) {
	return ReconcileReport{}, errNotImplemented
}

// ListMissing 返回最近一次核对得到的缺痕清单。
func (r *AuditAnchorReconciler) ListMissing() []VersionRef { return nil }

// ListDangling 返回最近一次核对得到的悬空条目清单。
func (r *AuditAnchorReconciler) ListDangling() []EntryRef { return nil }

// BackfillNote 为缺痕版本追加一条带补录时刻的补记。
func (r *AuditAnchorReconciler) BackfillNote(objectID string, version int, recordedAt int64) (BackfillRecord, error) {
	return BackfillRecord{}, errNotImplemented
}

// GetCoverage 返回某个对象的覆盖区间与缺口统计。
func (r *AuditAnchorReconciler) GetCoverage(objectID string) (Coverage, error) {
	return Coverage{}, errNotImplemented
}

// SealPeriod 封存某个对象的一段核对区间。
func (r *AuditAnchorReconciler) SealPeriod(objectID string, from, to int64) error {
	return errNotImplemented
}

// ListByObject 按对象回看全部条目。
func (r *AuditAnchorReconciler) ListByObject(objectID string) []AuditEntry { return nil }

// VersionsFor 按版本号返回某个对象的全部版本。
func (r *AuditAnchorReconciler) VersionsFor(objectID string) []ObjectVersion { return nil }

// SnapshotSeq 返回当前快照序号。
func (r *AuditAnchorReconciler) SnapshotSeq() int64 { return 0 }

// VersionCount 返回已登记版本总数。
func (r *AuditAnchorReconciler) VersionCount() int { return 0 }

// EntryCount 返回已写入条目总数。
func (r *AuditAnchorReconciler) EntryCount() int { return 0 }

// BackfillCount 返回某个对象的补记登记条数。
func (r *AuditAnchorReconciler) BackfillCount(objectID string) int { return 0 }

// Snapshot 导出对账器状态。
func (r *AuditAnchorReconciler) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore 从快照恢复对账器状态。
func (r *AuditAnchorReconciler) Restore(data []byte) error { return errNotImplemented }
