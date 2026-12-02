package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-billing-01"
)

const floatEpsilon = 1e-9

func standardTiers() []impl.Tier {
	return []impl.Tier{
		{Code: "t1", UpTo: 100, UnitPrice: 1.0},
		{Code: "t2", UpTo: 300, UnitPrice: 0.8},
		{Code: "t3", UpTo: -1, UnitPrice: 0.5},
	}
}

func mustPool(t *testing.T) *impl.SharedTierPool {
	t.Helper()
	pool, err := impl.NewTierPool(standardTiers())
	if err != nil {
		t.Fatalf("NewTierPool failed: %v", err)
	}
	return pool
}

func mustAttach(t *testing.T, pool *impl.SharedTierPool, accountID string) impl.SubaccountUsage {
	t.Helper()
	usage, err := pool.AttachAccount(accountID)
	if err != nil {
		t.Fatalf("AttachAccount(%q) failed: %v", accountID, err)
	}
	return usage
}

func mustRecord(t *testing.T, pool *impl.SharedTierPool, accountID string, units int64) int64 {
	t.Helper()
	total, err := pool.RecordUsage(accountID, units)
	if err != nil {
		t.Fatalf("RecordUsage(%q, %d) failed: %v", accountID, units, err)
	}
	return total
}

func closeTo(got, want float64) bool {
	return math.Abs(got-want) < floatEpsilon
}

func TestNewTierPoolRejectsUnorderedBounds(t *testing.T) {
	tiers := []impl.Tier{
		{Code: "t1", UpTo: 100, UnitPrice: 1.0},
		{Code: "t2", UpTo: 100, UnitPrice: 0.8},
		{Code: "t3", UpTo: -1, UnitPrice: 0.5},
	}
	if _, err := impl.NewTierPool(tiers); !errors.Is(err, impl.ErrInvalidTierBound) {
		t.Fatalf("unordered tier bounds error = %v, want ErrInvalidTierBound", err)
	}
}

func TestNewTierPoolRejectsNegativeUnitPrice(t *testing.T) {
	tiers := []impl.Tier{
		{Code: "t1", UpTo: 100, UnitPrice: -0.5},
		{Code: "t2", UpTo: -1, UnitPrice: 0.5},
	}
	if _, err := impl.NewTierPool(tiers); !errors.Is(err, impl.ErrInvalidUnitPrice) {
		t.Fatalf("negative unit price error = %v, want ErrInvalidUnitPrice", err)
	}
}

func TestAttachAccountRejectsDuplicate(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	if _, err := pool.AttachAccount("acct-a"); !errors.Is(err, impl.ErrAccountExists) {
		t.Fatalf("duplicate attach error = %v, want ErrAccountExists", err)
	}
}

func TestDetachAccountRejectsUnknownAccount(t *testing.T) {
	pool := mustPool(t)
	if _, err := pool.DetachAccount("acct-missing"); !errors.Is(err, impl.ErrAccountNotFound) {
		t.Fatalf("detach unknown account error = %v, want ErrAccountNotFound", err)
	}
}

func TestRecordUsageRejectsDetachedAccount(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	if _, err := pool.DetachAccount("acct-a"); err != nil {
		t.Fatalf("DetachAccount failed: %v", err)
	}
	if _, err := pool.RecordUsage("acct-a", 5); !errors.Is(err, impl.ErrAccountNotActive) {
		t.Fatalf("usage for detached account error = %v, want ErrAccountNotActive", err)
	}
}

func TestRecordUsageRejectsNonPositiveUnits(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	if _, err := pool.RecordUsage("acct-a", 0); !errors.Is(err, impl.ErrInvalidUnits) {
		t.Fatalf("zero usage error = %v, want ErrInvalidUnits", err)
	}
	if _, err := pool.RecordUsage("acct-a", -4); !errors.Is(err, impl.ErrInvalidUnits) {
		t.Fatalf("negative usage error = %v, want ErrInvalidUnits", err)
	}
}

func TestPoolTotalSumsAttachedAccounts(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustAttach(t, pool, "acct-b")
	mustRecord(t, pool, "acct-a", 60)
	total := mustRecord(t, pool, "acct-b", 50)
	if total != 110 || pool.PoolTotal() != 110 {
		t.Fatalf("pool total = %d and PoolTotal = %d, want 110", total, pool.PoolTotal())
	}
}

func TestEvaluateTiersUsesSharedTotal(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustAttach(t, pool, "acct-b")
	mustRecord(t, pool, "acct-a", 60)
	mustRecord(t, pool, "acct-b", 50)
	evaluation, err := pool.EvaluateTiers()
	if err != nil {
		t.Fatalf("EvaluateTiers failed: %v", err)
	}
	if evaluation.PoolTotal != 110 || evaluation.TierIndex != 1 || evaluation.TierCode != "t2" {
		t.Fatalf("evaluation = %+v, want shared total 110 in tier t2", evaluation)
	}
	if evaluation.Remaining != 190 {
		t.Fatalf("remaining to next tier = %d, want 190", evaluation.Remaining)
	}
}

