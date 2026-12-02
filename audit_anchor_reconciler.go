package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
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

// versionKey 唯一标识一个业务对象版本。
type versionKey struct {
	objectID string
	version  int
}

// sealRecord 保存对象的封存区间，以及封存时点冻结的覆盖口径。
type sealRecord struct {
	from   int64
	to     int64
	frozen Coverage
}

// snapshotDTO 是 Snapshot/Restore 使用的可序列化状态载荷。
type snapshotDTO struct {
	FormatVersion  int              `json:"format_version"`
	Seq            int64            `json:"seq"`
	BackfillSeq    int64            `json:"backfill_seq"`
	Versions       []ObjectVersion  `json:"versions"`
	Entries        []AuditEntry     `json:"entries"`
	Backfills      []BackfillRecord `json:"backfills"`
	BackfillCounts map[string]int   `json:"backfill_counts"`
	Seals          []sealDTO        `json:"seals"`
	LastMissing    []VersionRef     `json:"last_missing"`
	LastDangling   []EntryRef       `json:"last_dangling"`
}

type sealDTO struct {
	ObjectID string   `json:"object_id"`
	From     int64    `json:"from"`
	To       int64    `json:"to"`
	Frozen   Coverage `json:"frozen"`
}

// AuditAnchorReconciler 把业务对象版本与审计条目双向对齐。
//
// 所有状态都由 mu 保护：一次 Reconcile 的两次方向扫描在同一把锁内
// 完成，因此必然落在同一个快照上；扫描期间的任何写入都会先争抢锁，
// 而传入的快照序号与当前序号不一致时整次核对直接作废。
type AuditAnchorReconciler struct {
	mu sync.Mutex

	seq         int64
	backfillSeq int64

	versions map[string]map[int]ObjectVersion // objectID -> version -> 版本记录
	entries  map[string]AuditEntry            // entryID -> 审计条目

	backfills        []BackfillRecord
	appliedBackfills map[versionKey]bool
	backfillCounts   map[string]int

	seals map[string]sealRecord

	lastMissing  []VersionRef
	lastDangling []EntryRef
}

// NewAuditAnchorReconciler 建立一个空的对账器。
func NewAuditAnchorReconciler() *AuditAnchorReconciler {
	return &AuditAnchorReconciler{
		versions:         make(map[string]map[int]ObjectVersion),
		entries:          make(map[string]AuditEntry),
		appliedBackfills: make(map[versionKey]bool),
		backfillCounts:   make(map[string]int),
		seals:            make(map[string]sealRecord),
	}
}

