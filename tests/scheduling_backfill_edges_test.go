package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-scheduler-10"
)

func TestDefinitionTieUsesHigherVersionAndPinRemainsStable(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"v1"})
	publishDefinition(t, s, "plan-a", 100, []string{"v2"})

	selected, err := s.SelectDefinition("plan-a", 100)
	if err != nil {
		t.Fatalf("SelectDefinition failed: %v", err)
	}
	if selected.Version != 2 || selected.Slots[0] != "v2" {
		t.Fatalf("selected = %+v, want version 2 at the shared effective instant", selected)
	}

	point, err := s.Materialize("plan-a", 100)
	if err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	if point.PinnedVersion != 2 {
		t.Fatalf("pinned version = %d, want 2", point.PinnedVersion)
	}

	publishDefinition(t, s, "plan-a", 100, []string{"v3"})
	again, err := s.Materialize("plan-a", 100)
	if err != nil {
		t.Fatalf("second Materialize failed: %v", err)
	}
	if again.PinnedVersion != 2 {
		t.Fatalf("pinned version after later publication = %d, want 2", again.PinnedVersion)
	}
}

func TestNewBatchCanReplayPreviouslySkippedPointWithoutRewritingOldBatch(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 200, []string{"old"})
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 100, "audit", 1); err != nil {
		t.Fatalf("PlanBackfill b1 failed: %v", err)
	}
	first := runBackfill(t, s, "b1")
	if !first.Results[0].Skipped {
		t.Fatalf("first batch point at 100 = %+v, want skipped", first.Results[0])
	}

	publishDefinition(t, s, "plan-a", 100, []string{"late"})
	if _, err := s.PlanBackfill("b2", "plan-a", 100, 100, 100, "audit", 1); err != nil {
		t.Fatalf("PlanBackfill b2 failed: %v", err)
	}
	second := runBackfill(t, s, "b2")
	if second.Results[0].Skipped || second.Results[0].Version != 2 {
		t.Fatalf("second batch point at 100 = %+v, want replayed version 2", second.Results[0])
	}

	oldSkipped, err := s.SkipMissing("b1")
	if err != nil {
		t.Fatalf("SkipMissing b1 failed: %v", err)
	}
	if len(oldSkipped) != 1 || oldSkipped[0].NominalAt != 100 {
		t.Fatalf("old skipped points = %+v, want the original point at 100", oldSkipped)
	}
	stats, err := s.PlanStats("plan-a")
	if err != nil {
		t.Fatalf("PlanStats failed: %v", err)
	}
	if stats.Materialized != 0 {
		t.Fatalf("backfill changed materialized stats to %d", stats.Materialized)
	}
}

func TestRestoreFailureLeavesExistingStateIntact(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	publishDefinition(t, s, "plan-a", 200, []string{"b"})
	if _, err := s.Materialize("plan-a", 150); err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 200, 100, "audit", 2); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	runBackfill(t, s, "b1")
	snapshot, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	corrupt := append([]byte(nil), snapshot...)
	corrupt[len(corrupt)/2] ^= 0xff
	if err := s.Restore(corrupt); !errors.Is(err, impl.ErrSnapshotCorrupt) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrSnapshotCorrupt", err)
	}

	point, err := s.Materialize("plan-a", 150)
	if err != nil {
		t.Fatalf("Materialize after failed restore failed: %v", err)
	}
	if point.PinnedVersion != 1 {
		t.Fatalf("pinned version after failed restore = %d, want 1", point.PinnedVersion)
	}
	versions, err := s.Versions("plan-a")
	if err != nil || len(versions) != 2 {
		t.Fatalf("Versions after failed restore = %+v, %v", versions, err)
	}
	batches, err := s.Backfills("plan-a")
	if err != nil || len(batches) != 1 || batches[0].Status != impl.BatchStatusCompleted {
		t.Fatalf("Backfills after failed restore = %+v, %v", batches, err)
	}
}

func TestConcurrentPublishAndSnapshotProduceCompleteChains(t *testing.T) {
	s := newSchedulerStore(t)
	const writers = 8
	const perWriter = 20

	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for writer := 0; writer < writers; writer++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				if _, err := s.PublishDefinition("plan-a", int64(i), []string{"cpu"}); err != nil {
					errs <- err
					return
				}
				if _, err := s.Versions("plan-a"); err != nil {
					errs <- err
					return
				}
				if _, err := s.Snapshot(); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent operation failed: %v", err)
	}

	versions, err := s.Versions("plan-a")
	if err != nil {
		t.Fatalf("Versions failed: %v", err)
	}
	if len(versions) != writers*perWriter {
		t.Fatalf("version count = %d, want %d", len(versions), writers*perWriter)
	}
	for i, def := range versions {
		if def.Version != i+1 {
			t.Fatalf("version[%d] = %d, want %d", i, def.Version, i+1)
		}
	}
}

func TestConcurrentRunBackfillCompletesExactlyOnce(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 100, "audit", 2); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.RunBackfill("b1")
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	successes := 0
	completed := 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrBackfillCompleted):
			completed++
		default:
			t.Fatalf("RunBackfill returned unexpected error: %v", err)
		}
	}
	if successes != 1 || completed != 1 {
		t.Fatalf("run outcomes = %d successes, %d completed errors", successes, completed)
	}
	batches, err := s.Backfills("plan-a")
	if err != nil {
		t.Fatalf("Backfills failed: %v", err)
	}
	if len(batches) != 1 || len(batches[0].Results) != 3 {
		t.Fatalf("batch results after concurrent runs = %+v", batches)
	}
}
