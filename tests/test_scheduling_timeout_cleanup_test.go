package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-scheduler-08"
)

func newScheduler(grace, units, budget int) *impl.SchedulingTimeoutCleanup {
	return impl.NewSchedulingTimeoutCleanup(impl.Policy{
		SoftGraceTicks: grace,
		CleanupUnits:   units,
		CleanupBudget:  budget,
	})
}

func mustStart(t *testing.T, s *impl.SchedulingTimeoutCleanup, planID, runID string) {
	t.Helper()
	if err := s.StartRun(planID, runID); err != nil {
		t.Fatalf("StartRun(%q, %q) failed: %v", planID, runID, err)
	}
}

func mustRunState(t *testing.T, s *impl.SchedulingTimeoutCleanup, runID string) impl.RunState {
	t.Helper()
	state, err := s.RunState(runID)
	if err != nil {
		t.Fatalf("RunState(%q) failed: %v", runID, err)
	}
	return state
}

func mustHardTimeout(t *testing.T, s *impl.SchedulingTimeoutCleanup, runID string) {
	t.Helper()
	if state, err := s.HardTimeout(runID); err != nil || state != impl.RunHardTimedOut {
		t.Fatalf("HardTimeout(%q) = (%v, %v), want (hard_timed_out, nil)", runID, state, err)
	}
}

func TestStartRunCreatesRunningPlanPoint(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan", "run")

	if state := mustRunState(t, s, "run"); state != impl.RunRunning {
		t.Fatalf("state = %v, want running", state)
	}
	info, err := s.RunInfo("run")
	if err != nil {
		t.Fatalf("RunInfo failed: %v", err)
	}
	if info.RunID != "run" || info.PlanID != "plan" || info.State != impl.RunRunning || info.Dirty {
		t.Fatalf("info = %+v", info)
	}
	if got := s.DiscardedResults("plan"); got != 0 {
		t.Fatalf("DiscardedResults = %d, want 0", got)
	}
	if _, err := s.RunState("missing"); !errors.Is(err, impl.ErrUnknownRun) {
		t.Fatalf("RunState(missing) error = %v, want ErrUnknownRun", err)
	}
}

func TestStartRunRejectsDuplicateRunID(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan-a", "run")

	if err := s.StartRun("plan-b", "run"); !errors.Is(err, impl.ErrRunExists) {
		t.Fatalf("duplicate StartRun error = %v, want ErrRunExists", err)
	}
}

func TestStartRunBlocksSecondActivePoint(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan", "run-1")

	if err := s.StartRun("plan", "run-2"); !errors.Is(err, impl.ErrPlanBlocked) {
		t.Fatalf("second point error = %v, want ErrPlanBlocked", err)
	}
	if state, err := s.Complete("run-1"); err != nil || state != impl.RunCompleted {
		t.Fatalf("Complete = (%v, %v), want (completed, nil)", state, err)
	}
	mustStart(t, s, "plan", "run-2")
	if state := mustRunState(t, s, "run-2"); state != impl.RunRunning {
		t.Fatalf("run-2 state = %v, want running", state)
	}
}

func TestSoftTimeoutSignalsCooperativeAbort(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan", "run")

	state, err := s.SoftTimeout("run")
	if err != nil || state != impl.RunSoftTimedOut {
		t.Fatalf("SoftTimeout = (%v, %v), want (soft_timed_out, nil)", state, err)
	}
	if got := s.AbortSignals("run"); got != 1 {
		t.Fatalf("AbortSignals = %d, want 1", got)
	}
	if _, err := s.SoftTimeout("run"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second SoftTimeout error = %v, want ErrInvalidState", err)
	}
	if got := s.AbortSignals("run"); got != 1 {
		t.Fatalf("AbortSignals after repeat = %d, want 1", got)
	}
}

func TestSoftTimeoutGraceExpiresToHardTimeout(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan", "run")
	if state, err := s.SoftTimeout("run"); err != nil || state != impl.RunSoftTimedOut {
		t.Fatalf("SoftTimeout = (%v, %v)", state, err)
	}

	if fired := s.Tick(2); len(fired) != 0 {
		t.Fatalf("Tick(2) fired = %v, want none", fired)
	}
	if state := mustRunState(t, s, "run"); state != impl.RunSoftTimedOut {
		t.Fatalf("state before grace expiry = %v, want soft_timed_out", state)
	}
	fired := s.Tick(1)
	if len(fired) != 1 || fired[0] != "run" {
		t.Fatalf("Tick(1) fired = %v, want [run]", fired)
	}
	if state := mustRunState(t, s, "run"); state != impl.RunHardTimedOut {
		t.Fatalf("state after grace expiry = %v, want hard_timed_out", state)
	}
	if got := s.Cleanups("plan"); len(got) != 1 || got[0] != "run" {
		t.Fatalf("Cleanups = %v, want [run]", got)
	}
}

