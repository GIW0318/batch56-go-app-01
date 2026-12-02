package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// Timeout actions a policy may carry.
const (
	ActionAutoPass   = "auto_pass"
	ActionAutoReject = "auto_reject"
	ActionEscalate   = "escalate"
)

// Instance states.
const (
	StatePending   = "pending"
	StateApproved  = "approved"
	StateRejected  = "rejected"
	StateEscalated = "escalated"
)

// Sources of a final decision.
const (
	SourceTimeout = "timeout"
	SourceHuman   = "human"
)

// Blocker names.
const (
	BlockerAmount     = "amount_threshold"
	BlockerCompliance = "compliance_hold"
)

// Errors returned by WorkflowTimeoutArbiter.
var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrInvalidPolicy     = errors.New("invalid policy")
	ErrPolicyVersion     = errors.New("policy version does not advance")
	ErrNoPolicy          = errors.New("no policy configured")
	ErrDuplicateInstance = errors.New("duplicate instance")
	ErrUnknownInstance   = errors.New("unknown instance")
	ErrAlreadyResolved   = errors.New("instance already resolved")
	ErrNotDue            = errors.New("timeout is not due")
	ErrActionNotAllowed  = errors.New("timeout action not allowed by the frozen policy")
	ErrInvalidDecision   = errors.New("invalid human decision")
	ErrTimeWentBackwards = errors.New("tick time is before the previous tick")
)

// Policy is one versioned timeout policy.
type Policy struct {
	Version        int
	TimeoutMinutes int
	Action         string
	AmountLimit    int64
}

// Instance is one approval instance with its frozen policy version.
type Instance struct {
	ID             string
	PolicyVersion  int
	Amount         int64
	Blockers       []string
	State          string
	Source         string
	ElapsedMinutes int
	TimeoutDue     bool
	LastTickAt     int64

	lastTick         time.Time
	resolved         bool
	decisionAt       time.Time
	terminalBlockers []string
}

// Resolution reports the outcome of one arbitration attempt.
type Resolution struct {
	InstanceID    string
	FinalState    string
	Source        string
	Late          bool
	BlockedBy     []string
	PolicyVersion int
}

// Outcome explains how an instance reached its current state.
type Outcome struct {
	State         string
	Source        string
	PolicyVersion int
	TimeoutDue    bool
}

// WorkflowTimeoutArbiter arbitrates approval timeouts against human decisions.
type WorkflowTimeoutArbiter struct {
	mu        sync.Mutex
	policies  map[int]Policy
	latestVer int
	holidays  map[string]bool
	instances map[string]*Instance
}

// NewWorkflowTimeoutArbiter creates an arbiter with an empty work calendar.
func NewWorkflowTimeoutArbiter() *WorkflowTimeoutArbiter {
	return &WorkflowTimeoutArbiter{
		policies:  make(map[int]Policy),
		holidays:  make(map[string]bool),
		instances: make(map[string]*Instance),
	}
}

// ensureLocked lazily initializes the maps for a zero-value arbiter. The
// caller must hold a.mu.
func (a *WorkflowTimeoutArbiter) ensureLocked() {
	if a.policies == nil {
		a.policies = make(map[int]Policy)
	}
	if a.holidays == nil {
		a.holidays = make(map[string]bool)
	}
	if a.instances == nil {
		a.instances = make(map[string]*Instance)
	}
}

// AddHoliday marks one date as a non-working day.
func (a *WorkflowTimeoutArbiter) AddHoliday(day time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()
	a.holidays[holidayDateKey(day)] = true
}

