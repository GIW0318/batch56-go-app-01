// Package task holds the moderation reminder coalescer.
package task

import (
	"errors"
	"sync"
)

// Sentinel errors returned by the reminder coalescer.
var (
	ErrInvalidArgument    = errors.New("moderation: invalid argument")
	ErrCaseNotFound       = errors.New("moderation: case not found")
	ErrCaseExists         = errors.New("moderation: case already registered")
	ErrCaseHandled        = errors.New("moderation: case already handled")
	ErrReminderNotFound   = errors.New("moderation: reminder not found")
	ErrReminderDispatched = errors.New("moderation: reminder already dispatched")
	ErrReminderWithdrawn  = errors.New("moderation: reminder already withdrawn")
	ErrRosterUnset        = errors.New("moderation: duty roster not set")
	ErrInvalidSnapshot    = errors.New("moderation: invalid snapshot")
)

var errNotImplemented = errors.New("moderation: not implemented")

// Case statuses.
const (
	CaseOpen    = "open"
	CaseHandled = "handled"
)

// Reminder statuses.
const (
	ReminderPending    = "pending"
	ReminderDispatched = "dispatched"
	ReminderWithdrawn  = "withdrawn"
)

// Withdraw reasons.
const (
	ReasonCaseHandled = "case-handled"
)

// Reminder is one coalesced reminder of a case.
type Reminder struct {
	CaseID       string
	Thresholds   []int
	RosterID     string
	State        string
	Reason       string
	GeneratedAt  int64
	DispatchedAt int64
}

// CaseView is the duty view of one case.
type CaseView struct {
	CaseID         string
	Status         string
	Thresholds     []int
	ReminderStatus string
}

// Roster is a duty roster snapshot.
type Roster struct {
	ID      string
	Members []string
}

// WithdrawResult reports what handling a case did to its reminder.
type WithdrawResult struct {
	CaseID    string
	Withdrawn bool
	Reason    string
	Reminder  Reminder
}

// ModerationReminderCoalesce keeps cases, thresholds and reminders.
type ModerationReminderCoalesce struct {
	mu        sync.Mutex
	roster    Roster
	hasRoster bool
	cases     map[string]*caseState
}

type caseState struct {
	thresholds []int
	handled    bool
	reminder   *Reminder
}

// NewModerationReminderCoalesce returns an empty reminder coalescer.
func NewModerationReminderCoalesce() *ModerationReminderCoalesce {
	return &ModerationReminderCoalesce{}
}

// SetRoster installs the current duty roster.
func (m *ModerationReminderCoalesce) SetRoster(rosterID string, members []string) error {
	return errNotImplemented
}

// RosterSnapshot returns the current duty roster.
func (m *ModerationReminderCoalesce) RosterSnapshot() (Roster, error) {
	return Roster{}, errNotImplemented
}

// RegisterCase registers a case with its reminder thresholds.
func (m *ModerationReminderCoalesce) RegisterCase(caseID string, thresholds []int) error {
	return errNotImplemented
}

// AdjustThresholds replaces the thresholds used by future crossing checks.
func (m *ModerationReminderCoalesce) AdjustThresholds(caseID string, thresholds []int) error {
	return errNotImplemented
}

// Tick evaluates the crossed thresholds of a case at the given age.
func (m *ModerationReminderCoalesce) Tick(caseID string, ageMinutes int, now int64) ([]Reminder, error) {
	return nil, errNotImplemented
}

// GenerateReminder generates or coalesces the reminder of one threshold.
func (m *ModerationReminderCoalesce) GenerateReminder(caseID string, threshold int, now int64) (Reminder, error) {
	return Reminder{}, errNotImplemented
}

// Coalesce returns the coalesced reminder of a case.
func (m *ModerationReminderCoalesce) Coalesce(caseID string) (Reminder, error) {
	return Reminder{}, errNotImplemented
}

// Withdraw withdraws a pending reminder with the given reason.
func (m *ModerationReminderCoalesce) Withdraw(caseID, reason string) (Reminder, error) {
	return Reminder{}, errNotImplemented
}

// HandleCase marks a case handled and withdraws its pending reminder.
func (m *ModerationReminderCoalesce) HandleCase(caseID string, now int64) (WithdrawResult, error) {
	return WithdrawResult{}, errNotImplemented
}

// Dispatch delivers a pending reminder to its roster snapshot.
func (m *ModerationReminderCoalesce) Dispatch(caseID string, now int64) (Reminder, error) {
	return Reminder{}, errNotImplemented
}

// ReminderState returns the reminder of a case.
func (m *ModerationReminderCoalesce) ReminderState(caseID string) (Reminder, error) {
	return Reminder{}, errNotImplemented
}

// CaseState returns the duty view of a case.
func (m *ModerationReminderCoalesce) CaseState(caseID string) (CaseView, error) {
	return CaseView{}, errNotImplemented
}

// Snapshot serializes the coalescer state.
func (m *ModerationReminderCoalesce) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the coalescer state with a previously serialized snapshot.
func (m *ModerationReminderCoalesce) Restore(data []byte) error {
	return errNotImplemented
}
