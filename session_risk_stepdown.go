package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrInvalidAccount      = errors.New("invalid account id")
	ErrInvalidLogin        = errors.New("invalid login id")
	ErrInvalidHour         = errors.New("invalid login hour")
	ErrLoginExists         = errors.New("login already scored")
	ErrLoginNotFound       = errors.New("login snapshot not found")
	ErrSessionExists       = errors.New("session already exists")
	ErrSessionNotFound     = errors.New("session not found")
	ErrSessionState        = errors.New("session state does not allow the operation")
	ErrChallengeExists     = errors.New("session already has an open challenge")
	ErrChallengeNotFound   = errors.New("challenge not found")
	ErrChallengeState      = errors.New("challenge state does not allow the operation")
	ErrChallengeNotExpired = errors.New("challenge is still within its validity")
)

// Session states.
const (
	SessionRestricted = "restricted"
	SessionNormal     = "normal"
	SessionClosed     = "closed"
)

// Challenge states.
const (
	ChallengePending = "pending"
	ChallengePassed  = "passed"
	ChallengeFailed  = "failed"
	ChallengeExpired = "expired"
)

// Risk scoring item codes.
const (
	RiskItemNewPlace  = "new_place"
	RiskItemNewDevice = "new_device"
	RiskItemOddHour   = "odd_hour"
)

// Risk point values per item.
const (
	PointsNewPlace  = 40
	PointsNewDevice = 30
	PointsOddHour   = 20
)

// RiskItem is one scored risk contribution.
type RiskItem struct {
	Code   string
	Points int
}

// RiskSnapshot is the immutable risk record taken at login time.
type RiskSnapshot struct {
	LoginID   string
	AccountID string
	DeviceID  string
	Place     string
	At        int64
	Items     []RiskItem
	Total     int
}

// Session is one login session whose privilege follows its login snapshot.
type Session struct {
	SessionID   string
	AccountID   string
	LoginID     string
	State       string
	RiskTotal   int
	ChallengeID string
}

// Challenge is one second-factor challenge bound to a restricted session.
type Challenge struct {
	ChallengeID string
	SessionID   string
	State       string
	Attempts    int
	MaxAttempts int
	ExpiresAt   int64
}

// RiskStepdown owns login snapshots, sessions and their challenges.
type RiskStepdown struct {
	mu           sync.Mutex
	threshold    int
	maxAttempts  int
	challengeTTL int64
	challengeSeq int
	snapshots    map[string]RiskSnapshot
	sessions     map[string]*Session
	sessionOrder []string
	challenges   map[string]*Challenge
}

// NewRiskStepdown builds an empty step-down guard.
func NewRiskStepdown(threshold, maxAttempts int, challengeTTL int64) *RiskStepdown {
	return &RiskStepdown{
		threshold:    threshold,
		maxAttempts:  maxAttempts,
		challengeTTL: challengeTTL,
		snapshots:    make(map[string]RiskSnapshot),
		sessions:     make(map[string]*Session),
		challenges:   make(map[string]*Challenge),
	}
}

func cloneItems(items []RiskItem) []RiskItem {
	if items == nil {
		return nil
	}
	clone := make([]RiskItem, len(items))
	copy(clone, items)
	return clone
}

func cloneSnapshot(snapshot RiskSnapshot) RiskSnapshot {
	snapshot.Items = cloneItems(snapshot.Items)
	return snapshot
}

