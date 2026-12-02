package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-onboarding-02"
)

var extraT0 = time.Date(2026, 4, 9, 9, 0, 0, 0, time.UTC)

func mustPlanExtra(t *testing.T, o *impl.OnboardingStagePassport) {
	t.Helper()
	if err := o.PlanStages([]impl.StageSpec{
		{No: 1, Name: "one", Capability: "cap-one"},
		{No: 2, Name: "two", Capability: "cap-two"},
		{No: 3, Name: "three", Capability: "cap-three"},
	}); err != nil {
		t.Fatal(err)
	}
}

func mustConsumeExtra(t *testing.T, o *impl.OnboardingStagePassport, no int) impl.Passport {
	t.Helper()
	if _, err := o.StartStage(no, extraT0); err != nil {
		t.Fatal(err)
	}
	p, err := o.IssuePassport(no, "m", "a", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.ConsumePassport(p.ID, extraT0); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtraInterruptAfterIssueVoidsAndRequiresReissue(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	if _, err := o.StartStage(1, extraT0); err != nil {
		t.Fatal(err)
	}
	old, err := o.IssuePassport(1, "m1", "a1", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Interrupt(extraT0); err != nil {
		t.Fatal(err)
	}
	if o.Passports()[0].Status != impl.PassportVoid {
		t.Fatalf("passport after interrupt = %+v, want void", o.Passports()[0])
	}
	if _, err := o.ConsumePassport(old.ID, extraT0); !errors.Is(err, impl.ErrPassportVoid) {
		t.Fatalf("consume void error = %v", err)
	}
	point, err := o.Resume(extraT0)
	if err != nil {
		t.Fatal(err)
	}
	if point.NextStage != 1 || point.LastConsumed != 0 {
		t.Fatalf("resume = %+v", point)
	}
	view, _ := o.StageState(1)
	if view.State != impl.StagePending || view.PassportID != "" {
		t.Fatalf("stage after resume = %+v", view)
	}
	if _, err := o.IssuePassport(1, "m2", "a2", extraT0); !errors.Is(err, impl.ErrStageNotIssued) {
		t.Fatalf("issue without restarted stage = %v", err)
	}
	if _, err := o.StartStage(1, extraT0); err != nil {
		t.Fatal(err)
	}
	fresh, err := o.IssuePassport(1, "m2", "a2", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ID == old.ID {
		t.Fatalf("new passport reused void id %q", old.ID)
	}
}

func TestExtraRollbackThenReopenSameCapability(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	old := mustConsumeExtra(t, o, 1)
	if _, err := o.Rollback(1, "review", extraT0); err != nil {
		t.Fatal(err)
	}
	if _, err := o.StartStage(1, extraT0); err != nil {
		t.Fatal(err)
	}
	fresh, err := o.IssuePassport(1, "m2", "a2", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.ConsumePassport(fresh.ID, extraT0); err != nil {
		t.Fatal(err)
	}
	if got := len(o.Capabilities()); got != 1 {
		t.Fatalf("capability count = %d, want 1", got)
	}
	if cap := o.Capabilities()[0]; cap.State != impl.CapabilityEnabled || cap.Artifact != "a2" {
		t.Fatalf("capability = %+v", cap)
	}
	if got := len(o.Residues()); got != 1 {
		t.Fatalf("residue count = %d, want 1", got)
	}
	view, _ := o.StageState(1)
	if view.State != impl.StageConsumed || view.PassportID != fresh.ID || view.PassportID == old.ID {
		t.Fatalf("stage view = %+v, want reopened passport %s", view, fresh.ID)
	}
}

func TestExtraPlanChangeVoidsOldIssued(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	if _, err := o.StartStage(1, extraT0); err != nil {
		t.Fatal(err)
	}
	old, err := o.IssuePassport(1, "m1", "a1", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	newPlan := []impl.StageSpec{
		{No: 1, Name: "one-v2", Capability: "cap-one"},
		{No: 2, Name: "two-v2", Capability: "cap-two"},
		{No: 3, Name: "three", Capability: "cap-three"},
	}
	if err := o.PlanStages(newPlan); err != nil {
		t.Fatal(err)
	}
	if got := o.Passports()[0].Status; got != impl.PassportVoid {
		t.Fatalf("old passport status = %q, want void", got)
	}
	if _, err := o.ConsumePassport(old.ID, extraT0); !errors.Is(err, impl.ErrPassportVoid) {
		t.Fatalf("old consume error = %v", err)
	}
	if _, err := o.StartStage(2, extraT0); !errors.Is(err, impl.ErrStageState) {
		t.Fatalf("stage 2 after plan change error = %v", err)
	}
}

func TestExtraPlanChangeAfterPreviousConsumed(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	mustConsumeExtra(t, o, 1)
	if _, err := o.StartStage(2, extraT0); err != nil {
		t.Fatal(err)
	}
	old, err := o.IssuePassport(2, "m1", "a1", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	newPlan := []impl.StageSpec{
		{No: 1, Name: "one", Capability: "cap-one"},
		{No: 2, Name: "two-v2", Capability: "cap-two-v2"},
		{No: 3, Name: "three", Capability: "cap-three"},
	}
	if err := o.PlanStages(newPlan); err != nil {
		t.Fatal(err)
	}
	if _, err := o.ConsumePassport(old.ID, extraT0); !errors.Is(err, impl.ErrPassportVoid) {
		t.Fatalf("old stage 2 passport error = %v", err)
	}
	if _, err := o.StartStage(2, extraT0); err != nil {
		t.Fatal(err)
	}
	fresh, err := o.IssuePassport(2, "m2", "a2", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ID == old.ID {
		t.Fatalf("plan revision reused passport id %q", old.ID)
	}
	if _, err := o.ConsumePassport(fresh.ID, extraT0); err != nil {
		t.Fatal(err)
	}
	view, _ := o.StageState(2)
	if view.State != impl.StageConsumed || view.Name != "two-v2" {
		t.Fatalf("stage 2 view after revision = %+v", view)
	}
	if caps := o.Capabilities(); len(caps) != 2 || caps[1].Name != "cap-two-v2" {
		t.Fatalf("capabilities after revision = %+v", caps)
	}
}

func TestExtraSnapshotRestoreInterruptedAndRejectBadData(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	mustConsumeExtra(t, o, 1)
	if _, err := o.StartStage(2, extraT0); err != nil {
		t.Fatal(err)
	}
	if _, err := o.IssuePassport(2, "m", "a", extraT0); err != nil {
		t.Fatal(err)
	}
	if err := o.Interrupt(extraT0); err != nil {
		t.Fatal(err)
	}
	data, err := o.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := impl.NewOnboardingStagePassport("onb-extra")
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	if err := restored.Restore([]byte("{not-json}")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad restore error = %v", err)
	}
	point, err := restored.Resume(extraT0)
	if err != nil {
		t.Fatal(err)
	}
	if point.LastConsumed != 1 || point.NextStage != 2 {
		t.Fatalf("restored resume = %+v", point)
	}
	view, _ := restored.StageState(2)
	if view.State != impl.StagePending {
		t.Fatalf("restored stage 2 = %+v", view)
	}
}

func TestExtraSnapshotRestoreInterruptedRollbackReentry(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	mustConsumeExtra(t, o, 1)
	if _, err := o.Rollback(1, "review", extraT0); err != nil {
		t.Fatal(err)
	}
	if _, err := o.StartStage(1, extraT0); err != nil {
		t.Fatal(err)
	}
	if err := o.Interrupt(extraT0); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Resume(extraT0); err != nil {
		t.Fatal(err)
	}
	data, err := o.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := impl.NewOnboardingStagePassport("onb-extra")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore pending rollback reentry: %v", err)
	}
	view, _ := restored.StageState(1)
	if view.State != impl.StagePending {
		t.Fatalf("restored stage = %+v", view)
	}
	if caps := restored.Capabilities(); len(caps) != 1 || caps[0].State != impl.CapabilityReadOnly {
		t.Fatalf("restored capabilities = %+v", caps)
	}
}

func TestExtraConcurrentConsumeSingleWinner(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	if _, err := o.StartStage(1, extraT0); err != nil {
		t.Fatal(err)
	}
	p, err := o.IssuePassport(1, "m", "a", extraT0)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes, consumedErrors := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := o.ConsumePassport(p.ID, extraT0)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else if errors.Is(err, impl.ErrPassportConsumed) {
				consumedErrors++
			}
		}()
	}
	wg.Wait()
	if successes != 1 || consumedErrors != 7 {
		t.Fatalf("successes=%d consumedErrors=%d", successes, consumedErrors)
	}
}

func TestExtraMissingPassportAndForgedID(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-extra")
	mustPlanExtra(t, o)
	if _, err := o.ConsumePassport("missing", extraT0); !errors.Is(err, impl.ErrPassportNotFound) {
		t.Fatalf("missing error = %v", err)
	}
	p := mustConsumeExtra(t, o, 1)
	forged := p.ID + "1"
	if _, err := o.ConsumePassport(forged, extraT0); !errors.Is(err, impl.ErrPassportNotFound) {
		t.Fatalf("forged error = %v", err)
	}
}
