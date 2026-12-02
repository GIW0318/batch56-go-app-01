package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Priority classes accepted by Enqueue.
const (
	ClassNormal = "normal"
	ClassHigh   = "high"
)

// Enqueue result statuses.
const (
	StatusQueued          = "queued"
	StatusOverflowSkipped = "overflow_skipped"
)

// Skip record kinds kept by the arbiter.
const (
	SkipOverflow  = "overflow"
	SkipPreempted = "preempted"
)

// Errors returned by SchedulingSlotPreemption.
var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrDuplicatePoint    = errors.New("duplicate point")
	ErrUnknownPoint      = errors.New("unknown point")
	ErrUnknownRun        = errors.New("unknown run")
	ErrPreemptNotAllowed = errors.New("preemption not allowed")
	ErrNotSafePoint      = errors.New("not at a safe point")
	ErrUninterruptible   = errors.New("uninterruptible segment")
)

// EnqueueResult reports where a plan point ended up after Enqueue.
type EnqueueResult struct {
	ID       string
	Status   string
	QueueLen int
}

// QueueEntry is one plan point waiting for a slot.
type QueueEntry struct {
	ID        string
	NominalAt int64
	Priority  string
	Retries   int
}

// Slot is one plan point currently holding an execution slot.
type Slot struct {
	ID            string
	NominalAt     int64
	Priority      string
	SafePoint     bool
	Interruptible bool
}

// PreemptResult reports the outcome of a preemption request.
type PreemptResult struct {
	HighID      string
	PreemptedID string
	HighRunning bool
	LowRetries  int
}

// SkipRecord keeps one overflow or preempted skip.
type SkipRecord struct {
	ID   string
	Kind string
}

type pointState uint8

const (
	pointQueued pointState = iota + 1
	pointRunning
	pointFinished
	pointOverflowSkipped
	pointPreempted
)

type point struct {
	id            string
	nominalAt     int64
	priority      string
	retries       int
	order         uint64
	state         pointState
	safePoint     bool
	interruptible bool
}

const snapshotVersion = 1

type snapshotPoint struct {
	ID            string `json:"id"`
	NominalAt     int64  `json:"nominal_at"`
	Priority      string `json:"priority"`
	Retries       int    `json:"retries"`
	Order         uint64 `json:"order"`
	State         string `json:"state"`
	SafePoint     bool   `json:"safe_point"`
	Interruptible bool   `json:"interruptible"`
}

type snapshotSkip struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type snapshotData struct {
	Version       int             `json:"version"`
	MaxConcurrent int             `json:"max_concurrent"`
	QueueCap      int             `json:"queue_cap"`
	NextOrder     uint64          `json:"next_order"`
	Points        []snapshotPoint `json:"points"`
	Queue         []string        `json:"queue"`
	Running       []string        `json:"running"`
	PendingResume []string        `json:"pending_resume"`
	Skips         []snapshotSkip  `json:"skips"`
}

// SchedulingSlotPreemption arbitrates concurrent execution slots, their waiting
// queue and preemption between priority classes.
type SchedulingSlotPreemption struct {
	mu sync.Mutex

	maxConcurrent int
	queueCap      int
	nextOrder     uint64

	points        map[string]*point
	queue         []*point
	running       []*point
	pendingResume []*point
	skips         []SkipRecord
}

// NewSchedulingSlotPreemption creates an arbiter with the given concurrency and
// queue limits. Values below one are treated as one.
func NewSchedulingSlotPreemption(maxConcurrent, queueCap int) *SchedulingSlotPreemption {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	if queueCap < 1 {
		queueCap = 1
	}
	return &SchedulingSlotPreemption{
		maxConcurrent: maxConcurrent,
		queueCap:      queueCap,
		points:        make(map[string]*point),
	}
}

