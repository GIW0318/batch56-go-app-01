package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-scheduler-07"
)

func mustPlan(t *testing.T, g *impl.SchedulingShardReassign, total int64, count int) []impl.Shard {
	t.Helper()
	shards, err := g.PlanShards(total, count)
	if err != nil {
		t.Fatalf("PlanShards(%d, %d): %v", total, count, err)
	}
	if len(shards) != count {
		t.Fatalf("PlanShards(%d, %d) returned %d shards, want %d", total, count, len(shards), count)
	}
	return shards
}

func mustAssign(t *testing.T, g *impl.SchedulingShardReassign, shardID int, worker string) impl.Assignment {
	t.Helper()
	a, err := g.AssignWorker(shardID, worker)
	if err != nil {
		t.Fatalf("AssignWorker(%d, %s): %v", shardID, worker, err)
	}
	if a.ShardID != shardID {
		t.Fatalf("AssignWorker(%d, %s) returned shard %d", shardID, worker, a.ShardID)
	}
	return a
}

func shardAt(t *testing.T, g *impl.SchedulingShardReassign, id int) impl.Shard {
	t.Helper()
	shards := g.Shards()
	if id < 0 || id >= len(shards) {
		t.Fatalf("Shards() has %d entries, want index %d", len(shards), id)
	}
	return shards[id]
}

func TestPlanShardsRejectsInvalidCount(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	if _, err := g.PlanShards(0, 2); !errors.Is(err, impl.ErrInvalidShardPlan) {
		t.Fatalf("PlanShards(0, 2) error = %v, want ErrInvalidShardPlan", err)
	}
	if _, err := g.PlanShards(10, 0); !errors.Is(err, impl.ErrInvalidShardPlan) {
		t.Fatalf("PlanShards(10, 0) error = %v, want ErrInvalidShardPlan", err)
	}
	if _, err := g.PlanShards(3, 5); !errors.Is(err, impl.ErrInvalidShardPlan) {
		t.Fatalf("PlanShards(3, 5) error = %v, want ErrInvalidShardPlan", err)
	}
}

func TestPlanShardsCoversWholeRange(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	shards, err := g.PlanShards(10, 3)
	if err != nil {
		t.Fatalf("PlanShards(10, 3): %v", err)
	}
	if len(shards) != 3 {
		t.Fatalf("PlanShards(10, 3) returned %d shards, want 3", len(shards))
	}
	wantStart := int64(0)
	for i, sh := range shards {
		if sh.Start != wantStart {
			t.Fatalf("shard %d starts at %d, want %d", i, sh.Start, wantStart)
		}
		if sh.End <= sh.Start {
			t.Fatalf("shard %d has empty range [%d,%d)", i, sh.Start, sh.End)
		}
		wantStart = sh.End
	}
	if wantStart != 10 {
		t.Fatalf("shards cover [0,%d), want [0,10)", wantStart)
	}
}

func TestAssignWorkerOpensGeneration(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 20, 2)
	a := mustAssign(t, g, 0, "worker-a")
	if a.Generation != 1 {
		t.Fatalf("first generation = %d, want 1", a.Generation)
	}
	if a.Worker != "worker-a" {
		t.Fatalf("assignment worker = %q, want worker-a", a.Worker)
	}
	if a.ResumeFrom != 0 {
		t.Fatalf("fresh shard resume offset = %d, want 0", a.ResumeFrom)
	}
	if got := shardAt(t, g, 0); got.State != impl.ShardAssigned || got.Worker != "worker-a" {
		t.Fatalf("shard state after assign = %+v", got)
	}
}

func TestCommitCheckpointRequiresCurrentAssignment(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 100, 1)
	mustAssign(t, g, 0, "worker-a")
	if err := g.CommitCheckpoint(0, "worker-a", 1, 50); err != nil {
		t.Fatalf("CommitCheckpoint with current assignment: %v", err)
	}
	if err := g.CommitCheckpoint(0, "worker-b", 1, 60); !errors.Is(err, impl.ErrNotAssigned) {
		t.Fatalf("CommitCheckpoint by another worker error = %v, want ErrNotAssigned", err)
	}
	if err := g.CommitCheckpoint(0, "worker-a", 2, 60); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("CommitCheckpoint with future generation error = %v, want ErrStaleGeneration", err)
	}
	if got := shardAt(t, g, 0).Offset; got != 50 {
		t.Fatalf("offset after rejected checkpoints = %d, want 50", got)
	}
}