// SetPolicy registers a new policy version.
func (a *WorkflowTimeoutArbiter) SetPolicy(p Policy) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if p.TimeoutMinutes <= 0 {
		return fmt.Errorf("%w: timeout minutes must be positive, got %d", ErrInvalidPolicy, p.TimeoutMinutes)
	}
	switch p.Action {
	case ActionAutoPass, ActionAutoReject, ActionEscalate:
	default:
		return fmt.Errorf("%w: unknown action %q", ErrInvalidPolicy, p.Action)
	}
	if p.AmountLimit < 0 {
		return fmt.Errorf("%w: amount limit must not be negative, got %d", ErrInvalidPolicy, p.AmountLimit)
	}
	if p.Version <= a.latestVer {
		return fmt.Errorf("%w: version %d is not greater than the latest %d", ErrPolicyVersion, p.Version, a.latestVer)
	}

	a.policies[p.Version] = p
	a.latestVer = p.Version
	return nil
}

// CreateInstance opens an approval instance frozen at the current policy version.
func (a *WorkflowTimeoutArbiter) CreateInstance(id string, amount int64, blockers []string, at time.Time) (Instance, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if id == "" {
		return Instance{}, fmt.Errorf("%w: instance id is empty", ErrInvalidArgument)
	}
	policy, ok := a.policies[a.latestVer]
	if !ok || a.latestVer == 0 {
		return Instance{}, ErrNoPolicy
	}
	if _, exists := a.instances[id]; exists {
		return Instance{}, fmt.Errorf("%w: %q", ErrDuplicateInstance, id)
	}

	record := &Instance{
		ID:             id,
		PolicyVersion:  policy.Version,
		Amount:         amount,
		Blockers:       cloneStrings(blockers),
		State:          StatePending,
		ElapsedMinutes: 0,
		TimeoutDue:     false,
		LastTickAt:     at.Unix(),
		lastTick:       at.UTC(),
	}
	a.instances[id] = record
	return snapshotInstance(record), nil
}

// Tick advances the business-clock elapsed time of an instance.
func (a *WorkflowTimeoutArbiter) Tick(id string, at time.Time) (Instance, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	record, ok := a.instances[id]
	if !ok {
		return Instance{}, ErrUnknownInstance
	}
	if at.Before(record.lastTick) {
		return Instance{}, fmt.Errorf("%w: tick at %s precedes previous tick %s",
			ErrTimeWentBackwards, at.Format(time.RFC3339), record.lastTick.Format(time.RFC3339))
	}

	record.ElapsedMinutes += a.businessMinutesBetween(record.lastTick, at)
	record.LastTickAt = at.Unix()
	record.lastTick = at.UTC()

	policy := a.policies[record.PolicyVersion]
	if record.ElapsedMinutes >= policy.TimeoutMinutes {
		record.TimeoutDue = true
	}
	return snapshotInstance(record), nil
}

// CheckBlockers returns the blockers currently attached to an instance.
func (a *WorkflowTimeoutArbiter) CheckBlockers(id string) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	record, ok := a.instances[id]
	if !ok {
		return nil, ErrUnknownInstance
	}
	policy := a.policies[record.PolicyVersion]
	return cloneStrings(effectiveBlockers(record, policy)), nil
}

// AutoPass applies the automatic approval of a due timeout.
func (a *WorkflowTimeoutArbiter) AutoPass(id string, at time.Time) (Resolution, error) {
	return a.arbitrateTimeout(id, at, arbitrationAutoPass)
}

// AutoReject applies the automatic rejection of a due timeout.
func (a *WorkflowTimeoutArbiter) AutoReject(id string, at time.Time) (Resolution, error) {
	return a.arbitrateTimeout(id, at, arbitrationAutoReject)
}

// Escalate moves a due instance to manual handling.
func (a *WorkflowTimeoutArbiter) Escalate(id string, at time.Time) (Resolution, error) {
	return a.arbitrateTimeout(id, at, arbitrationEscalate)
}

