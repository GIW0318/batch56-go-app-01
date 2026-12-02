package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-scheduler-03"
)

func mustEnqueue(t *testing.T, s *impl.SchedulingSlotPreemption, id string, nominal int64, priority string) impl.EnqueueResult {
	t.Helper()
	res, err := s.Enqueue(id, nominal, priority)
	if err != nil {
		t.Fatalf("Enqueue(%q) failed: %v", id, err)
	}
	return res
}

func mustAcquire(t *testing.T, s *impl.SchedulingSlotPreemption) impl.QueueEntry {
	t.Helper()
	entry, ok, err := s.AcquireSlot()
	if err != nil {
		t.Fatalf("AcquireSlot failed: %v", err)
	}
	if !ok {
		t.Fatalf("AcquireSlot returned no entry, want one")
	}
	return entry
}

func TestAcquireQueuedPointsInNominalOrder(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "p-b", 20, impl.ClassNormal)
	mustEnqueue(t, s, "p-a", 10, impl.ClassNormal)
	mustEnqueue(t, s, "p-c", 30, impl.ClassNormal)

	if got := mustAcquire(t, s).ID; got != "p-a" {
		t.Fatalf("first acquired point = %q, want p-a", got)
	}
	if got := mustAcquire(t, s).ID; got != "p-b" {
		t.Fatalf("second acquired point = %q, want p-b", got)
	}
	if _, ok, err := s.AcquireSlot(); err != nil || ok {
		t.Fatalf("third AcquireSlot = (%v, %v), want (false, nil) because the limit is 2", ok, err)
	}
	queue := s.QueueState()
	if len(queue) != 1 || queue[0].ID != "p-c" {
		t.Fatalf("queue after two acquires = %+v, want only p-c", queue)
	}
}

func TestNewClampsLimitsToOne(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(0, 0)
	first := mustEnqueue(t, s, "p1", 1, impl.ClassNormal)
	if first.Status != impl.StatusQueued || first.QueueLen != 1 {
		t.Fatalf("first enqueue = %+v, want queued with queue length 1", first)
	}
	second := mustEnqueue(t, s, "p2", 2, impl.ClassNormal)
	if second.Status != impl.StatusOverflowSkipped {
		t.Fatalf("second enqueue status = %q, want %q", second.Status, impl.StatusOverflowSkipped)
	}
	if got := mustAcquire(t, s).ID; got != "p1" {
		t.Fatalf("acquired point = %q, want p1", got)
	}
	if _, ok, err := s.AcquireSlot(); err != nil || ok {
		t.Fatalf("second AcquireSlot = (%v, %v), want (false, nil) because the concurrency limit is 1", ok, err)
	}
}

func TestQueueCapOverflowRecordsSkip(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(4, 2)
	mustEnqueue(t, s, "p1", 1, impl.ClassNormal)
	mustEnqueue(t, s, "p2", 2, impl.ClassNormal)
	third := mustEnqueue(t, s, "p3", 3, impl.ClassNormal)
	if third.Status != impl.StatusOverflowSkipped || third.QueueLen != 2 {
		t.Fatalf("third enqueue = %+v, want overflow_skipped with queue length 2", third)
	}
	if queue := s.QueueState(); len(queue) != 2 {
		t.Fatalf("queue length = %d, want 2", len(queue))
	}
	skips := s.SkipRecords()
	if len(skips) != 1 || skips[0].ID != "p3" || skips[0].Kind != impl.SkipOverflow {
		t.Fatalf("skip records = %+v, want one overflow record for p3", skips)
	}
}

func TestDuplicatePointRejected(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "dup", 10, impl.ClassNormal)
	if _, err := s.Enqueue("dup", 20, impl.ClassHigh); !errors.Is(err, impl.ErrDuplicatePoint) {
		t.Fatalf("duplicate Enqueue error = %v, want %v", err, impl.ErrDuplicatePoint)
	}
	if queue := s.QueueState(); len(queue) != 1 || queue[0].ID != "dup" {
		t.Fatalf("queue after duplicate = %+v, want the single original point", queue)
	}
}

func TestAcquireRespectsConcurrencyLimit(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "p1", 1, impl.ClassNormal)
	mustEnqueue(t, s, "p2", 2, impl.ClassNormal)
	mustEnqueue(t, s, "p3", 3, impl.ClassNormal)
	mustAcquire(t, s)
	mustAcquire(t, s)
	if len(s.Slots()) != 2 {
		t.Fatalf("running slots = %d, want 2", len(s.Slots()))
	}
	if err := s.ReleaseSlot("p1"); err != nil {
		t.Fatalf("ReleaseSlot(p1) failed: %v", err)
	}
	if got := mustAcquire(t, s).ID; got != "p3" {
		t.Fatalf("acquired after release = %q, want p3", got)
	}
	if len(s.Slots()) != 2 {
		t.Fatalf("running slots after refill = %d, want 2", len(s.Slots()))
	}
}

