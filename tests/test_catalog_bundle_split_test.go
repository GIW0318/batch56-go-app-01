package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-catalog-06"
)

func standardPlanner(t *testing.T) *impl.BundleSplitPlanner {
	t.Helper()
	planner, err := impl.NewBundleSplitPlanner(impl.PlannerOptions{MaxComponents: 4})
	if err != nil {
		t.Fatalf("NewBundleSplitPlanner failed: %v", err)
	}
	return planner
}

func defaultComponents() []impl.ComponentRef {
	return []impl.ComponentRef{
		{
			ComponentID: "c1",
			SKU:         "SKU-C1",
			Qty:         1,
			Price:       100,
			Attributes:  map[string]string{"color": "red"},
		},
		{
			ComponentID: "c2",
			SKU:         "SKU-C2",
			Qty:         2,
			Price:       200,
			Attributes:  map[string]string{"size": "M"},
		},
	}
}

func mustRegister(t *testing.T, planner *impl.BundleSplitPlanner, bundleID string, components []impl.ComponentRef) impl.Bundle {
	t.Helper()
	bundle, err := planner.RegisterBundle(bundleID, components)
	if err != nil {
		t.Fatalf("RegisterBundle(%q) failed: %v", bundleID, err)
	}
	return bundle
}

func mustSnapshot(t *testing.T, planner *impl.BundleSplitPlanner, bundleID string) impl.PriceSnapshot {
	t.Helper()
	snapshot, err := planner.SnapshotComponentPrice(bundleID)
	if err != nil {
		t.Fatalf("SnapshotComponentPrice(%q) failed: %v", bundleID, err)
	}
	return snapshot
}

func mustPlan(t *testing.T, planner *impl.BundleSplitPlanner, bundleID string, at int64) impl.SplitPlan {
	t.Helper()
	plan, err := planner.PlanSplit(bundleID, at)
	if err != nil {
		t.Fatalf("PlanSplit(%q) failed: %v", bundleID, err)
	}
	return plan
}

func bundleComponent(t *testing.T, bundle impl.Bundle, componentID string) impl.ComponentRef {
	t.Helper()
	for _, component := range bundle.Components {
		if component.ComponentID == componentID {
			return component
		}
	}
	t.Fatalf("bundle %q has no component %q", bundle.BundleID, componentID)
	return impl.ComponentRef{}
}

func priceOf(lines []impl.ComponentPrice, componentID string) (int64, bool) {
	for _, line := range lines {
		if line.ComponentID == componentID {
			return line.Price, true
		}
	}
	return 0, false
}

func childOf(children []impl.ChildSKU, componentID string) (impl.ChildSKU, bool) {
	for _, child := range children {
		if child.ComponentID == componentID {
			return child, true
		}
	}
	return impl.ChildSKU{}, false
}

func TestRegisterBundleValidation(t *testing.T) {
	planner := standardPlanner(t)
	if _, err := planner.RegisterBundle("", defaultComponents()); !errors.Is(err, impl.ErrInvalidBundle) {
		t.Fatalf("empty bundle id error = %v, want ErrInvalidBundle", err)
	}
	if _, err := planner.RegisterBundle("b0", nil); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("empty components error = %v, want ErrInvalidComponent", err)
	}
	badQty := defaultComponents()
	badQty[0].Qty = 0
	if _, err := planner.RegisterBundle("b1", badQty); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("zero qty error = %v, want ErrInvalidComponent", err)
	}
	badPrice := defaultComponents()
	badPrice[0].Price = -1
	if _, err := planner.RegisterBundle("b2", badPrice); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("negative price error = %v, want ErrInvalidComponent", err)
	}
	duplicate := defaultComponents()
	duplicate[1].ComponentID = "c1"
	if _, err := planner.RegisterBundle("b3", duplicate); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("duplicate component error = %v, want ErrInvalidComponent", err)
	}
	mustRegister(t, planner, "b4", defaultComponents())
	if _, err := planner.RegisterBundle("b4", defaultComponents()); !errors.Is(err, impl.ErrBundleExists) {
		t.Fatalf("duplicate bundle error = %v, want ErrBundleExists", err)
	}
	small, err := impl.NewBundleSplitPlanner(impl.PlannerOptions{MaxComponents: 2})
	if err != nil {
		t.Fatalf("NewBundleSplitPlanner with two slots failed: %v", err)
	}
	components := []impl.ComponentRef{
		{ComponentID: "c1", SKU: "SKU-C1", Qty: 1, Price: 100},
		{ComponentID: "c2", SKU: "SKU-C2", Qty: 1, Price: 100},
		{ComponentID: "c3", SKU: "SKU-C3", Qty: 1, Price: 100},
	}
	if _, err := small.RegisterBundle("b1", components); !errors.Is(err, impl.ErrTooManyComponents) {
		t.Fatalf("three components error = %v, want ErrTooManyComponents", err)
	}
	if _, err := impl.NewBundleSplitPlanner(impl.PlannerOptions{MaxComponents: 0}); !errors.Is(err, impl.ErrInvalidOptions) {
		t.Fatalf("zero max components error = %v, want ErrInvalidOptions", err)
	}
}

