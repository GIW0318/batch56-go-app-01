package extracheck

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch56-go-app-filevault-05"
)

func TestExtraContentAndIdentityValidation(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(10)

	if _, err := c.AddVersion("", "a=1"); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("empty id err = %v, want ErrInvalidVersion", err)
	}
	badContents := []string{"", "   ", "no-equals-line", "=emptykey", "a=1\nbroken", "a=1\n=badkey"}
	for i, bad := range badContents {
		id := fmt.Sprintf("bad-%d", i)
		if _, err := c.AddVersion(id, bad); !errors.Is(err, impl.ErrInvalidContent) {
			t.Fatalf("content %q err = %v, want ErrInvalidContent", bad, err)
		}
	}

	mustAdd(t, c, "v1", "a=1\nb=2\n")
	mustAdd(t, c, "v2", "eq=a=b=c\nempty=")
	if _, err := c.AddVersion("v1", "a=9"); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("duplicate err = %v, want ErrVersionExists", err)
	}

	got, err := c.ResolveOldVersion("v2")
	if err != nil || got.Content != "eq=a=b=c\nempty=" {
		t.Fatalf("v2 resolve = %+v, err=%v; want verbatim content", got, err)
	}
}

func TestExtraReferencePinUnpinLifecycle(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(10)
	mustAdd(t, c, "v1", "a=1")
	mustAdd(t, c, "v2", "a=2")
	mustAdd(t, c, "v3", "a=3")
	mustAdd(t, c, "v4", "a=4")

	if err := c.AddReference("ghost", "r1"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("ref unknown = %v", err)
	}
	if err := c.AddReference("v1", ""); !errors.Is(err, impl.ErrInvalidReference) {
		t.Fatalf("empty ref = %v, want ErrInvalidReference", err)
	}
	if err := c.AddReference("v2", "legal-hold"); err != nil {
		t.Fatalf("AddReference: %v", err)
	}
	if err := c.AddReference("v2", "legal-hold"); err != nil {
		t.Fatalf("duplicate reference should be idempotent: %v", err)
	}
	if err := c.PinVersion("ghost"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("pin unknown = %v", err)
	}
	if err := c.PinVersion("v3"); err != nil {
		t.Fatalf("Pin: %v", err)
	}

	// Full segment v1..v4 is contiguous; the reference on v2 and the pin on v3
	// are excluded without error, leaving v1 and v4 as the two candidates.
	plan, err := c.PlanCompaction([]string{"v1", "v2", "v3", "v4"})
	if err != nil {
		t.Fatalf("Plan with mixed protection: %v", err)
	}
	if len(plan.Versions) != 2 || plan.Versions[0] != "v1" || plan.Versions[1] != "v4" {
		t.Fatalf("candidates = %v, want [v1 v4]", plan.Versions)
	}
	if _, err := c.PlanCompaction([]string{"v1", "v2"}); !errors.Is(err, impl.ErrTooFewVersions) {
		t.Fatalf("segment with only one effective candidate err = %v, want ErrTooFewVersions", err)
	}

	if err := c.Unpin("v3"); err != nil {
		t.Fatalf("Unpin: %v", err)
	}
	if err := c.Unpin("ghost"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unpin unknown = %v", err)
	}
	// Re-planning the full segment includes the unpinned v3 while the still
	// referenced v2 stays excluded: candidates are [v1, v3].
	plan2, err := c.PlanCompaction([]string{"v1", "v2", "v3"})
	if err != nil {
		t.Fatalf("plan after unpin: %v", err)
	}
	if len(plan2.Versions) != 2 || plan2.Versions[0] != "v1" || plan2.Versions[1] != "v3" {
		t.Fatalf("candidates = %v, want [v1 v3]", plan2.Versions)
	}
}

