package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInvalidInstanceID     = errors.New("instance id must not be empty")
	ErrInvalidInitiator      = errors.New("initiator id must not be empty")
	ErrInvalidApprovers      = errors.New("at least one distinct approver is required")
	ErrInstanceExists        = errors.New("instance already exists")
	ErrUnknownInstance       = errors.New("unknown instance")
	ErrInstanceState         = errors.New("instance is not in the required state")
	ErrInstanceSealed        = errors.New("instance is sealed")
	ErrInstanceClosed        = errors.New("instance is already completed")
	ErrNotInitiator          = errors.New("only the initiator may withdraw")
	ErrWithdrawAfterDecision = errors.New("a decision already took effect")
	ErrUnknownApprover       = errors.New("approver is not invited on the instance")
	ErrInvalidDecision       = errors.New("decision must be approve or reject")
	ErrInvalidSeq            = errors.New("submit sequence must be positive")
	ErrResubmitLimit         = errors.New("resubmit limit reached")
)

const (
	StateApproving = "approving"
	StateWithdrawn = "withdrawn"
	StateCompleted = "completed"
	StateSealed    = "sealed"

	ActionWithdraw = "withdraw"
	ActionDecision = "decision"
	ActionNone     = "none"

	DecisionApprove = "approve"
	DecisionReject  = "reject"

	RoleOrigin      = "origin"
	RoleResubmitted = "resubmitted"

	// maxResubmitRounds is the number of successful withdraw→resubmit
	// rounds allowed along one flow chain; the third attempt is rejected.
	maxResubmitRounds = 2
)

// Instance is one approval instance with its initiator and approver list.
type Instance struct {
	InstanceID       string
	InitiatorID      string
	Approvers        []string
	State            string
	OriginInstanceID string
	SuccessorID      string
	ResubmitCount    int
}

// WithdrawRecord is one withdrawal attempt and its resolution outcome.
type WithdrawRecord struct {
	RecordID    string
	InstanceID  string
	InitiatorID string
	SubmitSeq   int64
	ArrivalOrd  int64
	Applied     bool
	ConflictOf  string
	Note        string
}

// DecisionRecord is one approval decision and its resolution outcome.
type DecisionRecord struct {
	RecordID   string
	InstanceID string
	ApproverID string
	Decision   string
	SubmitSeq  int64
	ArrivalOrd int64
	Applied    bool
	ConflictOf string
	Note       string
}

// InstanceRef is one entry of the instance history chain.
type InstanceRef struct {
	InstanceID    string
	Role          string
	CounterpartID string
	ReadOnly      bool
}

// ConflictResolution is the outcome of ordering withdrawal against decisions.
type ConflictResolution struct {
	InstanceID   string
	Winner       string
	Loser        string
	EffectiveSeq int64
}

// StateExplanation describes why an instance sits in its current state.
type StateExplanation struct {
	InstanceID      string
	State           string
	EffectiveAction string
	EffectiveSeq    int64
	Conflicts       []string
}

// actionEntry is one registered withdraw/decision inside an instance ledger.
// SubmitSeq is the sequence assigned by the submitting side (the logical
// order of the two receipts, which may differ from delivery order);
// ArrivalOrd is the monotonic registration order assigned inside the
// sequencer critical section. Adjudication keys on (SubmitSeq, ArrivalOrd).
type actionEntry struct {
	kind       string
	recordID   string
	instanceID string
	actorID    string
	decision   string
	submitSeq  int64
	arrivalOrd int64
	applied    bool
	conflictOf string
	note       string
}

// pendingTodo tracks one invited approver's outstanding task.
type pendingTodo struct {
	approverID string
	valid      bool
}

// instanceLedger holds all mutable state for one instance. Every field is
// guarded by WorkflowWithdrawSequencer.mu.
type instanceLedger struct {
	inst         Instance
	todos        []pendingTodo
	actions      []*actionEntry
	regCount     int64
	effective    string
	effectiveSeq int64
	conflicts    []string
}

// WorkflowWithdrawSequencer isolates withdrawal, resubmission and decisions.
type WorkflowWithdrawSequencer struct {
	mu        sync.Mutex
	instances map[string]*instanceLedger
}

func NewWorkflowWithdrawSequencer() *WorkflowWithdrawSequencer {
	return &WorkflowWithdrawSequencer{instances: make(map[string]*instanceLedger)}
}

