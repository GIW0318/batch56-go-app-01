package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewOnboardingRegistrySnapshot 建立一个空的登记快照仓储。
func NewOnboardingRegistrySnapshot() *OnboardingRegistrySnapshot {
	return &OnboardingRegistrySnapshot{}
}

// FreezeSnapshot 在审核通过时冻结当前申请版本为登记快照。
func (r *OnboardingRegistrySnapshot) FreezeSnapshot(subjectID string, fields map[string]string, at string) (RegistrySnapshot, error) {
	return RegistrySnapshot{}, errNotImplemented
}

// UpdateField 尝试直接改写登记字段。
func (r *OnboardingRegistrySnapshot) UpdateField(subjectID, field, value string) error {
	return errNotImplemented
}

// OpenChangeOrder 开一张只列变更字段的差异单。
func (r *OnboardingRegistrySnapshot) OpenChangeOrder(subjectID, orderID string, changes map[string]string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// ApplyChange 在差异单待批期间更新某个已列字段的新值。
func (r *OnboardingRegistrySnapshot) ApplyChange(orderID, field, value string) error {
	return errNotImplemented
}

// ApproveChange 批准差异单并在生效时刻生成新快照版本。
func (r *OnboardingRegistrySnapshot) ApproveChange(orderID, effectiveAt string) (RegistrySnapshot, error) {
	return RegistrySnapshot{}, errNotImplemented
}

// RejectChange 驳回差异单。
func (r *OnboardingRegistrySnapshot) RejectChange(orderID string) error {
	return errNotImplemented
}

// EffectiveSnapshot 返回指定时刻生效的登记快照。
func (r *OnboardingRegistrySnapshot) EffectiveSnapshot(subjectID, at string) (RegistrySnapshot, error) {
	return RegistrySnapshot{}, errNotImplemented
}

// CurrentSnapshot 返回当前登记快照。
func (r *OnboardingRegistrySnapshot) CurrentSnapshot(subjectID string) (RegistrySnapshot, error) {
	return RegistrySnapshot{}, errNotImplemented
}

// SnapshotHistory 返回某主体的快照版本链。
func (r *OnboardingRegistrySnapshot) SnapshotHistory(subjectID string) ([]RegistrySnapshot, error) {
	return nil, errNotImplemented
}

// ReopenApplication 重开申请并引用旧快照号。
func (r *OnboardingRegistrySnapshot) ReopenApplication(subjectID, applicationID string) (ReopenResult, error) {
	return ReopenResult{}, errNotImplemented
}

// Snapshot 把当前登记仓储序列化为字节。
func (r *OnboardingRegistrySnapshot) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore 从字节恢复登记仓储。
func (r *OnboardingRegistrySnapshot) Restore(payload []byte) error { return errNotImplemented }
