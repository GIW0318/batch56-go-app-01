package task

import (
	"encoding/json"
	"errors"
	"sync"
)

var (
	// ErrAlreadyClaimed 表示案件已经被其他审核人领取。
	ErrAlreadyClaimed = errors.New("case already claimed")
	// ErrPauseReason 表示暂停原因不是等待补件。
	ErrPauseReason = errors.New("pause reason must be supplement")
	// ErrNotTimedOut 表示当前阶段尚未超过时限。
	ErrNotTimedOut = errors.New("stage clock has not expired")
	// ErrStageLimit 表示当前阶段升级次数已达上限。
	ErrStageLimit = errors.New("stage escalation limit reached")
	// ErrNotAuthorized 表示提交人既不是归属人也不是席位审核人。
	ErrNotAuthorized = errors.New("reviewer is not allowed to decide")
	// ErrNoSeat 表示没有可接手的升级席位。
	ErrNoSeat = errors.New("no escalation seat available")
	// ErrStageOrder 表示阶段顺序不允许该操作。
	ErrStageOrder = errors.New("stage order does not allow this operation")
	// ErrStageClosed 表示案件已经裁决。
	ErrStageClosed = errors.New("case already decided")
)

const (
	stateWaiting          = "waiting"
	stateReviewing        = "reviewing"
	stateSupplement       = "supplement"
	stateApproved         = "approved"
	stateRejected         = "rejected"
	maxStageEscalations   = 2
	pauseReasonSupplement = "supplement"
	snapshotVersion       = 1
)

// StageSpec 描述一个审核阶段的名称与时限秒数。
type StageSpec struct {
	Name         string
	LimitSeconds int64
}

// OnboardingReviewEscalation 维护分阶段审核时钟与超时升级席位。
type OnboardingReviewEscalation struct {
	mu sync.RWMutex

	caseID      string
	stages      []StageSpec
	state       string
	owner       string
	stage       int
	accumulated int64
	resumedAt   int64
	pausedAt    int64
	clockStart  bool
	paused      bool
	stopped     bool
	decidedAt   int64
	stageEsc    int
	totalEsc    int
	escalated   []int64
	seats       []string
	supervisor  bool
}

// NewOnboardingReviewEscalation 按案件与阶段表创建审核时钟。
func NewOnboardingReviewEscalation(caseID string, stages []StageSpec) *OnboardingReviewEscalation {
	stagesCopy := append([]StageSpec(nil), stages...)
	return &OnboardingReviewEscalation{
		caseID:    caseID,
		stages:    stagesCopy,
		state:     stateWaiting,
		escalated: make([]int64, 0),
		seats:     make([]string, 0),
	}
}

// ClaimReview 由审核人领取案件并启动当前阶段时钟。
func (r *OnboardingReviewEscalation) ClaimReview(reviewer string, at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed() {
		return ErrStageClosed
	}
	if reviewer == "" {
		return ErrNotAuthorized
	}
	if len(r.stages) == 0 || r.stage < 0 || r.stage >= len(r.stages) {
		return ErrStageOrder
	}
	if r.owner != "" {
		if r.owner == reviewer {
			return nil
		}
		return ErrAlreadyClaimed
	}

	r.owner = reviewer
	r.state = stateReviewing
	r.accumulated = 0
	r.resumedAt = at
	r.pausedAt = 0
	r.clockStart = true
	r.paused = false
	r.stopped = false
	return nil
}

// SubmitSupplement 表示补件到达，重置当前阶段时钟。
func (r *OnboardingReviewEscalation) SubmitSupplement(by string, at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed() {
		return ErrStageClosed
	}
	if !r.clockStart || r.owner == "" {
		return ErrStageOrder
	}

	r.accumulated = 0
	r.resumedAt = at
	r.pausedAt = 0
	r.clockStart = true
	r.paused = false
	r.stopped = false
	r.state = stateReviewing
	return nil
}

// PauseClock 在等待补件时暂停当前阶段时钟。
func (r *OnboardingReviewEscalation) PauseClock(reason string, at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if reason != pauseReasonSupplement {
		return ErrPauseReason
	}
	if r.closed() {
		return ErrStageClosed
	}
	if !r.clockStart || r.owner == "" || r.state != stateReviewing || r.paused {
		return ErrStageOrder
	}

	r.accumulated = r.elapsedLocked(at)
	r.pausedAt = at
	r.paused = true
	r.state = stateSupplement
	return nil
}

