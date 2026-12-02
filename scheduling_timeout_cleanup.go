package task

import "errors"

var (
	errNotImplemented = errors.New("scheduling timeout cleanup: not implemented")

	ErrInvalidRun             = errors.New("invalid run")
	ErrRunExists              = errors.New("run already exists")
	ErrUnknownRun             = errors.New("run not found")
	ErrPlanBlocked            = errors.New("plan is blocked")
	ErrInvalidState           = errors.New("invalid run state")
	ErrNoPendingCleanup       = errors.New("no pending cleanup")
	ErrCleanupBudgetExhausted = errors.New("cleanup budget exhausted")
	ErrBadSnapshot            = errors.New("malformed snapshot")
)

// RunState is the lifecycle state of one scheduled run.
type RunState string

// Run lifecycle states.
const (
	RunRunning        RunState = "running"
	RunSoftTimedOut   RunState = "soft_timed_out"
	RunHardTimedOut   RunState = "hard_timed_out"
	RunPendingCleanup RunState = "pending_cleanup"
	RunCleaned        RunState = "cleaned"
	RunCompleted      RunState = "completed"
)

// CleanupState is the status of one cleanup job.
type CleanupState string

// Cleanup job statuses.
const (
	CleanupPending   CleanupState = "pending"
	CleanupExhausted CleanupState = "exhausted"
	CleanupDone      CleanupState = "done"
)

// Policy fixes the grace window and the independent cleanup budget.
type Policy struct {
	SoftGraceTicks int
	CleanupUnits   int
	CleanupBudget  int
}

// CleanupReport describes the cleanup job attached to a run.
type CleanupReport struct {
	RunID          string
	PlanID         string
	State          CleanupState
	SpentUnits     int
	BudgetUnits    int
	WorkUnits      int
	RemainingUnits int
}

// RunInfo is a read-only view of one run.
type RunInfo struct {
	RunID  string
	PlanID string
	State  RunState
	Dirty  bool
	Aborts int
}

type cleanupJob struct {
	Spent  int
	Work   int
	Budget int
	Units  int
	State  CleanupState
}

type runRecord struct {
	ID           string
	PlanID       string
	State        RunState
	Aborts       int
	SoftDeadline int
	Dirty        bool
	Released     bool
	Cleanup      *cleanupJob
}

type planRecord struct {
	Discarded int
	Tainted   bool
}

// SchedulingTimeoutCleanup owns scheduled runs, their timeouts and cleanups.
type SchedulingTimeoutCleanup struct {
	policy Policy
	clock  int
	runs   map[string]*runRecord
	plans  map[string]*planRecord
}

// NewSchedulingTimeoutCleanup builds an empty scheduler with the given policy.
func NewSchedulingTimeoutCleanup(policy Policy) *SchedulingTimeoutCleanup {
	return &SchedulingTimeoutCleanup{
		policy: policy,
		runs:   make(map[string]*runRecord),
		plans:  make(map[string]*planRecord),
	}
}

// StartRun starts one schedule point for a plan.
func (s *SchedulingTimeoutCleanup) StartRun(planID, runID string) error {
	return errNotImplemented
}

// SoftTimeout sends the cooperative abort signal and opens the fixed grace window.
func (s *SchedulingTimeoutCleanup) SoftTimeout(runID string) (RunState, error) {
	return "", errNotImplemented
}

// HardTimeout force-terminates a run and opens its cleanup job.
func (s *SchedulingTimeoutCleanup) HardTimeout(runID string) (RunState, error) {
	return "", errNotImplemented
}

// Tick advances the logical clock and force-terminates expired soft timeouts.
func (s *SchedulingTimeoutCleanup) Tick(ticks int) []string {
	return nil
}

// Complete records a normal finish without a cleanup job.
func (s *SchedulingTimeoutCleanup) Complete(runID string) (RunState, error) {
	return "", errNotImplemented
}

// Cleanup spends one unit of the independent cleanup budget.
func (s *SchedulingTimeoutCleanup) Cleanup(runID string) (CleanupReport, error) {
	return CleanupReport{}, errNotImplemented
}

// AwaitCleanup returns the cleanup job report.
func (s *SchedulingTimeoutCleanup) AwaitCleanup(runID string) (CleanupReport, error) {
	return CleanupReport{}, errNotImplemented
}

// ReleaseNext lifts cleanup blocking for a plan until the next settled cleanup.
func (s *SchedulingTimeoutCleanup) ReleaseNext(planID string) error {
	return errNotImplemented
}

// RunState returns the current state of a run.
func (s *SchedulingTimeoutCleanup) RunState(runID string) (RunState, error) {
	return "", errNotImplemented
}

// RunInfo returns a read-only run view.
func (s *SchedulingTimeoutCleanup) RunInfo(runID string) (RunInfo, error) {
	return RunInfo{}, errNotImplemented
}

// AbortSignals counts cooperative abort signals sent to a run.
func (s *SchedulingTimeoutCleanup) AbortSignals(runID string) int {
	return 0
}

// SubmitResult accepts a result only while the result window is open.
func (s *SchedulingTimeoutCleanup) SubmitResult(runID string, payload []byte) (bool, error) {
	return false, errNotImplemented
}

// DiscardedResults counts results dropped for a plan.
func (s *SchedulingTimeoutCleanup) DiscardedResults(planID string) int {
	return 0
}

// Cleanups lists runs whose cleanup job is not finished.
func (s *SchedulingTimeoutCleanup) Cleanups(planID string) []string {
	return nil
}

// Snapshot exports the scheduler state.
func (s *SchedulingTimeoutCleanup) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the scheduler state with an exported snapshot.
func (s *SchedulingTimeoutCleanup) Restore(data []byte) error {
	return errNotImplemented
}
