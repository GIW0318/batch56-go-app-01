package task

import (
	"fmt"
	"sync"
	"testing"
)

func reviewRatiosV1() []PayeeRatio {
	return []PayeeRatio{
		{Payee: "platform", Bps: 6000},
		{Payee: "merchant", Bps: 4000},
	}
}

func reviewRatiosV2() []PayeeRatio {
	return []PayeeRatio{
		{Payee: "platform", Bps: 5000},
		{Payee: "merchant", Bps: 5000},
	}
}

func reviewAmounts(lines []SplitLine) map[string]int64 {
	out := make(map[string]int64, len(lines))
	for _, line := range lines {
		out[line.Payee] = line.Amount
	}
	return out
}

// TestReviewSettledPaymentReconciliation walks the review scenario from the
// briefing: a settled payment pinned to v1 is compared against published v2,
// and the adjustment carries only per-line deltas while the original settled
// plan stays untouched.
func TestReviewSettledPaymentReconciliation(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}

	v1, err := s.DefineRuleVersion("rule-v1-6000-4000", reviewRatiosV1())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishRuleVersion(v1.Version); err != nil {
		t.Fatal(err)
	}

	const paymentID = "PAY-SETTLED-001"
	const amount int64 = 100000
	pin, err := s.PinAtCapture(paymentID, amount)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := s.BuildSplitPlan(paymentID)
	if err != nil {
		t.Fatal(err)
	}
	settled, err := s.SettlePlan(paymentID)
	if err != nil {
		t.Fatal(err)
	}

	v2, err := s.DefineRuleVersion("rule-v2-5000-5000", reviewRatiosV2())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishRuleVersion(v2.Version); err != nil {
		t.Fatal(err)
	}

	deltas, err := s.CompareVersions(plan.PlanID, v2.Version)
	if err != nil {
		t.Fatal(err)
	}
	adjustment, err := s.RequestAdjustment(paymentID, v2.Version)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := s.ApplyDelta(adjustment.ID)
	if err != nil {
		t.Fatal(err)
	}

	afterPlan, err := s.ExplainPlan(paymentID)
	if err != nil {
		t.Fatal(err)
	}

	old := reviewAmounts(settled.Lines)
	new := reviewAmounts(afterPlan.Lines)

	var deltaSum, newTotal, oldTotal int64
	page := "\n================ 版本钉住与调整对照（一页纸） ================\n"
	page += fmt.Sprintf("支付号: %s  金额: %d  钉住版本: %s  计划号: %s  结算: %v\n",
		paymentID, amount, pin.RuleVersion, plan.PlanID, settled.Settled)
	page += fmt.Sprintf("发布时点: %s@T1 published -> 结算@T3 -> %s@T4 published (v1 stopped)\n",
		v1.Version, v2.Version)
	page += "----------------------------------------------------------------\n"
	page += fmt.Sprintf("%-10s %12s %12s %12s %s\n", "收款方", "原计划旧额", "v2新额", "逐行差额", "已结算行处理")
	deltaByPayee := make(map[string]LineDelta, len(deltas))
	for _, delta := range deltas {
		deltaByPayee[delta.Payee] = delta
		deltaSum += delta.Delta
		oldTotal += delta.OldAmount
		newTotal += delta.NewAmount
		handling := "登记追偿(-)"
		if delta.Delta > 0 {
			handling = "登记补付(+)"
		} else if delta.Delta == 0 {
			handling = "无差额"
		}
		page += fmt.Sprintf("%-10s %12d %12d %+12d %s\n",
			delta.Payee, delta.OldAmount, delta.NewAmount, delta.Delta, handling)
	}
	page += "----------------------------------------------------------------\n"
	page += fmt.Sprintf("%-10s %12d %12d %+12d\n", "合计", oldTotal, newTotal, deltaSum)
	page += fmt.Sprintf("调整单: %s  %s -> %s  状态: %s\n",
		applied.ID, applied.OldVersion, applied.NewVersion, applied.Status)
	page += fmt.Sprintf("调整后原计划行(未改写): platform=%d merchant=%d  计划版本仍为 %s, settled=%v\n",
		new["platform"], new["merchant"], afterPlan.RuleVersion, afterPlan.Settled)
	page += "================================================================\n"
	t.Log(page)

	if len(deltas) != 2 {
		t.Fatalf("delta rows = %d, want 2", len(deltas))
	}
	for _, delta := range deltas {
		if delta.Delta != delta.NewAmount-delta.OldAmount {
			t.Fatalf("delta mismatch on %s", delta.Payee)
		}
	}
	if deltaSum != newTotal-oldTotal || deltaSum != 0 {
		t.Fatalf("delta sum=%d new-old=%d, want 0", deltaSum, newTotal-oldTotal)
	}
	if deltaByPayee["platform"].Delta != -10000 || deltaByPayee["merchant"].Delta != 10000 {
		t.Fatalf("unexpected deltas: %+v", deltaByPayee)
	}
	if old["platform"] != 60000 || old["merchant"] != 40000 {
		t.Fatalf("original settled lines changed: %v", old)
	}
	if new["platform"] != 60000 || new["merchant"] != 40000 {
		t.Fatalf("original plan lines rewritten after apply: %v", new)
	}
	if afterPlan.RuleVersion != v1.Version || !afterPlan.Settled {
		t.Fatalf("plan after adjustment = %s settled=%v, want %s settled", afterPlan.RuleVersion, afterPlan.Settled, v1.Version)
	}
	list := s.ListAdjustments(paymentID)
	if len(list) != 1 || list[0].Status != AdjustmentApplied {
		t.Fatalf("ListAdjustments = %+v, want one applied", list)
	}
}