func TestRegisterBundleCopiesComponents(t *testing.T) {
	planner := standardPlanner(t)
	components := defaultComponents()
	bundle := mustRegister(t, planner, "b1", components)
	if bundle.State != impl.BundleActive || len(bundle.Components) != 2 || bundle.SplitSeq != 0 {
		t.Fatalf("bundle = %+v, want active with two components and split seq 0", bundle)
	}
	components[0].Price = 999
	components[0].Attributes["color"] = "blue"
	bundle.Components[0].Attributes["color"] = "green"
	stored, err := planner.BundleState("b1")
	if err != nil {
		t.Fatalf("BundleState failed: %v", err)
	}
	first := bundleComponent(t, stored, "c1")
	if first.Price != 100 || first.Attributes["color"] != "red" {
		t.Fatalf("stored component = %+v, want price 100 color red", first)
	}
	if bundles := planner.ListBundles(); len(bundles) != 1 {
		t.Fatalf("bundle count = %d, want 1", len(bundles))
	}
}

func TestSnapshotComponentPriceFreezesPrices(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	snapshot := mustSnapshot(t, planner, "b1")
	if snapshot.Seq != 1 || !snapshot.Frozen || len(snapshot.Lines) != 2 {
		t.Fatalf("snapshot = %+v, want seq 1 frozen with two lines", snapshot)
	}
	if price, ok := priceOf(snapshot.Lines, "c1"); !ok || price != 100 {
		t.Fatalf("c1 snapshot price = %d, %v, want 100", price, ok)
	}
	if price, ok := priceOf(snapshot.Lines, "c2"); !ok || price != 200 {
		t.Fatalf("c2 snapshot price = %d, %v, want 200", price, ok)
	}
}

func TestSnapshotPriceIgnoresLaterReprice(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	repriced, err := planner.RepriceComponent("c1", 130)
	if err != nil {
		t.Fatalf("RepriceComponent failed: %v", err)
	}
	if repriced.Price != 130 {
		t.Fatalf("repriced component = %+v, want price 130", repriced)
	}
	again := mustSnapshot(t, planner, "b1")
	if again.Seq != 1 {
		t.Fatalf("snapshot seq = %d, want frozen seq 1", again.Seq)
	}
	if price, _ := priceOf(again.Lines, "c1"); price != 100 {
		t.Fatalf("frozen c1 price = %d, want 100", price)
	}
	mustPlan(t, planner, "b1", 1000)
	child, err := planner.DeriveChildSKU("b1", "c1")
	if err != nil {
		t.Fatalf("DeriveChildSKU failed: %v", err)
	}
	if child.Price != 100 {
		t.Fatalf("child c1 price = %d, want snapshot price 100", child.Price)
	}
}

func TestPlanSplitRequiresSnapshot(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	if _, err := planner.PlanSplit("b1", 1000); !errors.Is(err, impl.ErrPriceNotSnapshotted) {
		t.Fatalf("plan without snapshot error = %v, want ErrPriceNotSnapshotted", err)
	}
	mustSnapshot(t, planner, "b1")
	plan := mustPlan(t, planner, "b1", 1000)
	if plan.BundleID != "b1" || plan.SnapshotSeq != 1 || plan.CreatedAt != 1000 {
		t.Fatalf("plan = %+v, want bundle b1 snapshot seq 1 created at 1000", plan)
	}
	bundle, err := planner.BundleState("b1")
	if err != nil {
		t.Fatalf("BundleState failed: %v", err)
	}
	if bundle.State != impl.BundlePlanning {
		t.Fatalf("bundle state = %q, want planning", bundle.State)
	}
}

func TestPlanSplitIsSingle(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	first := mustPlan(t, planner, "b1", 1000)
	second := mustPlan(t, planner, "b1", 2000)
	if first.PlanID != second.PlanID || first.CreatedAt != second.CreatedAt {
		t.Fatalf("plan changed on second call: %+v then %+v", first, second)
	}
	if _, ok := planner.SplitPlanOf("b1"); !ok {
		t.Fatalf("SplitPlanOf reported no plan")
	}
}

