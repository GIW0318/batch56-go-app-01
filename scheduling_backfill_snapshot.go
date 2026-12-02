package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidPlan       = errors.New("invalid plan id")
	ErrInvalidDefinition = errors.New("invalid plan definition")
	ErrNoDefinition      = errors.New("no definition effective at the nominal instant")
	ErrPlanNotFound      = errors.New("plan has no published definition")
	ErrBatchExists       = errors.New("backfill batch already exists")
	ErrBatchNotFound     = errors.New("backfill batch not found")
	ErrInvalidBackfill   = errors.New("invalid backfill window or options")
	ErrBackfillCompleted = errors.New("backfill batch already completed")
	ErrSnapshotCorrupt   = errors.New("snapshot is corrupt")
)

const (
	// MaxBackfillConcurrency is the hard ceiling for one backfill batch.
	MaxBackfillConcurrency = 4

	BatchStatusPlanned   = "planned"
	BatchStatusCompleted = "completed"

	SkipReasonNoDefinition = "no_definition"
)

// PlanDefinition is one immutable generation of a plan definition.
type PlanDefinition struct {
	PlanID      string
	Version     int
	EffectiveAt int64
	Slots       []string
}

// PlanPoint is one materialized plan point pinned to a definition version.
type PlanPoint struct {
	PlanID        string
	NominalAt     int64
	PinnedVersion int
}

// BackfillResult is the replayed or skipped outcome for one nominal instant.
type BackfillResult struct {
	NominalAt int64
	Version   int
	Slots     []string
	Skipped   bool
	Reason    string
}

// BackfillBatch is one independent replay batch over a past window.
type BackfillBatch struct {
	BatchID     string
	PlanID      string
	From        int64
	To          int64
	Step        int64
	Source      string
	Concurrency int
	Status      string
	Results     []BackfillResult
}

// PlanStats only counts points materialized by normal plan activity.
type PlanStats struct {
	PlanID       string
	Materialized int
}

// SchedulingBackfillSnapshot owns plan definition generations, materialized
// points and backfill batches.
type SchedulingBackfillSnapshot struct {
}

// NewSchedulingBackfillSnapshot returns an empty store.
func NewSchedulingBackfillSnapshot() *SchedulingBackfillSnapshot {
	return &SchedulingBackfillSnapshot{}
}

// PublishDefinition appends a new definition generation for a plan.
func (s *SchedulingBackfillSnapshot) PublishDefinition(planID string, effectiveAt int64, slots []string) (PlanDefinition, error) {
	return PlanDefinition{}, errNotImplemented
}

// Materialize pins the definition effective at the nominal instant.
func (s *SchedulingBackfillSnapshot) Materialize(planID string, nominalAt int64) (PlanPoint, error) {
	return PlanPoint{}, errNotImplemented
}

// SelectDefinition reports the definition effective at the nominal instant.
func (s *SchedulingBackfillSnapshot) SelectDefinition(planID string, nominalAt int64) (PlanDefinition, error) {
	return PlanDefinition{}, errNotImplemented
}

// PlanBackfill registers an independent backfill batch.
func (s *SchedulingBackfillSnapshot) PlanBackfill(batchID, planID string, from, to, step int64, source string, concurrency int) (BackfillBatch, error) {
	return BackfillBatch{}, errNotImplemented
}

// RunBackfill replays every nominal instant in the batch with its own version.
func (s *SchedulingBackfillSnapshot) RunBackfill(batchID string) (BackfillBatch, error) {
	return BackfillBatch{}, errNotImplemented
}

// SkipMissing lists the points that had no definition inside the batch window.
func (s *SchedulingBackfillSnapshot) SkipMissing(batchID string) ([]BackfillResult, error) {
	return nil, errNotImplemented
}

// Versions lists the definition generations of a plan in version order.
func (s *SchedulingBackfillSnapshot) Versions(planID string) ([]PlanDefinition, error) {
	return nil, errNotImplemented
}

// Backfills lists the replay batches of a plan.
func (s *SchedulingBackfillSnapshot) Backfills(planID string) ([]BackfillBatch, error) {
	return nil, errNotImplemented
}

// PlanStats reports normal plan statistics only.
func (s *SchedulingBackfillSnapshot) PlanStats(planID string) (PlanStats, error) {
	return PlanStats{}, errNotImplemented
}

// Snapshot serializes definitions, points and backfill batches.
func (s *SchedulingBackfillSnapshot) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the store content from a snapshot.
func (s *SchedulingBackfillSnapshot) Restore(data []byte) error {
	return errNotImplemented
}
