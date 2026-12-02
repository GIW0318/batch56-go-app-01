package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

const (
	snapshotFormat  = "gsb/batch56-go-app-scheduler-04/scheduling-dependency-skip"
	snapshotVersion = 1
)

// SchedulingDependencySkip tracks pinned dependency graphs, step phases,
// skip propagation and run finalisation.
type SchedulingDependencySkip struct {
	mu   sync.Mutex
	runs map[string]*runLedger
}

// runLedger holds the plan declaration order, the pinned edge set and the
// mutable step records for one run. Replanning a run is rejected once it
// exists, so the captured graph stays stable for the run's lifetime.
type runLedger struct {
	runID        string
	order        []string
	steps        map[string]*stepRecord
	edges        []DependencyEdge
	downstream   map[string][]string
	upstream     map[string][]string
	pinned       bool
	graphVersion int64
	finished     bool
}

type stepRecord struct {
	state         StepState
	degradeSource string
}

type snapshotFile struct {
	Format       string           `json:"format"`
	Version      int              `json:"version"`
	RunID        string           `json:"run_id"`
	Order        []string         `json:"order"`
	Pinned       bool             `json:"pinned"`
	GraphVersion int64            `json:"graph_version"`
	Finished     bool             `json:"finished"`
	Edges        []DependencyEdge `json:"edges"`
	Steps        []snapshotStep   `json:"steps"`
}

type snapshotStep struct {
	State         StepState `json:"state"`
	DegradeSource string    `json:"degrade_source,omitempty"`
}

// NewSchedulingDependencySkip creates an empty scheduler registry.
func NewSchedulingDependencySkip() *SchedulingDependencySkip {
	return &SchedulingDependencySkip{runs: make(map[string]*runLedger)}
}

// PlanRun validates and registers a new run plan. All validation completes
// before any state is stored, so a rejected plan leaves no trace.
func (s *SchedulingDependencySkip) PlanRun(runID string, steps []StepSpec) (RunPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if runID == "" {
		return RunPlan{}, ErrInvalidRunID
	}
	if s.runs == nil {
		s.runs = make(map[string]*runLedger)
	}
	if existing, ok := s.runs[runID]; ok {
		if existing.pinned {
			return RunPlan{}, ErrGraphPinned
		}
		return RunPlan{}, ErrRunExists
	}
	if len(steps) == 0 {
		return RunPlan{}, ErrEmptyPlan
	}

	order := make([]string, 0, len(steps))
	declared := make(map[string]struct{}, len(steps))
	for _, spec := range steps {
		if spec.StepID == "" {
			return RunPlan{}, ErrInvalidStepID
		}
		if _, duplicate := declared[spec.StepID]; duplicate {
			return RunPlan{}, ErrDuplicateStep
		}
		declared[spec.StepID] = struct{}{}
		order = append(order, spec.StepID)
	}

	edges := make([]DependencyEdge, 0)
	downstream := make(map[string][]string)
	upstream := make(map[string][]string)
	for _, spec := range steps {
		for _, depID := range spec.Deps {
			if _, ok := declared[depID]; !ok {
				return RunPlan{}, ErrUnknownStep
			}
			// The edge points from the dependency (upstream) to the step
			// that depends on it (downstream).
			edges = append(edges, DependencyEdge{From: depID, To: spec.StepID})
			downstream[depID] = append(downstream[depID], spec.StepID)
			upstream[spec.StepID] = append(upstream[spec.StepID], depID)
		}
	}

	if err := detectDependencyCycle(order, downstream); err != nil {
		return RunPlan{}, err
	}

	run := &runLedger{
		runID:      runID,
		order:      order,
		steps:      make(map[string]*stepRecord, len(order)),
		edges:      edges,
		downstream: downstream,
		upstream:   upstream,
	}
	planSteps := make([]StepState, 0, len(order))
	for _, stepID := range order {
		state := StepState{StepID: stepID, Phase: PhasePending}
		run.steps[stepID] = &stepRecord{state: state}
		planSteps = append(planSteps, state)
	}
	s.runs[runID] = run

	return RunPlan{
		RunID:  runID,
		Steps:  planSteps,
		Edges:  append([]DependencyEdge(nil), edges...),
		Pinned: false,
	}, nil
}