func TestReleaseSlotEndsRun(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "p1", 1, impl.ClassNormal)
	mustAcquire(t, s)
	if err := s.ReleaseSlot("p1"); err != nil {
		t.Fatalf("ReleaseSlot(p1) failed: %v", err)
	}
	if slots := s.Slots(); len(slots) != 0 {
		t.Fatalf("slots after release = %+v, want empty", slots)
	}
	if err := s.ReleaseSlot("p1"); !errors.Is(err, impl.ErrUnknownRun) {
		t.Fatalf("second ReleaseSlot error = %v, want %v", err, impl.ErrUnknownRun)
	}
	if err := s.ReleaseSlot("ghost"); !errors.Is(err, impl.ErrUnknownRun) {
		t.Fatalf("ReleaseSlot(ghost) error = %v, want %v", err, impl.ErrUnknownRun)
	}
}

func TestPreemptHighOverLowAtSafePoint(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "low", 10, impl.ClassNormal)
	mustEnqueue(t, s, "high", 20, impl.ClassHigh)
	if got := mustAcquire(t, s).ID; got != "low" {
		t.Fatalf("acquired point = %q, want low", got)
	}
	if err := s.MarkSafePoint("low", true); err != nil {
		t.Fatalf("MarkSafePoint failed: %v", err)
	}
	res, err := s.Preempt("high", "low")
	if err != nil {
		t.Fatalf("Preempt failed: %v", err)
	}
	if !res.HighRunning || res.PreemptedID != "low" || res.HighID != "high" {
		t.Fatalf("preempt result = %+v, want high running and low preempted", res)
	}
	slots := s.Slots()
	if len(slots) != 1 || slots[0].ID != "high" || slots[0].Priority != impl.ClassHigh {
		t.Fatalf("slots after preempt = %+v, want only high", slots)
	}
}

func TestPreemptForbiddenForEqualPriority(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "first", 10, impl.ClassNormal)
	mustEnqueue(t, s, "second", 20, impl.ClassNormal)
	if got := mustAcquire(t, s).ID; got != "first" {
		t.Fatalf("acquired point = %q, want first", got)
	}
	if err := s.MarkSafePoint("first", true); err != nil {
		t.Fatalf("MarkSafePoint failed: %v", err)
	}
	if _, err := s.Preempt("second", "first"); !errors.Is(err, impl.ErrPreemptNotAllowed) {
		t.Fatalf("equal priority preempt error = %v, want %v", err, impl.ErrPreemptNotAllowed)
	}
	if slots := s.Slots(); len(slots) != 1 || slots[0].ID != "first" {
		t.Fatalf("slots after rejected preempt = %+v, want first still running", slots)
	}
}

func TestPreemptForbiddenWithoutSafePoint(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "low", 10, impl.ClassNormal)
	mustEnqueue(t, s, "high", 20, impl.ClassHigh)
	mustAcquire(t, s)
	if _, err := s.Preempt("high", "low"); !errors.Is(err, impl.ErrNotSafePoint) {
		t.Fatalf("preempt error = %v, want %v", err, impl.ErrNotSafePoint)
	}
	if slots := s.Slots(); len(slots) != 1 || slots[0].ID != "low" {
		t.Fatalf("slots after rejected preempt = %+v, want low still running", slots)
	}
	if queue := s.QueueState(); len(queue) != 1 || queue[0].ID != "high" {
		t.Fatalf("queue after rejected preempt = %+v, want high still queued", queue)
	}
}

func TestPreemptForbiddenInUninterruptibleSegment(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "low", 10, impl.ClassNormal)
	mustEnqueue(t, s, "high", 20, impl.ClassHigh)
	mustAcquire(t, s)
	if err := s.MarkSafePoint("low", true); err != nil {
		t.Fatalf("MarkSafePoint failed: %v", err)
	}
	if err := s.MarkUninterruptible("low", true); err != nil {
		t.Fatalf("MarkUninterruptible failed: %v", err)
	}
	if _, err := s.Preempt("high", "low"); !errors.Is(err, impl.ErrUninterruptible) {
		t.Fatalf("preempt error = %v, want %v", err, impl.ErrUninterruptible)
	}
	if slots := s.Slots(); len(slots) != 1 || slots[0].ID != "low" {
		t.Fatalf("slots after rejected preempt = %+v, want low still running", slots)
	}
}