// Enqueue registers a plan point with its nominal moment and priority class.
func (s *SchedulingSlotPreemption) Enqueue(id string, nominalAt int64, priority string) (EnqueueResult, error) {
	if id == "" {
		return EnqueueResult{}, fmt.Errorf("%w: point id is empty", ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.points[id]; exists {
		return EnqueueResult{}, ErrDuplicatePoint
	}

	s.nextOrder++
	p := &point{
		id:            id,
		nominalAt:     nominalAt,
		priority:      priority,
		order:         s.nextOrder,
		interruptible: true,
	}
	s.points[id] = p

	if len(s.queue) >= s.queueCap {
		p.state = pointOverflowSkipped
		s.skips = append(s.skips, SkipRecord{ID: id, Kind: SkipOverflow})
		return EnqueueResult{
			ID:       id,
			Status:   StatusOverflowSkipped,
			QueueLen: len(s.queue),
		}, nil
	}

	p.state = pointQueued
	s.insertQueue(p)
	return EnqueueResult{
		ID:       id,
		Status:   StatusQueued,
		QueueLen: len(s.queue),
	}, nil
}

// AcquireSlot takes the earliest queued point into a free execution slot.
func (s *SchedulingSlotPreemption) AcquireSlot() (QueueEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.running) >= s.maxConcurrent || len(s.queue) == 0 {
		return QueueEntry{}, false, nil
	}

	p := s.queue[0]
	copy(s.queue, s.queue[1:])
	s.queue[len(s.queue)-1] = nil
	s.queue = s.queue[:len(s.queue)-1]

	p.state = pointRunning
	p.safePoint = false
	p.interruptible = true
	s.running = append(s.running, p)
	return queueEntry(p), true, nil
}

// ReleaseSlot ends the run of the given point and frees its slot.
func (s *SchedulingSlotPreemption) ReleaseSlot(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.runningIndex(id)
	if idx < 0 {
		return ErrUnknownRun
	}
	p := s.running[idx]
	copy(s.running, s.running[idx+1:])
	s.running[len(s.running)-1] = nil
	s.running = s.running[:len(s.running)-1]
	p.state = pointFinished
	p.safePoint = false
	return nil
}

// MarkSafePoint records whether the given running point is at a safe point.
func (s *SchedulingSlotPreemption) MarkSafePoint(id string, safe bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.runningIndex(id)
	if idx < 0 {
		return ErrUnknownRun
	}
	s.running[idx].safePoint = safe
	return nil
}

// MarkUninterruptible records whether the given running point is inside an
// uninterruptible segment.
func (s *SchedulingSlotPreemption) MarkUninterruptible(id string, blocked bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.runningIndex(id)
	if idx < 0 {
		return ErrUnknownRun
	}
	s.running[idx].interruptible = !blocked
	return nil
}

// RecordRetry adds one retry to the given point and returns its retry count.
func (s *SchedulingSlotPreemption) RecordRetry(id string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.points[id]
	if !ok {
		return 0, ErrUnknownPoint
	}
	p.retries++
	return p.retries, nil
}

// Preempt lets a high priority queued point take over a running low priority one.
func (s *SchedulingSlotPreemption) Preempt(highID, lowID string) (PreemptResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	high, ok := s.points[highID]
	if !ok || high.state != pointQueued {
		return PreemptResult{}, ErrUnknownPoint
	}

	low, ok := s.points[lowID]
	if !ok || low.state != pointRunning {
		return PreemptResult{}, ErrUnknownRun
	}

	if !isHighPriority(high.priority) || isHighPriority(low.priority) {
		return PreemptResult{}, ErrPreemptNotAllowed
	}
	if !low.safePoint {
		return PreemptResult{}, ErrNotSafePoint
	}
	if !low.interruptible {
		return PreemptResult{}, ErrUninterruptible
	}

	queueIdx := s.queueIndex(highID)
	if queueIdx < 0 {
		return PreemptResult{}, ErrUnknownPoint
	}
	copy(s.queue, s.queue[queueIdx+1:])
	s.queue[len(s.queue)-1] = nil
	s.queue = s.queue[:len(s.queue)-1]

	runIdx := s.runningIndex(lowID)
	if runIdx < 0 {
		return PreemptResult{}, ErrUnknownRun
	}
	copy(s.running, s.running[runIdx+1:])
	s.running[len(s.running)-1] = nil
	s.running = s.running[:len(s.running)-1]

	low.state = pointPreempted
	low.safePoint = false
	s.skips = append(s.skips, SkipRecord{ID: low.id, Kind: SkipPreempted})
	s.pendingResume = append(s.pendingResume, low)

	high.state = pointRunning
	high.safePoint = false
	high.interruptible = true
	s.running = append(s.running, high)

	return PreemptResult{
		HighID:      high.id,
		PreemptedID: low.id,
		HighRunning: true,
		LowRetries:  low.retries,
	}, nil
}

// ResumeQueued puts preempted points back into the queue and returns their IDs.
func (s *SchedulingSlotPreemption) ResumeQueued() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	var resumed []string
	remaining := make([]*point, 0, len(s.pendingResume))
	for _, p := range s.pendingResume {
		if p.state != pointPreempted {
			continue
		}
		if len(s.queue) >= s.queueCap {
			remaining = append(remaining, p)
			continue
		}
		p.state = pointQueued
		s.insertQueue(p)
		resumed = append(resumed, p.id)
	}
	s.pendingResume = remaining
	return resumed
}

// QueueState returns the waiting points in queue order.
func (s *SchedulingSlotPreemption) QueueState() []QueueEntry {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries := make([]QueueEntry, 0, len(s.queue))
	for _, p := range s.queue {
		entries = append(entries, queueEntry(p))
	}
	return entries
}

