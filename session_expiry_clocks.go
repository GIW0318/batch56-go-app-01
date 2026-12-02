package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidConfig     = errors.New("invalid clock config")
	ErrInvalidSession    = errors.New("invalid session id")
	ErrInvalidDuration   = errors.New("invalid duration")
	ErrSessionExists     = errors.New("session already exists")
	ErrSessionNotFound   = errors.New("session not found")
	ErrSessionExpired    = errors.New("session expired")
	ErrSessionState      = errors.New("session state does not allow the operation")
	ErrSessionNotExpired = errors.New("session has not expired")
)

// Session states.
const (
	SessionActive    = "active"
	SessionExpired   = "expired"
	SessionLoggedOut = "logged_out"
)

// Session keeps one login with two clocks.
type Session struct {
	SessionID      string
	AccountID      string
	State          string
	OpenedAt       int64
	AbsoluteAt     int64
	IdleAt         int64
	LastActivityAt int64
	ExpiredAt      int64
	Version        int64
	Refreshes      int
}

// Deadline reports the idle clock, the absolute clock and the earlier of the two.
type Deadline struct {
	SessionID   string
	IdleAt      int64
	AbsoluteAt  int64
	EffectiveAt int64
}

// SweepResult reports which sessions one sweep expired.
type SweepResult struct {
	Expired []string
	Count   int
}

// SessionExpiryClocks governs idle and absolute expiry for every session.
type SessionExpiryClocks struct {
	mu          sync.Mutex
	idleTTL     int64
	absoluteTTL int64
	sessions    map[string]*Session
}

// NewSessionExpiryClocks builds a clock set with one idle span and one absolute span.
func NewSessionExpiryClocks(idleTTL, absoluteTTL int64) (*SessionExpiryClocks, error) {
	if idleTTL <= 0 || absoluteTTL <= 0 || absoluteTTL < idleTTL {
		return nil, ErrInvalidConfig
	}
	return &SessionExpiryClocks{
		idleTTL:     idleTTL,
		absoluteTTL: absoluteTTL,
		sessions:    make(map[string]*Session),
	}, nil
}

// effectiveDeadline returns the earlier of the idle and absolute clocks.
func effectiveDeadline(session *Session) int64 {
	if session.IdleAt < session.AbsoluteAt {
		return session.IdleAt
	}
	return session.AbsoluteAt
}

// expireLocked closes one session at its effective deadline. The caller must
// hold c.mu. ExpiredAt records the due clock instant that was reached.
func expireLocked(session *Session) {
	session.State = SessionExpired
	session.ExpiredAt = effectiveDeadline(session)
	session.Version++
}

// OpenSession creates one session and fixes its absolute deadline at login time.
func (c *SessionExpiryClocks) OpenSession(sessionID, accountID string, at int64) (Session, error) {
	if sessionID == "" || accountID == "" {
		return Session{}, ErrInvalidSession
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.sessions[sessionID]; exists {
		return Session{}, ErrSessionExists
	}

	session := &Session{
		SessionID:      sessionID,
		AccountID:      accountID,
		State:          SessionActive,
		OpenedAt:       at,
		AbsoluteAt:     at + c.absoluteTTL,
		IdleAt:         at + c.idleTTL,
		LastActivityAt: at,
		Version:        1,
	}
	c.sessions[sessionID] = session
	return *session, nil
}

// TouchActivity slides the idle deadline of one session on user activity.
func (c *SessionExpiryClocks) TouchActivity(sessionID string, at int64) (Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State == SessionExpired {
		return *session, ErrSessionExpired
	}
	if session.State == SessionLoggedOut {
		return *session, ErrSessionState
	}
	// A record arriving at or past the effective deadline is closed at once;
	// its idle clock is never recomputed, so a late record cannot renew it.
	if at >= effectiveDeadline(session) {
		expireLocked(session)
		return *session, ErrSessionExpired
	}

	session.LastActivityAt = at
	session.IdleAt = at + c.idleTTL
	if session.IdleAt > session.AbsoluteAt {
		session.IdleAt = session.AbsoluteAt
	}
	session.Version++
	return *session, nil
}

// RefreshToken records a token refresh without sliding the idle deadline.
func (c *SessionExpiryClocks) RefreshToken(sessionID string, at int64) (Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State == SessionExpired {
		return *session, ErrSessionExpired
	}
	if session.State == SessionLoggedOut {
		return *session, ErrSessionState
	}
	if at >= effectiveDeadline(session) {
		expireLocked(session)
		return *session, ErrSessionExpired
	}

	session.Refreshes++
	session.Version++
	return *session, nil
}

// ComputeDeadline returns both clocks and the earlier one.
func (c *SessionExpiryClocks) ComputeDeadline(sessionID string) (Deadline, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return Deadline{}, ErrSessionNotFound
	}
	return Deadline{
		SessionID:   sessionID,
		IdleAt:      session.IdleAt,
		AbsoluteAt:  session.AbsoluteAt,
		EffectiveAt: effectiveDeadline(session),
	}, nil
}