// ScoreLogin scores one login and freezes the result as a snapshot.
func (r *RiskStepdown) ScoreLogin(accountID, loginID, deviceID, place string, hour int, newDevice, newPlace bool) (RiskSnapshot, error) {
	if strings.TrimSpace(accountID) == "" {
		return RiskSnapshot{}, ErrInvalidAccount
	}
	if strings.TrimSpace(loginID) == "" {
		return RiskSnapshot{}, ErrInvalidLogin
	}
	if hour < 0 || hour > 23 {
		return RiskSnapshot{}, ErrInvalidHour
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.snapshots[loginID]; exists {
		return RiskSnapshot{}, ErrLoginExists
	}

	items := make([]RiskItem, 0, 3)
	total := 0
	if newPlace {
		items = append(items, RiskItem{Code: RiskItemNewPlace, Points: PointsNewPlace})
		total += PointsNewPlace
	}
	if newDevice {
		items = append(items, RiskItem{Code: RiskItemNewDevice, Points: PointsNewDevice})
		total += PointsNewDevice
	}
	if hour < 7 || hour > 23 {
		items = append(items, RiskItem{Code: RiskItemOddHour, Points: PointsOddHour})
		total += PointsOddHour
	}

	snapshot := RiskSnapshot{
		LoginID:   loginID,
		AccountID: accountID,
		DeviceID:  deviceID,
		Place:     place,
		Items:     items,
		Total:     total,
	}
	r.snapshots[loginID] = snapshot
	return cloneSnapshot(snapshot), nil
}

// SnapshotRisk returns the frozen risk snapshot of one login.
func (r *RiskStepdown) SnapshotRisk(loginID string) (RiskSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, ok := r.snapshots[loginID]
	if !ok {
		return RiskSnapshot{}, ErrLoginNotFound
	}
	return cloneSnapshot(snapshot), nil
}

// ExplainScore returns the itemized risk snapshot of one login.
func (r *RiskStepdown) ExplainScore(loginID string) ([]RiskItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, ok := r.snapshots[loginID]
	if !ok {
		return nil, ErrLoginNotFound
	}
	return cloneItems(snapshot.Items), nil
}

// StepDownSession issues a session for one scored login.
func (r *RiskStepdown) StepDownSession(loginID, sessionID string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, ok := r.snapshots[loginID]
	if !ok {
		return Session{}, ErrLoginNotFound
	}
	if _, exists := r.sessions[sessionID]; exists {
		return Session{}, ErrSessionExists
	}

	state := SessionNormal
	if snapshot.Total >= r.threshold {
		state = SessionRestricted
	}
	session := &Session{
		SessionID: sessionID,
		AccountID: snapshot.AccountID,
		LoginID:   loginID,
		State:     state,
		RiskTotal: snapshot.Total,
	}
	r.sessions[sessionID] = session
	r.sessionOrder = append(r.sessionOrder, sessionID)
	return *session, nil
}

// RequireChallenge starts a challenge for a restricted session.
func (r *RiskStepdown) RequireChallenge(sessionID string, at int64) (Challenge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	session, ok := r.sessions[sessionID]
	if !ok {
		return Challenge{}, ErrSessionNotFound
	}
	if session.State != SessionRestricted {
		return Challenge{}, ErrSessionState
	}
	if session.ChallengeID != "" {
		if current, ok := r.challenges[session.ChallengeID]; ok && current.State == ChallengePending {
			return Challenge{}, ErrChallengeExists
		}
	}

	r.challengeSeq++
	challengeID := fmt.Sprintf("challenge-%d", r.challengeSeq)
	challenge := &Challenge{
		ChallengeID: challengeID,
		SessionID:   sessionID,
		State:       ChallengePending,
		Attempts:    0,
		MaxAttempts: r.maxAttempts,
		ExpiresAt:   at + r.challengeTTL,
	}
	r.challenges[challengeID] = challenge
	session.ChallengeID = challengeID
	return *challenge, nil
}

// ClearChallenge marks one challenge as passed and upgrades its session.
func (r *RiskStepdown) ClearChallenge(challengeID string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	challenge, ok := r.challenges[challengeID]
	if !ok {
		return Session{}, ErrChallengeNotFound
	}
	if challenge.State != ChallengePending {
		return Session{}, ErrChallengeState
	}

	challenge.State = ChallengePassed
	session := r.sessions[challenge.SessionID]
	session.State = SessionNormal
	return *session, nil
}

// FailChallenge records one failed challenge attempt.
func (r *RiskStepdown) FailChallenge(challengeID string, at int64) (Challenge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	challenge, ok := r.challenges[challengeID]
	if !ok {
		return Challenge{}, ErrChallengeNotFound
	}
	if challenge.State != ChallengePending {
		return Challenge{}, ErrChallengeState
	}

	challenge.Attempts++
	if challenge.Attempts >= challenge.MaxAttempts {
		challenge.State = ChallengeFailed
		r.sessions[challenge.SessionID].State = SessionClosed
	}
	return *challenge, nil
}

// ExpireChallenge expires one challenge after its validity.
func (r *RiskStepdown) ExpireChallenge(challengeID string, at int64) (Challenge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	challenge, ok := r.challenges[challengeID]
	if !ok {
		return Challenge{}, ErrChallengeNotFound
	}
	if challenge.State != ChallengePending {
		return Challenge{}, ErrChallengeState
	}
	if at <= challenge.ExpiresAt {
		return Challenge{}, ErrChallengeNotExpired
	}

	challenge.State = ChallengeExpired
	r.sessions[challenge.SessionID].State = SessionClosed
	return *challenge, nil
}

// GetSession returns one session.
func (r *RiskStepdown) GetSession(sessionID string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	return *session, nil
}

// ListFlagged returns the restricted sessions of one account.
func (r *RiskStepdown) ListFlagged(accountID string) []Session {
	r.mu.Lock()
	defer r.mu.Unlock()

	flagged := make([]Session, 0)
	for _, sessionID := range r.sessionOrder {
		session := r.sessions[sessionID]
		if session.AccountID == accountID && session.State == SessionRestricted {
			flagged = append(flagged, *session)
		}
	}
	return flagged
}

// CloseSession closes one session.
func (r *RiskStepdown) CloseSession(sessionID string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State != SessionRestricted && session.State != SessionNormal {
		return Session{}, ErrSessionState
	}

	session.State = SessionClosed
	return *session, nil
}

// ChallengeOf returns the open challenge of one session.
func (r *RiskStepdown) ChallengeOf(sessionID string) (Challenge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	session, ok := r.sessions[sessionID]
	if !ok {
		return Challenge{}, ErrSessionNotFound
	}
	if session.ChallengeID == "" {
		return Challenge{}, ErrChallengeNotFound
	}
	challenge, ok := r.challenges[session.ChallengeID]
	if !ok {
		return Challenge{}, ErrChallengeNotFound
	}
	return *challenge, nil
}
