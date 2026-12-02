package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewRiskStepdown builds an empty step-down guard.
func NewRiskStepdown(threshold, maxAttempts int, challengeTTL int64) *RiskStepdown {
	return &RiskStepdown{}
}

// ScoreLogin scores one login and freezes the result as a snapshot.
func (r *RiskStepdown) ScoreLogin(accountID, loginID, deviceID, place string, hour int, newDevice, newPlace bool) (RiskSnapshot, error) {
	return RiskSnapshot{}, errNotImplemented
}

// SnapshotRisk returns the frozen risk snapshot of one login.
func (r *RiskStepdown) SnapshotRisk(loginID string) (RiskSnapshot, error) {
	return RiskSnapshot{}, errNotImplemented
}

// ExplainScore returns the itemized risk snapshot of one login.
func (r *RiskStepdown) ExplainScore(loginID string) ([]RiskItem, error) {
	return nil, errNotImplemented
}

// StepDownSession issues a session for one scored login.
func (r *RiskStepdown) StepDownSession(loginID, sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// RequireChallenge starts a challenge for a restricted session.
func (r *RiskStepdown) RequireChallenge(sessionID string, at int64) (Challenge, error) {
	return Challenge{}, errNotImplemented
}

// ClearChallenge marks one challenge as passed and upgrades its session.
func (r *RiskStepdown) ClearChallenge(challengeID string) (Session, error) {
	return Session{}, errNotImplemented
}

// FailChallenge records one failed challenge attempt.
func (r *RiskStepdown) FailChallenge(challengeID string, at int64) (Challenge, error) {
	return Challenge{}, errNotImplemented
}

// ExpireChallenge expires one challenge after its validity.
func (r *RiskStepdown) ExpireChallenge(challengeID string, at int64) (Challenge, error) {
	return Challenge{}, errNotImplemented
}

// GetSession returns one session.
func (r *RiskStepdown) GetSession(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// ListFlagged returns the restricted sessions of one account.
func (r *RiskStepdown) ListFlagged(accountID string) []Session {
	return nil
}

// CloseSession closes one session.
func (r *RiskStepdown) CloseSession(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// ChallengeOf returns the open challenge of one session.
func (r *RiskStepdown) ChallengeOf(sessionID string) (Challenge, error) {
	return Challenge{}, errNotImplemented
}
