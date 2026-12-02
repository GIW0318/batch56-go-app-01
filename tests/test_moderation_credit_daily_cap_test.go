package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-moderation-08"
)

var moderationBase = time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC)

func moderationDay(n int) time.Time {
	return moderationBase.AddDate(0, 0, n)
}

func mustPost(t *testing.T, cap *impl.ModerationCreditDailyCap, authorID, eventKey string, delta int, day int) impl.LedgerEntry {
	t.Helper()
	entry, err := cap.PostEvent(authorID, eventKey, delta, moderationDay(day))
	if err != nil {
		t.Fatalf("PostEvent(%q, %d, day %d) failed: %v", eventKey, delta, day, err)
	}
	return entry
}

func TestPostEventAppliesWithinAddCap(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	entry := mustPost(t, cap, "author-1", "evt-1", 5, 0)

	if entry.Applied != 5 {
		t.Fatalf("Applied = %d, want 5", entry.Applied)
	}
	if entry.Pooled != 0 {
		t.Fatalf("Pooled = %d, want 0", entry.Pooled)
	}
	if entry.Delta != 5 {
		t.Fatalf("Delta = %d, want 5", entry.Delta)
	}
	if got := cap.CreditOf("author-1"); got != 105 {
		t.Fatalf("CreditOf = %d, want 105", got)
	}
}

func TestPostEventAppliesWithinDeductCap(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	entry := mustPost(t, cap, "author-2", "evt-2", -6, 0)

	if entry.Applied != -6 {
		t.Fatalf("Applied = %d, want -6", entry.Applied)
	}
	if entry.Pooled != 0 {
		t.Fatalf("Pooled = %d, want 0", entry.Pooled)
	}
	if got := cap.CreditOf("author-2"); got != 94 {
		t.Fatalf("CreditOf = %d, want 94", got)
	}
}

func TestExcessDeductionEntersPool(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	entry := mustPost(t, cap, "author-3", "evt-3", -25, 0)

	if entry.Applied != -10 {
		t.Fatalf("Applied = %d, want -10", entry.Applied)
	}
	if entry.Pooled != -15 {
		t.Fatalf("Pooled = %d, want -15", entry.Pooled)
	}
	if got := cap.CreditOf("author-3"); got != 90 {
		t.Fatalf("CreditOf = %d, want 90", got)
	}
	if got := cap.PendingPool("author-3"); got != -15 {
		t.Fatalf("PendingPool = %d, want -15", got)
	}
}

func TestExcessAdditionEntersPool(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	entry := mustPost(t, cap, "author-4", "evt-4", 25, 0)

	if entry.Applied != 10 {
		t.Fatalf("Applied = %d, want 10", entry.Applied)
	}
	if entry.Pooled != 15 {
		t.Fatalf("Pooled = %d, want 15", entry.Pooled)
	}
	if got := cap.CreditOf("author-4"); got != 110 {
		t.Fatalf("CreditOf = %d, want 110", got)
	}
	if got := cap.PendingPool("author-4"); got != 15 {
		t.Fatalf("PendingPool = %d, want 15", got)
	}
}

func TestDuplicateEventKeyIsIdempotent(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	first := mustPost(t, cap, "author-5", "evt-5", -25, 0)
	second, err := cap.PostEvent("author-5", "evt-5", -25, moderationDay(0))
	if err != nil {
		t.Fatalf("duplicate PostEvent failed: %v", err)
	}

	if second.Applied != first.Applied || second.Pooled != first.Pooled || second.Delta != first.Delta {
		t.Fatalf("duplicate entry = %+v, want %+v", second, first)
	}
	if got := cap.CreditOf("author-5"); got != 90 {
		t.Fatalf("CreditOf = %d, want 90 after duplicate", got)
	}
	if got := cap.PendingPool("author-5"); got != -15 {
		t.Fatalf("PendingPool = %d, want -15 after duplicate", got)
	}
	if got := len(cap.Ledger("author-5")); got != 1 {
		t.Fatalf("len(Ledger) = %d, want 1", got)
	}
}