// detectDependencyCycle runs depth-first coloring over the dependency
// adjacency and reports ErrCycleDetected on any back edge.
func detectDependencyCycle(order []string, downstream map[string][]string) error {
	const (
		unvisited = iota
		visiting
		visited
	)
	color := make(map[string]int, len(order))
	var visit func(string) bool
	visit = func(stepID string) bool {
		color[stepID] = visiting
		for _, next := range downstream[stepID] {
			switch color[next] {
			case visiting:
				return true
			case unvisited:
				if visit(next) {
					return true
				}
			}
		}
		color[stepID] = visited
		return false
	}
	for _, stepID := range order {
		if color[stepID] == unvisited && visit(stepID) {
			return ErrCycleDetected
		}
	}
	return nil
}

// PinGraph freezes the plan's steps and edges as the run's dependency graph.
// A run can only be pinned once.
func (s *SchedulingDependencySkip) PinGraph(runID string) (GraphPin, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return GraphPin{}, err
	}
	if run.pinned {
		return GraphPin{}, ErrGraphPinned
	}
	run.pinned = true
	run.graphVersion = 1
	return GraphPin{
		RunID:        runID,
		GraphVersion: run.graphVersion,
		StepCount:    len(run.order),
		EdgeCount:    len(run.edges),
	}, nil
}

// RunStep advances one step to done exactly once. The readiness check and
// phase transition happen inside the scheduler critical section, so
// concurrent callers can only observe a single execution.
func (s *SchedulingDependencySkip) RunStep(runID, stepID string) (StepState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return StepState{}, err
	}
	if run.finished {
		return StepState{}, ErrRunFinished
	}
	if !run.pinned {
		return StepState{}, ErrGraphNotPinned
	}
	record, ok := run.steps[stepID]
	if !ok {
		return StepState{}, ErrUnknownStep
	}

	switch record.state.Phase {
	case PhasePending:
		// Fresh step: normal execution path.
	case PhaseDegraded:
		// A propagation-marked downstream still executes in degraded
		// mode; the tolerated failure source is a terminal degraded state.
		if record.state.Tolerated {
			return StepState{}, ErrStepState
		}
	default:
		return StepState{}, ErrStepState
	}

	if !run.upstreamReady(stepID) {
		return StepState{}, ErrUpstreamNotReady
	}

	record.state.Phase = PhaseDone
	record.state.Executed = true
	return record.state, nil
}

// upstreamReady reports whether every direct upstream has reached a resolved
// outcome that permits the step to advance. A tolerated failure is accepted
// as a degraded upstream; a degradation marker that has not run yet is still
// waiting for execution.
func (r *runLedger) upstreamReady(stepID string) bool {
	for _, depID := range r.upstream[stepID] {
		upstream := r.steps[depID]
		switch upstream.state.Phase {
		case PhaseDone:
			continue
		case PhaseDegraded:
			if upstream.state.Tolerated {
				continue
			}
		}
		return false
	}
	return true
}

// FailStep records a failure for a pending or degradation-marked step and
// preserves the reason. Already-failed steps cannot be reported again.
func (s *SchedulingDependencySkip) FailStep(runID, stepID, reason string) (StepState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return StepState{}, err
	}
	if run.finished {
		return StepState{}, ErrRunFinished
	}
	record, ok := run.steps[stepID]
	if !ok {
		return StepState{}, ErrUnknownStep
	}

	switch record.state.Phase {
	case PhasePending, PhaseDegraded:
	default:
		return StepState{}, ErrStepState
	}

	record.state.Phase = PhaseFailed
	record.state.Reason = reason
	record.state.Executed = false
	record.state.Degraded = false
	record.state.Tolerated = false
	return record.state, nil
}

// SkipStep applies a condition skip to a pending step and propagates the
// dependency skip to every transitive downstream along the pinned edges.
func (s *SchedulingDependencySkip) SkipStep(runID, stepID, reason string) (StepState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return StepState{}, err
	}
	if run.finished {
		return StepState{}, ErrRunFinished
	}
	record, ok := run.steps[stepID]
	if !ok {
		return StepState{}, ErrUnknownStep
	}
	if record.state.Phase != PhasePending {
		return StepState{}, ErrStepState
	}

	record.state.Phase = PhaseSkipped
	record.state.SkipCause = SkipCauseCondition
	record.state.Reason = reason
	record.state.Executed = false
	record.state.Degraded = false
	record.state.Tolerated = false

	visited := map[string]bool{stepID: true}
	queue := append([]string(nil), run.downstream[stepID]...)
	for len(queue) > 0 {
		nextID := queue[0]
		queue = queue[1:]
		if visited[nextID] {
			continue
		}
		visited[nextID] = true

		down := run.steps[nextID]
		down.state.Phase = PhaseSkipped
		down.state.SkipCause = SkipCauseDependency
		down.state.Executed = false
		down.state.Degraded = false
		down.state.Tolerated = false
		if reason == "" {
			down.state.Reason = "upstream " + stepID + " skipped"
		} else {
			down.state.Reason = "upstream " + stepID + " skipped: " + reason
		}
		queue = append(queue, run.downstream[nextID]...)
	}

	return record.state, nil
}

