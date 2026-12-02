package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRunID     = errors.New("run id must not be empty")
	ErrInvalidStepID    = errors.New("step id must not be empty")
	ErrEmptyPlan        = errors.New("plan must contain at least one step")
	ErrDuplicateStep    = errors.New("duplicate step id")
	ErrUnknownStep      = errors.New("unknown step")
	ErrUnknownRun       = errors.New("unknown run")
	ErrRunExists        = errors.New("run already planned")
	ErrCycleDetected    = errors.New("dependency cycle detected")
	ErrGraphPinned      = errors.New("dependency graph already pinned")
	ErrGraphNotPinned   = errors.New("dependency graph not pinned")
	ErrStepState        = errors.New("step is not in a runnable state")
	ErrUpstreamNotReady = errors.New("upstream steps are not completed")
	ErrRunFinished      = errors.New("run already finished")
	ErrFinishIncomplete = errors.New("run has non-terminal steps")
	ErrNoCompletedStep  = errors.New("run requires at least one completed step")
	ErrInvalidSnapshot  = errors.New("invalid run snapshot")
)

const (
	PhasePending  = "pending"
	PhaseRunning  = "running"
	PhaseDone     = "done"
	PhaseFailed   = "failed"
	PhaseSkipped  = "skipped"
	PhaseDegraded = "degraded"
	PhaseBlocked  = "blocked"

	SkipCauseCondition  = "condition"
	SkipCauseDependency = "dependency"
)

// StepSpec declares one step and the steps it directly depends on.
type StepSpec struct {
	StepID string
	Deps   []string
}

// DependencyEdge is one pinned dependency edge, pointing from a step to its
// direct downstream step.
type DependencyEdge struct {
	From string
	To   string
}

// StepState is the observable state of one step inside a run.
type StepState struct {
	StepID    string
	Phase     string
	SkipCause string
	Degraded  bool
	Tolerated bool
	Executed  bool
	Reason    string
}

// RunPlan is the plan of one run, with the dependency graph pinned or not.
type RunPlan struct {
	RunID        string
	Steps        []StepState
	Edges        []DependencyEdge
	Pinned       bool
	GraphVersion int64
	Finished     bool
}

// GraphPin describes the dependency graph captured when the run starts.
type GraphPin struct {
	RunID        string
	GraphVersion int64
	StepCount    int
	EdgeCount    int
}

// RunSummary is the outcome of finishing a run.
type RunSummary struct {
	RunID    string
	Done     int
	Skipped  int
	Degraded int
	Blocked  int
	Success  bool
}

// SchedulingDependencySkip tracks pinned dependency graphs, step phases,
// skip propagation and run finalisation.
type SchedulingDependencySkip struct {
	runs map[string]*runLedger
}

type runLedger struct{}

func NewSchedulingDependencySkip() *SchedulingDependencySkip {
	return nil
}

func (s *SchedulingDependencySkip) PlanRun(runID string, steps []StepSpec) (RunPlan, error) {
	return RunPlan{}, errNotImplemented
}

func (s *SchedulingDependencySkip) PinGraph(runID string) (GraphPin, error) {
	return GraphPin{}, errNotImplemented
}

func (s *SchedulingDependencySkip) RunStep(runID, stepID string) (StepState, error) {
	return StepState{}, errNotImplemented
}

func (s *SchedulingDependencySkip) FailStep(runID, stepID, reason string) (StepState, error) {
	return StepState{}, errNotImplemented
}

func (s *SchedulingDependencySkip) SkipStep(runID, stepID, reason string) (StepState, error) {
	return StepState{}, errNotImplemented
}

func (s *SchedulingDependencySkip) TolerateFailure(runID, stepID string) (StepState, error) {
	return StepState{}, errNotImplemented
}

func (s *SchedulingDependencySkip) BlockDownstream(runID, stepID string) ([]StepState, error) {
	return nil, errNotImplemented
}

func (s *SchedulingDependencySkip) FinishRun(runID string) (RunSummary, error) {
	return RunSummary{}, errNotImplemented
}

func (s *SchedulingDependencySkip) StepStates(runID string) ([]StepState, error) {
	return nil, errNotImplemented
}

func (s *SchedulingDependencySkip) Snapshot(runID string) ([]byte, error) {
	return nil, errNotImplemented
}

func (s *SchedulingDependencySkip) Restore(data []byte) (string, error) {
	return "", errNotImplemented
}
