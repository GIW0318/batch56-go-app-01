package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-filevault-05"
)

const (
	contentV1 = "a=1\nb=1"
	contentV2 = "a=1\nb=2"
	contentV3 = "a=1\nb=2\nc=3"
)

func newCompactor(t *testing.T, maxVersions int) *impl.FilevaultVersionCompactor {
	t.Helper()
	c := impl.NewFilevaultVersionCompactor(maxVersions)
	if c == nil {
		t.Fatalf("NewFilevaultVersionCompactor returned nil")
	}
	return c
}

func mustAddVersion(t *testing.T, c *impl.FilevaultVersionCompactor, id, content string) impl.Version {
	t.Helper()
	version, err := c.AddVersion(id, content)
	if err != nil {
		t.Fatalf("AddVersion(%q) failed: %v", id, err)
	}
	return version
}

func mustPlan(t *testing.T, c *impl.FilevaultVersionCompactor, ids ...string) impl.CompactionPlan {
	t.Helper()
	plan, err := c.PlanCompaction(ids)
	if err != nil {
		t.Fatalf("PlanCompaction(%v) failed: %v", ids, err)
	}
	return plan
}

func mustCompact(t *testing.T, c *impl.FilevaultVersionCompactor, plan impl.CompactionPlan) impl.CompactionResult {
	t.Helper()
	result, err := c.Compact(plan)
	if err != nil {
		t.Fatalf("Compact(%q) failed: %v", plan.ID, err)
	}
	return result
}

func mustResolve(t *testing.T, c *impl.FilevaultVersionCompactor, id string) impl.ResolveResult {
	t.Helper()
	resolved, err := c.ResolveOldVersion(id)
	if err != nil {
		t.Fatalf("ResolveOldVersion(%q) failed: %v", id, err)
	}
	return resolved
}

func mustDiff(t *testing.T, c *impl.FilevaultVersionCompactor, id string) impl.DiffSummary {
	t.Helper()
	diff, err := c.DiffSummary(id)
	if err != nil {
		t.Fatalf("DiffSummary(%q) failed: %v", id, err)
	}
	return diff
}

func hasString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestCompactMergesVersionsIntoBaseline(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	plan := mustPlan(t, c, "v1", "v2", "v3")
	if len(plan.Versions) != 3 || plan.BaselineID == "" {
		t.Fatalf("plan = %+v, want three candidates and a baseline id", plan)
	}
	result := mustCompact(t, c, plan)
	if result.Total != 3 || result.BaselineID != plan.BaselineID {
		t.Fatalf("result = %+v, want three compacted into %q", result, plan.BaselineID)
	}
	list := c.ListCompacted()
	if len(list) != 3 {
		t.Fatalf("compacted count = %d, want 3", len(list))
	}
	for i, want := range []string{"v1", "v2", "v3"} {
		if list[i].OldVersionID != want || list[i].BaselineID != plan.BaselineID {
			t.Fatalf("compacted[%d] = %+v, want %q mapped to %q", i, list[i], want, plan.BaselineID)
		}
	}
	resolved := mustResolve(t, c, "v1")
	if resolved.View != impl.ViewCompacted || resolved.BaselineID != plan.BaselineID {
		t.Fatalf("resolved v1 = %+v, want compacted view on %q", resolved, plan.BaselineID)
	}
	if !strings.Contains(resolved.Content, "b=1") {
		t.Fatalf("resolved content = %q, want the old b value", resolved.Content)
	}
}

func TestResolveActiveVersionOriginalView(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	resolved := mustResolve(t, c, "v1")
	if resolved.View != impl.ViewOriginal || resolved.BaselineID != "" {
		t.Fatalf("resolved = %+v, want original view without a baseline", resolved)
	}
	if !strings.Contains(resolved.Content, "b=1") {
		t.Fatalf("resolved content = %q, want the stored content", resolved.Content)
	}
}

