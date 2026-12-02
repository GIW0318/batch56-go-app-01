package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-booking-04"
)

const bookingBase int64 = 1_000_000

func mustAddWindow(t *testing.T, w *impl.CancelPenaltyWindow, id string, startAt, pricePerUnit int64, units int) {
	t.Helper()
	if err := w.AddWindow(id, startAt, pricePerUnit, units); err != nil {
		t.Fatalf("AddWindow(%q, %d, %d, %d) failed: %v", id, startAt, pricePerUnit, units, err)
	}
}

func mustSubmitCancellation(t *testing.T, w *impl.CancelPenaltyWindow, bookingID string, units int, acceptedAt int64) impl.Cancellation {
	t.Helper()
	cancellation, err := w.SubmitCancellation(bookingID, units, acceptedAt)
	if err != nil {
		t.Fatalf("SubmitCancellation(%q, %d, %d) failed: %v", bookingID, units, acceptedAt, err)
	}
	return cancellation
}

func mustRelease(t *testing.T, w *impl.CancelPenaltyWindow, cancelID string) int {
	t.Helper()
	released, err := w.ReleaseUnits(cancelID)
	if err != nil {
		t.Fatalf("ReleaseUnits(%q) failed: %v", cancelID, err)
	}
	return released
}

func mustCompute(t *testing.T, w *impl.CancelPenaltyWindow, cancelID string) int64 {
	t.Helper()
	penalty, err := w.ComputePenalty(cancelID)
	if err != nil {
		t.Fatalf("ComputePenalty(%q) failed: %v", cancelID, err)
	}
	return penalty
}

func mustSettle(t *testing.T, w *impl.CancelPenaltyWindow, cancelID string) {
	t.Helper()
	if err := w.SettlePenalty(cancelID); err != nil {
		t.Fatalf("SettlePenalty(%q) failed: %v", cancelID, err)
	}
}

func TestNewWindowBookStartsEmpty(t *testing.T) {
	w := impl.NewWindowBook()
	if got := len(w.History()); got != 0 {
		t.Fatalf("History length = %d, want 0", got)
	}
	if _, err := w.Window("missing"); !errors.Is(err, impl.ErrBookingNotFound) {
		t.Fatalf("Window(missing) error = %v, want ErrBookingNotFound", err)
	}
}

func TestAddWindowStoresSnapshot(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)

	window, err := w.Window("w1")
	if err != nil {
		t.Fatalf("Window(w1) failed: %v", err)
	}
	if window.ID != "w1" || window.StartAt != bookingBase || window.PricePerUnit != 500 ||
		window.CurrentPrice != 500 || window.Units != 10 || window.Remaining != 10 {
		t.Fatalf("window = %+v", window)
	}
	if err := w.AddWindow("w1", bookingBase, 500, 10); !errors.Is(err, impl.ErrBookingExists) {
		t.Fatalf("duplicate AddWindow error = %v, want ErrBookingExists", err)
	}
	if err := w.AddWindow("", bookingBase, 500, 10); !errors.Is(err, impl.ErrInvalidBooking) {
		t.Fatalf("empty id error = %v, want ErrInvalidBooking", err)
	}
	if err := w.AddWindow("w2", bookingBase, 0, 10); !errors.Is(err, impl.ErrInvalidBooking) {
		t.Fatalf("zero price error = %v, want ErrInvalidBooking", err)
	}
	if err := w.AddWindow("w3", bookingBase, 500, 0); !errors.Is(err, impl.ErrInvalidBooking) {
		t.Fatalf("zero units error = %v, want ErrInvalidBooking", err)
	}
}

func TestClassifyWindowBoundaryUsesWiderTier(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)

	cases := []struct {
		lead int64
		want string
	}{
		{lead: impl.FreeWindowLeadSeconds + 1, want: impl.TierFree},
		{lead: impl.FreeWindowLeadSeconds, want: impl.TierFree},
		{lead: impl.StandardWindowLeadSeconds + 1, want: impl.TierStandard},
		{lead: impl.StandardWindowLeadSeconds, want: impl.TierStandard},
		{lead: impl.NarrowWindowLeadSeconds + 1, want: impl.TierNarrow},
		{lead: impl.NarrowWindowLeadSeconds, want: impl.TierNarrow},
		{lead: impl.NarrowWindowLeadSeconds - 1, want: impl.TierLate},
	}
	for _, c := range cases {
		got, err := w.ClassifyWindow("w1", bookingBase-c.lead)
		if err != nil {
			t.Fatalf("ClassifyWindow(lead=%d) failed: %v", c.lead, err)
		}
		if got != c.want {
			t.Fatalf("ClassifyWindow(lead=%d) = %q, want %q", c.lead, got, c.want)
		}
	}
}

