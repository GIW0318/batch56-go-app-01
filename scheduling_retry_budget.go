package task

import (
	"encoding/json"
	"errors"
	"sync"
)

var (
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

	mu        sync.RWMutex
	state     string
	attempts  []Attempt
	inFlight  bool
	failed    int
	exhausted int
	reason    string
	streaks   map[string]int
	lastClass string
}

// NewSchedulingRetryBudget 建立一条重试链的预算。
func NewSchedulingRetryBudget(spec RetryBudgetSpec) (*SchedulingRetryBudget, error) {
	if spec.MaxAttempts <= 0 || spec.Deadline <= 0 || spec.BaseDelay <= 0 || spec.MaxDelay <= 0 {
		return nil, ErrInvalidBudgetSpec
	}
	if spec.MaxDelay < spec.BaseDelay {
		return nil, ErrInvalidBudgetSpec
	}
	return &SchedulingRetryBudget{
		Spec:    spec,
		state:   BudgetActive,
		streaks: make(map[string]int),
	}, nil
}

// PlanAttempt 在当前时刻排入下一次尝试。
func (b *SchedulingRetryBudget) PlanAttempt(now int64) (Attempt, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	switch b.state {
	case BudgetCancelled:
		return Attempt{}, ErrBudgetCancelled
	case BudgetExhausted:
		return Attempt{}, ErrBudgetExhausted
	}

	// 次数上限与绝对截止共同决定是否停止，先到者生效；判定与登记在同一临界区完成。
	if now >= b.Spec.Deadline {
		b.registerExhaustedLocked(now, ReasonDeadline)
		return Attempt{}, ErrBudgetExhausted
	}
	if len(b.attempts) >= b.Spec.MaxAttempts {
		b.registerExhaustedLocked(now, ReasonAttempts)
		return Attempt{}, ErrBudgetExhausted
	}
	if b.inFlight {
		return Attempt{}, ErrAttemptInFlight
	}

	attempt := Attempt{
		Seq:     len(b.attempts) + 1,
		StartAt: now,
		Status:  AttemptRunning,
	}
	b.attempts = append(b.attempts, attempt)
	b.inFlight = true
	return attempt, nil
}

// RecordFailure 结算当前在途尝试为失败，并给出是否还能重试。
func (b *SchedulingRetryBudget) RecordFailure(now int64, class string) (FailureResult, error) {
	if class == "" {
		return FailureResult{}, ErrInvalidClass
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == BudgetCancelled {
		return FailureResult{}, ErrBudgetCancelled
	}
	if !b.inFlight || len(b.attempts) == 0 {
		return FailureResult{}, ErrNoActiveAttempt
	}

	// 夹了一次其他类别的失败，原类别的连续计数中断，本次类别从 1 重新累计。
	if b.lastClass != "" && b.lastClass != class {
		b.streaks[b.lastClass] = 0
	}
	b.lastClass = class
	b.streaks[class]++
	consecutive := b.streaks[class]

	current := &b.attempts[len(b.attempts)-1]
	current.Status = AttemptFailed
	current.Class = class
	b.inFlight = false
	b.failed++

	delay := b.nextDelayLocked(consecutive)
	nextAt := now + delay

	result := FailureResult{
		Class:       class,
		Consecutive: consecutive,
		Delay:       delay,
		NextAt:      nextAt,
	}

	// 次数先到先按次数收口；退避越过绝对截止时按截止收口，截止本身不被退避挪动。
	if len(b.attempts) >= b.Spec.MaxAttempts {
		result.Retryable = false
		result.Reason = ReasonAttempts
		b.registerExhaustedLocked(now, ReasonAttempts)
		return result, nil
	}
	if nextAt >= b.Spec.Deadline {
		result.NextAt = b.Spec.Deadline
		result.Retryable = false
		result.Reason = ReasonDeadline
		b.registerExhaustedLocked(now, ReasonDeadline)
		return result, nil
	}

	result.Retryable = true
	return result, nil
}

// RecordSuccess 把当前在途尝试结算为成功，只清零该类别的连续失败计数。
func (b *SchedulingRetryBudget) RecordSuccess(class string) error {
	if class == "" {
		return ErrInvalidClass
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == BudgetCancelled {
		return ErrBudgetCancelled
	}
	if !b.inFlight || len(b.attempts) == 0 {
		return ErrNoActiveAttempt
	}

	current := &b.attempts[len(b.attempts)-1]
	current.Status = AttemptSucceeded
	current.Class = class
	b.inFlight = false

	// 只清零传入类别；总尝试次数与历史失败条数不回退，其他类别不受影响。
	b.streaks[class] = 0
	return nil
}

// NextDelay 按连续失败次数给出退避间隔。
func (b *SchedulingRetryBudget) NextDelay(consecutive int) int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.nextDelayLocked(consecutive)
}

// CanRetry 判断当前时刻是否还允许排下一次尝试。
func (b *SchedulingRetryBudget) CanRetry(now int64) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.state != BudgetActive || b.inFlight {
		return false
	}
	if now >= b.Spec.Deadline {
		return false
	}
	return len(b.attempts) < b.Spec.MaxAttempts
}

