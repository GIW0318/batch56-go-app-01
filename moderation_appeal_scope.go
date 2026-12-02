package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCase        = errors.New("invalid moderation case")
	ErrAppealNotAllowed   = errors.New("appeal is not allowed")
	ErrAppealAlreadyFiled = errors.New("appeal already filed")
	ErrAppealNotFiled     = errors.New("appeal has not been filed")
	ErrAppealNotAccepted  = errors.New("appeal has not been accepted")
	ErrAppealConcluded    = errors.New("appeal has been concluded")
	ErrRestoreNotAllowed  = errors.New("temporary restore is not allowed")
	ErrRestoreExists      = errors.New("a temporary restore window is already active")
	ErrInvalidWindow      = errors.New("invalid temporary restore window")
	ErrInvalidIncrement   = errors.New("invalid incremental action")
	ErrInvalidOutcome     = errors.New("invalid review outcome")
	ErrBadSnapshot        = errors.New("malformed moderation appeal snapshot")
	ErrIncrementSuspended = errors.New("incremental moderation is suspended")
)

// Case state values.
const (
	CaseActive         = "active"
	CaseAppealFiled    = "appeal_filed"
	CaseAppealAccepted = "appeal_accepted"
	CaseUpheld         = "upheld"
	CaseRevoked        = "revoked"
)

// Appeal state values.
const (
	AppealFiledState    = "filed"
	AppealAcceptedState = "accepted"
	AppealUpheldState   = "upheld"
	AppealRevokedState  = "revoked"
)

// Restore window state values.
const (
	WindowActive  = "active"
	WindowExpired = "expired"
	WindowRevoked = "revoked"
	WindowClosed  = "closed"
)

// Review outcome values.
const (
	OutcomeUpheld  = "upheld"
	OutcomeRevoked = "revoked"
)

// Appeal is the appeal filed for one moderation case.
type Appeal struct {
	ID         string
	FiledAt    int64
	AcceptedAt int64
	State      string
}

// RestoreWindow is one temporary visibility restore period.
type RestoreWindow struct {
	ID        string
	StartAt   int64
	ExpiresAt int64
	ClosedAt  int64
	State     string
}

// SideEffect is one effect of the original moderation decision.
type SideEffect struct {
	Name    string
	Removed bool
}

// ReviewResult is the conclusion of one appeal review.
type ReviewResult struct {
	Outcome  string
	Offset   int64
	EndAt    int64
	Voided   bool
	Restored []string
}

// AppealSnapshot is the recoverable picture of one appeal case.
type AppealSnapshot struct {
	CaseID      string
	EffectiveAt int64
	Duration    int64
	State       string
	Appeal      Appeal
	Windows     []RestoreWindow
	SideEffects []SideEffect
	Now         int64
}

// ModerationAppealScope keeps the appeal, restore windows and side effects of one case.
type ModerationAppealScope struct {
}

// NewModerationAppealScope validates the moderation picture and starts an active case.
func NewModerationAppealScope(caseID string, effectiveAt, duration int64) (*ModerationAppealScope, error) {
	return &ModerationAppealScope{}, errNotImplemented
}

// FileAppeal records an appeal for an active moderation case.
func (m *ModerationAppealScope) FileAppeal(at int64) (Appeal, error) {
	return Appeal{}, errNotImplemented
}

// AcceptAppeal accepts the filed appeal and suspends incremental moderation.
func (m *ModerationAppealScope) AcceptAppeal(at int64) error {
	return errNotImplemented
}

// RequestTemporaryRestore opens one temporary visibility restore window.
func (m *ModerationAppealScope) RequestTemporaryRestore(now, expiresAt int64) (RestoreWindow, error) {
	return RestoreWindow{}, errNotImplemented
}

// ExpireRestore reclaims every restore window whose expiry has passed.
func (m *ModerationAppealScope) ExpireRestore(now int64) (int, error) {
	return 0, errNotImplemented
}

// ReviewAppeal routes the review to the upheld or revoked conclusion.
func (m *ModerationAppealScope) ReviewAppeal(outcome string, now int64) (ReviewResult, error) {
	return ReviewResult{}, errNotImplemented
}

// Uphold keeps the original moderation decision.
func (m *ModerationAppealScope) Uphold(now int64) (ReviewResult, error) {
	return ReviewResult{}, errNotImplemented
}

// Revoke voids the original moderation decision from the start.
func (m *ModerationAppealScope) Revoke(now int64) (ReviewResult, error) {
	return ReviewResult{}, errNotImplemented
}

// AppealState reports the appeal state.
func (m *ModerationAppealScope) AppealState() string {
	return ""
}

// State reports the case state.
func (m *ModerationAppealScope) State() string {
	return ""
}

// RestoreWindows returns the temporary restore windows in creation order.
func (m *ModerationAppealScope) RestoreWindows() []RestoreWindow {
	return nil
}

// ApplyIncrement applies one incremental moderation action.
func (m *ModerationAppealScope) ApplyIncrement(action string) error {
	return errNotImplemented
}

// SideEffects returns the effects of the original decision.
func (m *ModerationAppealScope) SideEffects() []SideEffect {
	return nil
}

// ContentVisible tells whether the moderated content is visible at one moment.
func (m *ModerationAppealScope) ContentVisible(now int64) bool {
	return false
}

// ModerationEndAt reports the end of the original moderation period.
func (m *ModerationAppealScope) ModerationEndAt() int64 {
	return 0
}

// Snapshot exports the recoverable state of the case.
func (m *ModerationAppealScope) Snapshot() AppealSnapshot {
	return AppealSnapshot{}
}

// Restore replaces the case state with a validated snapshot.
func (m *ModerationAppealScope) Restore(snap AppealSnapshot) error {
	return errNotImplemented
}
