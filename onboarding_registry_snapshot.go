package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

var (
	ErrSubjectUnknown    = errors.New("subject has no registry snapshot")
	ErrSnapshotExists    = errors.New("subject already has a current snapshot")
	ErrSnapshotImmutable = errors.New("snapshot is read only")
	ErrOrderUnknown      = errors.New("change order not found")
	ErrOrderExists       = errors.New("change order already exists")
	ErrOrderState        = errors.New("change order state does not allow this operation")
	ErrEmptyChange       = errors.New("change order must list at least one field")
	ErrFieldNotListed    = errors.New("field is not listed in the change order")
	ErrInvalidPayload    = errors.New("invalid snapshot payload")
)

const (
	OrderPending   = "pending"
	OrderEffective = "effective"
	OrderRejected  = "rejected"

	ApplicationDraft = "draft"
)

// RegistrySnapshot 是审核通过后冻结的登记事实。
type RegistrySnapshot struct {
	SnapshotID  string
	SubjectID   string
	Version     int
	Fields      map[string]string
	EffectiveAt string
	ReadOnly    bool
}

// ChangeOrder 是只列变更字段的差异单。
type ChangeOrder struct {
	OrderID        string
	SubjectID      string
	BaseSnapshotID string
	Changes        map[string]string
	Status         string
	EffectiveAt    string
}

// ReopenResult 是重开申请对旧快照的引用结果。
type ReopenResult struct {
	ApplicationID string
	SubjectID     string
	SnapshotID    string
	Status        string
}

// OnboardingRegistrySnapshot 负责登记快照冻结、差异单与版本链。
type OnboardingRegistrySnapshot struct {
	mu       sync.Mutex
	subjects map[string]*subjectRecord
	orders   map[string]*ChangeOrder
}

// subjectRecord 保存单个主体的完整版本链与重开申请引用。
type subjectRecord struct {
	SubjectID     string
	Snapshots     []RegistrySnapshot
	CurrentID     string
	ReopenResults []ReopenResult
}

// snapshotPayload 是进程重启恢复用的完整仓储载荷。
type snapshotPayload struct {
	Subjects []subjectRecord `json:"subjects"`
	Orders   []ChangeOrder   `json:"orders"`
}

// NewOnboardingRegistrySnapshot 建立一个空的登记快照仓储。
func NewOnboardingRegistrySnapshot() *OnboardingRegistrySnapshot {
	return &OnboardingRegistrySnapshot{
		subjects: make(map[string]*subjectRecord),
		orders:   make(map[string]*ChangeOrder),
	}
}

// FreezeSnapshot 在审核通过时冻结当前申请版本为登记快照。
func (r *OnboardingRegistrySnapshot) FreezeSnapshot(subjectID string, fields map[string]string, at string) (RegistrySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.subjects[subjectID]; ok {
		return RegistrySnapshot{}, ErrSnapshotExists
	}

	snap := RegistrySnapshot{
		SnapshotID:  snapshotID(subjectID, 1),
		SubjectID:   subjectID,
		Version:     1,
		Fields:      cloneFields(fields),
		EffectiveAt: at,
		ReadOnly:    true,
	}
	record := &subjectRecord{
		SubjectID: subjectID,
		Snapshots: []RegistrySnapshot{snap},
		CurrentID: snap.SnapshotID,
	}
	r.subjects[subjectID] = record
	return cloneSnapshot(snap), nil
}

// UpdateField 尝试直接改写登记字段。
func (r *OnboardingRegistrySnapshot) UpdateField(subjectID, field, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.subjects[subjectID]; !ok {
		return ErrSubjectUnknown
	}
	return ErrSnapshotImmutable
}

// OpenChangeOrder 开一张只列变更字段的差异单。
func (r *OnboardingRegistrySnapshot) OpenChangeOrder(subjectID, orderID string, changes map[string]string) (ChangeOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.subjects[subjectID]
	if !ok {
		return ChangeOrder{}, ErrSubjectUnknown
	}
	if len(changes) == 0 {
		return ChangeOrder{}, ErrEmptyChange
	}
	if _, ok := r.orders[orderID]; ok {
		return ChangeOrder{}, ErrOrderExists
	}

	order := &ChangeOrder{
		OrderID:        orderID,
		SubjectID:      subjectID,
		BaseSnapshotID: record.CurrentID,
		Changes:        cloneFields(changes),
		Status:         OrderPending,
	}
	r.orders[orderID] = order
	return cloneOrder(*order), nil
}

