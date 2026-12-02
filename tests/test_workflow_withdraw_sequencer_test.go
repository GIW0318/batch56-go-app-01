package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-workflow-04"
)

func mustSequencer(t *testing.T) *impl.WorkflowWithdrawSequencer {
	t.Helper()
	w := impl.NewWorkflowWithdrawSequencer()
	if w == nil {
		t.Fatalf("NewWorkflowWithdrawSequencer returned nil")
	}
	return w
}

func mustStart(t *testing.T, w *impl.WorkflowWithdrawSequencer, instanceID string) impl.Instance {
	t.Helper()
	inst, err := w.StartInstance(instanceID, "alice", []string{"u1", "u2"})
	if err != nil {
		t.Fatalf("StartInstance(%q): %v", instanceID, err)
	}
	return inst
}

func mustWithdraw(t *testing.T, w *impl.WorkflowWithdrawSequencer, instanceID string, seq int64) impl.WithdrawRecord {
	t.Helper()
	rec, err := w.Withdraw(instanceID, "alice", seq)
	if err != nil {
		t.Fatalf("Withdraw(%q, %d): %v", instanceID, seq, err)
	}
	return rec
}

func mustDecide(t *testing.T, w *impl.WorkflowWithdrawSequencer, instanceID string, seq int64) impl.DecisionRecord {
	t.Helper()
	rec, err := w.Decide(instanceID, "u1", impl.DecisionApprove, seq)
	if err != nil {
		t.Fatalf("Decide(%q, %d): %v", instanceID, seq, err)
	}
	return rec
}

func TestStartInstanceValidatesInputs(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	if _, err := w.StartInstance("inst-1", "alice", []string{"u1"}); !errors.Is(err, impl.ErrInstanceExists) {
		t.Fatalf("duplicate instance: got %v, want ErrInstanceExists", err)
	}
	if _, err := w.StartInstance("inst-2", "alice", nil); !errors.Is(err, impl.ErrInvalidApprovers) {
		t.Fatalf("empty approvers: got %v, want ErrInvalidApprovers", err)
	}
	if _, err := w.StartInstance("inst-3", "alice", []string{"u1", "u1"}); !errors.Is(err, impl.ErrInvalidApprovers) {
		t.Fatalf("duplicate approver: got %v, want ErrInvalidApprovers", err)
	}
}

func TestWithdrawInvalidatesPendingTodos(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	rec := mustWithdraw(t, w, "inst-1", 1)
	if !rec.Applied {
		t.Fatalf("withdraw record = %+v, want applied", rec)
	}
	pending, err := w.ListPending("inst-1")
	if err != nil {
		t.Fatalf("ListPending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending after withdraw = %v, want empty", pending)
	}
	explain, err := w.ExplainState("inst-1")
	if err != nil {
		t.Fatalf("ExplainState: %v", err)
	}
	if explain.State != impl.StateWithdrawn || explain.EffectiveAction != impl.ActionWithdraw {
		t.Fatalf("state after withdraw = %+v, want withdrawn by withdraw", explain)
	}
}

func TestWithdrawRejectsAfterAppliedDecision(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	mustDecide(t, w, "inst-1", 1)
	if _, err := w.Withdraw("inst-1", "alice", 2); !errors.Is(err, impl.ErrWithdrawAfterDecision) {
		t.Fatalf("withdraw after decision: got %v, want ErrWithdrawAfterDecision", err)
	}
}

func TestWithdrawRejectsBadSeqAndNonInitiator(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	if _, err := w.Withdraw("inst-1", "alice", 0); !errors.Is(err, impl.ErrInvalidSeq) {
		t.Fatalf("zero seq: got %v, want ErrInvalidSeq", err)
	}
	if _, err := w.Withdraw("inst-1", "mallory", 1); !errors.Is(err, impl.ErrNotInitiator) {
		t.Fatalf("wrong initiator: got %v, want ErrNotInitiator", err)
	}
	if _, err := w.Withdraw("inst-404", "alice", 1); !errors.Is(err, impl.ErrUnknownInstance) {
		t.Fatalf("unknown instance: got %v, want ErrUnknownInstance", err)
	}
}

func TestDecideRejectsUnknownApproverAndBadInput(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	if _, err := w.Decide("inst-1", "u9", impl.DecisionApprove, 1); !errors.Is(err, impl.ErrUnknownApprover) {
		t.Fatalf("unknown approver: got %v, want ErrUnknownApprover", err)
	}
	if _, err := w.Decide("inst-1", "u1", "maybe", 1); !errors.Is(err, impl.ErrInvalidDecision) {
		t.Fatalf("bad decision: got %v, want ErrInvalidDecision", err)
	}
	if _, err := w.Decide("inst-1", "u1", impl.DecisionApprove, -1); !errors.Is(err, impl.ErrInvalidSeq) {
		t.Fatalf("bad seq: got %v, want ErrInvalidSeq", err)
	}
}

