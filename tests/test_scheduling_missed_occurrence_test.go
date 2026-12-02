package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch56-go-app-scheduler-01"
)

var schedBase = time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC)

func newSchedulerLedger(t *testing.T) *impl.SchedulingMissedOccurrence {
	t.Helper()
	m := impl.NewSchedulingMissedOccurrence(4*time.Minute+30*time.Second, 2, 3)
	if m == nil {
		t.Fatal("NewSchedulingMissedOccurrence returned nil")
	}
	return m
}

func mustRegisterSchedule(t *testing.T, m *impl.SchedulingMissedOccurrence, id string, first time.Time, interval time.Duration) {
	t.Helper()
	if err := m.RegisterSchedule(impl.Schedule{ID: id, First: first, Interval: interval}); err != nil {
		t.Fatalf("RegisterSchedule(%q) failed: %v", id, err)
	}
}

func mustMarkDowntime(t *testing.T, m *impl.SchedulingMissedOccurrence, id string, from, to time.Time) {
	t.Helper()
	if err := m.MarkDowntime(id, from, to); err != nil {
		t.Fatalf("MarkDowntime(%q) failed: %v", id, err)
	}
}

func mustRecover(t *testing.T, m *impl.SchedulingMissedOccurrence, id string, now time.Time) impl.RecoveryResult {
	t.Helper()
	result, err := m.Recover(id, now)
	if err != nil {
		t.Fatalf("Recover(%q) failed: %v", id, err)
	}
	return result
}

func TestRegisterScheduleRejectsDuplicateID(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase, time.Minute)
	err := m.RegisterSchedule(impl.Schedule{ID: "nightly", First: schedBase.Add(time.Hour), Interval: 2 * time.Minute})
	if !errors.Is(err, impl.ErrScheduleExists) {
		t.Fatalf("duplicate schedule error = %v, want ErrScheduleExists", err)
	}
}

func TestRegisterScheduleRejectsNonPositiveInterval(t *testing.T) {
	m := newSchedulerLedger(t)
	err := m.RegisterSchedule(impl.Schedule{ID: "nightly", First: schedBase, Interval: 0})
	if !errors.Is(err, impl.ErrInvalidSchedule) {
		t.Fatalf("zero interval error = %v, want ErrInvalidSchedule", err)
	}
}

func TestOccurrenceIdentityIncludesNominalTime(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase, time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(3*time.Minute))
	mustRecover(t, m, "nightly", schedBase.Add(3*time.Minute))

	occurrences := m.Occurrences("nightly")
	if len(occurrences) != 3 {
		t.Fatalf("occurrences = %d, want 3 distinct nominal points", len(occurrences))
	}
	seen := make(map[time.Time]bool, len(occurrences))
	for _, occ := range occurrences {
		if seen[occ.Nominal] {
			t.Fatalf("duplicate occurrence for nominal %v", occ.Nominal)
		}
		seen[occ.Nominal] = true
		if occ.ScheduleID != "nightly" {
			t.Fatalf("occurrence schedule = %q, want nightly", occ.ScheduleID)
		}
	}
}

func TestRecoverMaterializesOnlyPointsInsideWindow(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(10*time.Minute))
	result := mustRecover(t, m, "nightly", schedBase.Add(10*time.Minute))

	if len(result.Materialized) != 5 {
		t.Fatalf("materialized = %d, want 5 points inside the compensation window", len(result.Materialized))
	}
	if len(result.Skipped) != 5 {
		t.Fatalf("skipped = %d, want 5 points outside the compensation window", len(result.Skipped))
	}
	for _, occ := range result.Materialized {
		if occ.State != impl.StateMaterialized {
			t.Fatalf("materialized point %v state = %q, want %q", occ.Nominal, occ.State, impl.StateMaterialized)
		}
	}
	for _, occ := range result.Skipped {
		if occ.State != impl.StateSkipped {
			t.Fatalf("skipped point %v state = %q, want %q", occ.Nominal, occ.State, impl.StateSkipped)
		}
	}
}

