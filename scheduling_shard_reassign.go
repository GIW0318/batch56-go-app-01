package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInvalidShardPlan     = errors.New("shard plan: invalid total or shard count")
	ErrNoShards             = errors.New("shard plan: no shards planned")
	ErrShardNotFound        = errors.New("shard plan: shard not found")
	ErrEmptyWorker          = errors.New("shard plan: empty worker id")
	ErrNotAssigned          = errors.New("shard plan: shard is not assigned to this worker")
	ErrStaleGeneration      = errors.New("shard plan: stale assignment generation")
	ErrCheckpointRegression = errors.New("shard plan: checkpoint moved backwards")
	ErrCheckpointOutOfRange = errors.New("shard plan: checkpoint outside shard range")
	ErrShardFinished        = errors.New("shard plan: shard already finished")
	ErrReassignLimit        = errors.New("shard plan: reassignment limit reached")
	ErrSnapshotInvalid      = errors.New("shard plan: invalid snapshot")
)

// Shard lifecycle states.
const (
	ShardPending  = "pending"
	ShardAssigned = "assigned"
	ShardDone     = "done"
)

const snapshotVersion = 1

// Shard is one contiguous slice of the whole job range.
//
// Start and End are absolute, half-open boundaries in the job range. Offset is
// the committed amount of work inside this shard, in [0, End-Start].
type Shard struct {
	ID         int
	Start      int64
	End        int64
	Offset     int64
	Worker     string
	Generation int
	Reassigns  int
	State      string
}

// Assignment is returned whenever a worker takes over a shard.
type Assignment struct {
	ShardID    int
	Worker     string
	Generation int
	ResumeFrom int64
	End        int64
}

// SchedulingShardReassign divides a job into shards, tracks committed
// checkpoints and reassigns shards whose worker disappeared.
//
// Every public operation takes mu. The mutex is the transaction boundary for
// assignment, checkpoint and reassignment decisions; snapshots are marshaled
// while holding it as well.
type SchedulingShardReassign struct {
	mu          sync.Mutex
	total       int64
	maxReassign int
	shards      []Shard
}

// NewSchedulingShardReassign creates an empty shard plan. maxReassigns caps
// how many times one single shard may be reassigned.
func NewSchedulingShardReassign(maxReassigns int) *SchedulingShardReassign {
	if maxReassigns < 0 {
		maxReassigns = 0
	}
	return &SchedulingShardReassign{maxReassign: maxReassigns}
}

// PlanShards splits total into shardCount contiguous shards.
func (s *SchedulingShardReassign) PlanShards(total int64, shardCount int) ([]Shard, error) {
	if total <= 0 || shardCount <= 0 || int64(shardCount) > total {
		return nil, ErrInvalidShardPlan
	}

	base := total / int64(shardCount)
	remainder := total % int64(shardCount)
	shards := make([]Shard, shardCount)
	var start int64
	for i := range shards {
		size := base
		if int64(i) < remainder {
			size++
		}
		shards[i] = Shard{
			ID:    i,
			Start: start,
			End:   start + size,
			State: ShardPending,
		}
		start += size
	}

	s.mu.Lock()
	s.total = total
	s.shards = shards
	s.mu.Unlock()

	return cloneShards(shards), nil
}

// AssignWorker hands one shard to a worker and opens a new assignment generation.
//
// The first assignment of a fresh shard is generation 1. Assigning a shard
// that has already had an owner is a takeover: it consumes one reassignment
// and is subject to the same limit as Reassign.
func (s *SchedulingShardReassign) AssignWorker(shardID int, workerID string) (Assignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sh, err := s.shardLocked(shardID)
	if err != nil {
		return Assignment{}, err
	}
	if workerID == "" {
		return Assignment{}, ErrEmptyWorker
	}
	if sh.State == ShardDone {
		return Assignment{}, ErrShardFinished
	}

	if sh.Generation > 0 {
		if sh.Reassigns >= s.maxReassign {
			return Assignment{}, ErrReassignLimit
		}
		sh.Reassigns++
	}
	sh.Generation++
	sh.Worker = workerID
	sh.State = ShardAssigned

	return assignmentFor(sh), nil
}

// CommitCheckpoint records the committed offset of one shard.
func (s *SchedulingShardReassign) CommitCheckpoint(shardID int, workerID string, generation int, offset int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sh, err := s.shardLocked(shardID)
	if err != nil {
		return err
	}
	if sh.State == ShardDone {
		return ErrShardFinished
	}
	if generation != sh.Generation {
		return ErrStaleGeneration
	}
	if sh.State != ShardAssigned || workerID != sh.Worker {
		return ErrNotAssigned
	}
	return commitOffsetLocked(sh, offset)
}

// HandleLost marks every unfinished shard held by workerID as pending. The
// committed offsets and generations survive so the next owner resumes rather
// than restarting.
func (s *SchedulingShardReassign) HandleLost(workerID string) []int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if workerID == "" {
		return nil
	}
	var lost []int
	for i := range s.shards {
		sh := &s.shards[i]
		if sh.Worker == workerID && sh.State != ShardDone {
			sh.Worker = ""
			sh.State = ShardPending
			lost = append(lost, sh.ID)
		}
	}
	return lost
}

// Reassign gives a shard to a new worker under a new generation.
func (s *SchedulingShardReassign) Reassign(shardID int, workerID string) (Assignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sh, err := s.shardLocked(shardID)
	if err != nil {
		return Assignment{}, err
	}
	if workerID == "" {
		return Assignment{}, ErrEmptyWorker
	}
	if sh.State == ShardDone {
		return Assignment{}, ErrShardFinished
	}
	if sh.Reassigns >= s.maxReassign {
		return Assignment{}, ErrReassignLimit
	}

	sh.Reassigns++
	sh.Generation++
	sh.Worker = workerID
	sh.State = ShardAssigned

	return assignmentFor(sh), nil
}

