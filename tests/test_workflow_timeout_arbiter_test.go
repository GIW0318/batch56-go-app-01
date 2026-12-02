package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-workflow-03"
)

var workflowMonday = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

func mustSetPolicy(t *testing.T, a *impl.WorkflowTimeoutArbiter, version, minutes int, action string, amountLimit int64) {
	t.Helper()
	if err := a.SetPolicy(impl.Policy{Version: version, TimeoutMinutes: minutes, Action: action, AmountLimit: amountLimit}); err != nil {
		t.Fatalf("SetPolicy(v%d) failed: %v", version, err)
	}
}

func mustCreateWorkflowInstance(t *testing.T, a *impl.WorkflowTimeoutArbiter, id string, amount int64, blockers []string, at time.Time) impl.Instance {
	t.Helper()
	inst, err := a.CreateInstance(id, amount, blockers, at)
	if err != nil {
		t.Fatalf("CreateInstance(%q) failed: %v", id, err)
	}
	return inst
}

func mustTick(t *testing.T, a *impl.WorkflowTimeoutArbiter, id string, at time.Time) impl.Instance {
	t.Helper()
	inst, err := a.Tick(id, at)
	if err != nil {
		t.Fatalf("Tick(%q, %s) failed: %v", id, at.Format(time.RFC3339), err)
	}
	return inst
}

func mustAutoPass(t *testing.T, a *impl.WorkflowTimeoutArbiter, id string, at time.Time) impl.Resolution {
	t.Helper()
	res, err := a.AutoPass(id, at)
	if err != nil {
		t.Fatalf("AutoPass(%q) failed: %v", id, err)
	}
	return res
}

func TestSetPolicyStoresVersion(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 240, impl.ActionAutoPass, 0)
	inst := mustCreateWorkflowInstance(t, a, "i1", 100, nil, workflowMonday)
	if inst.PolicyVersion != 1 {
		t.Fatalf("instance policy version = %d, want 1", inst.PolicyVersion)
	}
	if inst.State != impl.StatePending || inst.ElapsedMinutes != 0 || inst.TimeoutDue {
		t.Fatalf("fresh instance = %+v, want pending with no elapsed time", inst)
	}
}

func TestSetPolicyRejectsNonAdvancingVersion(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 2, 240, impl.ActionAutoPass, 0)
	if err := a.SetPolicy(impl.Policy{Version: 2, TimeoutMinutes: 60, Action: impl.ActionAutoReject}); !errors.Is(err, impl.ErrPolicyVersion) {
		t.Fatalf("same version error = %v, want %v", err, impl.ErrPolicyVersion)
	}
	if err := a.SetPolicy(impl.Policy{Version: 1, TimeoutMinutes: 60, Action: impl.ActionAutoReject}); !errors.Is(err, impl.ErrPolicyVersion) {
		t.Fatalf("lower version error = %v, want %v", err, impl.ErrPolicyVersion)
	}
}

func TestTickCountsBusinessMinutes(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 10000, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 100, nil, workflowMonday)

	noon := mustTick(t, a, "i1", workflowMonday.Add(3*time.Hour))
	if noon.ElapsedMinutes != 180 {
		t.Fatalf("elapsed at Monday noon = %d, want 180", noon.ElapsedMinutes)
	}
	tuesday := mustTick(t, a, "i1", workflowMonday.AddDate(0, 0, 1))
	if tuesday.ElapsedMinutes != 1440 {
		t.Fatalf("elapsed by Tuesday 09:00 = %d, want 1440", tuesday.ElapsedMinutes)
	}
}

func TestTickSkipsWeekend(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 10000, impl.ActionAutoPass, 0)
	friday := time.Date(2026, 1, 9, 9, 0, 0, 0, time.UTC)
	mustCreateWorkflowInstance(t, a, "i1", 100, nil, friday)

	monday := mustTick(t, a, "i1", time.Date(2026, 1, 12, 9, 0, 0, 0, time.UTC))
	if monday.ElapsedMinutes != 1440 {
		t.Fatalf("elapsed across the weekend = %d, want 1440 (Friday 900 plus Monday 540)", monday.ElapsedMinutes)
	}
}

