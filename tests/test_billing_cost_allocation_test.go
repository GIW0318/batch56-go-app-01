package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-billing-09"
)

func findShare(shares []impl.ProjectShare, projectID string) (impl.ProjectShare, bool) {
	for _, share := range shares {
		if share.ProjectID == projectID {
			return share, true
		}
	}
	return impl.ProjectShare{}, false
}

func sumProjectShares(shares []impl.ProjectShare) int64 {
	var total int64
	for _, share := range shares {
		if share.IsRoundingAdjustment {
			continue
		}
		total += share.AmountCents
	}
	return total
}

func TestNewCostPoolRejectsNonPositiveTotal(t *testing.T) {
	if _, err := impl.NewCostPool("pool-1", "2026-11", 0); !errors.Is(err, impl.ErrInvalidPool) {
		t.Fatalf("want ErrInvalidPool, got %v", err)
	}
}

func TestAddProjectRejectsDuplicateProject(t *testing.T) {
	c, err := impl.NewCostPool("pool-2", "2026-11", 10000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	if err := c.AddProject("proj-a", 10); err != nil {
		t.Fatalf("add proj-a: %v", err)
	}
	if err := c.AddProject("proj-a", 20); !errors.Is(err, impl.ErrDuplicateProject) {
		t.Fatalf("want ErrDuplicateProject, got %v", err)
	}
}

func TestAddProjectRejectsNonPositiveUsage(t *testing.T) {
	c, err := impl.NewCostPool("pool-3", "2026-11", 10000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	if err := c.AddProject("proj-a", 0); !errors.Is(err, impl.ErrInvalidUsage) {
		t.Fatalf("want ErrInvalidUsage, got %v", err)
	}
}

func TestWeightByUsageReturnsMeasuredUnits(t *testing.T) {
	c, err := impl.NewCostPool("pool-4", "2026-11", 10000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	for id, units := range map[string]int64{"proj-a": 30, "proj-b": 20, "proj-c": 50} {
		if err := c.AddProject(id, units); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	weights, err := c.WeightByUsage()
	if err != nil {
		t.Fatalf("weight by usage: %v", err)
	}
	if len(weights) != 3 {
		t.Fatalf("want 3 weights, got %d", len(weights))
	}
	for id, want := range map[string]int64{"proj-a": 30, "proj-b": 20, "proj-c": 50} {
		if weights[id] != want {
			t.Fatalf("weight %s = %d, want %d", id, weights[id], want)
		}
	}
}

func TestAllocateSplitsByUsageWeight(t *testing.T) {
	c, err := impl.NewCostPool("pool-5", "2026-11", 10000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	for id, units := range map[string]int64{"proj-a": 25, "proj-b": 25, "proj-c": 50} {
		if err := c.AddProject(id, units); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	shares, err := c.Allocate()
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	for id, want := range map[string]int64{"proj-a": 2500, "proj-b": 2500, "proj-c": 5000} {
		share, ok := findShare(shares, id)
		if !ok {
			t.Fatalf("missing share for %s", id)
		}
		if share.AmountCents != want {
			t.Fatalf("share %s = %d, want %d", id, share.AmountCents, want)
		}
	}
	if got := sumProjectShares(shares); got != 10000 {
		t.Fatalf("project shares sum = %d", got)
	}
	adjustment, ok := findShare(shares, impl.RoundingRowID)
	if !ok || !adjustment.IsRoundingAdjustment || adjustment.AmountCents != 0 {
		t.Fatalf("rounding adjustment row = %+v present=%v", adjustment, ok)
	}
}

func TestAllocatePutsRoundingDiffOnHeaviestProject(t *testing.T) {
	c, err := impl.NewCostPool("pool-6", "2026-11", 100)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	for id, units := range map[string]int64{"proj-a": 1, "proj-b": 1, "proj-c": 4} {
		if err := c.AddProject(id, units); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	shares, err := c.Allocate()
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if share, _ := findShare(shares, "proj-a"); share.AmountCents != 16 {
		t.Fatalf("proj-a = %d, want 16", share.AmountCents)
	}
	if share, _ := findShare(shares, "proj-b"); share.AmountCents != 16 {
		t.Fatalf("proj-b = %d, want 16", share.AmountCents)
	}
	if share, _ := findShare(shares, "proj-c"); share.AmountCents != 68 {
		t.Fatalf("proj-c = %d, want 68", share.AmountCents)
	}
	adjustment, ok := findShare(shares, impl.RoundingRowID)
	if !ok || adjustment.AmountCents != 2 {
		t.Fatalf("rounding adjustment = %+v present=%v", adjustment, ok)
	}
}

func TestAllocateKeepsGrandTotalExact(t *testing.T) {
	c, err := impl.NewCostPool("pool-7", "2026-11", 10001)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	for id, units := range map[string]int64{"proj-a": 7, "proj-b": 11, "proj-c": 13} {
		if err := c.AddProject(id, units); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	shares, err := c.Allocate()
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	for id, want := range map[string]int64{"proj-a": 2258, "proj-b": 3548, "proj-c": 4195} {
		share, ok := findShare(shares, id)
		if !ok {
			t.Fatalf("missing share for %s", id)
		}
		if share.AmountCents != want {
			t.Fatalf("share %s = %d, want %d", id, share.AmountCents, want)
		}
	}
	if got := sumProjectShares(shares); got != 10001 {
		t.Fatalf("project shares sum = %d", got)
	}
	adjustment, ok := findShare(shares, impl.RoundingRowID)
	if !ok || adjustment.AmountCents != 2 {
		t.Fatalf("rounding adjustment = %+v present=%v", adjustment, ok)
	}
}

func TestAllocateMarksPeriodAllocatedAndRejectsRerun(t *testing.T) {
	c, err := impl.NewCostPool("pool-8", "2026-11", 6000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	for id, units := range map[string]int64{"proj-a": 1, "proj-b": 2} {
		if err := c.AddProject(id, units); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	if _, err := c.Allocate(); err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if got := c.State(); got != impl.PoolAllocated {
		t.Fatalf("state = %s, want allocated", got)
	}
	if _, err := c.Allocate(); !errors.Is(err, impl.ErrAlreadyAllocated) {
		t.Fatalf("want ErrAlreadyAllocated, got %v", err)
	}
	if len(c.Shares()) == 0 {
		t.Fatalf("shares snapshot is empty")
	}
}

func TestApplyRoundingAdjustmentMovesShortfallToHeaviest(t *testing.T) {
	c, err := impl.NewCostPool("pool-9", "2026-11", 500)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	shares, err := c.ApplyRoundingAdjustment([]impl.ProjectShare{
		{ProjectID: "proj-a", Weight: 1, AmountCents: 100},
		{ProjectID: "proj-b", Weight: 3, AmountCents: 300},
	})
	if err != nil {
		t.Fatalf("apply rounding adjustment: %v", err)
	}
	if share, ok := findShare(shares, "proj-b"); !ok || share.AmountCents != 400 {
		t.Fatalf("proj-b = %+v present=%v, want 400", share, ok)
	}
	if share, ok := findShare(shares, "proj-a"); !ok || share.AmountCents != 100 {
		t.Fatalf("proj-a = %+v present=%v, want 100", share, ok)
	}
	adjustment, ok := findShare(shares, impl.RoundingRowID)
	if !ok || adjustment.AmountCents != 100 {
		t.Fatalf("rounding adjustment = %+v present=%v", adjustment, ok)
	}
	if got := sumProjectShares(shares); got != 500 {
		t.Fatalf("shares sum = %d, want 500", got)
	}
}

func TestApplyRoundingAdjustmentRejectsZeroTotalWeight(t *testing.T) {
	c, err := impl.NewCostPool("pool-10", "2026-11", 500)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	_, err = c.ApplyRoundingAdjustment([]impl.ProjectShare{
		{ProjectID: "proj-a", Weight: 0, AmountCents: 100},
		{ProjectID: "proj-b", Weight: 0, AmountCents: 400},
	})
	if !errors.Is(err, impl.ErrInvalidShares) {
		t.Fatalf("want ErrInvalidShares, got %v", err)
	}
}

func TestCloseProjectReallocatesNextPeriodOnly(t *testing.T) {
	c, err := impl.NewCostPool("pool-11", "2026-11", 12000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	for id, units := range map[string]int64{"proj-a": 1, "proj-b": 1, "proj-c": 2} {
		if err := c.AddProject(id, units); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	if _, err := c.Allocate(); err != nil {
		t.Fatalf("allocate november: %v", err)
	}
	if err := c.CloseProject("proj-b", "2026-12"); err != nil {
		t.Fatalf("close proj-b: %v", err)
	}
	shares, err := c.ReallocateRemaining("2026-12")
	if err != nil {
		t.Fatalf("reallocate december: %v", err)
	}
	if _, ok := findShare(shares, "proj-b"); ok {
		t.Fatalf("closed project still present in december shares")
	}
	if share, ok := findShare(shares, "proj-a"); !ok || share.AmountCents != 4000 {
		t.Fatalf("proj-a = %+v present=%v, want 4000", share, ok)
	}
	if share, ok := findShare(shares, "proj-c"); !ok || share.AmountCents != 8000 {
		t.Fatalf("proj-c = %+v present=%v, want 8000", share, ok)
	}
	if got := sumProjectShares(shares); got != 12000 {
		t.Fatalf("december shares sum = %d", got)
	}
}

func TestReallocateRemainingRejectedAfterSeal(t *testing.T) {
	c, err := impl.NewCostPool("pool-12", "2026-11", 9000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	if err := c.AddProject("proj-a", 5); err != nil {
		t.Fatalf("add proj-a: %v", err)
	}
	if _, err := c.Allocate(); err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if err := c.Seal(); err != nil {
		t.Fatalf("seal: %v", err)
	}
	if !c.Sealed("2026-11") {
		t.Fatalf("period 2026-11 must be sealed")
	}
	if _, err := c.ReallocateRemaining("2026-12"); !errors.Is(err, impl.ErrPeriodSealed) {
		t.Fatalf("want ErrPeriodSealed, got %v", err)
	}
}

func TestLockPeriodRuleBindsVersionPerPeriod(t *testing.T) {
	c, err := impl.NewCostPool("pool-13", "2026-11", 9000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	if err := c.LockPeriodRule("2026-11", "rule-v1"); err != nil {
		t.Fatalf("lock november rule: %v", err)
	}
	if got := c.RuleVersion("2026-11"); got != "rule-v1" {
		t.Fatalf("november rule = %q", got)
	}
	if err := c.LockPeriodRule("2026-11", "rule-v2"); !errors.Is(err, impl.ErrRuleLocked) {
		t.Fatalf("want ErrRuleLocked, got %v", err)
	}
	if err := c.LockPeriodRule("2026-12", "rule-v2"); err != nil {
		t.Fatalf("lock december rule: %v", err)
	}
	if got := c.RuleVersion("2026-12"); got != "rule-v2" {
		t.Fatalf("december rule = %q", got)
	}
}

func TestSealRequiresCompletedAllocation(t *testing.T) {
	c, err := impl.NewCostPool("pool-14", "2026-11", 7000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	if err := c.AddProject("proj-a", 4); err != nil {
		t.Fatalf("add proj-a: %v", err)
	}
	if err := c.Seal(); !errors.Is(err, impl.ErrNotAllocated) {
		t.Fatalf("want ErrNotAllocated, got %v", err)
	}
	if _, err := c.Allocate(); err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if err := c.Seal(); err != nil {
		t.Fatalf("seal: %v", err)
	}
	if got := c.State(); got != impl.PoolSealed {
		t.Fatalf("state = %s, want sealed", got)
	}
	if err := c.Seal(); !errors.Is(err, impl.ErrPeriodSealed) {
		t.Fatalf("want ErrPeriodSealed on second seal, got %v", err)
	}
}

func TestConcurrentAllocateHasSingleWinner(t *testing.T) {
	c, err := impl.NewCostPool("pool-15", "2026-11", 5000)
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	for id, units := range map[string]int64{"proj-a": 1, "proj-b": 4} {
		if err := c.AddProject(id, units); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	var mu sync.Mutex
	success, rejected := 0, 0
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Allocate()
			mu.Lock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrAlreadyAllocated):
				rejected++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if success != 1 || rejected != 7 {
		t.Fatalf("want 1 success and 7 rejections, got %d and %d", success, rejected)
	}
	if got := c.State(); got != impl.PoolAllocated {
		t.Fatalf("state = %s, want allocated", got)
	}
	if got := sumProjectShares(c.Shares()); got != 5000 {
		t.Fatalf("allocated shares sum = %d", got)
	}
}