// RejectLate accepts a result only when its generation is still current.
func (s *SchedulingShardReassign) RejectLate(shardID int, generation int, offset int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sh, err := s.shardLocked(shardID)
	if err != nil {
		return err
	}
	if generation != sh.Generation {
		return ErrStaleGeneration
	}
	if sh.State == ShardDone {
		return ErrShardFinished
	}
	if sh.State != ShardAssigned {
		return ErrNotAssigned
	}
	return commitOffsetLocked(sh, offset)
}

// Progress reports the slowest shard, not the average. An unassigned pending
// shard contributes zero, so the report is a conservative lower bound.
func (s *SchedulingShardReassign) Progress() (float64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.shards) == 0 {
		return 0, ErrNoShards
	}

	slowest := 1.0
	for i := range s.shards {
		sh := &s.shards[i]
		var progress float64
		switch sh.State {
		case ShardDone:
			progress = 1
		case ShardPending:
			progress = 0
		default:
			progress = float64(sh.Offset) / float64(sh.End-sh.Start)
			if progress < 0 {
				progress = 0
			}
			if progress > 1 {
				progress = 1
			}
		}
		if progress < slowest {
			slowest = progress
		}
	}
	return slowest, nil
}

// Shards returns the current shard table.
func (s *SchedulingShardReassign) Shards() []Shard {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneShards(s.shards)
}

type snapshotData struct {
	Version     int     `json:"version"`
	Total       int64   `json:"total"`
	MaxReassign int     `json:"max_reassign"`
	Shards      []Shard `json:"shards"`
}

// Snapshot serialises the shard table and its generations.
func (s *SchedulingShardReassign) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(snapshotData{
		Version:     snapshotVersion,
		Total:       s.total,
		MaxReassign: s.maxReassign,
		Shards:      cloneShards(s.shards),
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore loads a snapshot produced by Snapshot. The snapshot is validated in
// full before it replaces any live state.
func (s *SchedulingShardReassign) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrSnapshotInvalid
	}

	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: %v", ErrSnapshotInvalid, err)
	}
	if err := validateSnapshot(&snap); err != nil {
		return err
	}

	s.mu.Lock()
	s.total = snap.Total
	s.maxReassign = snap.MaxReassign
	s.shards = cloneShards(snap.Shards)
	s.mu.Unlock()
	return nil
}

func (s *SchedulingShardReassign) shardLocked(shardID int) (*Shard, error) {
	if shardID < 0 || shardID >= len(s.shards) {
		return nil, ErrShardNotFound
	}
	return &s.shards[shardID], nil
}

func assignmentFor(sh *Shard) Assignment {
	return Assignment{
		ShardID:    sh.ID,
		Worker:     sh.Worker,
		Generation: sh.Generation,
		ResumeFrom: sh.Offset,
		End:        sh.End,
	}
}

func commitOffsetLocked(sh *Shard, offset int64) error {
	length := sh.End - sh.Start
	if offset < 0 || offset > length {
		return ErrCheckpointOutOfRange
	}
	if offset < sh.Offset {
		return ErrCheckpointRegression
	}
	sh.Offset = offset
	if offset == length {
		sh.State = ShardDone
	}
	return nil
}

func cloneShards(shards []Shard) []Shard {
	if shards == nil {
		return nil
	}
	out := make([]Shard, len(shards))
	copy(out, shards)
	return out
}

func validateSnapshot(snap *snapshotData) error {
	if snap.Version != snapshotVersion || snap.MaxReassign < 0 {
		return fmt.Errorf("%w: unsupported version or reassignment limit", ErrSnapshotInvalid)
	}
	if len(snap.Shards) == 0 {
		if snap.Total != 0 {
			return fmt.Errorf("%w: non-zero total without shards", ErrSnapshotInvalid)
		}
		return nil
	}
	if snap.Total <= 0 {
		return fmt.Errorf("%w: non-positive total", ErrSnapshotInvalid)
	}

	var nextStart int64
	for i := range snap.Shards {
		sh := &snap.Shards[i]
		length := sh.End - sh.Start
		if sh.ID != i || sh.Start != nextStart || length <= 0 {
			return fmt.Errorf("%w: non-contiguous shard %d", ErrSnapshotInvalid, i)
		}
		if sh.Reassigns < 0 || sh.Reassigns > snap.MaxReassign {
			return fmt.Errorf("%w: invalid reassignment count for shard %d", ErrSnapshotInvalid, i)
		}
		if sh.Offset < 0 || sh.Offset > length {
			return fmt.Errorf("%w: checkpoint outside shard %d", ErrSnapshotInvalid, i)
		}

		switch sh.State {
		case ShardPending:
			if sh.Worker != "" {
				return fmt.Errorf("%w: pending shard %d has a worker", ErrSnapshotInvalid, i)
			}
		case ShardAssigned:
			if sh.Worker == "" || sh.Generation < 1 || sh.Offset == length {
				return fmt.Errorf("%w: invalid assigned shard %d", ErrSnapshotInvalid, i)
			}
		case ShardDone:
			if sh.Generation < 1 || sh.Offset != length {
				return fmt.Errorf("%w: invalid finished shard %d", ErrSnapshotInvalid, i)
			}
		default:
			return fmt.Errorf("%w: unknown state for shard %d", ErrSnapshotInvalid, i)
		}
		nextStart = sh.End
	}
	if nextStart != snap.Total {
		return fmt.Errorf("%w: shards do not cover the planned total", ErrSnapshotInvalid)
	}
	return nil
}