// Slots returns the points currently holding an execution slot.
func (s *SchedulingSlotPreemption) Slots() []Slot {
	s.mu.Lock()
	defer s.mu.Unlock()

	slots := make([]Slot, 0, len(s.running))
	for _, p := range s.running {
		slots = append(slots, Slot{
			ID:            p.id,
			NominalAt:     p.nominalAt,
			Priority:      p.priority,
			SafePoint:     p.safePoint,
			Interruptible: p.interruptible,
		})
	}
	return slots
}

// SkipRecords returns overflow and preempted skip records in creation order.
func (s *SchedulingSlotPreemption) SkipRecords() []SkipRecord {
	s.mu.Lock()
	defer s.mu.Unlock()

	records := make([]SkipRecord, len(s.skips))
	copy(records, s.skips)
	return records
}

// Snapshot serialises the queue, the running slots, skip records and retries.
func (s *SchedulingSlotPreemption) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snap := snapshotData{
		Version:       snapshotVersion,
		MaxConcurrent: s.maxConcurrent,
		QueueCap:      s.queueCap,
		NextOrder:     s.nextOrder,
		Points:        make([]snapshotPoint, 0, len(s.points)),
		Queue:         make([]string, 0, len(s.queue)),
		Running:       make([]string, 0, len(s.running)),
		PendingResume: make([]string, 0, len(s.pendingResume)),
		Skips:         make([]snapshotSkip, 0, len(s.skips)),
	}

	for _, p := range s.points {
		snap.Points = append(snap.Points, snapshotPoint{
			ID:            p.id,
			NominalAt:     p.nominalAt,
			Priority:      p.priority,
			Retries:       p.retries,
			Order:         p.order,
			State:         stateName(p.state),
			SafePoint:     p.safePoint,
			Interruptible: p.interruptible,
		})
	}
	sort.Slice(snap.Points, func(i, j int) bool {
		if snap.Points[i].Order != snap.Points[j].Order {
			return snap.Points[i].Order < snap.Points[j].Order
		}
		return snap.Points[i].ID < snap.Points[j].ID
	})
	for _, p := range s.queue {
		snap.Queue = append(snap.Queue, p.id)
	}
	for _, p := range s.running {
		snap.Running = append(snap.Running, p.id)
	}
	for _, p := range s.pendingResume {
		snap.PendingResume = append(snap.PendingResume, p.id)
	}
	for _, rec := range s.skips {
		snap.Skips = append(snap.Skips, snapshotSkip{ID: rec.ID, Kind: rec.Kind})
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("%w: encode snapshot: %v", ErrInvalidArgument, err)
	}
	return data, nil
}