func TestExtraDiffOrientationSortedAndRemoval(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(10)
	mustAdd(t, c, "old", "zebra=1\nalpha=1\ngone=yes\nsame=42\n")
	mustAdd(t, c, "mid", "zebra=2\nalpha=1\nsame=42\nnewmid=x\n")
	mustAdd(t, c, "base", "zebra=9\nalpha=2\nsame=42\nnewmid=x\nzzz=top\n")
	plan := mustPlanPublic(t, c, "old", "mid", "base")
	result, err := c.Compact(plan)
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if result.BaselineID != plan.BaselineID || result.Total != 3 {
		t.Fatalf("result = %+v", result)
	}

	oldDiff, err := c.DiffSummary("old")
	if err != nil {
		t.Fatalf("Diff old: %v", err)
	}
	if got := fmt.Sprint(oldDiff.ChangedKeys); got != "[alpha zebra]" {
		t.Fatalf("changed = %v, want [alpha zebra]", oldDiff.ChangedKeys)
	}
	if got := fmt.Sprint(oldDiff.AddedKeys); got != "[newmid zzz]" {
		t.Fatalf("added = %v, want [newmid zzz]", oldDiff.AddedKeys)
	}
	if got := fmt.Sprint(oldDiff.RemovedKeys); got != "[gone]" {
		t.Fatalf("removed = %v, want [gone]", oldDiff.RemovedKeys)
	}

	midDiff, err := c.DiffSummary("mid")
	if err != nil {
		t.Fatalf("Diff mid: %v", err)
	}
	if got := fmt.Sprint(midDiff.ChangedKeys); got != "[alpha zebra]" {
		t.Fatalf("mid changed = %v, want [alpha zebra]", midDiff.ChangedKeys)
	}
	if got := fmt.Sprint(midDiff.AddedKeys); got != "[zzz]" {
		t.Fatalf("mid added = %v, want [zzz]", midDiff.AddedKeys)
	}
	if len(midDiff.RemovedKeys) != 0 {
		t.Fatalf("mid removed = %v, want empty", midDiff.RemovedKeys)
	}

	oldDiff.ChangedKeys[0] = "MUTATED"
	again, _ := c.DiffSummary("old")
	if again.ChangedKeys[0] != "alpha" {
		t.Fatalf("stored diff mutated through returned slice: %v", again.ChangedKeys)
	}

	if _, err := c.DiffSummary("ghost"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("diff unknown = %v", err)
	}
	if _, err := c.DiffSummary("base"); err != nil {
		t.Fatalf("base is a compacted candidate, diff should exist: %v", err)
	}
}

func TestExtraCapBoundaryAndExclusionCount(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(3)
	for i := 0; i < 4; i++ {
		mustAdd(t, c, fmt.Sprintf("v%d", i), fmt.Sprintf("k=%d", i))
	}
	if _, err := c.PlanCompaction([]string{"v0", "v1", "v2"}); err != nil {
		t.Fatalf("exactly cap candidates should plan: %v", err)
	}
	if _, err := c.PlanCompaction([]string{"v0", "v1", "v2", "v3"}); !errors.Is(err, impl.ErrTooManyVersions) {
		t.Fatalf("4 > cap 3 err = %v, want ErrTooManyVersions", err)
	}

	c2 := impl.NewFilevaultVersionCompactor(3)
	for i := 0; i < 4; i++ {
		mustAdd(t, c2, fmt.Sprintf("w%d", i), fmt.Sprintf("k=%d", i))
	}
	if err := c2.PinVersion("w3"); err != nil {
		t.Fatal(err)
	}
	plan, err := c2.PlanCompaction([]string{"w0", "w1", "w2", "w3"})
	if err != nil {
		t.Fatalf("post-exclusion count at cap should plan: %v", err)
	}
	if len(plan.Versions) != 3 {
		t.Fatalf("candidates = %v, want w0,w1,w2", plan.Versions)
	}
}

