package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// WorkflowWithdrawSequencer isolates withdrawal, resubmission and decisions.
type WorkflowWithdrawSequencer struct {
	instances map[string]*instanceLedger
}

type instanceLedger struct{}

func NewWorkflowWithdrawSequencer() *WorkflowWithdrawSequencer {
	return nil
}

func (w *WorkflowWithdrawSequencer) StartInstance(instanceID, initiatorID string, approvers []string) (Instance, error) {
	return Instance{}, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) Withdraw(instanceID, initiatorID string, submitSeq int64) (WithdrawRecord, error) {
	return WithdrawRecord{}, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) Decide(instanceID, approverID, decision string, submitSeq int64) (DecisionRecord, error) {
	return DecisionRecord{}, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) Resubmit(instanceID, newInstanceID string) (Instance, error) {
	return Instance{}, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) LinkHistory(instanceID string) ([]InstanceRef, error) {
	return nil, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) ListPending(instanceID string) ([]string, error) {
	return nil, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) ResolveConflict(instanceID string) (ConflictResolution, error) {
	return ConflictResolution{}, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) GetSequence(instanceID string) (int64, error) {
	return 0, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) ExplainState(instanceID string) (StateExplanation, error) {
	return StateExplanation{}, errNotImplemented
}

func (w *WorkflowWithdrawSequencer) SealWithdrawn(instanceID string) (Instance, error) {
	return Instance{}, errNotImplemented
}