// TolerateFailure accepts one failed, unhandled step as degraded and marks
// only its direct downstream as degradation-marked. Deeper layers stay
// pending and advance through the normal ordered path.
func (s *SchedulingDependencySkip) TolerateFailure(runID, stepID string) (StepState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return StepState{}, err
	}
	if run.finished {
		return StepState{}, ErrRunFinished
	}
	record, ok := run.steps[stepID]
	if !ok {
		return StepState{}, ErrUnknownStep
	}
	if record.state.Phase != PhaseFailed || record.state.Tolerated {
		return StepState{}, ErrStepState
	}

	record.state.Phase = PhaseDegraded
	record.state.Tolerated = true
	record.state.Degraded = true

	for _, directDown := range run.downstream[stepID] {
		down := run.steps[directDown]
		if down.state.Phase != PhasePending {
			continue
		}
		down.state.Phase = PhaseDegraded
		down.state.Degraded = true
		down.state.Tolerated = false
		down.degradeSource = stepID
	}

	return record.state, nil
}

// BlockDownstream blocks the source step together with every transitive
// downstream. Blocking is a terminal containment phase, not a failure, and
// blocked steps never execute or accept advancement.
func (s *SchedulingDependencySkip) BlockDownstream(runID, stepID string) ([]StepState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return nil, err
	}
	if run.finished {
		return nil, ErrRunFinished
	}
	if _, ok := run.steps[stepID]; !ok {
		return nil, ErrUnknownStep
	}

	affected := run.blockClosure(stepID)
	states := make([]StepState, 0, len(affected))
	for _, affectedID := range affected {
		record := run.steps[affectedID]
		record.state.Phase = PhaseBlocked
		record.state.Executed = false
		record.state.Degraded = false
		record.state.Tolerated = false
		states = append(states, record.state)
	}
	return states, nil
}

// blockClosure returns the source first followed by a breadth-first walk of
// all reachable downstream steps along the pinned edges.
func (r *runLedger) blockClosure(stepID string) []string {
	visited := map[string]bool{stepID: true}
	closure := []string{stepID}
	queue := []string{stepID}
	for len(queue) > 0 {
		nextID := queue[0]
		queue = queue[1:]
		for _, downstreamID := range r.downstream[nextID] {
			if visited[downstreamID] {
				continue
			}
			visited[downstreamID] = true
			closure = append(closure, downstreamID)
			queue = append(queue, downstreamID)
		}
	}
	return closure
}

// FinishRun verifies the graph is pinned and every step is in a terminal
// phase, requires at least one completed step, counts final phases and
// freezes the run.
func (s *SchedulingDependencySkip) FinishRun(runID string) (RunSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return RunSummary{}, err
	}
	if run.finished {
		return RunSummary{}, ErrRunFinished
	}
	if !run.pinned {
		return RunSummary{}, ErrFinishIncomplete
	}

	summary := RunSummary{RunID: runID}
	for _, stepID := range run.order {
		switch run.steps[stepID].state.Phase {
		case PhaseDone:
			summary.Done++
		case PhaseSkipped:
			summary.Skipped++
		case PhaseDegraded:
			summary.Degraded++
		case PhaseBlocked:
			summary.Blocked++
		default:
			return RunSummary{}, ErrFinishIncomplete
		}
	}

	if summary.Done == 0 {
		return RunSummary{}, ErrNoCompletedStep
	}
	summary.Success = summary.Blocked == 0
	run.finished = true
	return summary, nil
}

// StepStates returns copies of every step state in plan declaration order.
func (s *SchedulingDependencySkip) StepStates(runID string) ([]StepState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return nil, err
	}
	states := make([]StepState, 0, len(run.order))
	for _, stepID := range run.order {
		states = append(states, run.steps[stepID].state)
	}
	return states, nil
}

