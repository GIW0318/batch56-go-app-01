package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// Shard is one contiguous slice of the whole job range.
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
type SchedulingShardReassign struct {
	total       int64
	maxReassign int
	shards      []Shard
}

// NewSchedulingShardReassign creates an empty shard plan. maxReassigns caps
// how many times one single shard may be reassigned.
func NewSchedulingShardReassign(maxReassigns int) *SchedulingShardReassign {
	return &SchedulingShardReassign{maxReassign: maxReassigns}
}

// PlanShards splits total into shardCount contiguous shards.
func (s *SchedulingShardReassign) PlanShards(total int64, shardCount int) ([]Shard, error) {
	return nil, errNotImplemented
}

// AssignWorker hands one shard to a worker and opens a new assignment generation.
func (s *SchedulingShardReassign) AssignWorker(shardID int, workerID string) (Assignment, error) {
	return Assignment{}, errNotImplemented
}

// CommitCheckpoint records the committed offset of one shard.
func (s *SchedulingShardReassign) CommitCheckpoint(shardID int, workerID string, generation int, offset int64) error {
	return errNotImplemented
}

// HandleLost marks every shard held by workerID as needing reassignment.
func (s *SchedulingShardReassign) HandleLost(workerID string) []int {
	return nil
}

// Reassign gives a shard to a new worker under a new generation.
func (s *SchedulingShardReassign) Reassign(shardID int, workerID string) (Assignment, error) {
	return Assignment{}, errNotImplemented
}

// RejectLate accepts a result only when its generation is still current.
func (s *SchedulingShardReassign) RejectLate(shardID int, generation int, offset int64) error {
	return errNotImplemented
}

// Progress reports the slowest shard, not the average.
func (s *SchedulingShardReassign) Progress() (float64, error) {
	return 0, errNotImplemented
}

// Shards returns the current shard table.
func (s *SchedulingShardReassign) Shards() []Shard {
	return nil
}

// Snapshot serialises the shard table and its generations.
func (s *SchedulingShardReassign) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a snapshot produced by Snapshot.
func (s *SchedulingShardReassign) Restore(data []byte) error {
	return errNotImplemented
}
