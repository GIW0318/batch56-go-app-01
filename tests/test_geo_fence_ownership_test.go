package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-geo-02"
)

func newArbiter(t *testing.T) *impl.GeoFenceOwnershipArbiter {
	t.Helper()
	return impl.NewGeoFenceOwnershipArbiter()
}

func registerFence(t *testing.T, a *impl.GeoFenceOwnershipArbiter, fenceID string, level, priority int, minX, minY, maxX, maxY float64) impl.Fence {
	t.Helper()
	fence, err := a.RegisterFence(fenceID, level, priority, minX, minY, maxX, maxY)
	if err != nil {
		t.Fatalf("RegisterFence(%q) failed: %v", fenceID, err)
	}
	return fence
}

func resolveOwner(t *testing.T, a *impl.GeoFenceOwnershipArbiter, pointID string, x, y float64) impl.Ownership {
	t.Helper()
	owner, err := a.ResolveOwner(pointID, x, y)
	if err != nil {
		t.Fatalf("ResolveOwner(%q) failed: %v", pointID, err)
	}
	return owner
}

func TestRegisterFenceRejectsInvalidBounds(t *testing.T) {
	a := impl.NewGeoFenceOwnershipArbiter()
	if _, err := a.RegisterFence("", 1, 1, 0, 0, 10, 10); !errors.Is(err, impl.ErrInvalidFence) {
		t.Fatalf("empty fence id error = %v, want ErrInvalidFence", err)
	}
	if _, err := a.RegisterFence("f1", -1, 1, 0, 0, 10, 10); !errors.Is(err, impl.ErrInvalidFence) {
		t.Fatalf("negative level error = %v, want ErrInvalidFence", err)
	}
	if _, err := a.RegisterFence("f2", 1, 1, 5, 0, 5, 10); !errors.Is(err, impl.ErrInvalidFence) {
		t.Fatalf("empty x span error = %v, want ErrInvalidFence", err)
	}
}

func TestRegisterFenceRejectsDuplicate(t *testing.T) {
	a := newArbiter(t)
	first := registerFence(t, a, "f1", 1, 1, 0, 0, 10, 10)
	if !first.Active || first.Seq == 0 {
		t.Fatalf("registered fence = %+v, want active with creation sequence", first)
	}
	if _, err := a.RegisterFence("f1", 2, 2, 0, 0, 10, 10); !errors.Is(err, impl.ErrFenceExists) {
		t.Fatalf("duplicate fence error = %v, want ErrFenceExists", err)
	}
}

func TestResolveOwnerPicksDeepestLevel(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "shallow", 2, 9, 0, 0, 10, 10)
	registerFence(t, a, "deep", 5, 1, 0, 0, 10, 10)
	registerFence(t, a, "middle", 3, 9, 0, 0, 10, 10)
	owner := resolveOwner(t, a, "p1", 5, 5)
	if owner.OwnerFenceID != "deep" {
		t.Fatalf("owner = %+v, want deep", owner)
	}
	if owner.Reason != impl.ReasonLevel || owner.ResolvedLevel != 5 {
		t.Fatalf("award reason = %q level = %d, want level and 5", owner.Reason, owner.ResolvedLevel)
	}
}

func TestResolveOwnerPicksHigherPriority(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "low", 3, 1, 0, 0, 10, 10)
	registerFence(t, a, "high", 3, 9, 0, 0, 10, 10)
	owner := resolveOwner(t, a, "p1", 5, 5)
	if owner.OwnerFenceID != "high" {
		t.Fatalf("owner = %+v, want high priority fence", owner)
	}
	if owner.Reason != impl.ReasonPriority || owner.ResolvedPriority != 9 {
		t.Fatalf("award reason = %q priority = %d, want priority and 9", owner.Reason, owner.ResolvedPriority)
	}
}

