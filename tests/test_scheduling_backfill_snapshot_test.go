package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-scheduler-10"
)

func newSchedulerStore(t *testing.T) *impl.SchedulingBackfillSnapshot {
	t.Helper()
	return impl.NewSchedulingBackfillSnapshot()
}

func publishDefinition(t *testing.T, s *impl.SchedulingBackfillSnapshot, planID string, effectiveAt int64, slots []string) impl.PlanDefinition {
	t.Helper()
	def, err := s.PublishDefinition(planID, effectiveAt, slots)
	if err != nil {
		t.Fatalf("PublishDefinition(%q, %d, %v) failed: %v", planID, effectiveAt, slots, err)
	}
	return def
}

func runBackfill(t *testing.T, s *impl.SchedulingBackfillSnapshot, batchID string) impl.BackfillBatch {
	t.Helper()
	batch, err := s.RunBackfill(batchID)
	if err != nil {
		t.Fatalf("RunBackfill(%q) failed: %v", batchID, err)
	}
	return batch
}

func TestPublishDefinitionAssignsSequentialVersions(t *testing.T) {
	s := newSchedulerStore(t)
	first := publishDefinition(t, s, "plan-a", 100, []string{"cpu", "mem"})
	if first.PlanID != "plan-a" || first.Version != 1 || first.EffectiveAt != 100 {
		t.Fatalf("first definition = %+v, want plan-a version 1 at 100", first)
	}
	if len(first.Slots) != 2 || first.Slots[0] != "cpu" || first.Slots[1] != "mem" {
		t.Fatalf("first slots = %v", first.Slots)
	}
	second := publishDefinition(t, s, "plan-a", 200, []string{"cpu", "disk"})
	if second.Version != 2 {
		t.Fatalf("second version = %d, want 2", second.Version)
	}
	versions, err := s.Versions("plan-a")
	if err != nil {
		t.Fatalf("Versions failed: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("len(versions) = %d, want 2", len(versions))
	}
	if versions[0].Version != 1 || versions[1].Version != 2 {
		t.Fatalf("version order = [%d %d], want [1 2]", versions[0].Version, versions[1].Version)
	}
}

func TestPublishDefinitionRejectsInvalidInput(t *testing.T) {
	s := newSchedulerStore(t)
	if _, err := s.PublishDefinition("", 100, []string{"cpu"}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("empty plan id error = %v, want ErrInvalidPlan", err)
	}
	if _, err := s.PublishDefinition("plan-a", 100, nil); !errors.Is(err, impl.ErrInvalidDefinition) {
		t.Fatalf("nil slots error = %v, want ErrInvalidDefinition", err)
	}
	if _, err := s.PublishDefinition("plan-a", 100, []string{"cpu", "cpu"}); !errors.Is(err, impl.ErrInvalidDefinition) {
		t.Fatalf("duplicate slots error = %v, want ErrInvalidDefinition", err)
	}
}

func TestPublishedDefinitionStaysImmutable(t *testing.T) {
	s := newSchedulerStore(t)
	first := publishDefinition(t, s, "plan-a", 100, []string{"cpu"})
	first.Slots[0] = "tampered"
	publishDefinition(t, s, "plan-a", 200, []string{"disk"})
	versions, err := s.Versions("plan-a")
	if err != nil {
		t.Fatalf("Versions failed: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("len(versions) = %d, want 2", len(versions))
	}
	if versions[0].Slots[0] != "cpu" {
		t.Fatalf("stored first generation slot = %q, want cpu", versions[0].Slots[0])
	}
	if versions[1].Slots[0] != "disk" {
		t.Fatalf("stored second generation slot = %q, want disk", versions[1].Slots[0])
	}
	versions[0].Slots[0] = "again"
	again, err := s.Versions("plan-a")
	if err != nil {
		t.Fatalf("second Versions failed: %v", err)
	}
	if again[0].Slots[0] != "cpu" {
		t.Fatalf("stored first generation slot changed to %q", again[0].Slots[0])
	}
}

func TestMaterializePinsEffectiveVersion(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	publishDefinition(t, s, "plan-a", 200, []string{"b"})
	atFirst, err := s.Materialize("plan-a", 100)
	if err != nil {
		t.Fatalf("Materialize at 100 failed: %v", err)
	}
	if atFirst.PinnedVersion != 1 {
		t.Fatalf("pinned version at 100 = %d, want 1", atFirst.PinnedVersion)
	}
	atSecond, err := s.Materialize("plan-a", 250)
	if err != nil {
		t.Fatalf("Materialize at 250 failed: %v", err)
	}
	if atSecond.PinnedVersion != 2 {
		t.Fatalf("pinned version at 250 = %d, want 2", atSecond.PinnedVersion)
	}
	selected, err := s.SelectDefinition("plan-a", 150)
	if err != nil {
		t.Fatalf("SelectDefinition at 150 failed: %v", err)
	}
	if selected.Version != 1 || selected.Slots[0] != "a" {
		t.Fatalf("selected at 150 = version %d slots %v, want version 1 slots [a]", selected.Version, selected.Slots)
	}
}

func TestMaterializeBeforeFirstDefinitionReturnsNoDefinition(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	if _, err := s.Materialize("plan-a", 99); !errors.Is(err, impl.ErrNoDefinition) {
		t.Fatalf("Materialize before first generation error = %v, want ErrNoDefinition", err)
	}
	if _, err := s.Materialize("plan-missing", 100); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("Materialize unknown plan error = %v, want ErrPlanNotFound", err)
	}
	if _, err := s.SelectDefinition("plan-missing", 100); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("SelectDefinition unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestMaterializeTwiceKeepsPinnedVersion(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	if _, err := s.Materialize("plan-a", 150); err != nil {
		t.Fatalf("first Materialize failed: %v", err)
	}
	publishDefinition(t, s, "plan-a", 120, []string{"b"})
	point, err := s.Materialize("plan-a", 150)
	if err != nil {
		t.Fatalf("second Materialize failed: %v", err)
	}
	if point.PinnedVersion != 1 {
		t.Fatalf("pinned version after new generation = %d, want 1", point.PinnedVersion)
	}
	stats, err := s.PlanStats("plan-a")
	if err != nil {
		t.Fatalf("PlanStats failed: %v", err)
	}
	if stats.Materialized != 1 {
		t.Fatalf("materialized points = %d, want 1", stats.Materialized)
	}
}

func TestPlanStatsCountsOnlyMaterializedPoints(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	if _, err := s.Materialize("plan-a", 100); err != nil {
		t.Fatalf("Materialize at 100 failed: %v", err)
	}
	if _, err := s.Materialize("plan-a", 200); err != nil {
		t.Fatalf("Materialize at 200 failed: %v", err)
	}
	before, err := s.PlanStats("plan-a")
	if err != nil {
		t.Fatalf("PlanStats before backfill failed: %v", err)
	}
	if before.Materialized != 2 {
		t.Fatalf("materialized before backfill = %d, want 2", before.Materialized)
	}
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 100, "manual", 2); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	runBackfill(t, s, "b1")
	after, err := s.PlanStats("plan-a")
	if err != nil {
		t.Fatalf("PlanStats after backfill failed: %v", err)
	}
	if after.Materialized != 2 {
		t.Fatalf("materialized after backfill = %d, want 2", after.Materialized)
	}
}

