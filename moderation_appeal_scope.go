package task

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidCase        = errors.New("invalid moderation case")
	ErrAppealNotAllowed   = errors.New("appeal is not allowed")
	ErrAppealAlreadyFiled = errors.New("appeal already filed")
	ErrAppealNotFiled     = errors.New("appeal has not been filed")
	ErrAppealNotAccepted  = errors.New("appeal has not been accepted")
	ErrAppealConcluded    = errors.New("appeal has been concluded")
	ErrRestoreNotAllowed  = errors.New("temporary restore is not allowed")
	ErrRestoreExists      = errors.New("a temporary restore window is already active")
	ErrInvalidWindow      = errors.New("invalid temporary restore window")
	ErrInvalidIncrement   = errors.New("invalid incremental action")
	ErrInvalidOutcome     = errors.New("invalid review outcome")
	ErrBadSnapshot        = errors.New("malformed moderation appeal snapshot")
	ErrIncrementSuspended = errors.New("incremental moderation is suspended")
)

// Case state values.
const (
	CaseActive         = "active"
	CaseAppealFiled    = "appeal_filed"
	CaseAppealAccepted = "appeal_accepted"
	CaseUpheld         = "upheld"
	CaseRevoked        = "revoked"
)

// Appeal state values.
const (
	AppealFiledState    = "filed"
	AppealAcceptedState = "accepted"
	AppealUpheldState   = "upheld"
	AppealRevokedState  = "revoked"
)

// Restore window state values.
const (
	WindowActive  = "active"
	WindowExpired = "expired"
	WindowRevoked = "revoked"
	WindowClosed  = "closed"
)

// Review outcome values.
const (
	OutcomeUpheld  = "upheld"
	OutcomeRevoked = "revoked"
)

// Appeal is the appeal filed for one moderation case.
type Appeal struct {
	ID         string
	FiledAt    int64
	AcceptedAt int64
	State      string
}

// RestoreWindow is one temporary visibility restore period.
type RestoreWindow struct {
	ID        string
	StartAt   int64
	ExpiresAt int64
	ClosedAt  int64
	State     string
}

// SideEffect is one effect of the original moderation decision.
type SideEffect struct {
	Name    string
	Removed bool
}

// ReviewResult is the conclusion of one appeal review.
type ReviewResult struct {
	Outcome  string
	Offset   int64
	EndAt    int64
	Voided   bool
	Restored []string
}

// AppealSnapshot is the recoverable picture of one appeal case.
type AppealSnapshot struct {
	CaseID      string
	EffectiveAt int64
	Duration    int64
	State       string
	Appeal      Appeal
	Windows     []RestoreWindow
	SideEffects []SideEffect
	Now         int64
}

// ModerationAppealScope keeps the appeal, restore windows and side effects of one case.
type ModerationAppealScope struct {
	caseID      string
	effectiveAt int64
	duration    int64
	state       string
	appeal      Appeal
	windows     []RestoreWindow
	effects     []SideEffect
	appealSeq   int
	windowSeq   int
}

// NewModerationAppealScope validates the moderation picture and starts an active case.
func NewModerationAppealScope(caseID string, effectiveAt, duration int64) (*ModerationAppealScope, error) {
	if caseID == "" || effectiveAt < 0 || duration <= 0 {
		return nil, ErrInvalidCase
	}
	return &ModerationAppealScope{
		caseID:      caseID,
		effectiveAt: effectiveAt,
		duration:    duration,
		state:       CaseActive,
		effects:     defaultSideEffects(),
	}, nil
}

// FileAppeal records an appeal for an active moderation case.
func (m *ModerationAppealScope) FileAppeal(at int64) (Appeal, error) {
	if m.concluded() {
		return Appeal{}, ErrAppealConcluded
	}
	if m.state != CaseActive {
		return Appeal{}, ErrAppealAlreadyFiled
	}
	if at < m.effectiveAt || at >= m.moderationEndAt() {
		return Appeal{}, ErrAppealNotAllowed
	}
	m.appealSeq++
	m.appeal = Appeal{
		ID:      fmt.Sprintf("appeal-%d", m.appealSeq),
		FiledAt: at,
		State:   AppealFiledState,
	}
	m.state = CaseAppealFiled
	return m.appeal, nil
}

// AcceptAppeal accepts the filed appeal and suspends incremental moderation.
func (m *ModerationAppealScope) AcceptAppeal(at int64) error {
	if m.concluded() {
		return ErrAppealConcluded
	}
	if m.state == CaseActive {
		return ErrAppealNotFiled
	}
	if m.state != CaseAppealFiled {
		return ErrAppealAlreadyFiled
	}
	m.appeal.AcceptedAt = at
	m.appeal.State = AppealAcceptedState
	m.state = CaseAppealAccepted
	return nil
}

