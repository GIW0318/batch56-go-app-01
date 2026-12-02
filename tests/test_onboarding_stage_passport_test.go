package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-onboarding-02"
)

var onboardingT0 = time.Date(2026, 4, 8, 9, 0, 0, 0, time.UTC)

func onboardingTestStages() []impl.StageSpec {
	return []impl.StageSpec{
		{No: 1, Name: "材料核验", Capability: "cap-material"},
		{No: 2, Name: "账户开立", Capability: "cap-account"},
		{No: 3, Name: "能力启用", Capability: "cap-enable"},
	}
}

func planOnboardingStages(t *testing.T, o *impl.OnboardingStagePassport) {
	t.Helper()
	if err := o.PlanStages(onboardingTestStages()); err != nil {
		t.Fatalf("PlanStages returned error: %v", err)
	}
}

func startIssueConsume(t *testing.T, o *impl.OnboardingStagePassport, no int) impl.Passport {
	t.Helper()
	if _, err := o.StartStage(no, onboardingT0.Add(time.Duration(no)*time.Hour)); err != nil {
		t.Fatalf("StartStage(%d) returned error: %v", no, err)
	}
	passport, err := o.IssuePassport(no, "material-v1", "artifact-"+itoaStage(no), onboardingT0.Add(time.Duration(no)*time.Hour+10*time.Minute))
	if err != nil {
		t.Fatalf("IssuePassport(%d) returned error: %v", no, err)
	}
	if _, err := o.ConsumePassport(passport.ID, onboardingT0.Add(time.Duration(no)*time.Hour+20*time.Minute)); err != nil {
		t.Fatalf("ConsumePassport(%d) returned error: %v", no, err)
	}
	return passport
}

func itoaStage(no int) string {
	if no == 1 {
		return "1"
	}
	if no == 2 {
		return "2"
	}
	return "3"
}

func TestPlanStagesValidatesSequence(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	if err := o.PlanStages(nil); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("empty plan error = %v, want ErrInvalidPlan", err)
	}
	if err := o.PlanStages([]impl.StageSpec{{No: 0, Name: "zero", Capability: "cap"}}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("stage zero error = %v, want ErrInvalidPlan", err)
	}
	if err := o.PlanStages([]impl.StageSpec{{No: 2, Name: "two", Capability: "cap2"}, {No: 1, Name: "one", Capability: "cap1"}}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("descending plan error = %v, want ErrInvalidPlan", err)
	}
	if err := o.PlanStages([]impl.StageSpec{{No: 1, Name: "one", Capability: "cap"}, {No: 2, Name: "two", Capability: "cap"}}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("duplicate capability error = %v, want ErrInvalidPlan", err)
	}
	if err := o.PlanStages([]impl.StageSpec{{No: 1, Name: "", Capability: "cap"}}); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("empty stage name error = %v, want ErrInvalidPlan", err)
	}
	planOnboardingStages(t, o)
}

func TestPlanStagesStoresFixedOrder(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	stages := o.Stages()
	if len(stages) != 3 {
		t.Fatalf("stage count = %d, want 3", len(stages))
	}
	for i, stage := range stages {
		if stage.No != i+1 {
			t.Fatalf("stage %d number = %d, want %d", i, stage.No, i+1)
		}
	}
	if stages[0].Capability != "cap-material" || stages[2].Capability != "cap-enable" {
		t.Fatalf("stages = %+v, want material first and enable last", stages)
	}
}

func TestStartStageRequiresPreviousConsumed(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	view, err := o.StartStage(1, onboardingT0)
	if err != nil {
		t.Fatalf("StartStage(1) returned error: %v", err)
	}
	if view.State != impl.StageRunning {
		t.Fatalf("stage 1 state = %q, want %q", view.State, impl.StageRunning)
	}
	if _, err := o.StartStage(2, onboardingT0.Add(time.Minute)); !errors.Is(err, impl.ErrStageState) {
		t.Fatalf("skip stage error = %v, want ErrStageState", err)
	}
	if _, err := o.StartStage(3, onboardingT0.Add(time.Minute)); !errors.Is(err, impl.ErrStageState) {
		t.Fatalf("second skip error = %v, want ErrStageState", err)
	}
}