// TestReviewCallbackRetryReturnsOnePlan reproduces the callback-retry incident:
// repeated builds (including concurrent ones) must yield the same plan and the
// same two payee lines instead of doubling them.
func TestReviewCallbackRetryReturnsOnePlan(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}
	mustDefineReview(t, s, "v1", reviewRatiosV1())
	mustPublishReview(t, s, "v1")
	const paymentID = "PAY-RETRY-002"
	mustPinReview(t, s, paymentID, 10000)

	first := mustPlanReview(t, s, paymentID)
	second := mustPlanReview(t, s, paymentID)
	if first.PlanID != second.PlanID || len(first.Lines) != 2 {
		t.Fatalf("retry produced plan=%+v then %+v", first, second)
	}
	amounts := reviewAmounts(first.Lines)
	if amounts["platform"] != 6000 || amounts["merchant"] != 4000 {
		t.Fatalf("retry lines = %v", amounts)
	}

	const workers = 16
	var wg sync.WaitGroup
	ids := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			plan, buildErr := s.BuildSplitPlan(paymentID)
			if buildErr != nil {
				t.Errorf("concurrent retry build: %v", buildErr)
				return
			}
			ids <- plan.PlanID
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]int{}
	for id := range ids {
		seen[id]++
	}
	if len(seen) != 1 {
		t.Fatalf("retry storm produced distinct plans: %v", seen)
	}
	explained, err := s.ExplainPlan(paymentID)
	if err != nil || len(explained.Lines) != 2 {
		t.Fatalf("final explanation err=%v lines=%d", err, len(explained.Lines))
	}
}

// TestReviewRollbackAndFreezeOnlyAffectNewPayments covers republishing a
// stopped version as rollback and freezing the active version.
func TestReviewRollbackAndFreezeOnlyAffectNewPayments(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}
	mustDefineReview(t, s, "v1", reviewRatiosV1())
	mustDefineReview(t, s, "v2", reviewRatiosV2())
	mustPublishReview(t, s, "v1")

	oldPin := mustPinReview(t, s, "PAY-OLD", 10000)
	if oldPin.RuleVersion != "v1" {
		t.Fatalf("old pin = %s, want v1", oldPin.RuleVersion)
	}
	mustPlanReview(t, s, "PAY-OLD")

	mustPublishReview(t, s, "v2")
	newPin := mustPinReview(t, s, "PAY-NEW-V2", 10000)
	if newPin.RuleVersion != "v2" {
		t.Fatalf("pin after v2 publish = %s, want v2", newPin.RuleVersion)
	}

	rollback, err := s.PublishRuleVersion("v1")
	if err != nil || rollback.State != RulePublished {
		t.Fatalf("rollback publish v1 = %+v, %v", rollback, err)
	}
	rollbackPin := mustPinReview(t, s, "PAY-ROLLBACK", 10000)
	if rollbackPin.RuleVersion != "v1" || reviewAmounts(rollbackPin.RatiosToLines())["platform"] != 6000 {
		t.Fatalf("rollback pin = %+v, want v1 60/40", rollbackPin)
	}

	storedOld, ok := s.PinOf("PAY-OLD")
	if !ok || storedOld.RuleVersion != "v1" || storedOld.Amount != 10000 {
		t.Fatalf("old pin rewritten by rollback: %+v ok=%v", storedOld, ok)
	}
	storedNew, ok := s.PinOf("PAY-NEW-V2")
	if !ok || storedNew.RuleVersion != "v2" {
		t.Fatalf("v2 pin rewritten by rollback: %+v ok=%v", storedNew, ok)
	}

	if _, err := s.FreezeRule("v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PinAtCapture("PAY-AFTER-FREEZE", 10000); err != ErrNoActiveRule {
		t.Fatalf("pin after freeze error = %v, want ErrNoActiveRule", err)
	}
	if explained, err := s.ExplainPlan("PAY-OLD"); err != nil || explained.RuleVersion != "v1" {
		t.Fatalf("existing plan affected by freeze: %+v err=%v", explained, err)
	}
}

