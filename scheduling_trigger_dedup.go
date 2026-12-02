package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"sync"
)

var (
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

const (
	snapshotFormat  = "gsb/batch56-go-app-scheduler-05/scheduling_trigger_dedup"
	snapshotVersion = 1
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
//
// Every mutation and every read of a point's fields happens under mu;
// public methods return value copies so callers never observe a half
// updated point.
type SchedulingTriggerDedup struct {
	mu sync.Mutex

	// plans is the set of registered plan ids.
	plans map[string]struct{}

	// points holds every point by its stable identity. Pointers are only
	// dereferenced while mu is held.
	points map[string]*Point

	// queue is the authoritative queue order as point ids. Promoting a
	// marked pending point moves its id to the front; new manual points are
	// appended at the tail.
	queue []string

	// requestKeys maps a request key to the point identity that first
	// accepted it, giving idempotent dedup across trigger entries.
	requestKeys map[string]string

	// idSeq backs both point identities and the immutable QueueSeq value.
	idSeq int64
}

// NewSchedulingTriggerDedup builds an empty dedup ledger.
func NewSchedulingTriggerDedup() *SchedulingTriggerDedup {
	return &SchedulingTriggerDedup{
		plans:       make(map[string]struct{}),
		points:      make(map[string]*Point),
		queue:       make([]string, 0),
		requestKeys: make(map[string]string),
	}
}

// RegisterPlan registers one plan together with its nominal moments. The
// moments are validated (non-empty list, no duplicates) and the planned
// points are materialized in ascending nominal-time order; their identities
// and creation queue sequences are fixed at registration.
func (s *SchedulingTriggerDedup) RegisterPlan(planID string, nominalAts []int64) error {
	if planID == "" {
		return ErrInvalidPlanID
	}
	if len(nominalAts) == 0 {
		return ErrInvalidNominalTime
	}

	ats := append(make([]int64, 0, len(nominalAts)), nominalAts...)
	seen := make(map[int64]struct{}, len(ats))
	for _, at := range ats {
		if _, duplicate := seen[at]; duplicate {
			return ErrInvalidNominalTime
		}
		seen[at] = struct{}{}
	}
	sort.Slice(ats, func(i, j int) bool { return ats[i] < ats[j] })

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.plans[planID]; exists {
		return ErrPlanExists
	}

	s.plans[planID] = struct{}{}
	for _, at := range ats {
		s.addPlannedPointLocked(planID, at)
	}
	return nil
}

// ManualTrigger asks to run one plan at one nominal moment under a request
// key. The same request key always replays the first accepted point. A new
// key converges onto the existing pending planned point (mark + promote),
// is rejected while that point is in flight, or opens an independent manual
// point once the planned moment has already completed.
func (s *SchedulingTriggerDedup) ManualTrigger(planID string, nominalAt int64, requestKey string) (TriggerOutcome, error) {
	if requestKey == "" {
		return TriggerOutcome{}, ErrInvalidRequestKey
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.plans[planID]; !ok {
		return TriggerOutcome{}, ErrPlanNotFound
	}

	if pointID, ok := s.requestKeys[requestKey]; ok {
		if point, exists := s.points[pointID]; exists {
			return TriggerOutcome{Point: *point, Action: ActionDeduplicated, Reused: true}, nil
		}
	}

	planned := s.plannedPointLocked(planID, nominalAt)
	if planned == nil {
		return TriggerOutcome{}, ErrPointNotFound
	}

	switch planned.State {
	case PointPending:
		s.attachManualMarkLocked(planned, requestKey)
		s.promoteFrontLocked(planned.ID)
		return TriggerOutcome{Point: *planned, Action: ActionMarked, Reused: false}, nil
	case PointClaimed:
		return TriggerOutcome{}, ErrPointInFlight
	case PointDone:
		manual := s.addManualPointLocked(planID, nominalAt, requestKey)
		return TriggerOutcome{Point: *manual, Action: ActionOpened, Reused: false}, nil
	default:
		return TriggerOutcome{}, ErrPointNotPending
	}
}

// AttachManual marks an existing pending point with a manual request key and
// promotes it to the front of the queue. Claimed points are in flight and
// completed points are closed; both are rejected.
func (s *SchedulingTriggerDedup) AttachManual(pointID, requestKey string) (Point, error) {
	if requestKey == "" {
		return Point{}, ErrInvalidRequestKey
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	point, ok := s.points[pointID]
	if !ok {
		return Point{}, ErrPointNotFound
	}

	switch point.State {
	case PointClaimed:
		return Point{}, ErrPointInFlight
	case PointDone:
		return Point{}, ErrPointDone
	case PointPending:
	default:
		return Point{}, ErrPointNotPending
	}

	s.attachManualMarkLocked(point, requestKey)
	s.promoteFrontLocked(point.ID)
	return *point, nil
}

// OpenManualPoint opens an independent manual point for a registered plan.
// Reusing a request key returns the point that first accepted that key.
func (s *SchedulingTriggerDedup) OpenManualPoint(planID string, nominalAt int64, requestKey string) (Point, error) {
	if requestKey == "" {
		return Point{}, ErrInvalidRequestKey
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.plans[planID]; !ok {
		return Point{}, ErrPlanNotFound
	}

	if pointID, ok := s.requestKeys[requestKey]; ok {
		if point, exists := s.points[pointID]; exists {
			return *point, nil
		}
	}

	point := s.addManualPointLocked(planID, nominalAt, requestKey)
	return *point, nil
}

// Claim moves one pending point to claimed. The manual mark and request key
// are untouched.
func (s *SchedulingTriggerDedup) Claim(pointID string) (Point, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	point, ok := s.points[pointID]
	if !ok {
		return Point{}, ErrPointNotFound
	}

	switch point.State {
	case PointPending:
		point.State = PointClaimed
		return *point, nil
	case PointClaimed:
		return Point{}, ErrPointInFlight
	case PointDone:
		return Point{}, ErrPointDone
	default:
		return Point{}, ErrPointNotPending
	}
}

// Complete records the result of one claimed point and closes it.
func (s *SchedulingTriggerDedup) Complete(pointID, result string) (Point, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	point, ok := s.points[pointID]
	if !ok {
		return Point{}, ErrPointNotFound
	}

	switch point.State {
	case PointPending:
		return Point{}, ErrPointNotClaimed
	case PointDone:
		return Point{}, ErrPointDone
	case PointClaimed:
		point.State = PointDone
		point.Result = result
		return *point, nil
	default:
		return Point{}, ErrPointNotClaimed
	}
}

// RequestKey returns the stable, non-empty canonical request key for one plan
// moment. The encoding is injective in (planID, nominalAt): the final
// separator precedes the decimal nominal time, so distinct pairs never
// collide.
func (s *SchedulingTriggerDedup) RequestKey(planID string, nominalAt int64) string {
	return "sched-dedup-v1|" + planID + "|" + strconv.FormatInt(nominalAt, 10)
}

// Points returns every point in current queue order as value copies.
func (s *SchedulingTriggerDedup) Points() []Point {
	s.mu.Lock()
	defer s.mu.Unlock()

	points := make([]Point, 0, len(s.queue))
	for _, pointID := range s.queue {
		if point, ok := s.points[pointID]; ok {
			points = append(points, *point)
		}
	}
	return points
}

// Stats reports planned and manual counts separately; manual executions never
// contribute to planned counters.
func (s *SchedulingTriggerDedup) Stats() TriggerStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	var stats TriggerStats
	for _, point := range s.points {
		switch point.Kind {
		case KindPlanned:
			stats.PlannedPoints++
			if point.State == PointDone {
				stats.PlannedCompleted++
			}
		case KindManual:
			stats.ManualPoints++
			if point.State == PointDone {
				stats.ManualCompleted++
			}
		}
	}
	return stats
}

// snapshotPointDTO is the persisted shape of one point.
type snapshotPointDTO struct {
	ID         string `json:"id"`
	PlanID     string `json:"plan_id"`
	NominalAt  int64  `json:"nominal_at"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	Manual     bool   `json:"manual"`
	RequestKey string `json:"request_key"`
	QueueSeq   int64  `json:"queue_seq"`
	Result     string `json:"result"`
}

// snapshotCore is the versioned ledger payload covered by the checksum.
type snapshotCore struct {
	IDSeq       int64              `json:"id_seq"`
	Plans       []string           `json:"plans"`
	Points      []snapshotPointDTO `json:"points"`
	Queue       []string           `json:"queue"`
	RequestKeys map[string]string  `json:"request_keys"`
}

// snapshotEnvelope wraps the core with format/version and a checksum so
// truncated or tampered snapshots are rejected.
type snapshotEnvelope struct {
	Format   string          `json:"format"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Core     json.RawMessage `json:"core"`
}

// Snapshot freezes points, marks, request-key dedup and queue order into a
// checksummed byte slice.
func (s *SchedulingTriggerDedup) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	core := snapshotCore{
		IDSeq:       s.idSeq,
		Plans:       make([]string, 0, len(s.plans)),
		Points:      make([]snapshotPointDTO, 0, len(s.points)),
		Queue:       append(make([]string, 0, len(s.queue)), s.queue...),
		RequestKeys: make(map[string]string, len(s.requestKeys)),
	}
	for planID := range s.plans {
		core.Plans = append(core.Plans, planID)
	}
	sort.Strings(core.Plans)

	for _, pointID := range s.queue {
		point := s.points[pointID]
		core.Points = append(core.Points, snapshotPointDTO{
			ID:         point.ID,
			PlanID:     point.PlanID,
			NominalAt:  point.NominalAt,
			Kind:       point.Kind,
			State:      point.State,
			Manual:     point.Manual,
			RequestKey: point.RequestKey,
			QueueSeq:   point.QueueSeq,
			Result:     point.Result,
		})
	}
	for requestKey, pointID := range s.requestKeys {
		core.RequestKeys[requestKey] = pointID
	}

	coreBytes, err := json.Marshal(core)
	if err != nil {
		return nil, err
	}
	checksum := sha256.Sum256(coreBytes)
	envelope := snapshotEnvelope{
		Format:   snapshotFormat,
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(checksum[:]),
		Core:     coreBytes,
	}
	return json.Marshal(envelope)
}

// Restore rebuilds the ledger from a snapshot. The snapshot is fully parsed
// and validated before the live state is swapped, so a bad snapshot leaves
// the current ledger untouched and reports ErrSnapshotInvalid.
func (s *SchedulingTriggerDedup) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrSnapshotInvalid
	}
	if envelope.Format != snapshotFormat || envelope.Version != snapshotVersion || len(envelope.Core) == 0 {
		return ErrSnapshotInvalid
	}
	checksum := sha256.Sum256(envelope.Core)
	if hex.EncodeToString(checksum[:]) != envelope.Checksum {
		return ErrSnapshotInvalid
	}

	var core snapshotCore
	if err := json.Unmarshal(envelope.Core, &core); err != nil {
		return ErrSnapshotInvalid
	}

	next, err := buildRestoredLedger(&core)
	if err != nil {
		return ErrSnapshotInvalid
	}

	s.mu.Lock()
	s.plans = next.plans
	s.points = next.points
	s.queue = next.queue
	s.requestKeys = next.requestKeys
	s.idSeq = next.idSeq
	s.mu.Unlock()
	return nil
}

// restoredLedger is a fully validated replacement state.
type restoredLedger struct {
	plans       map[string]struct{}
	points      map[string]*Point
	queue       []string
	requestKeys map[string]string
	idSeq       int64
}

func buildRestoredLedger(core *snapshotCore) (*restoredLedger, error) {
	ledger := &restoredLedger{
		plans:       make(map[string]struct{}, len(core.Plans)),
		points:      make(map[string]*Point, len(core.Points)),
		queue:       make([]string, 0, len(core.Queue)),
		requestKeys: make(map[string]string, len(core.RequestKeys)),
		idSeq:       core.IDSeq,
	}

	for _, planID := range core.Plans {
		if planID == "" {
			return nil, ErrSnapshotInvalid
		}
		ledger.plans[planID] = struct{}{}
	}

	seenPoints := make(map[string]struct{}, len(core.Points))
	for i := range core.Points {
		dto := core.Points[i]
		if dto.ID == "" {
			return nil, ErrSnapshotInvalid
		}
		if _, duplicate := seenPoints[dto.ID]; duplicate {
			return nil, ErrSnapshotInvalid
		}
		seenPoints[dto.ID] = struct{}{}
		if dto.Kind != KindPlanned && dto.Kind != KindManual {
			return nil, ErrSnapshotInvalid
		}
		if dto.State != PointPending && dto.State != PointClaimed && dto.State != PointDone {
			return nil, ErrSnapshotInvalid
		}
		if dto.PlanID == "" {
			return nil, ErrSnapshotInvalid
		}
		if _, ok := ledger.plans[dto.PlanID]; !ok {
			return nil, ErrSnapshotInvalid
		}
		ledger.points[dto.ID] = &Point{
			ID:         dto.ID,
			PlanID:     dto.PlanID,
			NominalAt:  dto.NominalAt,
			Kind:       dto.Kind,
			State:      dto.State,
			Manual:     dto.Manual,
			RequestKey: dto.RequestKey,
			QueueSeq:   dto.QueueSeq,
			Result:     dto.Result,
		}
	}

	if len(core.Queue) != len(core.Points) {
		return nil, ErrSnapshotInvalid
	}
	seenQueue := make(map[string]struct{}, len(core.Queue))
	for _, pointID := range core.Queue {
		if pointID == "" {
			return nil, ErrSnapshotInvalid
		}
		if _, duplicate := seenQueue[pointID]; duplicate {
			return nil, ErrSnapshotInvalid
		}
		if _, ok := ledger.points[pointID]; !ok {
			return nil, ErrSnapshotInvalid
		}
		seenQueue[pointID] = struct{}{}
		ledger.queue = append(ledger.queue, pointID)
	}
	if len(seenQueue) != len(ledger.points) {
		return nil, ErrSnapshotInvalid
	}

	for requestKey, pointID := range core.RequestKeys {
		if requestKey == "" {
			return nil, ErrSnapshotInvalid
		}
		if _, ok := ledger.points[pointID]; !ok {
			return nil, ErrSnapshotInvalid
		}
		ledger.requestKeys[requestKey] = pointID
	}

	return ledger, nil
}

// addPlannedPointLocked materializes one planned point at the tail of the
// registration order. Caller holds mu.
func (s *SchedulingTriggerDedup) addPlannedPointLocked(planID string, nominalAt int64) *Point {
	seq := s.nextSequenceLocked()
	point := &Point{
		ID:        s.pointID(seq),
		PlanID:    planID,
		NominalAt: nominalAt,
		Kind:      KindPlanned,
		State:     PointPending,
		QueueSeq:  seq,
	}
	s.points[point.ID] = point
	s.queue = append(s.queue, point.ID)
	return point
}

// addManualPointLocked opens an independent manual point at the queue tail
// and binds the request key to it. Caller holds mu.
func (s *SchedulingTriggerDedup) addManualPointLocked(planID string, nominalAt int64, requestKey string) *Point {
	seq := s.nextSequenceLocked()
	point := &Point{
		ID:         s.pointID(seq),
		PlanID:     planID,
		NominalAt:  nominalAt,
		Kind:       KindManual,
		State:      PointPending,
		Manual:     true,
		RequestKey: requestKey,
		QueueSeq:   seq,
	}
	s.points[point.ID] = point
	s.queue = append(s.queue, point.ID)
	s.requestKeys[requestKey] = point.ID
	return point
}

// attachManualMarkLocked writes the manual mark and request key onto an
// existing point and records the key for dedup. Caller holds mu and the
// point is in pending state.
func (s *SchedulingTriggerDedup) attachManualMarkLocked(point *Point, requestKey string) {
	point.Manual = true
	point.RequestKey = requestKey
	s.requestKeys[requestKey] = point.ID
}

// promoteFrontLocked moves the given point id to the front of the queue.
// It is a no-op when the id is missing or already first. Caller holds mu.
func (s *SchedulingTriggerDedup) promoteFrontLocked(pointID string) {
	index := -1
	for i, queuedID := range s.queue {
		if queuedID == pointID {
			index = i
			break
		}
	}
	if index <= 0 {
		return
	}
	rest := make([]string, 0, len(s.queue)-1)
	rest = append(rest, s.queue[:index]...)
	rest = append(rest, s.queue[index+1:]...)
	s.queue = append([]string{pointID}, rest...)
}

// plannedPointLocked returns the unique planned point for one plan moment,
// or nil when the plan has no point at that nominal time. Caller holds mu.
func (s *SchedulingTriggerDedup) plannedPointLocked(planID string, nominalAt int64) *Point {
	for _, pointID := range s.queue {
		point := s.points[pointID]
		if point.Kind == KindPlanned && point.PlanID == planID && point.NominalAt == nominalAt {
			return point
		}
	}
	return nil
}

func (s *SchedulingTriggerDedup) nextSequenceLocked() int64 {
	s.idSeq++
	return s.idSeq
}

func (s *SchedulingTriggerDedup) pointID(seq int64) string {
	return "pt-" + strconv.FormatInt(seq, 10)
}