func TestResolveOwnerPicksEarliestSequence(t *testing.T) {
	a := newArbiter(t)
	first := registerFence(t, a, "first", 3, 5, 0, 0, 10, 10)
	second := registerFence(t, a, "second", 3, 5, 0, 0, 10, 10)
	if second.Seq <= first.Seq {
		t.Fatalf("creation sequence = %d and %d, want increasing", first.Seq, second.Seq)
	}
	owner := resolveOwner(t, a, "p1", 5, 5)
	if owner.OwnerFenceID != "first" {
		t.Fatalf("owner = %+v, want earliest registered fence", owner)
	}
	if owner.Reason != impl.ReasonSequence {
		t.Fatalf("award reason = %q, want %q", owner.Reason, impl.ReasonSequence)
	}
}

func TestClassifyPointOrdersByPrecedence(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "base", 1, 5, 0, 0, 10, 10)
	registerFence(t, a, "deep", 4, 5, 0, 0, 10, 10)
	registerFence(t, a, "middle", 2, 5, 0, 0, 10, 10)
	candidates, err := a.ClassifyPoint("p1", 5, 5)
	if err != nil {
		t.Fatalf("ClassifyPoint failed: %v", err)
	}
	if len(candidates) != 3 {
		t.Fatalf("candidate count = %d, want 3: %v", len(candidates), candidates)
	}
	want := []string{"deep", "middle", "base"}
	for i, fenceID := range want {
		if candidates[i] != fenceID {
			t.Fatalf("candidate %d = %q, want %q", i, candidates[i], fenceID)
		}
	}
}

func TestOverlappingFencesBecomeAssociations(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "base", 1, 5, 0, 0, 10, 10)
	registerFence(t, a, "middle", 2, 5, 0, 0, 10, 10)
	registerFence(t, a, "deep", 4, 5, 0, 0, 10, 10)
	owner := resolveOwner(t, a, "p1", 5, 5)
	if owner.OwnerFenceID != "deep" {
		t.Fatalf("owner = %+v, want deep", owner)
	}
	if len(owner.Associated) != 2 || owner.Associated[0] != "middle" || owner.Associated[1] != "base" {
		t.Fatalf("associations = %v, want [middle base]", owner.Associated)
	}
	for _, fenceID := range owner.Associated {
		if fenceID == owner.OwnerFenceID {
			t.Fatalf("owner appears in its own associations: %+v", owner)
		}
	}
}

func TestOnlyOwnerCountsOwnership(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "base", 1, 5, 0, 0, 10, 10)
	registerFence(t, a, "deep", 4, 5, 0, 0, 10, 10)
	resolveOwner(t, a, "p2", 5, 5)
	resolveOwner(t, a, "p1", 5, 5)
	if got := a.OwnershipCount("deep"); got != 2 {
		t.Fatalf("owner count = %d, want 2", got)
	}
	if got := a.OwnershipCount("base"); got != 0 {
		t.Fatalf("associated fence count = %d, want 0", got)
	}
	owned := a.ListOwned("deep")
	if len(owned) != 2 || owned[0] != "p1" || owned[1] != "p2" {
		t.Fatalf("owned points = %v, want [p1 p2]", owned)
	}
}

func TestNoFenceCoversPoint(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "f1", 1, 1, 0, 0, 1, 1)
	if _, err := a.ResolveOwner("p1", 5, 5); !errors.Is(err, impl.ErrNoFenceOwner) {
		t.Fatalf("uncovered point error = %v, want ErrNoFenceOwner", err)
	}
	if _, err := a.ExplainOwner("p1"); !errors.Is(err, impl.ErrPointNotFound) {
		t.Fatalf("explain unknown point error = %v, want ErrPointNotFound", err)
	}
}

func TestDeactivateFenceStopsNewOwnership(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "deep", 5, 5, 0, 0, 10, 10)
	registerFence(t, a, "base", 1, 5, 0, 0, 10, 10)
	if _, err := a.DeactivateFence("deep"); err != nil {
		t.Fatalf("DeactivateFence(deep) failed: %v", err)
	}
	owner := resolveOwner(t, a, "p2", 5, 5)
	if owner.OwnerFenceID != "base" {
		t.Fatalf("owner after deactivation = %+v, want base", owner)
	}
	registerFence(t, a, "small", 2, 2, 20, 20, 21, 21)
	if _, err := a.ResolveOwner("p3", 25, 25); !errors.Is(err, impl.ErrNoFenceOwner) {
		t.Fatalf("point outside active coverage error = %v, want ErrNoFenceOwner", err)
	}
	if _, err := a.DeactivateFence("deep"); !errors.Is(err, impl.ErrFenceInactive) {
		t.Fatalf("repeated deactivate error = %v, want ErrFenceInactive", err)
	}
}

