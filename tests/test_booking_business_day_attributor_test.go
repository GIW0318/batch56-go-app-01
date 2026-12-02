package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch56-go-app-booking-02"
)

func loadBookingCalendar(t *testing.T, a *impl.BusinessDayAttributor, cal impl.VenueCalendar) {
	t.Helper()
	if err := a.LoadVenueCalendar(cal); err != nil {
		t.Fatalf("LoadVenueCalendar returned error: %v", err)
	}
}

func TestCreateReservationValidatesInput(t *testing.T) {
	a := impl.NewAttributor()
	if a == nil {
		t.Fatal("NewAttributor returned nil")
	}
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	base := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   2 * time.Hour,
	}
	if err := a.CreateReservation(impl.Reservation{ID: "", VenueID: "venue-1", LocalStart: base.LocalStart, Duration: time.Hour}); !errors.Is(err, impl.ErrInvalidReservation) {
		t.Fatalf("empty reservation id error = %v, want ErrInvalidReservation", err)
	}
	if err := a.CreateReservation(impl.Reservation{ID: "bad", VenueID: "venue-1", LocalStart: base.LocalStart, Duration: -time.Hour}); !errors.Is(err, impl.ErrInvalidReservation) {
		t.Fatalf("negative duration error = %v, want ErrInvalidReservation", err)
	}
	if err := a.CreateReservation(impl.Reservation{ID: "bad2", VenueID: "missing", LocalStart: base.LocalStart, Duration: time.Hour}); !errors.Is(err, impl.ErrVenueNotFound) {
		t.Fatalf("unknown venue error = %v, want ErrVenueNotFound", err)
	}
	if err := a.CreateReservation(base); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	if err := a.CreateReservation(base); !errors.Is(err, impl.ErrInvalidReservation) {
		t.Fatalf("duplicate reservation error = %v, want ErrInvalidReservation", err)
	}
	if a.ReservationCount() != 1 {
		t.Fatalf("reservation count = %d, want 1", a.ReservationCount())
	}
}

func TestLoadVenueCalendarAndVersion(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                3,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	version, err := a.CalendarVersion("venue-1")
	if err != nil {
		t.Fatalf("CalendarVersion returned error: %v", err)
	}
	if version != 3 {
		t.Fatalf("calendar version = %d, want 3", version)
	}
	if _, err := a.CalendarVersion("missing"); !errors.Is(err, impl.ErrVenueNotFound) {
		t.Fatalf("unknown venue version error = %v, want ErrVenueNotFound", err)
	}
	if err := a.LoadVenueCalendar(impl.VenueCalendar{VenueID: "venue-2", BaseOffsetSeconds: 0, BusinessDayStartMinute: 1500}); !errors.Is(err, impl.ErrInvalidCalendar) {
		t.Fatalf("invalid business day start error = %v, want ErrInvalidCalendar", err)
	}
	if err := a.LoadVenueCalendar(impl.VenueCalendar{Version: 1}); !errors.Is(err, impl.ErrInvalidCalendar) {
		t.Fatalf("empty venue id error = %v, want ErrInvalidCalendar", err)
	}
}

func TestAttributeUsesVenueLocalBusinessDay(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   5 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	attr, err := a.Attribute(res)
	if err != nil {
		t.Fatalf("Attribute returned error: %v", err)
	}
	if attr.BusinessDay != "2026-01-10" {
		t.Fatalf("business day = %q, want 2026-01-10", attr.BusinessDay)
	}
	wantStart := time.Date(2026, 1, 10, 2, 0, 0, 0, time.UTC)
	if !attr.StartInstant.Equal(wantStart) {
		t.Fatalf("start instant = %s, want %s", attr.StartInstant, wantStart)
	}
	if !attr.EndInstant.Equal(wantStart.Add(5 * time.Hour)) {
		t.Fatalf("end instant = %s, want %s", attr.EndInstant, wantStart.Add(5*time.Hour))
	}
	if attr.CalendarVersion != 1 {
		t.Fatalf("attribution calendar version = %d, want 1", attr.CalendarVersion)
	}
}

