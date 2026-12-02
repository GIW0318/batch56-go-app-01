package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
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

const (
	ladderSnapshotVersion = 1

	levelReasonWindowEscalation     = "window_escalation"
	levelReasonManualAdjustment     = "manual_adjustment"
	levelReasonDowngrade            = "two_clean_windows_downgrade"
	levelReasonBelowThreshold       = "window_count_below_threshold"
	levelReasonCooldownActive       = "cooldown_active"
	levelReasonSameDecisionAtTime   = "same_window_decision_already_recorded"
	levelReasonMaxLevelReached      = "max_level_reached"
	levelReasonDowngradeNotEligible = "two_clean_windows_not_satisfied"
	levelReasonManualNoop           = "manual_adjustment_without_level_change"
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

type ladderCaseRecord struct {
	Case        ModerationCase `json:"case"`
	Activated   bool           `json:"activated"`
	EffectiveAt time.Time      `json:"effective_at"`
	Result      LevelChange    `json:"result"`
}

type ladderAuthorState struct {
	Level            int                `json:"level"`
	CooldownUntil    time.Time          `json:"cooldown_until"`
	LastEscalationAt time.Time          `json:"last_escalation_at"`
	Changes          []LevelChange      `json:"changes"`
	Adjustments      []ManualAdjustment `json:"adjustments"`
}

type ladderSnapshot struct {
	Version int                           `json:"version"`
	Config  LadderConfig                  `json:"config"`
	Cases   map[string]*ladderCaseRecord  `json:"cases"`
	Authors map[string]*ladderAuthorState `json:"authors"`
}

// ModerationEnforcementLadder 按滚动窗口维护作者的处置档位。
type ModerationEnforcementLadder struct {
	mu      sync.Mutex
	cfg     LadderConfig
	cases   map[string]*ladderCaseRecord
	authors map[string]*ladderAuthorState
}

// NewModerationEnforcementLadder 创建一个阶梯处置管理器。
func NewModerationEnforcementLadder(cfg LadderConfig) (*ModerationEnforcementLadder, error) {
	if err := validateLadderConfig(cfg); err != nil {
		return nil, err
	}
	return &ModerationEnforcementLadder{
		cfg:     cfg,
		cases:   make(map[string]*ladderCaseRecord),
		authors: make(map[string]*ladderAuthorState),
	}, nil
}

func validateLadderConfig(cfg LadderConfig) error {
	switch {
	case cfg.Window <= 0:
		return fmt.Errorf("%w: window must be positive", ErrInvalidConfig)
	case cfg.EscalateThreshold <= 0:
		return fmt.Errorf("%w: escalation threshold must be positive", ErrInvalidConfig)
	case cfg.Cooldown < 0:
		return fmt.Errorf("%w: cooldown must be non-negative", ErrInvalidConfig)
	case cfg.MaxLevel <= 0:
		return fmt.Errorf("%w: max level must be positive", ErrInvalidConfig)
	default:
		return nil
	}
}

func (l *ModerationEnforcementLadder) authorLocked(authorID string) *ladderAuthorState {
	state := l.authors[authorID]
	if state == nil {
		state = &ladderAuthorState{}
		l.authors[authorID] = state
	}
	return state
}

// RegisterCase 登记一个处置案件。
func (l *ModerationEnforcementLadder) RegisterCase(c ModerationCase) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if c.ID == "" || c.AuthorID == "" || c.CreatedAt.IsZero() || c.EffectiveTime.IsZero() {
		return fmt.Errorf("%w: case id, author, created time and effective time are required", ErrInvalidCase)
	}
	if _, exists := l.cases[c.ID]; exists {
		return fmt.Errorf("%w: duplicate case id %q", ErrInvalidCase, c.ID)
	}

	l.cases[c.ID] = &ladderCaseRecord{Case: c}
	return nil
}

// EffectiveAt 把案件标记为生效并触发档位评估。
func (l *ModerationEnforcementLadder) EffectiveAt(caseID string, at time.Time) (LevelChange, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	record, exists := l.cases[caseID]
	if !exists {
		return LevelChange{}, fmt.Errorf("%w: %s", ErrCaseNotFound, caseID)
	}
	if record.Activated {
		return record.Result, nil
	}

	effectiveAt := at
	if effectiveAt.IsZero() {
		effectiveAt = record.Case.EffectiveTime
	}
	record.Activated = true
	record.EffectiveAt = effectiveAt
	record.Case.Effective = true
	record.Case.EffectiveTime = effectiveAt

	change := l.escalateLocked(record.Case.AuthorID, effectiveAt)
	record.Result = change
	return change, nil
}