func TestPlanBackfillValidatesWindowAndOptions(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	if _, err := s.PlanBackfill("b1", "plan-a", 300, 100, 100, "manual", 1); !errors.Is(err, impl.ErrInvalidBackfill) {
		t.Fatalf("reversed window error = %v, want ErrInvalidBackfill", err)
	}
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 0, "manual", 1); !errors.Is(err, impl.ErrInvalidBackfill) {
		t.Fatalf("zero step error = %v, want ErrInvalidBackfill", err)
	}
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 50, "", 1); !errors.Is(err, impl.ErrInvalidBackfill) {
		t.Fatalf("empty source error = %v, want ErrInvalidBackfill", err)
	}
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 50, "manual", 0); !errors.Is(err, impl.ErrInvalidBackfill) {
		t.Fatalf("zero concurrency error = %v, want ErrInvalidBackfill", err)
	}
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 50, "manual", impl.MaxBackfillConcurrency+1); !errors.Is(err, impl.ErrInvalidBackfill) {
		t.Fatalf("over-limit concurrency error = %v, want ErrInvalidBackfill", err)
	}
	if _, err := s.PlanBackfill("b1", "plan-missing", 100, 300, 50, "manual", 1); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestPlanBackfillRecordsSourceAndConcurrency(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	batch, err := s.PlanBackfill("b1", "plan-a", 100, 300, 100, "replay-by-hand", 2)
	if err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	if batch.BatchID != "b1" || batch.PlanID != "plan-a" {
		t.Fatalf("batch identity = %+v", batch)
	}
	if batch.Source != "replay-by-hand" || batch.Concurrency != 2 {
		t.Fatalf("source/concurrency = %q/%d, want replay-by-hand/2", batch.Source, batch.Concurrency)
	}
	if batch.Status != impl.BatchStatusPlanned || len(batch.Results) != 0 {
		t.Fatalf("planned batch = status %q results %d", batch.Status, len(batch.Results))
	}
	list, err := s.Backfills("plan-a")
	if err != nil {
		t.Fatalf("Backfills failed: %v", err)
	}
	if len(list) != 1 || list[0].BatchID != "b1" {
		t.Fatalf("backfill list = %+v", list)
	}
}

