package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-booking-10"
)

func mustRegisterPrice(t *testing.T, s *impl.SnapshotStore, id string, price, window, minutes int) {
	t.Helper()
	err := s.RegisterPriceVersion(impl.PriceVersion{
		ID:                id,
		NightlyPrice:      price,
		CancelWindowHours: window,
		ServiceMinutes:    minutes,
	})
	if err != nil {
		t.Fatalf("register price version %q: %v", id, err)
	}
}

func mustConfirm(t *testing.T, s *impl.SnapshotStore, bookingID, versionID string, at int64) impl.ConfirmationSnapshot {
	t.Helper()
	snap, err := s.ConfirmBooking(bookingID, versionID, at)
	if err != nil {
		t.Fatalf("confirm booking %q: %v", bookingID, err)
	}
	return snap
}

func TestRegisterPriceVersionRejectsInvalid(t *testing.T) {
	s := impl.NewSnapshotStore()
	if err := s.RegisterPriceVersion(impl.PriceVersion{ID: "", NightlyPrice: 100, CancelWindowHours: 1, ServiceMinutes: 60}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty id: got %v", err)
	}
	if err := s.RegisterPriceVersion(impl.PriceVersion{ID: "v1", NightlyPrice: 0, CancelWindowHours: 1, ServiceMinutes: 60}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero price: got %v", err)
	}
	if err := s.RegisterPriceVersion(impl.PriceVersion{ID: "v1", NightlyPrice: 100, CancelWindowHours: -1, ServiceMinutes: 60}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("negative window: got %v", err)
	}
	if err := s.RegisterPriceVersion(impl.PriceVersion{ID: "v1", NightlyPrice: 100, CancelWindowHours: 1, ServiceMinutes: 0}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero minutes: got %v", err)
	}
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	if err := s.RegisterPriceVersion(impl.PriceVersion{ID: "v1", NightlyPrice: 12000, CancelWindowHours: 24, ServiceMinutes: 90}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("duplicate id: got %v", err)
	}
}

func TestConfirmFreezesPriceAndTerms(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	snap := mustConfirm(t, s, "bk-1", "v1", 1000)
	if snap.BookingID != "bk-1" || snap.Version != 1 || snap.PriceVersionID != "v1" {
		t.Fatalf("unexpected snapshot identity: %+v", snap)
	}
	if snap.NightlyPrice != 12000 || snap.CancelWindowHours != 24 || snap.ServiceMinutes != 90 || snap.ConfirmedAt != 1000 {
		t.Fatalf("unexpected frozen terms: %+v", snap)
	}
	status, err := s.StatusOf("bk-1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != impl.StatusConfirmed {
		t.Fatalf("status = %q, want %q", status, impl.StatusConfirmed)
	}
}

func TestRepeatedConfirmReturnsSameSnapshot(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	mustRegisterPrice(t, s, "v2", 15000, 48, 120)
	first := mustConfirm(t, s, "bk-1", "v1", 1000)
	second, err := s.ConfirmBooking("bk-1", "v2", 2000)
	if err != nil {
		t.Fatalf("second confirm: %v", err)
	}
	if second != first {
		t.Fatalf("second confirm changed snapshot: %+v vs %+v", second, first)
	}
	audit, err := s.AuditSnapshot("bk-1")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if len(audit) != 1 || audit[0].Version != 1 {
		t.Fatalf("audit = %+v, want one version 1 entry", audit)
	}
}

func TestReconfirmAfterConfirmReturnsOriginal(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	first := mustConfirm(t, s, "bk-1", "v1", 1000)
	again, err := s.ReconfirmBooking("bk-1")
	if err != nil {
		t.Fatalf("reconfirm: %v", err)
	}
	if again != first {
		t.Fatalf("reconfirm returned another snapshot: %+v", again)
	}
	frozen, err := s.FreezeSnapshot("bk-1")
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if frozen != first {
		t.Fatalf("freeze returned another snapshot: %+v", frozen)
	}
}

func TestSnapshotIsReadOnly(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	first := mustConfirm(t, s, "bk-1", "v1", 1000)
	amended, err := s.AmendSnapshot("bk-1", 1)
	if !errors.Is(err, impl.ErrSnapshotReadOnly) {
		t.Fatalf("amend: got %v, want read-only error", err)
	}
	if amended != (impl.ConfirmationSnapshot{}) {
		t.Fatalf("amend returned a snapshot: %+v", amended)
	}
	frozen, err := s.FreezeSnapshot("bk-1")
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if frozen.NightlyPrice != first.NightlyPrice || frozen.Version != first.Version {
		t.Fatalf("snapshot changed after amend attempt: %+v", frozen)
	}
}

