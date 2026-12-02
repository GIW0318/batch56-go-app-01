package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-payment-06"
)

func standardSnapshotter(t *testing.T) *impl.SplitRuleSnapshotter {
	t.Helper()
	snapshotter, err := impl.NewSplitRuleSnapshotter(impl.SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatalf("NewSplitRuleSnapshotter failed: %v", err)
	}
	return snapshotter
}

func oldRatios() []impl.PayeeRatio {
	return []impl.PayeeRatio{
		{Payee: "platform", Bps: 6000},
		{Payee: "merchant", Bps: 4000},
	}
}

func newRatios() []impl.PayeeRatio {
	return []impl.PayeeRatio{
		{Payee: "platform", Bps: 5000},
		{Payee: "merchant", Bps: 5000},
	}
}

func mustDefine(t *testing.T, snapshotter *impl.SplitRuleSnapshotter, version string, ratios []impl.PayeeRatio) impl.RuleVersion {
	t.Helper()
	rule, err := snapshotter.DefineRuleVersion(version, ratios)
	if err != nil {
		t.Fatalf("DefineRuleVersion(%q) failed: %v", version, err)
	}
	return rule
}

func mustPublish(t *testing.T, snapshotter *impl.SplitRuleSnapshotter, version string) impl.RuleVersion {
	t.Helper()
	rule, err := snapshotter.PublishRuleVersion(version)
	if err != nil {
		t.Fatalf("PublishRuleVersion(%q) failed: %v", version, err)
	}
	return rule
}

func mustPin(t *testing.T, snapshotter *impl.SplitRuleSnapshotter, paymentID string, amount int64) impl.Pin {
	t.Helper()
	pin, err := snapshotter.PinAtCapture(paymentID, amount)
	if err != nil {
		t.Fatalf("PinAtCapture(%q, %d) failed: %v", paymentID, amount, err)
	}
	return pin
}

func mustPlan(t *testing.T, snapshotter *impl.SplitRuleSnapshotter, paymentID string) impl.SplitPlan {
	t.Helper()
	plan, err := snapshotter.BuildSplitPlan(paymentID)
	if err != nil {
		t.Fatalf("BuildSplitPlan(%q) failed: %v", paymentID, err)
	}
	return plan
}

func lineAmounts(lines []impl.SplitLine) map[string]int64 {
	amounts := make(map[string]int64, len(lines))
	for _, line := range lines {
		amounts[line.Payee] = line.Amount
	}
	return amounts
}

func deltaByPayee(deltas []impl.LineDelta) map[string]int64 {
	result := make(map[string]int64, len(deltas))
	for _, delta := range deltas {
		result[delta.Payee] = delta.Delta
	}
	return result
}

func TestNewSnapshotterRejectsInvalidOptions(t *testing.T) {
	for _, maxPayees := range []int{0, -1, 21} {
		if _, err := impl.NewSplitRuleSnapshotter(impl.SnapshotterOptions{MaxPayees: maxPayees}); !errors.Is(err, impl.ErrInvalidOptions) {
			t.Fatalf("MaxPayees %d error = %v, want ErrInvalidOptions", maxPayees, err)
		}
	}
	if _, err := impl.NewSplitRuleSnapshotter(impl.SnapshotterOptions{MaxPayees: 4}); err != nil {
		t.Fatalf("valid options error = %v, want nil", err)
	}
}