// TestReviewRejectFlowThenNewAdjustment verifies rejected adjustments release
// the pending slot and that state transitions are guarded.
func TestReviewRejectFlowThenNewAdjustment(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}
	mustDefineReview(t, s, "v1", reviewRatiosV1())
	mustDefineReview(t, s, "v2", reviewRatiosV2())
	mustPublishReview(t, s, "v1")
	mustPinReview(t, s, "PAY-REJ", 10000)
	mustPlanReview(t, s, "PAY-REJ")
	mustPublishReview(t, s, "v2")

	first, err := s.RequestAdjustment("PAY-REJ", "v2")
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := s.RejectAdjustment(first.ID)
	if err != nil || rejected.Status != AdjustmentRejected {
		t.Fatalf("reject = %+v err=%v", rejected, err)
	}
	if _, err := s.ApplyDelta(first.ID); err != ErrAdjustmentState {
		t.Fatalf("apply rejected error = %v, want ErrAdjustmentState", err)
	}
	if _, err := s.RejectAdjustment(first.ID); err != ErrAdjustmentState {
		t.Fatalf("double reject error = %v, want ErrAdjustmentState", err)
	}
	if _, err := s.RejectAdjustment("adj-nope"); err != ErrAdjustmentNotFound {
		t.Fatalf("reject missing error = %v, want ErrAdjustmentNotFound", err)
	}

	second, err := s.RequestAdjustment("PAY-REJ", "v2")
	if err != nil {
		t.Fatalf("new request after rejection failed: %v", err)
	}
	if second.ID == first.ID || second.Status != AdjustmentPending {
		t.Fatalf("second adjustment = %+v, want new pending id", second)
	}
	applied, err := s.ApplyDelta(second.ID)
	if err != nil || applied.Status != AdjustmentApplied {
		t.Fatalf("apply second = %+v err=%v", applied, err)
	}
	list := s.ListAdjustments("PAY-REJ")
	if len(list) != 2 {
		t.Fatalf("adjustment list len = %d, want 2", len(list))
	}
}

// TestReviewConcurrentPinsOneRecord hammers the same payment with pins; only
// one record may ever exist and every caller sees the same version/amount.
func TestReviewConcurrentPinsOneRecord(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}
	mustDefineReview(t, s, "v1", reviewRatiosV1())
	mustPublishReview(t, s, "v1")

	const workers = 32
	var wg sync.WaitGroup
	pins := make(chan Pin, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pin, pinErr := s.PinAtCapture("PAY-PIN-RACE", 10000)
			if pinErr != nil {
				errs <- pinErr
				return
			}
			pins <- pin
		}()
	}
	wg.Wait()
	close(pins)
	close(errs)
	for pinErr := range errs {
		t.Fatalf("concurrent pin error: %v", pinErr)
	}
	canonical, ok := s.PinOf("PAY-PIN-RACE")
	if !ok {
		t.Fatal("pin missing after storm")
	}
	for pin := range pins {
		if pin.RuleVersion != canonical.RuleVersion || pin.Amount != canonical.Amount || len(pin.Ratios) != 2 {
			t.Fatalf("divergent pin %+v vs canonical %+v", pin, canonical)
		}
	}
}