// RegisterVersion 登记一个业务对象版本。
//
// 版本的发生时刻只在登记时写入，之后任何补记或封存都不会改写它。
// 登记成功推进快照序号；重复登记与非法输入原样返回错误且不推进序号。
func (r *AuditAnchorReconciler) RegisterVersion(objectID string, version int, occurredAt int64) (ObjectVersion, error) {
	if objectID == "" || version < 1 || occurredAt <= 0 {
		return ObjectVersion{}, ErrInvalidVersion
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	bucket := r.versions[objectID]
	if bucket == nil {
		bucket = make(map[int]ObjectVersion)
		r.versions[objectID] = bucket
	}
	if _, exists := bucket[version]; exists {
		return ObjectVersion{}, ErrDuplicateVersion
	}

	record := ObjectVersion{ObjectID: objectID, Version: version, OccurredAt: occurredAt}
	bucket[version] = record
	r.seq++
	return record, nil
}

// AnchorEntry 写入一条声明锚定对象与版本的条目。
//
// 条目允许指向尚未登记的版本，写入本身始终成功；这类条目在核对时
// 归入悬空，待对应版本补登记后下一次核对自动转为有效。
func (r *AuditAnchorReconciler) AnchorEntry(entryID, objectID string, version int, entryAt int64) (AuditEntry, error) {
	if entryID == "" || objectID == "" || version < 1 || entryAt <= 0 {
		return AuditEntry{}, ErrInvalidEntry
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.entries[entryID]; exists {
		return AuditEntry{}, ErrDuplicateEntry
	}

	record := AuditEntry{EntryID: entryID, ObjectID: objectID, Version: version, EntryAt: entryAt}
	r.entries[entryID] = record
	r.seq++
	return record, nil
}

// Reconcile 在指定快照版本上做双向差集。
//
// 只接受当前快照序号：传入旧序号（或任何不一致的序号）返回
// ErrSnapshotMoved，整次核对作废且不更新最近清单。两次方向扫描在
// 同一把锁内、同一份状态上完成，不存在半份结论。
func (r *AuditAnchorReconciler) Reconcile(snapshotSeq int64) (ReconcileReport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if snapshotSeq != r.seq {
		return ReconcileReport{}, ErrSnapshotMoved
	}

	entryAnchors := make(map[versionKey]bool, len(r.entries))
	for _, entry := range r.entries {
		entryAnchors[versionKey{objectID: entry.ObjectID, version: entry.Version}] = true
	}

	// 扫描一（版本方向）：没有条目或首次有效补记引用的版本记为缺痕。
	missing := make([]VersionRef, 0)
	matched := 0
	backfilled := 0
	for objectID, bucket := range r.versions {
		for version, record := range bucket {
			key := versionKey{objectID: objectID, version: version}
			if r.appliedBackfills[key] {
				backfilled++
			}
			if entryAnchors[key] || r.appliedBackfills[key] {
				matched++
				continue
			}
			missing = append(missing, VersionRef{ObjectID: objectID, Version: record.Version})
		}
	}
	sortVersionRefs(missing)

	// 扫描二（条目方向）：指向不存在版本的条目记为悬空。
	dangling := make([]EntryRef, 0)
	for _, entry := range r.entries {
		bucket := r.versions[entry.ObjectID]
		if bucket == nil {
			dangling = append(dangling, EntryRef{EntryID: entry.EntryID, ObjectID: entry.ObjectID, Version: entry.Version})
			continue
		}
		if _, exists := bucket[entry.Version]; !exists {
			dangling = append(dangling, EntryRef{EntryID: entry.EntryID, ObjectID: entry.ObjectID, Version: entry.Version})
		}
	}
	sortEntryRefs(dangling)

	report := ReconcileReport{
		SnapshotSeq: r.seq,
		Missing:     missing,
		Dangling:    dangling,
		Matched:     matched,
		Backfilled:  backfilled,
	}

	// 只有完整算完才落盘最近一次成功核对的清单。
	r.lastMissing = cloneVersionRefs(missing)
	r.lastDangling = cloneEntryRefs(dangling)
	return report, nil
}

// ListMissing 返回最近一次成功核对得到的缺痕清单。
//
// 核对作废或之后发生新写入都不会改动这份清单，直到下一次成功核对。
func (r *AuditAnchorReconciler) ListMissing() []VersionRef {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneVersionRefs(r.lastMissing)
}

// ListDangling 返回最近一次成功核对得到的悬空条目清单。
func (r *AuditAnchorReconciler) ListDangling() []EntryRef {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneEntryRefs(r.lastDangling)
}

// BackfillNote 为已登记版本追加一条带独立补录时刻的补记。
//
// 补记只追加、不改写原版本发生时间；同一对象同一版本的首次补记
// Applied 为真，之后的补记仍登记但 Applied 为假。补录时刻落在已封存
// 区间内时返回 ErrSealed 且不登记。
func (r *AuditAnchorReconciler) BackfillNote(objectID string, version int, recordedAt int64) (BackfillRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	bucket, registered := r.versions[objectID]
	if !registered {
		return BackfillRecord{}, ErrUnknownObject
	}

	if seal, sealed := r.seals[objectID]; sealed && recordedAt >= seal.from && recordedAt <= seal.to {
		return BackfillRecord{}, ErrSealed
	}

	if _, exists := bucket[version]; !exists {
		return BackfillRecord{}, ErrInvalidBackfill
	}

	r.backfillSeq++
	key := versionKey{objectID: objectID, version: version}
	applied := !r.appliedBackfills[key]
	if applied {
		r.appliedBackfills[key] = true
	}

	record := BackfillRecord{
		EntryID:    fmt.Sprintf("backfill-%d", r.backfillSeq),
		ObjectID:   objectID,
		Version:    version,
		RecordedAt: recordedAt,
		Applied:    applied,
	}
	r.backfills = append(r.backfills, record)
	r.backfillCounts[objectID]++
	r.seq++
	return record, nil
}

// GetCoverage 返回某个对象的覆盖区间与缺口统计。
//
// 起止时刻只取已锚定版本的发生时间；对象未登记返回 ErrUnknownObject。
// 已封存对象返回封存时点冻结的覆盖口径，之后新增版本不会扩张或回退它。
func (r *AuditAnchorReconciler) GetCoverage(objectID string) (Coverage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, registered := r.versions[objectID]; !registered {
		return Coverage{}, ErrUnknownObject
	}
	if seal, sealed := r.seals[objectID]; sealed {
		return seal.frozen, nil
	}
	return r.coverageLocked(objectID), nil
}

// SealPeriod 按对象封存一个补记硬边界区间。
//
// 区间非法、对象未登记、重复封存分别返回 ErrInvalidSeal、
// ErrUnknownObject、ErrAlreadySealed；封存成功推进快照序号并冻结
// 当时的覆盖口径。
func (r *AuditAnchorReconciler) SealPeriod(objectID string, from, to int64) error {
	if from <= 0 || to < from {
		return ErrInvalidSeal
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, registered := r.versions[objectID]; !registered {
		return ErrUnknownObject
	}
	if _, already := r.seals[objectID]; already {
		return ErrAlreadySealed
	}

	frozen := r.coverageLocked(objectID)
	frozen.Sealed = true
	r.seals[objectID] = sealRecord{from: from, to: to, frozen: frozen}
	r.seq++
	return nil
}

// ListByObject 按条目号升序回看某个对象的全部审计条目。
func (r *AuditAnchorReconciler) ListByObject(objectID string) []AuditEntry {
	r.mu.Lock()
	defer r.mu.Unlock()

	entries := make([]AuditEntry, 0)
	for _, entry := range r.entries {
		if entry.ObjectID == objectID {
			entries = append(entries, entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].EntryID < entries[j].EntryID
	})
	return entries
}

// VersionsFor 按版本号升序返回某个对象的全部版本。
func (r *AuditAnchorReconciler) VersionsFor(objectID string) []ObjectVersion {
	r.mu.Lock()
	defer r.mu.Unlock()

	bucket := r.versions[objectID]
	versions := make([]ObjectVersion, 0, len(bucket))
	for _, record := range bucket {
		versions = append(versions, record)
	}
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].Version < versions[j].Version
	})
	return versions
}

