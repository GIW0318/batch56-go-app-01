package task

import (
	"errors"
	"time"
)

// 阶梯处置相关的错误码。
var (
	ErrNotImplemented     = errors.New("not implemented")
	ErrInvalidConfig      = errors.New("invalid ladder config")
	ErrInvalidCase        = errors.New("invalid moderation case")
	ErrCaseNotFound       = errors.New("moderation case not found")
	ErrInvalidLevel       = errors.New("invalid enforcement level")
	ErrApproverRequired   = errors.New("approver required")
	ErrManualStepTooLarge = errors.New("manual level step too large")
	ErrBadSnapshot        = errors.New("bad snapshot")
)

// LadderConfig 是阶梯处置配置。
type LadderConfig struct {
	Window            time.Duration
	EscalateThreshold int
	Cooldown          time.Duration
	MaxLevel          int
}

// ModerationCase 是一个作者处置案件。
// EffectiveTime 是案件真正生效的时刻，只有它参与滚动窗口。
type ModerationCase struct {
	ID            string
	AuthorID      string
	CreatedAt     time.Time
	EffectiveTime time.Time
	Effective     bool
}

// LevelChange 是一次档位变更。
type LevelChange struct {
	AuthorID      string
	From          int
	To            int
	Reason        string
	At            time.Time
	CooldownUntil time.Time
	Approver      string
}

// ManualAdjustment 是一次人工调档记录，含被拒绝的尝试。
type ManualAdjustment struct {
	AuthorID string
	From     int
	To       int
	Delta    int
	Approver string
	At       time.Time
	Accepted bool
	Reason   string
}

// ModerationEnforcementLadder 按滚动窗口维护作者的处置档位。
type ModerationEnforcementLadder struct {
	cfg LadderConfig
}

// NewModerationEnforcementLadder 创建一个阶梯处置管理器。
func NewModerationEnforcementLadder(cfg LadderConfig) (*ModerationEnforcementLadder, error) {
	return &ModerationEnforcementLadder{cfg: cfg}, ErrNotImplemented
}

// RegisterCase 登记一个处置案件。
func (l *ModerationEnforcementLadder) RegisterCase(c ModerationCase) error {
	return ErrNotImplemented
}

// EffectiveAt 把案件标记为生效并触发档位评估。
func (l *ModerationEnforcementLadder) EffectiveAt(caseID string, at time.Time) (LevelChange, error) {
	return LevelChange{}, ErrNotImplemented
}

// CurrentLevel 返回作者当前处置档位。
func (l *ModerationEnforcementLadder) CurrentLevel(authorID string) int {
	return 0
}

// Escalate 在窗口案件数达到门槛时升一档。
func (l *ModerationEnforcementLadder) Escalate(authorID string, at time.Time) (LevelChange, error) {
	return LevelChange{}, ErrNotImplemented
}

// CooldownUntil 返回作者的冷却截止时刻。
func (l *ModerationEnforcementLadder) CooldownUntil(authorID string) (time.Time, bool) {
	return time.Time{}, false
}

// ManualAdjust 执行一次人工调档。
func (l *ModerationEnforcementLadder) ManualAdjust(authorID string, delta int, approver string, at time.Time) (LevelChange, error) {
	return LevelChange{}, ErrNotImplemented
}

// EvaluateDowngrade 在满足条件时降一档。
func (l *ModerationEnforcementLadder) EvaluateDowngrade(authorID string, at time.Time) (LevelChange, error) {
	return LevelChange{}, ErrNotImplemented
}

// WindowCounts 返回以 at 为锚点的滚动窗口内已生效案件数。
func (l *ModerationEnforcementLadder) WindowCounts(authorID string, at time.Time) (int, error) {
	return 0, ErrNotImplemented
}

// Levels 返回作者档位变更历史。
func (l *ModerationEnforcementLadder) Levels(authorID string) []LevelChange {
	return nil
}

// Adjustments 返回作者人工调档记录。
func (l *ModerationEnforcementLadder) Adjustments(authorID string) []ManualAdjustment {
	return nil
}

// CaseOf 查询案件。
func (l *ModerationEnforcementLadder) CaseOf(caseID string) (ModerationCase, bool) {
	return ModerationCase{}, false
}

// Snapshot 导出案件、档位与冷却记录。
func (l *ModerationEnforcementLadder) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore 从快照恢复。
func (l *ModerationEnforcementLadder) Restore(data []byte) error {
	return ErrNotImplemented
}
