package extracheck

import (
	"testing"

	impl "gsb/batch56-go-app-filevault-05"
)

func mustAdd(t *testing.T, c *impl.FilevaultVersionCompactor, id, content string) impl.Version {
	t.Helper()
	v, err := c.AddVersion(id, content)
	if err != nil {
		t.Fatalf("AddVersion(%q): %v", id, err)
	}
	return v
}

func mustPlanPublic(t *testing.T, c *impl.FilevaultVersionCompactor, ids ...string) impl.CompactionPlan {
	t.Helper()
	plan, err := c.PlanCompaction(ids)
	if err != nil {
		t.Fatalf("PlanCompaction(%v): %v", ids, err)
	}
	return plan
}

func mustResolvePublic(t *testing.T, c *impl.FilevaultVersionCompactor, id string) impl.ResolveResult {
	t.Helper()
	res, err := c.ResolveOldVersion(id)
	if err != nil {
		t.Fatalf("ResolveOldVersion(%s): %v", id, err)
	}
	return res
}