// ResolveRace lets a human decision compete with the timeout at one decision point.
func (a *WorkflowTimeoutArbiter) ResolveRace(id string, humanDecision string, at time.Time) (Resolution, error) {
	if humanDecision != decisionApprove && humanDecision != decisionReject {
		return Resolution{}, fmt.Errorf("%w: %q", ErrInvalidDecision, humanDecision)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	record, ok := a.instances[id]
	if !ok {
		return Resolution{}, ErrUnknownInstance
	}

	if record.resolved {
		if record.Source == SourceTimeout {
			// Timeout won the shared decision point first: record the human
			// attempt as late and never write a second terminal state.
			return Resolution{
				InstanceID:    record.ID,
				FinalState:    record.State,
				Source:        record.Source,
				Late:          true,
				BlockedBy:     cloneStrings(record.terminalBlockers),
				PolicyVersion: record.PolicyVersion,
			}, nil
		}
		return Resolution{}, ErrAlreadyResolved
	}

	return a.commitLocked(record, arbitrationHuman, humanDecision, at), nil
}

// ExplainOutcome tells how the instance reached its current state.
func (a *WorkflowTimeoutArbiter) ExplainOutcome(id string) (Outcome, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	record, ok := a.instances[id]
	if !ok {
		return Outcome{}, ErrUnknownInstance
	}
	return Outcome{
		State:         record.State,
		Source:        record.Source,
		PolicyVersion: record.PolicyVersion,
		TimeoutDue:    record.TimeoutDue,
	}, nil
}

// GetInstance returns the current instance snapshot.
func (a *WorkflowTimeoutArbiter) GetInstance(id string) (Instance, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	record, ok := a.instances[id]
	if !ok {
		return Instance{}, ErrUnknownInstance
	}
	return snapshotInstance(record), nil
}

// Arbitration kinds share one decision point.
const (
	decisionApprove = "approve"
	decisionReject  = "reject"

	arbitrationAutoPass   = "auto_pass"
	arbitrationAutoReject = "auto_reject"
	arbitrationEscalate   = "escalate"
	arbitrationHuman      = "human"
)

// arbitrateTimeout runs the shared decision point for the timeout-side
// actions. The arbiter mutex serializes every arbitration request, so the
// terminal state is committed at most once regardless of concurrency.
func (a *WorkflowTimeoutArbiter) arbitrateTimeout(id string, at time.Time, kind string) (Resolution, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	record, ok := a.instances[id]
	if !ok {
		return Resolution{}, ErrUnknownInstance
	}
	if record.resolved {
		return Resolution{}, ErrAlreadyResolved
	}

	policy := a.policies[record.PolicyVersion]
	if !record.TimeoutDue && record.ElapsedMinutes < policy.TimeoutMinutes {
		return Resolution{}, ErrNotDue
	}

	switch kind {
	case arbitrationAutoPass:
		if policy.Action != ActionAutoPass {
			return Resolution{}, fmt.Errorf("%w: frozen policy v%d action is %q",
				ErrActionNotAllowed, policy.Version, policy.Action)
		}
	case arbitrationAutoReject:
		if policy.Action != ActionAutoReject {
			return Resolution{}, fmt.Errorf("%w: frozen policy v%d action is %q",
				ErrActionNotAllowed, policy.Version, policy.Action)
		}
	}

	return a.commitLocked(record, kind, "", at), nil
}

// commitLocked writes the single terminal outcome for an unresolved record.
// The caller must hold a.mu.
func (a *WorkflowTimeoutArbiter) commitLocked(record *Instance, kind, humanDecision string, at time.Time) Resolution {
	policy := a.policies[record.PolicyVersion]

	record.resolved = true
	record.decisionAt = at.UTC()

	resolution := Resolution{
		InstanceID:    record.ID,
		PolicyVersion: record.PolicyVersion,
		Late:          false,
	}

	switch kind {
	case arbitrationHuman:
		if humanDecision == decisionApprove {
			record.State = StateApproved
		} else {
			record.State = StateRejected
		}
		record.Source = SourceHuman
		record.terminalBlockers = nil
		resolution.FinalState = record.State
		resolution.Source = SourceHuman

	case arbitrationAutoReject:
		record.State = StateRejected
		record.Source = SourceTimeout
		record.terminalBlockers = nil
		resolution.FinalState = StateRejected
		resolution.Source = SourceTimeout

	case arbitrationEscalate:
		blockers := effectiveBlockers(record, policy)
		record.terminalBlockers = cloneStrings(blockers)
		record.State = StateEscalated
		record.Source = SourceTimeout
		resolution.FinalState = StateEscalated
		resolution.Source = SourceTimeout
		resolution.BlockedBy = cloneStrings(blockers)

	case arbitrationAutoPass:
		blockers := effectiveBlockers(record, policy)
		if len(blockers) > 0 {
			// A blocked pass can never auto-approve: this timeout round is
			// routed to manual escalation at the same decision point, and the
			// terminal write happens exactly once.
			record.terminalBlockers = cloneStrings(blockers)
			record.State = StateEscalated
			record.Source = SourceTimeout
			resolution.FinalState = StateEscalated
			resolution.Source = SourceTimeout
			resolution.BlockedBy = cloneStrings(blockers)
		} else {
			record.terminalBlockers = nil
			record.State = StateApproved
			record.Source = SourceTimeout
			resolution.FinalState = StateApproved
			resolution.Source = SourceTimeout
		}
	}

	return resolution
}

// holidayDateKey normalizes a holiday instant to its UTC calendar date.
func holidayDateKey(day time.Time) string {
	return day.UTC().Format("2006-01-02")
}

// isWorkingDay reports whether the given UTC midnight date is a working day:
// Monday through Friday and not a registered holiday date.
func (a *WorkflowTimeoutArbiter) isWorkingDay(day time.Time) bool {
	switch day.Weekday() {
	case time.Saturday, time.Sunday:
		return false
	default:
		return !a.holidays[day.Format("2006-01-02")]
	}
}

// businessMinutesBetween counts whole minutes of the half-open interval
// [from, to) that overlap working calendar days. Each working date contributes
// the overlap with that date's full 24-hour bucket, so an interval starting
// or ending inside a day is clipped to the minutes actually falling on
// working days; weekends and registered holiday dates contribute zero.
func (a *WorkflowTimeoutArbiter) businessMinutesBetween(from, to time.Time) int {
	if !to.After(from) {
		return 0
	}
	fromUTC := from.UTC()
	toUTC := to.UTC()

	total := 0
	dayStart := time.Date(fromUTC.Year(), fromUTC.Month(), fromUTC.Day(), 0, 0, 0, 0, time.UTC)
	lastDay := time.Date(toUTC.Year(), toUTC.Month(), toUTC.Day(), 0, 0, 0, 0, time.UTC)

	for !dayStart.After(lastDay) {
		if a.isWorkingDay(dayStart) {
			dayEnd := dayStart.Add(24 * time.Hour)

			overlapStart := fromUTC
			if dayStart.After(overlapStart) {
				overlapStart = dayStart
			}
			overlapEnd := toUTC
			if dayEnd.Before(overlapEnd) {
				overlapEnd = dayEnd
			}
			if overlapEnd.After(overlapStart) {
				total += int(overlapEnd.Sub(overlapStart) / time.Minute)
			}
		}
		dayStart = dayStart.AddDate(0, 0, 1)
	}
	return total
}

// effectiveBlockers returns the deduplicated effective blocker tags for an
// instance under its frozen policy. The amount threshold is derived from the
// frozen AmountLimit: zero means no amount cap, and the amount is blocked
// only when it is strictly over the cap.
func effectiveBlockers(record *Instance, policy Policy) []string {
	blockers := make([]string, 0, len(record.Blockers)+1)
	seen := make(map[string]bool, len(record.Blockers)+1)
	for _, blocker := range record.Blockers {
		if blocker == "" || seen[blocker] {
			continue
		}
		seen[blocker] = true
		blockers = append(blockers, blocker)
	}
	if policy.AmountLimit > 0 && record.Amount > policy.AmountLimit && !seen[BlockerAmount] {
		blockers = append(blockers, BlockerAmount)
	}
	return blockers
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func snapshotInstance(record *Instance) Instance {
	snapshot := *record
	snapshot.Blockers = cloneStrings(record.Blockers)
	snapshot.terminalBlockers = cloneStrings(record.terminalBlockers)
	return snapshot
}