func TestClassifyWindowAfterStartIsLate(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)

	for _, acceptedAt := range []int64{bookingBase, bookingBase + 1, bookingBase + 7200} {
		got, err := w.ClassifyWindow("w1", acceptedAt)
		if err != nil {
			t.Fatalf("ClassifyWindow(%d) failed: %v", acceptedAt, err)
		}
		if got != impl.TierLate {
			t.Fatalf("ClassifyWindow(%d) = %q, want %q", acceptedAt, got, impl.TierLate)
		}
	}
	if _, err := w.ClassifyWindow("missing", bookingBase); !errors.Is(err, impl.ErrBookingNotFound) {
		t.Fatalf("unknown booking error = %v, want ErrBookingNotFound", err)
	}
}

func TestSubmitCancellationFixesTierFromAcceptance(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)

	cancellation := mustSubmitCancellation(t, w, "w1", 3, bookingBase-30*3600)
	if cancellation.ID == "" || cancellation.BookingID != "w1" || cancellation.Units != 3 {
		t.Fatalf("cancellation identity = %+v", cancellation)
	}
	if cancellation.AcceptedAt != bookingBase-30*3600 {
		t.Fatalf("acceptedAt = %d, want %d", cancellation.AcceptedAt, bookingBase-30*3600)
	}
	if cancellation.Tier != impl.TierStandard {
		t.Fatalf("tier = %q, want %q", cancellation.Tier, impl.TierStandard)
	}
	if cancellation.Status != impl.StatusAccepted || cancellation.Released {
		t.Fatalf("initial status = %q released=%v", cancellation.Status, cancellation.Released)
	}
}

func TestSubmitCancellationRejectsInvalidUnits(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)

	if _, err := w.SubmitCancellation("w1", 0, bookingBase-30*3600); !errors.Is(err, impl.ErrInvalidUnits) {
		t.Fatalf("zero units error = %v, want ErrInvalidUnits", err)
	}
	if _, err := w.SubmitCancellation("w1", 11, bookingBase-30*3600); !errors.Is(err, impl.ErrInvalidUnits) {
		t.Fatalf("over units error = %v, want ErrInvalidUnits", err)
	}
	if _, err := w.SubmitCancellation("missing", 1, bookingBase-30*3600); !errors.Is(err, impl.ErrBookingNotFound) {
		t.Fatalf("unknown booking error = %v, want ErrBookingNotFound", err)
	}
}

func TestReleaseUnitsUpdatesRemainingOnce(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)

	if released := mustRelease(t, w, cancellation.ID); released != 4 {
		t.Fatalf("released = %d, want 4", released)
	}
	window, err := w.Window("w1")
	if err != nil {
		t.Fatalf("Window(w1) failed: %v", err)
	}
	if window.Remaining != 6 {
		t.Fatalf("remaining = %d, want 6", window.Remaining)
	}
	if released := mustRelease(t, w, cancellation.ID); released != 4 {
		t.Fatalf("second release = %d, want 4", released)
	}
	window, err = w.Window("w1")
	if err != nil {
		t.Fatalf("Window(w1) after retry failed: %v", err)
	}
	if window.Remaining != 6 {
		t.Fatalf("remaining after retry = %d, want 6", window.Remaining)
	}
}

func TestPartialPenaltyUsesReleasedUnits(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)
	mustRelease(t, w, cancellation.ID)

	penalty := mustCompute(t, w, cancellation.ID)
	if penalty != 400 {
		t.Fatalf("penalty = %d, want 400 (4 units, 20%%, snapshot price 500)", penalty)
	}
}

func TestPenaltyUsesSnapshotPrice(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)

	if err := w.UpdatePrice("w1", 900); err != nil {
		t.Fatalf("UpdatePrice failed: %v", err)
	}
	window, err := w.Window("w1")
	if err != nil {
		t.Fatalf("Window(w1) failed: %v", err)
	}
	if window.CurrentPrice != 900 || window.PricePerUnit != 500 {
		t.Fatalf("price after update = current %d snapshot %d, want 900 and 500", window.CurrentPrice, window.PricePerUnit)
	}
	mustRelease(t, w, cancellation.ID)
	if penalty := mustCompute(t, w, cancellation.ID); penalty != 400 {
		t.Fatalf("penalty = %d, want 400 from snapshot price", penalty)
	}
}

