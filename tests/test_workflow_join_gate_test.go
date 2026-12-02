package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-workflow-07"
)

func workflowBranches() []impl.BranchSpec {
	return []impl.BranchSpec{
		{ID: "b1", Initiator: "alice"},
		{ID: "b2", Initiator: "bob"},
		{ID: "b3", Initiator: "carol"},
	}
}

func mustFork(t *testing.T, g *impl.WorkflowJoinGate) impl.ForkState {
	t.Helper()
	state, err := g.Fork("join-1", "next-node", workflowBranches())
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if len(state.Branches) != 3 {
		t.Fatalf("Fork returned %d branches, want 3", len(state.Branches))
	}
	return state
}

func branchStateOf(t *testing.T, g *impl.WorkflowJoinGate, branchID string) impl.BranchState {
	t.Helper()
	for _, state := range g.GetBranchStates("join-1") {
		if state.ID == branchID {
			return state
		}
	}
	t.Fatalf("branch %q not found", branchID)
	return impl.BranchState{}
}

func TestForkCreatesWaitingBranches(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	state := mustFork(t, g)
	if state.JoinState != impl.JoinWaiting {
		t.Fatalf("fork join state = %q, want %q", state.JoinState, impl.JoinWaiting)
	}
	if state.Successor != "next-node" {
		t.Fatalf("fork successor = %q, want next-node", state.Successor)
	}
	if state.Sealed {
		t.Fatalf("fresh fork is already sealed")
	}
	for _, branch := range state.Branches {
		if branch.State != impl.BranchWaiting {
			t.Fatalf("branch %s state = %q, want %q", branch.ID, branch.State, impl.BranchWaiting)
		}
	}
}

func TestForkRejectsInvalidSets(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	if _, err := g.Fork("join-1", "next-node", []impl.BranchSpec{{ID: "b1", Initiator: "alice"}}); !errors.Is(err, impl.ErrTooFewBranches) {
		t.Fatalf("single-branch fork error = %v, want ErrTooFewBranches", err)
	}
	many := make([]impl.BranchSpec, 0, impl.MaxParallelBranches+1)
	for i := 0; i <= impl.MaxParallelBranches; i++ {
		many = append(many, impl.BranchSpec{ID: "b" + string(rune('a'+i)), Initiator: "alice"})
	}
	if _, err := g.Fork("join-1", "next-node", many); !errors.Is(err, impl.ErrTooManyBranches) {
		t.Fatalf("oversized fork error = %v, want ErrTooManyBranches", err)
	}
	duplicate := []impl.BranchSpec{
		{ID: "b1", Initiator: "alice"},
		{ID: "b1", Initiator: "bob"},
	}
	if _, err := g.Fork("join-1", "next-node", duplicate); !errors.Is(err, impl.ErrDuplicateBranch) {
		t.Fatalf("duplicate branch error = %v, want ErrDuplicateBranch", err)
	}
	if _, err := g.Fork("", "next-node", workflowBranches()); !errors.Is(err, impl.ErrEmptyJoinID) {
		t.Fatalf("empty join id error = %v, want ErrEmptyJoinID", err)
	}
	if _, err := g.Fork("join-1", "", workflowBranches()); !errors.Is(err, impl.ErrEmptySuccessor) {
		t.Fatalf("empty successor error = %v, want ErrEmptySuccessor", err)
	}
}

func TestStartBranchMovesToRunning(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if err := g.StartBranch("join-1", "b1"); err != nil {
		t.Fatalf("StartBranch(b1): %v", err)
	}
	if got := branchStateOf(t, g, "b1").State; got != impl.BranchRunning {
		t.Fatalf("b1 state after start = %q, want %q", got, impl.BranchRunning)
	}
	if err := g.StartBranch("join-1", "b1"); !errors.Is(err, impl.ErrBranchStarted) {
		t.Fatalf("second StartBranch error = %v, want ErrBranchStarted", err)
	}
}