func TestPinnedVersionExcludedFromPlan(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	if err := c.PinVersion("v2"); err != nil {
		t.Fatalf("PinVersion failed: %v", err)
	}
	plan := mustPlan(t, c, "v1", "v2", "v3")
	if len(plan.Versions) != 2 || !hasString(plan.Versions, "v1") || !hasString(plan.Versions, "v3") {
		t.Fatalf("plan candidates = %v, want v1 and v3 only", plan.Versions)
	}
	mustCompact(t, c, plan)
	for _, version := range c.Versions() {
		if version.ID == "v2" && version.Compacted {
			t.Fatalf("pinned version v2 was compacted")
		}
	}
	if resolved := mustResolve(t, c, "v2"); resolved.View != impl.ViewOriginal {
		t.Fatalf("resolved v2 = %+v, want original view", resolved)
	}
	if list := c.ListCompacted(); len(list) != 2 {
		t.Fatalf("compacted count = %d, want 2", len(list))
	}
}

func TestReferencedVersionExcludedFromPlan(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	if err := c.AddReference("v2", "legal-hold"); err != nil {
		t.Fatalf("AddReference failed: %v", err)
	}
	plan := mustPlan(t, c, "v1", "v2", "v3")
	if len(plan.Versions) != 2 || hasString(plan.Versions, "v2") {
		t.Fatalf("plan candidates = %v, want v2 excluded", plan.Versions)
	}
	mustCompact(t, c, plan)
	if resolved := mustResolve(t, c, "v2"); resolved.View != impl.ViewOriginal {
		t.Fatalf("referenced version resolved = %+v, want original view", resolved)
	}
}

func TestPlanRejectsTooManyVersions(t *testing.T) {
	c := newCompactor(t, 2)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	if _, err := c.PlanCompaction([]string{"v1", "v2", "v3"}); !errors.Is(err, impl.ErrTooManyVersions) {
		t.Fatalf("too many versions error = %v, want ErrTooManyVersions", err)
	}
}

func TestPlanRejectsTooFewAfterExclusion(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	if err := c.PinVersion("v2"); err != nil {
		t.Fatalf("PinVersion v2 failed: %v", err)
	}
	if err := c.PinVersion("v3"); err != nil {
		t.Fatalf("PinVersion v3 failed: %v", err)
	}
	if _, err := c.PlanCompaction([]string{"v1", "v2", "v3"}); !errors.Is(err, impl.ErrTooFewVersions) {
		t.Fatalf("too few candidates error = %v, want ErrTooFewVersions", err)
	}
}

func TestPlanRejectsNonContiguousInput(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	if _, err := c.PlanCompaction([]string{"v1", "v3"}); !errors.Is(err, impl.ErrNotContiguous) {
		t.Fatalf("non-contiguous plan error = %v, want ErrNotContiguous", err)
	}
}

func TestPlanRejectsCompactedVersion(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	plan := mustPlan(t, c, "v1", "v2")
	mustCompact(t, c, plan)
	if _, err := c.PlanCompaction([]string{"v1", "v2"}); !errors.Is(err, impl.ErrVersionCompacted) {
		t.Fatalf("plan over compacted versions error = %v, want ErrVersionCompacted", err)
	}
}

func TestAbortCompactionKeepsVersionsActive(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	plan := mustPlan(t, c, "v1", "v2")
	if err := c.AbortCompaction(plan.ID); err != nil {
		t.Fatalf("AbortCompaction failed: %v", err)
	}
	if _, err := c.Compact(plan); !errors.Is(err, impl.ErrPlanClosed) {
		t.Fatalf("compact after abort error = %v, want ErrPlanClosed", err)
	}
	if resolved := mustResolve(t, c, "v1"); resolved.View != impl.ViewOriginal {
		t.Fatalf("resolved v1 = %+v, want original view after abort", resolved)
	}
}