// ResumeClock 在补件流程结束后恢复计时。
func (r *OnboardingReviewEscalation) ResumeClock(at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed() {
		return ErrStageClosed
	}
	if !r.clockStart || r.owner == "" || !r.paused || r.state != stateSupplement {
		return ErrStageOrder
	}

	r.resumedAt = at
	r.paused = false
	r.state = stateReviewing
	return nil
}

// Escalate 在阶段超时后增加一个升级席位。
func (r *OnboardingReviewEscalation) Escalate(at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed() {
		return ErrStageClosed
	}
	if !r.clockStart || r.owner == "" || len(r.stages) == 0 {
		return ErrStageOrder
	}
	if r.elapsedLocked(at) <= r.stages[r.stage].LimitSeconds {
		return ErrNotTimedOut
	}
	if r.stageEsc >= maxStageEscalations {
		return ErrStageLimit
	}

	r.stageEsc++
	r.totalEsc++
	r.escalated = append(r.escalated, at)
	if r.stageEsc >= maxStageEscalations {
		r.supervisor = true
	}
	return nil
}

// TakeSeat 让审核人接手最近一个升级席位。
func (r *OnboardingReviewEscalation) TakeSeat(reviewer string, at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed() {
		return ErrStageClosed
	}
	if reviewer == "" {
		return ErrNotAuthorized
	}
	if r.totalEsc <= len(r.seats) {
		return ErrNoSeat
	}

	r.seats = append(r.seats, reviewer)
	return nil
}

// Decide 提交最终裁决，只有归属人或席位审核人可以提交。
func (r *OnboardingReviewEscalation) Decide(reviewer string, approve bool, at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed() {
		return ErrStageClosed
	}
	if !r.authorized(reviewer) {
		return ErrNotAuthorized
	}

	r.accumulated = r.elapsedLocked(at)
	r.stopped = true
	r.paused = false
	r.decidedAt = at
	if approve {
		r.state = stateApproved
	} else {
		r.state = stateRejected
	}
	return nil
}

// AdvanceStage 在当前阶段结束后进入下一阶段并重新计时。
func (r *OnboardingReviewEscalation) AdvanceStage(reviewer string, at int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed() {
		return ErrStageClosed
	}
	if !r.clockStart || r.owner == "" {
		return ErrStageOrder
	}
	if reviewer != r.owner {
		return ErrNotAuthorized
	}
	if r.state != stateReviewing || r.stage+1 >= len(r.stages) {
		return ErrStageOrder
	}

	r.stage++
	r.accumulated = 0
	r.resumedAt = at
	r.pausedAt = 0
	r.paused = false
	r.stopped = false
	r.stageEsc = 0
	r.state = stateReviewing
	return nil
}

// StageClock 返回当前阶段已用秒数、剩余秒数与暂停标记。
func (r *OnboardingReviewEscalation) StageClock(now int64) (int64, int64, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if len(r.stages) == 0 {
		return 0, 0, false
	}
	elapsed := r.elapsedLocked(now)
	return elapsed, r.stages[r.stage].LimitSeconds - elapsed, r.paused
}

// Escalations 返回案件累计升级次数。
func (r *OnboardingReviewEscalation) Escalations() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.totalEsc
}

// StageEscalations 返回当前阶段的升级次数。
func (r *OnboardingReviewEscalation) StageEscalations() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.stageEsc
}

// EscalationTimes 返回每次升级的记录时刻。
func (r *OnboardingReviewEscalation) EscalationTimes() []int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]int64(nil), r.escalated...)
}

// Seats 返回已经接手的席位审核人。
func (r *OnboardingReviewEscalation) Seats() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.seats...)
}

// SupervisorQueue 返回案件是否已经进入主管队列。
func (r *OnboardingReviewEscalation) SupervisorQueue() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.supervisor
}

// Owner 返回当前归属人。
func (r *OnboardingReviewEscalation) Owner() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.owner
}

// State 返回案件状态。
func (r *OnboardingReviewEscalation) State() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.state
}

// CurrentStage 返回当前阶段下标。
func (r *OnboardingReviewEscalation) CurrentStage() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.stage
}

type escalationSnapshot struct {
	Version     int         `json:"version"`
	CaseID      string      `json:"case_id"`
	Stages      []StageSpec `json:"stages"`
	State       string      `json:"state"`
	Owner       string      `json:"owner"`
	Stage       int         `json:"stage"`
	Accumulated int64       `json:"accumulated"`
	ResumedAt   int64       `json:"resumed_at"`
	PausedAt    int64       `json:"paused_at"`
	ClockStart  bool        `json:"clock_start"`
	Paused      bool        `json:"paused"`
	Stopped     bool        `json:"stopped"`
	DecidedAt   int64       `json:"decided_at"`
	StageEsc    int         `json:"stage_escalations"`
	TotalEsc    int         `json:"total_escalations"`
	Escalated   []int64     `json:"escalation_times"`
	Seats       []string    `json:"seats"`
	Supervisor  bool        `json:"supervisor_queue"`
}

