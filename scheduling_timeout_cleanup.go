package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var (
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
	Order        int
	Dirty        bool
	Released     bool
	Cleanup      *cleanupJob
}

type planRecord struct {
	Discarded      int
	ReleasePending bool
	Tainted        bool
}

const snapshotVersion = 1

// SchedulingTimeoutCleanup owns scheduled runs, their timeouts and cleanups.
type SchedulingTimeoutCleanup struct {
	mu     sync.Mutex
	policy Policy
	clock  int
	seq    int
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
	s.mu.Lock()
	defer s.mu.Unlock()

	if planID == "" || runID == "" {
		return ErrInvalidRun
	}
	if _, exists := s.runs[runID]; exists {
		return ErrRunExists
	}

	plan := s.ensurePlan(planID)
	blockers := s.blockingRuns(planID)
	released := plan.ReleasePending

	// A manual release lifts cleanup-only blocking for exactly the next point.
	if len(blockers) > 0 {
		if !(released && s.cleanupOnly(blockers) && len(s.outstandingCleanups(planID)) > 0) {
			return ErrPlanBlocked
		}
	}

	plan.ReleasePending = false
	if released {
		plan.Tainted = true
	}

	s.seq++
	s.runs[runID] = &runRecord{
		ID:     runID,
		PlanID: planID,
		State:  RunRunning,
		Order:  s.seq,
		Dirty:  released,
	}
	return nil
}

// SoftTimeout sends the cooperative abort signal and opens the fixed grace window.
func (s *SchedulingTimeoutCleanup) SoftTimeout(runID string) (RunState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return "", ErrUnknownRun
	}
	if run.State != RunRunning {
		return run.State, ErrInvalidState
	}

	run.Aborts++
	run.State = RunSoftTimedOut
	run.SoftDeadline = s.clock + s.policy.SoftGraceTicks
	return run.State, nil
}

// HardTimeout force-terminates a run and opens its cleanup job.
func (s *SchedulingTimeoutCleanup) HardTimeout(runID string) (RunState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return "", ErrUnknownRun
	}
	if run.State != RunRunning && run.State != RunSoftTimedOut {
		return run.State, ErrInvalidState
	}

	s.forceHardTimeout(run)
	return run.State, nil
}

// Tick advances the logical clock and force-terminates expired soft timeouts.
func (s *SchedulingTimeoutCleanup) Tick(ticks int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if ticks > 0 {
		s.clock += ticks
	}

	expired := make([]*runRecord, 0)
	for _, run := range s.runs {
		if run.State == RunSoftTimedOut && s.clock >= run.SoftDeadline {
			expired = append(expired, run)
		}
	}
	sort.Slice(expired, func(i, j int) bool {
		return expired[i].Order < expired[j].Order
	})

	fired := make([]string, 0, len(expired))
	for _, run := range expired {
		s.forceHardTimeout(run)
		fired = append(fired, run.ID)
	}
	return fired
}

// Complete records a normal finish without a cleanup job.
func (s *SchedulingTimeoutCleanup) Complete(runID string) (RunState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return "", ErrUnknownRun
	}
	if run.State != RunRunning && run.State != RunSoftTimedOut {
		return run.State, ErrInvalidState
	}

	run.State = RunCompleted
	run.Cleanup = nil
	return run.State, nil
}

// Cleanup spends one unit of the independent cleanup budget and performs one
// unit of cleanup work per call.
func (s *SchedulingTimeoutCleanup) Cleanup(runID string) (CleanupReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return CleanupReport{}, ErrUnknownRun
	}
	job := run.Cleanup
	if job == nil {
		return CleanupReport{}, ErrInvalidState
	}

	// Finished jobs report the same completion without spending any budget.
	if job.State == CleanupDone {
		return cleanupReport(run), nil
	}
	// Exhausted jobs never spend or advance again, so repeated sweeping cannot
	// bypass the budget cap.
	if job.State == CleanupExhausted || job.Spent >= job.Budget {
		job.State = CleanupExhausted
		run.State = RunPendingCleanup
		return cleanupReport(run), ErrCleanupBudgetExhausted
	}

	job.Spent++
	job.Units++

	switch {
	case job.Units >= job.Work:
		job.State = CleanupDone
		run.State = RunCleaned
		return cleanupReport(run), nil
	case job.Spent >= job.Budget:
		job.State = CleanupExhausted
		run.State = RunPendingCleanup
		return cleanupReport(run), ErrCleanupBudgetExhausted
	default:
		job.State = CleanupPending
		run.State = RunPendingCleanup
		return cleanupReport(run), nil
	}
}

// AwaitCleanup returns the current cleanup job report without advancing it.
func (s *SchedulingTimeoutCleanup) AwaitCleanup(runID string) (CleanupReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return CleanupReport{}, ErrUnknownRun
	}
	if run.Cleanup == nil {
		return CleanupReport{}, ErrInvalidState
	}
	return cleanupReport(run), nil
}