// Restore rebuilds the arbiter state from a snapshot.
func (s *SchedulingSlotPreemption) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot", ErrInvalidArgument)
	}

	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: decode snapshot: %v", ErrInvalidArgument, err)
	}
	if snap.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrInvalidArgument, snap.Version)
	}
	if snap.MaxConcurrent < 1 || snap.QueueCap < 1 {
		return fmt.Errorf("%w: snapshot limits must be positive", ErrInvalidArgument)
	}

	points := make(map[string]*point, len(snap.Points))
	orderSeen := make(map[uint64]bool, len(snap.Points))
	var maxOrder uint64
	for _, sp := range snap.Points {
		if sp.ID == "" {
			return fmt.Errorf("%w: snapshot point has empty id", ErrInvalidArgument)
		}
		if _, exists := points[sp.ID]; exists {
			return fmt.Errorf("%w: duplicate snapshot point %q", ErrInvalidArgument, sp.ID)
		}
		if orderSeen[sp.Order] {
			return fmt.Errorf("%w: duplicate point order %d", ErrInvalidArgument, sp.Order)
		}
		orderSeen[sp.Order] = true
		if sp.Order > maxOrder {
			maxOrder = sp.Order
		}
		state, ok := parsePointState(sp.State)
		if !ok {
			return fmt.Errorf("%w: invalid state %q for point %q", ErrInvalidArgument, sp.State, sp.ID)
		}
		points[sp.ID] = &point{
			id:            sp.ID,
			nominalAt:     sp.NominalAt,
			priority:      sp.Priority,
			retries:       sp.Retries,
			order:         sp.Order,
			state:         state,
			safePoint:     sp.SafePoint,
			interruptible: sp.Interruptible,
		}
	}
	if snap.NextOrder < maxOrder {
		return fmt.Errorf("%w: next order precedes existing points", ErrInvalidArgument)
	}

	queue := make([]*point, 0, len(snap.Queue))
	running := make([]*point, 0, len(snap.Running))
	pending := make([]*point, 0, len(snap.PendingResume))
	placed := make(map[string]bool, len(snap.Queue)+len(snap.Running)+len(snap.PendingResume))

	place := func(id, wantState string, want pointState) (*point, error) {
		p, ok := points[id]
		if !ok {
			return nil, fmt.Errorf("%w: unknown point %q", ErrInvalidArgument, id)
		}
		if placed[id] {
			return nil, fmt.Errorf("%w: point %q appears in multiple states", ErrInvalidArgument, id)
		}
		if p.state != want {
			return nil, fmt.Errorf("%w: point %q state is %s, want %s", ErrInvalidArgument, id, stateName(p.state), wantState)
		}
		placed[id] = true
		return p, nil
	}

	for _, id := range snap.Queue {
		p, err := place(id, stateName(pointQueued), pointQueued)
		if err != nil {
			return err
		}
		queue = append(queue, p)
	}
	for _, id := range snap.Running {
		p, err := place(id, stateName(pointRunning), pointRunning)
		if err != nil {
			return err
		}
		running = append(running, p)
	}
	for _, id := range snap.PendingResume {
		p, err := place(id, stateName(pointPreempted), pointPreempted)
		if err != nil {
			return err
		}
		pending = append(pending, p)
	}

	if len(queue) > snap.QueueCap {
		return fmt.Errorf("%w: snapshot queue exceeds queue cap", ErrInvalidArgument)
	}
	if len(running) > snap.MaxConcurrent {
		return fmt.Errorf("%w: snapshot running exceeds concurrency cap", ErrInvalidArgument)
	}
	for _, p := range points {
		switch p.state {
		case pointQueued:
			if !placed[p.id] {
				return fmt.Errorf("%w: queued point %q is absent from queue", ErrInvalidArgument, p.id)
			}
		case pointRunning:
			if !placed[p.id] {
				return fmt.Errorf("%w: running point %q is absent from slots", ErrInvalidArgument, p.id)
			}
		case pointPreempted:
			if !placed[p.id] {
				return fmt.Errorf("%w: preempted point %q is absent from pending resume", ErrInvalidArgument, p.id)
			}
		}
	}

	skips := make([]SkipRecord, 0, len(snap.Skips))
	for _, rec := range snap.Skips {
		if rec.Kind != SkipOverflow && rec.Kind != SkipPreempted {
			return fmt.Errorf("%w: invalid skip kind %q", ErrInvalidArgument, rec.Kind)
		}
		if _, ok := points[rec.ID]; !ok {
			return fmt.Errorf("%w: skip record references unknown point %q", ErrInvalidArgument, rec.ID)
		}
		skips = append(skips, SkipRecord{ID: rec.ID, Kind: rec.Kind})
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.maxConcurrent = snap.MaxConcurrent
	s.queueCap = snap.QueueCap
	s.nextOrder = snap.NextOrder
	s.points = points
	s.queue = queue
	s.running = running
	s.pendingResume = pending
	s.skips = skips
	return nil
}

func (s *SchedulingSlotPreemption) insertQueue(p *point) {
	idx := sort.Search(len(s.queue), func(i int) bool {
		if s.queue[i].nominalAt != p.nominalAt {
			return s.queue[i].nominalAt > p.nominalAt
		}
		return s.queue[i].order > p.order
	})
	s.queue = append(s.queue, nil)
	copy(s.queue[idx+1:], s.queue[idx:])
	s.queue[idx] = p
}

func (s *SchedulingSlotPreemption) runningIndex(id string) int {
	for i, p := range s.running {
		if p.id == id {
			return i
		}
	}
	return -1
}

func (s *SchedulingSlotPreemption) queueIndex(id string) int {
	for i, p := range s.queue {
		if p.id == id {
			return i
		}
	}
	return -1
}

func queueEntry(p *point) QueueEntry {
	return QueueEntry{
		ID:        p.id,
		NominalAt: p.nominalAt,
		Priority:  p.priority,
		Retries:   p.retries,
	}
}

func isHighPriority(priority string) bool {
	return priority == ClassHigh
}

func stateName(state pointState) string {
	switch state {
	case pointQueued:
		return "queued"
	case pointRunning:
		return "running"
	case pointFinished:
		return "finished"
	case pointOverflowSkipped:
		return "overflow_skipped"
	case pointPreempted:
		return "preempted"
	default:
		return "unknown"
	}
}

func parsePointState(name string) (pointState, bool) {
	switch name {
	case "queued":
		return pointQueued, true
	case "running":
		return pointRunning, true
	case "finished":
		return pointFinished, true
	case "overflow_skipped":
		return pointOverflowSkipped, true
	case "preempted":
		return pointPreempted, true
	default:
		return 0, false
	}
}