// ApplyChange 在差异单待批期间更新某个已列字段的新值。
func (r *OnboardingRegistrySnapshot) ApplyChange(orderID, field, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	order, ok := r.orders[orderID]
	if !ok {
		return ErrOrderUnknown
	}
	if order.Status != OrderPending {
		return ErrOrderState
	}
	if _, ok := order.Changes[field]; !ok {
		return ErrFieldNotListed
	}
	order.Changes[field] = value
	return nil
}

// ApproveChange 批准差异单并在生效时刻生成新快照版本。
func (r *OnboardingRegistrySnapshot) ApproveChange(orderID, effectiveAt string) (RegistrySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	order, ok := r.orders[orderID]
	if !ok {
		return RegistrySnapshot{}, ErrOrderUnknown
	}
	if order.Status != OrderPending {
		return RegistrySnapshot{}, ErrOrderState
	}
	record, ok := r.subjects[order.SubjectID]
	if !ok {
		return RegistrySnapshot{}, ErrSubjectUnknown
	}

	base, ok := record.findSnapshot(order.BaseSnapshotID)
	if !ok {
		return RegistrySnapshot{}, ErrSubjectUnknown
	}

	nextVersion := len(record.Snapshots) + 1
	nextFields := cloneFields(base.Fields)
	for field, value := range order.Changes {
		nextFields[field] = value
	}
	snap := RegistrySnapshot{
		SnapshotID:  snapshotID(order.SubjectID, nextVersion),
		SubjectID:   order.SubjectID,
		Version:     nextVersion,
		Fields:      nextFields,
		EffectiveAt: effectiveAt,
		ReadOnly:    true,
	}

	record.Snapshots = append(record.Snapshots, snap)
	record.CurrentID = snap.SnapshotID
	order.Status = OrderEffective
	order.EffectiveAt = effectiveAt

	return cloneSnapshot(snap), nil
}

// RejectChange 驳回差异单。
func (r *OnboardingRegistrySnapshot) RejectChange(orderID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	order, ok := r.orders[orderID]
	if !ok {
		return ErrOrderUnknown
	}
	if order.Status != OrderPending {
		return ErrOrderState
	}
	order.Status = OrderRejected
	return nil
}

// EffectiveSnapshot 返回指定时刻生效的登记快照。
func (r *OnboardingRegistrySnapshot) EffectiveSnapshot(subjectID, at string) (RegistrySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.subjects[subjectID]
	if !ok {
		return RegistrySnapshot{}, ErrSubjectUnknown
	}

	var effective *RegistrySnapshot
	for i := range record.Snapshots {
		snap := &record.Snapshots[i]
		if snap.EffectiveAt <= at {
			effective = snap
		}
	}
	if effective == nil {
		return RegistrySnapshot{}, ErrSubjectUnknown
	}
	return cloneSnapshot(*effective), nil
}

// CurrentSnapshot 返回当前登记快照。
func (r *OnboardingRegistrySnapshot) CurrentSnapshot(subjectID string) (RegistrySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.subjects[subjectID]
	if !ok {
		return RegistrySnapshot{}, ErrSubjectUnknown
	}
	snap, ok := record.findSnapshot(record.CurrentID)
	if !ok {
		return RegistrySnapshot{}, ErrSubjectUnknown
	}
	return cloneSnapshot(snap), nil
}

// SnapshotHistory 返回某主体的快照版本链。
func (r *OnboardingRegistrySnapshot) SnapshotHistory(subjectID string) ([]RegistrySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.subjects[subjectID]
	if !ok {
		return nil, ErrSubjectUnknown
	}
	history := make([]RegistrySnapshot, 0, len(record.Snapshots))
	for _, snap := range record.Snapshots {
		history = append(history, cloneSnapshot(snap))
	}
	return history, nil
}

// ReopenApplication 重开申请并引用旧快照号。
func (r *OnboardingRegistrySnapshot) ReopenApplication(subjectID, applicationID string) (ReopenResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.subjects[subjectID]
	if !ok {
		return ReopenResult{}, ErrSubjectUnknown
	}
	result := ReopenResult{
		ApplicationID: applicationID,
		SubjectID:     subjectID,
		SnapshotID:    record.CurrentID,
		Status:        ApplicationDraft,
	}
	record.ReopenResults = append(record.ReopenResults, result)
	return result, nil
}

