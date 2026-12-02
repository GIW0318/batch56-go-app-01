package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"
)

var selfcheckBase = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

func scDay(n int) time.Time {
	return selfcheckBase.AddDate(0, 0, n)
}

func scAccrue(t *testing.T, book *LateFeeCap, billID string, n int) int64 {
	t.Helper()
	total, err := book.AccrueDaily(billID, scDay(n))
	if err != nil {
		t.Fatalf("AccrueDaily(day %d) failed: %v", n, err)
	}
	return total
}

func scOpen(t *testing.T, book *LateFeeCap, billID, disputeID string, day int) {
	t.Helper()
	if err := book.OpenDispute(billID, disputeID, scDay(day)); err != nil {
		t.Fatalf("OpenDispute(%s, day %d) failed: %v", disputeID, day, err)
	}
}

func scResolve(t *testing.T, book *LateFeeCap, billID, disputeID string, day int) {
	t.Helper()
	if err := book.ResolveDispute(billID, disputeID, scDay(day)); err != nil {
		t.Fatalf("ResolveDispute(%s, day %d) failed: %v", disputeID, day, err)
	}
}

// ledgerReport renders the per-day charged/waived rows in day order.
func ledgerReport(book *LateFeeCap) string {
	keys := make([]string, 0, len(book.book.days))
	for key := range book.book.days {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var report string
	for _, key := range keys {
		row := book.book.days[key]
		dayIndex := int(row.day.Sub(selfcheckBase).Hours() / 24)
		report += fmt.Sprintf("      day%d: charged=%d waived=%d\n", dayIndex, row.charged, row.waived)
	}
	return report
}

// TestSelfcheckConcurrentAccrualAtomicCap hammers one book with distinct days,
// duplicate same-day calls and concurrent readers; the gross total must never
// cross the cap and each natural day must be booked once.
func TestSelfcheckConcurrentAccrualAtomicCap(t *testing.T) {
	const billID = "self-concurrent"
	book := NewLateFeeBook(billID, 1000, 10, 0.05)

	capAmount, err := book.CapAtRatio(billID)
	if err != nil || capAmount != 50 {
		t.Fatalf("CapAtRatio = %d, %v; want 50, nil", capAmount, err)
	}

	var wg sync.WaitGroup
	var violationMu sync.Mutex
	var violations []string
	addViolation := func(format string, args ...any) {
		violationMu.Lock()
		violations = append(violations, fmt.Sprintf(format, args...))
		violationMu.Unlock()
	}

	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			total, accErr := book.AccrueDaily(billID, scDay(n))
			if accErr != nil {
				addViolation("distinct day %d: %v", n, accErr)
				return
			}
			if total > capAmount {
				addViolation("distinct day %d returned total %d above cap %d", n, total, capAmount)
			}
		}(i)
	}
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			total, accErr := book.AccrueDaily(billID, scDay(0))
			if accErr != nil {
				addViolation("duplicate day0: %v", accErr)
				return
			}
			if total > capAmount {
				addViolation("duplicate day0 returned total %d above cap %d", total, capAmount)
			}
		}()
	}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := book.AccruedOf(billID); err != nil {
				addViolation("AccruedOf: %v", err)
			}
			if _, err := book.CapAtRatio(billID); err != nil {
				addViolation("CapAtRatio: %v", err)
			}
		}()
	}
	wg.Wait()

	violationMu.Lock()
	if len(violations) != 0 {
		violationMu.Unlock()
		t.Fatalf("concurrent accrual violations: %v", violations)
	}
	violationMu.Unlock()

	accrued, err := book.AccruedOf(billID)
	if err != nil {
		t.Fatalf("AccruedOf: %v", err)
	}
	if accrued != capAmount {
		t.Fatalf("accrued = %d, want cap %d", accrued, capAmount)
	}
	chargedDays := 0
	for _, row := range book.book.days {
		if row.charged > 0 {
			chargedDays++
		}
	}
	if chargedDays != 5 {
		t.Fatalf("positive charged days = %d, want 5 (cap binds after five 10c days)", chargedDays)
	}
	t.Logf("RECORD-1 concurrent accrual: cap=%d accrued=%d charged-days=%d (each 10c, cap binds at 5)",
		capAmount, accrued, chargedDays)
}