func TestComputePenaltyRequiresRelease(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)

	if _, err := w.ComputePenalty(cancellation.ID); !errors.Is(err, impl.ErrReleasePending) {
		t.Fatalf("penalty before release error = %v, want ErrReleasePending", err)
	}
	if _, err := w.ComputePenalty("missing"); !errors.Is(err, impl.ErrCancellationNotFound) {
		t.Fatalf("unknown cancellation error = %v, want ErrCancellationNotFound", err)
	}
}

func TestSettlePenaltyMarksSettled(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)
	mustRelease(t, w, cancellation.ID)
	if penalty := mustCompute(t, w, cancellation.ID); penalty != 400 {
		t.Fatalf("penalty = %d, want 400", penalty)
	}
	mustSettle(t, w, cancellation.ID)

	history := w.History()
	if len(history) != 1 {
		t.Fatalf("history length = %d, want 1", len(history))
	}
	if history[0].Status != impl.StatusSettled {
		t.Fatalf("status = %q, want %q", history[0].Status, impl.StatusSettled)
	}
	if history[0].Penalty != 400 {
		t.Fatalf("penalty = %d, want 400", history[0].Penalty)
	}
}

func TestSettlePenaltyTwiceRejected(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)
	mustRelease(t, w, cancellation.ID)
	mustCompute(t, w, cancellation.ID)
	mustSettle(t, w, cancellation.ID)

	if err := w.SettlePenalty(cancellation.ID); !errors.Is(err, impl.ErrAlreadySettled) {
		t.Fatalf("second settlement error = %v, want ErrAlreadySettled", err)
	}
}

func TestRetryPendingWithoutPendingReturnsZero(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)
	mustRelease(t, w, cancellation.ID)
	mustCompute(t, w, cancellation.ID)
	mustSettle(t, w, cancellation.ID)

	settled, err := w.RetryPending()
	if err != nil {
		t.Fatalf("RetryPending failed: %v", err)
	}
	if settled != 0 {
		t.Fatalf("RetryPending settled = %d, want 0", settled)
	}
}

func TestHistoryKeepsAcceptanceOrder(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	mustAddWindow(t, w, "w2", bookingBase+10*3600, 800, 5)

	first := mustSubmitCancellation(t, w, "w1", 2, bookingBase-30*3600)
	second := mustSubmitCancellation(t, w, "w2", 1, bookingBase-3*3600)
	third := mustSubmitCancellation(t, w, "w1", 3, bookingBase-80*3600)

	history := w.History()
	if len(history) != 3 {
		t.Fatalf("history length = %d, want 3", len(history))
	}
	wantIDs := []string{first.ID, second.ID, third.ID}
	wantTiers := []string{impl.TierStandard, impl.TierNarrow, impl.TierFree}
	for i := range wantIDs {
		if history[i].ID != wantIDs[i] {
			t.Fatalf("history[%d].ID = %q, want %q", i, history[i].ID, wantIDs[i])
		}
		if history[i].Tier != wantTiers[i] {
			t.Fatalf("history[%d].Tier = %q, want %q", i, history[i].Tier, wantTiers[i])
		}
	}
}

func TestSnapshotRestoresWindowsAndCancellations(t *testing.T) {
	w := impl.NewWindowBook()
	mustAddWindow(t, w, "w1", bookingBase, 500, 10)
	cancellation := mustSubmitCancellation(t, w, "w1", 4, bookingBase-30*3600)
	mustRelease(t, w, cancellation.ID)
	mustCompute(t, w, cancellation.ID)

	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewWindowBook()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	window, err := restored.Window("w1")
	if err != nil {
		t.Fatalf("restored Window(w1) failed: %v", err)
	}
	if window.Remaining != 6 || window.PricePerUnit != 500 {
		t.Fatalf("restored window = %+v", window)
	}
	history := restored.History()
	if len(history) != 1 || history[0].ID != cancellation.ID {
		t.Fatalf("restored history = %+v", history)
	}
	if !history[0].Released || history[0].Penalty != 400 {
		t.Fatalf("restored cancellation = %+v", history[0])
	}
}
