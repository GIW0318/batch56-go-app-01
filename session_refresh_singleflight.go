package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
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
	mu sync.Mutex

	grace     time.Duration
	nextID    uint64
	tokens    map[string]*TokenRecord
	families  map[string][]string
	rotations map[string]*rotationState
	requests  map[string]*rotationState
	published []Rotation
}

type rotationState struct {
	rotation Rotation
	executor string
	requests map[string]bool
	inflight bool
}

// NewRefreshSingleFlight builds a refresh coordinator with one grace window.
func NewRefreshSingleFlight(grace time.Duration) *RefreshSingleFlight {
	return &RefreshSingleFlight{
		grace:     grace,
		tokens:    make(map[string]*TokenRecord),
		families:  make(map[string][]string),
		rotations: make(map[string]*rotationState),
		requests:  make(map[string]*rotationState),
	}
}

// RegisterToken adds one valid refresh token to a family.
func (f *RefreshSingleFlight) RegisterToken(familyID, token string, at time.Time) (TokenRecord, error) {
	if familyID == "" {
		return TokenRecord{}, ErrInvalidFamily
	}
	if token == "" {
		return TokenRecord{}, ErrInvalidToken
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if _, exists := f.tokens[token]; exists {
		return TokenRecord{}, ErrTokenExists
	}

	record := &TokenRecord{
		Token:    token,
		FamilyID: familyID,
		State:    TokenValid,
	}
	f.tokens[token] = record
	f.families[familyID] = append(f.families[familyID], token)
	return *record, nil
}

// TokenState returns one refresh token record.
func (f *RefreshSingleFlight) TokenState(token string) (TokenRecord, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok {
		return TokenRecord{}, false
	}
	return *record, true
}

// FamilyTokens lists the tokens of one family in registration order.
func (f *RefreshSingleFlight) FamilyTokens(familyID string) []TokenRecord {
	f.mu.Lock()
	defer f.mu.Unlock()

	tokenNames := f.families[familyID]
	if len(tokenNames) == 0 {
		return nil
	}
	records := make([]TokenRecord, 0, len(tokenNames))
	for _, token := range tokenNames {
		if record, ok := f.tokens[token]; ok {
			records = append(records, *record)
		}
	}
	return records
}

// BeginRefresh starts or joins the single flight of one refresh token.
func (f *RefreshSingleFlight) BeginRefresh(token, requestID string, at time.Time) (RefreshTicket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok {
		return RefreshTicket{}, ErrTokenUnknown
	}
	if record.State == TokenRevoked {
		return RefreshTicket{}, ErrTokenRevoked
	}
	if requestID == "" {
		return RefreshTicket{}, ErrInvalidRequest
	}

	if state, ok := f.rotations[token]; ok {
		if state.inflight {
			f.joinLocked(state, requestID)
			return f.ticketLocked(state, token, requestID, false), nil
		}
		if state.rotation.Published {
			if at.After(state.rotation.GraceUntil) {
				f.revokeFamilyLocked(record.FamilyID, at)
				return RefreshTicket{}, ErrTokenReplay
			}
			f.joinLocked(state, requestID)
			return f.ticketLocked(state, token, requestID, false), nil
		}
	}

	if record.State != TokenValid {
		return RefreshTicket{}, ErrNotRotated
	}

	f.nextID++
	state := &rotationState{
		rotation: Rotation{
			RotationID: fmt.Sprintf("rotation-%d", f.nextID),
			Token:      token,
			RequestID:  requestID,
		},
		executor: requestID,
		requests: map[string]bool{requestID: true},
		inflight: true,
	}
	f.rotations[token] = state
	f.requests[requestID] = state
	return f.ticketLocked(state, token, requestID, true), nil
}

// JoinInflight joins the in-flight rotation of one refresh token.
func (f *RefreshSingleFlight) JoinInflight(token, requestID string) (RefreshTicket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok {
		return RefreshTicket{}, ErrTokenUnknown
	}
	if record.State == TokenRevoked {
		return RefreshTicket{}, ErrTokenRevoked
	}
	if requestID == "" {
		return RefreshTicket{}, ErrInvalidRequest
	}

	state, ok := f.rotations[token]
	if !ok || !state.inflight {
		return RefreshTicket{}, ErrNoInflight
	}
	f.joinLocked(state, requestID)
	return f.ticketLocked(state, token, requestID, false), nil
}

// RotateToken has the executor produce the new token of a rotation.
func (f *RefreshSingleFlight) RotateToken(token, requestID, newToken string, at time.Time) (Rotation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok {
		return Rotation{}, ErrTokenUnknown
	}
	if record.State == TokenRevoked {
		return Rotation{}, ErrTokenRevoked
	}
	if requestID == "" {
		return Rotation{}, ErrInvalidRequest
	}

	state, ok := f.rotations[token]
	if !ok {
		return Rotation{}, ErrNoInflight
	}
	if requestID != state.executor {
		return Rotation{}, ErrNotExecutor
	}

	if state.rotation.NewToken != "" {
		if newToken == state.rotation.NewToken {
			return state.rotation, nil
		}
		return Rotation{}, ErrRotationDone
	}
	if !state.inflight {
		return Rotation{}, ErrRotationDone
	}
	if newToken == "" || newToken == token {
		return Rotation{}, ErrInvalidNewToken
	}
	if _, exists := f.tokens[newToken]; exists {
		return Rotation{}, ErrTokenExists
	}

	state.rotation.NewToken = newToken
	return state.rotation, nil
}

// CompleteRefresh publishes a rotation and invalidates the old token atomically.
func (f *RefreshSingleFlight) CompleteRefresh(token, requestID string, at time.Time) (Rotation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok {
		return Rotation{}, ErrTokenUnknown
	}
	if record.State == TokenRevoked {
		return Rotation{}, ErrTokenRevoked
	}
	if requestID == "" {
		return Rotation{}, ErrInvalidRequest
	}

	state, ok := f.rotations[token]
	if !ok || (state.inflight == false && !state.rotation.Published) {
		return Rotation{}, ErrNoInflight
	}
	if requestID != state.executor {
		return Rotation{}, ErrNotExecutor
	}
	if state.rotation.Published {
		return state.rotation, nil
	}
	if state.rotation.NewToken == "" {
		return Rotation{}, ErrRotationMissing
	}
	if _, exists := f.tokens[state.rotation.NewToken]; exists {
		return Rotation{}, ErrTokenExists
	}

	newRecord := &TokenRecord{
		Token:    state.rotation.NewToken,
		FamilyID: record.FamilyID,
		State:    TokenValid,
	}
	f.tokens[newRecord.Token] = newRecord
	f.families[record.FamilyID] = append(f.families[record.FamilyID], newRecord.Token)

	record.State = TokenRotated
	record.RotationID = state.rotation.RotationID
	record.RotatedAt = at

	state.inflight = false
	state.rotation.Published = true
	state.rotation.PublishedAt = at
	state.rotation.GraceUntil = at.Add(f.grace)
	f.published = append(f.published, state.rotation)
	return state.rotation, nil
}

// ReturnRotated returns the published rotation inside the grace window.
func (f *RefreshSingleFlight) ReturnRotated(token, requestID string, at time.Time) (Rotation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok {
		return Rotation{}, ErrTokenUnknown
	}
	if record.State == TokenRevoked {
		return Rotation{}, ErrTokenRevoked
	}
	if requestID == "" {
		return Rotation{}, ErrInvalidRequest
	}

	state, ok := f.rotations[token]
	if !ok || !state.rotation.Published {
		return Rotation{}, ErrNotRotated
	}
	if at.After(state.rotation.GraceUntil) {
		return Rotation{}, ErrGraceExpired
	}
	return state.rotation, nil
}

// AllowGrace reports whether one token is still inside its grace window.
func (f *RefreshSingleFlight) AllowGrace(token string, at time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok || record.State == TokenRevoked {
		return false
	}
	state, ok := f.rotations[token]
	if !ok || !state.rotation.Published {
		return false
	}
	return !at.Before(state.rotation.PublishedAt) &&
		!at.After(state.rotation.GraceUntil)
}

// DetectReplay reports and revokes a token family on an outside-grace replay.
func (f *RefreshSingleFlight) DetectReplay(token string, at time.Time) (ReplayVerdict, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.tokens[token]
	if !ok {
		return ReplayVerdict{}, ErrTokenUnknown
	}

	verdict := ReplayVerdict{Token: token, FamilyID: record.FamilyID}
	state, ok := f.rotations[token]
	if !ok || !state.rotation.Published {
		return verdict, nil
	}
	if at.After(state.rotation.GraceUntil) {
		f.revokeFamilyLocked(record.FamilyID, at)
		verdict.Replay = true
		verdict.FamilyRevoked = true
	}
	return verdict, nil
}

// RevokeFamily revokes every token of one family and returns the count.
func (f *RefreshSingleFlight) RevokeFamily(familyID string) (int, error) {
	if familyID == "" {
		return 0, ErrInvalidFamily
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	return f.revokeFamilyLocked(familyID, time.Now()), nil
}

// RotationAt returns the rotation record of one rotated token.
func (f *RefreshSingleFlight) RotationAt(token string) (Rotation, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	state, ok := f.rotations[token]
	if !ok || !state.rotation.Published {
		return Rotation{}, false
	}
	return state.rotation, true
}

// RotationByRequest returns the rotation any joined request identifier saw.
func (f *RefreshSingleFlight) RotationByRequest(requestID string) (Rotation, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	state, ok := f.requests[requestID]
	if !ok || !state.rotation.Published {
		return Rotation{}, false
	}
	return state.rotation, true
}

func (f *RefreshSingleFlight) joinLocked(state *rotationState, requestID string) {
	state.requests[requestID] = true
	f.requests[requestID] = state
}

func (f *RefreshSingleFlight) ticketLocked(state *rotationState, token, requestID string, executor bool) RefreshTicket {
	return RefreshTicket{
		Token:      token,
		RequestID:  requestID,
		RotationID: state.rotation.RotationID,
		Executor:   executor,
		Published:  state.rotation.Published,
	}
}

func (f *RefreshSingleFlight) revokeFamilyLocked(familyID string, at time.Time) int {
	count := 0
	for _, token := range f.families[familyID] {
		record, ok := f.tokens[token]
		if !ok || record.State == TokenRevoked {
			continue
		}
		record.State = TokenRevoked
		record.RevokedAt = at
		count++
	}
	return count
}
