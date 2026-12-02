package task

import (
	"errors"
	"sync"
)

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
	mu        sync.Mutex
	instances map[string]*instanceState
	messages  []Message
}

// instanceState is the mutable per-instance record guarded by the ladder mutex.
type instanceState struct {
	instance   ApprovalInstance
	reminder   *ReminderPlan
	escalation *EscalationRecord
	handled    bool
}

// NewWorkflowReminderLadder returns an empty ladder store.
func NewWorkflowReminderLadder() *WorkflowReminderLadder {
	return &WorkflowReminderLadder{instances: make(map[string]*instanceState)}
}

// CreateInstance registers one approval instance.
func (w *WorkflowReminderLadder) CreateInstance(instanceID, assignee string, deadline int64) (ApprovalInstance, error) {
	if instanceID == "" || assignee == "" || deadline <= 0 {
		return ApprovalInstance{}, ErrInvalidInstance
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.instances[instanceID]; ok {
		return ApprovalInstance{}, ErrInstanceExists
	}
	inst := ApprovalInstance{
		InstanceID: instanceID,
		Assignee:   assignee,
		Deadline:   deadline,
		State:      InstancePending,
	}
	w.instances[instanceID] = &instanceState{instance: inst}
	return inst, nil
}

// GetInstance returns one approval instance.
func (w *WorkflowReminderLadder) GetInstance(instanceID string) (ApprovalInstance, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return ApprovalInstance{}, ErrInstanceNotFound
	}
	return state.instance, nil
}

// ScheduleReminder arms the single reminder relative to the deadline.
func (w *WorkflowReminderLadder) ScheduleReminder(instanceID string, lead int64) (ReminderPlan, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return ReminderPlan{}, ErrInstanceNotFound
	}
	if lead <= 0 || lead >= state.instance.Deadline {
		return ReminderPlan{}, ErrInvalidLead
	}
	if state.reminder != nil {
		return ReminderPlan{}, ErrReminderExists
	}
	plan := ReminderPlan{
		InstanceID: instanceID,
		Lead:       lead,
		FireAt:     state.instance.Deadline - lead,
		State:      ReminderScheduled,
	}
	state.reminder = &plan
	return plan, nil
}

// FireReminder emits the reminder once when its instant arrives.
func (w *WorkflowReminderLadder) FireReminder(instanceID string, now int64) (ReminderPlan, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return ReminderPlan{}, ErrInstanceNotFound
	}
	if state.reminder == nil {
		return ReminderPlan{}, ErrNoReminder
	}
	plan := state.reminder
	if plan.State == ReminderFired || plan.State == ReminderAcked {
		return *plan, nil
	}
	if now < plan.FireAt {
		return ReminderPlan{}, ErrTooEarly
	}
	plan.State = ReminderFired
	plan.FiredAt = now
	w.messages = append(w.messages, Message{
		InstanceID: instanceID,
		Kind:       MessageReminder,
		Level:      1,
		At:         now,
	})
	return *plan, nil
}

// AckReminder acknowledges a fired reminder.
func (w *WorkflowReminderLadder) AckReminder(instanceID string, now int64) (ReminderPlan, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return ReminderPlan{}, ErrInstanceNotFound
	}
	if state.reminder == nil {
		return ReminderPlan{}, ErrNoReminder
	}
	plan := state.reminder
	if plan.State == ReminderAcked {
		return *plan, nil
	}
	if plan.State != ReminderFired {
		return ReminderPlan{}, ErrReminderState
	}
	plan.State = ReminderAcked
	return *plan, nil
}

// Escalate raises the single escalation rung after the deadline.
func (w *WorkflowReminderLadder) Escalate(instanceID string, now int64) (EscalationRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return EscalationRecord{}, ErrInstanceNotFound
	}
	if state.escalation != nil {
		return *state.escalation, nil
	}
	if now < state.instance.Deadline {
		return EscalationRecord{}, ErrNotDue
	}
	record := EscalationRecord{
		InstanceID:  instanceID,
		Level:       1,
		EscalatedAt: now,
	}
	state.escalation = &record
	w.messages = append(w.messages, Message{
		InstanceID: instanceID,
		Kind:       MessageEscalation,
		Level:      1,
		At:         now,
	})
	return record, nil
}

// GetDeadline returns the immutable deadline of an instance.
func (w *WorkflowReminderLadder) GetDeadline(instanceID string) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return 0, ErrInstanceNotFound
	}
	return state.instance.Deadline, nil
}

// ResetLadder clears a not-yet-fired reminder so it can be re-armed.
func (w *WorkflowReminderLadder) ResetLadder(instanceID string) (ApprovalInstance, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return ApprovalInstance{}, ErrInstanceNotFound
	}
	if state.escalation != nil {
		return ApprovalInstance{}, ErrLadderLocked
	}
	if state.reminder != nil && state.reminder.State != ReminderScheduled {
		return ApprovalInstance{}, ErrLadderLocked
	}
	state.reminder = nil
	return state.instance, nil
}

// ListEscalations lists the escalation records of one instance.
func (w *WorkflowReminderLadder) ListEscalations(instanceID string) ([]EscalationRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return nil, ErrInstanceNotFound
	}
	if state.escalation == nil {
		return []EscalationRecord{}, nil
	}
	return []EscalationRecord{*state.escalation}, nil
}

// ExplainTiming explains one reminder or escalation trigger.
func (w *WorkflowReminderLadder) ExplainTiming(instanceID string, kind string, level int) (TimingExplanation, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return TimingExplanation{}, ErrInstanceNotFound
	}
	explanation := TimingExplanation{
		InstanceID: instanceID,
		Kind:       kind,
		Level:      level,
		Deadline:   state.instance.Deadline,
	}
	switch kind {
	case TimingKindReminder:
		if state.reminder == nil {
			return TimingExplanation{}, ErrNoReminder
		}
		explanation.FireAt = state.reminder.FireAt
		explanation.FiredAt = state.reminder.FiredAt
	case TimingKindEscalation:
		if state.escalation == nil {
			return TimingExplanation{}, ErrNotDue
		}
		explanation.Level = state.escalation.Level
		explanation.FireAt = state.instance.Deadline
		explanation.FiredAt = state.escalation.EscalatedAt
	default:
		return TimingExplanation{}, ErrInvalidKind
	}
	return explanation, nil
}

// SentMessages lists every external notification emitted so far.
func (w *WorkflowReminderLadder) SentMessages() []Message {
	w.mu.Lock()
	defer w.mu.Unlock()
	messages := make([]Message, len(w.messages))
	copy(messages, w.messages)
	return messages
}

// HandleApproval records that the assignee handled the instance.
func (w *WorkflowReminderLadder) HandleApproval(instanceID string, now int64) (ApprovalResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	state, ok := w.instances[instanceID]
	if !ok {
		return ApprovalResult{}, ErrInstanceNotFound
	}
	if state.handled {
		return ApprovalResult{}, ErrAlreadyHandled
	}
	state.handled = true
	state.instance.State = InstanceApproved
	state.instance.HandledAt = now
	return ApprovalResult{
		InstanceID: instanceID,
		OnTime:     now <= state.instance.Deadline,
		Deadline:   state.instance.Deadline,
		HandledAt:  now,
	}, nil
}
