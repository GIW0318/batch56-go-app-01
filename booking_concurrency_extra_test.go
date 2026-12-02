package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// TestConcurrentSubmissionsInterleavedWithExpiryScan builds a shared capacity
// pool, fills part of it with in-flight holds, then runs concurrent booking
// submissions while an expiry scan releases holds. It verifies that capacity is
// never oversold and that every released hold is returned exactly once.
func TestConcurrentSubmissionsInterleavedWithExpiryScan(t *testing.T) {
	base := time.Date(2026, 3, 7, 9, 0, 0, 0, time.UTC)
	const capacity = 5
	book := NewRestrictionBook(capacity)

	// Two restricted customers open appeals and keep two slots on hold.
	for i := 0; i < 2; i++ {
		customerID := fmt.Sprintf("held-cust-%d", i)
		if err := book.ApplyRestriction(customerID, ReasonPaymentOverdue); err != nil {
			t.Fatalf("ApplyRestriction: %v", err)
		}
		appealID, err := book.OpenAppeal(customerID, ReasonPaymentOverdue)
		if err != nil {
			t.Fatalf("OpenAppeal: %v", err)
		}
		if _, err := book.HoldSlot(appealID, fmt.Sprintf("held-slot-%d", i), base, time.Hour); err != nil {
			t.Fatalf("HoldSlot: %v", err)
		}
	}
	if got := book.CapacityUsed(); got != 2 {
		t.Fatalf("CapacityUsed before storm = %d, want 2", got)
	}

	// Two unrestricted customers take the remaining free capacity.
	for i := 0; i < 2; i++ {
		if _, err := book.SubmitBooking(fmt.Sprintf("free-cust-%d", i), fmt.Sprintf("free-slot-%d", i), base); err != nil {
			t.Fatalf("seed SubmitBooking: %v", err)
		}
	}
	if got := book.CapacityUsed(); got != 4 {
		t.Fatalf("CapacityUsed after seed bookings = %d, want 4", got)
	}

	var wg sync.WaitGroup
	var counterMu sync.Mutex
	confirmed := 0
	capacityFull := 0
	denials := 0
	unexpected := 0

	// 15 concurrent customers racing for whatever capacity the expiry scan frees.
	for i := 0; i < 15; i++ {
		customerID := fmt.Sprintf("storm-cust-%02d", i)
		wg.Add(1)
		go func(i int, customerID string) {
			defer wg.Done()
			res, err := book.SubmitBooking(customerID, fmt.Sprintf("storm-slot-%02d", i), base.Add(time.Minute))
			switch {
			case err == nil && res.Booking != nil:
				counterMu.Lock()
				confirmed++
				counterMu.Unlock()
			case errors.Is(err, ErrCapacityFull):
				counterMu.Lock()
				capacityFull++
				counterMu.Unlock()
			case err == nil && res.Denial != nil:
				counterMu.Lock()
				denials++
				counterMu.Unlock()
			default:
				counterMu.Lock()
				unexpected++
				counterMu.Unlock()
				t.Errorf("unexpected SubmitBooking result: res=%+v err=%v", res, err)
			}
		}(i, customerID)
	}

	// The expiry scan races with the submissions; both holds are due.
	expireAt := base.Add(2 * time.Hour)
	wg.Add(1)
	go func() {
		defer wg.Done()
		book.ExpireHolds(expireAt)
	}()
	wg.Wait()

	if unexpected != 0 {
		t.Fatalf("unexpected results = %d, want 0", unexpected)
	}
	if denials != 0 {
		t.Fatalf("unrestricted storm produced %d denials, want 0", denials)
	}

	// One slot was already free at the start (4/5) and at most two hold slots
	// can open up, so at most three storm bookings win.
	if confirmed > 3 {
		t.Fatalf("confirmed storm bookings = %d, want at most 3", confirmed)
	}
	if confirmed+capacityFull != 15 {
		t.Fatalf("confirmed %d + capacityFull %d = %d, want 15", confirmed, capacityFull, confirmed+capacityFull)
	}

	// Repeated scan must be a no-op and never count the same holds twice.
	if got := book.ExpireHolds(expireAt); got != 0 {
		t.Fatalf("second ExpireHolds = %d, want 0", got)
	}
	if got := book.ExpireHolds(expireAt.Add(time.Hour)); got != 0 {
		t.Fatalf("third ExpireHolds = %d, want 0", got)
	}

	used := book.CapacityUsed()
	bookingCount := len(book.Bookings())
	if used != bookingCount {
		t.Fatalf("after expiry CapacityUsed = %d but bookings = %d; no held capacity may remain", used, bookingCount)
	}
	if used > capacity {
		t.Fatalf("CapacityUsed = %d exceeds capacity %d (oversold)", used, capacity)
	}
	// Seed bookings (2) plus however many storm requests won free/freed capacity.
	if bookingCount != 2+confirmed {
		t.Fatalf("Bookings = %d, want %d", bookingCount, 2+confirmed)
	}

	t.Logf("capacity=%d seed=2 holds=2 -> expired; storm confirmed=%d capacityFull=%d; final CapacityUsed=%d Bookings=%d",
		capacity, confirmed, capacityFull, used, bookingCount)
}

