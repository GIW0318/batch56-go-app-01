package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInterval  = errors.New("replay: invalid interval")
	ErrEmptyOperator    = errors.New("replay: empty operator")
	ErrInvalidMode      = errors.New("replay: unknown replay mode")
	ErrIntervalTooLarge = errors.New("replay: interval exceeds replay limit")
	ErrSessionNotFound  = errors.New("replay: session not found")
	ErrSessionClosed    = errors.New("replay: session already closed")
	ErrReplayComplete   = errors.New("replay: no entries left to replay")
)

// Replay modes.
const (
	ModeStrict  = "strict"
	ModeLoose   = "loose"
	ModeAborted = "aborted"
)

// Replay session states.
const (
	SessionAccepted  = "accepted"
	SessionReplaying = "replaying"
	SessionSettled   = "settled"
	SessionAborted   = "aborted"
)

// Per-entry replay outcomes.
const (
	OutcomePending  = "pending"
	OutcomeExecuted = "executed"
	OutcomeSkipped  = "skipped"
)

// MaxReplayEntries caps how many entries one replay interval may contain.
const MaxReplayEntries = 500

// AuditEntry is one recorded business operation together with the
// authorization snapshot that was valid when it happened.
type AuditEntry struct {
	ID         string
	At         int64
	Operator   string
	Action     string
	Target     string
	AuthRoles  []string
	AuthDigest string
}

// ReplaySession is one accepted read-only replay of a time interval.
type ReplaySession struct {
	ID         string
	From       int64
	To         int64
	Mode       string
	Operator   string
	State      string
	Total      int
	Cursor     int
	Executed   int
	Violations int
}

// Violation is one entry whose recorded authorization snapshot does not
// match the roles carried by the entry itself.
type Violation struct {
	EntryID  string
	Operator string
	Reason   string
}

// TimelineItem is one entry of the replayed interval with its outcome.
type TimelineItem struct {
	EntryID  string
	At       int64
	Operator string
	Action   string
	Outcome  string
}

// Settlement is the single closing record appended when a session ends.
type Settlement struct {
	SessionID  string
	From       int64
	To         int64
	Total      int
	Executed   int
	Violations int
	Mode       string
}

// StepResult is the outcome of advancing one entry.
type StepResult struct {
	EntryID  string
	Executed bool
	Reason   string
}

// StrictReport summarises one RunStrict call.
type StrictReport struct {
	SessionID  string
	Executed   int
	Violations int
}

// AuditReplayInspector replays recorded operations read-only and compares
// each entry's authorization snapshot with the roles recorded on the entry.
type AuditReplayInspector struct {
	entries  []AuditEntry
	sessions map[string]*replayState
	settled  map[string]Settlement
	roles    map[string][]string
	seq      int
}

type replayState struct {
	session    ReplaySession
	selected   []AuditEntry
	outcomes   map[string]string
	violations []Violation
	settlement Settlement
}

// NewAuditReplayInspector builds an inspector over an immutable business chain.
func NewAuditReplayInspector(entries []AuditEntry) *AuditReplayInspector {
	return &AuditReplayInspector{entries: entries}
}

// RolesDigest returns the canonical digest of one role set.
func RolesDigest(roles []string) string {
	return ""
}

// OpenReplay accepts an interval, a mode and an operator, then opens it read-only.
func (i *AuditReplayInspector) OpenReplay(from, to int64, mode, operator string) (*ReplaySession, error) {
	return nil, errNotImplemented
}

// StepReplay advances the session by one entry.
func (i *AuditReplayInspector) StepReplay(sessionID string) (StepResult, error) {
	return StepResult{}, errNotImplemented
}

// RunStrict replays the remaining entries and returns the executed and
// violation counts.
func (i *AuditReplayInspector) RunStrict(sessionID string) (StrictReport, error) {
	return StrictReport{}, errNotImplemented
}

// ListViolations returns the entries that were skipped as unauthorized.
func (i *AuditReplayInspector) ListViolations(sessionID string) []Violation {
	return nil
}

// ListTimeline returns every entry of the interval with its outcome.
func (i *AuditReplayInspector) ListTimeline(sessionID string) []TimelineItem {
	return nil
}

// CloseReplay appends the single settlement entry and closes the session.
func (i *AuditReplayInspector) CloseReplay(sessionID string) (Settlement, error) {
	return Settlement{}, errNotImplemented
}

// AbortReplay closes the session early.
func (i *AuditReplayInspector) AbortReplay(sessionID string) (Settlement, error) {
	return Settlement{}, errNotImplemented
}

// GetSession returns a copy of one session.
func (i *AuditReplayInspector) GetSession(sessionID string) (ReplaySession, bool) {
	return ReplaySession{}, false
}

// SetRoles records the current role set of an operator. Historical entries
// keep the snapshot they were recorded with.
func (i *AuditReplayInspector) SetRoles(operator string, roles []string) {
}

// BusinessChain returns the recorded chain, settlements included.
func (i *AuditReplayInspector) BusinessChain() []AuditEntry {
	return nil
}