func TestTickSkipsHoliday(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 10000, impl.ActionAutoPass, 0)
	a.AddHoliday(time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC))
	mustCreateWorkflowInstance(t, a, "i1", 100, nil, workflowMonday)

	wednesday := mustTick(t, a, "i1", time.Date(2026, 1, 7, 9, 0, 0, 0, time.UTC))
	if wednesday.ElapsedMinutes != 1440 {
		t.Fatalf("elapsed with a holiday on Tuesday = %d, want 1440", wednesday.ElapsedMinutes)
	}
}

func TestTimeoutDueAfterLimit(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 100, nil, workflowMonday)

	atLimit := mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))
	if !atLimit.TimeoutDue || atLimit.ElapsedMinutes != 120 {
		t.Fatalf("instance at the limit = %+v, want due after 120 minutes", atLimit)
	}
	later := mustTick(t, a, "i1", workflowMonday.Add(3*time.Hour))
	if !later.TimeoutDue || later.ElapsedMinutes != 180 {
		t.Fatalf("instance past the limit = %+v, want still due with 180 minutes", later)
	}
}

func TestAutoPassBlockedByCompliance(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, []string{impl.BlockerCompliance}, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))

	res := mustAutoPass(t, a, "i1", workflowMonday.Add(2*time.Hour))
	if res.FinalState != impl.StateEscalated || res.Source != impl.SourceTimeout {
		t.Fatalf("resolution = %+v, want escalation from the timeout", res)
	}
	if len(res.BlockedBy) != 1 || res.BlockedBy[0] != impl.BlockerCompliance {
		t.Fatalf("blocked by = %v, want the compliance blocker", res.BlockedBy)
	}
}

func TestAutoPassAppliesWhenClear(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, nil, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))

	res := mustAutoPass(t, a, "i1", workflowMonday.Add(2*time.Hour))
	if res.FinalState != impl.StateApproved || res.Source != impl.SourceTimeout || res.Late {
		t.Fatalf("resolution = %+v, want an on-time timeout approval", res)
	}
	inst, err := a.GetInstance("i1")
	if err != nil {
		t.Fatalf("GetInstance failed: %v", err)
	}
	if inst.State != impl.StateApproved {
		t.Fatalf("instance state = %q, want approved", inst.State)
	}
}

func TestAutoRejectPolicyAndActionMismatch(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoReject, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, nil, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))

	res, err := a.AutoReject("i1", workflowMonday.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("AutoReject failed: %v", err)
	}
	if res.FinalState != impl.StateRejected || res.Source != impl.SourceTimeout {
		t.Fatalf("rejection = %+v, want a timeout rejection", res)
	}

	mustCreateWorkflowInstance(t, a, "i2", 500, nil, workflowMonday)
	mustTick(t, a, "i2", workflowMonday.Add(2*time.Hour))
	if _, err := a.AutoPass("i2", workflowMonday.Add(2*time.Hour)); !errors.Is(err, impl.ErrActionNotAllowed) {
		t.Fatalf("AutoPass on auto_reject policy error = %v, want %v", err, impl.ErrActionNotAllowed)
	}
}

func TestAmountThresholdBlocksAutoPass(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 1000)
	mustCreateWorkflowInstance(t, a, "i1", 5000, nil, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))

	blockers, err := a.CheckBlockers("i1")
	if err != nil {
		t.Fatalf("CheckBlockers failed: %v", err)
	}
	if len(blockers) != 1 || blockers[0] != impl.BlockerAmount {
		t.Fatalf("blockers = %v, want the amount threshold", blockers)
	}
	res := mustAutoPass(t, a, "i1", workflowMonday.Add(2*time.Hour))
	if res.FinalState != impl.StateEscalated {
		t.Fatalf("resolution state = %q, want escalated above the amount limit", res.FinalState)
	}
}

