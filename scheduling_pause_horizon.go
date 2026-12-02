package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidHorizonConfig = errors.New("retry budget and burst cap must be positive")
	ErrAlreadyPaused        = errors.New("scheduler is already paused in this mode")
	ErrNotPaused            = errors.New("scheduler is not paused")
	ErrPaused               = errors.New("scheduler is paused and cannot claim")
	ErrNoBacklog            = errors.New("no materialized plan point is waiting")
	ErrBurstExhausted       = errors.New("resume burst cap is exhausted")
	ErrNominalOutOfOrder    = errors.New("nominal time must advance strictly")
	ErrFuturePoint          = errors.New("plan point is later than the current tick")
	ErrRetryExhausted       = errors.New("retry budget is exhausted")
	ErrInvalidRun           = errors.New("run id and job id must not be empty")
	ErrUnknownRun           = errors.New("unknown run")
)

// PauseKind tells how a pause session treats the schedule while it is open.
type PauseKind string

const (
	PauseNone PauseKind = "none"
	PauseSoft PauseKind = "soft"
	PauseHard PauseKind = "hard"
)

// PlanPoint is one nominal trigger of a periodic job.
type PlanPoint struct {
	JobID     string
	NominalAt int64
	Retry     int
}

// Hole is a nominal point that was skipped while a hard pause was open.
type Hole struct {
	JobID     string
	NominalAt int64
	At        int64
}

// RunRef is one run that is still in flight.
type RunRef struct {
	RunID     string
	JobID     string
	StartedAt int64
}

// MaterializeReport describes what one scheduling tick produced.
type MaterializeReport struct {
	Queued []PlanPoint
	Holes  []Hole
	Mode   PauseKind
}

// PauseSession is one soft or hard pause interval.
type PauseSession struct {
	Kind      PauseKind
	StartedAt int64
	EndedAt   int64
}

// ResumeReport describes what a resume leaves behind.
type ResumeReport struct {
	Kind        PauseKind
	PausedFrom  int64
	PausedUntil int64
	Backlog     int
	Holes       int
	BurstCap    int
}

// HorizonSnapshot is the serializable state of the horizon.
type HorizonSnapshot struct {
	Mode         PauseKind      `json:"mode"`
	Backlog      []PlanPoint    `json:"backlog"`
	Holes        []Hole         `json:"holes"`
	Runs         []RunRef       `json:"runs"`
	Failures     map[string]int `json:"failures"`
	RetryUsed    map[string]int `json:"retry_used"`
	RetryBudget  int            `json:"retry_budget"`
	BurstCap     int            `json:"burst_cap"`
	BurstLeft    int            `json:"burst_left"`
	ResumeActive bool           `json:"resume_active"`
	LastNominal  int64          `json:"last_nominal"`
	PausedAt     int64          `json:"paused_at"`
	PausedKind   PauseKind      `json:"paused_kind"`
}

// SchedulingPauseHorizon owns the pause sessions, the materialized backlog and
// the holes of one scheduler.
type SchedulingPauseHorizon struct {
	mu sync.Mutex

	mode     PauseKind
	pausedAt int64

	backlog []PlanPoint
	holes   []Hole
	runs    []RunRef
	runByID map[string]int

	failures  map[string]int
	retryUsed map[string]int

	retryBudget int
	burstCap    int

	resumeActive bool
	burstLeft    int

	lastNominal    int64
	lastPausedKind PauseKind
}

// NewSchedulingPauseHorizon builds a horizon with a retry budget per job and a
// burst cap per resume cycle.
func NewSchedulingPauseHorizon(retryBudget, burstCap int) (*SchedulingPauseHorizon, error) {
	if retryBudget <= 0 || burstCap <= 0 {
		return nil, ErrInvalidHorizonConfig
	}
	return &SchedulingPauseHorizon{
		mode:           PauseNone,
		runByID:        map[string]int{},
		failures:       map[string]int{},
		retryUsed:      map[string]int{},
		retryBudget:    retryBudget,
		burstCap:       burstCap,
		lastPausedKind: PauseNone,
	}, nil
}

// PauseSoft opens a soft pause: plan points keep being materialized but none is
// claimed until the resume.
func (h *SchedulingPauseHorizon) PauseSoft(at int64) (PauseSession, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.mode != PauseNone {
		return PauseSession{}, ErrAlreadyPaused
	}
	h.mode = PauseSoft
	h.pausedAt = at
	return PauseSession{Kind: PauseSoft, StartedAt: at}, nil
}