func TestDecisionWithLowerSeqOverturnsWithdraw(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	withdrawRec := mustWithdraw(t, w, "inst-1", 5)
	decisionRec := mustDecide(t, w, "inst-1", 3)
	if !decisionRec.Applied {
		t.Fatalf("decision record = %+v, want applied", decisionRec)
	}
	explain, err := w.ExplainState("inst-1")
	if err != nil {
		t.Fatalf("ExplainState: %v", err)
	}
	if explain.State != impl.StateCompleted || explain.EffectiveAction != impl.ActionDecision || explain.EffectiveSeq != 3 {
		t.Fatalf("state after lower seq decision = %+v, want completed by decision at 3", explain)
	}
	found := false
	for _, id := range explain.Conflicts {
		if id == withdrawRec.RecordID {
			found = true
		}
	}
	if !found {
		t.Fatalf("conflicts = %v, want withdraw record %q", explain.Conflicts, withdrawRec.RecordID)
	}
	resolution, err := w.ResolveConflict("inst-1")
	if err != nil {
		t.Fatalf("ResolveConflict: %v", err)
	}
	if resolution.Winner != impl.ActionDecision || resolution.EffectiveSeq != 3 {
		t.Fatalf("resolution = %+v, want decision winning at seq 3", resolution)
	}
}

func TestDecisionWithHigherSeqRecordedAsConflict(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	withdrawRec := mustWithdraw(t, w, "inst-1", 3)
	decisionRec := mustDecide(t, w, "inst-1", 8)
	if decisionRec.Applied {
		t.Fatalf("higher seq decision applied = %+v, want conflict", decisionRec)
	}
	if decisionRec.ConflictOf != withdrawRec.RecordID {
		t.Fatalf("conflict of = %q, want withdraw record %q", decisionRec.ConflictOf, withdrawRec.RecordID)
	}
	if decisionRec.Note == "" {
		t.Fatalf("conflict decision has empty note")
	}
}

func TestResubmitCreatesNewInstance(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	mustWithdraw(t, w, "inst-1", 1)
	inst, err := w.Resubmit("inst-1", "inst-2")
	if err != nil {
		t.Fatalf("Resubmit: %v", err)
	}
	if inst.InstanceID != "inst-2" || inst.State != impl.StateApproving || inst.OriginInstanceID != "inst-1" {
		t.Fatalf("resubmitted instance = %+v, want inst-2 approving from inst-1", inst)
	}
	pending, err := w.ListPending("inst-2")
	if err != nil {
		t.Fatalf("ListPending(inst-2): %v", err)
	}
	if len(pending) != 2 || pending[0] != "u1" || pending[1] != "u2" {
		t.Fatalf("pending on new instance = %v, want [u1 u2]", pending)
	}
	oldPending, err := w.ListPending("inst-1")
	if err != nil {
		t.Fatalf("ListPending(inst-1): %v", err)
	}
	if len(oldPending) != 0 {
		t.Fatalf("original pending revived = %v, want empty", oldPending)
	}
}

func TestResubmitRejectsDuplicateID(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	mustWithdraw(t, w, "inst-1", 1)
	if _, err := w.Resubmit("inst-1", "inst-1"); !errors.Is(err, impl.ErrInstanceExists) {
		t.Fatalf("resubmit onto existing id: got %v, want ErrInstanceExists", err)
	}
}

func TestResubmitLimitEnforced(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	mustWithdraw(t, w, "inst-1", 1)
	if _, err := w.Resubmit("inst-1", "inst-2"); err != nil {
		t.Fatalf("first resubmit: %v", err)
	}
	mustWithdraw(t, w, "inst-2", 1)
	if _, err := w.Resubmit("inst-2", "inst-3"); err != nil {
		t.Fatalf("second resubmit: %v", err)
	}
	mustWithdraw(t, w, "inst-3", 1)
	if _, err := w.Resubmit("inst-3", "inst-4"); !errors.Is(err, impl.ErrResubmitLimit) {
		t.Fatalf("third resubmit: got %v, want ErrResubmitLimit", err)
	}
}

