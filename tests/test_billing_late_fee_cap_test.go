package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-billing-08"
)

var billingBase = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func billingDay(n int) time.Time {
	return billingBase.AddDate(0, 0, n)
}

func mustAccrue(t *testing.T, book *impl.LateFeeCap, billID string, n int) int64 {
	t.Helper()
	total, err := book.AccrueDaily(billID, billingDay(n))
	if err != nil {
		t.Fatalf("AccrueDaily(day %d) failed: %v", n, err)
	}
	return total
}

func mustOpenDispute(t *testing.T, book *impl.LateFeeCap, billID, disputeID string, day int) {
	t.Helper()
	if err := book.OpenDispute(billID, disputeID, billingDay(day)); err != nil {
		t.Fatalf("OpenDispute(%q, day %d) failed: %v", disputeID, day, err)
	}
}

func mustResolveDispute(t *testing.T, book *impl.LateFeeCap, billID, disputeID string, day int) {
	t.Helper()
	if err := book.ResolveDispute(billID, disputeID, billingDay(day)); err != nil {
		t.Fatalf("ResolveDispute(%q, day %d) failed: %v", disputeID, day, err)
	}
}

func TestAccrueDailyAddsDailyRate(t *testing.T) {
	book := impl.NewLateFeeBook("bill-1", 1000, 10, 0.5)
	for i := 0; i < 3; i++ {
		total := mustAccrue(t, book, "bill-1", i)
		want := int64(10 * (i + 1))
		if total != want {
			t.Fatalf("accrued after day %d = %d, want %d", i, total, want)
		}
	}
	got, err := book.AccruedOf("bill-1")
	if err != nil {
		t.Fatalf("AccruedOf failed: %v", err)
	}
	if got != 30 {
		t.Fatalf("AccruedOf = %d, want 30", got)
	}
}

func TestAccrualStopsAtRatioCap(t *testing.T) {
	book := impl.NewLateFeeBook("bill-2", 1000, 10, 0.05)
	for i := 0; i < 8; i++ {
		total := mustAccrue(t, book, "bill-2", i)
		if total > 50 {
			t.Fatalf("accrued after day %d = %d, exceeds the 50 cap", i, total)
		}
	}
	got, err := book.AccruedOf("bill-2")
	if err != nil {
		t.Fatalf("AccruedOf failed: %v", err)
	}
	if got != 50 {
		t.Fatalf("AccruedOf = %d, want the 50 cap", got)
	}
}

func TestCapAmountFollowsRatio(t *testing.T) {
	first := impl.NewLateFeeBook("bill-3", 1000, 10, 0.05)
	cap, err := first.CapAtRatio("bill-3")
	if err != nil {
		t.Fatalf("CapAtRatio failed: %v", err)
	}
	if cap != 50 {
		t.Fatalf("CapAtRatio = %d, want 50", cap)
	}

	second := impl.NewLateFeeBook("bill-4", 999, 10, 0.2)
	rounded, err := second.CapAtRatio("bill-4")
	if err != nil {
		t.Fatalf("CapAtRatio failed: %v", err)
	}
	if rounded != 200 {
		t.Fatalf("CapAtRatio = %d, want 200 after rounding", rounded)
	}
}

func TestOpenDisputePausesNewAccrual(t *testing.T) {
	book := impl.NewLateFeeBook("bill-5", 1000, 10, 0.5)
	mustAccrue(t, book, "bill-5", 0)
	mustAccrue(t, book, "bill-5", 1)
	mustOpenDispute(t, book, "bill-5", "disp-1", 2)

	paused, err := book.PauseAccrual("bill-5", "disp-1", billingDay(2))
	if err != nil {
		t.Fatalf("PauseAccrual failed: %v", err)
	}
	if !paused {
		t.Fatalf("PauseAccrual on a disputed day = false, want true")
	}
	before, err := book.PauseAccrual("bill-5", "disp-1", billingDay(1))
	if err != nil {
		t.Fatalf("PauseAccrual failed: %v", err)
	}
	if before {
		t.Fatalf("PauseAccrual before the dispute started = true, want false")
	}

	if got := mustAccrue(t, book, "bill-5", 2); got != 20 {
		t.Fatalf("accrued on the dispute start day = %d, want 20", got)
	}
	if got := mustAccrue(t, book, "bill-5", 3); got != 20 {
		t.Fatalf("accrued inside the dispute = %d, want 20", got)
	}
}

