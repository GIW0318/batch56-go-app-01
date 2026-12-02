package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-scheduler-04"
)

func mustScheduler(t *testing.T) *impl.SchedulingDependencySkip {
	t.Helper()
	s := impl.NewSchedulingDependencySkip()
	if s == nil {
		t.Fatalf("NewSchedulingDependencySkip returned nil")
	}
	return s
}

func mustPlan(t *testing.T, s *impl.SchedulingDependencySkip, runID string, steps []impl.StepSpec) impl.RunPlan {
	t.Helper()
	plan, err := s.PlanRun(runID, steps)
	if err != nil {
		t.Fatalf("PlanRun(%q) failed: %v", runID, err)
	}
	return plan
}

func mustPin(t *testing.T, s *impl.SchedulingDependencySkip, runID string) impl.GraphPin {
	t.Helper()
	pin, err := s.PinGraph(runID)
	if err != nil {
		t.Fatalf("PinGraph(%q) failed: %v", runID, err)
	}
	return pin
}

func mustRun(t *testing.T, s *impl.SchedulingDependencySkip, runID, stepID string) impl.StepState {
	t.Helper()
	st, err := s.RunStep(runID, stepID)
	if err != nil {
		t.Fatalf("RunStep(%q, %q) failed: %v", runID, stepID, err)
	}
	return st
}

func phaseOf(t *testing.T, s *impl.SchedulingDependencySkip, runID, stepID string) impl.StepState {
	t.Helper()
	states, err := s.StepStates(runID)
	if err != nil {
		t.Fatalf("StepStates(%q) failed: %v", runID, err)
	}
	for _, st := range states {
		if st.StepID == stepID {
			return st
		}
	}
	t.Fatalf("step %q not found in run %q", stepID, runID)
	return impl.StepState{}
}

func TestPlanRunRejectsDuplicateAndExisting(t *testing.T) {
	s := mustScheduler(t)
	_, err := s.PlanRun("run-1", []impl.StepSpec{{StepID: "a"}, {StepID: "a"}})
	if !errors.Is(err, impl.ErrDuplicateStep) {
		t.Fatalf("duplicate step: got %v, want ErrDuplicateStep", err)
	}
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}})
	if _, err := s.PlanRun("run-1", []impl.StepSpec{{StepID: "b"}}); !errors.Is(err, impl.ErrRunExists) {
		t.Fatalf("second PlanRun: got %v, want ErrRunExists", err)
	}
}

func TestPlanRunRejectsCycleAndUnknownDependency(t *testing.T) {
	s := mustScheduler(t)
	_, err := s.PlanRun("run-1", []impl.StepSpec{
		{StepID: "a", Deps: []string{"b"}},
		{StepID: "b", Deps: []string{"a"}},
	})
	if !errors.Is(err, impl.ErrCycleDetected) {
		t.Fatalf("cycle: got %v, want ErrCycleDetected", err)
	}
	_, err = s.PlanRun("run-2", []impl.StepSpec{{StepID: "a", Deps: []string{"ghost"}}})
	if !errors.Is(err, impl.ErrUnknownStep) {
		t.Fatalf("unknown dependency: got %v, want ErrUnknownStep", err)
	}
}

func TestPinGraphPinsOnce(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}, {StepID: "b", Deps: []string{"a"}}})
	pin := mustPin(t, s, "run-1")
	if pin.GraphVersion != 1 || pin.StepCount != 2 || pin.EdgeCount != 1 {
		t.Fatalf("pin = %+v, want version 1 steps 2 edges 1", pin)
	}
	if _, err := s.PinGraph("run-1"); !errors.Is(err, impl.ErrGraphPinned) {
		t.Fatalf("second PinGraph: got %v, want ErrGraphPinned", err)
	}
	if _, err := s.PlanRun("run-1", []impl.StepSpec{{StepID: "c"}}); !errors.Is(err, impl.ErrGraphPinned) {
		t.Fatalf("replan after pin: got %v, want ErrGraphPinned", err)
	}
	states, err := s.StepStates("run-1")
	if err != nil {
		t.Fatalf("StepStates after rejected replan: %v", err)
	}
	if len(states) != 2 || states[0].StepID != "a" || states[1].StepID != "b" {
		t.Fatalf("states after rejected replan = %+v, want [a b] pending", states)
	}
}