func TestMidMonthAttachKeepsPoolTotal(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 60)
	before, err := pool.EvaluateTiers()
	if err != nil {
		t.Fatalf("EvaluateTiers before attach failed: %v", err)
	}
	joined := mustAttach(t, pool, "acct-b")
	if !joined.Attached || joined.Units != 0 {
		t.Fatalf("joined account = %+v, want attached with zero usage", joined)
	}
	if pool.PoolTotal() != 60 {
		t.Fatalf("pool total after attach = %d, want 60", pool.PoolTotal())
	}
	after, err := pool.EvaluateTiers()
	if err != nil {
		t.Fatalf("EvaluateTiers after attach failed: %v", err)
	}
	if after.TierIndex != before.TierIndex || after.PoolTotal != before.PoolTotal {
		t.Fatalf("tier after attach = %+v, want unchanged %+v", after, before)
	}
}

func TestPriceSegmentSplitsAcrossTierBoundary(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 80)
	segments, err := pool.PriceSegment(50)
	if err != nil {
		t.Fatalf("PriceSegment failed: %v", err)
	}
	if len(segments) != 2 {
		t.Fatalf("segment count = %d, want 2: %+v", len(segments), segments)
	}
	if segments[0].TierCode != "t1" || segments[0].Units != 20 || !closeTo(segments[0].Amount, 20) {
		t.Fatalf("first segment = %+v, want 20 units in t1 worth 20", segments[0])
	}
	if segments[1].TierCode != "t2" || segments[1].Units != 30 || !closeTo(segments[1].Amount, 24) {
		t.Fatalf("second segment = %+v, want 30 units in t2 worth 24", segments[1])
	}
}

func TestSettleSameFingerprintReturnsSameAmount(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustAttach(t, pool, "acct-b")
	mustRecord(t, pool, "acct-a", 60)
	mustRecord(t, pool, "acct-b", 50)
	first, err := pool.Settle("fp-2026-11")
	if err != nil {
		t.Fatalf("Settle failed: %v", err)
	}
	if first.PoolTotal != 110 || !closeTo(first.Amount, 108) || len(first.Segments) != 2 {
		t.Fatalf("settlement = %+v, want total 110, amount 108 over 2 segments", first)
	}
	second, err := pool.Settle("fp-2026-11")
	if err != nil {
		t.Fatalf("replayed Settle failed: %v", err)
	}
	if !closeTo(second.Amount, first.Amount) || len(second.Segments) != len(first.Segments) {
		t.Fatalf("replayed settlement = %+v, want unchanged %+v", second, first)
	}
}

func TestSettleRejectsEmptyFingerprint(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 10)
	if _, err := pool.Settle(""); !errors.Is(err, impl.ErrInvalidFingerprint) {
		t.Fatalf("empty fingerprint error = %v, want ErrInvalidFingerprint", err)
	}
}

func TestClosePeriodThenReplayMatches(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustAttach(t, pool, "acct-b")
	mustRecord(t, pool, "acct-a", 60)
	mustRecord(t, pool, "acct-b", 50)
	sealed, err := pool.ClosePeriod("2026-11", "fp-close")
	if err != nil {
		t.Fatalf("ClosePeriod failed: %v", err)
	}
	if !sealed.Sealed || sealed.PeriodID != "2026-11" || !closeTo(sealed.Amount, 108) {
		t.Fatalf("sealed period = %+v, want sealed 2026-11 worth 108", sealed)
	}
	replayed, err := pool.ReplaySettlement("2026-11", "fp-close")
	if err != nil {
		t.Fatalf("ReplaySettlement failed: %v", err)
	}
	if !closeTo(replayed.Amount, sealed.Amount) || replayed.PoolTotal != sealed.PoolTotal {
		t.Fatalf("replayed period = %+v, want unchanged %+v", replayed, sealed)
	}
	if _, err := pool.ClosePeriod("2026-11", "fp-other"); !errors.Is(err, impl.ErrPeriodExists) {
		t.Fatalf("second close error = %v, want ErrPeriodExists", err)
	}
}

func TestReplaySettlementRejectsMismatchedFingerprint(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	mustRecord(t, pool, "acct-a", 20)
	if _, err := pool.ClosePeriod("2026-11", "fp-close"); err != nil {
		t.Fatalf("ClosePeriod failed: %v", err)
	}
	if _, err := pool.ReplaySettlement("2026-11", "fp-other"); !errors.Is(err, impl.ErrFingerprintMismatch) {
		t.Fatalf("mismatched replay error = %v, want ErrFingerprintMismatch", err)
	}
	if _, err := pool.ReplaySettlement("2026-12", "fp-close"); !errors.Is(err, impl.ErrPeriodNotFound) {
		t.Fatalf("unknown period replay error = %v, want ErrPeriodNotFound", err)
	}
}

func TestConcurrentRecordUsageSumsToTotal(t *testing.T) {
	pool := mustPool(t)
	mustAttach(t, pool, "acct-a")
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := pool.RecordUsage("acct-a", 10); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent RecordUsage failed: %v", err)
	}
	if pool.PoolTotal() != 100 {
		t.Fatalf("pool total = %d, want 100", pool.PoolTotal())
	}
}
