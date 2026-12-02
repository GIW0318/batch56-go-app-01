package task

import (
	"errors"
	"sort"
	"strconv"
	"sync"
)

var (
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
// 所有状态变更都在 mu 这一把锁内完成，提交不存在中间可见态。
type AccountMergeSession struct {
	mu         sync.Mutex
	merges     map[string]*Merge
	sessions   map[string]*Session
	seq        int64
	sessionSeq map[string]int64
}

// NewAccountMergeSession 建立一个空的合并会话台账。
func NewAccountMergeSession() *AccountMergeSession {
	return &AccountMergeSession{
		merges:     make(map[string]*Merge),
		sessions:   make(map[string]*Session),
		sessionSeq: make(map[string]int64),
	}
}

// OpenMerge 创建一张草稿合并单。
func (m *AccountMergeSession) OpenMerge(mergeID, fromAccount, toAccount string) (Merge, error) {
	if mergeID == "" || fromAccount == "" || toAccount == "" {
		return Merge{}, ErrInvalidMerge
	}
	if fromAccount == toAccount {
		return Merge{}, ErrSameAccount
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.merges[mergeID]; ok {
		return Merge{}, ErrMergeExists
	}
	for _, existing := range m.merges {
		if existing.State != MergeDraft && existing.State != MergeFrozen {
			continue
		}
		if existing.FromAccount == fromAccount || existing.ToAccount == fromAccount ||
			existing.FromAccount == toAccount || existing.ToAccount == toAccount {
			return Merge{}, ErrAccountBusy
		}
	}
	merge := &Merge{
		MergeID:     mergeID,
		FromAccount: fromAccount,
		ToAccount:   toAccount,
		State:       MergeDraft,
	}
	m.merges[mergeID] = merge
	return *merge, nil
}

// FreezeTarget 冻结合并双方的新会话签发。
func (m *AccountMergeSession) FreezeTarget(mergeID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	merge, ok := m.merges[mergeID]
	if !ok {
		return ErrUnknownMerge
	}
	switch merge.State {
	case MergeDraft:
		merge.State = MergeFrozen
		return nil
	case MergeCommitted:
		return ErrMergeCommitted
	default:
		return ErrInvalidState
	}
}

// RebindSessions 给出将重绑定到保留账号的会话清单，供提交前核对。
// 只读预览，不改变任何会话的归属与状态，清单按会话标识稳定排序。
func (m *AccountMergeSession) RebindSessions(mergeID string) ([]Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	merge, ok := m.merges[mergeID]
	if !ok {
		return nil, ErrUnknownMerge
	}
	if merge.State != MergeFrozen {
		return nil, ErrInvalidState
	}
	plan := make([]Session, 0)
	for _, session := range m.sessions {
		if session.AccountID == merge.FromAccount && session.State == SessionActive {
			plan = append(plan, Session{
				SessionID: session.SessionID,
				AccountID: merge.ToAccount,
				DeviceID:  session.DeviceID,
				State:     SessionPending,
				MergeID:   merge.MergeID,
			})
		}
	}
	sort.Slice(plan, func(i, j int) bool { return plan[i].SessionID < plan[j].SessionID })
	return plan, nil
}

// RequireConfirm 确认一个待确认会话，并统一撤销其余待确认会话。
// 确认与统一撤销在同一把锁内串行完成，并发确认只会产生一条已确认会话。
func (m *AccountMergeSession) RequireConfirm(mergeID, sessionID string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.merges[mergeID]; !ok {
		return Session{}, ErrUnknownMerge
	}
	session, ok := m.sessions[sessionID]
	if !ok {
		return Session{}, ErrUnknownSession
	}
	if session.MergeID != mergeID || session.State != SessionPending {
		return Session{}, ErrNotPending
	}
	session.State = SessionConfirmed
	for _, other := range m.sessions {
		if other.MergeID == mergeID && other.SessionID != sessionID && other.State == SessionPending {
			other.State = SessionRevoked
		}
	}
	return *session, nil
}

// CommitMerge 在一次提交里重绑定会话并让合并生效。
// 重绑定、置待确认与合并生效在 mu 的同一临界区内完成。
func (m *AccountMergeSession) CommitMerge(mergeID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	merge, ok := m.merges[mergeID]
	if !ok {
		return 0, ErrUnknownMerge
	}
	switch merge.State {
	case MergeCommitted:
		return 0, ErrMergeCommitted
	case MergeFrozen:
	default:
		return 0, ErrInvalidState
	}
	// 同一台设备同时持有双方账号会话时，只保留序号最大（最后签发）的一条，
	// 另一条按冲突撤销，避免出现双主或同一设备两条待确认。
	type deviceCandidate struct {
		session *Session
		rebound bool
	}
	devices := make(map[string][]deviceCandidate)
	for _, session := range m.sessions {
		if session.State != SessionActive {
			continue
		}
		switch session.AccountID {
		case merge.FromAccount:
			devices[session.DeviceID] = append(devices[session.DeviceID], deviceCandidate{session, true})
		case merge.ToAccount:
			devices[session.DeviceID] = append(devices[session.DeviceID], deviceCandidate{session, false})
		}
	}
	rebound := 0
	for _, candidates := range devices {
		hasRebound := false
		hasTargetOwn := false
		for _, candidate := range candidates {
			if candidate.rebound {
				hasRebound = true
			} else {
				hasTargetOwn = true
			}
		}
		conflict := hasRebound && hasTargetOwn
		winner := -1
		if conflict {
			var winnerSeq int64
			for index, candidate := range candidates {
				if winner == -1 || m.sessionSeq[candidate.session.SessionID] > winnerSeq {
					winner = index
					winnerSeq = m.sessionSeq[candidate.session.SessionID]
				}
			}
		}
		for index, candidate := range candidates {
			if conflict && index != winner {
				candidate.session.State = SessionRevoked
				continue
			}
			if candidate.rebound {
				candidate.session.AccountID = merge.ToAccount
				candidate.session.State = SessionPending
				candidate.session.MergeID = merge.MergeID
				rebound++
			}
		}
	}
	merge.State = MergeCommitted
	return rebound, nil
}

// RejectNewLogin 在冻结期拒绝旧账号登录，保留账号走合并窗口登录。
func (m *AccountMergeSession) RejectNewLogin(mergeID, accountID string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	merge, ok := m.merges[mergeID]
	if !ok {
		return Session{}, ErrUnknownMerge
	}
	if merge.State != MergeFrozen {
		return Session{}, ErrInvalidState
	}
	if accountID != merge.FromAccount && accountID != merge.ToAccount {
		return Session{}, ErrAccountNotInMerge
	}
	if accountID == merge.FromAccount {
		return Session{}, ErrLoginBlocked
	}
	for _, session := range m.sessions {
		if session.MergeID == mergeID && session.AccountID == merge.ToAccount && session.State == SessionActive {
			return *session, nil
		}
	}
	return m.issueLocked(merge.ToAccount, "", mergeID), nil
}

// ListPending 列出合并单下待确认的会话。
func (m *AccountMergeSession) ListPending(mergeID string) []Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := make([]Session, 0)
	for _, session := range m.sessions {
		if session.MergeID == mergeID && session.State == SessionPending {
			pending = append(pending, *session)
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].SessionID < pending[j].SessionID })
	return pending
}