// ReleaseNext lifts cleanup blocking for exactly the next schedule point.
func (s *SchedulingTimeoutCleanup) ReleaseNext(planID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if planID == "" {
		return ErrNoPendingCleanup
	}
	plan := s.plans[planID]
	if plan == nil {
		return ErrNoPendingCleanup
	}

	pending := s.outstandingCleanups(planID)
	if len(pending) == 0 {
		return ErrNoPendingCleanup
	}

	plan.ReleasePending = true
	for _, run := range pending {
		run.Released = true
	}
	return nil
}

// RunState returns the current state of a run.
func (s *SchedulingTimeoutCleanup) RunState(runID string) (RunState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return "", ErrUnknownRun
	}
	return run.State, nil
}

// RunInfo returns a read-only run view.
func (s *SchedulingTimeoutCleanup) RunInfo(runID string) (RunInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return RunInfo{}, ErrUnknownRun
	}
	return RunInfo{
		RunID:  run.ID,
		PlanID: run.PlanID,
		State:  run.State,
		Dirty:  run.Dirty,
		Aborts: run.Aborts,
	}, nil
}

// AbortSignals counts cooperative abort signals sent to a run.
func (s *SchedulingTimeoutCleanup) AbortSignals(runID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if run, ok := s.runs[runID]; ok {
		return run.Aborts
	}
	return 0
}

// SubmitResult accepts a result only while the result window is open.
func (s *SchedulingTimeoutCleanup) SubmitResult(runID string, payload []byte) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, ok := s.runs[runID]
	if !ok {
		return false, ErrUnknownRun
	}

	switch run.State {
	case RunRunning, RunSoftTimedOut:
		return true, nil
	default:
		s.ensurePlan(run.PlanID).Discarded++
		return false, nil
	}
}

// DiscardedResults counts results dropped for a plan.
func (s *SchedulingTimeoutCleanup) DiscardedResults(planID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if plan, ok := s.plans[planID]; ok {
		return plan.Discarded
	}
	return 0
}

// Cleanups lists runs whose cleanup job is not finished, in stable order.
func (s *SchedulingTimeoutCleanup) Cleanups(planID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	pending := s.outstandingCleanups(planID)
	ids := make([]string, 0, len(pending))
	for _, run := range pending {
		ids = append(ids, run.ID)
	}
	return ids
}

type snapshotData struct {
	Version int            `json:"version"`
	Clock   int            `json:"clock"`
	Seq     int            `json:"seq"`
	Policy  Policy         `json:"policy"`
	Plans   []planSnapshot `json:"plans"`
	Runs    []runSnapshot  `json:"runs"`
}

type planSnapshot struct {
	PlanID         string `json:"plan_id"`
	Discarded      int    `json:"discarded"`
	ReleasePending bool   `json:"release_pending"`
	Tainted        bool   `json:"tainted"`
}

type cleanupSnapshot struct {
	Spent  int          `json:"spent"`
	Work   int          `json:"work"`
	Budget int          `json:"budget"`
	Units  int          `json:"units"`
	State  CleanupState `json:"state"`
}

type runSnapshot struct {
	RunID        string           `json:"run_id"`
	PlanID       string           `json:"plan_id"`
	State        RunState         `json:"state"`
	Aborts       int              `json:"aborts"`
	SoftDeadline int              `json:"soft_deadline"`
	Order        int              `json:"order"`
	Dirty        bool             `json:"dirty"`
	Released     bool             `json:"released"`
	Cleanup      *cleanupSnapshot `json:"cleanup,omitempty"`
}

// Snapshot exports the scheduler state, cleanup progress, discard counts and
// the pending release marker as deterministic JSON.
func (s *SchedulingTimeoutCleanup) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := snapshotData{
		Version: snapshotVersion,
		Clock:   s.clock,
		Seq:     s.seq,
		Policy:  s.policy,
		Plans:   make([]planSnapshot, 0, len(s.plans)),
		Runs:    make([]runSnapshot, 0, len(s.runs)),
	}

	for planID, plan := range s.plans {
		snapshot.Plans = append(snapshot.Plans, planSnapshot{
			PlanID:         planID,
			Discarded:      plan.Discarded,
			ReleasePending: plan.ReleasePending,
			Tainted:        plan.Tainted,
		})
	}
	for _, run := range s.runs {
		item := runSnapshot{
			RunID:        run.ID,
			PlanID:       run.PlanID,
			State:        run.State,
			Aborts:       run.Aborts,
			SoftDeadline: run.SoftDeadline,
			Order:        run.Order,
			Dirty:        run.Dirty,
			Released:     run.Released,
		}
		if run.Cleanup != nil {
			item.Cleanup = &cleanupSnapshot{
				Spent:  run.Cleanup.Spent,
				Work:   run.Cleanup.Work,
				Budget: run.Cleanup.Budget,
				Units:  run.Cleanup.Units,
				State:  run.Cleanup.State,
			}
		}
		snapshot.Runs = append(snapshot.Runs, item)
	}

	sort.Slice(snapshot.Plans, func(i, j int) bool {
		return snapshot.Plans[i].PlanID < snapshot.Plans[j].PlanID
	})
	sort.Slice(snapshot.Runs, func(i, j int) bool {
		return snapshot.Runs[i].Order < snapshot.Runs[j].Order
	})

	return json.Marshal(snapshot)
}