// TestReviewPinPublishStormCrossPayments interleaves pinning many distinct
// payments with v1/v2 publish toggles. Each pin must match the immutable
// ratio set of the version it captured and the store must stay race-free.
func TestReviewPinPublishStormCrossPayments(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}
	mustDefineReview(t, s, "v1", reviewRatiosV1())
	mustDefineReview(t, s, "v2", reviewRatiosV2())
	mustPublishReview(t, s, "v1")

	var publisherWG sync.WaitGroup
	stop := make(chan struct{})
	publisherWG.Add(1)
	go func() {
		defer publisherWG.Done()
		toggle := 0
		for {
			select {
			case <-stop:
				return
			default:
			}
			target := "v2"
			if toggle%2 == 1 {
				target = "v1"
			}
			if _, pubErr := s.PublishRuleVersion(target); pubErr != nil && pubErr != ErrRuleAlreadyPublished {
				t.Errorf("publish toggle %s: %v", target, pubErr)
				return
			}
			toggle++
		}
	}()

	const payments = 64
	var wg sync.WaitGroup
	for i := 0; i < payments; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paymentID := fmt.Sprintf("PAY-STORM-%03d", i)
			pin, pinErr := s.PinAtCapture(paymentID, 10000)
			if pinErr != nil {
				t.Errorf("pin %s: %v", paymentID, pinErr)
				return
			}
			wantBps := map[string]int64{"platform": 6000, "merchant": 4000}
			if pin.RuleVersion == "v2" {
				wantBps = map[string]int64{"platform": 5000, "merchant": 5000}
			}
			if len(pin.Ratios) != 2 {
				t.Errorf("pin %s has %d ratios", paymentID, len(pin.Ratios))
				return
			}
			for _, ratio := range pin.Ratios {
				if ratio.Bps != wantBps[ratio.Payee] {
					t.Errorf("pin %s captured %s ratios %+v, want %v", paymentID, pin.RuleVersion, pin.Ratios, wantBps)
				}
			}
		}(i)
	}
	wg.Wait()
	close(stop)
	publisherWG.Wait()

	for i := 0; i < payments; i++ {
		paymentID := fmt.Sprintf("PAY-STORM-%03d", i)
		if _, ok := s.PinOf(paymentID); !ok {
			t.Errorf("pin %s lost after storm", paymentID)
		}
	}
}

// TestReviewDifferentPaymentsInterleave asserts operations on distinct
// payments proceed independently and each plan reconciles to its amount.
func TestReviewDifferentPaymentsInterleave(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}
	mustDefineReview(t, s, "v1", reviewRatiosV1())
	mustPublishReview(t, s, "v1")

	const payments = 32
	var wg sync.WaitGroup
	for i := 0; i < payments; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paymentID := fmt.Sprintf("PAY-CROSS-%03d", i)
			amount := int64(10000 + i)
			if _, pinErr := s.PinAtCapture(paymentID, amount); pinErr != nil {
				t.Errorf("pin %s: %v", paymentID, pinErr)
				return
			}
			plan, buildErr := s.BuildSplitPlan(paymentID)
			if buildErr != nil {
				t.Errorf("build %s: %v", paymentID, buildErr)
				return
			}
			var sum int64
			for _, line := range plan.Lines {
				sum += line.Amount
			}
			if sum != amount {
				t.Errorf("plan %s sum=%d want %d", paymentID, sum, amount)
			}
			if _, settleErr := s.SettlePlan(paymentID); settleErr != nil {
				t.Errorf("settle %s: %v", paymentID, settleErr)
			}
			buildAgain, buildAgainErr := s.BuildSplitPlan(paymentID)
			if buildAgainErr != nil || buildAgain.PlanID != plan.PlanID {
				t.Errorf("plan %s not idempotent", paymentID)
			}
		}(i)
	}
	wg.Wait()
}