func TestCommitCheckpointRejectsRegression(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 100, 1)
	mustAssign(t, g, 0, "worker-a")
	if err := g.CommitCheckpoint(0, "worker-a", 1, 50); err != nil {
		t.Fatalf("CommitCheckpoint(50): %v", err)
	}
	if err := g.CommitCheckpoint(0, "worker-a", 1, 40); !errors.Is(err, impl.ErrCheckpointRegression) {
		t.Fatalf("CommitCheckpoint(40) error = %v, want ErrCheckpointRegression", err)
	}
	if got := shardAt(t, g, 0).Offset; got != 50 {
		t.Fatalf("offset after regression = %d, want 50", got)
	}
	if err := g.CommitCheckpoint(0, "worker-a", 1, 101); !errors.Is(err, impl.ErrCheckpointOutOfRange) {
		t.Fatalf("CommitCheckpoint past end error = %v, want ErrCheckpointOutOfRange", err)
	}
}

func TestCommitCheckpointAtEndFinishesShard(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 10, 1)
	mustAssign(t, g, 0, "worker-a")
	if err := g.CommitCheckpoint(0, "worker-a", 1, 10); err != nil {
		t.Fatalf("CommitCheckpoint(end): %v", err)
	}
	if got := shardAt(t, g, 0); got.State != impl.ShardDone || got.Offset != 10 {
		t.Fatalf("finished shard = %+v, want state %s offset 10", got, impl.ShardDone)
	}
	if err := g.CommitCheckpoint(0, "worker-a", 1, 10); !errors.Is(err, impl.ErrShardFinished) {
		t.Fatalf("CommitCheckpoint on finished shard error = %v, want ErrShardFinished", err)
	}
}

func TestReassignResumesFromCheckpoint(t *testing.T) {
	g := impl.NewSchedulingShardReassign(3)
	mustPlan(t, g, 100, 1)
	mustAssign(t, g, 0, "worker-a")
	if err := g.CommitCheckpoint(0, "worker-a", 1, 40); err != nil {
		t.Fatalf("CommitCheckpoint(40): %v", err)
	}
	a, err := g.Reassign(0, "worker-b")
	if err != nil {
		t.Fatalf("Reassign(0, worker-b): %v", err)
	}
	if a.Generation != 2 {
		t.Fatalf("reassignment generation = %d, want 2", a.Generation)
	}
	if a.ResumeFrom != 40 {
		t.Fatalf("reassignment resume offset = %d, want 40", a.ResumeFrom)
	}
	if err := g.CommitCheckpoint(0, "worker-b", 2, 70); err != nil {
		t.Fatalf("CommitCheckpoint after reassign: %v", err)
	}
	if err := g.CommitCheckpoint(0, "worker-a", 1, 80); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("old worker checkpoint error = %v, want ErrStaleGeneration", err)
	}
}

func TestHandleLostListsUnfinishedShards(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 30, 3)
	mustAssign(t, g, 0, "worker-a")
	mustAssign(t, g, 1, "worker-a")
	mustAssign(t, g, 2, "worker-b")
	if err := g.CommitCheckpoint(0, "worker-a", 1, 10); err != nil {
		t.Fatalf("CommitCheckpoint(finish shard 0): %v", err)
	}
	lost := g.HandleLost("worker-a")
	if len(lost) != 1 || lost[0] != 1 {
		t.Fatalf("HandleLost(worker-a) = %v, want [1]", lost)
	}
	if got := shardAt(t, g, 1).State; got != impl.ShardPending {
		t.Fatalf("lost shard state = %q, want %q", got, impl.ShardPending)
	}
	if got := shardAt(t, g, 2).Worker; got != "worker-b" {
		t.Fatalf("other worker shard owner = %q, want worker-b", got)
	}
}

func TestRejectLateDropsStaleGeneration(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 10, 1)
	mustAssign(t, g, 0, "worker-a")
	if err := g.RejectLate(0, 1, 5); err != nil {
		t.Fatalf("RejectLate with current generation: %v", err)
	}
	if _, err := g.Reassign(0, "worker-b"); err != nil {
		t.Fatalf("Reassign: %v", err)
	}
	if err := g.RejectLate(0, 1, 9); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("RejectLate stale error = %v, want ErrStaleGeneration", err)
	}
	if got := shardAt(t, g, 0).Offset; got != 5 {
		t.Fatalf("offset after stale late result = %d, want 5", got)
	}
}

