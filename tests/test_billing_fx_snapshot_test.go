package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-billing-05"
)

func usageRate() impl.Rate {
	return impl.Rate{Date: "2026-03-01", From: "EUR", To: "CNY", Value: 8, Source: "ECB", Version: 3}
}

func lockRate() impl.Rate {
	return impl.Rate{Date: "2026-03-31", From: "CNY", To: "USD", Value: 0.125, Source: "Treasury", Version: 7}
}

func TestRecordUsageStartsRecorded(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if state := ledger.UsageState("u1"); state != "recorded" {
		t.Fatalf("state = %q, want recorded", state)
	}
	if total := ledger.BillTotal("2026-03"); total != 0 {
		t.Fatalf("bill total before conversion = %v, want 0", total)
	}
}

func TestConvertAtUsageDateUsesUsageDateRate(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	booked, err := ledger.ConvertAtUsageDate("u1")
	if err != nil {
		t.Fatalf("converting at usage date failed: %v", err)
	}
	if booked != 800 {
		t.Fatalf("booked amount = %v, want 800", booked)
	}
	if state := ledger.UsageState("u1"); state != "converted" {
		t.Fatalf("state = %q, want converted", state)
	}
}

func TestConvertRecordsUsageRateOrigin(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); err != nil {
		t.Fatalf("converting at usage date failed: %v", err)
	}
	source, version, ok := ledger.RateOrigin("u1", 1)
	if !ok || source != "ECB" || version != 3 {
		t.Fatalf("stage 1 origin = %q v%d ok=%v, want ECB v3 true", source, version, ok)
	}
	if _, _, ok := ledger.RateOrigin("u1", 2); ok {
		t.Fatalf("stage 2 origin reported before the bill conversion")
	}
}

func TestMissingRateEntersPending(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); !errors.Is(err, impl.ErrRateMissing) {
		t.Fatalf("conversion error = %v, want ErrRateMissing", err)
	}
	if state := ledger.UsageState("u1"); state != "pending" {
		t.Fatalf("state = %q, want pending", state)
	}
	if count := ledger.PendingCount(); count != 1 {
		t.Fatalf("pending count = %d, want 1", count)
	}
}

func TestMissingRateDoesNotBorrowAnotherDay(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	other := usageRate()
	other.Date = "2026-03-02"
	if err := ledger.PutRate(other); err != nil {
		t.Fatalf("putting neighbouring-day rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); !errors.Is(err, impl.ErrRateMissing) {
		t.Fatalf("conversion error = %v, want ErrRateMissing", err)
	}
	if state := ledger.UsageState("u1"); state != "pending" {
		t.Fatalf("state = %q, want pending", state)
	}
}

func TestResolvePendingUsesUsageDateRate(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); !errors.Is(err, impl.ErrRateMissing) {
		t.Fatalf("conversion error = %v, want ErrRateMissing", err)
	}
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	booked, err := ledger.ResolvePending("u1")
	if err != nil {
		t.Fatalf("resolving pending usage failed: %v", err)
	}
	if booked != 800 {
		t.Fatalf("booked amount = %v, want 800", booked)
	}
	if state := ledger.UsageState("u1"); state != "converted" {
		t.Fatalf("state = %q, want converted", state)
	}
}

func TestResolvePendingWithoutRateStaysPending(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); !errors.Is(err, impl.ErrRateMissing) {
		t.Fatalf("conversion error = %v, want ErrRateMissing", err)
	}
	if _, err := ledger.ResolvePending("u1"); !errors.Is(err, impl.ErrRateMissing) {
		t.Fatalf("resolve error = %v, want ErrRateMissing", err)
	}
	if state := ledger.UsageState("u1"); state != "pending" {
		t.Fatalf("state = %q, want pending", state)
	}
}

func TestLockPeriodRateRejectsSecondLock(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.LockPeriodRate("2026-03", lockRate()); err != nil {
		t.Fatalf("first period lock failed: %v", err)
	}
	second := lockRate()
	second.Value = 0.2
	second.Version = 8
	if err := ledger.LockPeriodRate("2026-03", second); !errors.Is(err, impl.ErrPeriodLocked) {
		t.Fatalf("second period lock error = %v, want ErrPeriodLocked", err)
	}
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); err != nil {
		t.Fatalf("converting usage failed: %v", err)
	}
	billed, err := ledger.ConvertToBillCurrency("u1")
	if err != nil {
		t.Fatalf("bill conversion failed: %v", err)
	}
	if billed != 100 {
		t.Fatalf("billed amount = %v, want 100 from the first lock", billed)
	}
}