func TestHardTimeoutClosesResultWindow(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan", "run")
	mustHardTimeout(t, s, "run")

	accepted, err := s.SubmitResult("run", []byte("late-result"))
	if err != nil {
		t.Fatalf("SubmitResult failed: %v", err)
	}
	if accepted {
		t.Fatalf("SubmitResult accepted after hard timeout")
	}
	if got := s.DiscardedResults("plan"); got != 1 {
		t.Fatalf("DiscardedResults = %d, want 1", got)
	}
	accepted, err = s.SubmitResult("run", []byte("second"))
	if err != nil || accepted {
		t.Fatalf("second SubmitResult = (%v, %v), want (false, nil)", accepted, err)
	}
	if got := s.DiscardedResults("plan"); got != 2 {
		t.Fatalf("DiscardedResults = %d, want 2", got)
	}
}

func TestCleanupCompletesAfterHardTimeout(t *testing.T) {
	s := newScheduler(2, 2, 3)
	mustStart(t, s, "plan", "run")
	mustHardTimeout(t, s, "run")

	report, err := s.Cleanup("run")
	if err != nil {
		t.Fatalf("first Cleanup failed: %v", err)
	}
	if report.State != impl.CleanupPending || report.SpentUnits != 1 ||
		report.BudgetUnits != 3 || report.WorkUnits != 2 || report.RemainingUnits != 1 {
		t.Fatalf("first cleanup report = %+v", report)
	}
	if state := mustRunState(t, s, "run"); state != impl.RunPendingCleanup {
		t.Fatalf("state after first cleanup = %v, want pending_cleanup", state)
	}
	report, err = s.Cleanup("run")
	if err != nil {
		t.Fatalf("second Cleanup failed: %v", err)
	}
	if report.State != impl.CleanupDone || report.RemainingUnits != 0 {
		t.Fatalf("second cleanup report = %+v", report)
	}
	if state := mustRunState(t, s, "run"); state != impl.RunCleaned {
		t.Fatalf("state after completed cleanup = %v, want cleaned", state)
	}
}

func TestPendingCleanupBlocksNextPoint(t *testing.T) {
	s := newScheduler(2, 2, 2)
	mustStart(t, s, "plan", "run")
	mustHardTimeout(t, s, "run")
	if _, err := s.Cleanup("run"); err != nil {
		t.Fatalf("Cleanup failed: %v", err)
	}

	if err := s.StartRun("plan", "next"); !errors.Is(err, impl.ErrPlanBlocked) {
		t.Fatalf("StartRun while cleanup pending error = %v, want ErrPlanBlocked", err)
	}
	if got := s.Cleanups("plan"); len(got) != 1 || got[0] != "run" {
		t.Fatalf("Cleanups = %v, want [run]", got)
	}
	if _, err := s.Cleanup("run"); err != nil {
		t.Fatalf("final Cleanup failed: %v", err)
	}
	mustStart(t, s, "plan", "next")
	if state := mustRunState(t, s, "next"); state != impl.RunRunning {
		t.Fatalf("next state = %v, want running", state)
	}
}

func TestReleaseNextUnblocksPlan(t *testing.T) {
	s := newScheduler(2, 3, 1)
	mustStart(t, s, "plan", "run")
	mustHardTimeout(t, s, "run")
	if _, err := s.Cleanup("run"); !errors.Is(err, impl.ErrCleanupBudgetExhausted) {
		t.Fatalf("Cleanup error = %v, want ErrCleanupBudgetExhausted", err)
	}
	if err := s.StartRun("plan", "next"); !errors.Is(err, impl.ErrPlanBlocked) {
		t.Fatalf("StartRun blocked error = %v, want ErrPlanBlocked", err)
	}
	if err := s.ReleaseNext("plan"); err != nil {
		t.Fatalf("ReleaseNext failed: %v", err)
	}
	mustStart(t, s, "plan", "next")
	if state := mustRunState(t, s, "next"); state != impl.RunRunning {
		t.Fatalf("next state = %v, want running", state)
	}
	if err := s.ReleaseNext("other-plan"); !errors.Is(err, impl.ErrNoPendingCleanup) {
		t.Fatalf("ReleaseNext(other-plan) error = %v, want ErrNoPendingCleanup", err)
	}
}