// TestSelfcheckRepeatedWaiverLedgerReconciles covers partial-balance
// allocation, full waiver idempotency and the collected-fee guard together
// with the accrual = paid + waived + receivable identity.
func TestSelfcheckRepeatedWaiverLedgerReconciles(t *testing.T) {
	// Scenario A: waiver headroom is accrued - paid - waived; allocation is
	// per day in ascending date order, so only the first three union days
	// receive the 30c headroom.
	const billA = "self-waiver-a"
	bookA := NewLateFeeBook(billA, 1000, 10, 0.5)
	for i := 0; i < 10; i++ {
		scAccrue(t, bookA, billA, i)
	}
	if err := bookA.Pay(billA, 70); err != nil {
		t.Fatalf("Pay A: %v", err)
	}
	scOpen(t, bookA, billA, "disp-a1", 2)
	scResolve(t, bookA, billA, "disp-a1", 5)
	scOpen(t, bookA, billA, "disp-a2", 3)
	scResolve(t, bookA, billA, "disp-a2", 6)

	waivedA, err := bookA.WaiveDisputedDays(billA)
	if err != nil {
		t.Fatalf("Waive A: %v", err)
	}
	if waivedA != 30 {
		t.Fatalf("first waiver A = %d, want 30", waivedA)
	}
	secondA, err := bookA.WaiveDisputedDays(billA)
	if err != nil {
		t.Fatalf("second Waive A: %v", err)
	}
	if secondA != 0 {
		t.Fatalf("second waiver A = %d, want 0", secondA)
	}
	for day, wantWaived := range map[int]int64{2: 10, 3: 10, 4: 10, 5: 0} {
		row := bookA.book.days[scDay(day).Format(dateLayout)]
		if row.waived != wantWaived {
			t.Fatalf("day%d waived = %d, want %d", day, row.waived, wantWaived)
		}
	}
	accruedA, _ := bookA.AccruedOf(billA)
	paidA, _ := bookA.PaidOf(billA)
	waivedTotalA, _ := bookA.WaivedOf(billA)
	if accruedA != 100 || paidA != 70 || waivedTotalA != 30 {
		t.Fatalf("A ledger = accrued %d paid %d waived %d; want 100/70/30", accruedA, paidA, waivedTotalA)
	}
	if receivable := accruedA - paidA - waivedTotalA; receivable != 0 {
		t.Fatalf("A receivable = %d, want 0", receivable)
	}
	t.Logf("RECORD-2A partial-cap waiver ledger: accrued=%d paid=%d waived=%d receivable=%d\n%s",
		accruedA, paidA, waivedTotalA, accruedA-paidA-waivedTotalA, ledgerReport(bookA))

	// Scenario B: full union pool waived once; the repeat call is zero and
	// the untouched days outside the union remain receivable.
	const billB = "self-waiver-b"
	bookB := NewLateFeeBook(billB, 1000, 10, 0.5)
	for i := 0; i < 6; i++ {
		scAccrue(t, bookB, billB, i)
	}
	scOpen(t, bookB, billB, "disp-b", 2)
	scResolve(t, bookB, billB, "disp-b", 4)
	waivedB, err := bookB.WaiveDisputedDays(billB)
	if err != nil {
		t.Fatalf("Waive B: %v", err)
	}
	if waivedB != 20 {
		t.Fatalf("first waiver B = %d, want 20", waivedB)
	}
	repeatB, err := bookB.WaiveDisputedDays(billB)
	if err != nil {
		t.Fatalf("repeat Waive B: %v", err)
	}
	if repeatB != 0 {
		t.Fatalf("repeat waiver B = %d, want 0", repeatB)
	}
	accruedB, _ := bookB.AccruedOf(billB)
	paidB, _ := bookB.PaidOf(billB)
	waivedTotalB, _ := bookB.WaivedOf(billB)
	if accruedB != 60 || paidB != 0 || waivedTotalB != 20 || accruedB-paidB-waivedTotalB != 40 {
		t.Fatalf("B ledger reconciliation failed: accrued=%d paid=%d waived=%d receivable=%d",
			accruedB, paidB, waivedTotalB, accruedB-paidB-waivedTotalB)
	}
	t.Logf("RECORD-2B full waiver: accrued=%d paid=%d waived=%d receivable=%d; repeat waiver=%d",
		accruedB, paidB, waivedTotalB, accruedB-paidB-waivedTotalB, repeatB)

	// Scenario C: collected fees are never refunded; overpayment books at
	// the unpaid balance; non-positive payments are rejected.
	const billC = "self-waiver-c"
	bookC := NewLateFeeBook(billC, 1000, 10, 0.5)
	for i := 0; i < 5; i++ {
		scAccrue(t, bookC, billC, i)
	}
	if err := bookC.Pay(billC, 1000); err != nil {
		t.Fatalf("overpay Pay C: %v", err)
	}
	if paidC, _ := bookC.PaidOf(billC); paidC != 50 {
		t.Fatalf("overpay booked PaidOf = %d, want 50", paidC)
	}
	if err := bookC.Pay(billC, -1); !errors.Is(err, ErrInvalidAmount) {
		t.Fatalf("Pay(-1) error = %v, want ErrInvalidAmount", err)
	}
	if err := bookC.Pay(billC, 0); !errors.Is(err, ErrInvalidAmount) {
		t.Fatalf("Pay(0) error = %v, want ErrInvalidAmount", err)
	}
	scOpen(t, bookC, billC, "disp-c", 1)
	scResolve(t, bookC, billC, "disp-c", 3)
	waivedC, err := bookC.WaiveDisputedDays(billC)
	if err != nil {
		t.Fatalf("Waive C: %v", err)
	}
	if waivedC != 0 {
		t.Fatalf("waiver C = %d, want 0 (fee already collected)", waivedC)
	}
	accruedC, _ := bookC.AccruedOf(billC)
	paidCFinal, _ := bookC.PaidOf(billC)
	waivedTotalC, _ := bookC.WaivedOf(billC)
	if accruedC != 50 || paidCFinal != 50 || waivedTotalC != 0 {
		t.Fatalf("C ledger = accrued %d paid %d waived %d; want 50/50/0", accruedC, paidCFinal, waivedTotalC)
	}
	t.Logf("RECORD-2C collected-fee guard: accrued=%d paid=%d waived=%d; overpay 1000 booked as 50; negative/zero pay rejected",
		accruedC, paidCFinal, waivedTotalC)
}

