package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-billing-06"
)

var (
	jan10 = time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	jan20 = time.Date(2026, 1, 20, 9, 0, 0, 0, time.UTC)
	nov5  = time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	nov21 = time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	dec5  = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
)

func newBillingBook(t *testing.T) *impl.AllowanceOverageSplit {
	t.Helper()
	b := impl.NewAllowanceBook()
	if err := b.SetPriceVersion("v1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 5); err != nil {
		t.Fatalf("SetPriceVersion(v1): %v", err)
	}
	return b
}

func TestOpenPoolRejectsDuplicate(t *testing.T) {
	b := impl.NewAllowanceBook()
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 10, 20); err != nil {
		t.Fatalf("OpenMonthlyPool(first): %v", err)
	}
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 0, 0); !errors.Is(err, impl.ErrPoolExists) {
		t.Fatalf("want ErrPoolExists, got %v", err)
	}
}

func TestOpenPoolRejectsNegativeAmounts(t *testing.T) {
	b := impl.NewAllowanceBook()
	if err := b.OpenMonthlyPool("acct-1", "2026-01", -1, 10); !errors.Is(err, impl.ErrNegativeAllowance) {
		t.Fatalf("want ErrNegativeAllowance, got %v", err)
	}
}

func TestConsumeDeductsGiftBeforePaid(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 100, 200); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	result, err := b.ConsumeAllowance("acct-1", "2026-01", 150, jan10)
	if err != nil {
		t.Fatalf("ConsumeAllowance: %v", err)
	}
	if result.PoolUsed != 150 || result.OverageUnits != 0 {
		t.Fatalf("result = %+v, want pool used 150 and no overage", result)
	}
	gift, paid, err := b.RemainingBySource("acct-1", "2026-01")
	if err != nil {
		t.Fatalf("RemainingBySource: %v", err)
	}
	if gift != 0 || paid != 150 {
		t.Fatalf("remaining gift=%d paid=%d, want gift 0 paid 150", gift, paid)
	}
}

func TestConsumeChargesOverageAfterPoolEmpty(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 10, 10); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	result, err := b.ConsumeAllowance("acct-1", "2026-01", 30, jan10)
	if err != nil {
		t.Fatalf("ConsumeAllowance: %v", err)
	}
	if result.PoolUsed != 20 {
		t.Fatalf("pool used = %d, want 20", result.PoolUsed)
	}
	if result.OverageUnits != 10 {
		t.Fatalf("overage units = %d, want 10", result.OverageUnits)
	}
	if result.OverageAmount != 50 {
		t.Fatalf("overage amount = %d, want 50", result.OverageAmount)
	}
}

func TestOveragePricedAtUsageTime(t *testing.T) {
	b := impl.NewAllowanceBook()
	if err := b.SetPriceVersion("v1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 3); err != nil {
		t.Fatalf("SetPriceVersion(v1): %v", err)
	}
	if err := b.SetPriceVersion("v2", time.Date(2026, 1, 16, 0, 0, 0, 0, time.UTC), 7); err != nil {
		t.Fatalf("SetPriceVersion(v2): %v", err)
	}
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 0, 0); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	first, err := b.ConsumeAllowance("acct-1", "2026-01", 10, jan10)
	if err != nil {
		t.Fatalf("ConsumeAllowance(jan10): %v", err)
	}
	if first.OverageAmount != 30 || first.PriceVersion != "v1" {
		t.Fatalf("first overage = %+v, want amount 30 on v1", first)
	}
	second, err := b.ConsumeAllowance("acct-1", "2026-01", 10, jan20)
	if err != nil {
		t.Fatalf("ConsumeAllowance(jan20): %v", err)
	}
	if second.OverageAmount != 70 || second.PriceVersion != "v2" {
		t.Fatalf("second overage = %+v, want amount 70 on v2", second)
	}
	total, err := b.OverageTotal("acct-1", "2026-01")
	if err != nil {
		t.Fatalf("OverageTotal: %v", err)
	}
	if total != 100 {
		t.Fatalf("overage total = %d, want 100", total)
	}
}