// TestReviewTailAndDefensiveCopies checks the tail-to-first-payee rule on
// odd amounts and that returned slices are copies the caller cannot mutate.
func TestReviewTailAndDefensiveCopies(t *testing.T) {
	s, err := NewSplitRuleSnapshotter(SnapshotterOptions{MaxPayees: 4})
	if err != nil {
		t.Fatal(err)
	}
	three := []PayeeRatio{
		{Payee: "a", Bps: 3333},
		{Payee: "b", Bps: 3333},
		{Payee: "c", Bps: 3334},
	}
	mustDefineReview(t, s, "three", three)
	mustPublishReview(t, s, "three")

	for _, amount := range []int64{1, 2, 10000, 10001, 10002, 9999, 1_000_000} {
		mustPinReview(t, s, fmt.Sprintf("PAY-TAIL-%d", amount), amount)
		plan := mustPlanReview(t, s, fmt.Sprintf("PAY-TAIL-%d", amount))
		var sum int64
		for _, line := range plan.Lines {
			sum += line.Amount
		}
		if sum != amount {
			t.Fatalf("amount %d line sum %d", amount, sum)
		}
		if plan.Lines[0].Amount < plan.Lines[1].Amount {
			t.Fatalf("amount %d tail not on first line: %+v", amount, plan.Lines)
		}
	}

	pin := mustPinReview(t, s, "PAY-COPY", 10000)
	pin.Ratios[0].Payee = "MUTATED"
	stored, ok := s.PinOf("PAY-COPY")
	if !ok || stored.Ratios[0].Payee != "a" {
		t.Fatalf("pin copy leaked mutation: %+v", stored)
	}

	plan := mustPlanReview(t, s, "PAY-COPY")
	plan.Lines[0].Amount = 999999
	explained, err := s.ExplainPlan("PAY-COPY")
	if err != nil || explained.Lines[0].Amount != 3333 {
		t.Fatalf("plan copy leaked mutation: %+v err=%v", explained.Lines, err)
	}

	versions := s.ListRuleVersions()
	versions[0].Ratios[0].Bps = 1
	again := s.ListRuleVersions()
	if again[0].Ratios[0].Bps != 3333 {
		t.Fatalf("rule version copy leaked mutation: %+v", again[0].Ratios)
	}

	originalInput := []PayeeRatio{{Payee: "x", Bps: 10000}}
	if _, err := s.DefineRuleVersion("solo", originalInput); err != nil {
		t.Fatal(err)
	}
	originalInput[0].Payee = "changed"
	listed := s.ListRuleVersions()
	var solo RuleVersion
	for _, version := range listed {
		if version.Version == "solo" {
			solo = version
		}
	}
	if len(solo.Ratios) != 1 || solo.Ratios[0].Payee != "x" {
		t.Fatalf("input ratios not copied at define: %+v", solo.Ratios)
	}
}

func mustDefineReview(t *testing.T, s *SplitRuleSnapshotter, version string, ratios []PayeeRatio) RuleVersion {
	t.Helper()
	rule, err := s.DefineRuleVersion(version, ratios)
	if err != nil {
		t.Fatalf("DefineRuleVersion(%q): %v", version, err)
	}
	return rule
}

func mustPublishReview(t *testing.T, s *SplitRuleSnapshotter, version string) RuleVersion {
	t.Helper()
	rule, err := s.PublishRuleVersion(version)
	if err != nil {
		t.Fatalf("PublishRuleVersion(%q): %v", version, err)
	}
	return rule
}

func mustPinReview(t *testing.T, s *SplitRuleSnapshotter, paymentID string, amount int64) Pin {
	t.Helper()
	pin, err := s.PinAtCapture(paymentID, amount)
	if err != nil {
		t.Fatalf("PinAtCapture(%q, %d): %v", paymentID, amount, err)
	}
	return pin
}

func mustPlanReview(t *testing.T, s *SplitRuleSnapshotter, paymentID string) SplitPlan {
	t.Helper()
	plan, err := s.BuildSplitPlan(paymentID)
	if err != nil {
		t.Fatalf("BuildSplitPlan(%q): %v", paymentID, err)
	}
	return plan
}

// RatiosToLines is a tiny test helper turning pinned ratios into amount-shaped
// lines for assertions at bps scale (amount 10000 == bps).
func (p Pin) RatiosToLines() []SplitLine {
	lines := make([]SplitLine, 0, len(p.Ratios))
	for _, ratio := range p.Ratios {
		lines = append(lines, SplitLine{Payee: ratio.Payee, Bps: ratio.Bps, Amount: ratio.Bps})
	}
	return lines
}