func TestDefineRuleVersionValidatesRatios(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	cases := map[string][]impl.PayeeRatio{
		"empty":     nil,
		"sum short": {{Payee: "platform", Bps: 6000}, {Payee: "merchant", Bps: 3000}},
		"duplicate": {{Payee: "platform", Bps: 6000}, {Payee: "platform", Bps: 4000}},
		"negative":  {{Payee: "platform", Bps: 11000}, {Payee: "merchant", Bps: -1000}},
	}
	for name, ratios := range cases {
		if _, err := snapshotter.DefineRuleVersion("v-"+name, ratios); !errors.Is(err, impl.ErrInvalidRatios) {
			t.Fatalf("%s ratios error = %v, want ErrInvalidRatios", name, err)
		}
	}
	small, err := impl.NewSplitRuleSnapshotter(impl.SnapshotterOptions{MaxPayees: 2})
	if err != nil {
		t.Fatalf("small snapshotter failed: %v", err)
	}
	tooMany := []impl.PayeeRatio{
		{Payee: "a", Bps: 3000},
		{Payee: "b", Bps: 3000},
		{Payee: "c", Bps: 4000},
	}
	if _, err := small.DefineRuleVersion("v1", tooMany); !errors.Is(err, impl.ErrTooManyPayees) {
		t.Fatalf("three payees error = %v, want ErrTooManyPayees", err)
	}
}

func TestDefineAndPublishVersionValidation(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	if _, err := snapshotter.DefineRuleVersion("", oldRatios()); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("empty version error = %v, want ErrInvalidVersion", err)
	}
	defined := mustDefine(t, snapshotter, "v1", oldRatios())
	if defined.State != impl.RuleDraft || len(defined.Ratios) != 2 {
		t.Fatalf("draft rule = %+v, want draft with two payees", defined)
	}
	if _, err := snapshotter.DefineRuleVersion("v1", newRatios()); !errors.Is(err, impl.ErrRuleVersionExists) {
		t.Fatalf("duplicate definition error = %v, want ErrRuleVersionExists", err)
	}
	if _, err := snapshotter.PublishRuleVersion("v-missing"); !errors.Is(err, impl.ErrRuleVersionNotFound) {
		t.Fatalf("publish unknown error = %v, want ErrRuleVersionNotFound", err)
	}
}

func TestPublishRuleVersionStopsPrevious(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustDefine(t, snapshotter, "v2", newRatios())
	mustPublish(t, snapshotter, "v1")
	versions := snapshotter.ListRuleVersions()
	if len(versions) != 2 || versions[0].Version != "v1" || versions[0].State != impl.RulePublished {
		t.Fatalf("versions after first publish = %+v, want v1 published first", versions)
	}
	mustPublish(t, snapshotter, "v2")
	versions = snapshotter.ListRuleVersions()
	if versions[0].Version != "v1" || versions[0].State != impl.RuleStopped {
		t.Fatalf("v1 after second publish = %+v, want stopped", versions[0])
	}
	if versions[1].Version != "v2" || versions[1].State != impl.RulePublished {
		t.Fatalf("v2 after second publish = %+v, want published", versions[1])
	}
	if _, err := snapshotter.PublishRuleVersion("v2"); !errors.Is(err, impl.ErrRuleAlreadyPublished) {
		t.Fatalf("republish error = %v, want ErrRuleAlreadyPublished", err)
	}
}

func TestFreezeRuleStopsNewPayments(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	frozen, err := snapshotter.FreezeRule("v1")
	if err != nil {
		t.Fatalf("FreezeRule failed: %v", err)
	}
	if frozen.State != impl.RuleStopped {
		t.Fatalf("frozen rule = %+v, want stopped", frozen)
	}
	if _, err := snapshotter.PinAtCapture("pay-1", 10000); !errors.Is(err, impl.ErrNoActiveRule) {
		t.Fatalf("pin after freeze error = %v, want ErrNoActiveRule", err)
	}
	if _, err := snapshotter.FreezeRule("v1"); !errors.Is(err, impl.ErrRuleState) {
		t.Fatalf("second freeze error = %v, want ErrRuleState", err)
	}
	if _, err := snapshotter.FreezeRule("v-missing"); !errors.Is(err, impl.ErrRuleVersionNotFound) {
		t.Fatalf("freeze unknown error = %v, want ErrRuleVersionNotFound", err)
	}
}