func TestUnusedAllowanceDoesNotRollOver(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-11", 100, 0); err != nil {
		t.Fatalf("OpenMonthlyPool(nov): %v", err)
	}
	if _, err := b.ConsumeAllowance("acct-1", "2026-11", 40, nov5); err != nil {
		t.Fatalf("ConsumeAllowance(nov): %v", err)
	}
	if err := b.OpenMonthlyPool("acct-1", "2026-12", 0, 0); err != nil {
		t.Fatalf("OpenMonthlyPool(dec): %v", err)
	}
	gift, paid, err := b.RemainingBySource("acct-1", "2026-12")
	if err != nil {
		t.Fatalf("RemainingBySource(dec): %v", err)
	}
	if gift != 0 || paid != 0 {
		t.Fatalf("december remaining gift=%d paid=%d, want zero", gift, paid)
	}
	result, err := b.ConsumeAllowance("acct-1", "2026-12", 10, dec5)
	if err != nil {
		t.Fatalf("ConsumeAllowance(dec): %v", err)
	}
	if result.OverageUnits != 10 {
		t.Fatalf("december overage units = %d, want 10", result.OverageUnits)
	}
}

func TestRemainingBySourceReportsEachBucket(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 50, 50); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	if _, err := b.ConsumeAllowance("acct-1", "2026-01", 70, jan10); err != nil {
		t.Fatalf("ConsumeAllowance: %v", err)
	}
	gift, paid, err := b.RemainingBySource("acct-1", "2026-01")
	if err != nil {
		t.Fatalf("RemainingBySource: %v", err)
	}
	if gift != 0 || paid != 30 {
		t.Fatalf("remaining gift=%d paid=%d, want gift 0 paid 30", gift, paid)
	}
}

func TestExpireUnusedReturnsUnusedAndCloses(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 20, 30); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	if _, err := b.ConsumeAllowance("acct-1", "2026-01", 10, jan10); err != nil {
		t.Fatalf("ConsumeAllowance: %v", err)
	}
	expired, err := b.ExpireUnused("acct-1", "2026-01")
	if err != nil {
		t.Fatalf("ExpireUnused: %v", err)
	}
	if expired != 40 {
		t.Fatalf("expired allowance = %d, want 40", expired)
	}
	gift, paid, err := b.RemainingBySource("acct-1", "2026-01")
	if err != nil {
		t.Fatalf("RemainingBySource: %v", err)
	}
	if gift != 0 || paid != 0 {
		t.Fatalf("remaining after expiry gift=%d paid=%d, want zero", gift, paid)
	}
	if _, err := b.ConsumeAllowance("acct-1", "2026-01", 1, jan20); !errors.Is(err, impl.ErrPoolClosed) {
		t.Fatalf("want ErrPoolClosed, got %v", err)
	}
}

func TestSetPriceVersionRejectsDuplicateID(t *testing.T) {
	b := impl.NewAllowanceBook()
	if err := b.SetPriceVersion("v1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 5); err != nil {
		t.Fatalf("SetPriceVersion(first): %v", err)
	}
	if err := b.SetPriceVersion("v1", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 9); !errors.Is(err, impl.ErrPriceVersionExists) {
		t.Fatalf("want ErrPriceVersionExists, got %v", err)
	}
}

func TestPriceOverageUsesVersionAtTime(t *testing.T) {
	b := impl.NewAllowanceBook()
	if err := b.SetPriceVersion("v1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 3); err != nil {
		t.Fatalf("SetPriceVersion(v1): %v", err)
	}
	if err := b.SetPriceVersion("v2", time.Date(2026, 1, 16, 0, 0, 0, 0, time.UTC), 7); err != nil {
		t.Fatalf("SetPriceVersion(v2): %v", err)
	}
	if err := b.OpenMonthlyPool("acct-1", "2026-01", 0, 0); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	before, err := b.PriceOverage("acct-1", "2026-01", 100, jan10)
	if err != nil {
		t.Fatalf("PriceOverage(jan10): %v", err)
	}
	if before != 300 {
		t.Fatalf("overage price before switch = %d, want 300", before)
	}
	after, err := b.PriceOverage("acct-1", "2026-01", 100, jan20)
	if err != nil {
		t.Fatalf("PriceOverage(jan20): %v", err)
	}
	if after != 700 {
		t.Fatalf("overage price after switch = %d, want 700", after)
	}
}