// CancelMerge 取消尚未生效的合并并恢复签发能力。
// 已撤销的会话保持撤销，归属不做任何回写。
func (m *AccountMergeSession) CancelMerge(mergeID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	merge, ok := m.merges[mergeID]
	if !ok {
		return ErrUnknownMerge
	}
	switch merge.State {
	case MergeCommitted:
		return ErrMergeCommitted
	case MergeFrozen:
		merge.State = MergeCancelled
		return nil
	default:
		return ErrInvalidState
	}
}

// IssueSession 为一个账号签发新会话，受合并冻结影响。
func (m *AccountMergeSession) IssueSession(accountID, deviceID string) (Session, error) {
	if accountID == "" {
		return Session{}, ErrInvalidSession
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, merge := range m.merges {
		involved := merge.FromAccount == accountID || merge.ToAccount == accountID
		if !involved {
			continue
		}
		switch merge.State {
		case MergeFrozen:
			return Session{}, ErrLoginBlocked
		case MergeCommitted:
			if merge.FromAccount == accountID {
				return Session{}, ErrLoginBlocked
			}
		}
	}
	return m.issueLocked(accountID, deviceID, ""), nil
}

// SessionState 返回指定会话的当前归属与状态。
func (m *AccountMergeSession) SessionState(sessionID string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[sessionID]
	if !ok {
		return Session{}, ErrUnknownSession
	}
	return *session, nil
}

// RevokeSession 撤销一个会话。撤销是终态，不因取消或回滚恢复。
func (m *AccountMergeSession) RevokeSession(sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[sessionID]
	if !ok {
		return ErrUnknownSession
	}
	if session.State == SessionRevoked {
		return ErrInvalidSession
	}
	session.State = SessionRevoked
	return nil
}

// MergeState 返回合并单状态。
func (m *AccountMergeSession) MergeState(mergeID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	merge, ok := m.merges[mergeID]
	if !ok {
		return "", ErrUnknownMerge
	}
	return merge.State, nil
}

// issueLocked 在持有锁的前提下签发一条会话，调用方需已完成签发校验。
func (m *AccountMergeSession) issueLocked(accountID, deviceID, mergeID string) Session {
	m.seq++
	session := &Session{
		SessionID: "sess-" + strconv.FormatInt(m.seq, 10),
		AccountID: accountID,
		DeviceID:  deviceID,
		State:     SessionActive,
		MergeID:   mergeID,
	}
	m.sessions[session.SessionID] = session
	m.sessionSeq[session.SessionID] = m.seq
	return *session
}