// CurrentLevel 返回作者当前处置档位。
func (l *ModerationEnforcementLadder) CurrentLevel(authorID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if state := l.authors[authorID]; state != nil {
		return state.Level
	}
	return 0
}

// Escalate 在窗口案件数达到门槛时升一档。
func (l *ModerationEnforcementLadder) Escalate(authorID string, at time.Time) (LevelChange, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.escalateLocked(authorID, at), nil
}

func (l *ModerationEnforcementLadder) escalateLocked(authorID string, at time.Time) LevelChange {
	state := l.authorLocked(authorID)
	current := state.Level
	unchanged := LevelChange{
		AuthorID: authorID,
		From:     current,
		To:       current,
		At:       at,
	}

	if current >= l.cfg.MaxLevel {
		unchanged.Reason = levelReasonMaxLevelReached
		return unchanged
	}
	if !state.CooldownUntil.IsZero() && at.Before(state.CooldownUntil) {
		unchanged.Reason = levelReasonCooldownActive
		unchanged.CooldownUntil = state.CooldownUntil
		return unchanged
	}
	if !state.LastEscalationAt.IsZero() && at.Equal(state.LastEscalationAt) {
		unchanged.Reason = levelReasonSameDecisionAtTime
		unchanged.CooldownUntil = state.CooldownUntil
		return unchanged
	}
	if l.windowCountLocked(authorID, at) < l.cfg.EscalateThreshold {
		unchanged.Reason = levelReasonBelowThreshold
		return unchanged
	}

	next := current + 1
	cooldownUntil := at.Add(l.cfg.Cooldown)
	change := LevelChange{
		AuthorID:      authorID,
		From:          current,
		To:            next,
		Reason:        levelReasonWindowEscalation,
		At:            at,
		CooldownUntil: cooldownUntil,
	}

	state.Level = next
	state.CooldownUntil = cooldownUntil
	state.LastEscalationAt = at
	state.Changes = append(state.Changes, change)
	return change
}

// CooldownUntil 返回作者的冷却截止时刻。
func (l *ModerationEnforcementLadder) CooldownUntil(authorID string) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.authors[authorID]
	if state == nil || state.CooldownUntil.IsZero() {
		return time.Time{}, false
	}
	return state.CooldownUntil, true
}

// ManualAdjust 执行一次人工调档。
func (l *ModerationEnforcementLadder) ManualAdjust(authorID string, delta int, approver string, at time.Time) (LevelChange, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state := l.authorLocked(authorID)
	attempt := ManualAdjustment{
		AuthorID: authorID,
		From:     state.Level,
		To:       state.Level + delta,
		Delta:    delta,
		Approver: approver,
		At:       at,
	}

	if approver == "" {
		attempt.Accepted = false
		attempt.Reason = ErrApproverRequired.Error()
		state.Adjustments = append(state.Adjustments, attempt)
		return LevelChange{}, fmt.Errorf("%w", ErrApproverRequired)
	}
	if delta > 1 {
		attempt.Accepted = false
		attempt.Reason = ErrManualStepTooLarge.Error()
		state.Adjustments = append(state.Adjustments, attempt)
		return LevelChange{}, fmt.Errorf("%w", ErrManualStepTooLarge)
	}

	next := state.Level + delta
	if next < 0 {
		next = 0
	}
	if next > l.cfg.MaxLevel {
		next = l.cfg.MaxLevel
	}

	record := ManualAdjustment{
		AuthorID: authorID,
		From:     state.Level,
		To:       next,
		Delta:    delta,
		Approver: approver,
		At:       at,
		Accepted: true,
	}
	state.Adjustments = append(state.Adjustments, record)

	change := LevelChange{
		AuthorID: authorID,
		From:     state.Level,
		To:       next,
		Reason:   levelReasonManualAdjustment,
		At:       at,
		Approver: approver,
	}
	if next == state.Level {
		change.Reason = levelReasonManualNoop
		return change, nil
	}

	state.Level = next
	state.Changes = append(state.Changes, change)
	return change, nil
}

// EvaluateDowngrade 在满足条件时降一档。
func (l *ModerationEnforcementLadder) EvaluateDowngrade(authorID string, at time.Time) (LevelChange, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state := l.authorLocked(authorID)
	current := state.Level
	unchanged := LevelChange{
		AuthorID: authorID,
		From:     current,
		To:       current,
		At:       at,
		Reason:   levelReasonDowngradeNotEligible,
	}
	if current <= 0 {
		return unchanged, nil
	}

	if l.windowCountLocked(authorID, at) != 0 ||
		l.windowCountLocked(authorID, at.Add(-l.cfg.Window)) != 0 {
		return unchanged, nil
	}

	next := current - 1
	change := LevelChange{
		AuthorID: authorID,
		From:     current,
		To:       next,
		Reason:   levelReasonDowngrade,
		At:       at,
	}
	state.Level = next
	state.Changes = append(state.Changes, change)
	return change, nil
}