func TestDeriveChildSKUUsesNewCodeAndAttributes(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	mustPlan(t, planner, "b1", 1000)
	child, err := planner.DeriveChildSKU("b1", "c1")
	if err != nil {
		t.Fatalf("DeriveChildSKU failed: %v", err)
	}
	if child.Code == "" || child.Code == "SKU-C1" {
		t.Fatalf("child code = %q, want a new code", child.Code)
	}
	if child.Price != 100 || child.Qty != 1 || child.State != impl.ChildPendingListing {
		t.Fatalf("child = %+v, want price 100 qty 1 pending listing", child)
	}
	if child.Attributes["color"] != "red" {
		t.Fatalf("child attributes = %v, want color red", child.Attributes)
	}
	child.Attributes["color"] = "blue"
	stored, ok := planner.ChildSKUOf("b1", "c1")
	if !ok || stored.Attributes["color"] != "red" {
		t.Fatalf("stored child = %+v, %v, want color red", stored, ok)
	}
}

func TestDeriveChildSKUPriceFromSnapshot(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	if _, err := planner.RepriceComponent("c1", 150); err != nil {
		t.Fatalf("RepriceComponent failed: %v", err)
	}
	mustPlan(t, planner, "b1", 1000)
	child, err := planner.DeriveChildSKU("b1", "c2")
	if err != nil {
		t.Fatalf("DeriveChildSKU failed: %v", err)
	}
	if child.Price != 200 {
		t.Fatalf("child c2 price = %d, want snapshot price 200", child.Price)
	}
	second, err := planner.DeriveChildSKU("b1", "c1")
	if err != nil {
		t.Fatalf("second DeriveChildSKU failed: %v", err)
	}
	if second.Price != 100 {
		t.Fatalf("child c1 price = %d, want snapshot price 100", second.Price)
	}
}

func TestDeriveChildSKUIsIdempotent(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	mustPlan(t, planner, "b1", 1000)
	first, err := planner.DeriveChildSKU("b1", "c1")
	if err != nil {
		t.Fatalf("first DeriveChildSKU failed: %v", err)
	}
	second, err := planner.DeriveChildSKU("b1", "c1")
	if err != nil {
		t.Fatalf("second DeriveChildSKU failed: %v", err)
	}
	if first.Code != second.Code {
		t.Fatalf("child code changed: %q != %q", first.Code, second.Code)
	}
	if children := planner.ListChildren("b1"); len(children) != 1 {
		t.Fatalf("child count = %d, want 1", len(children))
	}
}

func TestCommitSplitRetiresBundle(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	plan := mustPlan(t, planner, "b1", 1000)
	result, err := planner.CommitSplit("b1")
	if err != nil {
		t.Fatalf("CommitSplit failed: %v", err)
	}
	if !result.Retired || result.PlanID != plan.PlanID || len(result.Children) != 2 {
		t.Fatalf("result = %+v, want retired with two children on %q", result, plan.PlanID)
	}
	bundle, err := planner.BundleState("b1")
	if err != nil {
		t.Fatalf("BundleState failed: %v", err)
	}
	if bundle.State != impl.BundleRetired {
		t.Fatalf("bundle after commit = %+v, want retired", bundle)
	}
	children := planner.ListChildren("b1")
	if len(children) != 2 {
		t.Fatalf("child count = %d, want 2", len(children))
	}
	if child, ok := childOf(children, "c1"); !ok || child.Code == "" {
		t.Fatalf("child c1 = %+v, %v, want a code", child, ok)
	}
}

func TestCommitSplitTwiceReturnsSameResult(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	mustPlan(t, planner, "b1", 1000)
	first, err := planner.CommitSplit("b1")
	if err != nil {
		t.Fatalf("first CommitSplit failed: %v", err)
	}
	second, err := planner.CommitSplit("b1")
	if err != nil {
		t.Fatalf("second CommitSplit failed: %v", err)
	}
	if first.PlanID != second.PlanID || len(second.Children) != 2 {
		t.Fatalf("second result = %+v, want same plan and two children", second)
	}
	for _, child := range first.Children {
		match, ok := childOf(second.Children, child.ComponentID)
		if !ok || match.Code != child.Code {
			t.Fatalf("child %q changed between commits: %+v vs %+v", child.ComponentID, child, match)
		}
	}
	if children := planner.ListChildren("b1"); len(children) != 2 {
		t.Fatalf("child count after second commit = %d, want 2", len(children))
	}
}

func TestChildPriceSurvivesLaterReprice(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	mustPlan(t, planner, "b1", 1000)
	if _, err := planner.CommitSplit("b1"); err != nil {
		t.Fatalf("CommitSplit failed: %v", err)
	}
	if _, err := planner.RepriceComponent("c1", 999); err != nil {
		t.Fatalf("RepriceComponent failed: %v", err)
	}
	child, ok := planner.ChildSKUOf("b1", "c1")
	if !ok || child.Price != 100 {
		t.Fatalf("child after reprice = %+v, %v, want price 100", child, ok)
	}
}