func cloneInstance(in Instance) Instance {
	out := in
	out.Approvers = append([]string(nil), in.Approvers...)
	return out
}

func hasApprover(approvers []string, approverID string) bool {
	for _, candidate := range approvers {
		if candidate == approverID {
			return true
		}
	}
	return false
}

// orderLess reports whether a precedes b in the unique adjudication order:
// the smaller submit sequence wins; an equal sequence is broken by the
// earlier registration (arrival) order.
func orderLess(a, b *actionEntry) bool {
	if a.submitSeq != b.submitSeq {
		return a.submitSeq < b.submitSeq
	}
	return a.arrivalOrd < b.arrivalOrd
}

func conflictNote(loser, winner *actionEntry) string {
	return fmt.Sprintf(
		"冲突存档：%s 提交序号 %d、登记序 %d 裁决落败；生效动作为 %s（提交序号 %d、登记序 %d），本条只记录冲突，不改变实例状态",
		loser.kind, loser.submitSeq, loser.arrivalOrd,
		winner.kind, winner.submitSeq, winner.arrivalOrd,
	)
}

// resolveLocked recomputes the unique winner over every registered action
// and projects the instance state, todo validity and conflict list. The
// caller must hold w.mu; the whole adjudication is therefore atomic with
// respect to every query and every other registration.
func (w *WorkflowWithdrawSequencer) resolveLocked(led *instanceLedger) {
	if len(led.actions) == 0 {
		led.effective = ActionNone
		led.effectiveSeq = 0
		led.conflicts = nil
		led.inst.State = StateApproving
		return
	}

	winner := led.actions[0]
	for _, entry := range led.actions[1:] {
		if orderLess(entry, winner) {
			winner = entry
		}
	}

	led.effective = winner.kind
	led.effectiveSeq = winner.submitSeq
	led.conflicts = make([]string, 0)

	for _, entry := range led.actions {
		if entry == winner {
			entry.applied = true
			entry.conflictOf = ""
			if entry.note == "" {
				entry.note = fmt.Sprintf(
					"生效裁决：%s 按提交序号 %d、登记序 %d 胜出",
					entry.kind, entry.submitSeq, entry.arrivalOrd,
				)
			}
			continue
		}
		entry.applied = false
		entry.conflictOf = winner.recordID
		entry.note = conflictNote(entry, winner)
		led.conflicts = append(led.conflicts, entry.recordID)
	}

	switch winner.kind {
	case ActionWithdraw:
		// A winning withdraw cancels every outstanding todo; they are
		// never revived by a later reordered decision.
		led.inst.State = StateWithdrawn
		for i := range led.todos {
			led.todos[i].valid = false
		}
	case ActionDecision:
		// A winning approve/reject closes the instance. Todos invalidated
		// earlier by an overturned withdraw stay invalid (no revival).
		led.inst.State = StateCompleted
		for i := range led.todos {
			led.todos[i].valid = false
		}
	}
}

func withdrawRecordFrom(entry *actionEntry) WithdrawRecord {
	return WithdrawRecord{
		RecordID:    entry.recordID,
		InstanceID:  entry.instanceID,
		InitiatorID: entry.actorID,
		SubmitSeq:   entry.submitSeq,
		ArrivalOrd:  entry.arrivalOrd,
		Applied:     entry.applied,
		ConflictOf:  entry.conflictOf,
		Note:        entry.note,
	}
}

func decisionRecordFrom(entry *actionEntry) DecisionRecord {
	return DecisionRecord{
		RecordID:   entry.recordID,
		InstanceID: entry.instanceID,
		ApproverID: entry.actorID,
		Decision:   entry.decision,
		SubmitSeq:  entry.submitSeq,
		ArrivalOrd: entry.arrivalOrd,
		Applied:    entry.applied,
		ConflictOf: entry.conflictOf,
		Note:       entry.note,
	}
}