// RequestTemporaryRestore opens one temporary visibility restore window.
func (m *ModerationAppealScope) RequestTemporaryRestore(now, expiresAt int64) (RestoreWindow, error) {
	if m.concluded() {
		return RestoreWindow{}, ErrAppealConcluded
	}
	if m.state != CaseAppealAccepted {
		return RestoreWindow{}, ErrAppealNotAccepted
	}
	if now < m.effectiveAt || expiresAt <= now || expiresAt > m.moderationEndAt() {
		return RestoreWindow{}, ErrInvalidWindow
	}
	// Absolute expiry reclaims a window automatically, even before an
	// explicit ExpireRestore check runs.
	m.sweepExpired(now)
	for _, window := range m.windows {
		if window.State == WindowActive {
			return RestoreWindow{}, ErrRestoreExists
		}
	}
	m.windowSeq++
	window := RestoreWindow{
		ID:        fmt.Sprintf("window-%d", m.windowSeq),
		StartAt:   now,
		ExpiresAt: expiresAt,
		State:     WindowActive,
	}
	m.windows = append(m.windows, window)
	return window, nil
}

// ExpireRestore reclaims every restore window whose expiry has passed.
func (m *ModerationAppealScope) ExpireRestore(now int64) (int, error) {
	return m.sweepExpired(now), nil
}

// ReviewAppeal routes the review to the upheld or revoked conclusion.
func (m *ModerationAppealScope) ReviewAppeal(outcome string, now int64) (ReviewResult, error) {
	switch outcome {
	case OutcomeUpheld:
		return m.Uphold(now)
	case OutcomeRevoked:
		return m.Revoke(now)
	default:
		return ReviewResult{}, ErrInvalidOutcome
	}
}

// Uphold keeps the original moderation decision.
func (m *ModerationAppealScope) Uphold(now int64) (ReviewResult, error) {
	if err := m.readyForReview(); err != nil {
		return ReviewResult{}, err
	}
	var offset int64
	for i := range m.windows {
		window := &m.windows[i]
		switch window.State {
		case WindowActive:
			// A conclusion at the expiry moment closes the window itself;
			// ExpireRestore then has nothing left to record, so it is counted once.
			window.State = WindowClosed
			window.ClosedAt = now
			offset += now - window.StartAt
		case WindowExpired, WindowClosed:
			offset += window.ClosedAt - window.StartAt
		}
	}
	m.appeal.State = AppealUpheldState
	m.state = CaseUpheld
	return ReviewResult{
		Outcome: OutcomeUpheld,
		Offset:  offset,
		EndAt:   m.moderationEndAt(),
		Voided:  false,
	}, nil
}

// Revoke voids the original moderation decision from the start.
func (m *ModerationAppealScope) Revoke(now int64) (ReviewResult, error) {
	if err := m.readyForReview(); err != nil {
		return ReviewResult{}, err
	}
	for i := range m.windows {
		window := &m.windows[i]
		if window.State == WindowActive {
			window.State = WindowRevoked
			window.ClosedAt = now
		}
	}
	restored := make([]string, 0, len(m.effects))
	for i := range m.effects {
		m.effects[i].Removed = false
		restored = append(restored, m.effects[i].Name)
	}
	m.appeal.State = AppealRevokedState
	m.state = CaseRevoked
	return ReviewResult{
		Outcome:  OutcomeRevoked,
		EndAt:    0,
		Voided:   true,
		Restored: restored,
	}, nil
}

// AppealState reports the appeal state.
func (m *ModerationAppealScope) AppealState() string {
	return m.appeal.State
}

// State reports the case state.
func (m *ModerationAppealScope) State() string {
	return m.state
}

// RestoreWindows returns the temporary restore windows in creation order.
func (m *ModerationAppealScope) RestoreWindows() []RestoreWindow {
	return append([]RestoreWindow(nil), m.windows...)
}

// ApplyIncrement applies one incremental moderation action.
func (m *ModerationAppealScope) ApplyIncrement(action string) error {
	if action == "" {
		return ErrInvalidIncrement
	}
	if m.state == CaseAppealAccepted {
		return ErrIncrementSuspended
	}
	return nil
}

// SideEffects returns the effects of the original decision.
func (m *ModerationAppealScope) SideEffects() []SideEffect {
	return append([]SideEffect(nil), m.effects...)
}