// SnapshotSeq 返回当前快照序号。
func (r *AuditAnchorReconciler) SnapshotSeq() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

// VersionCount 返回已登记版本总数。
func (r *AuditAnchorReconciler) VersionCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.versionCountLocked()
}

// EntryCount 返回已写入条目总数。
func (r *AuditAnchorReconciler) EntryCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}

// BackfillCount 返回某个对象已登记的补记条数（含 Applied 为假的重复补记）。
func (r *AuditAnchorReconciler) BackfillCount(objectID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.backfillCounts[objectID]
}

// Snapshot 导出对账器的完整状态为 JSON 字节。
func (r *AuditAnchorReconciler) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	dto := snapshotDTO{
		FormatVersion:  1,
		Seq:            r.seq,
		BackfillSeq:    r.backfillSeq,
		Versions:       make([]ObjectVersion, 0, r.versionCountLocked()),
		Entries:        make([]AuditEntry, 0, len(r.entries)),
		Backfills:      cloneBackfillRecords(r.backfills),
		BackfillCounts: make(map[string]int, len(r.backfillCounts)),
		Seals:          make([]sealDTO, 0, len(r.seals)),
		LastMissing:    cloneVersionRefs(r.lastMissing),
		LastDangling:   cloneEntryRefs(r.lastDangling),
	}
	for _, bucket := range r.versions {
		for _, record := range bucket {
			dto.Versions = append(dto.Versions, record)
		}
	}
	for _, entry := range r.entries {
		dto.Entries = append(dto.Entries, entry)
	}
	sort.Slice(dto.Versions, func(i, j int) bool {
		if dto.Versions[i].ObjectID != dto.Versions[j].ObjectID {
			return dto.Versions[i].ObjectID < dto.Versions[j].ObjectID
		}
		return dto.Versions[i].Version < dto.Versions[j].Version
	})
	sort.Slice(dto.Entries, func(i, j int) bool {
		return dto.Entries[i].EntryID < dto.Entries[j].EntryID
	})
	for objectID, count := range r.backfillCounts {
		dto.BackfillCounts[objectID] = count
	}
	for objectID, seal := range r.seals {
		dto.Seals = append(dto.Seals, sealDTO{
			ObjectID: objectID,
			From:     seal.from,
			To:       seal.to,
			Frozen:   seal.frozen,
		})
	}
	sort.Slice(dto.Seals, func(i, j int) bool {
		return dto.Seals[i].ObjectID < dto.Seals[j].ObjectID
	})

	data, err := json.MarshalIndent(dto, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal audit anchor snapshot: %w", err)
	}
	return data, nil
}