// StartInstance creates a new approving instance with its full todo set.
func (w *WorkflowWithdrawSequencer) StartInstance(instanceID, initiatorID string, approvers []string) (Instance, error) {
	if instanceID == "" {
		return Instance{}, ErrInvalidInstanceID
	}
	if initiatorID == "" {
		return Instance{}, ErrInvalidInitiator
	}
	if len(approvers) == 0 {
		return Instance{}, ErrInvalidApprovers
	}
	seen := make(map[string]struct{}, len(approvers))
	for _, approver := range approvers {
		if approver == "" {
			return Instance{}, ErrInvalidApprovers
		}
		if _, duplicated := seen[approver]; duplicated {
			return Instance{}, ErrInvalidApprovers
		}
		seen[approver] = struct{}{}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if _, exists := w.instances[instanceID]; exists {
		return Instance{}, ErrInstanceExists
	}

	invited := append([]string(nil), approvers...)
	led := &instanceLedger{
		inst: Instance{
			InstanceID:  instanceID,
			InitiatorID: initiatorID,
			Approvers:   invited,
			State:       StateApproving,
		},
		effective: ActionNone,
	}
	for _, approver := range invited {
		led.todos = append(led.todos, pendingTodo{approverID: approver, valid: true})
	}
	w.instances[instanceID] = led
	return cloneInstance(led.inst), nil
}

// Withdraw registers an initiator withdrawal and adjudicates it against the
// registered decisions by submit sequence (then registration order).
func (w *WorkflowWithdrawSequencer) Withdraw(instanceID, initiatorID string, submitSeq int64) (WithdrawRecord, error) {
	if submitSeq <= 0 {
		return WithdrawRecord{}, ErrInvalidSeq
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return WithdrawRecord{}, ErrUnknownInstance
	}
	if led.inst.State == StateSealed {
		return WithdrawRecord{}, ErrInstanceSealed
	}
	if initiatorID != led.inst.InitiatorID {
		return WithdrawRecord{}, ErrNotInitiator
	}
	// The withdrawal window closes once a decision has effectively won.
	if led.inst.State == StateCompleted || led.effective == ActionDecision {
		return WithdrawRecord{}, ErrWithdrawAfterDecision
	}
	// A live withdrawn instance already has its effective withdrawal.
	if led.inst.State == StateWithdrawn || led.effective == ActionWithdraw {
		return WithdrawRecord{}, ErrInstanceState
	}

	led.regCount++
	entry := &actionEntry{
		kind:       ActionWithdraw,
		recordID:   fmt.Sprintf("%s-W-%d", instanceID, led.regCount),
		instanceID: instanceID,
		actorID:    initiatorID,
		submitSeq:  submitSeq,
		arrivalOrd: led.regCount,
	}
	led.actions = append(led.actions, entry)
	w.resolveLocked(led)
	return withdrawRecordFrom(entry), nil
}

// Decide registers an invited approver's approve/reject and adjudicates it
// against registered withdrawals by submit sequence (then registration).
func (w *WorkflowWithdrawSequencer) Decide(instanceID, approverID, decision string, submitSeq int64) (DecisionRecord, error) {
	if submitSeq <= 0 {
		return DecisionRecord{}, ErrInvalidSeq
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return DecisionRecord{}, ErrUnknownInstance
	}
	if led.inst.State == StateSealed {
		return DecisionRecord{}, ErrInstanceSealed
	}
	if !hasApprover(led.inst.Approvers, approverID) {
		return DecisionRecord{}, ErrUnknownApprover
	}
	if decision != DecisionApprove && decision != DecisionReject {
		return DecisionRecord{}, ErrInvalidDecision
	}
	if led.inst.State == StateCompleted {
		return DecisionRecord{}, ErrInstanceClosed
	}

	led.regCount++
	entry := &actionEntry{
		kind:       ActionDecision,
		recordID:   fmt.Sprintf("%s-D-%d", instanceID, led.regCount),
		instanceID: instanceID,
		actorID:    approverID,
		decision:   decision,
		submitSeq:  submitSeq,
		arrivalOrd: led.regCount,
	}
	led.actions = append(led.actions, entry)
	w.resolveLocked(led)
	return decisionRecordFrom(entry), nil
}

// Resubmit mints a brand-new instance id that references the withdrawn
// source as read-only history. The source todos stay invalid; the child
// starts approving with a fresh, fully valid todo set.
func (w *WorkflowWithdrawSequencer) Resubmit(instanceID, newInstanceID string) (Instance, error) {
	if newInstanceID == "" {
		return Instance{}, ErrInvalidInstanceID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	src, ok := w.instances[instanceID]
	if !ok {
		return Instance{}, ErrUnknownInstance
	}
	switch src.inst.State {
	case StateSealed:
		return Instance{}, ErrInstanceSealed
	case StateCompleted:
		return Instance{}, ErrInstanceState
	}
	if src.inst.ResubmitCount >= maxResubmitRounds {
		return Instance{}, ErrResubmitLimit
	}
	if _, exists := w.instances[newInstanceID]; exists {
		return Instance{}, ErrInstanceExists
	}
	if src.inst.State != StateWithdrawn {
		return Instance{}, ErrInstanceState
	}

	childApprovers := append([]string(nil), src.inst.Approvers...)
	child := &instanceLedger{
		inst: Instance{
			InstanceID:       newInstanceID,
			InitiatorID:      src.inst.InitiatorID,
			Approvers:        childApprovers,
			State:            StateApproving,
			OriginInstanceID: instanceID,
			ResubmitCount:    src.inst.ResubmitCount + 1,
		},
		effective: ActionNone,
	}
	for _, approver := range childApprovers {
		child.todos = append(child.todos, pendingTodo{approverID: approver, valid: true})
	}

	src.inst.SuccessorID = newInstanceID
	w.instances[newInstanceID] = child
	return cloneInstance(child.inst), nil
}

// LinkHistory returns the direct predecessor/successor relations of an
// instance. The old side of a resubmit edge is marked origin/read-only; the
// new side is marked resubmitted.
func (w *WorkflowWithdrawSequencer) LinkHistory(instanceID string) ([]InstanceRef, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return nil, ErrUnknownInstance
	}

	refs := make([]InstanceRef, 0, 2)
	if led.inst.OriginInstanceID != "" {
		refs = append(refs, InstanceRef{
			InstanceID:    instanceID,
			Role:          RoleResubmitted,
			CounterpartID: led.inst.OriginInstanceID,
			ReadOnly:      false,
		})
	}
	if led.inst.SuccessorID != "" {
		refs = append(refs, InstanceRef{
			InstanceID:    instanceID,
			Role:          RoleOrigin,
			CounterpartID: led.inst.SuccessorID,
			ReadOnly:      true,
		})
	}
	return refs, nil
}

// ListPending returns the approver ids whose todos are still valid, in
// invitation order. Withdrawn/closed instances report no pending todos.
func (w *WorkflowWithdrawSequencer) ListPending(instanceID string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return nil, ErrUnknownInstance
	}
	pending := make([]string, 0, len(led.todos))
	for _, todo := range led.todos {
		if todo.valid {
			pending = append(pending, todo.approverID)
		}
	}
	return pending, nil
}