// Snapshot serialises the pinned graph, declaration order and every step
// state, including the internal degradation source.
func (s *SchedulingDependencySkip) Snapshot(runID string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	run, err := s.runLocked(runID)
	if err != nil {
		return nil, err
	}

	payload := snapshotFile{
		Format:       snapshotFormat,
		Version:      snapshotVersion,
		RunID:        run.runID,
		Order:        append([]string(nil), run.order...),
		Pinned:       run.pinned,
		GraphVersion: run.graphVersion,
		Finished:     run.finished,
		Edges:        append([]DependencyEdge(nil), run.edges...),
		Steps:        make([]snapshotStep, 0, len(run.order)),
	}
	for _, stepID := range run.order {
		record := run.steps[stepID]
		payload.Steps = append(payload.Steps, snapshotStep{
			State:         record.state,
			DegradeSource: record.degradeSource,
		})
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, ErrInvalidSnapshot
	}
	return data, nil
}

// Restore rebuilds a run ledger from a snapshot payload. Unparseable or
// inconsistent payloads return ErrInvalidSnapshot without modifying any
// existing run.
func (s *SchedulingDependencySkip) Restore(data []byte) (string, error) {
	var payload snapshotFile
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", ErrInvalidSnapshot
	}
	if err := validateSnapshot(&payload); err != nil {
		return "", ErrInvalidSnapshot
	}

	run := rebuildLedger(&payload)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs == nil {
		s.runs = make(map[string]*runLedger)
	}
	s.runs[payload.RunID] = run
	return payload.RunID, nil
}

// runLocked returns the ledger for runID. The caller must hold s.mu.
func (s *SchedulingDependencySkip) runLocked(runID string) (*runLedger, error) {
	if s.runs == nil {
		s.runs = make(map[string]*runLedger)
	}
	run, ok := s.runs[runID]
	if !ok {
		return nil, ErrUnknownRun
	}
	return run, nil
}

func validateSnapshot(payload *snapshotFile) error {
	if payload.Format != snapshotFormat {
		return ErrInvalidSnapshot
	}
	if payload.RunID == "" || len(payload.Order) == 0 {
		return ErrInvalidSnapshot
	}
	declared := make(map[string]struct{}, len(payload.Order))
	for _, stepID := range payload.Order {
		if stepID == "" {
			return ErrInvalidSnapshot
		}
		if _, duplicate := declared[stepID]; duplicate {
			return ErrInvalidSnapshot
		}
		declared[stepID] = struct{}{}
	}
	if len(payload.Steps) != len(payload.Order) {
		return ErrInvalidSnapshot
	}
	seenSteps := make(map[string]struct{}, len(payload.Steps))
	for _, entry := range payload.Steps {
		stepID := entry.State.StepID
		if stepID == "" {
			return ErrInvalidSnapshot
		}
		if _, ok := declared[stepID]; !ok {
			return ErrInvalidSnapshot
		}
		if _, duplicate := seenSteps[stepID]; duplicate {
			return ErrInvalidSnapshot
		}
		seenSteps[stepID] = struct{}{}
		if !knownPhase(entry.State.Phase) {
			return ErrInvalidSnapshot
		}
	}
	for _, edge := range payload.Edges {
		if _, ok := declared[edge.From]; !ok {
			return ErrInvalidSnapshot
		}
		if _, ok := declared[edge.To]; !ok {
			return ErrInvalidSnapshot
		}
	}
	return nil
}

func knownPhase(phase string) bool {
	switch phase {
	case PhasePending, PhaseRunning, PhaseDone, PhaseFailed,
		PhaseSkipped, PhaseDegraded, PhaseBlocked:
		return true
	default:
		return false
	}
}

func rebuildLedger(payload *snapshotFile) *runLedger {
	run := &runLedger{
		runID:        payload.RunID,
		order:        append([]string(nil), payload.Order...),
		edges:        append([]DependencyEdge(nil), payload.Edges...),
		downstream:   make(map[string][]string),
		upstream:     make(map[string][]string),
		pinned:       payload.Pinned,
		graphVersion: payload.GraphVersion,
		finished:     payload.Finished,
		steps:        make(map[string]*stepRecord, len(payload.Steps)),
	}
	for _, entry := range payload.Steps {
		state := entry.State
		run.steps[state.StepID] = &stepRecord{
			state:         state,
			degradeSource: entry.DegradeSource,
		}
	}
	for _, edge := range run.edges {
		run.downstream[edge.From] = append(run.downstream[edge.From], edge.To)
		run.upstream[edge.To] = append(run.upstream[edge.To], edge.From)
	}
	return run
}