func TestAttributeBeforeBusinessDayStartBelongsToPreviousDay(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 2, 30, 0, 0, time.UTC),
		Duration:   time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	attr, err := a.Attribute(res)
	if err != nil {
		t.Fatalf("Attribute returned error: %v", err)
	}
	if attr.BusinessDay != "2026-01-09" {
		t.Fatalf("business day = %q, want 2026-01-09", attr.BusinessDay)
	}
	wantStart := time.Date(2026, 1, 9, 18, 30, 0, 0, time.UTC)
	if !attr.StartInstant.Equal(wantStart) {
		t.Fatalf("start instant = %s, want %s", attr.StartInstant, wantStart)
	}
}

func TestGapLocalTimeShiftsAfterGap(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "gap-venue",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 0,
		Transitions: []impl.CalendarTransition{{
			AtInstant:        time.Date(2026, 3, 7, 18, 0, 0, 0, time.UTC),
			NewOffsetSeconds: 9 * 3600,
		}},
	})
	local := time.Date(2026, 3, 8, 2, 30, 0, 0, time.UTC)
	wantInstant := time.Date(2026, 3, 7, 18, 0, 0, 0, time.UTC)
	gotInstant, err := a.LocalizeInstant("gap-venue", local)
	if err != nil {
		t.Fatalf("LocalizeInstant returned error: %v", err)
	}
	if !gotInstant.Equal(wantInstant) {
		t.Fatalf("gap localized instant = %s, want %s", gotInstant, wantInstant)
	}
	res := impl.Reservation{ID: "r-gap", VenueID: "gap-venue", LocalStart: local, Duration: time.Hour}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	attr, err := a.Attribute(res)
	if err != nil {
		t.Fatalf("Attribute returned error: %v", err)
	}
	if !attr.StartInstant.Equal(wantInstant) {
		t.Fatalf("gap attribution start = %s, want %s", attr.StartInstant, wantInstant)
	}
	if attr.BusinessDay != "2026-03-08" {
		t.Fatalf("gap business day = %q, want 2026-03-08", attr.BusinessDay)
	}
}

func TestOverlapUsesEarlierOffsetForStart(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "overlap-venue",
		Version:                1,
		BaseOffsetSeconds:      9 * 3600,
		BusinessDayStartMinute: 0,
		Transitions: []impl.CalendarTransition{{
			AtInstant:        time.Date(2026, 10, 31, 18, 0, 0, 0, time.UTC),
			NewOffsetSeconds: 8 * 3600,
		}},
	})
	local := time.Date(2026, 11, 1, 2, 30, 0, 0, time.UTC)
	wantInstant := time.Date(2026, 10, 31, 18, 30, 0, 0, time.UTC)
	gotInstant, err := a.LocalizeInstant("overlap-venue", local)
	if err != nil {
		t.Fatalf("LocalizeInstant returned error: %v", err)
	}
	if !gotInstant.Equal(wantInstant) {
		t.Fatalf("overlap localized instant = %s, want %s", gotInstant, wantInstant)
	}
	res := impl.Reservation{ID: "r-overlap", VenueID: "overlap-venue", LocalStart: local, Duration: 3 * time.Hour}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	attr, err := a.Attribute(res)
	if err != nil {
		t.Fatalf("Attribute returned error: %v", err)
	}
	if !attr.StartInstant.Equal(wantInstant) {
		t.Fatalf("overlap attribution start = %s, want %s", attr.StartInstant, wantInstant)
	}
	if attr.BusinessDay != "2026-11-01" {
		t.Fatalf("overlap business day = %q, want 2026-11-01", attr.BusinessDay)
	}
}

