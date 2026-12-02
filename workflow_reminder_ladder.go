package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidInstance  = errors.New("invalid approval instance")
	ErrInstanceExists   = errors.New("approval instance already exists")
	ErrInstanceNotFound = errors.New("approval instance not found")
	ErrInvalidLead      = errors.New("invalid reminder lead")
	ErrNoReminder       = errors.New("no reminder scheduled")
	ErrReminderExists   = errors.New("reminder already scheduled")
	ErrReminderState    = errors.New("reminder is not in the required state")
	ErrTooEarly         = errors.New("trigger instant is before the scheduled instant")
	ErrNotDue           = errors.New("deadline has not passed")
	ErrLadderLocked     = errors.New("ladder is locked after a trigger")
	ErrAlreadyHandled   = errors.New("approval instance already handled")
	ErrInvalidKind      = errors.New("invalid timing kind")
)

const (
	InstancePending  = "pending"
	InstanceApproved = "approved"

	ReminderScheduled = "scheduled"
	ReminderFired     = "fired"
	ReminderAcked     = "acked"

	MessageReminder   = "reminder"
	MessageEscalation = "escalation"

	TimingKindReminder   = "reminder"
	TimingKindEscalation = "escalation"
)

// ApprovalInstance is one approval waiting on one assignee.
type ApprovalInstance struct {
	InstanceID string
	Assignee   string
	Deadline   int64
	State      string
	HandledAt  int64
}

// ReminderPlan is the reminder timer relative to the deadline.
type ReminderPlan struct {
	InstanceID string
	Lead       int64
	FireAt     int64
	State      string
	FiredAt    int64
}

// EscalationRecord is the single escalation rung of one instance.
type EscalationRecord struct {
	InstanceID  string
	Level       int
	EscalatedAt int64
}

// Message is one external notification emitted by a trigger.
type Message struct {
	InstanceID string
	Kind       string
	Level      int
	At         int64
}

// TimingExplanation explains why one trigger fired when it did.
type TimingExplanation struct {
	InstanceID string
	Kind       string
	Level      int
	Deadline   int64
	FireAt     int64
	FiredAt    int64
}

// ApprovalResult reports whether an assignee handled the work on time.
type ApprovalResult struct {
	InstanceID string
	OnTime     bool
	Deadline   int64
	HandledAt  int64
}

// WorkflowReminderLadder owns approval deadlines, reminders and escalations.
type WorkflowReminderLadder struct {
}

// NewWorkflowReminderLadder returns an empty ladder store.
func NewWorkflowReminderLadder() *WorkflowReminderLadder {
	return &WorkflowReminderLadder{}
}

// CreateInstance registers one approval instance.
func (w *WorkflowReminderLadder) CreateInstance(instanceID, assignee string, deadline int64) (ApprovalInstance, error) {
	return ApprovalInstance{}, errNotImplemented
}

// GetInstance returns one approval instance.
func (w *WorkflowReminderLadder) GetInstance(instanceID string) (ApprovalInstance, error) {
	return ApprovalInstance{}, errNotImplemented
}

// ScheduleReminder arms the single reminder relative to the deadline.
func (w *WorkflowReminderLadder) ScheduleReminder(instanceID string, lead int64) (ReminderPlan, error) {
	return ReminderPlan{}, errNotImplemented
}

// FireReminder emits the reminder once when its instant arrives.
func (w *WorkflowReminderLadder) FireReminder(instanceID string, now int64) (ReminderPlan, error) {
	return ReminderPlan{}, errNotImplemented
}

// AckReminder acknowledges a fired reminder.
func (w *WorkflowReminderLadder) AckReminder(instanceID string, now int64) (ReminderPlan, error) {
	return ReminderPlan{}, errNotImplemented
}

// Escalate raises the single escalation rung after the deadline.
func (w *WorkflowReminderLadder) Escalate(instanceID string, now int64) (EscalationRecord, error) {
	return EscalationRecord{}, errNotImplemented
}

// GetDeadline returns the immutable deadline of an instance.
func (w *WorkflowReminderLadder) GetDeadline(instanceID string) (int64, error) {
	return 0, errNotImplemented
}

// ResetLadder clears a not-yet-fired reminder so it can be re-armed.
func (w *WorkflowReminderLadder) ResetLadder(instanceID string) (ApprovalInstance, error) {
	return ApprovalInstance{}, errNotImplemented
}

// ListEscalations lists the escalation records of one instance.
func (w *WorkflowReminderLadder) ListEscalations(instanceID string) ([]EscalationRecord, error) {
	return nil, errNotImplemented
}

// ExplainTiming explains one reminder or escalation trigger.
func (w *WorkflowReminderLadder) ExplainTiming(instanceID string, kind string, level int) (TimingExplanation, error) {
	return TimingExplanation{}, errNotImplemented
}

// SentMessages lists every external notification emitted so far.
func (w *WorkflowReminderLadder) SentMessages() []Message {
	return nil
}

// HandleApproval records that the assignee handled the instance.
func (w *WorkflowReminderLadder) HandleApproval(instanceID string, now int64) (ApprovalResult, error) {
	return ApprovalResult{}, errNotImplemented
}