func TestCleanupBudgetExhaustedKeepsPending(t *testing.T) {
	s := newScheduler(2, 3, 2)
	mustStart(t, s, "plan", "run")
	mustHardTimeout(t, s, "run")

	report, err := s.Cleanup("run")
	if err != nil || report.State != impl.CleanupPending || report.SpentUnits != 1 {
		t.Fatalf("first cleanup = (%+v, %v)", report, err)
	}
	report, err = s.Cleanup("run")
	if !errors.Is(err, impl.ErrCleanupBudgetExhausted) {
		t.Fatalf("second cleanup error = %v, want ErrCleanupBudgetExhausted", err)
	}
	if report.State != impl.CleanupExhausted || report.SpentUnits != 2 || report.RemainingUnits != 1 {
		t.Fatalf("exhausted report = %+v", report)
	}
	await, err := s.AwaitCleanup("run")
	if err != nil {
		t.Fatalf("AwaitCleanup failed: %v", err)
	}
	if await.State != impl.CleanupExhausted || await.SpentUnits != 2 ||
		await.BudgetUnits != 2 || await.WorkUnits != 3 || await.RemainingUnits != 1 {
		t.Fatalf("AwaitCleanup = %+v", await)
	}
	if state := mustRunState(t, s, "run"); state != impl.RunPendingCleanup {
		t.Fatalf("state = %v, want pending_cleanup", state)
	}
}

func TestCleanupAfterDoneIsIdempotent(t *testing.T) {
	s := newScheduler(1, 1, 1)
	mustStart(t, s, "plan", "run")
	mustHardTimeout(t, s, "run")

	report, err := s.Cleanup("run")
	if err != nil || report.State != impl.CleanupDone || report.SpentUnits != 1 {
		t.Fatalf("cleanup = (%+v, %v)", report, err)
	}
	again, err := s.Cleanup("run")
	if err != nil {
		t.Fatalf("repeat Cleanup failed: %v", err)
	}
	if again.State != impl.CleanupDone || again.SpentUnits != 1 || again.RemainingUnits != 0 {
		t.Fatalf("repeat cleanup = %+v", again)
	}
	if state := mustRunState(t, s, "run"); state != impl.RunCleaned {
		t.Fatalf("state = %v, want cleaned", state)
	}
}

func TestSubmitResultAcceptedDuringGrace(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan", "run")

	accepted, err := s.SubmitResult("run", []byte("normal"))
	if err != nil || !accepted {
		t.Fatalf("running SubmitResult = (%v, %v), want (true, nil)", accepted, err)
	}
	if state, err := s.SoftTimeout("run"); err != nil || state != impl.RunSoftTimedOut {
		t.Fatalf("SoftTimeout = (%v, %v)", state, err)
	}
	accepted, err = s.SubmitResult("run", []byte("rollback"))
	if err != nil || !accepted {
		t.Fatalf("grace SubmitResult = (%v, %v), want (true, nil)", accepted, err)
	}
	if got := s.DiscardedResults("plan"); got != 0 {
		t.Fatalf("DiscardedResults = %d, want 0", got)
	}
}

func TestCompletedRunDoesNotBlockPlan(t *testing.T) {
	s := newScheduler(3, 2, 2)
	mustStart(t, s, "plan", "run")
	if state, err := s.Complete("run"); err != nil || state != impl.RunCompleted {
		t.Fatalf("Complete = (%v, %v), want (completed, nil)", state, err)
	}
	if got := s.Cleanups("plan"); len(got) != 0 {
		t.Fatalf("Cleanups = %v, want empty", got)
	}
	mustStart(t, s, "plan", "next")
	if state := mustRunState(t, s, "next"); state != impl.RunRunning {
		t.Fatalf("next state = %v, want running", state)
	}
}

func TestSnapshotRestoreKeepsBlocking(t *testing.T) {
	s := newScheduler(2, 2, 2)
	mustStart(t, s, "plan", "run")
	mustHardTimeout(t, s, "run")
	if _, err := s.Cleanup("run"); err != nil {
		t.Fatalf("Cleanup failed: %v", err)
	}
	if accepted, err := s.SubmitResult("run", []byte("late")); err != nil || accepted {
		t.Fatalf("SubmitResult = (%v, %v), want (false, nil)", accepted, err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newScheduler(5, 5, 5)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if state := mustRunState(t, restored, "run"); state != impl.RunPendingCleanup {
		t.Fatalf("restored state = %v, want pending_cleanup", state)
	}
	if err := restored.StartRun("plan", "next"); !errors.Is(err, impl.ErrPlanBlocked) {
		t.Fatalf("restored StartRun error = %v, want ErrPlanBlocked", err)
	}
	if got := restored.DiscardedResults("plan"); got != 1 {
		t.Fatalf("restored DiscardedResults = %d, want 1", got)
	}
	if got := restored.Cleanups("plan"); len(got) != 1 || got[0] != "run" {
		t.Fatalf("restored Cleanups = %v, want [run]", got)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	s := newScheduler(2, 2, 2)
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(garbage) error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore([]byte(`{"version":9}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(version 9) error = %v, want ErrBadSnapshot", err)
	}
}