func TestLedgerRecordsAppliedAndPooled(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	entry := mustPost(t, cap, "author-6", "evt-6", -25, 0)

	if entry.EventKey != "evt-6" {
		t.Fatalf("EventKey = %q, want evt-6", entry.EventKey)
	}
	if entry.Applied != -10 || entry.Pooled != -15 {
		t.Fatalf("entry = %+v, want applied -10 and pooled -15", entry)
	}
	ledger := cap.Ledger("author-6")
	if len(ledger) != 1 {
		t.Fatalf("len(Ledger) = %d, want 1", len(ledger))
	}
	if ledger[0] != entry {
		t.Fatalf("ledger entry = %+v, want %+v", ledger[0], entry)
	}
}

func TestNextDayReleaseUsesRemainingQuota(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	mustPost(t, cap, "author-7", "evt-7", -15, 0)

	released, err := cap.ReleasePool("author-7", moderationDay(1))
	if err != nil {
		t.Fatalf("ReleasePool failed: %v", err)
	}
	if released != -5 {
		t.Fatalf("released = %d, want -5", released)
	}
	if got := cap.CreditOf("author-7"); got != 85 {
		t.Fatalf("CreditOf = %d, want 85", got)
	}
	if got := cap.PendingPool("author-7"); got != 0 {
		t.Fatalf("PendingPool = %d, want 0", got)
	}
}

func TestReleasePoolStopsAtRemainingQuota(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	mustPost(t, cap, "author-8", "evt-8", -35, 0)

	released, err := cap.ReleasePool("author-8", moderationDay(1))
	if err != nil {
		t.Fatalf("ReleasePool failed: %v", err)
	}
	if released != -10 {
		t.Fatalf("released = %d, want -10", released)
	}
	if got := cap.PendingPool("author-8"); got != -15 {
		t.Fatalf("PendingPool = %d, want -15", got)
	}
	again, err := cap.ReleasePool("author-8", moderationDay(1))
	if err != nil {
		t.Fatalf("second ReleasePool failed: %v", err)
	}
	if again != 0 {
		t.Fatalf("second release = %d, want 0", again)
	}
	if got := cap.PendingPool("author-8"); got != -15 {
		t.Fatalf("PendingPool after second release = %d, want -15", got)
	}
}

func TestPoolRemainderCarriesToLaterDay(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	mustPost(t, cap, "author-9", "evt-9", -35, 0)

	if released, err := cap.ReleasePool("author-9", moderationDay(1)); err != nil || released != -10 {
		t.Fatalf("day 1 release = %d, %v, want -10, nil", released, err)
	}
	if released, err := cap.ReleasePool("author-9", moderationDay(2)); err != nil || released != -10 {
		t.Fatalf("day 2 release = %d, %v, want -10, nil", released, err)
	}
	if released, err := cap.ReleasePool("author-9", moderationDay(3)); err != nil || released != -5 {
		t.Fatalf("day 3 release = %d, %v, want -5, nil", released, err)
	}
	if got := cap.CreditOf("author-9"); got != 65 {
		t.Fatalf("CreditOf = %d, want 65", got)
	}
	if got := cap.PendingPool("author-9"); got != 0 {
		t.Fatalf("PendingPool = %d, want 0", got)
	}
}

func TestSettledDayRejectsNewEvents(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	mustPost(t, cap, "author-10", "evt-10", -5, 0)

	applied, err := cap.SettleDay("author-10", moderationDay(0))
	if err != nil {
		t.Fatalf("SettleDay failed: %v", err)
	}
	if applied != -5 {
		t.Fatalf("SettleDay = %d, want -5", applied)
	}
	_, err = cap.PostEvent("author-10", "evt-late", -1, moderationDay(0))
	if !errors.Is(err, impl.ErrDayClosed) {
		t.Fatalf("late PostEvent error = %v, want ErrDayClosed", err)
	}
}

