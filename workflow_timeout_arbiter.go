package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	mu sync.Mutex
}

// NewWorkflowTimeoutArbiter creates an arbiter with an empty work calendar.
func NewWorkflowTimeoutArbiter() *WorkflowTimeoutArbiter {
	return &WorkflowTimeoutArbiter{}
}

// AddHoliday marks one date as a non-working day.
func (a *WorkflowTimeoutArbiter) AddHoliday(day time.Time) {
}

// SetPolicy registers a new policy version.
func (a *WorkflowTimeoutArbiter) SetPolicy(p Policy) error {
	return errNotImplemented
}

// CreateInstance opens an approval instance frozen at the current policy version.
func (a *WorkflowTimeoutArbiter) CreateInstance(id string, amount int64, blockers []string, at time.Time) (Instance, error) {
	return Instance{}, errNotImplemented
}

// Tick advances the business-clock elapsed time of an instance.
func (a *WorkflowTimeoutArbiter) Tick(id string, at time.Time) (Instance, error) {
	return Instance{}, errNotImplemented
}

// CheckBlockers returns the blockers currently attached to an instance.
func (a *WorkflowTimeoutArbiter) CheckBlockers(id string) ([]string, error) {
	return nil, errNotImplemented
}

// AutoPass applies the automatic approval of a due timeout.
func (a *WorkflowTimeoutArbiter) AutoPass(id string, at time.Time) (Resolution, error) {
	return Resolution{}, errNotImplemented
}

// AutoReject applies the automatic rejection of a due timeout.
func (a *WorkflowTimeoutArbiter) AutoReject(id string, at time.Time) (Resolution, error) {
	return Resolution{}, errNotImplemented
}

// Escalate moves a due instance to manual handling.
func (a *WorkflowTimeoutArbiter) Escalate(id string, at time.Time) (Resolution, error) {
	return Resolution{}, errNotImplemented
}

// ResolveRace lets a human decision compete with the timeout at one decision point.
func (a *WorkflowTimeoutArbiter) ResolveRace(id string, humanDecision string, at time.Time) (Resolution, error) {
	return Resolution{}, errNotImplemented
}

// ExplainOutcome tells how the instance reached its current state.
func (a *WorkflowTimeoutArbiter) ExplainOutcome(id string) (Outcome, error) {
	return Outcome{}, errNotImplemented
}

// GetInstance returns the current instance snapshot.
func (a *WorkflowTimeoutArbiter) GetInstance(id string) (Instance, error) {
	return Instance{}, errNotImplemented
}
