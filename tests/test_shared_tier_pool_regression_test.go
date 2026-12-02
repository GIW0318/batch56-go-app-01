package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-billing-01"
)

func TestNewTierPoolRequiresOpenLastTier(t *testing.T) {
	tiers := []impl.Tier{
		{Code: "t1", UpTo: 100, UnitPrice: 1},
		{Code: "t2", UpTo: 300, UnitPrice: 0.8},
	}
	if _, err := impl.NewTierPool(tiers); !errors.Is(err, impl.ErrInvalidTierBound) {
		t.Fatalf("closed final tier error = %v, want ErrInvalidTierBound", err)
	}
}

func TestTiersReturnsSnapshot(t *testing.T) {
	pool := mustPool(t)
	got := pool.Tiers()
	got[0].UnitPrice = 99
	if pool.Tiers()[0].UnitPrice != 1 {
		t.Fatal("Tiers returned internal storage")
	}
}

func TestAccountJoinSequenceOnlyAppends(t *testing.T) {
	pool := mustPool(t)
	first := mustAttach(t, pool, "acct-a")
	second := mustAttach(t, pool, "acct-b")
	if first.JoinedSeq != 1 || second.JoinedSeq != 2 {
		t.Fatalf("join sequence = %d, %d; want 1, 2", first.JoinedSeq, second.JoinedSeq)
	}
}

func TestUsageAtTierBoundaryStartsNextTier(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 100)
	evaluation, err := pool.EvaluateTiers()
	if err != nil {
		t.Fatalf("EvaluateTiers failed: %v", err)
	}
	if evaluation.TierIndex != 0 || evaluation.Remaining != 0 {
		t.Fatalf("evaluation at boundary = %+v, want tier 0 complete", evaluation)
	}
	segments, err := pool.PriceSegment(10)
	if err != nil {
		t.Fatalf("PriceSegment failed: %v", err)
	}
	if len(segments) != 1 || segments[0].TierCode != "t2" || segments[0].Units != 10 {
		t.Fatalf("boundary price = %+v, want 10 units in t2", segments)
	}
}

func TestDetachKeepsHistoricalUsageAndTier(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 150)
	detached, err := pool.DetachAccount("acct-a")
	if err != nil {
		t.Fatalf("DetachAccount failed: %v", err)
	}
	if detached.Attached || detached.Units != 150 {
		t.Fatalf("detached account = %+v, want inactive with 150 units", detached)
	}
	before := pool.PoolTotal()
	first := mustAttach(t, pool, "acct-b")
	after, err := pool.EvaluateTiers()
	if err != nil {
		t.Fatalf("EvaluateTiers failed: %v", err)
	}
	if pool.PoolTotal() != before || first.Units != 0 || after.TierIndex != 1 || after.PoolTotal != 150 {
		t.Fatalf("mid-month join changed pool: account=%+v evaluation=%+v total=%d", first, after, pool.PoolTotal())
	}
}

func TestReverseUsageCannotCrossRecordedAmount(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 20)
	if _, err := pool.ReverseUsage("acct-a", 21); !errors.Is(err, impl.ErrReverseExceeds) {
		t.Fatalf("over reverse error = %v, want ErrReverseExceeds", err)
	}
	total, err := pool.ReverseUsage("acct-a", 20)
	if err != nil {
		t.Fatalf("ReverseUsage failed: %v", err)
	}
	if total != 0 || pool.PoolTotal() != 0 {
		t.Fatalf("pool after reverse = %d, want 0", pool.PoolTotal())
	}
}

func TestReverseDoesNotPullTierBackWithinPeriod(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 110)
	if _, err := pool.ReverseUsage("acct-a", 30); err != nil {
		t.Fatalf("ReverseUsage failed: %v", err)
	}
	evaluation, err := pool.EvaluateTiers()
	if err != nil {
		t.Fatalf("EvaluateTiers failed: %v", err)
	}
	if evaluation.PoolTotal != 80 || evaluation.TierIndex != 1 || evaluation.TierCode != "t2" {
		t.Fatalf("evaluation after reverse = %+v, want total 80 but tier t2 retained", evaluation)
	}
}

func TestSettleCacheFreezesFirstSegmentsAndAmount(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 10)
	first, err := pool.Settle("fp")
	if err != nil {
		t.Fatalf("Settle failed: %v", err)
	}
	mustRecord(t, pool, "acct-a", 40)
	second, err := pool.Settle("fp")
	if err != nil {
		t.Fatalf("cached Settle failed: %v", err)
	}
	if second.PoolTotal != 10 || second.Amount != first.Amount || len(second.Segments) != 1 {
		t.Fatalf("cached settlement = %+v, want first result %+v", second, first)
	}
}

func TestClosePeriodBlocksWritesAndKeepsAllocationSnapshot(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 100)
	if _, err := pool.ClosePeriod("2026-11", "fp"); err != nil {
		t.Fatalf("ClosePeriod failed: %v", err)
	}
	if _, err := pool.RecordUsage("acct-a", 1); !errors.Is(err, impl.ErrPeriodSealed) {
		t.Fatalf("post-close usage error = %v, want ErrPeriodSealed", err)
	}
	if _, err := pool.ReverseUsage("acct-a", 1); !errors.Is(err, impl.ErrPeriodSealed) {
		t.Fatalf("post-close reverse error = %v, want ErrPeriodSealed", err)
	}
	joined := mustAttach(t, pool, "acct-b")
	if joined.Units != 0 {
		t.Fatalf("post-close join = %+v, want zero usage", joined)
	}
	allocations := pool.Allocation("2026-11")
	if len(allocations) != 1 || allocations[0].AccountID != "acct-a" {
		t.Fatalf("sealed allocations = %+v, want only acct-a", allocations)
	}
}

func TestAllocationExcludesExitedAccountAndLeavesCommonDifference(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustAttach(t, pool, "acct-b")
	mustAttach(t, pool, "acct-c")
	mustRecord(t, pool, "acct-a", 120)
	mustRecord(t, pool, "acct-b", 80)
	mustRecord(t, pool, "acct-c", 30)
	if _, err := pool.DetachAccount("acct-c"); err != nil {
		t.Fatalf("DetachAccount failed: %v", err)
	}
	sealed, err := pool.ClosePeriod("2026-11", "fp")
	if err != nil {
		t.Fatalf("ClosePeriod failed: %v", err)
	}
	allocations := pool.Allocation("2026-11")
	if len(allocations) != 2 {
		t.Fatalf("allocations = %+v, want two active accounts", allocations)
	}
	var allocatedTotal float64
	var allocatedUnits int64
	for _, allocation := range allocations {
		allocatedTotal += allocation.Amount
		allocatedUnits += allocation.Units
	}
	commonDifference := sealed.Amount - allocatedTotal
	if allocatedUnits != 200 || !closeTo(allocatedTotal, 180) || !closeTo(commonDifference, 24) {
		t.Fatalf("allocation units=%d amount=%.8f common=%.8f, want 200, 180, 24", allocatedUnits, allocatedTotal, commonDifference)
	}
}

func TestConcurrentRecordAndReverseKeepSharedTotalConsistent(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := pool.RecordUsage("acct-a", 2); err != nil {
				t.Errorf("RecordUsage failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if _, err := pool.ReverseUsage("acct-a", 15); err != nil {
		t.Fatalf("ReverseUsage failed: %v", err)
	}
	if pool.PoolTotal() != 45 {
		t.Fatalf("pool total = %d, want 45", pool.PoolTotal())
	}
}