// ExtendIdle extends the idle deadline by one span without crossing the absolute deadline.
func (c *SessionExpiryClocks) ExtendIdle(sessionID string, by int64, at int64) (Session, error) {
	if by <= 0 {
		return Session{}, ErrInvalidDuration
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State == SessionExpired {
		return *session, ErrSessionExpired
	}
	if session.State == SessionLoggedOut {
		return *session, ErrSessionState
	}

	extended := session.IdleAt + by
	if extended > session.AbsoluteAt {
		extended = session.AbsoluteAt
	}
	session.IdleAt = extended
	session.Version++
	return *session, nil
}

// CapAbsolute clamps one requested deadline onto the absolute deadline.
func (c *SessionExpiryClocks) CapAbsolute(sessionID string, requested int64) (int64, error) {
	if requested <= 0 {
		return 0, ErrInvalidDuration
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return 0, ErrSessionNotFound
	}
	if requested > session.AbsoluteAt {
		return session.AbsoluteAt, nil
	}
	return requested, nil
}

// SweepExpired expires every session whose earlier deadline has been reached.
func (c *SessionExpiryClocks) SweepExpired(now int64) (SweepResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	type dueCandidate struct {
		id      string
		version int64
	}
	candidates := make([]dueCandidate, 0)
	for id, session := range c.sessions {
		if session.State != SessionActive {
			continue
		}
		if effectiveDeadline(session) <= now {
			candidates = append(candidates, dueCandidate{id: id, version: session.Version})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].id < candidates[j].id
	})

	result := SweepResult{Expired: make([]string, 0, len(candidates))}
	for _, candidate := range candidates {
		session := c.sessions[candidate.id]
		// Version guard: a renewal committed after the snapshot bumps the
		// version and moves the effective deadline, so the stale sweep loses.
		if session.Version != candidate.version || session.State != SessionActive {
			continue
		}
		if effectiveDeadline(session) > now {
			continue
		}
		expireLocked(session)
		result.Expired = append(result.Expired, candidate.id)
	}
	result.Count = len(result.Expired)
	return result, nil
}

// RestoreExpired refuses to restore one expired session.
func (c *SessionExpiryClocks) RestoreExpired(sessionID string) (Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State != SessionExpired {
		return *session, ErrSessionNotExpired
	}
	return *session, ErrSessionExpired
}

// ListExpiring returns active sessions whose earlier deadline falls inside the window.
func (c *SessionExpiryClocks) ListExpiring(now int64, within int64) []Session {
	c.mu.Lock()
	defer c.mu.Unlock()

	listing := make([]Session, 0)
	for _, session := range c.sessions {
		if session.State != SessionActive {
			continue
		}
		deadline := effectiveDeadline(session)
		if deadline >= now && deadline <= now+within {
			listing = append(listing, *session)
		}
	}
	sort.Slice(listing, func(i, j int) bool {
		return listing[i].SessionID < listing[j].SessionID
	})
	return listing
}

// GetSession returns one session copy.
func (c *SessionExpiryClocks) GetSession(sessionID string) (Session, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return Session{}, false
	}
	return *session, true
}

// Logout ends one live session.
func (c *SessionExpiryClocks) Logout(sessionID string, at int64) (Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	session, ok := c.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State == SessionExpired {
		return *session, ErrSessionExpired
	}
	if session.State == SessionLoggedOut {
		return *session, ErrSessionState
	}

	session.State = SessionLoggedOut
	session.Version++
	return *session, nil
}