func TestDiffSummaryReportsChangedKeys(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	plan := mustPlan(t, c, "v1", "v2", "v3")
	mustCompact(t, c, plan)
	first := mustDiff(t, c, "v1")
	if len(first.ChangedKeys) != 1 || first.ChangedKeys[0] != "b" {
		t.Fatalf("changed keys of v1 = %v, want [b]", first.ChangedKeys)
	}
	if len(first.AddedKeys) != 1 || first.AddedKeys[0] != "c" {
		t.Fatalf("added keys of v1 = %v, want [c]", first.AddedKeys)
	}
	if len(first.RemovedKeys) != 0 {
		t.Fatalf("removed keys of v1 = %v, want none", first.RemovedKeys)
	}
	second := mustDiff(t, c, "v2")
	if len(second.ChangedKeys) != 0 {
		t.Fatalf("changed keys of v2 = %v, want none", second.ChangedKeys)
	}
	if len(second.AddedKeys) != 1 || second.AddedKeys[0] != "c" {
		t.Fatalf("added keys of v2 = %v, want [c]", second.AddedKeys)
	}
	if second.BaselineID != plan.BaselineID {
		t.Fatalf("baseline = %q, want %q", second.BaselineID, plan.BaselineID)
	}
}

func TestDiffSummaryOnActiveVersionRejected(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	if _, err := c.DiffSummary("v1"); !errors.Is(err, impl.ErrVersionNotCompacted) {
		t.Fatalf("diff of active version error = %v, want ErrVersionNotCompacted", err)
	}
}

func TestAddVersionAfterCompactionIsIndependent(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	plan := mustPlan(t, c, "v1", "v2", "v3")
	mustCompact(t, c, plan)
	fresh := mustAddVersion(t, c, "v4", "a=9\nb=9")
	if fresh.Compacted {
		t.Fatalf("new version = %+v, want not compacted", fresh)
	}
	if list := c.ListCompacted(); len(list) != 3 {
		t.Fatalf("compacted count = %d, want 3", len(list))
	}
	if versions := c.Versions(); len(versions) != 5 {
		t.Fatalf("version count = %d, want 5 (three old, one baseline, one new)", len(versions))
	}
	if resolved := mustResolve(t, c, "v4"); resolved.View != impl.ViewOriginal {
		t.Fatalf("resolved v4 = %+v, want original view", resolved)
	}
}

func TestUnknownVersionRejected(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	if _, err := c.ResolveOldVersion("ghost"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("resolve unknown version error = %v, want ErrVersionNotFound", err)
	}
	if err := c.AddReference("ghost", "ref-1"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("reference unknown version error = %v, want ErrVersionNotFound", err)
	}
	if err := c.PinVersion("ghost"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("pin unknown version error = %v, want ErrVersionNotFound", err)
	}
}

func TestConcurrentResolveDuringCompaction(t *testing.T) {
	c := newCompactor(t, 10)
	mustAddVersion(t, c, "v1", contentV1)
	mustAddVersion(t, c, "v2", contentV2)
	mustAddVersion(t, c, "v3", contentV3)
	plan := mustPlan(t, c, "v1", "v2", "v3")
	const readers = 4
	var wg sync.WaitGroup
	failures := make(chan error, readers)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for round := 0; round < 50; round++ {
				resolved, err := c.ResolveOldVersion("v1")
				if err != nil {
					failures <- err
					return
				}
				if resolved.View != impl.ViewOriginal && resolved.View != impl.ViewCompacted {
					failures <- fmt.Errorf("unexpected view %q", resolved.View)
					return
				}
				if !strings.Contains(resolved.Content, "b=1") {
					failures <- fmt.Errorf("content %q does not carry the old b value", resolved.Content)
					return
				}
			}
		}()
	}
	mustCompact(t, c, plan)
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent resolve failed: %v", err)
	}
	if list := c.ListCompacted(); len(list) != 3 {
		t.Fatalf("compacted count = %d, want 3", len(list))
	}
}

func TestCompactUnknownPlanRejected(t *testing.T) {
	c := newCompactor(t, 10)
	if _, err := c.Compact(impl.CompactionPlan{ID: "plan-ghost"}); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan error = %v, want ErrPlanNotFound", err)
	}
}