func TestRunStepRequiresPinnedGraph(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}})
	if _, err := s.RunStep("run-1", "a"); !errors.Is(err, impl.ErrGraphNotPinned) {
		t.Fatalf("run before pin: got %v, want ErrGraphNotPinned", err)
	}
}

func TestRunStepFollowsDependencyOrder(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}, {StepID: "b", Deps: []string{"a"}}})
	mustPin(t, s, "run-1")
	if _, err := s.RunStep("run-1", "b"); !errors.Is(err, impl.ErrUpstreamNotReady) {
		t.Fatalf("run b before a: got %v, want ErrUpstreamNotReady", err)
	}
	st := mustRun(t, s, "run-1", "a")
	if st.Phase != impl.PhaseDone || !st.Executed {
		t.Fatalf("a after run = %+v, want done and executed", st)
	}
	st = mustRun(t, s, "run-1", "b")
	if st.Phase != impl.PhaseDone || !st.Executed {
		t.Fatalf("b after run = %+v, want done and executed", st)
	}
	if _, err := s.RunStep("run-1", "a"); !errors.Is(err, impl.ErrStepState) {
		t.Fatalf("second run of a: got %v, want ErrStepState", err)
	}
	states, err := s.StepStates("run-1")
	if err != nil {
		t.Fatalf("StepStates: %v", err)
	}
	if len(states) != 2 || states[0].StepID != "a" || states[1].StepID != "b" {
		t.Fatalf("states order = %+v, want declaration order [a b]", states)
	}
}

func TestSkipPropagatesAsDependencySkip(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{
		{StepID: "a"},
		{StepID: "b", Deps: []string{"a"}},
		{StepID: "c", Deps: []string{"b"}},
	})
	mustPin(t, s, "run-1")
	skipped, err := s.SkipStep("run-1", "a", "condition not met")
	if err != nil {
		t.Fatalf("SkipStep(a): %v", err)
	}
	if skipped.Phase != impl.PhaseSkipped || skipped.SkipCause != impl.SkipCauseCondition || skipped.Executed {
		t.Fatalf("a after skip = %+v, want condition skipped and not executed", skipped)
	}
	for _, id := range []string{"b", "c"} {
		st := phaseOf(t, s, "run-1", id)
		if st.Phase != impl.PhaseSkipped || st.SkipCause != impl.SkipCauseDependency || st.Executed {
			t.Fatalf("%s after upstream skip = %+v, want dependency skipped and not executed", id, st)
		}
	}
	if _, err := s.RunStep("run-1", "b"); !errors.Is(err, impl.ErrStepState) {
		t.Fatalf("run dependency-skipped b: got %v, want ErrStepState", err)
	}
}

func TestTolerateFailureDegradesOneLevelOnly(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{
		{StepID: "a"},
		{StepID: "b", Deps: []string{"a"}},
		{StepID: "c", Deps: []string{"b"}},
	})
	mustPin(t, s, "run-1")
	if _, err := s.FailStep("run-1", "a", "upstream timeout"); err != nil {
		t.Fatalf("FailStep(a): %v", err)
	}
	tolerated, err := s.TolerateFailure("run-1", "a")
	if err != nil {
		t.Fatalf("TolerateFailure(a): %v", err)
	}
	if tolerated.Phase != impl.PhaseDegraded || !tolerated.Tolerated {
		t.Fatalf("a after tolerate = %+v, want degraded and tolerated", tolerated)
	}
	if st := phaseOf(t, s, "run-1", "b"); st.Phase != impl.PhaseDegraded || !st.Degraded {
		t.Fatalf("b after tolerate = %+v, want degraded", st)
	}
	if st := phaseOf(t, s, "run-1", "c"); st.Phase != impl.PhasePending || st.Degraded {
		t.Fatalf("c after tolerate = %+v, want pending and not degraded", st)
	}
	bst := mustRun(t, s, "run-1", "b")
	if bst.Phase != impl.PhaseDone || !bst.Degraded {
		t.Fatalf("b after run = %+v, want done and still degraded", bst)
	}
	cst := mustRun(t, s, "run-1", "c")
	if cst.Phase != impl.PhaseDone || cst.Degraded {
		t.Fatalf("c after run = %+v, want done and not degraded", cst)
	}
	summary, err := s.FinishRun("run-1")
	if err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	if !summary.Success || summary.Done != 2 || summary.Degraded != 1 || summary.Blocked != 0 {
		t.Fatalf("summary = %+v, want success done 2 degraded 1 blocked 0", summary)
	}
}