func TestRejectLateAppliesCurrentGeneration(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 10, 1)
	mustAssign(t, g, 0, "worker-a")
	if err := g.RejectLate(0, 1, 7); err != nil {
		t.Fatalf("RejectLate(7): %v", err)
	}
	if got := shardAt(t, g, 0).Offset; got != 7 {
		t.Fatalf("offset after late result = %d, want 7", got)
	}
	if err := g.RejectLate(0, 1, 10); err != nil {
		t.Fatalf("RejectLate(end): %v", err)
	}
	if got := shardAt(t, g, 0).State; got != impl.ShardDone {
		t.Fatalf("state after late end result = %q, want %q", got, impl.ShardDone)
	}
}

func TestProgressReportsSlowestShard(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 30, 3)
	for i := 0; i < 3; i++ {
		mustAssign(t, g, i, "worker-a")
	}
	if err := g.CommitCheckpoint(0, "worker-a", 1, 10); err != nil {
		t.Fatalf("CommitCheckpoint(shard 0): %v", err)
	}
	if err := g.CommitCheckpoint(1, "worker-a", 1, 5); err != nil {
		t.Fatalf("CommitCheckpoint(shard 1): %v", err)
	}
	if err := g.CommitCheckpoint(2, "worker-a", 1, 2); err != nil {
		t.Fatalf("CommitCheckpoint(shard 2): %v", err)
	}
	p, err := g.Progress()
	if err != nil {
		t.Fatalf("Progress: %v", err)
	}
	if math.Abs(p-0.2) > 1e-9 {
		t.Fatalf("Progress() = %v, want 0.2 (slowest shard)", p)
	}
	if math.Abs(p-0.5666) < 1e-3 {
		t.Fatalf("Progress() looks like the average across shards: %v", p)
	}
}

func TestProgressReachesOneWhenAllDone(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 20, 2)
	for i := 0; i < 2; i++ {
		mustAssign(t, g, i, "worker-a")
		if err := g.CommitCheckpoint(i, "worker-a", 1, 10); err != nil {
			t.Fatalf("CommitCheckpoint(shard %d): %v", i, err)
		}
	}
	p, err := g.Progress()
	if err != nil {
		t.Fatalf("Progress: %v", err)
	}
	if math.Abs(p-1.0) > 1e-9 {
		t.Fatalf("Progress() = %v, want 1.0", p)
	}
}

func TestConcurrentAssignAndCommit(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 80, 8)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			worker := "worker-" + string(rune('a'+id))
			if _, err := g.AssignWorker(id, worker); err != nil {
				errs <- err
				return
			}
			if err := g.CommitCheckpoint(id, worker, 1, 10); err != nil {
				errs <- err
				return
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent assign/commit: %v", err)
	}
	p, err := g.Progress()
	if err != nil {
		t.Fatalf("Progress after concurrent work: %v", err)
	}
	if math.Abs(p-1.0) > 1e-9 {
		t.Fatalf("Progress after concurrent work = %v, want 1.0", p)
	}
}

func TestSnapshotRestoreKeepsGenerations(t *testing.T) {
	g := impl.NewSchedulingShardReassign(2)
	mustPlan(t, g, 30, 3)
	mustAssign(t, g, 0, "worker-a")
	if err := g.CommitCheckpoint(0, "worker-a", 1, 10); err != nil {
		t.Fatalf("CommitCheckpoint(shard 0): %v", err)
	}
	mustAssign(t, g, 1, "worker-a")
	if err := g.CommitCheckpoint(1, "worker-a", 1, 4); err != nil {
		t.Fatalf("CommitCheckpoint(shard 1): %v", err)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(snap) == 0 {
		t.Fatalf("Snapshot returned no bytes")
	}
	restored := impl.NewSchedulingShardReassign(2)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	shards := restored.Shards()
	if len(shards) != 3 {
		t.Fatalf("restored shard count = %d, want 3", len(shards))
	}
	if shards[1].Offset != 4 || shards[1].Generation != 1 {
		t.Fatalf("restored shard 1 = %+v, want offset 4 generation 1", shards[1])
	}
	if err := restored.CommitCheckpoint(1, "worker-a", 1, 7); err != nil {
		t.Fatalf("CommitCheckpoint after restore: %v", err)
	}
}

func TestReassignLimitEnforced(t *testing.T) {
	g := impl.NewSchedulingShardReassign(1)
	mustPlan(t, g, 10, 1)
	mustAssign(t, g, 0, "worker-a")
	if _, err := g.Reassign(0, "worker-b"); err != nil {
		t.Fatalf("first reassign: %v", err)
	}
	if _, err := g.Reassign(0, "worker-c"); !errors.Is(err, impl.ErrReassignLimit) {
		t.Fatalf("second reassign error = %v, want ErrReassignLimit", err)
	}
	if got := shardAt(t, g, 0).Reassigns; got != 1 {
		t.Fatalf("reassign count = %d, want 1", got)
	}
}
