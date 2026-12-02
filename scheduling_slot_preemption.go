package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// SchedulingSlotPreemption arbitrates concurrent execution slots, their waiting
// queue and preemption between priority classes.
type SchedulingSlotPreemption struct {
	mu sync.Mutex
}

// NewSchedulingSlotPreemption creates an arbiter with the given concurrency and
// queue limits. Values below one are treated as one.
func NewSchedulingSlotPreemption(maxConcurrent, queueCap int) *SchedulingSlotPreemption {
	return &SchedulingSlotPreemption{}
}

// Enqueue registers a plan point with its nominal moment and priority class.
func (s *SchedulingSlotPreemption) Enqueue(id string, nominalAt int64, priority string) (EnqueueResult, error) {
	return EnqueueResult{}, errNotImplemented
}

// AcquireSlot takes the earliest queued point into a free execution slot.
func (s *SchedulingSlotPreemption) AcquireSlot() (QueueEntry, bool, error) {
	return QueueEntry{}, false, errNotImplemented
}

// ReleaseSlot ends the run of the given point and frees its slot.
func (s *SchedulingSlotPreemption) ReleaseSlot(id string) error {
	return errNotImplemented
}

// MarkSafePoint records whether the given running point is at a safe point.
func (s *SchedulingSlotPreemption) MarkSafePoint(id string, safe bool) error {
	return errNotImplemented
}

// MarkUninterruptible records whether the given running point is inside an
// uninterruptible segment.
func (s *SchedulingSlotPreemption) MarkUninterruptible(id string, blocked bool) error {
	return errNotImplemented
}

// RecordRetry adds one retry to the given point and returns its retry count.
func (s *SchedulingSlotPreemption) RecordRetry(id string) (int, error) {
	return 0, errNotImplemented
}

// Preempt lets a high priority queued point take over a running low priority one.
func (s *SchedulingSlotPreemption) Preempt(highID, lowID string) (PreemptResult, error) {
	return PreemptResult{}, errNotImplemented
}

// ResumeQueued puts preempted points back into the queue and returns their IDs.
func (s *SchedulingSlotPreemption) ResumeQueued() []string {
	return nil
}

// QueueState returns the waiting points in queue order.
func (s *SchedulingSlotPreemption) QueueState() []QueueEntry {
	return nil
}

// Slots returns the points currently holding an execution slot.
func (s *SchedulingSlotPreemption) Slots() []Slot {
	return nil
}

// SkipRecords returns overflow and preempted skip records in creation order.
func (s *SchedulingSlotPreemption) SkipRecords() []SkipRecord {
	return nil
}

// Snapshot serialises the queue, the running slots, skip records and retries.
func (s *SchedulingSlotPreemption) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore rebuilds the arbiter state from a snapshot.
func (s *SchedulingSlotPreemption) Restore(data []byte) error {
	return errNotImplemented
}