func TestPinAtCapturePinsVersionAndIsIdempotent(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	pin := mustPin(t, snapshotter, "pay-1", 10000)
	if pin.RuleVersion != "v1" || pin.Amount != 10000 || len(pin.Ratios) != 2 {
		t.Fatalf("pin = %+v, want v1 amount 10000 with two ratios", pin)
	}
	mustDefine(t, snapshotter, "v2", newRatios())
	mustPublish(t, snapshotter, "v2")
	again := mustPin(t, snapshotter, "pay-1", 20000)
	if again.RuleVersion != "v1" || again.Amount != 10000 {
		t.Fatalf("repeat pin = %+v, want original v1 amount 10000", again)
	}
	stored, ok := snapshotter.PinOf("pay-1")
	if !ok || stored.RuleVersion != "v1" || stored.Amount != 10000 {
		t.Fatalf("PinOf = %+v, %v, want original v1 pin", stored, ok)
	}
}

func TestPinAtCaptureValidation(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	if _, err := snapshotter.PinAtCapture("pay-1", 10000); !errors.Is(err, impl.ErrNoActiveRule) {
		t.Fatalf("pin without rule error = %v, want ErrNoActiveRule", err)
	}
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	if _, err := snapshotter.PinAtCapture("", 10000); !errors.Is(err, impl.ErrInvalidPayment) {
		t.Fatalf("empty payment error = %v, want ErrInvalidPayment", err)
	}
	if _, err := snapshotter.PinAtCapture("pay-1", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount error = %v, want ErrInvalidAmount", err)
	}
	if _, err := snapshotter.PinAtCapture("pay-1", -5); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative amount error = %v, want ErrInvalidAmount", err)
	}
}

func TestBuildSplitPlanSumsToAmount(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	mustPin(t, snapshotter, "pay-1", 10001)
	plan := mustPlan(t, snapshotter, "pay-1")
	if plan.RuleVersion != "v1" || plan.Amount != 10001 || len(plan.Lines) != 2 {
		t.Fatalf("plan = %+v, want v1 amount 10001 with two lines", plan)
	}
	amounts := lineAmounts(plan.Lines)
	if amounts["platform"] != 6001 || amounts["merchant"] != 4000 {
		t.Fatalf("line amounts = %v, want platform 6001 merchant 4000", amounts)
	}
	var sum int64
	for _, line := range plan.Lines {
		sum += line.Amount
	}
	if sum != plan.Amount {
		t.Fatalf("line sum = %d, want plan amount %d", sum, plan.Amount)
	}
	explanation, err := snapshotter.ExplainPlan("pay-1")
	if err != nil {
		t.Fatalf("ExplainPlan failed: %v", err)
	}
	if explanation.RuleVersion != "v1" || explanation.Amount != 10001 || len(explanation.Lines) != 2 {
		t.Fatalf("explanation = %+v, want v1 amount 10001 with two lines", explanation)
	}
}

func TestBuildSplitPlanIsUnique(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	mustPin(t, snapshotter, "pay-1", 10000)
	first := mustPlan(t, snapshotter, "pay-1")
	second := mustPlan(t, snapshotter, "pay-1")
	if first.PlanID != second.PlanID {
		t.Fatalf("plan id changed between builds: %q != %q", first.PlanID, second.PlanID)
	}
	if len(first.Lines) != len(second.Lines) || len(first.Lines) != 2 {
		t.Fatalf("line counts first=%d second=%d, want 2 and 2", len(first.Lines), len(second.Lines))
	}
}

