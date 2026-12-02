package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSchedule        = errors.New("invalid schedule definition")
	ErrScheduleExists         = errors.New("schedule already registered")
	ErrScheduleNotFound       = errors.New("schedule not found")
	ErrInvalidDowntime        = errors.New("invalid downtime interval")
	ErrInvalidNominal         = errors.New("nominal time is not on the schedule grid")
	ErrReasonRequired         = errors.New("skip reason is required")
	ErrOccurrenceSkipped      = errors.New("occurrence is already skipped")
	ErrOccurrenceMaterialized = errors.New("occurrence is already materialized")
	ErrBatchNotFound          = errors.New("compensation batch not found")
	ErrCompensationLaneFull   = errors.New("compensation lane is at its concurrency limit")
	ErrNormalLaneFull         = errors.New("normal lane is at its concurrency limit")
	ErrNoActiveCompensation   = errors.New("no active compensation slot to release")
	ErrInvalidSnapshot        = errors.New("invalid snapshot")
)

// Occurrence states.
const (
	StateMaterialized = "materialized"
	StateClaimed      = "claimed"
	StateDone         = "done"
	StateSkipped      = "skipped"
)

// Skip reasons recorded on occurrences that are not materialized.
const (
	ReasonOutsideWindow  = "outside_compensation_window"
	ReasonCollapsePolicy = "collapse_policy"
	ReasonManual         = "manual"
)

// Schedule is one recurring plan. Nominal points are First plus a whole
// number of Interval steps.
type Schedule struct {
	ID       string
	First    time.Time
	Interval time.Duration
}

// Downtime is one recorded outage interval for a schedule.
type Downtime struct {
	ScheduleID string
	From       time.Time
	To         time.Time
}

// Occurrence is one nominal point of a schedule together with its recorded
// state. Its identity is the schedule ID plus the nominal time.
type Occurrence struct {
	ScheduleID string
	Nominal    time.Time
	State      string
	Reason     string
}

// RecoveryResult describes one recovery pass: which points were materialized,
// which were registered as skipped, and which compensation batch was created.
type RecoveryResult struct {
	ScheduleID   string
	BatchID      string
	Materialized []Occurrence
	Skipped      []Occurrence
}

// CompensationBatch is the independent lane that carries recovered points.
type CompensationBatch struct {
	ID          string
	ScheduleID  string
	Limit       int
	Active      int
	Occurrences []Occurrence
}

// SchedulingMissedOccurrence tracks missed nominal points across outages and
// decides which points may be compensated after recovery.
type SchedulingMissedOccurrence struct {
}

// NewSchedulingMissedOccurrence creates a ledger with a compensation window,
// an independent compensation lane limit and a separate normal lane limit.
func NewSchedulingMissedOccurrence(compensationWindow time.Duration, compensationLimit, normalLimit int) *SchedulingMissedOccurrence {
	return &SchedulingMissedOccurrence{}
}

// RegisterSchedule registers one recurring schedule.
func (m *SchedulingMissedOccurrence) RegisterSchedule(s Schedule) error {
	return errNotImplemented
}

// MarkDowntime records an outage interval for one schedule.
func (m *SchedulingMissedOccurrence) MarkDowntime(scheduleID string, from, to time.Time) error {
	return errNotImplemented
}

// Collapse switches the collapse policy of one schedule.
func (m *SchedulingMissedOccurrence) Collapse(scheduleID string, enabled bool) error {
	return errNotImplemented
}

// Recover scans the recorded downtime of a schedule and materializes the
// nominal points inside the compensation window.
func (m *SchedulingMissedOccurrence) Recover(scheduleID string, now time.Time) (RecoveryResult, error) {
	return RecoveryResult{}, errNotImplemented
}

// Materialize materializes one nominal point of a schedule.
func (m *SchedulingMissedOccurrence) Materialize(scheduleID string, nominal time.Time) (Occurrence, error) {
	return Occurrence{}, errNotImplemented
}

// SkipOccurrence registers one nominal point as skipped with a reason.
func (m *SchedulingMissedOccurrence) SkipOccurrence(scheduleID string, nominal time.Time, reason string) error {
	return errNotImplemented
}

// Occurrences lists all recorded points of a schedule in nominal order.
func (m *SchedulingMissedOccurrence) Occurrences(scheduleID string) []Occurrence {
	return nil
}

// CompensationBatch returns one compensation batch by ID.
func (m *SchedulingMissedOccurrence) CompensationBatch(batchID string) (CompensationBatch, error) {
	return CompensationBatch{}, errNotImplemented
}

// ReserveCompensation takes one slot in the compensation lane of a batch.
func (m *SchedulingMissedOccurrence) ReserveCompensation(batchID string) (int, error) {
	return 0, errNotImplemented
}

// ReleaseCompensation returns one slot to the compensation lane of a batch.
func (m *SchedulingMissedOccurrence) ReleaseCompensation(batchID string) error {
	return errNotImplemented
}

// ReserveNormal takes one slot in the normal lane of a schedule.
func (m *SchedulingMissedOccurrence) ReserveNormal(scheduleID string) (int, error) {
	return 0, errNotImplemented
}

// Snapshot serializes the whole ledger.
func (m *SchedulingMissedOccurrence) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a ledger from a snapshot.
func (m *SchedulingMissedOccurrence) Restore(data []byte) error {
	return errNotImplemented
}
