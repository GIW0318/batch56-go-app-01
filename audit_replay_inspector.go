package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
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

const authMismatchReason = "authorization digest does not match the entry's historical role snapshot"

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
	mu       sync.Mutex
	entries  []AuditEntry
	sessions map[string]*replayState
	settled  map[string]Settlement
	roles    map[string][]string
	seq      int
}

type replayState struct {
	session    ReplaySession
	selected   []AuditEntry
	outcomes   []string
	violations []Violation
	settlement Settlement
}

// NewAuditReplayInspector builds an inspector over an immutable business chain.
func NewAuditReplayInspector(entries []AuditEntry) *AuditReplayInspector {
	return &AuditReplayInspector{
		entries:  cloneEntries(entries),
		sessions: make(map[string]*replayState),
		settled:  make(map[string]Settlement),
		roles:    make(map[string][]string),
	}
}

// RolesDigest returns the canonical digest of one role set. Roles are treated
// as a set: they are deduplicated and sorted before hashing.
func RolesDigest(roles []string) string {
	canonical := make([]string, 0, len(roles))
	seen := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		if _, ok := seen[role]; ok {
			continue
		}
		seen[role] = struct{}{}
		canonical = append(canonical, role)
	}
	sort.Strings(canonical)

	h := sha256.New()
	for _, role := range canonical {
		h.Write([]byte(strconv.Itoa(len(role))))
		h.Write([]byte{':'})
		h.Write([]byte(role))
		h.Write([]byte{';'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// OpenReplay accepts an interval, a mode and an operator, then opens it read-only.
func (i *AuditReplayInspector) OpenReplay(from, to int64, mode, operator string) (*ReplaySession, error) {
	if from > to {
		return nil, ErrInvalidInterval
	}
	if strings.TrimSpace(operator) == "" {
		return nil, ErrEmptyOperator
	}
	if mode != ModeStrict && mode != ModeLoose {
		return nil, ErrInvalidMode
	}

	i.mu.Lock()
	defer i.mu.Unlock()

	selected := make([]AuditEntry, 0)
	for _, entry := range i.entries {
		if entry.At >= from && entry.At <= to {
			selected = append(selected, cloneEntry(entry))
		}
	}
	if len(selected) > MaxReplayEntries {
		return nil, ErrIntervalTooLarge
	}
	sort.SliceStable(selected, func(a, b int) bool {
		if selected[a].At != selected[b].At {
			return selected[a].At < selected[b].At
		}
		return selected[a].ID < selected[b].ID
	})

	session := ReplaySession{
		ID:       i.nextID("replay"),
		From:     from,
		To:       to,
		Mode:     mode,
		Operator: operator,
		State:    SessionAccepted,
		Total:    len(selected),
	}
	outcomes := make([]string, len(selected))
	for index := range outcomes {
		outcomes[index] = OutcomePending
	}
	i.sessions[session.ID] = &replayState{
		session:  session,
		selected: selected,
		outcomes: outcomes,
	}

	snapshot := session
	return &snapshot, nil
}

// StepReplay advances the session by one entry.
func (i *AuditReplayInspector) StepReplay(sessionID string) (StepResult, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	state, ok := i.sessions[sessionID]
	if !ok {
		return StepResult{}, ErrSessionNotFound
	}
	return i.stepLocked(state)
}

// RunStrict replays the remaining entries and returns the executed and
// violation counts produced by this call.
func (i *AuditReplayInspector) RunStrict(sessionID string) (StrictReport, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	state, ok := i.sessions[sessionID]
	if !ok {
		return StrictReport{}, ErrSessionNotFound
	}
	if isClosed(state.session.State) {
		return StrictReport{}, ErrSessionClosed
	}

	report := StrictReport{SessionID: sessionID}
	for state.session.Cursor < state.session.Total {
		step, err := i.stepLocked(state)
		if err != nil {
			return StrictReport{}, err
		}
		if step.Executed {
			report.Executed++
		} else {
			report.Violations++
		}
	}
	return report, nil
}

// ListViolations returns the entries that were skipped as unauthorized.
func (i *AuditReplayInspector) ListViolations(sessionID string) []Violation {
	i.mu.Lock()
	defer i.mu.Unlock()

	state, ok := i.sessions[sessionID]
	if !ok {
		return nil
	}
	result := make([]Violation, len(state.violations))
	copy(result, state.violations)
	return result
}

// ListTimeline returns every entry of the interval with its outcome.
func (i *AuditReplayInspector) ListTimeline(sessionID string) []TimelineItem {
	i.mu.Lock()
	defer i.mu.Unlock()

	state, ok := i.sessions[sessionID]
	if !ok {
		return nil
	}
	result := make([]TimelineItem, 0, len(state.selected))
	for index, entry := range state.selected {
		result = append(result, TimelineItem{
			EntryID:  entry.ID,
			At:       entry.At,
			Operator: entry.Operator,
			Action:   entry.Action,
			Outcome:  state.outcomes[index],
		})
	}
	return result
}

// CloseReplay appends the single settlement entry and closes the session.
func (i *AuditReplayInspector) CloseReplay(sessionID string) (Settlement, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	state, ok := i.sessions[sessionID]
	if !ok {
		return Settlement{}, ErrSessionNotFound
	}
	if isClosed(state.session.State) {
		return state.settlement, nil
	}
	return i.settleLocked(state, state.session.Mode, SessionSettled), nil
}

// AbortReplay closes the session early.
func (i *AuditReplayInspector) AbortReplay(sessionID string) (Settlement, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	state, ok := i.sessions[sessionID]
	if !ok {
		return Settlement{}, ErrSessionNotFound
	}
	if isClosed(state.session.State) {
		return state.settlement, nil
	}
	return i.settleLocked(state, ModeAborted, SessionAborted), nil
}

// GetSession returns a copy of one session.
func (i *AuditReplayInspector) GetSession(sessionID string) (ReplaySession, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()

	state, ok := i.sessions[sessionID]
	if !ok {
		return ReplaySession{}, false
	}
	return state.session, true
}

// SetRoles records the current role set of an operator. Historical entries
// keep the snapshot they were recorded with.
func (i *AuditReplayInspector) SetRoles(operator string, roles []string) {
	i.mu.Lock()
	defer i.mu.Unlock()

	i.roles[operator] = cloneStrings(roles)
}

// BusinessChain returns the recorded chain, settlements included. The returned
// entries are copies; replay code never exposes its mutable session state.
func (i *AuditReplayInspector) BusinessChain() []AuditEntry {
	i.mu.Lock()
	defer i.mu.Unlock()

	return cloneEntries(i.entries)
}

// stepLocked advances exactly one entry. Replay observations are stored only
// in replayState; no original AuditEntry is modified here.
func (i *AuditReplayInspector) stepLocked(state *replayState) (StepResult, error) {
	if isClosed(state.session.State) {
		return StepResult{}, ErrSessionClosed
	}
	if state.session.Cursor >= state.session.Total {
		return StepResult{}, ErrReplayComplete
	}
	if state.session.State == SessionAccepted {
		state.session.State = SessionReplaying
	}

	index := state.session.Cursor
	entry := state.selected[index]
	state.session.Cursor++

	executed := true
	reason := ""
	if state.session.Mode == ModeStrict && entry.AuthDigest != RolesDigest(entry.AuthRoles) {
		executed = false
		reason = authMismatchReason
		state.outcomes[index] = OutcomeSkipped
		state.violations = append(state.violations, Violation{
			EntryID:  entry.ID,
			Operator: entry.Operator,
			Reason:   reason,
		})
		state.session.Violations = len(state.violations)
	} else {
		state.outcomes[index] = OutcomeExecuted
		state.session.Executed++
	}

	return StepResult{
		EntryID:  entry.ID,
		Executed: executed,
		Reason:   reason,
	}, nil
}

// settleLocked is the sole writer to the business chain. It appends one
// settlement entry the first time a session is closed or aborted.
func (i *AuditReplayInspector) settleLocked(state *replayState, mode, sessionState string) Settlement {
	settlement := Settlement{
		SessionID:  state.session.ID,
		From:       state.session.From,
		To:         state.session.To,
		Total:      state.session.Total,
		Executed:   state.session.Executed,
		Violations: state.session.Violations,
		Mode:       mode,
	}
	state.settlement = settlement
	state.session.State = sessionState
	i.settled[state.session.ID] = settlement
	i.entries = append(i.entries, i.settlementEntry(settlement, state.session.Operator))
	return settlement
}

func (i *AuditReplayInspector) settlementEntry(settlement Settlement, operator string) AuditEntry {
	// The settlement entry has no historical authorization snapshot. Its
	// AuthRoles slot carries the closing ledger fields so the appended chain
	// record is self-describing, and the digest remains internally consistent.
	ledger := []string{
		fmt.Sprintf("replay_from=%d", settlement.From),
		fmt.Sprintf("replay_to=%d", settlement.To),
		fmt.Sprintf("total=%d", settlement.Total),
		fmt.Sprintf("executed=%d", settlement.Executed),
		fmt.Sprintf("violations=%d", settlement.Violations),
	}
	return AuditEntry{
		ID:         i.nextID("replay-settlement"),
		At:         settlement.To,
		Operator:   operator,
		Action:     "replay_settlement",
		Target:     settlement.SessionID,
		AuthRoles:  ledger,
		AuthDigest: RolesDigest(ledger),
	}
}

func (i *AuditReplayInspector) nextID(prefix string) string {
	i.seq++
	return fmt.Sprintf("%s-%d", prefix, i.seq)
}

func isClosed(state string) bool {
	return state == SessionSettled || state == SessionAborted
}

func cloneEntries(entries []AuditEntry) []AuditEntry {
	if entries == nil {
		return nil
	}
	result := make([]AuditEntry, len(entries))
	for index, entry := range entries {
		result[index] = cloneEntry(entry)
	}
	return result
}

func cloneEntry(entry AuditEntry) AuditEntry {
	entry.AuthRoles = cloneStrings(entry.AuthRoles)
	return entry
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	result := make([]string, len(values))
	copy(result, values)
	return result
}
