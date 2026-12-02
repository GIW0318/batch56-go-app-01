package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
// generations tokens are validated against.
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
	return &RevokeGenerationBus{}
}

// Login creates one active session stamped with the current generations.
func (b *RevokeGenerationBus) Login(userID, deviceID string) (Session, error) {
	return Session{}, errNotImplemented
}

// IssueToken issues a token for one session under the current generations.
func (b *RevokeGenerationBus) IssueToken(sessionID string) (Token, error) {
	return Token{}, errNotImplemented
}

// ValidateToken checks the token generations and the session state.
func (b *RevokeGenerationBus) ValidateToken(token Token) (Session, error) {
	return Session{}, errNotImplemented
}

// GenerationOf returns the current generation of one scope.
func (b *RevokeGenerationBus) GenerationOf(scope, scopeID string) (int64, error) {
	return 0, errNotImplemented
}

// BumpGeneration advances the generation of one user or device scope.
func (b *RevokeGenerationBus) BumpGeneration(scope, scopeID string) (int64, error) {
	return 0, errNotImplemented
}

// RevokeUser revokes every session of one user and advances the user
// generation.
func (b *RevokeGenerationBus) RevokeUser(userID string) (Revocation, error) {
	return Revocation{}, errNotImplemented
}

// RevokeDevice revokes every session of one device and advances the device
// generation.
func (b *RevokeGenerationBus) RevokeDevice(deviceID string) (Revocation, error) {
	return Revocation{}, errNotImplemented
}

// RevokeSession revokes one session without advancing a broader generation.
func (b *RevokeGenerationBus) RevokeSession(sessionID string) (Revocation, error) {
	return Revocation{}, errNotImplemented
}

// BroadcastRevocation marks one revocation as broadcast.
func (b *RevokeGenerationBus) BroadcastRevocation(revocationID string) (Revocation, error) {
	return Revocation{}, errNotImplemented
}

// AckRevocation records one device acknowledgement of a broadcast revocation.
func (b *RevokeGenerationBus) AckRevocation(revocationID, deviceID string) (Revocation, error) {
	return Revocation{}, errNotImplemented
}

// ApplyBroadcast applies one external revocation event by generation.
func (b *RevokeGenerationBus) ApplyBroadcast(event BroadcastEvent) (bool, error) {
	return false, errNotImplemented
}

// ListRevoked lists the revocations affecting one user.
func (b *RevokeGenerationBus) ListRevoked(userID string) []Revocation {
	return nil
}

// SessionState returns the state of one session.
func (b *RevokeGenerationBus) SessionState(sessionID string) (string, error) {
	return "", errNotImplemented
}

// TotalRevocations counts the registered revocations.
func (b *RevokeGenerationBus) TotalRevocations() int {
	return 0
}