func TestSettleDayReturnsDailyNet(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	mustPost(t, cap, "author-11", "evt-11a", -4, 0)
	mustPost(t, cap, "author-11", "evt-11b", -5, 0)
	mustPost(t, cap, "author-11", "evt-11c", 2, 0)

	applied, err := cap.SettleDay("author-11", moderationDay(0))
	if err != nil {
		t.Fatalf("SettleDay failed: %v", err)
	}
	if applied != -7 {
		t.Fatalf("SettleDay = %d, want -7", applied)
	}
	if got := cap.CreditOf("author-11"); got != 93 {
		t.Fatalf("CreditOf = %d, want 93", got)
	}
}

func TestDailyAddAndDeductCapsAreSeparate(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)

	add := mustPost(t, cap, "author-12", "evt-12a", 15, 0)
	if add.Applied != 10 || add.Pooled != 5 {
		t.Fatalf("addition entry = %+v, want applied 10 and pooled 5", add)
	}
	deduct := mustPost(t, cap, "author-12", "evt-12b", -15, 1)
	if deduct.Applied != -10 || deduct.Pooled != -5 {
		t.Fatalf("deduction entry = %+v, want applied -10 and pooled -5", deduct)
	}
	if got := cap.CreditOf("author-12"); got != 100 {
		t.Fatalf("CreditOf = %d, want 100", got)
	}
}

func TestTierOfFollowsCredit(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	mustPost(t, cap, "author-13", "evt-13a", -10, 0)
	if got := cap.TierOf("author-13"); got != impl.TierTrusted {
		t.Fatalf("tier after first deduction = %q, want %q", got, impl.TierTrusted)
	}
	mustPost(t, cap, "author-13", "evt-13b", -10, 1)
	if got := cap.TierOf("author-13"); got != impl.TierTrusted {
		t.Fatalf("tier at 80 = %q, want %q", got, impl.TierTrusted)
	}
	mustPost(t, cap, "author-13", "evt-13c", -10, 2)
	if got := cap.TierOf("author-13"); got != impl.TierNormal {
		t.Fatalf("tier at 70 = %q, want %q", got, impl.TierNormal)
	}
}

func TestSnapshotRestoreKeepsPoolAndCredit(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	mustPost(t, cap, "author-14", "evt-14", -25, 0)

	data, err := cap.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewModerationCreditDailyCap(0, 10, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.CreditOf("author-14"); got != 90 {
		t.Fatalf("restored CreditOf = %d, want 90", got)
	}
	if got := restored.PendingPool("author-14"); got != -15 {
		t.Fatalf("restored PendingPool = %d, want -15", got)
	}
	if got := len(restored.Ledger("author-14")); got != 1 {
		t.Fatalf("restored len(Ledger) = %d, want 1", got)
	}
}

func TestConcurrentPostEventsRespectDailyCap(t *testing.T) {
	cap := impl.NewModerationCreditDailyCap(100, 10, 10)
	var wg sync.WaitGroup
	errs := make(chan error, 100)

	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			entry, err := cap.PostEvent("author-15", fmt.Sprintf("evt-%03d", n), -1, moderationDay(0))
			if err != nil {
				errs <- err
				return
			}
			if entry.Applied != 0 && entry.Applied != -1 {
				errs <- fmt.Errorf("unexpected applied amount %d", entry.Applied)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent PostEvent failed: %v", err)
	}

	if got := cap.CreditOf("author-15"); got != 90 {
		t.Fatalf("CreditOf = %d, want 90", got)
	}
	if got := cap.PendingPool("author-15"); got != -90 {
		t.Fatalf("PendingPool = %d, want -90", got)
	}
	if got := len(cap.Ledger("author-15")); got != 100 {
		t.Fatalf("len(Ledger) = %d, want 100", got)
	}
	applied := 0
	for _, entry := range cap.Ledger("author-15") {
		if entry.Applied == -1 {
			applied++
		}
	}
	if applied != 10 {
		t.Fatalf("events applied that day = %d, want 10", applied)
	}
}