func TestLegacyOrderKeepsBundleSnapshot(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	order, err := planner.RegisterLegacyOrder("o1", "b1", 500)
	if err != nil {
		t.Fatalf("RegisterLegacyOrder failed: %v", err)
	}
	if order.BundleID != "b1" || order.At != 500 || len(order.Components) != 2 {
		t.Fatalf("legacy order = %+v, want bundle b1 at 500 with two components", order)
	}
	mustSnapshot(t, planner, "b1")
	mustPlan(t, planner, "b1", 1000)
	if _, err := planner.CommitSplit("b1"); err != nil {
		t.Fatalf("CommitSplit failed: %v", err)
	}
	resolved, err := planner.ResolveLegacyOrder("o1")
	if err != nil {
		t.Fatalf("ResolveLegacyOrder failed: %v", err)
	}
	if resolved.ResolvedAs != "bundle" || resolved.BundleID != "b1" || resolved.At != 500 || len(resolved.Lines) != 2 {
		t.Fatalf("resolution = %+v, want bundle b1 at 500 with two lines", resolved)
	}
	childCodes := map[string]bool{}
	for _, child := range planner.ListChildren("b1") {
		childCodes[child.Code] = true
	}
	for _, line := range resolved.Lines {
		if childCodes[line.SKU] {
			t.Fatalf("legacy order resolved to child sku %q", line.SKU)
		}
	}
	if price, ok := priceOf(resolved.Lines, "c1"); !ok || price != 100 {
		t.Fatalf("legacy c1 price = %d, %v, want bundle snapshot 100", price, ok)
	}
}

func TestLegacyOrderAndRetireValidation(t *testing.T) {
	planner := standardPlanner(t)
	if _, err := planner.ResolveLegacyOrder("o-missing"); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown order error = %v, want ErrOrderNotFound", err)
	}
	if _, err := planner.RegisterLegacyOrder("o1", "b-missing", 500); !errors.Is(err, impl.ErrBundleNotFound) {
		t.Fatalf("order for unknown bundle error = %v, want ErrBundleNotFound", err)
	}
	mustRegister(t, planner, "b1", defaultComponents())
	if _, err := planner.RegisterLegacyOrder("o2", "b1", 500); err != nil {
		t.Fatalf("RegisterLegacyOrder failed: %v", err)
	}
	if _, err := planner.RegisterLegacyOrder("o2", "b1", 600); !errors.Is(err, impl.ErrOrderExists) {
		t.Fatalf("duplicate order error = %v, want ErrOrderExists", err)
	}
	if _, err := planner.RetireBundle("b-missing"); !errors.Is(err, impl.ErrBundleNotFound) {
		t.Fatalf("retire unknown bundle error = %v, want ErrBundleNotFound", err)
	}
	retired, err := planner.RetireBundle("b1")
	if err != nil {
		t.Fatalf("RetireBundle failed: %v", err)
	}
	if retired.State != impl.BundleRetired {
		t.Fatalf("retired bundle = %+v, want retired", retired)
	}
	again, err := planner.RetireBundle("b1")
	if err != nil {
		t.Fatalf("second RetireBundle failed: %v", err)
	}
	if again.State != impl.BundleRetired {
		t.Fatalf("second retire = %+v, want retired", again)
	}
	if _, err := planner.PlanSplit("b1", 1000); !errors.Is(err, impl.ErrBundleRetired) {
		t.Fatalf("split retired bundle error = %v, want ErrBundleRetired", err)
	}
	if _, err := planner.CommitSplit("b1"); !errors.Is(err, impl.ErrBundleRetired) {
		t.Fatalf("commit retired bundle error = %v, want ErrBundleRetired", err)
	}
}

func TestConcurrentCommitSplitCreatesOneChildSet(t *testing.T) {
	planner := standardPlanner(t)
	mustRegister(t, planner, "b1", defaultComponents())
	mustSnapshot(t, planner, "b1")
	mustPlan(t, planner, "b1", 1000)
	const workers = 8
	var wg sync.WaitGroup
	results := make(chan impl.SplitResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := planner.CommitSplit("b1")
			if err != nil {
				errs <- err
				return
			}
			results <- result
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent commit failed: %v", err)
	}
	planIDs := map[string]bool{}
	for result := range results {
		planIDs[result.PlanID] = true
		if len(result.Children) != 2 {
			t.Fatalf("result children = %d, want 2", len(result.Children))
		}
	}
	if len(planIDs) != 1 {
		t.Fatalf("distinct plan ids = %v, want one", planIDs)
	}
	if children := planner.ListChildren("b1"); len(children) != 2 {
		t.Fatalf("final child count = %d, want 2", len(children))
	}
}