func TestIssuePassportBindsStageMaterialAndArtifact(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	if _, err := o.StartStage(1, onboardingT0); err != nil {
		t.Fatalf("StartStage returned error: %v", err)
	}
	passport, err := o.IssuePassport(1, "material-v7", "artifact-material", onboardingT0.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("IssuePassport returned error: %v", err)
	}
	if passport.ID == "" || passport.StageNo != 1 {
		t.Fatalf("passport = %+v, want non-empty id for stage 1", passport)
	}
	if passport.MaterialVersion != "material-v7" || passport.Artifact != "artifact-material" {
		t.Fatalf("passport payload = %+v, want material-v7 and artifact-material", passport)
	}
	if passport.Status != impl.PassportIssued {
		t.Fatalf("passport status = %q, want %q", passport.Status, impl.PassportIssued)
	}
	view, err := o.StageState(1)
	if err != nil {
		t.Fatalf("StageState returned error: %v", err)
	}
	if view.State != impl.StageIssued || view.PassportID != passport.ID {
		t.Fatalf("stage view = %+v, want issued with passport %s", view, passport.ID)
	}
}

func TestConsumePassportCreatesCapability(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	if _, err := o.StartStage(1, onboardingT0); err != nil {
		t.Fatalf("StartStage returned error: %v", err)
	}
	passport, err := o.IssuePassport(1, "material-v1", "artifact-material", onboardingT0.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("IssuePassport returned error: %v", err)
	}
	capability, err := o.ConsumePassport(passport.ID, onboardingT0.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("ConsumePassport returned error: %v", err)
	}
	if capability.Name != "cap-material" || capability.StageNo != 1 {
		t.Fatalf("capability = %+v, want cap-material for stage 1", capability)
	}
	if capability.State != impl.CapabilityEnabled {
		t.Fatalf("capability state = %q, want %q", capability.State, impl.CapabilityEnabled)
	}
	passports := o.Passports()
	if len(passports) != 1 || passports[0].Status != impl.PassportConsumed {
		t.Fatalf("passports = %+v, want one consumed passport", passports)
	}
	view, err := o.StageState(1)
	if err != nil {
		t.Fatalf("StageState returned error: %v", err)
	}
	if view.State != impl.StageConsumed {
		t.Fatalf("stage state = %q, want %q", view.State, impl.StageConsumed)
	}
}

func TestConsumePassportTwiceRejected(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	passport := startIssueConsume(t, o, 1)
	if _, err := o.ConsumePassport(passport.ID, onboardingT0.Add(time.Hour)); !errors.Is(err, impl.ErrPassportConsumed) {
		t.Fatalf("second consume error = %v, want ErrPassportConsumed", err)
	}
	if got := len(o.Capabilities()); got != 1 {
		t.Fatalf("capability count = %d, want 1", got)
	}
}

func TestFullStageSequenceOpensAllCapabilities(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	for no := 1; no <= 3; no++ {
		startIssueConsume(t, o, no)
	}
	capabilities := o.Capabilities()
	if len(capabilities) != 3 {
		t.Fatalf("capability count = %d, want 3", len(capabilities))
	}
	for no := 1; no <= 3; no++ {
		view, err := o.StageState(no)
		if err != nil {
			t.Fatalf("StageState(%d) returned error: %v", no, err)
		}
		if view.State != impl.StageConsumed {
			t.Fatalf("stage %d state = %q, want consumed", no, view.State)
		}
	}
}

func TestIssuePassportWithoutRunningStageRejected(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	if _, err := o.IssuePassport(1, "material-v1", "artifact-material", onboardingT0); !errors.Is(err, impl.ErrStageNotIssued) {
		t.Fatalf("issue before start error = %v, want ErrStageNotIssued", err)
	}
	if got := len(o.Passports()); got != 0 {
		t.Fatalf("passport count = %d, want 0", got)
	}
}

func TestInterruptThenResumeFromBreakpoint(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	startIssueConsume(t, o, 1)
	if _, err := o.StartStage(2, onboardingT0.Add(2*time.Hour)); err != nil {
		t.Fatalf("StartStage(2) returned error: %v", err)
	}
	if err := o.Interrupt(onboardingT0.Add(2*time.Hour + 5*time.Minute)); err != nil {
		t.Fatalf("Interrupt returned error: %v", err)
	}
	point, err := o.Resume(onboardingT0.Add(3 * time.Hour))
	if err != nil {
		t.Fatalf("Resume returned error: %v", err)
	}
	if point.LastConsumed != 1 || point.NextStage != 2 {
		t.Fatalf("resume point = %+v, want last consumed 1 next stage 2", point)
	}
	first, err := o.StageState(1)
	if err != nil {
		t.Fatalf("StageState(1) returned error: %v", err)
	}
	if first.State != impl.StageConsumed {
		t.Fatalf("stage 1 state after resume = %q, want consumed", first.State)
	}
	second, err := o.StageState(2)
	if err != nil {
		t.Fatalf("StageState(2) returned error: %v", err)
	}
	if second.State != impl.StagePending {
		t.Fatalf("stage 2 state after resume = %q, want pending", second.State)
	}
}

