package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidMerge      = errors.New("merge request is invalid")
	ErrMergeExists       = errors.New("merge id already exists")
	ErrUnknownMerge      = errors.New("merge not found")
	ErrSameAccount       = errors.New("source and target accounts must differ")
	ErrAccountBusy       = errors.New("account already has an open merge")
	ErrInvalidState      = errors.New("merge state does not allow this action")
	ErrMergeCommitted    = errors.New("merge already committed")
	ErrLoginBlocked      = errors.New("new session issuance is blocked by merge")
	ErrInvalidSession    = errors.New("session is invalid")
	ErrUnknownSession    = errors.New("session not found")
	ErrNotPending        = errors.New("session is not pending confirmation")
	ErrAccountNotInMerge = errors.New("account is not part of this merge")
)

const (
	MergeDraft     = "draft"
	MergeFrozen    = "frozen"
	MergeCommitted = "committed"
	MergeCancelled = "cancelled"

	SessionActive    = "active"
	SessionPending   = "pending"
	SessionConfirmed = "confirmed"
	SessionRevoked   = "revoked"
)

// Merge 是一张账号合并单。
type Merge struct {
	MergeID     string
	FromAccount string
	ToAccount   string
	State       string
}

// Session 是落在某个账号上的登录会话。
type Session struct {
	SessionID string
	AccountID string
	DeviceID  string
	State     string
	MergeID   string
}

// AccountMergeSession 收敛账号合并期间的会话签发、重绑定与确认撤销。
type AccountMergeSession struct {
	mu sync.Mutex
}

// NewAccountMergeSession 建立一个空的合并会话台账。
func NewAccountMergeSession() *AccountMergeSession {
	return &AccountMergeSession{}
}

// OpenMerge 创建一张草稿合并单。
func (m *AccountMergeSession) OpenMerge(mergeID, fromAccount, toAccount string) (Merge, error) {
	return Merge{}, errNotImplemented
}

// FreezeTarget 冻结合并双方的新会话签发。
func (m *AccountMergeSession) FreezeTarget(mergeID string) error {
	return errNotImplemented
}

// RebindSessions 给出将重绑定到保留账号的会话清单，供提交前核对。
func (m *AccountMergeSession) RebindSessions(mergeID string) ([]Session, error) {
	return nil, errNotImplemented
}

// RequireConfirm 确认一个待确认会话，并统一撤销其余待确认会话。
func (m *AccountMergeSession) RequireConfirm(mergeID, sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// CommitMerge 在一次提交里重绑定会话并让合并生效。
func (m *AccountMergeSession) CommitMerge(mergeID string) (int, error) {
	return 0, errNotImplemented
}

// RejectNewLogin 在冻结期拒绝旧账号登录，保留账号走合并窗口登录。
func (m *AccountMergeSession) RejectNewLogin(mergeID, accountID string) (Session, error) {
	return Session{}, errNotImplemented
}

// ListPending 列出合并单下待确认的会话。
func (m *AccountMergeSession) ListPending(mergeID string) []Session {
	return nil
}

// CancelMerge 取消尚未生效的合并并恢复签发能力。
func (m *AccountMergeSession) CancelMerge(mergeID string) error {
	return errNotImplemented
}

// IssueSession 为一个账号签发新会话，受合并冻结影响。
func (m *AccountMergeSession) IssueSession(accountID, deviceID string) (Session, error) {
	return Session{}, errNotImplemented
}

// SessionState 返回指定会话的当前归属与状态。
func (m *AccountMergeSession) SessionState(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// RevokeSession 撤销一个会话。
func (m *AccountMergeSession) RevokeSession(sessionID string) error {
	return errNotImplemented
}

// MergeState 返回合并单状态。
func (m *AccountMergeSession) MergeState(mergeID string) (string, error) {
	return "", errNotImplemented
}