func TestSkippedOutsideWindowCarriesReason(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(10*time.Minute))
	result := mustRecover(t, m, "nightly", schedBase.Add(10*time.Minute))

	if len(result.Skipped) == 0 {
		t.Fatal("expected skipped points outside the compensation window")
	}
	for _, occ := range result.Skipped {
		if occ.Reason != impl.ReasonOutsideWindow {
			t.Fatalf("skip reason for %v = %q, want %q", occ.Nominal, occ.Reason, impl.ReasonOutsideWindow)
		}
	}
}

func TestCollapseMaterializesOnlyLastPointInWindow(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(10*time.Minute))
	if err := m.Collapse("nightly", true); err != nil {
		t.Fatalf("Collapse failed: %v", err)
	}
	result := mustRecover(t, m, "nightly", schedBase.Add(10*time.Minute))

	if len(result.Materialized) != 1 {
		t.Fatalf("materialized = %d, want exactly one point under the collapse policy", len(result.Materialized))
	}
	if !result.Materialized[0].Nominal.Equal(schedBase.Add(10 * time.Minute)) {
		t.Fatalf("collapsed point = %v, want the last point in the window", result.Materialized[0].Nominal)
	}
	collapsedSkipped := 0
	for _, occ := range result.Skipped {
		if occ.Reason == impl.ReasonCollapsePolicy {
			collapsedSkipped++
			if !occ.Nominal.Equal(schedBase.Add(6*time.Minute)) &&
				!occ.Nominal.Equal(schedBase.Add(7*time.Minute)) &&
				!occ.Nominal.Equal(schedBase.Add(8*time.Minute)) &&
				!occ.Nominal.Equal(schedBase.Add(9*time.Minute)) {
				t.Fatalf("collapsed skip nominal = %v, want an in-window point before the last one", occ.Nominal)
			}
		}
	}
	if collapsedSkipped != 4 {
		t.Fatalf("collapse-policy skips = %d, want 4", collapsedSkipped)
	}
}

func TestSkipOccurrenceIsIdempotent(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	nominal := schedBase.Add(time.Minute)
	if err := m.SkipOccurrence("nightly", nominal, impl.ReasonManual); err != nil {
		t.Fatalf("SkipOccurrence failed: %v", err)
	}
	if err := m.SkipOccurrence("nightly", nominal, impl.ReasonManual); err != nil {
		t.Fatalf("second SkipOccurrence failed: %v", err)
	}
	occurrences := m.Occurrences("nightly")
	if len(occurrences) != 1 {
		t.Fatalf("occurrences = %d, want one skipped record", len(occurrences))
	}
	if occurrences[0].State != impl.StateSkipped || occurrences[0].Reason != impl.ReasonManual {
		t.Fatalf("occurrence = %+v, want a skipped manual record", occurrences[0])
	}
}

func TestSkipOccurrenceRequiresReason(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	err := m.SkipOccurrence("nightly", schedBase.Add(time.Minute), "")
	if !errors.Is(err, impl.ErrReasonRequired) {
		t.Fatalf("empty reason error = %v, want ErrReasonRequired", err)
	}
}

func TestMaterializeIsIdempotent(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	nominal := schedBase.Add(time.Minute)
	first, err := m.Materialize("nightly", nominal)
	if err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	second, err := m.Materialize("nightly", nominal)
	if err != nil {
		t.Fatalf("second Materialize failed: %v", err)
	}
	if first.State != impl.StateMaterialized || second.State != impl.StateMaterialized {
		t.Fatalf("states = %q, %q, want materialized", first.State, second.State)
	}
	if len(m.Occurrences("nightly")) != 1 {
		t.Fatalf("occurrences = %d, want one materialized point", len(m.Occurrences("nightly")))
	}
}

