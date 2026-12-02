package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInvalidIdentity    = errors.New("invalid identity")
	ErrInvalidScope       = errors.New("invalid revocation scope")
	ErrInvalidGeneration  = errors.New("invalid generation")
	ErrSessionNotFound    = errors.New("session not found")
	ErrTokenUnknown       = errors.New("token is unknown")
	ErrTokenStale         = errors.New("token generation is stale")
	ErrSessionRevoked     = errors.New("session is revoked")
	ErrRevocationNotFound = errors.New("revocation not found")
	ErrIrreversible       = errors.New("revocation cannot be restored")
	ErrInvalidBroadcast   = errors.New("invalid revocation broadcast")
)

const (
	ScopeUser    = "user"
	ScopeDevice  = "device"
	ScopeSession = "session"

	SessionActive  = "active"
	SessionRevoked = "revoked"

	BroadcastKindRevoke  = "revoke"
	BroadcastKindRestore = "restore"
)

// Session is one login session bound to a user and a device.
type Session struct {
	SessionID string
	UserID    string
	DeviceID  string
	State     string
	UserGen   int64
	DeviceGen int64
	Seq       int64
	// RevokedBy is the revocation ID that first transitioned the session to
	// revoked, so the first effective revocation level stays authoritative.
	RevokedBy string
}

// Token is one access token stamped with the generations it was issued under.
type Token struct {
	TokenID   string
	SessionID string
	UserID    string
	DeviceID  string
	UserGen   int64
	DeviceGen int64
}

// Revocation is one registered revocation event.
type Revocation struct {
	RevocationID string
	Scope        string
	ScopeID      string
	Generation   int64
	SessionIDs   []string
	Broadcast    bool
	Acks         []string
	Seq          int64
}

// BroadcastEvent is one revocation event arriving from another node.
type BroadcastEvent struct {
	Scope      string
	ScopeID    string
	Generation int64
	Kind       string
}

// RevokeGenerationBus keeps user, device and session revocation state and the
// generations tokens are validated against. User and device generations are
// independent monotonic counters; session revocation only flips session state.
type RevokeGenerationBus struct {
	mu                 sync.Mutex
	seq                int64
	userGen            map[string]int64
	deviceGen          map[string]int64
	sessions           map[string]*Session
	sessionOrder       []string
	tokens             map[string]Token
	tokenOrder         []string
	sessionRevocations map[string]*Revocation
	revocations        map[string]*Revocation
	revokeOrder        []string
}

// NewRevokeGenerationBus builds an empty revocation generation bus.
func NewRevokeGenerationBus() *RevokeGenerationBus {
	bus := &RevokeGenerationBus{}
	bus.initLocked()
	return bus
}

// initLocked allocates every map so a zero-value bus is usable as well.
func (b *RevokeGenerationBus) initLocked() {
	if b.userGen == nil {
		b.userGen = make(map[string]int64)
	}
	if b.deviceGen == nil {
		b.deviceGen = make(map[string]int64)
	}
	if b.sessions == nil {
		b.sessions = make(map[string]*Session)
	}
	if b.tokens == nil {
		b.tokens = make(map[string]Token)
	}
	if b.sessionRevocations == nil {
		b.sessionRevocations = make(map[string]*Revocation)
	}
	if b.revocations == nil {
		b.revocations = make(map[string]*Revocation)
	}
}

// registerRevocationLocked stores one new revocation record and appends it to
// the registration order. The caller holds b.mu.
func (b *RevokeGenerationBus) registerRevocationLocked(scope, scopeID string, generation int64, sessionIDs []string) *Revocation {
	b.seq++
	revocation := &Revocation{
		RevocationID: fmt.Sprintf("rev-%d", b.seq),
		Scope:        scope,
		ScopeID:      scopeID,
		Generation:   generation,
		SessionIDs:   append([]string(nil), sessionIDs...),
		Seq:          b.seq,
	}
	b.revocations[revocation.RevocationID] = revocation
	b.revokeOrder = append(b.revokeOrder, revocation.RevocationID)
	return revocation
}

// closeSessionsLocked transitions every still-active session matching match to
// revoked and returns the session IDs closed by this call. The caller holds
// b.mu. Already-revoked sessions are never touched again.
func (b *RevokeGenerationBus) closeSessionsLocked(match func(*Session) bool) []string {
	closed := make([]string, 0)
	for _, sessionID := range b.sessionOrder {
		session := b.sessions[sessionID]
		if session.State != SessionActive {
			continue
		}
		if match(session) {
			session.State = SessionRevoked
			closed = append(closed, sessionID)
		}
	}
	return closed
}

