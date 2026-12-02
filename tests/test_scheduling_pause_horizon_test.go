package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-scheduler-06"
)

func newHorizon(t *testing.T, retryBudget, burstCap int) *impl.SchedulingPauseHorizon {
	t.Helper()
	h, err := impl.NewSchedulingPauseHorizon(retryBudget, burstCap)
	if err != nil {
		t.Fatalf("NewSchedulingPauseHorizon(%d, %d) failed: %v", retryBudget, burstCap, err)
	}
	return h
}

func point(jobID string, nominalAt int64) impl.PlanPoint {
	return impl.PlanPoint{JobID: jobID, NominalAt: nominalAt}
}

func TestNewHorizonRejectsNonPositiveBudget(t *testing.T) {
	if _, err := impl.NewSchedulingPauseHorizon(0, 3); !errors.Is(err, impl.ErrInvalidHorizonConfig) {
		t.Fatalf("zero retry budget error = %v, want ErrInvalidHorizonConfig", err)
	}
	if _, err := impl.NewSchedulingPauseHorizon(3, 0); !errors.Is(err, impl.ErrInvalidHorizonConfig) {
		t.Fatalf("zero burst cap error = %v, want ErrInvalidHorizonConfig", err)
	}
}

func TestSoftPauseMaterializesWithoutClaiming(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if _, err := h.PauseSoft(10); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	report, err := h.Materialize(100, []impl.PlanPoint{point("job-a", 20), point("job-b", 30)})
	if err != nil {
		t.Fatalf("Materialize during soft pause failed: %v", err)
	}
	if len(report.Queued) != 2 {
		t.Fatalf("queued during soft pause = %d, want 2", len(report.Queued))
	}
	if len(report.Holes) != 0 {
		t.Fatalf("holes during soft pause = %d, want 0", len(report.Holes))
	}
	if report.Mode != impl.PauseSoft {
		t.Fatalf("materialize mode = %q, want %q", report.Mode, impl.PauseSoft)
	}
	if got := len(h.Backlog()); got != 2 {
		t.Fatalf("backlog after soft materialize = %d, want 2", got)
	}
	if _, err := h.ClaimNext(110); !errors.Is(err, impl.ErrPaused) {
		t.Fatalf("claim during soft pause error = %v, want ErrPaused", err)
	}
}

func TestHardPauseRecordsHolesOnly(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if _, err := h.PauseHard(10); err != nil {
		t.Fatalf("PauseHard failed: %v", err)
	}
	report, err := h.Materialize(100, []impl.PlanPoint{point("job-a", 20), point("job-b", 30)})
	if err != nil {
		t.Fatalf("Materialize during hard pause failed: %v", err)
	}
	if len(report.Queued) != 0 {
		t.Fatalf("queued during hard pause = %d, want 0", len(report.Queued))
	}
	if len(report.Holes) != 2 {
		t.Fatalf("holes during hard pause = %d, want 2", len(report.Holes))
	}
	if got := len(h.Backlog()); got != 0 {
		t.Fatalf("backlog after hard materialize = %d, want 0", got)
	}
	if got := len(h.Holes()); got != 2 {
		t.Fatalf("recorded holes = %d, want 2", got)
	}
}

func TestResumeKeepsHolesUncaught(t *testing.T) {
	h := newHorizon(t, 5, 3)
	if _, err := h.PauseHard(10); err != nil {
		t.Fatalf("PauseHard failed: %v", err)
	}
	if _, err := h.Materialize(100, []impl.PlanPoint{point("job-a", 20), point("job-b", 30)}); err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	report, err := h.Resume(110)
	if err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if report.Holes != 2 {
		t.Fatalf("resume holes = %d, want 2", report.Holes)
	}
	if report.Backlog != 0 {
		t.Fatalf("resume backlog = %d, want 0", report.Backlog)
	}
	if _, err := h.ClaimNext(120); !errors.Is(err, impl.ErrNoBacklog) {
		t.Fatalf("claim after hard pause resume error = %v, want ErrNoBacklog", err)
	}
	if got := len(h.Holes()); got != 2 {
		t.Fatalf("holes after resume = %d, want 2", got)
	}
}

