package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-booking-08"
)

var bookingBase = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func mustRestrict(t *testing.T, book *impl.RestrictionAppeal, customerID string) {
	t.Helper()
	if err := book.ApplyRestriction(customerID, impl.ReasonPaymentOverdue); err != nil {
		t.Fatalf("ApplyRestriction(%q) failed: %v", customerID, err)
	}
}

func mustAppeal(t *testing.T, book *impl.RestrictionAppeal, customerID string) string {
	t.Helper()
	appealID, err := book.OpenAppeal(customerID, impl.ReasonPaymentOverdue)
	if err != nil {
		t.Fatalf("OpenAppeal(%q) failed: %v", customerID, err)
	}
	if appealID == "" {
		t.Fatalf("OpenAppeal(%q) returned an empty id", customerID)
	}
	return appealID
}

func mustHold(t *testing.T, book *impl.RestrictionAppeal, appealID, slot string, ttl time.Duration) impl.AppealHold {
	t.Helper()
	hold, err := book.HoldSlot(appealID, slot, bookingBase, ttl)
	if err != nil {
		t.Fatalf("HoldSlot(%q, %q) failed: %v", appealID, slot, err)
	}
	if hold.ID == "" {
		t.Fatalf("HoldSlot(%q, %q) returned an empty id", appealID, slot)
	}
	return hold
}

func TestRestrictedRequestProducesDenialRecord(t *testing.T) {
	book := impl.NewRestrictionBook(3)
	mustRestrict(t, book, "cust-1")

	res, err := book.SubmitBooking("cust-1", "slot-a", bookingBase)
	if err != nil {
		t.Fatalf("SubmitBooking returned error: %v", err)
	}
	if res.Booking != nil {
		t.Fatalf("restricted request created booking %+v", res.Booking)
	}
	if res.Denial == nil {
		t.Fatalf("restricted request did not produce a denial record")
	}
	if res.Denial.Reason != impl.ReasonPaymentOverdue {
		t.Fatalf("denial reason = %q, want %q", res.Denial.Reason, impl.ReasonPaymentOverdue)
	}
	if got := book.DenialCount("cust-1"); got != 1 {
		t.Fatalf("DenialCount = %d, want 1", got)
	}
	if got := len(book.Bookings()); got != 0 {
		t.Fatalf("len(Bookings) = %d, want 0", got)
	}
}

func TestUnknownRestrictionReasonRejected(t *testing.T) {
	book := impl.NewRestrictionBook(2)

	err := book.ApplyRestriction("cust-2", impl.ReasonCode("free_text"))
	if !errors.Is(err, impl.ErrUnknownReason) {
		t.Fatalf("ApplyRestriction error = %v, want ErrUnknownReason", err)
	}
	if got, ok := book.RestrictionOf("cust-2"); ok && got.Active {
		t.Fatalf("unknown reason activated a restriction: %+v", got)
	}
}

func TestUnrestrictedBookingConfirmed(t *testing.T) {
	book := impl.NewRestrictionBook(2)

	res, err := book.SubmitBooking("cust-3", "slot-b", bookingBase)
	if err != nil {
		t.Fatalf("SubmitBooking returned error: %v", err)
	}
	if res.Booking == nil {
		t.Fatalf("expected a confirmed booking, got %+v", res)
	}
	if res.Booking.ID == "" {
		t.Fatalf("confirmed booking has an empty id")
	}
	if res.Booking.Slot != "slot-b" {
		t.Fatalf("booking slot = %q, want %q", res.Booking.Slot, "slot-b")
	}
	if got := len(book.Bookings()); got != 1 {
		t.Fatalf("len(Bookings) = %d, want 1", got)
	}
	if got := book.CapacityUsed(); got != 1 {
		t.Fatalf("CapacityUsed = %d, want 1", got)
	}
}

func TestCapacityEnforcedForConfirmedBookings(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	for i := 0; i < 2; i++ {
		res, err := book.SubmitBooking(fmt.Sprintf("cust-%d", i), fmt.Sprintf("slot-%d", i), bookingBase)
		if err != nil {
			t.Fatalf("SubmitBooking %d returned error: %v", i, err)
		}
		if res.Booking == nil {
			t.Fatalf("SubmitBooking %d produced no booking", i)
		}
	}

	_, err := book.SubmitBooking("cust-over", "slot-over", bookingBase)
	if !errors.Is(err, impl.ErrCapacityFull) {
		t.Fatalf("overflow error = %v, want ErrCapacityFull", err)
	}
	if got := len(book.Bookings()); got != 2 {
		t.Fatalf("len(Bookings) = %d, want 2", got)
	}
}

