package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBranch    = errors.New("branch id must not be empty")
	ErrBranchExists     = errors.New("branch already registered")
	ErrUnknownBranch    = errors.New("branch is not registered")
	ErrInvalidCondition = errors.New("condition field, operator or version is invalid")
	ErrVersionNotFound  = errors.New("condition version has no rules")
	ErrInvalidInstance  = errors.New("instance id must not be empty")
	ErrNoMatch          = errors.New("no branch condition matched")
	ErrAmbiguous        = errors.New("more than one branch condition matched")
	ErrNotEvaluated     = errors.New("instance has no pending evaluation")
	ErrNotFrozen        = errors.New("instance has no frozen branch")
	ErrAlreadyFrozen    = errors.New("instance already has a frozen branch")
	ErrSameBranch       = errors.New("new branch equals the frozen branch")
	ErrSealed           = errors.New("branch snapshot is sealed")
	ErrUnknownInstance  = errors.New("instance not found")
	ErrNotAmbiguous     = errors.New("pending evaluation is not ambiguous")
)

// BranchCondition is one rule row of one condition version.
type BranchCondition struct {
	Version  int
	BranchID string
	Field    string
	Op       string
	Value    int64
}

// FormData is the submitted business form.
type FormData map[string]int64

// Evaluation is the outcome of evaluating one instance against a version.
type Evaluation struct {
	InstanceID string
	Version    int
	Candidates []string
	Selected   string
	NoMatch    bool
	Ambiguous  bool
	Frozen     bool
}

// FrozenBranch is the immutable branch snapshot of one instance.
type FrozenBranch struct {
	InstanceID       string
	BranchID         string
	ConditionVersion int
	InputDigest      string
	FrozenAt         int64
	Sealed           bool
	Revision         int
}

// SubmitResult is the outcome of a submit that froze a branch.
type SubmitResult struct {
	Frozen     FrozenBranch
	Candidates []string
}

// RejectReport records why a ticket was refused.
type RejectReport struct {
	InstanceID string
	Reason     string
	Candidates []string
}

// EvalExplanation explains which rule selected the frozen branch.
type EvalExplanation struct {
	InstanceID       string
	BranchID         string
	ConditionVersion int
	Field            string
	Op               string
	Value            int64
	InputDigest      string
}

// WorkflowBranchSnapshotter evaluates branch conditions once and freezes the
// result per workflow instance.
type WorkflowBranchSnapshotter struct {
}

// NewWorkflowBranchSnapshotter builds an empty snapshotter.
func NewWorkflowBranchSnapshotter() *WorkflowBranchSnapshotter {
	return nil
}

// RegisterBranch adds one approval branch.
func (s *WorkflowBranchSnapshotter) RegisterBranch(id, name string, level int) error {
	return errNotImplemented
}

// RegisterCondition adds one rule row to a condition version.
func (s *WorkflowBranchSnapshotter) RegisterCondition(c BranchCondition) error {
	return errNotImplemented
}

// ListCandidates lists the branches whose conditions match a form.
func (s *WorkflowBranchSnapshotter) ListCandidates(version int, form FormData) ([]string, error) {
	return nil, errNotImplemented
}

// EvaluateBranch evaluates one instance and keeps the result pending.
func (s *WorkflowBranchSnapshotter) EvaluateBranch(instanceID string, form FormData, version int) (Evaluation, error) {
	return Evaluation{}, errNotImplemented
}

// FreezeBranch freezes the pending evaluation of one instance.
func (s *WorkflowBranchSnapshotter) FreezeBranch(instanceID string, at int64) (FrozenBranch, error) {
	return FrozenBranch{}, errNotImplemented
}

// Submit evaluates and freezes one instance in one atomic step.
func (s *WorkflowBranchSnapshotter) Submit(instanceID string, form FormData, version int, at int64) (SubmitResult, error) {
	return SubmitResult{}, errNotImplemented
}

// GetFrozen returns the frozen branch of one instance.
func (s *WorkflowBranchSnapshotter) GetFrozen(instanceID string) (FrozenBranch, error) {
	return FrozenBranch{}, errNotImplemented
}

// AmendForm applies a form amendment without changing the frozen branch.
func (s *WorkflowBranchSnapshotter) AmendForm(instanceID string, form FormData) (FrozenBranch, error) {
	return FrozenBranch{}, errNotImplemented
}

// ChangeBranch generates a new instance with an explicitly chosen branch.
func (s *WorkflowBranchSnapshotter) ChangeBranch(instanceID, newBranchID string, at int64) (FrozenBranch, error) {
	return FrozenBranch{}, errNotImplemented
}

// ExplainEval explains which rule produced the frozen branch.
func (s *WorkflowBranchSnapshotter) ExplainEval(instanceID string) (EvalExplanation, error) {
	return EvalExplanation{}, errNotImplemented
}

// RejectAmbiguous refuses a ticket whose pending evaluation is ambiguous.
func (s *WorkflowBranchSnapshotter) RejectAmbiguous(instanceID string) (RejectReport, error) {
	return RejectReport{}, errNotImplemented
}

// SealBranch seals the frozen branch snapshot.
func (s *WorkflowBranchSnapshotter) SealBranch(instanceID string, at int64) (FrozenBranch, error) {
	return FrozenBranch{}, errNotImplemented
}

// InstanceState reports the lifecycle state of one instance.
func (s *WorkflowBranchSnapshotter) InstanceState(instanceID string) (string, error) {
	return "", errNotImplemented
}

// FormDigest returns the frozen input digest of one instance.
func (s *WorkflowBranchSnapshotter) FormDigest(instanceID string) (string, error) {
	return "", errNotImplemented
}