func TestResumeWithoutInterruptRejected(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	if _, err := o.Resume(onboardingT0); !errors.Is(err, impl.ErrNothingToResume) {
		t.Fatalf("resume without interrupt error = %v, want ErrNothingToResume", err)
	}
}

func TestRollbackTurnsCapabilityReadOnly(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	startIssueConsume(t, o, 1)
	startIssueConsume(t, o, 2)
	result, err := o.Rollback(2, "资质复核", onboardingT0.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	if result.State != impl.CapabilityReadOnly {
		t.Fatalf("rollback state = %q, want %q", result.State, impl.CapabilityReadOnly)
	}
	if result.Residue.Capability != "cap-account" || result.Residue.StageNo != 2 {
		t.Fatalf("rollback residue = %+v, want cap-account stage 2", result.Residue)
	}
	residues := o.Residues()
	if len(residues) != 1 {
		t.Fatalf("residue count = %d, want 1", len(residues))
	}
	var material, account string
	for _, capability := range o.Capabilities() {
		switch capability.Name {
		case "cap-material":
			material = capability.State
		case "cap-account":
			account = capability.State
		}
	}
	if material != impl.CapabilityEnabled {
		t.Fatalf("cap-material state = %q, want enabled", material)
	}
	if account != impl.CapabilityReadOnly {
		t.Fatalf("cap-account state = %q, want read_only", account)
	}
	view, err := o.StageState(2)
	if err != nil {
		t.Fatalf("StageState(2) returned error: %v", err)
	}
	if view.State != impl.StageRolledBack {
		t.Fatalf("stage 2 state = %q, want rolled_back", view.State)
	}
}

func TestRollbackUnknownOrUnconsumedStageRejected(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	if _, err := o.Rollback(9, "missing", onboardingT0); !errors.Is(err, impl.ErrInvalidStage) {
		t.Fatalf("unknown rollback error = %v, want ErrInvalidStage", err)
	}
	if _, err := o.Rollback(1, "not consumed", onboardingT0); !errors.Is(err, impl.ErrStageState) {
		t.Fatalf("unconsumed rollback error = %v, want ErrStageState", err)
	}
}

func TestPassportsKeepConsumedStatusAfterRollback(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	startIssueConsume(t, o, 1)
	startIssueConsume(t, o, 2)
	startIssueConsume(t, o, 3)
	if got := len(o.Passports()); got != 3 {
		t.Fatalf("passport count = %d, want 3", got)
	}
	if _, err := o.Rollback(3, "range review", onboardingT0.Add(4*time.Hour)); err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	for _, passport := range o.Passports() {
		if passport.Status != impl.PassportConsumed {
			t.Fatalf("passport %+v status = %q, want consumed", passport, passport.Status)
		}
	}
}

func TestConcurrentStartStageSingleWinner(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	stateErrors := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := o.StartStage(1, onboardingT0)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrStageState):
				stateErrors++
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("concurrent start successes = %d, want 1", successes)
	}
	if stateErrors != workers-1 {
		t.Fatalf("concurrent state errors = %d, want %d", stateErrors, workers-1)
	}
}

func TestSnapshotRestoreKeepsPassportsAndCapabilities(t *testing.T) {
	o := impl.NewOnboardingStagePassport("onb-1")
	planOnboardingStages(t, o)
	startIssueConsume(t, o, 1)
	data, err := o.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewOnboardingStagePassport("onb-1")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	view, err := restored.StageState(1)
	if err != nil {
		t.Fatalf("restored StageState returned error: %v", err)
	}
	if view.State != impl.StageConsumed {
		t.Fatalf("restored stage 1 state = %q, want consumed", view.State)
	}
	if got := len(restored.Passports()); got != 1 {
		t.Fatalf("restored passport count = %d, want 1", got)
	}
	if got := len(restored.Capabilities()); got != 1 {
		t.Fatalf("restored capability count = %d, want 1", got)
	}
}