func TestArriveRecordsArrival(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if err := g.StartBranch("join-1", "b1"); err != nil {
		t.Fatalf("StartBranch(b1): %v", err)
	}
	state, err := g.Arrive("join-1", "b1")
	if err != nil {
		t.Fatalf("Arrive(b1): %v", err)
	}
	if state.State != impl.BranchArrived {
		t.Fatalf("Arrive returned state %q, want %q", state.State, impl.BranchArrived)
	}
	if got := branchStateOf(t, g, "b1").State; got != impl.BranchArrived {
		t.Fatalf("b1 state after arrival = %q, want %q", got, impl.BranchArrived)
	}
}

func TestDuplicateArriveCountsOnce(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if _, err := g.Arrive("join-1", "b1"); err != nil {
		t.Fatalf("first Arrive(b1): %v", err)
	}
	if _, err := g.Arrive("join-1", "b1"); err != nil {
		t.Fatalf("duplicate Arrive(b1): %v", err)
	}
	explain, err := g.ExplainJoin("join-1")
	if err != nil {
		t.Fatalf("ExplainJoin: %v", err)
	}
	if explain.Arrived != 1 {
		t.Fatalf("arrived count after duplicate arrival = %d, want 1", explain.Arrived)
	}
	if explain.Pending != 2 {
		t.Fatalf("pending count = %d, want 2", explain.Pending)
	}
}

func TestSkipBeforeStartByInitiator(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if err := g.SkipBranch("join-1", "b2", "bob"); err != nil {
		t.Fatalf("SkipBranch(b2, bob): %v", err)
	}
	if got := branchStateOf(t, g, "b2").State; got != impl.BranchSkipped {
		t.Fatalf("b2 state after skip = %q, want %q", got, impl.BranchSkipped)
	}
}

func TestSkipAfterStartRejected(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if err := g.StartBranch("join-1", "b2"); err != nil {
		t.Fatalf("StartBranch(b2): %v", err)
	}
	if err := g.SkipBranch("join-1", "b2", "bob"); !errors.Is(err, impl.ErrBranchStarted) {
		t.Fatalf("SkipBranch after start error = %v, want ErrBranchStarted", err)
	}
}

func TestSkipByNonInitiatorRejected(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if err := g.SkipBranch("join-1", "b1", "bob"); !errors.Is(err, impl.ErrNotInitiator) {
		t.Fatalf("SkipBranch by non-initiator error = %v, want ErrNotInitiator", err)
	}
}

func TestJoinBlockedWhileBranchPending(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if _, err := g.Arrive("join-1", "b1"); err != nil {
		t.Fatalf("Arrive(b1): %v", err)
	}
	if _, err := g.Arrive("join-1", "b2"); err != nil {
		t.Fatalf("Arrive(b2): %v", err)
	}
	if _, err := g.Join("join-1"); !errors.Is(err, impl.ErrJoinNotReady) {
		t.Fatalf("Join with one pending branch error = %v, want ErrJoinNotReady", err)
	}
	if state, ok := g.JoinState("join-1"); !ok || state != impl.JoinWaiting {
		t.Fatalf("JoinState = %q, %v; want %q, true", state, ok, impl.JoinWaiting)
	}
}

func TestJoinAdvancesWhenAllArrived(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	for _, id := range []string{"b1", "b2", "b3"} {
		if _, err := g.Arrive("join-1", id); err != nil {
			t.Fatalf("Arrive(%s): %v", id, err)
		}
	}
	result, err := g.Join("join-1")
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	if !result.Advanced {
		t.Fatalf("Join did not advance the successor")
	}
	if result.Successor != "next-node" {
		t.Fatalf("Join successor = %q, want next-node", result.Successor)
	}
	if result.Arrived != 3 || result.Skipped != 0 {
		t.Fatalf("Join counts = arrived %d skipped %d, want 3/0", result.Arrived, result.Skipped)
	}
	if state, ok := g.JoinState("join-1"); !ok || state != impl.JoinAdvanced {
		t.Fatalf("JoinState after join = %q, %v; want %q", state, ok, impl.JoinAdvanced)
	}
}