func TestHoldRequiresOpenAppeal(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-5")

	_, err := book.HoldSlot("appeal-missing", "slot-a", bookingBase, time.Hour)
	if !errors.Is(err, impl.ErrAppealNotFound) {
		t.Fatalf("HoldSlot error = %v, want ErrAppealNotFound", err)
	}
	if got := book.CapacityUsed(); got != 0 {
		t.Fatalf("CapacityUsed = %d, want 0", got)
	}
}

func TestHoldExpiryIsAbsolute(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-6")
	appealID := mustAppeal(t, book, "cust-6")

	hold := mustHold(t, book, appealID, "slot-a", 90*time.Minute)
	want := bookingBase.Add(90 * time.Minute)
	if !hold.ExpiresAt.Equal(want) {
		t.Fatalf("hold expiry = %v, want %v", hold.ExpiresAt, want)
	}
	if hold.Status != impl.HoldHeld {
		t.Fatalf("hold status = %q, want %q", hold.Status, impl.HoldHeld)
	}
}

func TestHoldIsNotAConfirmedBooking(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-7")
	appealID := mustAppeal(t, book, "cust-7")
	hold := mustHold(t, book, appealID, "slot-a", time.Hour)

	if got := len(book.Bookings()); got != 0 {
		t.Fatalf("a hold created %d confirmed bookings, want 0", got)
	}
	stored, ok := book.HoldOf(hold.ID)
	if !ok {
		t.Fatalf("HoldOf(%q) did not find the hold", hold.ID)
	}
	if stored.Status != impl.HoldHeld {
		t.Fatalf("stored hold status = %q, want %q", stored.Status, impl.HoldHeld)
	}
}

func TestDuplicateRequestsAccumulateDenials(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-8")

	for i := 0; i < 3; i++ {
		res, err := book.SubmitBooking("cust-8", "slot-a", bookingBase)
		if err != nil {
			t.Fatalf("SubmitBooking %d returned error: %v", i, err)
		}
		if res.Denial == nil {
			t.Fatalf("SubmitBooking %d produced no denial record", i)
		}
	}
	if got := book.DenialCount("cust-8"); got != 3 {
		t.Fatalf("DenialCount = %d, want 3", got)
	}
}

func TestDuplicateRequestKeepsHoldUnchanged(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-9")
	appealID := mustAppeal(t, book, "cust-9")
	hold := mustHold(t, book, appealID, "slot-a", 2*time.Hour)

	for i := 0; i < 2; i++ {
		res, err := book.SubmitBooking("cust-9", "slot-a", bookingBase.Add(time.Duration(i+1)*time.Minute))
		if err != nil {
			t.Fatalf("repeated SubmitBooking %d returned error: %v", i, err)
		}
		if res.Denial == nil {
			t.Fatalf("repeated SubmitBooking %d produced no denial record", i)
		}
	}

	after, ok := book.HoldOf(hold.ID)
	if !ok {
		t.Fatalf("HoldOf(%q) did not find the hold", hold.ID)
	}
	if !after.ExpiresAt.Equal(hold.ExpiresAt) {
		t.Fatalf("repeated requests moved the expiry from %v to %v", hold.ExpiresAt, after.ExpiresAt)
	}
	if after.Status != impl.HoldHeld {
		t.Fatalf("repeated requests changed hold status to %q", after.Status)
	}
	if got := book.DenialCount("cust-9"); got != 2 {
		t.Fatalf("DenialCount = %d, want 2", got)
	}
}

func TestApprovalConvertsHoldToBooking(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-10")
	appealID := mustAppeal(t, book, "cust-10")
	hold := mustHold(t, book, appealID, "slot-c", time.Hour)

	if err := book.ResolveAppeal(appealID, true, bookingBase.Add(10*time.Minute)); err != nil {
		t.Fatalf("ResolveAppeal(approve) failed: %v", err)
	}

	after, ok := book.HoldOf(hold.ID)
	if !ok {
		t.Fatalf("HoldOf(%q) did not find the hold", hold.ID)
	}
	if after.Status != impl.HoldConverted {
		t.Fatalf("hold status = %q, want %q", after.Status, impl.HoldConverted)
	}
	bookings := book.Bookings()
	if len(bookings) != 1 {
		t.Fatalf("len(Bookings) = %d, want 1", len(bookings))
	}
	if bookings[0].Slot != "slot-c" || bookings[0].CustomerID != "cust-10" {
		t.Fatalf("converted booking = %+v, want slot-c for cust-10", bookings[0])
	}
	if got := book.CapacityUsed(); got != 1 {
		t.Fatalf("CapacityUsed = %d, want 1", got)
	}
}