func TestPreemptedPointKeepsRetryBudget(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "low", 10, impl.ClassNormal)
	if got, err := s.RecordRetry("low"); err != nil || got != 1 {
		t.Fatalf("RecordRetry = (%d, %v), want (1, nil)", got, err)
	}
	if got, err := s.RecordRetry("low"); err != nil || got != 2 {
		t.Fatalf("second RecordRetry = (%d, %v), want (2, nil)", got, err)
	}
	mustEnqueue(t, s, "high", 20, impl.ClassHigh)
	mustAcquire(t, s)
	if err := s.MarkSafePoint("low", true); err != nil {
		t.Fatalf("MarkSafePoint failed: %v", err)
	}
	res, err := s.Preempt("high", "low")
	if err != nil {
		t.Fatalf("Preempt failed: %v", err)
	}
	if res.LowRetries != 2 {
		t.Fatalf("preempted retries = %d, want 2", res.LowRetries)
	}
	s.ResumeQueued()
	queue := s.QueueState()
	if len(queue) != 1 || queue[0].ID != "low" || queue[0].Retries != 2 {
		t.Fatalf("queue after resume = %+v, want low with retries 2", queue)
	}
}

func TestResumeQueuedRequeuesPreemptedPoint(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "low", 10, impl.ClassNormal)
	mustEnqueue(t, s, "high", 20, impl.ClassHigh)
	mustAcquire(t, s)
	if err := s.MarkSafePoint("low", true); err != nil {
		t.Fatalf("MarkSafePoint failed: %v", err)
	}
	if _, err := s.Preempt("high", "low"); err != nil {
		t.Fatalf("Preempt failed: %v", err)
	}
	ids := s.ResumeQueued()
	if len(ids) != 1 || ids[0] != "low" {
		t.Fatalf("resumed ids = %v, want [low]", ids)
	}
	if again := s.ResumeQueued(); len(again) != 0 {
		t.Fatalf("second resume = %v, want no new entries", again)
	}
	if got := mustAcquire(t, s).ID; got != "low" {
		t.Fatalf("acquired after resume = %q, want low", got)
	}
}

func TestSnapshotRestoreKeepsQueueSlotsAndSafePoint(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(1, 5)
	mustEnqueue(t, s, "running", 5, impl.ClassNormal)
	mustEnqueue(t, s, "waiting", 10, impl.ClassNormal)
	mustAcquire(t, s)
	if err := s.MarkSafePoint("running", true); err != nil {
		t.Fatalf("MarkSafePoint failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatalf("snapshot is empty")
	}

	restored := impl.NewSchedulingSlotPreemption(2, 5)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if queue := restored.QueueState(); len(queue) != 1 || queue[0].ID != "waiting" {
		t.Fatalf("restored queue = %+v, want waiting", queue)
	}
	slots := restored.Slots()
	if len(slots) != 1 || slots[0].ID != "running" || !slots[0].SafePoint {
		t.Fatalf("restored slots = %+v, want running at a safe point", slots)
	}
	mustEnqueue(t, restored, "high", 30, impl.ClassHigh)
	if _, err := restored.Preempt("high", "running"); err != nil {
		t.Fatalf("preempt after restore failed: %v", err)
	}
}

func TestConcurrentEnqueueRespectsQueueCap(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(8, 5)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if _, err := s.Enqueue(fmt.Sprintf("p%d", n), int64(n), impl.ClassNormal); err != nil {
				t.Errorf("concurrent Enqueue(p%d) failed: %v", n, err)
			}
		}(i)
	}
	wg.Wait()
	if queue := s.QueueState(); len(queue) != 5 {
		t.Fatalf("queue length = %d, want 5", len(queue))
	}
	overflow := 0
	for _, rec := range s.SkipRecords() {
		if rec.Kind == impl.SkipOverflow {
			overflow++
		}
	}
	if overflow != 3 {
		t.Fatalf("overflow records = %d, want 3", overflow)
	}
}

func TestPreemptUnknownOrNormalHighRejected(t *testing.T) {
	s := impl.NewSchedulingSlotPreemption(2, 5)
	mustEnqueue(t, s, "low", 10, impl.ClassNormal)
	mustEnqueue(t, s, "peer", 20, impl.ClassNormal)
	mustAcquire(t, s)
	if err := s.MarkSafePoint("low", true); err != nil {
		t.Fatalf("MarkSafePoint failed: %v", err)
	}
	if _, err := s.Preempt("ghost", "low"); !errors.Is(err, impl.ErrUnknownPoint) {
		t.Fatalf("unknown high preempt error = %v, want %v", err, impl.ErrUnknownPoint)
	}
	if _, err := s.Preempt("peer", "low"); !errors.Is(err, impl.ErrPreemptNotAllowed) {
		t.Fatalf("normal class preempt error = %v, want %v", err, impl.ErrPreemptNotAllowed)
	}
	if slots := s.Slots(); len(slots) != 1 || slots[0].ID != "low" {
		t.Fatalf("slots after rejected preempts = %+v, want low still running", slots)
	}
}