func TestPriceChangeDoesNotTouchConfirmedSnapshot(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	mustConfirm(t, s, "bk-1", "v1", 1000)
	mustRegisterPrice(t, s, "v2", 15000, 48, 120)
	frozen, err := s.FreezeSnapshot("bk-1")
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if frozen.NightlyPrice != 12000 || frozen.PriceVersionID != "v1" {
		t.Fatalf("confirmed snapshot was rewritten: %+v", frozen)
	}
	delta, err := s.QuoteChange("bk-1", "v2")
	if err != nil {
		t.Fatalf("quote change: %v", err)
	}
	if delta != 3000 {
		t.Fatalf("quote delta = %d, want 3000", delta)
	}
	frozen, err = s.FreezeSnapshot("bk-1")
	if err != nil {
		t.Fatalf("freeze again: %v", err)
	}
	if frozen.NightlyPrice != 12000 {
		t.Fatalf("quote change rewrote snapshot: %+v", frozen)
	}
	newSnap := mustConfirm(t, s, "bk-2", "v2", 3000)
	if newSnap.NightlyPrice != 15000 || newSnap.CancelWindowHours != 48 {
		t.Fatalf("new confirmation did not use new price: %+v", newSnap)
	}
}

func TestRetiredVersionRejectedForNewConfirm(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v2", 15000, 48, 120)
	if err := s.RetirePriceVersion("v2"); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if _, err := s.ConfirmBooking("bk-2", "v2", 1000); !errors.Is(err, impl.ErrPriceVersionRetired) {
		t.Fatalf("confirm on retired version: got %v", err)
	}
	if _, err := s.StatusOf("bk-2"); !errors.Is(err, impl.ErrBookingUnknown) {
		t.Fatalf("retired confirm created a booking: got %v", err)
	}
}

func TestRetireIsIdempotentAndUnknownRejected(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	if err := s.RetirePriceVersion("v9"); !errors.Is(err, impl.ErrPriceVersionUnknown) {
		t.Fatalf("retire unknown: got %v", err)
	}
	if err := s.RetirePriceVersion("v1"); err != nil {
		t.Fatalf("first retire: %v", err)
	}
	if err := s.RetirePriceVersion("v1"); err != nil {
		t.Fatalf("second retire should be idempotent: %v", err)
	}
}

func TestRescheduleToActiveVersionCreatesNextSnapshot(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	mustRegisterPrice(t, s, "v2", 15000, 48, 120)
	mustConfirm(t, s, "bk-1", "v1", 1000)
	outcome, err := s.RescheduleBooking("bk-1", "v2", 2000)
	if err != nil {
		t.Fatalf("reschedule: %v", err)
	}
	if outcome.ManualReview {
		t.Fatalf("active version reschedule went to manual review: %+v", outcome)
	}
	if outcome.Status != impl.StatusRescheduled {
		t.Fatalf("status = %q, want %q", outcome.Status, impl.StatusRescheduled)
	}
	snap := outcome.Snapshot
	if snap.Version != 2 || snap.PriceVersionID != "v2" || snap.NightlyPrice != 15000 || snap.CancelWindowHours != 48 || snap.ServiceMinutes != 120 || snap.ConfirmedAt != 2000 {
		t.Fatalf("unexpected reschedule snapshot: %+v", snap)
	}
	audit, err := s.AuditSnapshot("bk-1")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if len(audit) != 2 || audit[0].Version != 1 || audit[1].Version != 2 {
		t.Fatalf("audit = %+v, want versions 1 and 2", audit)
	}
	if audit[1].Reason != impl.ReasonRescheduled {
		t.Fatalf("audit reason = %q, want %q", audit[1].Reason, impl.ReasonRescheduled)
	}
}