// TestSelfcheckCrossDisputeUnionReconcile builds five disputes (overlap,
// touch, gap and open) over a pre-accrued ledger and reconciles the union
// waiver against the three ledgers.
func TestSelfcheckCrossDisputeUnionReconcile(t *testing.T) {
	const billID = "self-union"
	book := NewLateFeeBook(billID, 1000, 10, 0.5)
	for i := 0; i < 14; i++ {
		scAccrue(t, book, billID, i)
	}

	scOpen(t, book, billID, "disp-a", 2)
	scResolve(t, book, billID, "disp-a", 5) // [2,5) = {2,3,4}
	scOpen(t, book, billID, "disp-b", 3)
	scResolve(t, book, billID, "disp-b", 6) // [3,6) = {3,4,5} overlap -> [2,6)
	scOpen(t, book, billID, "disp-c", 6)
	scResolve(t, book, billID, "disp-c", 8) // [6,8) touches [2,6) at day6 -> [2,8)
	scOpen(t, book, billID, "disp-d", 10)
	scResolve(t, book, billID, "disp-d", 11) // [10,11) standalone
	scOpen(t, book, billID, "disp-e", 12)    // open [12,+inf)

	// Closing the period inside the merged window must not touch disputes.
	if err := book.CloseBillingPeriod(billID, scDay(4)); err != nil {
		t.Fatalf("CloseBillingPeriod: %v", err)
	}
	if paused, err := book.PauseAccrual(billID, "disp-a", scDay(4)); err != nil || !paused {
		t.Fatalf("disp-a day4 after close paused = %v, %v; want true", paused, err)
	}
	if paused, err := book.PauseAccrual(billID, "disp-a", scDay(5)); err != nil || paused {
		t.Fatalf("disp-a day5 (ruling day) paused = %v, %v; want false", paused, err)
	}
	if openWindow, ok := book.DisputeOf(billID, "disp-e"); !ok || openWindow.Status != DisputeOpen || !openWindow.End.IsZero() {
		t.Fatalf("disp-e after close = %+v ok=%v; want open with zero End", openWindow, ok)
	}

	ranges, err := book.DisputeUnion(billID)
	if err != nil {
		t.Fatalf("DisputeUnion: %v", err)
	}
	if len(ranges) != 3 {
		t.Fatalf("union len = %d, want 3: %+v", len(ranges), ranges)
	}
	wantRanges := []DisputeRange{
		{Start: scDay(2), End: scDay(8)},
		{Start: scDay(10), End: scDay(11)},
		{Start: scDay(12), End: time.Time{}},
	}
	for i, want := range wantRanges {
		if !ranges[i].Start.Equal(want.Start) || !ranges[i].End.Equal(want.End) {
			t.Fatalf("range[%d] = [%v, %v), want [%v, %v)", i, ranges[i].Start, ranges[i].End, want.Start, want.End)
		}
	}

	waived, err := book.WaiveDisputedDays(billID)
	if err != nil {
		t.Fatalf("WaiveDisputedDays: %v", err)
	}
	if waived != 90 {
		t.Fatalf("union waiver = %d, want 90 (9 unique charged days)", waived)
	}
	repeat, err := book.WaiveDisputedDays(billID)
	if err != nil {
		t.Fatalf("repeat Waive: %v", err)
	}
	if repeat != 0 {
		t.Fatalf("repeat union waiver = %d, want 0", repeat)
	}

	accrued, _ := book.AccruedOf(billID)
	paid, _ := book.PaidOf(billID)
	waivedTotal, _ := book.WaivedOf(billID)
	principal, _ := book.PrincipalOf(billID)
	receivable := accrued - paid - waivedTotal
	if accrued != 140 || paid != 0 || waivedTotal != 90 || receivable != 50 {
		t.Fatalf("union reconciliation = accrued %d paid %d waived %d receivable %d; want 140/0/90/50",
			accrued, paid, waivedTotal, receivable)
	}
	if principal != 1000 {
		t.Fatalf("principal = %d, want 1000 unchanged", principal)
	}
	t.Logf("RECORD-3 union: [day2,day8) merged overlap+touch (6 days), [day10,day11) (1 day), [day12,open) (charged days 12-13)")
	t.Logf("RECORD-3 reconciliation: accrued=%d = paid=%d + waived=%d + receivable=%d; principal=%d unchanged; repeat waiver=%d",
		accrued, paid, waivedTotal, receivable, principal, repeat)
}