func TestSoftBacklogCatchUpFollowsNominalOrder(t *testing.T) {
	h := newHorizon(t, 5, 5)
	if _, err := h.PauseSoft(5); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	due := []impl.PlanPoint{point("job-late", 30), point("job-early", 10), point("job-mid", 20)}
	if _, err := h.Materialize(100, due); err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	if _, err := h.Resume(110); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	want := []string{"job-early", "job-mid", "job-late"}
	for i, wantJob := range want {
		got, err := h.ClaimNext(120 + int64(i))
		if err != nil {
			t.Fatalf("ClaimNext #%d failed: %v", i+1, err)
		}
		if got.JobID != wantJob {
			t.Fatalf("ClaimNext #%d job = %q, want %q", i+1, got.JobID, wantJob)
		}
	}
}

func TestResumeBurstCapLimitsClaims(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if _, err := h.PauseSoft(5); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	due := []impl.PlanPoint{point("job-a", 10), point("job-b", 20), point("job-c", 30)}
	if _, err := h.Materialize(100, due); err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	report, err := h.Resume(110)
	if err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if report.BurstCap != 2 {
		t.Fatalf("resume burst cap = %d, want 2", report.BurstCap)
	}
	if _, err := h.ClaimNext(120); err != nil {
		t.Fatalf("first claim failed: %v", err)
	}
	if _, err := h.ClaimNext(121); err != nil {
		t.Fatalf("second claim failed: %v", err)
	}
	if _, err := h.ClaimNext(122); !errors.Is(err, impl.ErrBurstExhausted) {
		t.Fatalf("third claim error = %v, want ErrBurstExhausted", err)
	}
	if got := len(h.Backlog()); got != 1 {
		t.Fatalf("backlog after burst cap = %d, want 1", got)
	}
}

func TestSoftPauseLeavesInFlightRuns(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if err := h.StartRun("run-1", "job-a", 10); err != nil {
		t.Fatalf("StartRun failed: %v", err)
	}
	if _, err := h.PauseSoft(20); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	runs := h.InFlight()
	if len(runs) != 1 || runs[0].RunID != "run-1" {
		t.Fatalf("in-flight after soft pause = %+v, want run-1", runs)
	}
	if _, err := h.Resume(30); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if got := len(h.InFlight()); got != 1 {
		t.Fatalf("in-flight after resume = %d, want 1", got)
	}
}

func TestHardPauseLeavesInFlightRuns(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if err := h.StartRun("run-7", "job-b", 10); err != nil {
		t.Fatalf("StartRun failed: %v", err)
	}
	if _, err := h.PauseHard(20); err != nil {
		t.Fatalf("PauseHard failed: %v", err)
	}
	runs := h.InFlight()
	if len(runs) != 1 || runs[0].JobID != "job-b" {
		t.Fatalf("in-flight after hard pause = %+v, want job-b run", runs)
	}
}

func TestResumePreservesRetryBudgetAndFailures(t *testing.T) {
	h := newHorizon(t, 5, 2)
	for i := 0; i < 2; i++ {
		if _, err := h.RecordFailure("job-a"); err != nil {
			t.Fatalf("RecordFailure #%d failed: %v", i+1, err)
		}
	}
	if got := h.FailuresOf("job-a"); got != 2 {
		t.Fatalf("failures before pause = %d, want 2", got)
	}
	if _, err := h.PauseSoft(30); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	if _, err := h.Resume(40); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if got := h.FailuresOf("job-a"); got != 2 {
		t.Fatalf("failures after resume = %d, want 2", got)
	}
	if got := h.RetryRemaining("job-a"); got != 3 {
		t.Fatalf("retry remaining after resume = %d, want 3", got)
	}
}

func TestRecordFailureStopsAtRetryBudget(t *testing.T) {
	h := newHorizon(t, 2, 2)
	if _, err := h.RecordFailure("job-a"); err != nil {
		t.Fatalf("first failure failed: %v", err)
	}
	if _, err := h.RecordFailure("job-a"); err != nil {
		t.Fatalf("second failure failed: %v", err)
	}
	if _, err := h.RecordFailure("job-a"); !errors.Is(err, impl.ErrRetryExhausted) {
		t.Fatalf("third failure error = %v, want ErrRetryExhausted", err)
	}
	if got := h.RetryRemaining("job-a"); got != 0 {
		t.Fatalf("retry remaining = %d, want 0", got)
	}
	if got := h.FailuresOf("job-a"); got != 2 {
		t.Fatalf("failures = %d, want 2", got)
	}
}

