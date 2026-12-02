package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidFamily   = errors.New("invalid token family")
	ErrInvalidToken    = errors.New("invalid refresh token")
	ErrInvalidRequest  = errors.New("invalid request id")
	ErrTokenExists     = errors.New("refresh token already registered")
	ErrTokenUnknown    = errors.New("refresh token not registered")
	ErrTokenRevoked    = errors.New("refresh token revoked")
	ErrTokenReplay     = errors.New("refresh token replayed outside grace")
	ErrNoInflight      = errors.New("no refresh in flight")
	ErrNotExecutor     = errors.New("request is not the rotation executor")
	ErrRotationMissing = errors.New("rotation has no new token")
	ErrRotationDone    = errors.New("rotation already produced another token")
	ErrNotRotated      = errors.New("refresh token has not rotated")
	ErrNotPublished    = errors.New("rotation not published")
	ErrGraceExpired    = errors.New("refresh grace window expired")
	ErrInvalidNewToken = errors.New("invalid new refresh token")
)

const (
	TokenValid   = "valid"
	TokenRotated = "rotated"
	TokenRevoked = "revoked"
)

// TokenRecord is the state of one refresh token inside a token family.
type TokenRecord struct {
	Token      string
	FamilyID   string
	State      string
	RotationID string
	RotatedAt  time.Time
	RevokedAt  time.Time
}

// RefreshTicket is the single-flight ticket returned to one refresh request.
type RefreshTicket struct {
	Token      string
	RequestID  string
	RotationID string
	Executor   bool
	Published  bool
}

// Rotation is one refresh rotation shared by all requests in a single flight.
type Rotation struct {
	RotationID  string
	Token       string
	NewToken    string
	RequestID   string
	Published   bool
	PublishedAt time.Time
	GraceUntil  time.Time
}

// ReplayVerdict reports whether a token was used after its grace window.
type ReplayVerdict struct {
	Token         string
	FamilyID      string
	Replay        bool
	FamilyRevoked bool
}

// RefreshSingleFlight owns token families and single-flight refresh rotations.
type RefreshSingleFlight struct {
	mu    sync.Mutex
	grace time.Duration
}

// NewRefreshSingleFlight builds a refresh coordinator with one grace window.
func NewRefreshSingleFlight(grace time.Duration) *RefreshSingleFlight {
	return &RefreshSingleFlight{grace: grace}
}

// RegisterToken adds one valid refresh token to a family.
func (f *RefreshSingleFlight) RegisterToken(familyID, token string, at time.Time) (TokenRecord, error) {
	return TokenRecord{}, errNotImplemented
}

// TokenState returns one refresh token record.
func (f *RefreshSingleFlight) TokenState(token string) (TokenRecord, bool) {
	return TokenRecord{}, false
}

// FamilyTokens lists the tokens of one family in registration order.
func (f *RefreshSingleFlight) FamilyTokens(familyID string) []TokenRecord {
	return nil
}

// BeginRefresh starts or joins the single flight of one refresh token.
func (f *RefreshSingleFlight) BeginRefresh(token, requestID string, at time.Time) (RefreshTicket, error) {
	return RefreshTicket{}, errNotImplemented
}

// JoinInflight joins the in-flight rotation of one refresh token.
func (f *RefreshSingleFlight) JoinInflight(token, requestID string) (RefreshTicket, error) {
	return RefreshTicket{}, errNotImplemented
}

// RotateToken has the executor produce the new token of a rotation.
func (f *RefreshSingleFlight) RotateToken(token, requestID, newToken string, at time.Time) (Rotation, error) {
	return Rotation{}, errNotImplemented
}

// CompleteRefresh publishes a rotation and invalidates the old token atomically.
func (f *RefreshSingleFlight) CompleteRefresh(token, requestID string, at time.Time) (Rotation, error) {
	return Rotation{}, errNotImplemented
}

// ReturnRotated returns the published rotation inside the grace window.
func (f *RefreshSingleFlight) ReturnRotated(token, requestID string, at time.Time) (Rotation, error) {
	return Rotation{}, errNotImplemented
}

// AllowGrace reports whether one token is still inside its grace window.
func (f *RefreshSingleFlight) AllowGrace(token string, at time.Time) bool {
	return false
}

// DetectReplay reports and revokes a token family on an outside-grace replay.
func (f *RefreshSingleFlight) DetectReplay(token string, at time.Time) (ReplayVerdict, error) {
	return ReplayVerdict{}, errNotImplemented
}

// RevokeFamily revokes every token of one family and returns the count.
func (f *RefreshSingleFlight) RevokeFamily(familyID string) (int, error) {
	return 0, errNotImplemented
}

// RotationAt returns the rotation record of one rotated token.
func (f *RefreshSingleFlight) RotationAt(token string) (Rotation, bool) {
	return Rotation{}, false
}

// RotationByRequest returns the rotation any joined request identifier saw.
func (f *RefreshSingleFlight) RotationByRequest(requestID string) (Rotation, bool) {
	return Rotation{}, false
}