func TestResolveDisputeResumesAccrual(t *testing.T) {
	book := impl.NewLateFeeBook("bill-6", 1000, 10, 0.5)
	mustAccrue(t, book, "bill-6", 0)
	mustAccrue(t, book, "bill-6", 1)
	mustOpenDispute(t, book, "bill-6", "disp-1", 2)
	mustResolveDispute(t, book, "bill-6", "disp-1", 4)

	if got := mustAccrue(t, book, "bill-6", 4); got != 30 {
		t.Fatalf("accrued on the resolution day = %d, want 30", got)
	}
	paused, err := book.PauseAccrual("bill-6", "disp-1", billingDay(4))
	if err != nil {
		t.Fatalf("PauseAccrual failed: %v", err)
	}
	if paused {
		t.Fatalf("PauseAccrual on the resolution day = true, want false")
	}
}

func TestResolveDisputeTwiceRejected(t *testing.T) {
	book := impl.NewLateFeeBook("bill-7", 1000, 10, 0.5)
	mustOpenDispute(t, book, "bill-7", "disp-1", 2)
	mustResolveDispute(t, book, "bill-7", "disp-1", 4)

	err := book.ResolveDispute("bill-7", "disp-1", billingDay(5))
	if !errors.Is(err, impl.ErrDisputeResolved) {
		t.Fatalf("second ResolveDispute error = %v, want ErrDisputeResolved", err)
	}
}

func TestWaiverCountsUnionDaysOnce(t *testing.T) {
	book := impl.NewLateFeeBook("bill-8", 1000, 10, 0.5)
	for i := 0; i < 10; i++ {
		mustAccrue(t, book, "bill-8", i)
	}
	mustOpenDispute(t, book, "bill-8", "disp-1", 2)
	mustResolveDispute(t, book, "bill-8", "disp-1", 5)
	mustOpenDispute(t, book, "bill-8", "disp-2", 3)
	mustResolveDispute(t, book, "bill-8", "disp-2", 6)

	waived, err := book.WaiveDisputedDays("bill-8")
	if err != nil {
		t.Fatalf("WaiveDisputedDays failed: %v", err)
	}
	if waived != 40 {
		t.Fatalf("waived = %d, want 40 for four union days", waived)
	}
}

func TestWaiverDoesNotReducePrincipal(t *testing.T) {
	book := impl.NewLateFeeBook("bill-9", 1000, 10, 0.5)
	for i := 0; i < 6; i++ {
		mustAccrue(t, book, "bill-9", i)
	}
	mustOpenDispute(t, book, "bill-9", "disp-1", 2)
	mustResolveDispute(t, book, "bill-9", "disp-1", 4)

	if _, err := book.WaiveDisputedDays("bill-9"); err != nil {
		t.Fatalf("WaiveDisputedDays failed: %v", err)
	}
	principal, err := book.PrincipalOf("bill-9")
	if err != nil {
		t.Fatalf("PrincipalOf failed: %v", err)
	}
	if principal != 1000 {
		t.Fatalf("principal after waiver = %d, want 1000", principal)
	}
}

func TestWaiverLimitedToUnpaidBalance(t *testing.T) {
	book := impl.NewLateFeeBook("bill-10", 1000, 10, 0.5)
	for i := 0; i < 10; i++ {
		mustAccrue(t, book, "bill-10", i)
	}
	if err := book.Pay("bill-10", 70); err != nil {
		t.Fatalf("Pay failed: %v", err)
	}
	mustOpenDispute(t, book, "bill-10", "disp-1", 2)
	mustResolveDispute(t, book, "bill-10", "disp-1", 5)

	waived, err := book.WaiveDisputedDays("bill-10")
	if err != nil {
		t.Fatalf("WaiveDisputedDays failed: %v", err)
	}
	if waived != 30 {
		t.Fatalf("waived = %d, want 30 limited by the unpaid balance", waived)
	}
	if paid, err := book.PaidOf("bill-10"); err != nil || paid != 70 {
		t.Fatalf("PaidOf = %d, %v, want 70, nil", paid, err)
	}
}

func TestPaidLateFeeNotRefunded(t *testing.T) {
	book := impl.NewLateFeeBook("bill-11", 1000, 10, 0.5)
	for i := 0; i < 10; i++ {
		mustAccrue(t, book, "bill-11", i)
	}
	if err := book.Pay("bill-11", 100); err != nil {
		t.Fatalf("Pay failed: %v", err)
	}
	mustOpenDispute(t, book, "bill-11", "disp-1", 2)
	mustResolveDispute(t, book, "bill-11", "disp-1", 5)

	waived, err := book.WaiveDisputedDays("bill-11")
	if err != nil {
		t.Fatalf("WaiveDisputedDays failed: %v", err)
	}
	if waived != 0 {
		t.Fatalf("waived = %d, want 0 because the fee was already collected", waived)
	}
	if paid, err := book.PaidOf("bill-11"); err != nil || paid != 100 {
		t.Fatalf("PaidOf = %d, %v, want 100, nil", paid, err)
	}
}