func TestBlockDownstreamStopsExecution(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{
		{StepID: "a"},
		{StepID: "b", Deps: []string{"a"}},
		{StepID: "c", Deps: []string{"b"}},
	})
	mustPin(t, s, "run-1")
	if _, err := s.FailStep("run-1", "a", "disk full"); err != nil {
		t.Fatalf("FailStep(a): %v", err)
	}
	blocked, err := s.BlockDownstream("run-1", "a")
	if err != nil {
		t.Fatalf("BlockDownstream(a): %v", err)
	}
	if len(blocked) != 3 {
		t.Fatalf("blocked = %d steps, want 3", len(blocked))
	}
	for _, st := range blocked {
		if st.Phase != impl.PhaseBlocked || st.Executed {
			t.Fatalf("blocked step %q = %+v, want blocked and not executed", st.StepID, st)
		}
	}
	if _, err := s.RunStep("run-1", "b"); !errors.Is(err, impl.ErrStepState) {
		t.Fatalf("run blocked b: got %v, want ErrStepState", err)
	}
}

func TestFinishRunRejectsNonTerminalSteps(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}, {StepID: "b"}})
	mustPin(t, s, "run-1")
	mustRun(t, s, "run-1", "a")
	if _, err := s.FinishRun("run-1"); !errors.Is(err, impl.ErrFinishIncomplete) {
		t.Fatalf("FinishRun with pending b: got %v, want ErrFinishIncomplete", err)
	}
}

func TestFinishRunWithBlockedIsNotSuccess(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{
		{StepID: "a"},
		{StepID: "b", Deps: []string{"a"}},
		{StepID: "c"},
	})
	mustPin(t, s, "run-1")
	mustRun(t, s, "run-1", "c")
	if _, err := s.FailStep("run-1", "a", "bad input"); err != nil {
		t.Fatalf("FailStep(a): %v", err)
	}
	if _, err := s.BlockDownstream("run-1", "a"); err != nil {
		t.Fatalf("BlockDownstream(a): %v", err)
	}
	summary, err := s.FinishRun("run-1")
	if err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	if summary.Success {
		t.Fatalf("summary.Success = true, want false with blocked steps")
	}
	if summary.Done != 1 || summary.Blocked != 2 {
		t.Fatalf("summary = %+v, want done 1 blocked 2", summary)
	}
	if _, err := s.FinishRun("run-1"); !errors.Is(err, impl.ErrRunFinished) {
		t.Fatalf("second FinishRun: got %v, want ErrRunFinished", err)
	}
}

func TestFinishRunCountsMixedOutcomes(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}, {StepID: "b"}, {StepID: "c"}})
	mustPin(t, s, "run-1")
	mustRun(t, s, "run-1", "a")
	if _, err := s.SkipStep("run-1", "b", "not selected"); err != nil {
		t.Fatalf("SkipStep(b): %v", err)
	}
	if _, err := s.FailStep("run-1", "c", "flaky"); err != nil {
		t.Fatalf("FailStep(c): %v", err)
	}
	if _, err := s.TolerateFailure("run-1", "c"); err != nil {
		t.Fatalf("TolerateFailure(c): %v", err)
	}
	summary, err := s.FinishRun("run-1")
	if err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	if !summary.Success || summary.Done != 1 || summary.Skipped != 1 || summary.Degraded != 1 || summary.Blocked != 0 {
		t.Fatalf("summary = %+v, want success done 1 skipped 1 degraded 1 blocked 0", summary)
	}
}