func TestDeactivateFenceKeepsHistory(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "deep", 5, 5, 0, 0, 10, 10)
	resolveOwner(t, a, "p1", 5, 5)
	if _, err := a.DeactivateFence("deep"); err != nil {
		t.Fatalf("DeactivateFence(deep) failed: %v", err)
	}
	history, ok := a.QueryOwnership("p1")
	if !ok {
		t.Fatalf("ownership history missing after deactivation")
	}
	if history.OwnerFenceID != "deep" || !history.Archived {
		t.Fatalf("archived ownership = %+v, want deep archived", history)
	}
	explanation, err := a.ExplainOwner("p1")
	if err != nil {
		t.Fatalf("ExplainOwner(p1) failed: %v", err)
	}
	if explanation.OwnerFenceID != "deep" {
		t.Fatalf("explanation owner = %q, want deep", explanation.OwnerFenceID)
	}
}

func TestReinstateFenceAcceptsNewPoints(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "deep", 5, 5, 0, 0, 10, 10)
	registerFence(t, a, "base", 1, 5, 0, 0, 10, 10)
	if _, err := a.DeactivateFence("deep"); err != nil {
		t.Fatalf("DeactivateFence(deep) failed: %v", err)
	}
	resolveOwner(t, a, "p2", 5, 5)
	if _, err := a.ReinstateFence("deep"); err != nil {
		t.Fatalf("ReinstateFence(deep) failed: %v", err)
	}
	owner := resolveOwner(t, a, "p3", 5, 5)
	if owner.OwnerFenceID != "deep" {
		t.Fatalf("owner after reinstatement = %+v, want deep", owner)
	}
	if _, err := a.ReinstateFence("deep"); !errors.Is(err, impl.ErrFenceActive) {
		t.Fatalf("repeated reinstate error = %v, want ErrFenceActive", err)
	}
}

func TestListOverlapsFindsIntersections(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "a", 1, 1, 0, 0, 10, 10)
	registerFence(t, a, "b", 1, 1, 5, 5, 15, 15)
	registerFence(t, a, "c", 1, 1, 20, 20, 30, 30)
	overlaps := a.ListOverlaps("a")
	if len(overlaps) != 1 || overlaps[0] != "b" {
		t.Fatalf("overlaps of a = %v, want [b]", overlaps)
	}
	overlaps = a.ListOverlaps("c")
	if len(overlaps) != 0 {
		t.Fatalf("overlaps of c = %v, want none", overlaps)
	}
}

func TestQueryOwnershipUnknownPoint(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "f1", 1, 1, 0, 0, 10, 10)
	resolveOwner(t, a, "p1", 5, 5)
	if _, ok := a.QueryOwnership("p1"); !ok {
		t.Fatalf("known point ownership missing")
	}
	if _, ok := a.QueryOwnership("p2"); ok {
		t.Fatalf("unknown point unexpectedly has ownership")
	}
}

func TestConcurrentResolveProducesSingleOwnership(t *testing.T) {
	a := newArbiter(t)
	registerFence(t, a, "deep", 5, 5, 0, 0, 10, 10)
	registerFence(t, a, "base", 1, 5, 0, 0, 10, 10)
	const workers = 20
	owners := make(chan string, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			owner, err := a.ResolveOwner("p1", 5, 5)
			if err != nil {
				errs <- err
				return
			}
			owners <- owner.OwnerFenceID
		}()
	}
	wg.Wait()
	close(owners)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ResolveOwner failed: %v", err)
	}
	seen := map[string]int{}
	for owner := range owners {
		seen[owner]++
	}
	if len(seen) != 1 || seen["deep"] != workers {
		t.Fatalf("owner distribution = %v, want all deep", seen)
	}
	if got := a.OwnershipCount("deep"); got != 1 {
		t.Fatalf("ownership count = %d, want 1", got)
	}
}