// ResolveConflict returns the unique effective winner action and the strongest
// losing action for the instance's ordering contest.
func (w *WorkflowWithdrawSequencer) ResolveConflict(instanceID string) (ConflictResolution, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return ConflictResolution{}, ErrUnknownInstance
	}

	resolution := ConflictResolution{
		InstanceID:   instanceID,
		Winner:       led.effective,
		EffectiveSeq: led.effectiveSeq,
	}
	var loser *actionEntry
	for _, entry := range led.actions {
		if !entry.applied && (loser == nil || orderLess(entry, loser)) {
			loser = entry
		}
	}
	if loser != nil {
		resolution.Loser = loser.kind
	}
	return resolution, nil
}

// GetSequence returns the number of actions registered on the instance so
// far (the registration/arrival ordinal counter).
func (w *WorkflowWithdrawSequencer) GetSequence(instanceID string) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return 0, ErrUnknownInstance
	}
	return led.regCount, nil
}

// ExplainState reports the current state, the effective action and its
// submit sequence together with every conflict record id.
func (w *WorkflowWithdrawSequencer) ExplainState(instanceID string) (StateExplanation, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return StateExplanation{}, ErrUnknownInstance
	}
	return StateExplanation{
		InstanceID:      instanceID,
		State:           led.inst.State,
		EffectiveAction: led.effective,
		EffectiveSeq:    led.effectiveSeq,
		Conflicts:       append([]string(nil), led.conflicts...),
	}, nil
}

// SealWithdrawn freezes a withdrawn instance. Afterwards withdraw, decision
// and resubmit all fail with ErrInstanceSealed.
func (w *WorkflowWithdrawSequencer) SealWithdrawn(instanceID string) (Instance, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	led, ok := w.instances[instanceID]
	if !ok {
		return Instance{}, ErrUnknownInstance
	}
	if led.inst.State != StateWithdrawn {
		return Instance{}, ErrInstanceState
	}
	led.inst.State = StateSealed
	return cloneInstance(led.inst), nil
}