// TestExpiryRacingAppealResolution repeats the "expiry and verdict at the same
// instant" race. Whichever path lands first wins; the other path must only
// observe the result and never release or convert the same hold twice.
func TestExpiryRacingAppealResolution(t *testing.T) {
	base := time.Date(2026, 3, 7, 14, 0, 0, 0, time.UTC)

	for iter := 0; iter < 50; iter++ {
		book := NewRestrictionBook(4)
		customerID := fmt.Sprintf("race-cust-%d", iter)
		if err := book.ApplyRestriction(customerID, ReasonPaymentOverdue); err != nil {
			t.Fatalf("ApplyRestriction: %v", err)
		}
		appealID, err := book.OpenAppeal(customerID, ReasonPaymentOverdue)
		if err != nil {
			t.Fatalf("OpenAppeal: %v", err)
		}
		hold, err := book.HoldSlot(appealID, "race-slot", base, time.Hour)
		if err != nil {
			t.Fatalf("HoldSlot: %v", err)
		}

		decisionAt := base.Add(time.Hour)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			book.ExpireHolds(decisionAt)
		}()
		go func() {
			defer wg.Done()
			_ = book.ResolveAppeal(appealID, iter%2 == 0, decisionAt)
		}()
		wg.Wait()

		stored, ok := book.HoldOf(hold.ID)
		if !ok {
			t.Fatalf("hold disappeared after race")
		}
		switch stored.Status {
		case HoldReleased, HoldConverted:
		default:
			t.Fatalf("iter %d: hold status = %q, want released or converted", iter, stored.Status)
		}

		// Capacity accounting must be consistent regardless of which path won.
		used := book.CapacityUsed()
		bookingCount := len(book.Bookings())
		if used != bookingCount {
			t.Fatalf("iter %d: CapacityUsed = %d, Bookings = %d", iter, used, bookingCount)
		}
		if used > 4 {
			t.Fatalf("iter %d: oversold, CapacityUsed = %d", iter, used)
		}
		// Manual release after the race is idempotent for released holds and an
		// explicit error for converted ones; capacity never changes.
		err = book.ReleaseHold(hold.ID, decisionAt)
		switch stored.Status {
		case HoldConverted:
			if !errors.Is(err, ErrHoldConverted) {
				t.Fatalf("iter %d: converted hold release err = %v, want ErrHoldConverted", iter, err)
			}
		case HoldReleased:
			if err != nil {
				t.Fatalf("iter %d: idempotent release err = %v", iter, err)
			}
		}
		if got := book.CapacityUsed(); got != used {
			t.Fatalf("iter %d: capacity changed from %d to %d after release path", iter, used, got)
		}
		if got := book.ExpireHolds(decisionAt.Add(time.Hour)); got != 0 {
			t.Fatalf("iter %d: repeated expiry scan released %d holds", iter, got)
		}
	}
}