func TestRejectionReleasesHold(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-11")
	appealID := mustAppeal(t, book, "cust-11")
	hold := mustHold(t, book, appealID, "slot-d", time.Hour)

	if err := book.ResolveAppeal(appealID, false, bookingBase.Add(10*time.Minute)); err != nil {
		t.Fatalf("ResolveAppeal(reject) failed: %v", err)
	}

	after, ok := book.HoldOf(hold.ID)
	if !ok {
		t.Fatalf("HoldOf(%q) did not find the hold", hold.ID)
	}
	if after.Status != impl.HoldReleased {
		t.Fatalf("hold status = %q, want %q", after.Status, impl.HoldReleased)
	}
	if got := len(book.Bookings()); got != 0 {
		t.Fatalf("rejection created %d bookings, want 0", got)
	}
	if got := book.CapacityUsed(); got != 0 {
		t.Fatalf("CapacityUsed = %d, want 0", got)
	}
	if got := book.DenialCount("cust-11"); got != 1 {
		t.Fatalf("DenialCount = %d, want 1", got)
	}
}

func TestReleaseHoldIsIdempotent(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-12")
	appealID := mustAppeal(t, book, "cust-12")
	hold := mustHold(t, book, appealID, "slot-e", time.Hour)

	if err := book.ReleaseHold(hold.ID, bookingBase.Add(5*time.Minute)); err != nil {
		t.Fatalf("first ReleaseHold failed: %v", err)
	}
	if got := book.CapacityUsed(); got != 0 {
		t.Fatalf("CapacityUsed after release = %d, want 0", got)
	}
	if err := book.ReleaseHold(hold.ID, bookingBase.Add(6*time.Minute)); err != nil {
		t.Fatalf("second ReleaseHold failed: %v", err)
	}
	if got := book.CapacityUsed(); got != 0 {
		t.Fatalf("CapacityUsed after repeated release = %d, want 0", got)
	}
	after, ok := book.HoldOf(hold.ID)
	if !ok {
		t.Fatalf("HoldOf(%q) did not find the hold", hold.ID)
	}
	if after.Status != impl.HoldReleased {
		t.Fatalf("hold status = %q, want %q", after.Status, impl.HoldReleased)
	}
}

func TestExpireHoldsReleasesCapacity(t *testing.T) {
	book := impl.NewRestrictionBook(3)
	mustRestrict(t, book, "cust-13")
	appealID := mustAppeal(t, book, "cust-13")
	first := mustHold(t, book, appealID, "slot-f", time.Hour)
	second := mustHold(t, book, appealID, "slot-g", time.Hour)

	released := book.ExpireHolds(bookingBase.Add(2 * time.Hour))
	if released != 2 {
		t.Fatalf("ExpireHolds = %d, want 2", released)
	}
	if got := book.CapacityUsed(); got != 0 {
		t.Fatalf("CapacityUsed after expiry = %d, want 0", got)
	}
	for _, id := range []string{first.ID, second.ID} {
		after, ok := book.HoldOf(id)
		if !ok {
			t.Fatalf("HoldOf(%q) did not find the hold", id)
		}
		if after.Status != impl.HoldReleased {
			t.Fatalf("hold %q status = %q, want %q", id, after.Status, impl.HoldReleased)
		}
	}
}

func TestLiftRestrictionAllowsLaterBooking(t *testing.T) {
	book := impl.NewRestrictionBook(2)
	mustRestrict(t, book, "cust-14")

	if err := book.LiftRestriction("cust-14"); err != nil {
		t.Fatalf("LiftRestriction failed: %v", err)
	}
	res, err := book.SubmitBooking("cust-14", "slot-h", bookingBase)
	if err != nil {
		t.Fatalf("SubmitBooking after lift returned error: %v", err)
	}
	if res.Booking == nil {
		t.Fatalf("expected a booking after lifting the restriction, got %+v", res)
	}
	if got := book.DenialCount("cust-14"); got != 0 {
		t.Fatalf("DenialCount = %d, want 0", got)
	}
}

func TestConcurrentBookingsNeverOversell(t *testing.T) {
	book := impl.NewRestrictionBook(5)
	var wg sync.WaitGroup
	var mu sync.Mutex
	confirmed := 0

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := book.SubmitBooking(fmt.Sprintf("cust-%02d", i), fmt.Sprintf("slot-%02d", i), bookingBase)
			if err != nil {
				if !errors.Is(err, impl.ErrCapacityFull) {
					t.Errorf("unexpected SubmitBooking error: %v", err)
				}
				return
			}
			if res.Booking == nil {
				t.Errorf("SubmitBooking returned neither booking nor error")
				return
			}
			mu.Lock()
			confirmed++
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if confirmed != 5 {
		t.Fatalf("confirmed bookings = %d, want 5", confirmed)
	}
	if got := len(book.Bookings()); got != 5 {
		t.Fatalf("len(Bookings) = %d, want 5", got)
	}
}