func TestMaterializeRejectsOutOfOrderNominal(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if _, err := h.Materialize(100, []impl.PlanPoint{point("job-a", 50)}); err != nil {
		t.Fatalf("first Materialize failed: %v", err)
	}
	if _, err := h.Materialize(120, []impl.PlanPoint{point("job-b", 40)}); !errors.Is(err, impl.ErrNominalOutOfOrder) {
		t.Fatalf("out-of-order materialize error = %v, want ErrNominalOutOfOrder", err)
	}
}

func TestMaterializeRejectsFuturePoint(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if _, err := h.Materialize(100, []impl.PlanPoint{point("job-a", 150)}); !errors.Is(err, impl.ErrFuturePoint) {
		t.Fatalf("future point error = %v, want ErrFuturePoint", err)
	}
}

func TestSnapshotRestoreKeepsPauseBacklogAndRuns(t *testing.T) {
	h := newHorizon(t, 5, 3)
	if _, err := h.PauseSoft(10); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	if _, err := h.Materialize(100, []impl.PlanPoint{point("job-a", 20), point("job-b", 30)}); err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	if err := h.StartRun("run-2", "job-a", 40); err != nil {
		t.Fatalf("StartRun failed: %v", err)
	}
	if _, err := h.RecordFailure("job-a"); err != nil {
		t.Fatalf("RecordFailure failed: %v", err)
	}
	data, err := h.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newHorizon(t, 1, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Mode(); got != impl.PauseSoft {
		t.Fatalf("restored mode = %q, want %q", got, impl.PauseSoft)
	}
	if got := len(restored.Backlog()); got != 2 {
		t.Fatalf("restored backlog = %d, want 2", got)
	}
	if got := len(restored.InFlight()); got != 1 {
		t.Fatalf("restored in-flight = %d, want 1", got)
	}
	if got := restored.FailuresOf("job-a"); got != 1 {
		t.Fatalf("restored failures = %d, want 1", got)
	}
	if got := restored.RetryRemaining("job-a"); got != 4 {
		t.Fatalf("restored retry remaining = %d, want 4", got)
	}
}

func TestRestoreKeepsResumeBurstBudget(t *testing.T) {
	h := newHorizon(t, 5, 1)
	if _, err := h.PauseSoft(5); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	if _, err := h.Materialize(100, []impl.PlanPoint{point("job-a", 10), point("job-b", 20)}); err != nil {
		t.Fatalf("Materialize failed: %v", err)
	}
	if _, err := h.Resume(110); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if _, err := h.ClaimNext(120); err != nil {
		t.Fatalf("first claim after resume failed: %v", err)
	}
	data, err := h.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newHorizon(t, 1, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, err := restored.ClaimNext(130); !errors.Is(err, impl.ErrBurstExhausted) {
		t.Fatalf("claim after restore error = %v, want ErrBurstExhausted", err)
	}
}

func TestPauseTransitionsRejectInvalidState(t *testing.T) {
	h := newHorizon(t, 5, 2)
	if _, err := h.Resume(10); !errors.Is(err, impl.ErrNotPaused) {
		t.Fatalf("resume while running error = %v, want ErrNotPaused", err)
	}
	if _, err := h.PauseSoft(20); err != nil {
		t.Fatalf("PauseSoft failed: %v", err)
	}
	if _, err := h.PauseSoft(30); !errors.Is(err, impl.ErrAlreadyPaused) {
		t.Fatalf("second PauseSoft error = %v, want ErrAlreadyPaused", err)
	}
	if _, err := h.Resume(40); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if _, err := h.Resume(50); !errors.Is(err, impl.ErrNotPaused) {
		t.Fatalf("second Resume error = %v, want ErrNotPaused", err)
	}
}
