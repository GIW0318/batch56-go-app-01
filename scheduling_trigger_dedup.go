package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPlanID      = errors.New("invalid plan id")
	ErrInvalidNominalTime = errors.New("invalid nominal time")
	ErrInvalidRequestKey  = errors.New("invalid request key")
	ErrPlanExists         = errors.New("plan already registered")
	ErrPlanNotFound       = errors.New("plan not found")
	ErrPointNotFound      = errors.New("point not found")
	ErrPointInFlight      = errors.New("point already claimed")
	ErrPointNotClaimed    = errors.New("point is not claimed")
	ErrPointDone          = errors.New("point already completed")
	ErrPointNotPending    = errors.New("point is not pending")
	ErrSnapshotInvalid    = errors.New("invalid snapshot")
)

// Point kinds.
const (
	KindPlanned = "planned"
	KindManual  = "manual"
)

// Point states.
const (
	PointPending = "pending"
	PointClaimed = "claimed"
	PointDone    = "done"
)

// Manual trigger actions reported by TriggerOutcome.
const (
	ActionMarked       = "marked"
	ActionOpened       = "opened"
	ActionDeduplicated = "deduplicated"
)

// Point is one unit of scheduled work, either planned or opened by hand.
type Point struct {
	ID         string
	PlanID     string
	NominalAt  int64
	Kind       string
	State      string
	Manual     bool
	RequestKey string
	QueueSeq   int64
	Result     string
}

// TriggerOutcome reports what a manual trigger did to the plan.
type TriggerOutcome struct {
	Point  Point
	Action string
	Reused bool
}

// TriggerStats separates planned points from manual points.
type TriggerStats struct {
	PlannedPoints    int
	ManualPoints     int
	PlannedCompleted int
	ManualCompleted  int
}

// SchedulingTriggerDedup keeps planned points and manual requests on one
// queue so a manual trigger never runs the same nominal moment twice.
type SchedulingTriggerDedup struct {
}

// NewSchedulingTriggerDedup builds an empty dedup ledger.
func NewSchedulingTriggerDedup() *SchedulingTriggerDedup {
	return &SchedulingTriggerDedup{}
}

// RegisterPlan registers one plan together with its nominal moments.
func (s *SchedulingTriggerDedup) RegisterPlan(planID string, nominalAts []int64) error {
	return errNotImplemented
}

// ManualTrigger asks to run one plan at one nominal moment under a request key.
func (s *SchedulingTriggerDedup) ManualTrigger(planID string, nominalAt int64, requestKey string) (TriggerOutcome, error) {
	return TriggerOutcome{}, errNotImplemented
}

// AttachManual marks an existing point with a manual request key.
func (s *SchedulingTriggerDedup) AttachManual(pointID, requestKey string) (Point, error) {
	return Point{}, errNotImplemented
}

// OpenManualPoint opens an independent manual point.
func (s *SchedulingTriggerDedup) OpenManualPoint(planID string, nominalAt int64, requestKey string) (Point, error) {
	return Point{}, errNotImplemented
}

// Claim moves one point from pending to claimed.
func (s *SchedulingTriggerDedup) Claim(pointID string) (Point, error) {
	return Point{}, errNotImplemented
}

// Complete records the result of one claimed point.
func (s *SchedulingTriggerDedup) Complete(pointID, result string) (Point, error) {
	return Point{}, errNotImplemented
}

// RequestKey returns the stable request key of one plan moment.
func (s *SchedulingTriggerDedup) RequestKey(planID string, nominalAt int64) string {
	return ""
}

// Points returns every point in queue order.
func (s *SchedulingTriggerDedup) Points() []Point {
	return nil
}

// Stats reports planned and manual counts separately.
func (s *SchedulingTriggerDedup) Stats() TriggerStats {
	return TriggerStats{}
}

// Snapshot freezes points, marks and counters into a byte slice.
func (s *SchedulingTriggerDedup) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore rebuilds the ledger from a snapshot.
func (s *SchedulingTriggerDedup) Restore(data []byte) error {
	return errNotImplemented
}
