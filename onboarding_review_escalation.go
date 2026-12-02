package task

import "errors"

var (
	// errNotImplemented 标记尚未补齐的入口。
	errNotImplemented = errors.New("not implemented")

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

// StageSpec 描述一个审核阶段的名称与时限秒数。
type StageSpec struct {
	Name         string
	LimitSeconds int64
}

// OnboardingReviewEscalation 维护分阶段审核时钟与超时升级席位。
type OnboardingReviewEscalation struct {
	caseID      string
	stages      []StageSpec
	state       string
	owner       string
	stage       int
	accumulated int64
	resumedAt   int64
	pausedAt    int64
	stageEsc    int
	totalEsc    int
	escalated   []int64
	seats       []string
	supervisor  bool
}

// NewOnboardingReviewEscalation 按案件与阶段表创建审核时钟。
func NewOnboardingReviewEscalation(caseID string, stages []StageSpec) *OnboardingReviewEscalation {
	return &OnboardingReviewEscalation{}
}

// ClaimReview 由审核人领取案件并启动当前阶段时钟。
func (r *OnboardingReviewEscalation) ClaimReview(reviewer string, at int64) error {
	return errNotImplemented
}

// SubmitSupplement 表示补件到达，重置当前阶段时钟。
func (r *OnboardingReviewEscalation) SubmitSupplement(by string, at int64) error {
	return errNotImplemented
}

// PauseClock 在等待补件时暂停当前阶段时钟。
func (r *OnboardingReviewEscalation) PauseClock(reason string, at int64) error {
	return errNotImplemented
}

// ResumeClock 在补件流程结束后恢复计时。
func (r *OnboardingReviewEscalation) ResumeClock(at int64) error {
	return errNotImplemented
}

// Escalate 在阶段超时后增加一个升级席位。
func (r *OnboardingReviewEscalation) Escalate(at int64) error {
	return errNotImplemented
}

// TakeSeat 让审核人接手最近一个升级席位。
func (r *OnboardingReviewEscalation) TakeSeat(reviewer string, at int64) error {
	return errNotImplemented
}

// Decide 提交最终裁决，只有归属人或席位审核人可以提交。
func (r *OnboardingReviewEscalation) Decide(reviewer string, approve bool, at int64) error {
	return errNotImplemented
}

// AdvanceStage 在当前阶段结束后进入下一阶段并重新计时。
func (r *OnboardingReviewEscalation) AdvanceStage(reviewer string, at int64) error {
	return errNotImplemented
}

// StageClock 返回当前阶段已用秒数、剩余秒数与暂停标记。
func (r *OnboardingReviewEscalation) StageClock(now int64) (int64, int64, bool) {
	return 0, 0, false
}

// Escalations 返回案件累计升级次数。
func (r *OnboardingReviewEscalation) Escalations() int {
	return 0
}

// StageEscalations 返回当前阶段的升级次数。
func (r *OnboardingReviewEscalation) StageEscalations() int {
	return 0
}

// EscalationTimes 返回每次升级的记录时刻。
func (r *OnboardingReviewEscalation) EscalationTimes() []int64 {
	return nil
}

// Seats 返回已经接手的席位审核人。
func (r *OnboardingReviewEscalation) Seats() []string {
	return nil
}

// SupervisorQueue 返回案件是否已经进入主管队列。
func (r *OnboardingReviewEscalation) SupervisorQueue() bool {
	return false
}

// Owner 返回当前归属人。
func (r *OnboardingReviewEscalation) Owner() string {
	return ""
}

// State 返回案件状态。
func (r *OnboardingReviewEscalation) State() string {
	return ""
}

// CurrentStage 返回当前阶段下标。
func (r *OnboardingReviewEscalation) CurrentStage() int {
	return 0
}

// Snapshot 导出案件时钟、席位与升级记录。
func (r *OnboardingReviewEscalation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 从快照恢复案件时钟、席位与升级记录。
func (r *OnboardingReviewEscalation) Restore(data []byte) error {
	return errNotImplemented
}