// Exhaust 把预算登记为耗尽终态。
func (b *SchedulingRetryBudget) Exhaust(now int64, reason string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state != BudgetActive {
		return ErrBudgetState
	}
	b.registerExhaustedLocked(now, reason)
	return nil
}

// Cancel 把预算登记为取消终态。
func (b *SchedulingRetryBudget) Cancel(now int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state != BudgetActive {
		return ErrBudgetState
	}

	if b.inFlight && len(b.attempts) > 0 {
		b.attempts[len(b.attempts)-1].Status = AttemptCancelled
		b.inFlight = false
	}
	b.state = BudgetCancelled
	return nil
}

// BudgetState 返回预算状态。
func (b *SchedulingRetryBudget) BudgetState() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.state
}

// Attempts 返回全部尝试登记，按序号升序。
func (b *SchedulingRetryBudget) Attempts() []Attempt {
	b.mu.RLock()
	defer b.mu.RUnlock()

	out := make([]Attempt, len(b.attempts))
	copy(out, b.attempts)
	return out
}

// TotalAttempts 返回真正排入过的尝试条数，预算耗尽登记不计入。
func (b *SchedulingRetryBudget) TotalAttempts() int {
	b.mu.RLock()
	defer b.mu.RUnlock()

	total := 0
	for _, attempt := range b.attempts {
		if attempt.Status != AttemptExhausted {
			total++
		}
	}
	return total
}

// FailedCount 返回结算为失败的尝试条数。
func (b *SchedulingRetryBudget) FailedCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.failed
}

// ExhaustedCount 返回登记为预算耗尽的条数。
func (b *SchedulingRetryBudget) ExhaustedCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.exhausted
}

// ContinuousFailures 返回某个错误类别的连续失败次数。
func (b *SchedulingRetryBudget) ContinuousFailures(class string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.streaks[class]
}

// ExhaustedReason 返回预算耗尽的判定来源。
func (b *SchedulingRetryBudget) ExhaustedReason() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.reason
}

// Deadline 返回绝对截止时刻。
func (b *SchedulingRetryBudget) Deadline() int64 { return b.Spec.Deadline }

// Snapshot 导出预算与尝试登记。
func (b *SchedulingRetryBudget) Snapshot() ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	attempts := make([]Attempt, len(b.attempts))
	copy(attempts, b.attempts)
	streaks := make(map[string]int, len(b.streaks))
	for class, count := range b.streaks {
		streaks[class] = count
	}

	snap := budgetSnapshot{
		Spec:      b.Spec,
		State:     b.state,
		Attempts:  attempts,
		InFlight:  b.inFlight,
		Failed:    b.failed,
		Exhausted: b.exhausted,
		Reason:    b.reason,
		Streaks:   streaks,
		LastClass: b.lastClass,
	}
	return json.Marshal(snap)
}

// Restore 从快照恢复预算与尝试登记，只允许恢复到同规格实例。
func (b *SchedulingRetryBudget) Restore(data []byte) error {
	var snap budgetSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	if snap.Spec != b.Spec {
		return ErrInvalidBudgetSpec
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	attempts := make([]Attempt, len(snap.Attempts))
	copy(attempts, snap.Attempts)
	streaks := make(map[string]int, len(snap.Streaks))
	for class, count := range snap.Streaks {
		streaks[class] = count
	}

	b.state = snap.State
	b.attempts = attempts
	b.inFlight = snap.InFlight
	b.failed = snap.Failed
	b.exhausted = snap.Exhausted
	b.reason = snap.Reason
	b.streaks = streaks
	b.lastClass = snap.LastClass
	return nil
}

// budgetSnapshot 是 Snapshot/Restore 使用的可序列化状态，描述同一时刻的完整预算。
type budgetSnapshot struct {
	Spec      RetryBudgetSpec `json:"spec"`
	State     string          `json:"state"`
	Attempts  []Attempt       `json:"attempts"`
	InFlight  bool            `json:"in_flight"`
	Failed    int             `json:"failed"`
	Exhausted int             `json:"exhausted"`
	Reason    string          `json:"reason"`
	Streaks   map[string]int  `json:"streaks"`
	LastClass string          `json:"last_class"`
}

// nextDelayLocked 从基础退避起算，按连续失败次数逐次翻倍，到退避上限为止；同一输入恒等，无抖动。
func (b *SchedulingRetryBudget) nextDelayLocked(consecutive int) int64 {
	delay := b.Spec.BaseDelay
	for i := 1; i < consecutive; i++ {
		delay *= 2
		if delay >= b.Spec.MaxDelay {
			return b.Spec.MaxDelay
		}
	}
	return delay
}

// registerExhaustedLocked 登记且只登记一条预算耗尽记录；耗尽不属于失败，也不增加尝试次数。
func (b *SchedulingRetryBudget) registerExhaustedLocked(now int64, reason string) {
	if b.state != BudgetActive {
		return
	}
	b.attempts = append(b.attempts, Attempt{
		Seq:     len(b.attempts) + 1,
		StartAt: now,
		Status:  AttemptExhausted,
	})
	b.exhausted++
	b.reason = reason
	b.state = BudgetExhausted
	b.inFlight = false
}