func TestNotDueRejected(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, nil, workflowMonday)

	if _, err := a.AutoPass("i1", workflowMonday); !errors.Is(err, impl.ErrNotDue) {
		t.Fatalf("AutoPass before the limit error = %v, want %v", err, impl.ErrNotDue)
	}
	if _, err := a.Escalate("i1", workflowMonday); !errors.Is(err, impl.ErrNotDue) {
		t.Fatalf("Escalate before the limit error = %v, want %v", err, impl.ErrNotDue)
	}
}

func TestHumanWinsBeforeTimeout(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, nil, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(time.Hour))

	res, err := a.ResolveRace("i1", "approve", workflowMonday.Add(time.Hour))
	if err != nil {
		t.Fatalf("ResolveRace failed: %v", err)
	}
	if res.FinalState != impl.StateApproved || res.Source != impl.SourceHuman || res.Late {
		t.Fatalf("resolution = %+v, want an on-time human approval", res)
	}
	mustTick(t, a, "i1", workflowMonday.Add(3*time.Hour))
	if _, err := a.AutoPass("i1", workflowMonday.Add(3*time.Hour)); !errors.Is(err, impl.ErrAlreadyResolved) {
		t.Fatalf("AutoPass after human decision error = %v, want %v", err, impl.ErrAlreadyResolved)
	}
}

func TestLateHumanDecisionKeepsState(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, nil, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))
	mustAutoPass(t, a, "i1", workflowMonday.Add(2*time.Hour))

	res, err := a.ResolveRace("i1", "reject", workflowMonday.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("late ResolveRace failed: %v", err)
	}
	if !res.Late {
		t.Fatalf("late resolution = %+v, want Late true", res)
	}
	if res.FinalState != impl.StateApproved {
		t.Fatalf("late resolution final state = %q, want the timeout approval kept", res.FinalState)
	}
	inst, err := a.GetInstance("i1")
	if err != nil {
		t.Fatalf("GetInstance failed: %v", err)
	}
	if inst.State != impl.StateApproved {
		t.Fatalf("instance state after the late decision = %q, want approved", inst.State)
	}
}

func TestExplainOutcomeNamesSourceAndVersion(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, nil, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))
	mustAutoPass(t, a, "i1", workflowMonday.Add(2*time.Hour))

	outcome, err := a.ExplainOutcome("i1")
	if err != nil {
		t.Fatalf("ExplainOutcome failed: %v", err)
	}
	if outcome.State != impl.StateApproved || outcome.Source != impl.SourceTimeout || outcome.PolicyVersion != 1 || !outcome.TimeoutDue {
		t.Fatalf("outcome = %+v, want approved by timeout under policy 1", outcome)
	}
}

func TestConcurrentResolveWritesOneTerminal(t *testing.T) {
	a := impl.NewWorkflowTimeoutArbiter()
	mustSetPolicy(t, a, 1, 120, impl.ActionAutoPass, 0)
	mustCreateWorkflowInstance(t, a, "i1", 500, nil, workflowMonday)
	mustTick(t, a, "i1", workflowMonday.Add(2*time.Hour))

	var mu sync.Mutex
	winners := 0
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			var res impl.Resolution
			var err error
			if n%2 == 0 {
				res, err = a.AutoPass("i1", workflowMonday.Add(3*time.Hour))
			} else {
				res, err = a.ResolveRace("i1", "reject", workflowMonday.Add(3*time.Hour))
			}
			if err != nil {
				if !errors.Is(err, impl.ErrAlreadyResolved) {
					t.Errorf("unexpected concurrent arbitration error: %v", err)
				}
				return
			}
			if res.Late {
				return
			}
			mu.Lock()
			winners++
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("on-time terminal writers = %d, want exactly 1", winners)
	}
	inst, err := a.GetInstance("i1")
	if err != nil {
		t.Fatalf("GetInstance failed: %v", err)
	}
	if inst.State != impl.StateApproved && inst.State != impl.StateRejected {
		t.Fatalf("final state = %q, want one terminal state", inst.State)
	}
}