func TestRescheduleOnRetiredVersionGoesToManualReview(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	mustRegisterPrice(t, s, "v2", 15000, 48, 120)
	mustConfirm(t, s, "bk-1", "v1", 1000)
	if err := s.RetirePriceVersion("v1"); err != nil {
		t.Fatalf("retire v1: %v", err)
	}
	outcome, err := s.RescheduleBooking("bk-1", "v2", 2000)
	if err != nil {
		t.Fatalf("reschedule: %v", err)
	}
	if !outcome.ManualReview {
		t.Fatalf("retired price version did not go to manual review: %+v", outcome)
	}
	if outcome.Status != impl.StatusRescheduling {
		t.Fatalf("status = %q, want %q", outcome.Status, impl.StatusRescheduling)
	}
	if outcome.Reason != impl.ReasonPriceVersionRetired {
		t.Fatalf("reason = %q, want %q", outcome.Reason, impl.ReasonPriceVersionRetired)
	}
}

func TestRescheduleOnDraftRejected(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	if err := s.CreateBooking("bk-3"); err != nil {
		t.Fatalf("create booking: %v", err)
	}
	if _, err := s.RescheduleBooking("bk-3", "v1", 1000); !errors.Is(err, impl.ErrBookingState) {
		t.Fatalf("reschedule draft: got %v", err)
	}
	snap := mustConfirm(t, s, "bk-3", "v1", 1500)
	if snap.Version != 1 || snap.ConfirmedAt != 1500 {
		t.Fatalf("draft confirmation wrong: %+v", snap)
	}
}

func TestCompletedBookingCannotReschedule(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	mustRegisterPrice(t, s, "v2", 15000, 48, 120)
	mustConfirm(t, s, "bk-1", "v1", 1000)
	frozen, err := s.FulfillBooking("bk-1")
	if err != nil {
		t.Fatalf("fulfill: %v", err)
	}
	if frozen.NightlyPrice != 12000 || frozen.Version != 1 {
		t.Fatalf("fulfill returned wrong snapshot: %+v", frozen)
	}
	status, err := s.StatusOf("bk-1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != impl.StatusCompleted {
		t.Fatalf("status = %q, want %q", status, impl.StatusCompleted)
	}
	if _, err := s.RescheduleBooking("bk-1", "v2", 2000); !errors.Is(err, impl.ErrBookingState) {
		t.Fatalf("reschedule completed: got %v", err)
	}
}

func TestConcurrentConfirmYieldsSingleSnapshot(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	const workers = 8
	snaps := make([]impl.ConfirmationSnapshot, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			snaps[idx], errs[idx] = s.ConfirmBooking("bk-c", "v1", 1000)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	for i := 1; i < workers; i++ {
		if snaps[i] != snaps[0] {
			t.Fatalf("worker %d got %+v, want %+v", i, snaps[i], snaps[0])
		}
	}
	if snaps[0].Version != 1 {
		t.Fatalf("version = %d, want 1", snaps[0].Version)
	}
	audit, err := s.AuditSnapshot("bk-c")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if len(audit) != 1 {
		t.Fatalf("audit has %d entries, want 1", len(audit))
	}
}

func TestQuoteChangeRequiresConfirmedSnapshot(t *testing.T) {
	s := impl.NewSnapshotStore()
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	if _, err := s.QuoteChange("missing", "v1"); !errors.Is(err, impl.ErrBookingUnknown) {
		t.Fatalf("quote unknown booking: got %v", err)
	}
	if err := s.CreateBooking("bk-d"); err != nil {
		t.Fatalf("create booking: %v", err)
	}
	if _, err := s.QuoteChange("bk-d", "v1"); !errors.Is(err, impl.ErrBookingState) {
		t.Fatalf("quote draft booking: got %v", err)
	}
	mustConfirm(t, s, "bk-d", "v1", 1000)
	if _, err := s.QuoteChange("bk-d", "v9"); !errors.Is(err, impl.ErrPriceVersionUnknown) {
		t.Fatalf("quote unknown version: got %v", err)
	}
}

func TestGuardPriceVersionChecksExistenceAndRetirement(t *testing.T) {
	s := impl.NewSnapshotStore()
	if err := s.GuardPriceVersion("v9"); !errors.Is(err, impl.ErrPriceVersionUnknown) {
		t.Fatalf("guard unknown version: got %v", err)
	}
	mustRegisterPrice(t, s, "v1", 12000, 24, 90)
	if err := s.GuardPriceVersion("v1"); err != nil {
		t.Fatalf("guard active version: %v", err)
	}
	if err := s.RetirePriceVersion("v1"); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if err := s.GuardPriceVersion("v1"); !errors.Is(err, impl.ErrPriceVersionRetired) {
		t.Fatalf("guard retired version: got %v", err)
	}
}