func TestConvertToBillCurrencyUsesLockedRate(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); err != nil {
		t.Fatalf("converting usage failed: %v", err)
	}
	if err := ledger.LockPeriodRate("2026-03", lockRate()); err != nil {
		t.Fatalf("period lock failed: %v", err)
	}
	billed, err := ledger.ConvertToBillCurrency("u1")
	if err != nil {
		t.Fatalf("bill conversion failed: %v", err)
	}
	if billed != 100 {
		t.Fatalf("billed amount = %v, want 100", billed)
	}
	if state := ledger.UsageState("u1"); state != "locked" {
		t.Fatalf("state = %q, want locked", state)
	}
}

func TestConvertToBillCurrencyRequiresLock(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); err != nil {
		t.Fatalf("converting usage failed: %v", err)
	}
	if _, err := ledger.ConvertToBillCurrency("u1"); !errors.Is(err, impl.ErrRateMissing) {
		t.Fatalf("bill conversion error = %v, want ErrRateMissing", err)
	}
	if state := ledger.UsageState("u1"); state != "converted" {
		t.Fatalf("state = %q, want converted", state)
	}
}

func TestConvertToBillCurrencyRequiresConvertedUsage(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if err := ledger.LockPeriodRate("2026-03", lockRate()); err != nil {
		t.Fatalf("period lock failed: %v", err)
	}
	if _, err := ledger.ConvertToBillCurrency("u1"); !errors.Is(err, impl.ErrStageMismatch) {
		t.Fatalf("bill conversion error = %v, want ErrStageMismatch", err)
	}
}

func TestConvertRecordsLockRateOrigin(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); err != nil {
		t.Fatalf("converting usage failed: %v", err)
	}
	if err := ledger.LockPeriodRate("2026-03", lockRate()); err != nil {
		t.Fatalf("period lock failed: %v", err)
	}
	if _, err := ledger.ConvertToBillCurrency("u1"); err != nil {
		t.Fatalf("bill conversion failed: %v", err)
	}
	source, version, ok := ledger.RateOrigin("u1", 2)
	if !ok || source != "Treasury" || version != 7 {
		t.Fatalf("stage 2 origin = %q v%d ok=%v, want Treasury v7 true", source, version, ok)
	}
}

func TestReverseRefundUsesOriginalRate(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording usage failed: %v", err)
	}
	if _, err := ledger.ConvertAtUsageDate("u1"); err != nil {
		t.Fatalf("converting usage failed: %v", err)
	}
	if err := ledger.LockPeriodRate("2026-03", lockRate()); err != nil {
		t.Fatalf("period lock failed: %v", err)
	}
	if _, err := ledger.ConvertToBillCurrency("u1"); err != nil {
		t.Fatalf("bill conversion failed: %v", err)
	}
	newer := usageRate()
	newer.Value = 9
	newer.Version = 4
	if err := ledger.PutRate(newer); err != nil {
		t.Fatalf("putting newer usage rate failed: %v", err)
	}
	refunded, err := ledger.ReverseRefund("u1", 50)
	if err != nil {
		t.Fatalf("reversing a refund failed: %v", err)
	}
	if refunded != 400 {
		t.Fatalf("refunded amount = %v, want 400", refunded)
	}
}

func TestBillTotalSumsLockedLines(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	if err := ledger.PutRate(usageRate()); err != nil {
		t.Fatalf("putting usage rate failed: %v", err)
	}
	if err := ledger.RecordUsage("u1", "2026-03", "2026-03-01", "EUR", 100); err != nil {
		t.Fatalf("recording u1 failed: %v", err)
	}
	if err := ledger.RecordUsage("u2", "2026-03", "2026-03-01", "EUR", 50); err != nil {
		t.Fatalf("recording u2 failed: %v", err)
	}
	for _, id := range []string{"u1", "u2"} {
		if _, err := ledger.ConvertAtUsageDate(id); err != nil {
			t.Fatalf("converting %s failed: %v", id, err)
		}
	}
	if err := ledger.LockPeriodRate("2026-03", lockRate()); err != nil {
		t.Fatalf("period lock failed: %v", err)
	}
	for _, id := range []string{"u1", "u2"} {
		if _, err := ledger.ConvertToBillCurrency(id); err != nil {
			t.Fatalf("bill conversion for %s failed: %v", id, err)
		}
	}
	if total := ledger.BillTotal("2026-03"); total != 150 {
		t.Fatalf("bill total = %v, want 150", total)
	}
}

func TestLockPeriodRateValidatesCurrencyPair(t *testing.T) {
	ledger := impl.NewFxLedger("CNY", "USD")
	wrong := lockRate()
	wrong.From = "EUR"
	if err := ledger.LockPeriodRate("2026-03", wrong); !errors.Is(err, impl.ErrStageMismatch) {
		t.Fatalf("lock error = %v, want ErrStageMismatch", err)
	}
}