// TestSelfcheckCloseOverlapKeepsDisputeAlive proves a period close that
// overlaps an open dispute neither stops the pause nor ends the dispute;
// the ruling day resumes accrual without back-filling disputed days.
func TestSelfcheckCloseOverlapKeepsDisputeAlive(t *testing.T) {
	const billID = "self-close"
	book := NewLateFeeBook(billID, 1000, 10, 0.5)
	scAccrue(t, book, billID, 0) // 10
	scAccrue(t, book, billID, 1) // 20
	scOpen(t, book, billID, "disp-close", 2)

	if err := book.CloseBillingPeriod(billID, scDay(3)); err != nil {
		t.Fatalf("CloseBillingPeriod: %v", err)
	}
	if paused, err := book.PauseAccrual(billID, "disp-close", scDay(3)); err != nil || !paused {
		t.Fatalf("pause on day3 after close = %v, %v; want true", paused, err)
	}
	if got := scAccrue(t, book, billID, 3); got != 20 {
		t.Fatalf("Accrue day3 after close = %d, want frozen 20", got)
	}
	if got := scAccrue(t, book, billID, 2); got != 20 {
		t.Fatalf("Accrue dispute start day2 = %d, want frozen 20", got)
	}

	scResolve(t, book, billID, "disp-close", 5)
	if paused, err := book.PauseAccrual(billID, "disp-close", scDay(5)); err != nil || paused {
		t.Fatalf("pause on ruling day5 = %v, %v; want false", paused, err)
	}
	if got := scAccrue(t, book, billID, 5); got != 30 {
		t.Fatalf("Accrue ruling day5 = %d, want resume at 30 (no backfill)", got)
	}
	if got := scAccrue(t, book, billID, 4); got != 30 {
		t.Fatalf("Accrue disputed day4 after ruling = %d, want stays 30", got)
	}

	ranges, err := book.DisputeUnion(billID)
	if err != nil {
		t.Fatalf("DisputeUnion: %v", err)
	}
	if len(ranges) != 1 || !ranges[0].Start.Equal(scDay(2)) || !ranges[0].End.Equal(scDay(5)) {
		t.Fatalf("union after close/resolve = %+v; want single [day2,day5) segment", ranges)
	}
	if window, ok := book.DisputeOf(billID, "disp-close"); !ok || window.Status != DisputeResolved || !window.End.Equal(scDay(5)) {
		t.Fatalf("disp-close after ruling = %+v ok=%v; want resolved at day5", window, ok)
	}
	t.Logf("RECORD-close overlap: close@day3 did not interrupt [day2,open); day3 frozen at 20; resolve@day5 resumes to 30")
}