// Snapshot 导出案件时钟、席位与升级记录。
func (r *OnboardingReviewEscalation) Snapshot() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshot := escalationSnapshot{
		Version:     snapshotVersion,
		CaseID:      r.caseID,
		Stages:      append([]StageSpec(nil), r.stages...),
		State:       r.state,
		Owner:       r.owner,
		Stage:       r.stage,
		Accumulated: r.accumulated,
		ResumedAt:   r.resumedAt,
		PausedAt:    r.pausedAt,
		ClockStart:  r.clockStart,
		Paused:      r.paused,
		Stopped:     r.stopped,
		DecidedAt:   r.decidedAt,
		StageEsc:    r.stageEsc,
		TotalEsc:    r.totalEsc,
		Escalated:   append([]int64(nil), r.escalated...),
		Seats:       append([]string(nil), r.seats...),
		Supervisor:  r.supervisor,
	}
	return json.Marshal(snapshot)
}

// Restore 从快照恢复案件时钟、席位与升级记录。
func (r *OnboardingReviewEscalation) Restore(data []byte) error {
	var snapshot escalationSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return err
	}
	if err := validateSnapshot(snapshot); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.caseID = snapshot.CaseID
	r.stages = append([]StageSpec(nil), snapshot.Stages...)
	r.state = snapshot.State
	r.owner = snapshot.Owner
	r.stage = snapshot.Stage
	r.accumulated = snapshot.Accumulated
	r.resumedAt = snapshot.ResumedAt
	r.pausedAt = snapshot.PausedAt
	r.clockStart = snapshot.ClockStart
	r.paused = snapshot.Paused
	r.stopped = snapshot.Stopped
	r.decidedAt = snapshot.DecidedAt
	r.stageEsc = snapshot.StageEsc
	r.totalEsc = snapshot.TotalEsc
	r.escalated = append([]int64(nil), snapshot.Escalated...)
	r.seats = append([]string(nil), snapshot.Seats...)
	r.supervisor = snapshot.Supervisor
	return nil
}

func (r *OnboardingReviewEscalation) elapsedLocked(now int64) int64 {
	if r.stopped {
		return r.accumulated
	}
	elapsed := r.accumulated
	if r.clockStart && !r.paused {
		if delta := now - r.resumedAt; delta > 0 {
			elapsed += delta
		}
	}
	return elapsed
}

func (r *OnboardingReviewEscalation) closed() bool {
	return r.state == stateApproved || r.state == stateRejected
}

func (r *OnboardingReviewEscalation) authorized(reviewer string) bool {
	if reviewer == "" {
		return false
	}
	if reviewer == r.owner {
		return true
	}
	for _, seat := range r.seats {
		if seat == reviewer {
			return true
		}
	}
	return false
}

func validateSnapshot(snapshot escalationSnapshot) error {
	if snapshot.Version != snapshotVersion {
		return errors.New("invalid snapshot version")
	}
	switch snapshot.State {
	case stateWaiting, stateReviewing, stateSupplement, stateApproved, stateRejected:
	default:
		return errors.New("invalid case state in snapshot")
	}
	if len(snapshot.Stages) == 0 || snapshot.Stage < 0 || snapshot.Stage >= len(snapshot.Stages) {
		return errors.New("invalid stage in snapshot")
	}
	if snapshot.StageEsc < 0 || snapshot.StageEsc > maxStageEscalations {
		return errors.New("invalid stage escalation count in snapshot")
	}
	if snapshot.TotalEsc < snapshot.StageEsc || len(snapshot.Escalated) != snapshot.TotalEsc {
		return errors.New("invalid escalation records in snapshot")
	}
	if len(snapshot.Seats) > snapshot.TotalEsc {
		return errors.New("invalid seat records in snapshot")
	}
	if snapshot.ClockStart && snapshot.Owner == "" {
		return errors.New("clock started without an owner in snapshot")
	}
	if snapshot.State == stateSupplement && !snapshot.Paused {
		return errors.New("supplement state must have a paused clock")
	}
	if snapshot.State != stateSupplement && snapshot.Paused {
		return errors.New("paused clock outside supplement state")
	}
	if snapshot.Paused && !snapshot.ClockStart {
		return errors.New("paused clock has not started")
	}
	return nil
}