func TestRunBackfillUsesHistoricalVersionPerPoint(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a", "b"})
	publishDefinition(t, s, "plan-a", 500, []string{"c"})
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 100, "replay", 2); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	done := runBackfill(t, s, "b1")
	if done.Status != impl.BatchStatusCompleted {
		t.Fatalf("batch status = %q, want completed", done.Status)
	}
	if len(done.Results) != 3 {
		t.Fatalf("result count = %d, want 3", len(done.Results))
	}
	for i, res := range done.Results {
		wantAt := int64(100 + i*100)
		if res.NominalAt != wantAt {
			t.Fatalf("result %d nominal instant = %d, want %d", i, res.NominalAt, wantAt)
		}
		if res.Skipped {
			t.Fatalf("result %d unexpectedly skipped", i)
		}
		if res.Version != 1 {
			t.Fatalf("result %d version = %d, want historical version 1", i, res.Version)
		}
		if len(res.Slots) != 2 || res.Slots[0] != "a" || res.Slots[1] != "b" {
			t.Fatalf("result %d slots = %v, want historical slots [a b]", i, res.Slots)
		}
	}
}

func TestRunBackfillUsesVersionInsideLaterWindow(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	publishDefinition(t, s, "plan-a", 500, []string{"b"})
	if _, err := s.PlanBackfill("b1", "plan-a", 500, 700, 100, "replay", 1); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	done := runBackfill(t, s, "b1")
	if len(done.Results) != 3 {
		t.Fatalf("result count = %d, want 3", len(done.Results))
	}
	for i, res := range done.Results {
		if res.Version != 2 {
			t.Fatalf("result %d version = %d, want 2", i, res.Version)
		}
		if len(res.Slots) != 1 || res.Slots[0] != "b" {
			t.Fatalf("result %d slots = %v, want [b]", i, res.Slots)
		}
	}
}

func TestRunBackfillSkipsPointsWithoutDefinition(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 200, []string{"a"})
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 300, 100, "replay", 1); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	done := runBackfill(t, s, "b1")
	if len(done.Results) != 3 {
		t.Fatalf("result count = %d, want 3", len(done.Results))
	}
	if !done.Results[0].Skipped || done.Results[0].Reason != impl.SkipReasonNoDefinition {
		t.Fatalf("first result = %+v, want skipped without definition", done.Results[0])
	}
	if done.Results[1].Skipped || done.Results[1].Version != 1 {
		t.Fatalf("second result = %+v, want replayed version 1", done.Results[1])
	}
	skipped, err := s.SkipMissing("b1")
	if err != nil {
		t.Fatalf("SkipMissing failed: %v", err)
	}
	if len(skipped) != 1 || skipped[0].NominalAt != 100 {
		t.Fatalf("skipped points = %+v, want one point at 100", skipped)
	}
}

func TestRunBackfillRejectsSecondRun(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 200, 100, "replay", 1); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	runBackfill(t, s, "b1")
	if _, err := s.RunBackfill("b1"); !errors.Is(err, impl.ErrBackfillCompleted) {
		t.Fatalf("second RunBackfill error = %v, want ErrBackfillCompleted", err)
	}
	if _, err := s.RunBackfill("missing"); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("unknown batch error = %v, want ErrBatchNotFound", err)
	}
}

func TestSnapshotRestorePreservesVersionsPointsAndBatches(t *testing.T) {
	s := newSchedulerStore(t)
	publishDefinition(t, s, "plan-a", 100, []string{"a"})
	publishDefinition(t, s, "plan-a", 400, []string{"b"})
	if _, err := s.Materialize("plan-a", 150); err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	if _, err := s.PlanBackfill("b1", "plan-a", 100, 200, 50, "replay", 2); err != nil {
		t.Fatalf("PlanBackfill failed: %v", err)
	}
	runBackfill(t, s, "b1")
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSchedulingBackfillSnapshot()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	versions, err := restored.Versions("plan-a")
	if err != nil {
		t.Fatalf("Versions after restore failed: %v", err)
	}
	if len(versions) != 2 || versions[0].Slots[0] != "a" || versions[1].Slots[0] != "b" {
		t.Fatalf("restored versions = %+v", versions)
	}
	point, err := restored.Materialize("plan-a", 150)
	if err != nil {
		t.Fatalf("Materialize after restore failed: %v", err)
	}
	if point.PinnedVersion != 1 {
		t.Fatalf("restored pinned version = %d, want 1", point.PinnedVersion)
	}
	batches, err := restored.Backfills("plan-a")
	if err != nil {
		t.Fatalf("Backfills after restore failed: %v", err)
	}
	if len(batches) != 1 || len(batches[0].Results) != 3 {
		t.Fatalf("restored batches = %+v, want one batch with 3 results", batches)
	}
	stats, err := restored.PlanStats("plan-a")
	if err != nil {
		t.Fatalf("PlanStats after restore failed: %v", err)
	}
	if stats.Materialized != 1 {
		t.Fatalf("restored materialized points = %d, want 1", stats.Materialized)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	s := impl.NewSchedulingBackfillSnapshot()
	if err := s.Restore([]byte("{not-a-snapshot}")); !errors.Is(err, impl.ErrSnapshotCorrupt) {
		t.Fatalf("corrupt snapshot error = %v, want ErrSnapshotCorrupt", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrSnapshotCorrupt) {
		t.Fatalf("nil snapshot error = %v, want ErrSnapshotCorrupt", err)
	}
}