// Snapshot 把当前登记仓储序列化为字节。
func (r *OnboardingRegistrySnapshot) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payload := snapshotPayload{
		Subjects: make([]subjectRecord, 0, len(r.subjects)),
		Orders:   make([]ChangeOrder, 0, len(r.orders)),
	}
	for _, record := range r.subjects {
		copied := subjectRecord{
			SubjectID:     record.SubjectID,
			Snapshots:     make([]RegistrySnapshot, 0, len(record.Snapshots)),
			CurrentID:     record.CurrentID,
			ReopenResults: append([]ReopenResult(nil), record.ReopenResults...),
		}
		for _, snap := range record.Snapshots {
			copied.Snapshots = append(copied.Snapshots, cloneSnapshot(snap))
		}
		payload.Subjects = append(payload.Subjects, copied)
	}
	for _, order := range r.orders {
		payload.Orders = append(payload.Orders, cloneOrder(*order))
	}

	data, err := json.Marshal(&payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	return data, nil
}

// Restore 从字节恢复登记仓储。
func (r *OnboardingRegistrySnapshot) Restore(payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(bytes.TrimSpace(payload)) == 0 {
		return ErrInvalidPayload
	}
	var loaded snapshotPayload
	decoder := json.NewDecoder(bytes.NewReader(payload))
	if err := decoder.Decode(&loaded); err != nil {
		return ErrInvalidPayload
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrInvalidPayload
	}

	subjects := make(map[string]*subjectRecord, len(loaded.Subjects))
	orders := make(map[string]*ChangeOrder, len(loaded.Orders))

	for idx := range loaded.Subjects {
		record := &loaded.Subjects[idx]
		if record.SubjectID == "" {
			return ErrInvalidPayload
		}
		if _, dup := subjects[record.SubjectID]; dup {
			return ErrInvalidPayload
		}
		if len(record.Snapshots) == 0 || record.CurrentID == "" {
			return ErrInvalidPayload
		}

		currentFound := false
		for i, snap := range record.Snapshots {
			if snap.SubjectID != record.SubjectID || snap.Fields == nil {
				return ErrInvalidPayload
			}
			if snap.Version != i+1 || snap.SnapshotID != snapshotID(record.SubjectID, snap.Version) {
				return ErrInvalidPayload
			}
			if !snap.ReadOnly {
				return ErrInvalidPayload
			}
			if snap.SnapshotID == record.CurrentID {
				currentFound = true
			}
			record.Snapshots[i].Fields = cloneFields(snap.Fields)
		}
		if !currentFound {
			return ErrInvalidPayload
		}
		for i := range record.ReopenResults {
			result := &record.ReopenResults[i]
			if result.SubjectID != record.SubjectID || result.Status != ApplicationDraft {
				return ErrInvalidPayload
			}
			if _, ok := findSnapshotIn(record.Snapshots, result.SnapshotID); !ok {
				return ErrInvalidPayload
			}
		}
		subjects[record.SubjectID] = record
	}

	for idx := range loaded.Orders {
		order := &loaded.Orders[idx]
		if order.OrderID == "" || order.Changes == nil || len(order.Changes) == 0 {
			return ErrInvalidPayload
		}
		if _, dup := orders[order.OrderID]; dup {
			return ErrInvalidPayload
		}
		record, ok := subjects[order.SubjectID]
		if !ok {
			return ErrInvalidPayload
		}
		if _, ok := findSnapshotIn(record.Snapshots, order.BaseSnapshotID); !ok {
			return ErrInvalidPayload
		}
		switch order.Status {
		case OrderPending, OrderEffective, OrderRejected:
		default:
			return ErrInvalidPayload
		}
		order.Changes = cloneFields(order.Changes)
		orders[order.OrderID] = order
	}

	r.subjects = subjects
	r.orders = orders
	return nil
}

func snapshotID(subjectID string, version int) string {
	return fmt.Sprintf("%s#v%d", subjectID, version)
}

func cloneFields(fields map[string]string) map[string]string {
	cloned := make(map[string]string, len(fields))
	for key, value := range fields {
		cloned[key] = value
	}
	return cloned
}

func cloneSnapshot(snap RegistrySnapshot) RegistrySnapshot {
	snap.Fields = cloneFields(snap.Fields)
	return snap
}

func cloneOrder(order ChangeOrder) ChangeOrder {
	order.Changes = cloneFields(order.Changes)
	return order
}

func findSnapshotIn(snapshots []RegistrySnapshot, snapshotIDValue string) (RegistrySnapshot, bool) {
	for _, snap := range snapshots {
		if snap.SnapshotID == snapshotIDValue {
			return snap, true
		}
	}
	return RegistrySnapshot{}, false
}

func (record *subjectRecord) findSnapshot(snapshotIDValue string) (RegistrySnapshot, bool) {
	return findSnapshotIn(record.Snapshots, snapshotIDValue)
}
