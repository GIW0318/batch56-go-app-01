package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBudgetSpec = errors.New("invalid retry budget spec")
	ErrBudgetState       = errors.New("budget state does not allow this operation")
	ErrBudgetExhausted   = errors.New("retry budget exhausted")
	ErrBudgetCancelled   = errors.New("retry budget cancelled")
	ErrAttemptInFlight   = errors.New("previous attempt is still in flight")
	ErrNoActiveAttempt   = errors.New("no running attempt to settle")
	ErrInvalidClass      = errors.New("invalid failure class")
)

const (
	BudgetActive    = "active"
	BudgetExhausted = "exhausted"
	BudgetCancelled = "cancelled"

	AttemptRunning   = "running"
	AttemptSucceeded = "succeeded"
	AttemptFailed    = "failed"
	AttemptExhausted = "budget_exhausted"
	AttemptCancelled = "cancelled"

	ReasonAttempts = "attempts"
	ReasonDeadline = "deadline"
)

// RetryBudgetSpec 描述一条重试链的次数上限与绝对截止。
type RetryBudgetSpec struct {
	MaxAttempts int
	Deadline    int64
	BaseDelay   int64
	MaxDelay    int64
}

// Attempt 是一次已经排入或已经登记的尝试。
type Attempt struct {
	Seq     int
	StartAt int64
	Status  string
	Class   string
}

// FailureResult 是一次失败结算后的预算结论。
type FailureResult struct {
	Class       string
	Consecutive int
	Delay       int64
	NextAt      int64
	Retryable   bool
	Reason      string
}

// SchedulingRetryBudget 维护一条重试链的次数、截止与连续失败计数。
type SchedulingRetryBudget struct {
	Spec RetryBudgetSpec
}

// NewSchedulingRetryBudget 建立一条重试链的预算。
func NewSchedulingRetryBudget(spec RetryBudgetSpec) (*SchedulingRetryBudget, error) {
	return &SchedulingRetryBudget{}, nil
}

// PlanAttempt 在当前时刻排入下一次尝试。
func (b *SchedulingRetryBudget) PlanAttempt(now int64) (Attempt, error) {
	return Attempt{}, errNotImplemented
}

// RecordFailure 结算当前在途尝试为失败，并给出是否还能重试。
func (b *SchedulingRetryBudget) RecordFailure(now int64, class string) (FailureResult, error) {
	return FailureResult{}, errNotImplemented
}

// RecordSuccess 把当前在途尝试结算为成功，只清零该类别的连续失败计数。
func (b *SchedulingRetryBudget) RecordSuccess(class string) error { return errNotImplemented }

// NextDelay 按连续失败次数给出退避间隔。
func (b *SchedulingRetryBudget) NextDelay(consecutive int) int64 { return 0 }

// CanRetry 判断当前时刻是否还允许排下一次尝试。
func (b *SchedulingRetryBudget) CanRetry(now int64) bool { return false }

// Exhaust 把预算登记为耗尽终态。
func (b *SchedulingRetryBudget) Exhaust(now int64, reason string) error { return errNotImplemented }

// Cancel 把预算登记为取消终态。
func (b *SchedulingRetryBudget) Cancel(now int64) error { return errNotImplemented }

// BudgetState 返回预算状态。
func (b *SchedulingRetryBudget) BudgetState() string { return "" }

// Attempts 返回全部尝试登记，按序号升序。
func (b *SchedulingRetryBudget) Attempts() []Attempt { return nil }

// TotalAttempts 返回真正排入过的尝试条数。
func (b *SchedulingRetryBudget) TotalAttempts() int { return 0 }

// FailedCount 返回结算为失败的尝试条数。
func (b *SchedulingRetryBudget) FailedCount() int { return 0 }

// ExhaustedCount 返回登记为预算耗尽的条数。
func (b *SchedulingRetryBudget) ExhaustedCount() int { return 0 }

// ContinuousFailures 返回某个错误类别的连续失败次数。
func (b *SchedulingRetryBudget) ContinuousFailures(class string) int { return 0 }

// ExhaustedReason 返回预算耗尽的判定来源。
func (b *SchedulingRetryBudget) ExhaustedReason() string { return "" }

// Deadline 返回绝对截止时刻。
func (b *SchedulingRetryBudget) Deadline() int64 { return 0 }

// Snapshot 导出预算与尝试登记。
func (b *SchedulingRetryBudget) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore 从快照恢复预算与尝试登记。
func (b *SchedulingRetryBudget) Restore(data []byte) error { return errNotImplemented }