func TestSplitSharesAcrossTwoBusinessDayBoundaries(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   50 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	shares, err := a.SplitShares(res)
	if err != nil {
		t.Fatalf("SplitShares returned error: %v", err)
	}
	if len(shares) != 3 {
		t.Fatalf("share count = %d, want 3", len(shares))
	}
	wantDays := []string{"2026-01-10", "2026-01-11", "2026-01-12"}
	wantDurations := []time.Duration{18 * time.Hour, 24 * time.Hour, 8 * time.Hour}
	var total time.Duration
	for i, share := range shares {
		if share.BusinessDay != wantDays[i] {
			t.Fatalf("share %d business day = %q, want %q", i, share.BusinessDay, wantDays[i])
		}
		if share.Duration != wantDurations[i] {
			t.Fatalf("share %d duration = %s, want %s", i, share.Duration, wantDurations[i])
		}
		total += share.Duration
	}
	if total != res.Duration {
		t.Fatalf("share total = %s, want %s", total, res.Duration)
	}
}

func TestSplitSharesSingleBusinessDayHasOneShare(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   2 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	shares, err := a.SplitShares(res)
	if err != nil {
		t.Fatalf("SplitShares returned error: %v", err)
	}
	if len(shares) != 1 {
		t.Fatalf("share count = %d, want 1", len(shares))
	}
	if shares[0].BusinessDay != "2026-01-10" || shares[0].Duration != 2*time.Hour {
		t.Fatalf("share = %+v, want one 2h share on 2026-01-10", shares[0])
	}
}

func TestSharesKeepSingleReservationIdentity(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   30 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	shares, err := a.SplitShares(res)
	if err != nil {
		t.Fatalf("SplitShares returned error: %v", err)
	}
	if len(shares) != 2 {
		t.Fatalf("share count = %d, want 2", len(shares))
	}
	for _, share := range shares {
		if share.ReservationID != "r1" {
			t.Fatalf("share reservation id = %q, want r1", share.ReservationID)
		}
	}
	if a.ReservationCount() != 1 {
		t.Fatalf("reservation count = %d, want 1", a.ReservationCount())
	}
	stored := a.SharesOf("r1")
	if len(stored) != len(shares) {
		t.Fatalf("SharesOf count = %d, want %d", len(stored), len(shares))
	}
}

func TestRescheduleReplacesAttributionAndShares(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   30 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	if _, err := a.SplitShares(res); err != nil {
		t.Fatalf("SplitShares returned error: %v", err)
	}
	attr, err := a.RescheduleBooking("r1", time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC), 5*time.Hour)
	if err != nil {
		t.Fatalf("RescheduleBooking returned error: %v", err)
	}
	if attr.BusinessDay != "2026-01-15" {
		t.Fatalf("rescheduled business day = %q, want 2026-01-15", attr.BusinessDay)
	}
	shares := a.SharesOf("r1")
	if len(shares) != 1 || shares[0].Duration != 5*time.Hour {
		t.Fatalf("rescheduled shares = %+v, want one 5h share", shares)
	}
}

func TestReleaseSharesOnlyNamedShares(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   50 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	if _, err := a.SplitShares(res); err != nil {
		t.Fatalf("SplitShares returned error: %v", err)
	}
	result, err := a.ReleaseShares("r1", []string{"2026-01-11"})
	if err != nil {
		t.Fatalf("ReleaseShares returned error: %v", err)
	}
	if len(result.Released) != 1 || result.Released[0] != "2026-01-11" {
		t.Fatalf("released = %v, want [2026-01-11]", result.Released)
	}
	if len(result.Remaining) != 2 {
		t.Fatalf("remaining = %v, want 2 shares", result.Remaining)
	}
	if _, err := a.ReleaseShares("r1", []string{"2026-01-11"}); !errors.Is(err, impl.ErrShareReleased) {
		t.Fatalf("double release error = %v, want ErrShareReleased", err)
	}
	if _, err := a.ReleaseShares("r1", []string{"2026-01-20"}); !errors.Is(err, impl.ErrShareNotFound) {
		t.Fatalf("missing share release error = %v, want ErrShareNotFound", err)
	}
}

