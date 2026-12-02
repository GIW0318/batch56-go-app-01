package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidEffect       = errors.New("invalid side effect")
	ErrEffectExists        = errors.New("side effect already exists")
	ErrEffectNotFound      = errors.New("side effect not found")
	ErrInvalidKind         = errors.New("invalid side effect kind")
	ErrInvalidDisposition  = errors.New("invalid disposition")
	ErrDispositionExists   = errors.New("disposition already exists")
	ErrDispositionNotFound = errors.New("disposition not found")
	ErrRestorationExists   = errors.New("restoration already open for disposition")
	ErrRestorationNotFound = errors.New("restoration not found")
	ErrEffectClaimed       = errors.New("side effect already claimed by another restoration")
	ErrItemNotInScope      = errors.New("side effect is not in restoration scope")
	ErrAlreadyRestored     = errors.New("side effect already restored")
	ErrNotIrreversible     = errors.New("side effect is not irreversible")
	ErrExpired             = errors.New("side effect restore window expired")
	ErrNotExpired          = errors.New("side effect is not expired")
	ErrBadSnapshot         = errors.New("malformed moderation snapshot")
)

// Side effect kinds.
const (
	EffectVisibility   = "visibility"
	EffectFeature      = "feature"
	EffectQuota        = "quota"
	EffectNotification = "notification"
)

// Side effect statuses.
const (
	EffectApplied  = "applied"
	EffectRestored = "restored"
	EffectSkipped  = "skipped"
	EffectResidual = "residual"
	EffectExpired  = "expired"
	EffectManual   = "manual"
)

// Restoration states.
const (
	RestorationOpen    = "open"
	RestorationPartial = "partial"
	RestorationDone    = "done"
	RestorationManual  = "manual"
)

// RestorationWindowSeconds is the absolute restore window from disposition time.
const RestorationWindowSeconds int64 = 72 * 3600

// SideEffect is one effect applied by a disposition.
type SideEffect struct {
	ID            string
	Kind          string
	AppliedAt     int64
	Status        string
	Covered       bool
	RestorationID string
}

// RestorationItem is one side effect line inside a restoration.
type RestorationItem struct {
	EffectID string
	Kind     string
	Status   string
}

// Restoration is one restoration order rooted at a disposition.
type Restoration struct {
	ID            string
	DispositionID string
	OpenedAt      int64
	Deadline      int64
	State         string
}

// ModerationSideEffectRestore owns dispositions, effects and restorations.
type ModerationSideEffectRestore struct {
}

// NewModerationSideEffectRestore builds an empty moderation book.
func NewModerationSideEffectRestore() *ModerationSideEffectRestore {
	return &ModerationSideEffectRestore{}
}

// DefineEffect records one side effect that a disposition may apply.
func (m *ModerationSideEffectRestore) DefineEffect(effectID, kind string, appliedAt int64) error {
	return errNotImplemented
}

// RecordDisposition records one disposition with its applied effects.
func (m *ModerationSideEffectRestore) RecordDisposition(dispositionID string, at int64, effectIDs []string) error {
	return errNotImplemented
}

// OpenRestoration opens one restoration rooted at a disposition.
func (m *ModerationSideEffectRestore) OpenRestoration(restorationID, dispositionID string, at int64) error {
	return errNotImplemented
}

// ListSideEffects lists the restoration scope with current statuses.
func (m *ModerationSideEffectRestore) ListSideEffects(restorationID string) ([]RestorationItem, error) {
	return nil, errNotImplemented
}

// RestoreItem restores one side effect and returns its resulting status.
func (m *ModerationSideEffectRestore) RestoreItem(restorationID, effectID string) (string, error) {
	return "", errNotImplemented
}

// MarkResidual registers one irreversible effect as residual only.
func (m *ModerationSideEffectRestore) MarkResidual(restorationID, effectID string) error {
	return errNotImplemented
}

// Expire moves unfinished effects to manual handling after the window.
func (m *ModerationSideEffectRestore) Expire(restorationID string, now int64) (int, error) {
	return 0, errNotImplemented
}

// AssignManual assigns one expired effect to manual handling.
func (m *ModerationSideEffectRestore) AssignManual(restorationID, effectID string) error {
	return errNotImplemented
}

// RestorationState returns the state of one restoration.
func (m *ModerationSideEffectRestore) RestorationState(restorationID string) (string, error) {
	return "", errNotImplemented
}

// Items lists one restoration scope.
func (m *ModerationSideEffectRestore) Items(restorationID string) ([]RestorationItem, error) {
	return nil, errNotImplemented
}

// Deadline returns the absolute restore deadline of one restoration.
func (m *ModerationSideEffectRestore) Deadline(restorationID string) (int64, error) {
	return 0, errNotImplemented
}

// CoverEffect marks one effect as covered by a later disposition.
func (m *ModerationSideEffectRestore) CoverEffect(effectID string) error {
	return errNotImplemented
}

// Snapshot exports the whole moderation book.
func (m *ModerationSideEffectRestore) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the moderation book with an exported snapshot.
func (m *ModerationSideEffectRestore) Restore(data []byte) error {
	return errNotImplemented
}