func TestBuildSplitPlanRequiresPin(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	if _, err := snapshotter.BuildSplitPlan("pay-x"); !errors.Is(err, impl.ErrPaymentNotPinned) {
		t.Fatalf("build without pin error = %v, want ErrPaymentNotPinned", err)
	}
	if _, err := snapshotter.SettlePlan("pay-x"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("settle without plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestNewRuleVersionDoesNotRewritePinnedPlan(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	mustPin(t, snapshotter, "pay-1", 10000)
	plan := mustPlan(t, snapshotter, "pay-1")
	before := lineAmounts(plan.Lines)
	mustDefine(t, snapshotter, "v2", newRatios())
	mustPublish(t, snapshotter, "v2")
	after, err := snapshotter.BuildSplitPlan("pay-1")
	if err != nil {
		t.Fatalf("BuildSplitPlan after publish failed: %v", err)
	}
	if after.PlanID != plan.PlanID || after.RuleVersion != "v1" {
		t.Fatalf("plan after new version = %+v, want unchanged %q on v1", after, plan.PlanID)
	}
	afterAmounts := lineAmounts(after.Lines)
	if afterAmounts["platform"] != before["platform"] || afterAmounts["merchant"] != before["merchant"] {
		t.Fatalf("line amounts changed: before %v after %v", before, afterAmounts)
	}
	settled, err := snapshotter.SettlePlan("pay-1")
	if err != nil {
		t.Fatalf("SettlePlan failed: %v", err)
	}
	if !settled.Settled || lineAmounts(settled.Lines)["platform"] != before["platform"] {
		t.Fatalf("settled plan = %+v, want original lines", settled)
	}
}

func TestRequestAdjustmentValidation(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	if _, err := snapshotter.RequestAdjustment("pay-x", "v1"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("adjustment without plan error = %v, want ErrPlanNotFound", err)
	}
	mustPin(t, snapshotter, "pay-1", 10000)
	mustPlan(t, snapshotter, "pay-1")
	if _, err := snapshotter.RequestAdjustment("pay-1", "v1"); !errors.Is(err, impl.ErrNoAdjustmentNeeded) {
		t.Fatalf("same version adjustment error = %v, want ErrNoAdjustmentNeeded", err)
	}
	if _, err := snapshotter.RequestAdjustment("pay-1", "v-missing"); !errors.Is(err, impl.ErrRuleVersionNotFound) {
		t.Fatalf("unknown version adjustment error = %v, want ErrRuleVersionNotFound", err)
	}
	mustDefine(t, snapshotter, "v2", newRatios())
	if _, err := snapshotter.RequestAdjustment("pay-1", "v2"); !errors.Is(err, impl.ErrRuleNotPublished) {
		t.Fatalf("draft version adjustment error = %v, want ErrRuleNotPublished", err)
	}
	mustPublish(t, snapshotter, "v2")
	adjustment, err := snapshotter.RequestAdjustment("pay-1", "v2")
	if err != nil {
		t.Fatalf("RequestAdjustment failed: %v", err)
	}
	if adjustment.Status != impl.AdjustmentPending || adjustment.OldVersion != "v1" || adjustment.NewVersion != "v2" {
		t.Fatalf("adjustment = %+v, want pending v1 -> v2", adjustment)
	}
	if _, err := snapshotter.RequestAdjustment("pay-1", "v2"); !errors.Is(err, impl.ErrAdjustmentPending) {
		t.Fatalf("second pending adjustment error = %v, want ErrAdjustmentPending", err)
	}
}

func TestCompareVersionsShowsLineDeltas(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	mustPin(t, snapshotter, "pay-1", 10000)
	plan := mustPlan(t, snapshotter, "pay-1")
	mustDefine(t, snapshotter, "v2", newRatios())
	mustPublish(t, snapshotter, "v2")
	deltas, err := snapshotter.CompareVersions(plan.PlanID, "v2")
	if err != nil {
		t.Fatalf("CompareVersions failed: %v", err)
	}
	if len(deltas) != 2 {
		t.Fatalf("delta count = %d, want 2", len(deltas))
	}
	byPayee := deltaByPayee(deltas)
	if byPayee["platform"] != -1000 || byPayee["merchant"] != 1000 {
		t.Fatalf("deltas = %v, want platform -1000 merchant 1000", byPayee)
	}
	var sum int64
	for _, delta := range deltas {
		if delta.Delta != delta.NewAmount-delta.OldAmount {
			t.Fatalf("line %+v has inconsistent delta", delta)
		}
		sum += delta.Delta
	}
	if sum != 0 {
		t.Fatalf("delta sum = %d, want 0", sum)
	}
	if _, err := snapshotter.CompareVersions("plan-missing", "v2"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestApplyDeltaKeepsOriginalSettledLines(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	mustPin(t, snapshotter, "pay-1", 10000)
	plan := mustPlan(t, snapshotter, "pay-1")
	if _, err := snapshotter.SettlePlan("pay-1"); err != nil {
		t.Fatalf("SettlePlan failed: %v", err)
	}
	mustDefine(t, snapshotter, "v2", newRatios())
	mustPublish(t, snapshotter, "v2")
	adjustment, err := snapshotter.RequestAdjustment("pay-1", "v2")
	if err != nil {
		t.Fatalf("RequestAdjustment failed: %v", err)
	}
	applied, err := snapshotter.ApplyDelta(adjustment.ID)
	if err != nil {
		t.Fatalf("ApplyDelta failed: %v", err)
	}
	if applied.Status != impl.AdjustmentApplied || len(applied.Deltas) != 2 {
		t.Fatalf("applied adjustment = %+v, want applied with two deltas", applied)
	}
	if deltaByPayee(applied.Deltas)["platform"] != -1000 {
		t.Fatalf("applied deltas = %+v, want platform -1000", applied.Deltas)
	}
	after, err := snapshotter.BuildSplitPlan("pay-1")
	if err != nil {
		t.Fatalf("BuildSplitPlan after apply failed: %v", err)
	}
	beforeAmounts := lineAmounts(plan.Lines)
	afterAmounts := lineAmounts(after.Lines)
	if afterAmounts["platform"] != beforeAmounts["platform"] || afterAmounts["merchant"] != beforeAmounts["merchant"] {
		t.Fatalf("original plan lines rewritten: before %v after %v", beforeAmounts, afterAmounts)
	}
	if !after.Settled || after.RuleVersion != "v1" {
		t.Fatalf("plan after adjustment = %+v, want settled on v1", after)
	}
	if _, err := snapshotter.ApplyDelta(adjustment.ID); !errors.Is(err, impl.ErrAdjustmentState) {
		t.Fatalf("double apply error = %v, want ErrAdjustmentState", err)
	}
	if _, err := snapshotter.RejectAdjustment(adjustment.ID); !errors.Is(err, impl.ErrAdjustmentState) {
		t.Fatalf("reject applied adjustment error = %v, want ErrAdjustmentState", err)
	}
	if _, err := snapshotter.ApplyDelta("adj-missing"); !errors.Is(err, impl.ErrAdjustmentNotFound) {
		t.Fatalf("unknown adjustment error = %v, want ErrAdjustmentNotFound", err)
	}
}

func TestConcurrentBuildSplitPlanReturnsOnePlan(t *testing.T) {
	snapshotter := standardSnapshotter(t)
	mustDefine(t, snapshotter, "v1", oldRatios())
	mustPublish(t, snapshotter, "v1")
	mustPin(t, snapshotter, "pay-1", 10000)
	const workers = 8
	var wg sync.WaitGroup
	planIDs := make(chan string, workers)
	errorsSeen := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			plan, err := snapshotter.BuildSplitPlan("pay-1")
			if err != nil {
				errorsSeen <- err
				return
			}
			planIDs <- plan.PlanID
		}()
	}
	wg.Wait()
	close(planIDs)
	close(errorsSeen)
	for err := range errorsSeen {
		t.Fatalf("concurrent build failed: %v", err)
	}
	seen := map[string]bool{}
	for planID := range planIDs {
		seen[planID] = true
	}
	if len(seen) != 1 {
		t.Fatalf("distinct plan ids = %v, want exactly one", seen)
	}
	plan, err := snapshotter.ExplainPlan("pay-1")
	if err != nil {
		t.Fatalf("ExplainPlan failed: %v", err)
	}
	if len(plan.Lines) != 2 {
		t.Fatalf("final plan line count = %d, want 2", len(plan.Lines))
	}
}