func TestUpgradeProratesRemainingDays(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-11", 0, 0); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	added, err := b.UpgradeProrate("acct-1", "2026-11", 300, nov21)
	if err != nil {
		t.Fatalf("UpgradeProrate: %v", err)
	}
	if added != 100 {
		t.Fatalf("prorated addition = %d, want 100", added)
	}
	pool, ok := b.Pool("acct-1", "2026-11")
	if !ok {
		t.Fatalf("Pool(acct-1, 2026-11) not found")
	}
	if pool.Paid != 100 {
		t.Fatalf("paid allowance = %d, want 100", pool.Paid)
	}
}

func TestUpgradeDoesNotOffsetOverage(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-11", 0, 10); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	result, err := b.ConsumeAllowance("acct-1", "2026-11", 20, nov5)
	if err != nil {
		t.Fatalf("ConsumeAllowance: %v", err)
	}
	if result.OverageAmount != 50 {
		t.Fatalf("initial overage amount = %d, want 50", result.OverageAmount)
	}
	if _, err := b.UpgradeProrate("acct-1", "2026-11", 300, nov21); err != nil {
		t.Fatalf("UpgradeProrate: %v", err)
	}
	total, err := b.OverageTotal("acct-1", "2026-11")
	if err != nil {
		t.Fatalf("OverageTotal: %v", err)
	}
	if total != 50 {
		t.Fatalf("overage total after upgrade = %d, want 50", total)
	}
}

func TestDowngradeAppliesToNextPeriodPool(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-11", 0, 200); err != nil {
		t.Fatalf("OpenMonthlyPool(nov): %v", err)
	}
	if err := b.DowngradeNextPeriod("acct-1", "2026-11", "2026-12", 40); err != nil {
		t.Fatalf("DowngradeNextPeriod: %v", err)
	}
	if err := b.OpenMonthlyPool("acct-1", "2026-12", 0, 200); err != nil {
		t.Fatalf("OpenMonthlyPool(dec): %v", err)
	}
	pool, ok := b.Pool("acct-1", "2026-12")
	if !ok {
		t.Fatalf("Pool(acct-1, 2026-12) not found")
	}
	if pool.Paid != 40 {
		t.Fatalf("december paid allowance = %d, want 40", pool.Paid)
	}
}

func TestConcurrentConsumeNeverOversells(t *testing.T) {
	b := newBillingBook(t)
	if err := b.OpenMonthlyPool("acct-1", "2026-12", 50, 0); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.ConsumeAllowance("acct-1", "2026-12", 10, dec5)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent consume failed: %v", err)
		}
	}
	pool, ok := b.Pool("acct-1", "2026-12")
	if !ok {
		t.Fatalf("Pool(acct-1, 2026-12) not found")
	}
	if pool.GiftUsed != 50 {
		t.Fatalf("gift used = %d, want 50", pool.GiftUsed)
	}
	total, err := b.OverageTotal("acct-1", "2026-12")
	if err != nil {
		t.Fatalf("OverageTotal: %v", err)
	}
	if total != 150 {
		t.Fatalf("overage total = %d, want 150", total)
	}
}

func TestConsumeRejectsUnknownPool(t *testing.T) {
	b := newBillingBook(t)
	if _, err := b.ConsumeAllowance("acct-1", "2026-01", 5, jan10); !errors.Is(err, impl.ErrPoolNotFound) {
		t.Fatalf("want ErrPoolNotFound, got %v", err)
	}
}