// PauseHard opens a hard pause: materialization stops and only holes are kept.
func (h *SchedulingPauseHorizon) PauseHard(at int64) (PauseSession, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	switch h.mode {
	case PauseHard:
		return PauseSession{}, ErrAlreadyPaused
	case PauseSoft:
		// Soft-to-hard escalation: points materialized while soft stay in the
		// backlog, nothing is silently dropped and no hole is fabricated for
		// them. Only points materialized from now on become holes.
		h.mode = PauseHard
	default:
		h.mode = PauseHard
		h.pausedAt = at
	}
	return PauseSession{Kind: PauseHard, StartedAt: at}, nil
}

// Resume closes the open pause and starts a burst-limited catch-up cycle.
func (h *SchedulingPauseHorizon) Resume(at int64) (ResumeReport, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.mode == PauseNone {
		return ResumeReport{}, ErrNotPaused
	}

	kind := h.mode
	h.lastPausedKind = kind
	report := ResumeReport{
		Kind:        kind,
		PausedFrom:  h.pausedAt,
		PausedUntil: at,
		Backlog:     len(h.backlog),
		Holes:       len(h.holes),
		BurstCap:    h.burstCap,
	}

	h.mode = PauseNone

	// Holes are never replayed. A catch-up cycle with the burst budget is
	// opened only when soft-pause backlog actually waits.
	if len(h.backlog) > 0 {
		h.resumeActive = true
		h.burstLeft = h.burstCap
	} else {
		h.resumeActive = false
		h.burstLeft = 0
	}
	return report, nil
}

// Materialize consumes the plan points that are due at the given tick.
func (h *SchedulingPauseHorizon) Materialize(now int64, due []PlanPoint) (MaterializeReport, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	report := MaterializeReport{Mode: h.mode}
	if len(due) == 0 {
		return report, nil
	}

	// Validate the whole batch first: on any error nothing lands and the
	// already queued content stays untouched.
	for _, point := range due {
		if point.NominalAt <= h.lastNominal {
			return MaterializeReport{Mode: h.mode}, ErrNominalOutOfOrder
		}
	}
	for _, point := range due {
		if point.NominalAt > now {
			return MaterializeReport{Mode: h.mode}, ErrFuturePoint
		}
	}

	accepted := make([]PlanPoint, len(due))
	copy(accepted, due)
	sort.SliceStable(accepted, func(i, j int) bool {
		if accepted[i].NominalAt != accepted[j].NominalAt {
			return accepted[i].NominalAt < accepted[j].NominalAt
		}
		return accepted[i].JobID < accepted[j].JobID
	})

	for _, point := range accepted {
		if point.NominalAt > h.lastNominal {
			h.lastNominal = point.NominalAt
		}
	}

	if h.mode == PauseHard {
		holes := make([]Hole, 0, len(accepted))
		for _, point := range accepted {
			holes = append(holes, Hole{
				JobID:     point.JobID,
				NominalAt: point.NominalAt,
				At:        now,
			})
		}
		h.holes = append(h.holes, holes...)
		report.Holes = holes
		return report, nil
	}

	h.backlog = append(h.backlog, accepted...)
	report.Queued = accepted
	return report, nil
}

// ClaimNext takes the oldest materialized plan point.
func (h *SchedulingPauseHorizon) ClaimNext(at int64) (PlanPoint, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.mode != PauseNone {
		return PlanPoint{}, ErrPaused
	}
	if len(h.backlog) == 0 {
		return PlanPoint{}, ErrNoBacklog
	}
	if h.resumeActive && h.burstLeft <= 0 {
		return PlanPoint{}, ErrBurstExhausted
	}

	next := h.backlog[0]
	h.backlog = h.backlog[1:]
	if h.resumeActive {
		h.burstLeft--
		if len(h.backlog) == 0 {
			h.resumeActive = false
			h.burstLeft = 0
		}
	}
	return next, nil
}

// Backlog lists the materialized points that wait for a claim.
func (h *SchedulingPauseHorizon) Backlog() []PlanPoint {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]PlanPoint, len(h.backlog))
	copy(out, h.backlog)
	return out
}

// Holes lists the nominal points skipped by hard pauses.
func (h *SchedulingPauseHorizon) Holes() []Hole {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]Hole, len(h.holes))
	copy(out, h.holes)
	return out
}

// InFlight lists the runs that are still executing.
func (h *SchedulingPauseHorizon) InFlight() []RunRef {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]RunRef, len(h.runs))
	copy(out, h.runs)
	return out
}

// Mode reports the currently open pause kind.
func (h *SchedulingPauseHorizon) Mode() PauseKind {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.mode
}

