package task

import "errors"

var (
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
	if joinID == "" {
		return ForkState{}, ErrEmptyJoinID
	}
	if successor == "" {
		return ForkState{}, ErrEmptySuccessor
	}
	if len(branches) < 2 {
		return ForkState{}, ErrTooFewBranches
	}
	if len(branches) > MaxParallelBranches {
		return ForkState{}, ErrTooManyBranches
	}
	seen := make(map[string]bool, len(branches))
	for _, spec := range branches {
		if spec.ID == "" || spec.Initiator == "" {
			return ForkState{}, ErrInvalidBranch
		}
		if seen[spec.ID] {
			return ForkState{}, ErrDuplicateBranch
		}
		seen[spec.ID] = true
	}
	if _, exists := g.forks[joinID]; exists {
		return ForkState{}, ErrJoinExists
	}
	fork := &forkState{
		joinID:    joinID,
		successor: successor,
		joinState: JoinWaiting,
		index:     make(map[string]*branch, len(branches)),
	}
	for _, spec := range branches {
		b := &branch{spec: spec, state: BranchWaiting}
		fork.branches = append(fork.branches, b)
		fork.index[spec.ID] = b
	}
	g.forks[joinID] = fork
	return fork.snapshot(), nil
}

// StartBranch marks one branch as running.
func (g *WorkflowJoinGate) StartBranch(joinID, branchID string) error {
	b, err := g.branch(joinID, branchID)
	if err != nil {
		return err
	}
	switch b.state {
	case BranchWaiting:
		b.state = BranchRunning
		return nil
	case BranchSkipped:
		return ErrBranchSkipped
	case BranchFailed:
		return ErrBranchFailed
	default:
		return ErrBranchStarted
	}
}

// Arrive records one branch arrival.
func (g *WorkflowJoinGate) Arrive(joinID, branchID string) (BranchState, error) {
	fork, err := g.fork(joinID)
	if err != nil {
		return BranchState{}, err
	}
	b, ok := fork.index[branchID]
	if !ok {
		return BranchState{}, ErrBranchNotFound
	}
	if fork.sealed {
		return BranchState{}, ErrForkSealed
	}
	if fork.joinState == JoinAdvanced {
		return BranchState{}, ErrAlreadyJoined
	}
	switch b.state {
	case BranchArrived:
		return b.snapshot(), nil
	case BranchSkipped:
		return BranchState{}, ErrBranchSkipped
	case BranchFailed:
		return BranchState{}, ErrBranchFailed
	}
	b.state = BranchArrived
	b.actor = b.spec.Initiator
	return b.snapshot(), nil
}

// SkipBranch records an explicit skip before the branch starts.
func (g *WorkflowJoinGate) SkipBranch(joinID, branchID, initiator string) error {
	b, err := g.branch(joinID, branchID)
	if err != nil {
		return err
	}
	if b.state != BranchWaiting {
		return ErrBranchStarted
	}
	if b.spec.Initiator != initiator {
		return ErrNotInitiator
	}
	b.state = BranchSkipped
	b.actor = initiator
	return nil
}

// Join advances the single successor when every branch arrived or was skipped.
func (g *WorkflowJoinGate) Join(joinID string) (JoinResult, error) {
	fork, err := g.fork(joinID)
	if err != nil {
		return JoinResult{}, err
	}
	switch fork.joinState {
	case JoinAdvanced:
		return JoinResult{}, ErrAlreadyJoined
	case JoinFailed:
		return JoinResult{}, ErrJoinFailed
	case JoinManual:
		return JoinResult{}, ErrJoinManual
	}
	arrived, skipped := 0, 0
	for _, b := range fork.branches {
		switch b.state {
		case BranchArrived:
			arrived++
		case BranchSkipped:
			skipped++
		default:
			return JoinResult{}, ErrJoinNotReady
		}
	}
	fork.joinState = JoinAdvanced
	return JoinResult{
		JoinID:    fork.joinID,
		Successor: fork.successor,
		Advanced:  true,
		Arrived:   arrived,
		Skipped:   skipped,
	}, nil
}

// GetBranchStates returns every branch of one fork in declaration order.
func (g *WorkflowJoinGate) GetBranchStates(joinID string) []BranchState {
	fork, ok := g.forks[joinID]
	if !ok {
		return nil
	}
	states := make([]BranchState, 0, len(fork.branches))
	for _, b := range fork.branches {
		states = append(states, b.snapshot())
	}
	return states
}

// FailBranch handles one failed branch according to the failure policy.
func (g *WorkflowJoinGate) FailBranch(joinID, branchID, policy string) (string, error) {
	if policy != PolicyAbort && policy != PolicyManual {
		return "", ErrInvalidPolicy
	}
	fork, err := g.fork(joinID)
	if err != nil {
		return "", err
	}
	b, ok := fork.index[branchID]
	if !ok {
		return "", ErrBranchNotFound
	}
	switch b.state {
	case BranchSkipped:
		return "", ErrBranchSkipped
	case BranchArrived:
		return "", ErrBranchFailed
	}
	if b.state != BranchFailed {
		b.state = BranchFailed
	}
	if policy == PolicyAbort {
		fork.joinState = JoinFailed
	} else {
		fork.joinState = JoinManual
	}
	return fork.joinState, nil
}

// ExplainJoin reports the counts behind the current join verdict.
func (g *WorkflowJoinGate) ExplainJoin(joinID string) (JoinExplanation, error) {
	fork, err := g.fork(joinID)
	if err != nil {
		return JoinExplanation{}, err
	}
	explanation := JoinExplanation{
		JoinID:    fork.joinID,
		Successor: fork.successor,
		JoinState: fork.joinState,
	}
	for _, b := range fork.branches {
		switch b.state {
		case BranchArrived:
			explanation.Arrived++
		case BranchSkipped:
			explanation.Skipped++
		case BranchFailed:
			explanation.Failed++
		default:
			explanation.Pending++
		}
	}
	return explanation, nil
}

// SealFork freezes the branch set of one fork.
func (g *WorkflowJoinGate) SealFork(joinID string) error {
	fork, err := g.fork(joinID)
	if err != nil {
		return err
	}
	if fork.sealed {
		return ErrForkSealed
	}
	fork.sealed = true
	return nil
}

// JoinState returns the current state of one join point.
func (g *WorkflowJoinGate) JoinState(joinID string) (string, bool) {
	fork, ok := g.forks[joinID]
	if !ok {
		return "", false
	}
	return fork.joinState, true
}

func (g *WorkflowJoinGate) fork(joinID string) (*forkState, error) {
	fork, ok := g.forks[joinID]
	if !ok {
		return nil, ErrJoinNotFound
	}
	return fork, nil
}

func (g *WorkflowJoinGate) branch(joinID, branchID string) (*branch, error) {
	fork, err := g.fork(joinID)
	if err != nil {
		return nil, err
	}
	b, ok := fork.index[branchID]
	if !ok {
		return nil, ErrBranchNotFound
	}
	return b, nil
}

func (b *branch) snapshot() BranchState {
	return BranchState{ID: b.spec.ID, State: b.state, Actor: b.actor}
}

func (f *forkState) snapshot() ForkState {
	state := ForkState{
		JoinID:    f.joinID,
		Successor: f.successor,
		JoinState: f.joinState,
		Sealed:    f.sealed,
		Branches:  make([]BranchState, 0, len(f.branches)),
	}
	for _, b := range f.branches {
		state.Branches = append(state.Branches, b.snapshot())
	}
	return state
}