// WindowCounts 返回以 at 为锚点的滚动窗口内已生效案件数。
func (l *ModerationEnforcementLadder) WindowCounts(authorID string, at time.Time) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.windowCountLocked(authorID, at), nil
}

func (l *ModerationEnforcementLadder) windowCountLocked(authorID string, at time.Time) int {
	windowStart := at.Add(-l.cfg.Window)
	count := 0
	for _, record := range l.cases {
		if record.Case.AuthorID != authorID || !record.isEffective() {
			continue
		}
		effectiveAt := record.effectiveTime()
		if !effectiveAt.Before(windowStart) && !effectiveAt.After(at) {
			count++
		}
	}
	return count
}

func (r *ladderCaseRecord) isEffective() bool {
	return r.Activated || r.Case.Effective
}

func (r *ladderCaseRecord) effectiveTime() time.Time {
	if !r.EffectiveAt.IsZero() {
		return r.EffectiveAt
	}
	return r.Case.EffectiveTime
}

// Levels 返回作者档位变更历史。
func (l *ModerationEnforcementLadder) Levels(authorID string) []LevelChange {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.authors[authorID]
	if state == nil || len(state.Changes) == 0 {
		return nil
	}
	return append([]LevelChange(nil), state.Changes...)
}

// Adjustments 返回作者人工调档记录。
func (l *ModerationEnforcementLadder) Adjustments(authorID string) []ManualAdjustment {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.authors[authorID]
	if state == nil || len(state.Adjustments) == 0 {
		return nil
	}
	return append([]ManualAdjustment(nil), state.Adjustments...)
}

// CaseOf 查询案件。
func (l *ModerationEnforcementLadder) CaseOf(caseID string) (ModerationCase, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, exists := l.cases[caseID]
	if !exists {
		return ModerationCase{}, false
	}
	return record.Case, true
}

// Snapshot 导出案件、档位与冷却记录。
func (l *ModerationEnforcementLadder) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snapshot := ladderSnapshot{
		Version: ladderSnapshotVersion,
		Config:  l.cfg,
		Cases:   l.cases,
		Authors: l.authors,
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore 从快照恢复。
func (l *ModerationEnforcementLadder) Restore(data []byte) error {
	var snapshot ladderSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Version != ladderSnapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrBadSnapshot, snapshot.Version)
	}
	if err := validateLadderConfig(snapshot.Config); err != nil {
		return fmt.Errorf("%w: invalid snapshot config", ErrBadSnapshot)
	}
	if snapshot.Cases == nil || snapshot.Authors == nil {
		return fmt.Errorf("%w: missing snapshot tables", ErrBadSnapshot)
	}

	cases := make(map[string]*ladderCaseRecord, len(snapshot.Cases))
	for caseID, record := range snapshot.Cases {
		if record == nil || record.Case.ID != caseID || record.Case.AuthorID == "" ||
			record.Case.CreatedAt.IsZero() || record.Case.EffectiveTime.IsZero() {
			return fmt.Errorf("%w: invalid case record %q", ErrBadSnapshot, caseID)
		}
		if record.Activated && record.EffectiveAt.IsZero() {
			record.EffectiveAt = record.Case.EffectiveTime
		}
		cases[caseID] = record
	}

	authors := make(map[string]*ladderAuthorState, len(snapshot.Authors))
	for authorID, state := range snapshot.Authors {
		if state == nil {
			return fmt.Errorf("%w: nil author state %q", ErrBadSnapshot, authorID)
		}
		if state.Level < 0 || state.Level > snapshot.Config.MaxLevel {
			return fmt.Errorf("%w: author %q has invalid level %d: %w", ErrBadSnapshot, authorID, state.Level, ErrInvalidLevel)
		}
		for _, change := range state.Changes {
			if change.AuthorID != authorID || change.From < 0 || change.To < 0 ||
				change.From > snapshot.Config.MaxLevel || change.To > snapshot.Config.MaxLevel {
				return fmt.Errorf("%w: invalid level change for %q", ErrBadSnapshot, authorID)
			}
		}
		for _, adjustment := range state.Adjustments {
			if adjustment.AuthorID != authorID || adjustment.At.IsZero() {
				return fmt.Errorf("%w: invalid manual adjustment for %q", ErrBadSnapshot, authorID)
			}
		}
		authors[authorID] = state
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snapshot.Config
	l.cases = cases
	l.authors = authors
	return nil
}