func TestStepStatesReturnsCopies(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}})
	mustPin(t, s, "run-1")
	states, err := s.StepStates("run-1")
	if err != nil {
		t.Fatalf("StepStates: %v", err)
	}
	states[0].Phase = impl.PhaseDone
	states[0].Executed = true
	again, err := s.StepStates("run-1")
	if err != nil {
		t.Fatalf("StepStates again: %v", err)
	}
	if again[0].Phase != impl.PhasePending || again[0].Executed {
		t.Fatalf("mutating returned slice changed internal state: %+v", again[0])
	}
	if _, err := s.StepStates("run-404"); !errors.Is(err, impl.ErrUnknownRun) {
		t.Fatalf("unknown run: got %v, want ErrUnknownRun", err)
	}
}

func TestSnapshotRestoreKeepsPinnedRun(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}, {StepID: "b", Deps: []string{"a"}}})
	mustPin(t, s, "run-1")
	mustRun(t, s, "run-1", "a")
	snap, err := s.Snapshot("run-1")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(snap) == 0 {
		t.Fatalf("Snapshot returned empty payload")
	}
	fresh := mustScheduler(t)
	runID, err := fresh.Restore(snap)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if runID != "run-1" {
		t.Fatalf("Restore runID = %q, want run-1", runID)
	}
	states, err := fresh.StepStates("run-1")
	if err != nil {
		t.Fatalf("StepStates after restore: %v", err)
	}
	if len(states) != 2 || states[0].Phase != impl.PhaseDone || states[1].Phase != impl.PhasePending {
		t.Fatalf("states after restore = %+v, want a done and b pending", states)
	}
	mustRun(t, fresh, "run-1", "b")
	if _, err := fresh.Restore([]byte("{not a snapshot")); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("Restore garbage: got %v, want ErrInvalidSnapshot", err)
	}
}

func TestFailStepAndTolerateValidation(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}, {StepID: "b"}})
	mustPin(t, s, "run-1")
	if _, err := s.TolerateFailure("run-1", "a"); !errors.Is(err, impl.ErrStepState) {
		t.Fatalf("tolerate pending step: got %v, want ErrStepState", err)
	}
	if _, err := s.FailStep("run-1", "a", "first failure"); err != nil {
		t.Fatalf("FailStep(a): %v", err)
	}
	if _, err := s.FailStep("run-1", "a", "second failure"); !errors.Is(err, impl.ErrStepState) {
		t.Fatalf("fail twice: got %v, want ErrStepState", err)
	}
	if _, err := s.TolerateFailure("run-1", "a"); err != nil {
		t.Fatalf("TolerateFailure(a): %v", err)
	}
	if _, err := s.TolerateFailure("run-1", "a"); !errors.Is(err, impl.ErrStepState) {
		t.Fatalf("tolerate twice: got %v, want ErrStepState", err)
	}
}

func TestConcurrentRunStepExecutesOnce(t *testing.T) {
	s := mustScheduler(t)
	mustPlan(t, s, "run-1", []impl.StepSpec{{StepID: "a"}})
	mustPin(t, s, "run-1")
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	stateErrs := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.RunStep("run-1", "a")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrStepState):
				stateErrs++
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("concurrent RunStep successes = %d, want 1", success)
	}
	if stateErrs != workers-1 {
		t.Fatalf("concurrent RunStep state errors = %d, want %d", stateErrs, workers-1)
	}
	if st := phaseOf(t, s, "run-1", "a"); st.Phase != impl.PhaseDone || !st.Executed {
		t.Fatalf("a after concurrent run = %+v, want done and executed", st)
	}
}