func TestExtraPlanLifecycleAndIrreversibility(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(10)
	mustAdd(t, c, "v1", "a=1")
	mustAdd(t, c, "v2", "a=2")
	mustAdd(t, c, "v3", "a=3")

	if err := c.AbortCompaction("plan-nope"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("abort unknown = %v", err)
	}

	aborted := mustPlanPublic(t, c, "v1", "v2")
	if err := c.AbortCompaction(aborted.ID); err != nil {
		t.Fatalf("abort: %v", err)
	}
	if err := c.AbortCompaction(aborted.ID); !errors.Is(err, impl.ErrPlanClosed) {
		t.Fatalf("double abort = %v, want ErrPlanClosed", err)
	}
	if _, err := c.Compact(aborted); !errors.Is(err, impl.ErrPlanClosed) {
		t.Fatalf("compact aborted = %v, want ErrPlanClosed", err)
	}
	if r := mustResolvePublic(t, c, "v1"); r.View != impl.ViewOriginal {
		t.Fatalf("aborted plan changed v1 view to %q", r.View)
	}

	plan := mustPlanPublic(t, c, "v1", "v2", "v3")
	result, err := c.Compact(plan)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	if _, err := c.Compact(plan); !errors.Is(err, impl.ErrPlanClosed) {
		t.Fatalf("repeat compact = %v, want ErrPlanClosed", err)
	}
	if _, err := c.PlanCompaction([]string{"v1", "v2"}); !errors.Is(err, impl.ErrVersionCompacted) {
		t.Fatalf("replan compacted = %v, want ErrVersionCompacted", err)
	}
	if err := c.PinVersion("v1"); !errors.Is(err, impl.ErrVersionCompacted) {
		t.Fatalf("pin compacted = %v, want ErrVersionCompacted", err)
	}
	if err := c.Unpin("v1"); !errors.Is(err, impl.ErrVersionCompacted) {
		t.Fatalf("unpin compacted = %v, want ErrVersionCompacted", err)
	}

	originals := map[string]string{"v1": "a=1", "v2": "a=2", "v3": "a=3"}
	for id, want := range originals {
		r := mustResolvePublic(t, c, id)
		if r.View != impl.ViewCompacted || r.BaselineID != plan.BaselineID {
			t.Fatalf("%s resolve = %+v", id, r)
		}
		if r.Content != want {
			t.Fatalf("%s content = %q, want original %q", id, r.Content, want)
		}
	}

	versions := c.Versions()
	var baseline *impl.Version
	for i := range versions {
		if versions[i].ID == plan.BaselineID {
			baseline = &versions[i]
		}
	}
	if baseline == nil || !baseline.Baseline || baseline.Content != "a=3" {
		t.Fatalf("baseline version = %+v, want Baseline=true content a=3", baseline)
	}

	listed := c.ListCompacted()
	if len(listed) != 3 {
		t.Fatalf("listed len = %d, want 3", len(listed))
	}
	for i, want := range []string{"v1", "v2", "v3"} {
		if listed[i].OldVersionID != want || listed[i].BaselineID != result.BaselineID {
			t.Fatalf("listed[%d] = %+v", i, listed[i])
		}
		if i > 0 && listed[i].Seq <= listed[i-1].Seq {
			t.Fatalf("ListCompacted not seq ascending: %+v", listed)
		}
	}
}

func TestExtraSecondRoundChain(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(10)
	mustAdd(t, c, "a", "x=1")
	mustAdd(t, c, "b", "x=2")
	p1 := mustPlanPublic(t, c, "a", "b")
	if _, err := c.Compact(p1); err != nil {
		t.Fatal(err)
	}
	mustAdd(t, c, "c", "x=3")
	mustAdd(t, c, "d", "x=4")
	p2 := mustPlanPublic(t, c, "c", "d")
	if _, err := c.Compact(p2); err != nil {
		t.Fatalf("second round compact: %v", err)
	}
	listed := c.ListCompacted()
	gotIDs := []string{listed[0].OldVersionID, listed[1].OldVersionID, listed[2].OldVersionID, listed[3].OldVersionID}
	if fmt.Sprint(gotIDs) != "[a b c d]" {
		t.Fatalf("chain order = %v, want [a b c d]", gotIDs)
	}
	if listed[0].BaselineID == listed[2].BaselineID {
		t.Fatalf("round baselines should differ: %+v", listed)
	}
	r := mustResolvePublic(t, c, "a")
	if r.Content != "x=1" || r.View != impl.ViewCompacted || r.BaselineID != p1.BaselineID {
		t.Fatalf("a resolve = %+v", r)
	}
}

func TestExtraPlanHandleMutationIsolation(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(10)
	mustAdd(t, c, "v1", "a=1")
	mustAdd(t, c, "v2", "a=2")
	plan := mustPlanPublic(t, c, "v1", "v2")

	plan.Versions[0] = "mutated"
	result, err := c.Compact(plan)
	if err != nil {
		t.Fatalf("Compact after mutating returned handle: %v", err)
	}
	if result.Total != 2 || len(result.Compacted) != 2 || result.Compacted[0] != "v1" || result.Compacted[1] != "v2" {
		t.Fatalf("result = %+v, frozen registry snapshot should still execute v1,v2", result)
	}
	if r := mustResolvePublic(t, c, "v1"); r.View != impl.ViewCompacted {
		t.Fatalf("v1 resolve = %+v, want compacted", r)
	}
}