// Restore replaces the scheduler state with an exported snapshot.
func (s *SchedulingTimeoutCleanup) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	plans := make(map[string]*planRecord, len(snapshot.Plans))
	for _, item := range snapshot.Plans {
		if item.PlanID == "" {
			return ErrBadSnapshot
		}
		if _, exists := plans[item.PlanID]; exists {
			return ErrBadSnapshot
		}
		plans[item.PlanID] = &planRecord{
			Discarded:      item.Discarded,
			ReleasePending: item.ReleasePending,
			Tainted:        item.Tainted,
		}
	}

	runs := make(map[string]*runRecord, len(snapshot.Runs))
	for _, item := range snapshot.Runs {
		if item.RunID == "" || item.PlanID == "" || !validRunState(item.State) {
			return ErrBadSnapshot
		}
		if _, exists := runs[item.RunID]; exists {
			return ErrBadSnapshot
		}

		run := &runRecord{
			ID:           item.RunID,
			PlanID:       item.PlanID,
			State:        item.State,
			Aborts:       item.Aborts,
			SoftDeadline: item.SoftDeadline,
			Order:        item.Order,
			Dirty:        item.Dirty,
			Released:     item.Released,
		}
		if item.Cleanup != nil {
			if !validCleanupState(item.Cleanup.State) {
				return ErrBadSnapshot
			}
			run.Cleanup = &cleanupJob{
				Spent:  item.Cleanup.Spent,
				Work:   item.Cleanup.Work,
				Budget: item.Cleanup.Budget,
				Units:  item.Cleanup.Units,
				State:  item.Cleanup.State,
			}
		}
		runs[run.ID] = run
		if _, ok := plans[run.PlanID]; !ok {
			plans[run.PlanID] = &planRecord{}
		}
	}

	s.policy = snapshot.Policy
	s.clock = snapshot.Clock
	s.seq = snapshot.Seq
	s.plans = plans
	s.runs = runs
	return nil
}

func validRunState(state RunState) bool {
	switch state {
	case RunRunning, RunSoftTimedOut, RunHardTimedOut, RunPendingCleanup, RunCleaned, RunCompleted:
		return true
	default:
		return false
	}
}

func validCleanupState(state CleanupState) bool {
	switch state {
	case CleanupPending, CleanupExhausted, CleanupDone:
		return true
	default:
		return false
	}
}

// ensurePlan returns the plan record, creating it on first use. The caller
// must hold s.mu.
func (s *SchedulingTimeoutCleanup) ensurePlan(planID string) *planRecord {
	plan := s.plans[planID]
	if plan == nil {
		plan = &planRecord{}
		s.plans[planID] = plan
	}
	return plan
}

// blockingRuns returns runs that still occupy the plan's schedule point,
// ordered by creation sequence. The caller must hold s.mu.
func (s *SchedulingTimeoutCleanup) blockingRuns(planID string) []*runRecord {
	blocking := make([]*runRecord, 0)
	for _, run := range s.runs {
		if run.PlanID != planID {
			continue
		}
		switch run.State {
		case RunRunning, RunSoftTimedOut, RunHardTimedOut, RunPendingCleanup:
			blocking = append(blocking, run)
		}
	}
	sort.Slice(blocking, func(i, j int) bool {
		return blocking[i].Order < blocking[j].Order
	})
	return blocking
}

// outstandingCleanups returns runs with an unfinished cleanup job for the
// plan, ordered by creation sequence. The caller must hold s.mu.
func (s *SchedulingTimeoutCleanup) outstandingCleanups(planID string) []*runRecord {
	pending := make([]*runRecord, 0)
	for _, run := range s.runs {
		if run.PlanID != planID {
			continue
		}
		if run.Cleanup != nil && run.Cleanup.State != CleanupDone {
			pending = append(pending, run)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].Order < pending[j].Order
	})
	return pending
}

// cleanupOnly reports whether every blocker is a cleanup-phase run. The
// caller must hold s.mu.
func (s *SchedulingTimeoutCleanup) cleanupOnly(runs []*runRecord) bool {
	for _, run := range runs {
		if run.State != RunHardTimedOut && run.State != RunPendingCleanup {
			return false
		}
	}
	return true
}

// forceHardTimeout transitions a live run to hard_timed_out and attaches a
// fresh cleanup job funded by the policy's independent budget. The caller
// must hold s.mu.
func (s *SchedulingTimeoutCleanup) forceHardTimeout(run *runRecord) {
	run.State = RunHardTimedOut
	run.Cleanup = &cleanupJob{
		Work:   s.policy.CleanupUnits,
		Budget: s.policy.CleanupBudget,
		State:  CleanupPending,
	}
}

func cleanupReport(run *runRecord) CleanupReport {
	job := run.Cleanup
	return CleanupReport{
		RunID:          run.ID,
		PlanID:         run.PlanID,
		State:          job.State,
		SpentUnits:     job.Spent,
		BudgetUnits:    job.Budget,
		WorkUnits:      job.Work,
		RemainingUnits: job.Work - job.Units,
	}
}
