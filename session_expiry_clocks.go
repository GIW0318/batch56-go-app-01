package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewSessionExpiryClocks builds a clock set with one idle span and one absolute span.
func NewSessionExpiryClocks(idleTTL, absoluteTTL int64) (*SessionExpiryClocks, error) {
	return &SessionExpiryClocks{}, errNotImplemented
}

// OpenSession creates one session and fixes its absolute deadline at login time.
func (c *SessionExpiryClocks) OpenSession(sessionID, accountID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// TouchActivity slides the idle deadline of one session on user activity.
func (c *SessionExpiryClocks) TouchActivity(sessionID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// RefreshToken records a token refresh without sliding the idle deadline.
func (c *SessionExpiryClocks) RefreshToken(sessionID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// ComputeDeadline returns both clocks and the earlier one.
func (c *SessionExpiryClocks) ComputeDeadline(sessionID string) (Deadline, error) {
	return Deadline{}, errNotImplemented
}

// ExtendIdle extends the idle deadline by one span without crossing the absolute deadline.
func (c *SessionExpiryClocks) ExtendIdle(sessionID string, by int64, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// CapAbsolute clamps one requested deadline onto the absolute deadline.
func (c *SessionExpiryClocks) CapAbsolute(sessionID string, requested int64) (int64, error) {
	return 0, errNotImplemented
}

// SweepExpired expires every session whose earlier deadline has been reached.
func (c *SessionExpiryClocks) SweepExpired(now int64) (SweepResult, error) {
	return SweepResult{}, errNotImplemented
}

// RestoreExpired refuses to restore one expired session.
func (c *SessionExpiryClocks) RestoreExpired(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// ListExpiring returns sessions whose earlier deadline falls inside the window.
func (c *SessionExpiryClocks) ListExpiring(now int64, within int64) []Session {
	return nil
}

// GetSession returns one session copy.
func (c *SessionExpiryClocks) GetSession(sessionID string) (Session, bool) {
	return Session{}, false
}

// Logout ends one live session.
func (c *SessionExpiryClocks) Logout(sessionID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}
