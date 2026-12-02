package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrEmptyJoinID     = errors.New("join gate: empty join id")
	ErrEmptySuccessor  = errors.New("join gate: empty successor")
	ErrInvalidBranch   = errors.New("join gate: branch id and initiator are required")
	ErrTooFewBranches  = errors.New("join gate: too few parallel branches")
	ErrTooManyBranches = errors.New("join gate: too many parallel branches")
	ErrDuplicateBranch = errors.New("join gate: duplicate branch id")
	ErrJoinExists      = errors.New("join gate: join point already exists")
	ErrJoinNotFound    = errors.New("join gate: join point not found")
	ErrBranchNotFound  = errors.New("join gate: branch not found")
	ErrForkSealed      = errors.New("join gate: fork already sealed")
	ErrBranchStarted   = errors.New("join gate: branch already started")
	ErrNotInitiator    = errors.New("join gate: only the branch initiator may skip")
	ErrBranchSkipped   = errors.New("join gate: branch was skipped")
	ErrBranchFailed    = errors.New("join gate: branch failed")
	ErrJoinNotReady    = errors.New("join gate: not every branch arrived or was skipped")
	ErrAlreadyJoined   = errors.New("join gate: successor already advanced")
	ErrJoinFailed      = errors.New("join gate: fork failed")
	ErrJoinManual      = errors.New("join gate: fork handed to manual handling")
	ErrInvalidPolicy   = errors.New("join gate: unknown failure policy")
)

// Branch states.
const (
	BranchWaiting = "waiting"
	BranchRunning = "running"
	BranchArrived = "arrived"
	BranchSkipped = "skipped"
	BranchFailed  = "failed"
)

// Join point states.
const (
	JoinWaiting  = "waiting"
	JoinAdvanced = "advanced"
	JoinFailed   = "failed"
	JoinManual   = "manual"
)

// Failure policies.
const (
	PolicyAbort  = "abort"
	PolicyManual = "manual"
)

// MaxParallelBranches caps how many branches one fork may have.
const MaxParallelBranches = 8

// BranchSpec declares one parallel branch and who may skip it.
type BranchSpec struct {
	ID        string
	Initiator string
}

// BranchState is the observable state of one branch.
type BranchState struct {
	ID    string
	State string
	Actor string
}

// ForkState is the observable state of one fork and its join point.
type ForkState struct {
	JoinID    string
	Successor string
	JoinState string
	Sealed    bool
	Branches  []BranchState
}

// JoinResult is returned when the join gate is evaluated.
type JoinResult struct {
	JoinID    string
	Successor string
	Advanced  bool
	Arrived   int
	Skipped   int
}

// JoinExplanation describes why a join point is or is not ready.
type JoinExplanation struct {
	JoinID    string
	Successor string
	JoinState string
	Arrived   int
	Skipped   int
	Pending   int
	Failed    int
}

type branch struct {
	spec  BranchSpec
	state string
	actor string
}

type forkState struct {
	joinID    string
	successor string
	joinState string
	sealed    bool
	branches  []*branch
	index     map[string]*branch
}

// WorkflowJoinGate gates the single successor of a parallel fork.
type WorkflowJoinGate struct {
	forks map[string]*forkState
}

// NewWorkflowJoinGate creates an empty join gate.
func NewWorkflowJoinGate() *WorkflowJoinGate {
	return &WorkflowJoinGate{forks: make(map[string]*forkState)}
}

// Fork opens a parallel fork with a fixed branch set and one successor.
func (g *WorkflowJoinGate) Fork(joinID, successor string, branches []BranchSpec) (ForkState, error) {
	return ForkState{}, errNotImplemented
}

// StartBranch marks one branch as running.
func (g *WorkflowJoinGate) StartBranch(joinID, branchID string) error {
	return errNotImplemented
}

// Arrive records one branch arrival.
func (g *WorkflowJoinGate) Arrive(joinID, branchID string) (BranchState, error) {
	return BranchState{}, errNotImplemented
}

// SkipBranch records an explicit skip before the branch starts.
func (g *WorkflowJoinGate) SkipBranch(joinID, branchID, initiator string) error {
	return errNotImplemented
}

// Join advances the single successor when every branch arrived or was skipped.
func (g *WorkflowJoinGate) Join(joinID string) (JoinResult, error) {
	return JoinResult{}, errNotImplemented
}

// GetBranchStates returns every branch of one fork in declaration order.
func (g *WorkflowJoinGate) GetBranchStates(joinID string) []BranchState {
	return nil
}

// FailBranch handles one failed branch according to the failure policy.
func (g *WorkflowJoinGate) FailBranch(joinID, branchID, policy string) (string, error) {
	return "", errNotImplemented
}

// ExplainJoin reports the counts behind the current join verdict.
func (g *WorkflowJoinGate) ExplainJoin(joinID string) (JoinExplanation, error) {
	return JoinExplanation{}, errNotImplemented
}

// SealFork freezes the branch set of one fork.
func (g *WorkflowJoinGate) SealFork(joinID string) error {
	return errNotImplemented
}

// JoinState returns the current state of one join point.
func (g *WorkflowJoinGate) JoinState(joinID string) (string, bool) {
	return "", false
}