// Restore 从 Snapshot 导出的字节恢复对账器状态，整体替换当前状态。
func (r *AuditAnchorReconciler) Restore(data []byte) error {
	var dto snapshotDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return fmt.Errorf("restore audit anchor snapshot: %w", err)
	}
	if dto.FormatVersion != 1 {
		return fmt.Errorf("unsupported audit anchor snapshot format version: %d", dto.FormatVersion)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	versions := make(map[string]map[int]ObjectVersion, len(dto.Versions))
	for _, record := range dto.Versions {
		bucket := versions[record.ObjectID]
		if bucket == nil {
			bucket = make(map[int]ObjectVersion)
			versions[record.ObjectID] = bucket
		}
		bucket[record.Version] = record
	}

	entries := make(map[string]AuditEntry, len(dto.Entries))
	for _, entry := range dto.Entries {
		entries[entry.EntryID] = entry
	}

	applied := make(map[versionKey]bool)
	for _, note := range dto.Backfills {
		if note.Applied {
			applied[versionKey{objectID: note.ObjectID, version: note.Version}] = true
		}
	}

	counts := dto.BackfillCounts
	if counts == nil {
		counts = make(map[string]int)
	}

	seals := make(map[string]sealRecord, len(dto.Seals))
	for _, item := range dto.Seals {
		seals[item.ObjectID] = sealRecord{from: item.From, to: item.To, frozen: item.Frozen}
	}

	r.versions = versions
	r.entries = entries
	r.backfills = cloneBackfillRecords(dto.Backfills)
	r.appliedBackfills = applied
	r.backfillCounts = counts
	r.seals = seals
	r.seq = dto.Seq
	r.backfillSeq = dto.BackfillSeq
	r.lastMissing = cloneVersionRefs(dto.LastMissing)
	r.lastDangling = cloneEntryRefs(dto.LastDangling)
	return nil
}

// coverageLocked 计算某个对象当前的实时覆盖口径，调用方必须持有 mu。
func (r *AuditAnchorReconciler) coverageLocked(objectID string) Coverage {
	bucket := r.versions[objectID]
	coverage := Coverage{ObjectID: objectID}

	entryAnchors := make(map[versionKey]bool)
	for _, entry := range r.entries {
		if entry.ObjectID == objectID {
			entryAnchors[versionKey{objectID: entry.ObjectID, version: entry.Version}] = true
		}
	}

	haveRange := false
	for _, record := range bucket {
		key := versionKey{objectID: objectID, version: record.Version}
		if entryAnchors[key] || r.appliedBackfills[key] {
			coverage.Anchored++
			if !haveRange {
				coverage.From = record.OccurredAt
				coverage.To = record.OccurredAt
				haveRange = true
			} else {
				if record.OccurredAt < coverage.From {
					coverage.From = record.OccurredAt
				}
				if record.OccurredAt > coverage.To {
					coverage.To = record.OccurredAt
				}
			}
		} else {
			coverage.Missing++
		}
	}
	return coverage
}

func (r *AuditAnchorReconciler) versionCountLocked() int {
	total := 0
	for _, bucket := range r.versions {
		total += len(bucket)
	}
	return total
}

func sortVersionRefs(refs []VersionRef) {
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].ObjectID != refs[j].ObjectID {
			return refs[i].ObjectID < refs[j].ObjectID
		}
		return refs[i].Version < refs[j].Version
	})
}

func sortEntryRefs(refs []EntryRef) {
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].EntryID != refs[j].EntryID {
			return refs[i].EntryID < refs[j].EntryID
		}
		if refs[i].ObjectID != refs[j].ObjectID {
			return refs[i].ObjectID < refs[j].ObjectID
		}
		return refs[i].Version < refs[j].Version
	})
}

func cloneVersionRefs(refs []VersionRef) []VersionRef {
	if len(refs) == 0 {
		return nil
	}
	return append(make([]VersionRef, 0, len(refs)), refs...)
}

func cloneEntryRefs(refs []EntryRef) []EntryRef {
	if len(refs) == 0 {
		return nil
	}
	return append(make([]EntryRef, 0, len(refs)), refs...)
}

func cloneBackfillRecords(records []BackfillRecord) []BackfillRecord {
	if len(records) == 0 {
		return nil
	}
	return append(make([]BackfillRecord, 0, len(records)), records...)
}