func TestSecondWaiverReturnsZero(t *testing.T) {
	book := impl.NewLateFeeBook("bill-12", 1000, 10, 0.5)
	for i := 0; i < 6; i++ {
		mustAccrue(t, book, "bill-12", i)
	}
	mustOpenDispute(t, book, "bill-12", "disp-1", 2)
	mustResolveDispute(t, book, "bill-12", "disp-1", 4)

	if _, err := book.WaiveDisputedDays("bill-12"); err != nil {
		t.Fatalf("first WaiveDisputedDays failed: %v", err)
	}
	second, err := book.WaiveDisputedDays("bill-12")
	if err != nil {
		t.Fatalf("second WaiveDisputedDays failed: %v", err)
	}
	if second != 0 {
		t.Fatalf("second waiver = %d, want 0", second)
	}
}

func TestDisputeUnionMergesOverlappingWindows(t *testing.T) {
	book := impl.NewLateFeeBook("bill-13", 1000, 10, 0.5)
	mustOpenDispute(t, book, "bill-13", "disp-1", 2)
	mustResolveDispute(t, book, "bill-13", "disp-1", 5)
	mustOpenDispute(t, book, "bill-13", "disp-2", 3)
	mustResolveDispute(t, book, "bill-13", "disp-2", 6)

	ranges, err := book.DisputeUnion("bill-13")
	if err != nil {
		t.Fatalf("DisputeUnion failed: %v", err)
	}
	if len(ranges) != 1 {
		t.Fatalf("len(DisputeUnion) = %d, want 1 merged range", len(ranges))
	}
	if !ranges[0].Start.Equal(billingDay(2)) || !ranges[0].End.Equal(billingDay(6)) {
		t.Fatalf("merged range = [%v, %v), want [%v, %v)",
			ranges[0].Start, ranges[0].End, billingDay(2), billingDay(6))
	}
}

func TestDisputeUnionKeepsSeparateWindows(t *testing.T) {
	book := impl.NewLateFeeBook("bill-14", 1000, 10, 0.5)
	mustOpenDispute(t, book, "bill-14", "disp-1", 1)
	mustResolveDispute(t, book, "bill-14", "disp-1", 2)
	mustOpenDispute(t, book, "bill-14", "disp-2", 4)
	mustResolveDispute(t, book, "bill-14", "disp-2", 5)

	ranges, err := book.DisputeUnion("bill-14")
	if err != nil {
		t.Fatalf("DisputeUnion failed: %v", err)
	}
	if len(ranges) != 2 {
		t.Fatalf("len(DisputeUnion) = %d, want 2 ranges", len(ranges))
	}
	if !ranges[0].Start.Equal(billingDay(1)) || !ranges[0].End.Equal(billingDay(2)) {
		t.Fatalf("first range = [%v, %v), want [%v, %v)",
			ranges[0].Start, ranges[0].End, billingDay(1), billingDay(2))
	}
	if !ranges[1].Start.Equal(billingDay(4)) || !ranges[1].End.Equal(billingDay(5)) {
		t.Fatalf("second range = [%v, %v), want [%v, %v)",
			ranges[1].Start, ranges[1].End, billingDay(4), billingDay(5))
	}
}

func TestUnknownDisputeRejected(t *testing.T) {
	book := impl.NewLateFeeBook("bill-15", 1000, 10, 0.5)
	mustOpenDispute(t, book, "bill-15", "disp-1", 2)

	if _, err := book.PauseAccrual("bill-15", "disp-missing", billingDay(2)); !errors.Is(err, impl.ErrUnknownDispute) {
		t.Fatalf("PauseAccrual error = %v, want ErrUnknownDispute", err)
	}
	if err := book.ResolveDispute("bill-15", "disp-missing", billingDay(3)); !errors.Is(err, impl.ErrUnknownDispute) {
		t.Fatalf("ResolveDispute error = %v, want ErrUnknownDispute", err)
	}
}

func TestConcurrentAccrualNeverExceedsCap(t *testing.T) {
	book := impl.NewLateFeeBook("bill-16", 1000, 10, 0.05)
	var wg sync.WaitGroup
	errs := make(chan error, 40)

	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			total, err := book.AccrueDaily("bill-16", billingDay(n))
			if err != nil {
				errs <- err
				return
			}
			if total > 50 {
				errs <- errors.New("accrued total exceeded the cap")
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent AccrueDaily failed: %v", err)
	}

	accrued, err := book.AccruedOf("bill-16")
	if err != nil {
		t.Fatalf("AccruedOf failed: %v", err)
	}
	if accrued != 50 {
		t.Fatalf("AccruedOf = %d, want the 50 cap", accrued)
	}
}