// Login creates one active session stamped with the current user and device
// generations. Revoked sessions are never revived; every login mints a new
// session identity.
func (b *RevokeGenerationBus) Login(userID, deviceID string) (Session, error) {
	if userID == "" || deviceID == "" {
		return Session{}, ErrInvalidIdentity
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	sessionNumber := len(b.sessionOrder) + 1
	sessionID := fmt.Sprintf("ses-%d", sessionNumber)
	session := &Session{
		SessionID: sessionID,
		UserID:    userID,
		DeviceID:  deviceID,
		State:     SessionActive,
		UserGen:   b.userGen[userID],
		DeviceGen: b.deviceGen[deviceID],
		Seq:       int64(sessionNumber),
	}
	b.sessions[sessionID] = session
	b.sessionOrder = append(b.sessionOrder, sessionID)
	return *session, nil
}

// IssueToken issues one token stamped with the generations currently in
// effect for the session's user and device. It does not reject revoked
// sessions: a token re-issued at the current generation is still stopped by
// the session-state check in ValidateToken.
func (b *RevokeGenerationBus) IssueToken(sessionID string) (Token, error) {
	if sessionID == "" {
		return Token{}, ErrSessionNotFound
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	session, ok := b.sessions[sessionID]
	if !ok {
		return Token{}, ErrSessionNotFound
	}
	token := Token{
		TokenID:   fmt.Sprintf("tok-%d", len(b.tokenOrder)+1),
		SessionID: session.SessionID,
		UserID:    session.UserID,
		DeviceID:  session.DeviceID,
		UserGen:   b.userGen[session.UserID],
		DeviceGen: b.deviceGen[session.DeviceID],
	}
	b.tokens[token.TokenID] = token
	b.tokenOrder = append(b.tokenOrder, token.TokenID)
	return token, nil
}

// ValidateToken first proves the token is a bus-issued credential, then
// compares both generation stamps against the current counters, and only then
// inspects the session state. A generation that lags behind is always
// ErrTokenStale, even if the session record itself has not been cleaned up.
func (b *RevokeGenerationBus) ValidateToken(token Token) (Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	if _, ok := b.tokens[token.TokenID]; !ok {
		return Session{}, ErrTokenUnknown
	}
	if token.UserGen < b.userGen[token.UserID] {
		return Session{}, ErrTokenStale
	}
	if token.DeviceGen < b.deviceGen[token.DeviceID] {
		return Session{}, ErrTokenStale
	}

	session, ok := b.sessions[token.SessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State == SessionRevoked {
		return Session{}, ErrSessionRevoked
	}
	return *session, nil
}

// GenerationOf returns the current monotonic generation of one user or
// device scope. Unknown scopes and empty scope IDs are rejected.
func (b *RevokeGenerationBus) GenerationOf(scope, scopeID string) (int64, error) {
	if scopeID == "" {
		return 0, ErrInvalidIdentity
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	switch scope {
	case ScopeUser:
		return b.userGen[scopeID], nil
	case ScopeDevice:
		return b.deviceGen[scopeID], nil
	default:
		return 0, ErrInvalidScope
	}
}

// BumpGeneration advances the generation of one user or device scope by one
// and returns the new value. Session scope has no generation counter; session
// revocation is state-only.
func (b *RevokeGenerationBus) BumpGeneration(scope, scopeID string) (int64, error) {
	if scopeID == "" {
		return 0, ErrInvalidIdentity
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	switch scope {
	case ScopeUser:
		b.userGen[scopeID]++
		return b.userGen[scopeID], nil
	case ScopeDevice:
		b.deviceGen[scopeID]++
		return b.deviceGen[scopeID], nil
	default:
		return 0, ErrInvalidScope
	}
}

// RevokeUser advances the user generation and closes every active session of
// the user. The user generation is independent of device generations.
func (b *RevokeGenerationBus) RevokeUser(userID string) (Revocation, error) {
	if userID == "" {
		return Revocation{}, ErrInvalidIdentity
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	b.userGen[userID]++
	generation := b.userGen[userID]
	closed := b.closeSessionsLocked(func(session *Session) bool {
		return session.UserID == userID
	})
	revocation := b.registerRevocationLocked(ScopeUser, userID, generation, closed)
	for _, sessionID := range closed {
		b.sessions[sessionID].RevokedBy = revocation.RevocationID
	}
	return *revocation, nil
}

// RevokeDevice advances the device generation and closes every active
// session bound to the device. Other devices and the user generation are
// untouched.
func (b *RevokeGenerationBus) RevokeDevice(deviceID string) (Revocation, error) {
	if deviceID == "" {
		return Revocation{}, ErrInvalidIdentity
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	b.deviceGen[deviceID]++
	generation := b.deviceGen[deviceID]
	closed := b.closeSessionsLocked(func(session *Session) bool {
		return session.DeviceID == deviceID
	})
	revocation := b.registerRevocationLocked(ScopeDevice, deviceID, generation, closed)
	for _, sessionID := range closed {
		b.sessions[sessionID].RevokedBy = revocation.RevocationID
	}
	return *revocation, nil
}

// RevokeSession closes exactly one session without advancing any generation.
// Repeating the call for the same session returns the original revocation
// record and never registers another one. If the session was already closed by
// a broader user/device revocation, the first effective level's record is
// returned and no new event is registered.
func (b *RevokeGenerationBus) RevokeSession(sessionID string) (Revocation, error) {
	if sessionID == "" {
		return Revocation{}, ErrInvalidIdentity
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	session, ok := b.sessions[sessionID]
	if !ok {
		return Revocation{}, ErrSessionNotFound
	}
	if existing := b.sessionRevocations[sessionID]; existing != nil {
		return *existing, nil
	}
	if session.State == SessionRevoked && session.RevokedBy != "" {
		if owner, ok := b.revocations[session.RevokedBy]; ok {
			return *owner, nil
		}
	}

	session.State = SessionRevoked
	revocation := b.registerRevocationLocked(ScopeSession, sessionID, 0, []string{sessionID})
	session.RevokedBy = revocation.RevocationID
	b.sessionRevocations[sessionID] = revocation
	return *revocation, nil
}

// BroadcastRevocation marks one registered revocation as broadcast. Calling
// it again is idempotent and never creates another revocation record.
func (b *RevokeGenerationBus) BroadcastRevocation(revocationID string) (Revocation, error) {
	if revocationID == "" {
		return Revocation{}, ErrRevocationNotFound
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	revocation, ok := b.revocations[revocationID]
	if !ok {
		return Revocation{}, ErrRevocationNotFound
	}
	revocation.Broadcast = true
	return *revocation, nil
}

// AckRevocation records one device acknowledgement. Acks are only accepted
// after the revocation has been broadcast; repeated acks from the same
// device are counted once.
func (b *RevokeGenerationBus) AckRevocation(revocationID, deviceID string) (Revocation, error) {
	if deviceID == "" {
		return Revocation{}, ErrInvalidIdentity
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	revocation, ok := b.revocations[revocationID]
	if !ok {
		return Revocation{}, ErrRevocationNotFound
	}
	if !revocation.Broadcast {
		return Revocation{}, ErrInvalidBroadcast
	}
	for _, ackedDevice := range revocation.Acks {
		if ackedDevice == deviceID {
			return *revocation, nil
		}
	}
	revocation.Acks = append(revocation.Acks, deviceID)
	return *revocation, nil
}

// ApplyBroadcast converges one externally arriving event by generation.
// Restore events are always rejected with ErrIrreversible and leave both
// generations and session states unchanged. Revoke events at a generation
// not higher than the current one are stale and dropped (false, nil); a
// higher generation advances the local counter to the event generation and
// converges the matching sessions to revoked. Because application is
// strictly max-by-generation, arrival order cannot change the final
// generation.
func (b *RevokeGenerationBus) ApplyBroadcast(event BroadcastEvent) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	if event.Kind == BroadcastKindRestore {
		return false, ErrIrreversible
	}
	if event.Kind != "" && event.Kind != BroadcastKindRevoke {
		return false, ErrInvalidBroadcast
	}
	if event.ScopeID == "" {
		return false, ErrInvalidIdentity
	}

	switch event.Scope {
	case ScopeUser:
		current := b.userGen[event.ScopeID]
		if event.Generation <= current {
			return false, nil
		}
		b.userGen[event.ScopeID] = event.Generation
		b.closeSessionsLocked(func(session *Session) bool {
			return session.UserID == event.ScopeID
		})
		return true, nil
	case ScopeDevice:
		current := b.deviceGen[event.ScopeID]
		if event.Generation <= current {
			return false, nil
		}
		b.deviceGen[event.ScopeID] = event.Generation
		b.closeSessionsLocked(func(session *Session) bool {
			return session.DeviceID == event.ScopeID
		})
		return true, nil
	case ScopeSession:
		session, ok := b.sessions[event.ScopeID]
		if !ok {
			return false, ErrSessionNotFound
		}
		if session.State == SessionRevoked {
			return false, nil
		}
		session.State = SessionRevoked
		return true, nil
	default:
		return false, ErrInvalidScope
	}
}

// ListRevoked returns the registered revocations affecting one user, in
// registration order: user-scoped records for the user, device-scoped
// records for devices the user has sessions on, and session-scoped records
// for the user's sessions.
func (b *RevokeGenerationBus) ListRevoked(userID string) []Revocation {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	userDevices := make(map[string]struct{})
	userSessions := make(map[string]struct{})
	for _, session := range b.sessions {
		if session.UserID == userID {
			userDevices[session.DeviceID] = struct{}{}
			userSessions[session.SessionID] = struct{}{}
		}
	}

	listed := make([]Revocation, 0, len(b.revokeOrder))
	for _, revocationID := range b.revokeOrder {
		revocation := b.revocations[revocationID]
		affectsUser := false
		switch revocation.Scope {
		case ScopeUser:
			affectsUser = revocation.ScopeID == userID
		case ScopeDevice:
			_, affectsUser = userDevices[revocation.ScopeID]
		case ScopeSession:
			_, affectsUser = userSessions[revocation.ScopeID]
		}
		if affectsUser {
			listed = append(listed, *revocation)
		}
	}
	return listed
}

// SessionState returns the current state of one session.
func (b *RevokeGenerationBus) SessionState(sessionID string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	session, ok := b.sessions[sessionID]
	if !ok {
		return "", ErrSessionNotFound
	}
	return session.State, nil
}

// TotalRevocations counts the revocation records registered so far.
func (b *RevokeGenerationBus) TotalRevocations() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.revokeOrder)
}