func TestMaterializeRejectsSkippedPoint(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	nominal := schedBase.Add(time.Minute)
	if err := m.SkipOccurrence("nightly", nominal, impl.ReasonManual); err != nil {
		t.Fatalf("SkipOccurrence failed: %v", err)
	}
	if _, err := m.Materialize("nightly", nominal); !errors.Is(err, impl.ErrOccurrenceSkipped) {
		t.Fatalf("materialize skipped point error = %v, want ErrOccurrenceSkipped", err)
	}
}

func TestMaterializeRejectsOffGridNominal(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	if _, err := m.Materialize("nightly", schedBase.Add(90*time.Second)); !errors.Is(err, impl.ErrInvalidNominal) {
		t.Fatalf("off-grid nominal error = %v, want ErrInvalidNominal", err)
	}
}

func TestOccurrencesAreSortedByNominalTime(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(4*time.Minute))
	mustRecover(t, m, "nightly", schedBase.Add(4*time.Minute))
	occurrences := m.Occurrences("nightly")
	if len(occurrences) != 4 {
		t.Fatalf("occurrences = %d, want 4", len(occurrences))
	}
	for i := 1; i < len(occurrences); i++ {
		if !occurrences[i].Nominal.After(occurrences[i-1].Nominal) {
			t.Fatalf("occurrences not sorted at %d: %v then %v", i, occurrences[i-1].Nominal, occurrences[i].Nominal)
		}
	}
}

func TestCompensationLaneLimitIsIndependent(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(3*time.Minute))
	result := mustRecover(t, m, "nightly", schedBase.Add(3*time.Minute))
	if result.BatchID == "" {
		t.Fatal("recovery did not create a compensation batch")
	}

	first, err := m.ReserveCompensation(result.BatchID)
	if err != nil || first != 1 {
		t.Fatalf("first compensation reservation = (%d, %v), want (1, nil)", first, err)
	}
	second, err := m.ReserveCompensation(result.BatchID)
	if err != nil || second != 2 {
		t.Fatalf("second compensation reservation = (%d, %v), want (2, nil)", second, err)
	}
	if _, err := m.ReserveCompensation(result.BatchID); !errors.Is(err, impl.ErrCompensationLaneFull) {
		t.Fatalf("third compensation reservation error = %v, want ErrCompensationLaneFull", err)
	}
	normal, err := m.ReserveNormal("nightly")
	if err != nil {
		t.Fatalf("normal lane reservation failed while compensation lane is full: %v", err)
	}
	if normal != 1 {
		t.Fatalf("normal lane in-flight = %d, want 1", normal)
	}
	if err := m.ReleaseCompensation(result.BatchID); err != nil {
		t.Fatalf("ReleaseCompensation failed: %v", err)
	}
}

func TestCompensationBatchLookup(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(3*time.Minute))
	result := mustRecover(t, m, "nightly", schedBase.Add(3*time.Minute))

	batch, err := m.CompensationBatch(result.BatchID)
	if err != nil {
		t.Fatalf("CompensationBatch(%q) failed: %v", result.BatchID, err)
	}
	if batch.Limit != 2 {
		t.Fatalf("batch limit = %d, want 2", batch.Limit)
	}
	if len(batch.Occurrences) != 3 {
		t.Fatalf("batch occurrences = %d, want 3", len(batch.Occurrences))
	}
	if _, err := m.CompensationBatch("no-such-batch"); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("unknown batch error = %v, want ErrBatchNotFound", err)
	}
}

func TestSnapshotRestorePreservesOccurrenceState(t *testing.T) {
	m := newSchedulerLedger(t)
	mustRegisterSchedule(t, m, "nightly", schedBase.Add(time.Minute), time.Minute)
	mustMarkDowntime(t, m, "nightly", schedBase.Add(time.Minute), schedBase.Add(4*time.Minute))
	mustRecover(t, m, "nightly", schedBase.Add(4*time.Minute))
	if err := m.Collapse("nightly", true); err != nil {
		t.Fatalf("Collapse failed: %v", err)
	}

	before := m.Occurrences("nightly")
	snapshot, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSchedulerLedger(t)
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after := restored.Occurrences("nightly")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("occurrences after restore = %+v, want %+v", after, before)
	}
}