// ContentVisible tells whether the moderated content is visible at one moment.
func (m *ModerationAppealScope) ContentVisible(now int64) bool {
	if m.state == CaseRevoked {
		return true
	}
	for _, window := range m.windows {
		if window.State == WindowActive && window.StartAt <= now && now < window.ExpiresAt {
			return true
		}
	}
	return false
}

// ModerationEndAt reports the end of the original moderation period.
func (m *ModerationAppealScope) ModerationEndAt() int64 {
	if m.state == CaseRevoked {
		return 0
	}
	return m.moderationEndAt()
}

// Snapshot exports the recoverable state of the case.
func (m *ModerationAppealScope) Snapshot() AppealSnapshot {
	return AppealSnapshot{
		CaseID:      m.caseID,
		EffectiveAt: m.effectiveAt,
		Duration:    m.duration,
		State:       m.state,
		Appeal:      m.appeal,
		Windows:     append([]RestoreWindow(nil), m.windows...),
		SideEffects: append([]SideEffect(nil), m.effects...),
	}
}

// Restore replaces the case state with a validated snapshot.
func (m *ModerationAppealScope) Restore(snap AppealSnapshot) error {
	if err := validateSnapshot(snap); err != nil {
		return err
	}
	m.caseID = snap.CaseID
	m.effectiveAt = snap.EffectiveAt
	m.duration = snap.Duration
	m.state = snap.State
	m.appeal = snap.Appeal
	m.windows = append([]RestoreWindow(nil), snap.Windows...)
	m.effects = append([]SideEffect(nil), snap.SideEffects...)
	if m.appeal.ID != "" {
		m.appealSeq = 1
	} else {
		m.appealSeq = 0
	}
	m.windowSeq = len(m.windows)
	return nil
}

func (m *ModerationAppealScope) moderationEndAt() int64 {
	return m.effectiveAt + m.duration
}

func (m *ModerationAppealScope) concluded() bool {
	return m.state == CaseUpheld || m.state == CaseRevoked
}

func (m *ModerationAppealScope) readyForReview() error {
	if m.concluded() {
		return ErrAppealConcluded
	}
	if m.state == CaseActive {
		return ErrAppealNotFiled
	}
	if m.state != CaseAppealAccepted {
		return ErrAppealNotAccepted
	}
	return nil
}

func (m *ModerationAppealScope) sweepExpired(now int64) int {
	count := 0
	for i := range m.windows {
		window := &m.windows[i]
		if window.State == WindowActive && window.ExpiresAt <= now {
			window.State = WindowExpired
			window.ClosedAt = window.ExpiresAt
			count++
		}
	}
	return count
}

func defaultSideEffects() []SideEffect {
	return []SideEffect{
		{Name: "visibility", Removed: true},
		{Name: "recommendation", Removed: true},
		{Name: "search_index", Removed: true},
	}
}

var validCaseStates = map[string]bool{
	CaseActive:         true,
	CaseAppealFiled:    true,
	CaseAppealAccepted: true,
	CaseUpheld:         true,
	CaseRevoked:        true,
}

var validWindowStates = map[string]bool{
	WindowActive:  true,
	WindowExpired: true,
	WindowRevoked: true,
	WindowClosed:  true,
}

var expectedAppealState = map[string]string{
	CaseActive:         "",
	CaseAppealFiled:    AppealFiledState,
	CaseAppealAccepted: AppealAcceptedState,
	CaseUpheld:         AppealUpheldState,
	CaseRevoked:        AppealRevokedState,
}

func validateSnapshot(snap AppealSnapshot) error {
	if snap.CaseID == "" || snap.EffectiveAt < 0 || snap.Duration <= 0 {
		return ErrBadSnapshot
	}
	if !validCaseStates[snap.State] {
		return ErrBadSnapshot
	}
	if snap.Appeal.State != expectedAppealState[snap.State] {
		return ErrBadSnapshot
	}
	end := snap.EffectiveAt + snap.Duration
	for _, window := range snap.Windows {
		if !validWindowStates[window.State] {
			return ErrBadSnapshot
		}
		if window.StartAt < snap.EffectiveAt || window.ExpiresAt <= window.StartAt || window.ExpiresAt > end {
			return ErrBadSnapshot
		}
	}
	wantNames := []string{"visibility", "recommendation", "search_index"}
	if len(snap.SideEffects) != len(wantNames) {
		return ErrBadSnapshot
	}
	for i, name := range wantNames {
		if snap.SideEffects[i].Name != name {
			return ErrBadSnapshot
		}
	}
	return nil
}