func TestWindowRemainingCountsBusinessDays(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:                     "r1",
		VenueID:                "venue-1",
		LocalStart:             time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:               2 * time.Hour,
		CancellationWindowDays: 2,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	now := time.Date(2026, 1, 11, 12, 0, 0, 0, time.UTC)
	status, err := a.WindowRemaining("r1", now)
	if err != nil {
		t.Fatalf("WindowRemaining returned error: %v", err)
	}
	wantDeadline := time.Date(2026, 1, 11, 20, 0, 0, 0, time.UTC)
	if !status.Deadline.Equal(wantDeadline) {
		t.Fatalf("window deadline = %s, want %s", status.Deadline, wantDeadline)
	}
	if status.Remaining != 16*time.Hour {
		t.Fatalf("window remaining = %s, want 16h", status.Remaining)
	}
	if !status.Open {
		t.Fatal("window should be open before its deadline")
	}
}

func TestConfirmPinsAttributionAndStateMachine(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   2 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	attr, err := a.ConfirmBooking("r1", time.Date(2026, 1, 9, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ConfirmBooking returned error: %v", err)
	}
	if attr.BusinessDay != "2026-01-10" {
		t.Fatalf("confirmed business day = %q, want 2026-01-10", attr.BusinessDay)
	}
	stored, ok := a.GetReservation("r1")
	if !ok {
		t.Fatal("GetReservation did not find confirmed reservation")
	}
	if stored.State != impl.ReservationConfirmed {
		t.Fatalf("reservation state = %q, want %q", stored.State, impl.ReservationConfirmed)
	}
	if _, err := a.ConfirmBooking("r1", time.Date(2026, 1, 9, 10, 0, 0, 0, time.UTC)); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("second confirm error = %v, want ErrInvalidTransition", err)
	}
}

func TestSnapshotRestoreKeepsAttributions(t *testing.T) {
	a := impl.NewAttributor()
	loadBookingCalendar(t, a, impl.VenueCalendar{
		VenueID:                "venue-1",
		Version:                1,
		BaseOffsetSeconds:      8 * 3600,
		BusinessDayStartMinute: 240,
	})
	res := impl.Reservation{
		ID:         "r1",
		VenueID:    "venue-1",
		LocalStart: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
		Duration:   50 * time.Hour,
	}
	if err := a.CreateReservation(res); err != nil {
		t.Fatalf("CreateReservation returned error: %v", err)
	}
	if _, err := a.SplitShares(res); err != nil {
		t.Fatalf("SplitShares returned error: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewAttributor()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	if _, ok := restored.GetReservation("r1"); !ok {
		t.Fatal("restored attributor lost reservation r1")
	}
	if len(restored.SharesOf("r1")) != 3 {
		t.Fatalf("restored share count = %d, want 3", len(restored.SharesOf("r1")))
	}
	version, err := restored.CalendarVersion("venue-1")
	if err != nil {
		t.Fatalf("restored CalendarVersion returned error: %v", err)
	}
	if version != 1 {
		t.Fatalf("restored calendar version = %d, want 1", version)
	}
	if err := restored.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("broken restore error = %v, want ErrBadSnapshot", err)
	}
}

func TestUnknownReservationAndVenueErrors(t *testing.T) {
	a := impl.NewAttributor()
	if _, err := a.Attribute(impl.Reservation{ID: "missing", VenueID: "venue-1"}); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("unknown reservation attribute error = %v, want ErrReservationNotFound", err)
	}
	if _, err := a.WindowRemaining("missing", time.Now()); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("unknown reservation window error = %v, want ErrReservationNotFound", err)
	}
	if _, err := a.LocalizeInstant("missing", time.Now()); !errors.Is(err, impl.ErrVenueNotFound) {
		t.Fatalf("unknown venue localize error = %v, want ErrVenueNotFound", err)
	}
}