func TestLinkHistoryShowsOriginAndSuccessor(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	mustWithdraw(t, w, "inst-1", 1)
	if _, err := w.Resubmit("inst-1", "inst-2"); err != nil {
		t.Fatalf("Resubmit: %v", err)
	}
	originRefs, err := w.LinkHistory("inst-1")
	if err != nil {
		t.Fatalf("LinkHistory(inst-1): %v", err)
	}
	if len(originRefs) != 1 || originRefs[0].Role != impl.RoleOrigin || originRefs[0].CounterpartID != "inst-2" {
		t.Fatalf("origin refs = %+v, want one origin ref pointing at inst-2", originRefs)
	}
	newRefs, err := w.LinkHistory("inst-2")
	if err != nil {
		t.Fatalf("LinkHistory(inst-2): %v", err)
	}
	if len(newRefs) != 1 || newRefs[0].Role != impl.RoleResubmitted || newRefs[0].CounterpartID != "inst-1" {
		t.Fatalf("new refs = %+v, want one resubmitted ref pointing at inst-1", newRefs)
	}
}

func TestSealWithdrawnFreezesInstance(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	mustWithdraw(t, w, "inst-1", 1)
	inst, err := w.SealWithdrawn("inst-1")
	if err != nil {
		t.Fatalf("SealWithdrawn: %v", err)
	}
	if inst.State != impl.StateSealed {
		t.Fatalf("sealed instance state = %q, want sealed", inst.State)
	}
	if _, err := w.Decide("inst-1", "u1", impl.DecisionApprove, 2); !errors.Is(err, impl.ErrInstanceSealed) {
		t.Fatalf("decide after seal: got %v, want ErrInstanceSealed", err)
	}
	if _, err := w.Resubmit("inst-1", "inst-2"); !errors.Is(err, impl.ErrInstanceSealed) {
		t.Fatalf("resubmit after seal: got %v, want ErrInstanceSealed", err)
	}
	if _, err := w.SealWithdrawn("inst-1"); !errors.Is(err, impl.ErrInstanceState) {
		t.Fatalf("second seal: got %v, want ErrInstanceState", err)
	}
}

func TestExplainStateReportsEffectiveAction(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	withdrawRec := mustWithdraw(t, w, "inst-1", 6)
	mustDecide(t, w, "inst-1", 2)
	explain, err := w.ExplainState("inst-1")
	if err != nil {
		t.Fatalf("ExplainState: %v", err)
	}
	if explain.InstanceID != "inst-1" || explain.State != impl.StateCompleted {
		t.Fatalf("explanation = %+v, want inst-1 completed", explain)
	}
	if explain.EffectiveAction != impl.ActionDecision || explain.EffectiveSeq != 2 {
		t.Fatalf("effective action = %s at %d, want decision at 2", explain.EffectiveAction, explain.EffectiveSeq)
	}
	if len(explain.Conflicts) != 1 || explain.Conflicts[0] != withdrawRec.RecordID {
		t.Fatalf("conflicts = %v, want [%s]", explain.Conflicts, withdrawRec.RecordID)
	}
}

func TestGetSequenceCountsRegistrations(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	mustWithdraw(t, w, "inst-1", 1)
	mustDecide(t, w, "inst-1", 2)
	seq, err := w.GetSequence("inst-1")
	if err != nil {
		t.Fatalf("GetSequence: %v", err)
	}
	if seq != 2 {
		t.Fatalf("sequence = %d, want 2 registered actions", seq)
	}
	if _, err := w.GetSequence("inst-404"); !errors.Is(err, impl.ErrUnknownInstance) {
		t.Fatalf("unknown instance: got %v, want ErrUnknownInstance", err)
	}
}

func TestConcurrentWithdrawAndDecisionResolveOnce(t *testing.T) {
	w := mustSequencer(t)
	mustStart(t, w, "inst-1")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = w.Withdraw("inst-1", "alice", 4)
	}()
	go func() {
		defer wg.Done()
		_, _ = w.Decide("inst-1", "u1", impl.DecisionApprove, 2)
	}()
	wg.Wait()
	explain, err := w.ExplainState("inst-1")
	if err != nil {
		t.Fatalf("ExplainState: %v", err)
	}
	if explain.State != impl.StateCompleted {
		t.Fatalf("state after race = %q, want completed", explain.State)
	}
	if explain.EffectiveAction != impl.ActionDecision || explain.EffectiveSeq != 2 {
		t.Fatalf("effective action after race = %s at %d, want decision at 2", explain.EffectiveAction, explain.EffectiveSeq)
	}
	resolution, err := w.ResolveConflict("inst-1")
	if err != nil {
		t.Fatalf("ResolveConflict: %v", err)
	}
	if resolution.Winner != impl.ActionDecision {
		t.Fatalf("race winner = %q, want decision", resolution.Winner)
	}
}