// TestHandoverBoardStory walks the end-to-end chain from the handover board:
// four restricted submissions, an appeal hold that occupies capacity while
// staying invisible as a booking, rejection, delayed capacity return, and a
// loyal customer only then getting the slot.
func TestHandoverBoardStory(t *testing.T) {
	morning := time.Date(2026, 3, 7, 9, 30, 0, 0, time.UTC)
	book := NewRestrictionBook(1)

	overdue := "overdue-cust"
	if err := book.ApplyRestriction(overdue, ReasonPaymentOverdue); err != nil {
		t.Fatalf("ApplyRestriction: %v", err)
	}

	// Four restricted submissions: four denial records, zero bookings, and no
	// hold created by submission itself.
	for i := 0; i < 4; i++ {
		res, err := book.SubmitBooking(overdue, "afternoon-slot", morning.Add(time.Duration(i)*15*time.Minute))
		if err != nil || res.Denial == nil || res.Booking != nil {
			t.Fatalf("restricted submission %d = %+v, %v", i, res, err)
		}
	}
	if got := book.DenialCount(overdue); got != 4 {
		t.Fatalf("DenialCount = %d, want 4", got)
	}

	// Appeal hold occupies the only capacity unit but never looks like a booking.
	appealID, err := book.OpenAppeal(overdue, ReasonPaymentOverdue)
	if err != nil {
		t.Fatalf("OpenAppeal: %v", err)
	}
	hold, err := book.HoldSlot(appealID, "afternoon-slot", morning, 2*time.Hour)
	if err != nil {
		t.Fatalf("HoldSlot: %v", err)
	}
	if got := book.CapacityUsed(); got != 1 {
		t.Fatalf("CapacityUsed with hold = %d, want 1", got)
	}
	if got := len(book.Bookings()); got != 0 {
		t.Fatalf("hold leaked into bookings: %d", got)
	}
	if _, err := book.SubmitBooking("other-cust", "afternoon-slot", morning); !errors.Is(err, ErrCapacityFull) {
		t.Fatalf("other customer error = %v, want ErrCapacityFull", err)
	}

	// Rejection releases the hold immediately; the customer gains one more
	// denial from the verdict itself.
	rejectAt := morning.Add(30 * time.Minute)
	if err := book.ResolveAppeal(appealID, false, rejectAt); err != nil {
		t.Fatalf("ResolveAppeal reject: %v", err)
	}
	if got := book.DenialCount(overdue); got != 5 {
		t.Fatalf("DenialCount after rejection = %d, want 5", got)
	}
	stored, _ := book.HoldOf(hold.ID)
	if stored.Status != HoldReleased {
		t.Fatalf("hold status = %q, want released", stored.Status)
	}
	if got := book.CapacityUsed(); got != 0 {
		t.Fatalf("CapacityUsed after rejection = %d, want 0", got)
	}

	// A second verdict is rejected, and lifting the restriction changes nothing
	// about the closed appeal or its past denial ledger.
	if err := book.ResolveAppeal(appealID, false, rejectAt); !errors.Is(err, ErrAppealResolved) {
		t.Fatalf("second ResolveAppeal err = %v, want ErrAppealResolved", err)
	}
	if err := book.LiftRestriction(overdue); err != nil {
		t.Fatalf("LiftRestriction: %v", err)
	}
	appeal, _ := book.AppealOf(appealID)
	if appeal.Status != AppealRejected || book.DenialCount(overdue) != 5 {
		t.Fatalf("lift reopened history: appeal=%q denials=%d", appeal.Status, book.DenialCount(overdue))
	}

	// The loyal customer can now be confirmed into the freed slot.
	res, err := book.SubmitBooking("loyal-cust", "afternoon-slot", rejectAt.Add(2*time.Hour))
	if err != nil || res.Booking == nil {
		t.Fatalf("loyal customer booking = %+v, %v", res, err)
	}
	if got := book.CapacityUsed(); got != 1 || len(book.Bookings()) != 1 {
		t.Fatalf("final state CapacityUsed=%d Bookings=%d, want 1/1", book.CapacityUsed(), len(book.Bookings()))
	}
}