func TestJoinAdvancesWithArrivedAndSkipped(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if _, err := g.Arrive("join-1", "b1"); err != nil {
		t.Fatalf("Arrive(b1): %v", err)
	}
	if _, err := g.Arrive("join-1", "b2"); err != nil {
		t.Fatalf("Arrive(b2): %v", err)
	}
	if err := g.SkipBranch("join-1", "b3", "carol"); err != nil {
		t.Fatalf("SkipBranch(b3): %v", err)
	}
	result, err := g.Join("join-1")
	if err != nil {
		t.Fatalf("Join with skip: %v", err)
	}
	if !result.Advanced || result.Arrived != 2 || result.Skipped != 1 {
		t.Fatalf("Join result = %+v, want advanced with 2 arrived and 1 skipped", result)
	}
}

func TestJoinTwiceRejected(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	for _, id := range []string{"b1", "b2", "b3"} {
		if _, err := g.Arrive("join-1", id); err != nil {
			t.Fatalf("Arrive(%s): %v", id, err)
		}
	}
	if _, err := g.Join("join-1"); err != nil {
		t.Fatalf("first Join: %v", err)
	}
	if _, err := g.Join("join-1"); !errors.Is(err, impl.ErrAlreadyJoined) {
		t.Fatalf("second Join error = %v, want ErrAlreadyJoined", err)
	}
}

func TestFailBranchAbortBlocksJoin(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if _, err := g.Arrive("join-1", "b1"); err != nil {
		t.Fatalf("Arrive(b1): %v", err)
	}
	if err := g.StartBranch("join-1", "b2"); err != nil {
		t.Fatalf("StartBranch(b2): %v", err)
	}
	state, err := g.FailBranch("join-1", "b2", impl.PolicyAbort)
	if err != nil {
		t.Fatalf("FailBranch(b2, abort): %v", err)
	}
	if state != impl.JoinFailed {
		t.Fatalf("join state after abort = %q, want %q", state, impl.JoinFailed)
	}
	if _, err := g.Join("join-1"); !errors.Is(err, impl.ErrJoinFailed) {
		t.Fatalf("Join after abort error = %v, want ErrJoinFailed", err)
	}
}

func TestExplainJoinReportsCounts(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if _, err := g.Arrive("join-1", "b1"); err != nil {
		t.Fatalf("Arrive(b1): %v", err)
	}
	if err := g.SkipBranch("join-1", "b2", "bob"); err != nil {
		t.Fatalf("SkipBranch(b2): %v", err)
	}
	explain, err := g.ExplainJoin("join-1")
	if err != nil {
		t.Fatalf("ExplainJoin: %v", err)
	}
	if explain.Arrived != 1 || explain.Skipped != 1 || explain.Pending != 1 {
		t.Fatalf("explanation counts = %+v, want arrived 1 skipped 1 pending 1", explain)
	}
	if explain.Successor != "next-node" {
		t.Fatalf("explanation successor = %q, want next-node", explain.Successor)
	}
	if explain.JoinState != impl.JoinWaiting {
		t.Fatalf("explanation join state = %q, want %q", explain.JoinState, impl.JoinWaiting)
	}
}

func TestSealForkRejectsSecondSeal(t *testing.T) {
	g := impl.NewWorkflowJoinGate()
	mustFork(t, g)
	if err := g.SealFork("join-1"); err != nil {
		t.Fatalf("SealFork: %v", err)
	}
	if err := g.SealFork("join-1"); !errors.Is(err, impl.ErrForkSealed) {
		t.Fatalf("second SealFork error = %v, want ErrForkSealed", err)
	}
	if got := len(g.GetBranchStates("join-1")); got != 3 {
		t.Fatalf("branch count after seal = %d, want 3", got)
	}
}
