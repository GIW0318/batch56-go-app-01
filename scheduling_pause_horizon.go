package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewSchedulingPauseHorizon builds a horizon with a retry budget per job and a
// burst cap per resume cycle.
func NewSchedulingPauseHorizon(retryBudget, burstCap int) (*SchedulingPauseHorizon, error) {
	return nil, errNotImplemented
}

// PauseSoft opens a soft pause: plan points keep being materialized but none is
// claimed until the resume.
func (h *SchedulingPauseHorizon) PauseSoft(at int64) (PauseSession, error) {
	return PauseSession{}, errNotImplemented
}

// PauseHard opens a hard pause: materialization stops and only holes are kept.
func (h *SchedulingPauseHorizon) PauseHard(at int64) (PauseSession, error) {
	return PauseSession{}, errNotImplemented
}

// Resume closes the open pause and starts a burst-limited catch-up cycle.
func (h *SchedulingPauseHorizon) Resume(at int64) (ResumeReport, error) {
	return ResumeReport{}, errNotImplemented
}

// Materialize consumes the plan points that are due at the given tick.
func (h *SchedulingPauseHorizon) Materialize(now int64, due []PlanPoint) (MaterializeReport, error) {
	return MaterializeReport{}, errNotImplemented
}

// ClaimNext takes the oldest materialized plan point.
func (h *SchedulingPauseHorizon) ClaimNext(at int64) (PlanPoint, error) {
	return PlanPoint{}, errNotImplemented
}

// Backlog lists the materialized points that wait for a claim.
func (h *SchedulingPauseHorizon) Backlog() []PlanPoint {
	return nil
}

// Holes lists the nominal points skipped by hard pauses.
func (h *SchedulingPauseHorizon) Holes() []Hole {
	return nil
}

// InFlight lists the runs that are still executing.
func (h *SchedulingPauseHorizon) InFlight() []RunRef {
	return nil
}

// Mode reports the currently open pause kind.
func (h *SchedulingPauseHorizon) Mode() PauseKind {
	return ""
}

// StartRun registers one run as in flight.
func (h *SchedulingPauseHorizon) StartRun(runID, jobID string, at int64) error {
	return errNotImplemented
}

// FinishRun settles one in-flight run.
func (h *SchedulingPauseHorizon) FinishRun(runID string, failed bool) error {
	return errNotImplemented
}

// RecordFailure counts one more failure for a job and consumes retry budget.
func (h *SchedulingPauseHorizon) RecordFailure(jobID string) (int, error) {
	return 0, errNotImplemented
}

// RetryRemaining reports the retry budget left for a job.
func (h *SchedulingPauseHorizon) RetryRemaining(jobID string) int {
	return 0
}

// FailuresOf reports how many failures were counted for a job.
func (h *SchedulingPauseHorizon) FailuresOf(jobID string) int {
	return 0
}

// Snapshot serializes the horizon so it can be restored after a restart.
func (h *SchedulingPauseHorizon) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore reloads a horizon snapshot.
func (h *SchedulingPauseHorizon) Restore(data []byte) error {
	return errNotImplemented
}