// StartRun registers one run as in flight.
func (h *SchedulingPauseHorizon) StartRun(runID, jobID string, at int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if runID == "" || jobID == "" {
		return ErrInvalidRun
	}
	if _, exists := h.runByID[runID]; exists {
		return ErrInvalidRun
	}
	h.runByID[runID] = len(h.runs)
	h.runs = append(h.runs, RunRef{RunID: runID, JobID: jobID, StartedAt: at})
	return nil
}

// FinishRun settles one in-flight run.
func (h *SchedulingPauseHorizon) FinishRun(runID string, failed bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	idx, ok := h.runByID[runID]
	if !ok {
		return ErrUnknownRun
	}
	run := h.runs[idx]

	h.runs = append(h.runs[:idx], h.runs[idx+1:]...)
	delete(h.runByID, runID)
	for i := idx; i < len(h.runs); i++ {
		h.runByID[h.runs[i].RunID] = i
	}

	// A failure while a hard pause is open only counts against the retry
	// budget: it never registers a hole. Budget exhaustion is a terminal
	// state for the job, not a failure to settle the run.
	if failed {
		if _, err := h.countFailure(run.JobID); err != nil && !errors.Is(err, ErrRetryExhausted) {
			return err
		}
	}
	return nil
}

// RecordFailure counts one more failure for a job and consumes retry budget.
func (h *SchedulingPauseHorizon) RecordFailure(jobID string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.countFailure(jobID)
}

func (h *SchedulingPauseHorizon) countFailure(jobID string) (int, error) {
	if h.retryUsed[jobID] >= h.retryBudget {
		return h.failures[jobID], ErrRetryExhausted
	}
	h.retryUsed[jobID]++
	h.failures[jobID]++
	return h.failures[jobID], nil
}

// RetryRemaining reports the retry budget left for a job.
func (h *SchedulingPauseHorizon) RetryRemaining(jobID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()

	remaining := h.retryBudget - h.retryUsed[jobID]
	if remaining < 0 {
		return 0
	}
	return remaining
}

// FailuresOf reports how many failures were counted for a job.
func (h *SchedulingPauseHorizon) FailuresOf(jobID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.failures[jobID]
}

// Snapshot serializes the horizon so it can be restored after a restart.
func (h *SchedulingPauseHorizon) Snapshot() ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	pausedKind := h.lastPausedKind
	if h.mode != PauseNone {
		pausedKind = h.mode
	}
	snap := HorizonSnapshot{
		Mode:         h.mode,
		Backlog:      clonePoints(h.backlog),
		Holes:        cloneHoles(h.holes),
		Runs:         cloneRuns(h.runs),
		Failures:     cloneCountMap(h.failures),
		RetryUsed:    cloneCountMap(h.retryUsed),
		RetryBudget:  h.retryBudget,
		BurstCap:     h.burstCap,
		BurstLeft:    h.burstLeft,
		ResumeActive: h.resumeActive,
		LastNominal:  h.lastNominal,
		PausedAt:     h.pausedAt,
		PausedKind:   pausedKind,
	}
	return json.Marshal(snap)
}

// Restore reloads a horizon snapshot.
func (h *SchedulingPauseHorizon) Restore(data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	var snap HorizonSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}

	h.mode = snap.Mode
	h.backlog = clonePoints(snap.Backlog)
	h.holes = cloneHoles(snap.Holes)
	h.runs = cloneRuns(snap.Runs)
	h.runByID = map[string]int{}
	for i, run := range h.runs {
		h.runByID[run.RunID] = i
	}
	h.failures = cloneCountMap(snap.Failures)
	h.retryUsed = cloneCountMap(snap.RetryUsed)
	if h.failures == nil {
		h.failures = map[string]int{}
	}
	if h.retryUsed == nil {
		h.retryUsed = map[string]int{}
	}
	h.retryBudget = snap.RetryBudget
	h.burstCap = snap.BurstCap
	h.burstLeft = snap.BurstLeft
	h.resumeActive = snap.ResumeActive
	h.lastNominal = snap.LastNominal
	h.pausedAt = snap.PausedAt
	h.lastPausedKind = snap.PausedKind
	return nil
}

func clonePoints(in []PlanPoint) []PlanPoint {
	if in == nil {
		return nil
	}
	out := make([]PlanPoint, len(in))
	copy(out, in)
	return out
}

func cloneHoles(in []Hole) []Hole {
	if in == nil {
		return nil
	}
	out := make([]Hole, len(in))
	copy(out, in)
	return out
}

func cloneRuns(in []RunRef) []RunRef {
	if in == nil {
		return nil
	}
	out := make([]RunRef, len(in))
	copy(out, in)
	return out
}

func cloneCountMap(in map[string]int) map[string]int {
	if in == nil {
		return nil
	}
	out := make(map[string]int, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
