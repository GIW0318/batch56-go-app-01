package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-calendar-06"
)

func newIndex(t *testing.T) *impl.CalendarAllDayCoverageIndex {
	t.Helper()
	i, err := impl.NewCalendarAllDayCoverageIndex(0)
	if err != nil {
		t.Fatalf("NewCalendarAllDayCoverageIndex(0) failed: %v", err)
	}
	return i
}

func mustAllDay(t *testing.T, i *impl.CalendarAllDayCoverageIndex, id, calendarID, startDate, endDate string) impl.AllDayEvent {
	t.Helper()
	ev, err := i.CreateAllDay(id, calendarID, startDate, endDate)
	if err != nil {
		t.Fatalf("CreateAllDay(%q, %q, %q, %q) failed: %v", id, calendarID, startDate, endDate, err)
	}
	return ev
}

func mustTimed(t *testing.T, i *impl.CalendarAllDayCoverageIndex, id, calendarID, date string, startMin, endMin int) impl.TimedEvent {
	t.Helper()
	ev, err := i.CreateTimed(id, calendarID, date, startMin, endMin)
	if err != nil {
		t.Fatalf("CreateTimed(%q, %q, %q, %d, %d) failed: %v", id, calendarID, date, startMin, endMin, err)
	}
	return ev
}

func TestNewIndexRejectsInvalidBoundary(t *testing.T) {
	if _, err := impl.NewCalendarAllDayCoverageIndex(-1); !errors.Is(err, impl.ErrInvalidBoundary) {
		t.Fatalf("negative boundary error = %v, want ErrInvalidBoundary", err)
	}
	if _, err := impl.NewCalendarAllDayCoverageIndex(24); !errors.Is(err, impl.ErrInvalidBoundary) {
		t.Fatalf("boundary 24 error = %v, want ErrInvalidBoundary", err)
	}
}

func TestCreateAllDayRejectsInvalidDate(t *testing.T) {
	i := newIndex(t)
	if _, err := i.CreateAllDay("ad-1", "cal", "2026-13-01", "2026-13-03"); !errors.Is(err, impl.ErrInvalidDate) {
		t.Fatalf("invalid month error = %v, want ErrInvalidDate", err)
	}
}

func TestCreateAllDayRejectsEndBeforeStart(t *testing.T) {
	i := newIndex(t)
	if _, err := i.CreateAllDay("ad-1", "cal", "2026-03-05", "2026-03-03"); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("inverted range error = %v, want ErrInvalidRange", err)
	}
}

func TestCreateAllDayRejectsDuplicateID(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	if _, err := i.CreateAllDay("ad-1", "cal", "2026-04-01", "2026-04-02"); !errors.Is(err, impl.ErrEventExists) {
		t.Fatalf("duplicate event error = %v, want ErrEventExists", err)
	}
}

func TestSplitAcrossDaysCreatesOneFragmentPerDate(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	frags, err := i.SplitAcrossDays("ad-1")
	if err != nil {
		t.Fatalf("SplitAcrossDays failed: %v", err)
	}
	if len(frags) != 3 {
		t.Fatalf("fragment count = %d, want 3", len(frags))
	}
	want := []string{"2026-03-01", "2026-03-02", "2026-03-03"}
	for idx, w := range want {
		if frags[idx].Date != w {
			t.Fatalf("fragment %d date = %q, want %q", idx, frags[idx].Date, w)
		}
		if frags[idx].EventID != "ad-1" {
			t.Fatalf("fragment %d event = %q, want ad-1", idx, frags[idx].EventID)
		}
		if !frags[idx].Active {
			t.Fatalf("fragment %d is not active", idx)
		}
	}
	if got := i.FragmentCount("ad-1"); got != 3 {
		t.Fatalf("FragmentCount = %d, want 3", got)
	}
}

func TestSplitAcrossDaysIsIdempotent(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	if _, err := i.SplitAcrossDays("ad-1"); err != nil {
		t.Fatalf("first SplitAcrossDays failed: %v", err)
	}
	frags, err := i.SplitAcrossDays("ad-1")
	if err != nil {
		t.Fatalf("second SplitAcrossDays failed: %v", err)
	}
	if len(frags) != 3 {
		t.Fatalf("fragment count after second split = %d, want 3", len(frags))
	}
	if got := i.FragmentCount("ad-1"); got != 3 {
		t.Fatalf("FragmentCount after second split = %d, want 3", got)
	}
}

func TestSplitRejectsUnknownEvent(t *testing.T) {
	i := newIndex(t)
	if _, err := i.SplitAcrossDays("missing"); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("unknown split error = %v, want ErrEventNotFound", err)
	}
}

func TestQueryDayOrdersAllDayBeforeTimed(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	mustTimed(t, i, "t-late", "cal", "2026-03-02", 600, 660)
	mustTimed(t, i, "t-early", "cal", "2026-03-02", 540, 600)
	view, err := i.QueryDay("cal", "2026-03-02", "UTC")
	if err != nil {
		t.Fatalf("QueryDay failed: %v", err)
	}
	if len(view.AllDay) != 1 || len(view.Timed) != 2 {
		t.Fatalf("view sizes = (%d all-day, %d timed), want (1, 2)", len(view.AllDay), len(view.Timed))
	}
	order := []string{"ad-1", "t-early", "t-late"}
	if len(view.Order) != len(order) {
		t.Fatalf("view order = %v, want %v", view.Order, order)
	}
	for idx, want := range order {
		if view.Order[idx] != want {
			t.Fatalf("view order = %v, want %v", view.Order, order)
		}
	}
}

func TestQueryDayCountsAllDayOncePerDay(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	for _, day := range []string{"2026-03-01", "2026-03-02", "2026-03-03"} {
		view, err := i.QueryDay("cal", day, "UTC")
		if err != nil {
			t.Fatalf("QueryDay(%q) failed: %v", day, err)
		}
		if view.AllDayCount != 1 {
			t.Fatalf("all-day count on %s = %d, want 1", day, view.AllDayCount)
		}
		if len(view.AllDay) != 1 {
			t.Fatalf("all-day pieces on %s = %d, want 1", day, len(view.AllDay))
		}
	}
}

func TestCountCoverageSumsFragmentDays(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	mustAllDay(t, i, "ad-2", "cal", "2026-03-05", "2026-03-06")
	if got, err := i.CountCoverage("cal", "2026-03-01", "2026-03-06"); err != nil || got != 5 {
		t.Fatalf("coverage over full range = (%d, %v), want (5, nil)", got, err)
	}
	if got, err := i.CountCoverage("cal", "2026-03-02", "2026-03-05"); err != nil || got != 3 {
		t.Fatalf("coverage over inner range = (%d, %v), want (3, nil)", got, err)
	}
}

func TestCancelAllDayClearsAllDays(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	canceled, err := i.CancelAllDay("ad-1")
	if err != nil {
		t.Fatalf("CancelAllDay failed: %v", err)
	}
	if canceled != 3 {
		t.Fatalf("canceled fragment count = %d, want 3", canceled)
	}
	if got := i.FragmentCount("ad-1"); got != 3 {
		t.Fatalf("fragment count after cancel = %d, want 3", got)
	}
	if got := i.ActiveFragmentCount("ad-1"); got != 0 {
		t.Fatalf("active fragment count after cancel = %d, want 0", got)
	}
	for _, day := range []string{"2026-03-01", "2026-03-02", "2026-03-03"} {
		if got := i.ListDayCoverage("cal", day); len(got) != 0 {
			t.Fatalf("day coverage on %s after cancel = %d, want 0", day, len(got))
		}
	}
	ev, err := i.EventState("ad-1")
	if err != nil {
		t.Fatalf("EventState failed: %v", err)
	}
	if ev.State != "canceled" {
		t.Fatalf("event state = %q, want canceled", ev.State)
	}
}

func TestQueryDayAcrossDisplayTimezoneKeepsOwnership(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	east, err := i.QueryDay("cal", "2026-03-02", "UTC+8")
	if err != nil {
		t.Fatalf("QueryDay UTC+8 failed: %v", err)
	}
	west, err := i.QueryDay("cal", "2026-03-02", "UTC-5")
	if err != nil {
		t.Fatalf("QueryDay UTC-5 failed: %v", err)
	}
	if east.DisplayTZ != "UTC+8" || west.DisplayTZ != "UTC-5" {
		t.Fatalf("display tz echo = (%q, %q), want (UTC+8, UTC-5)", east.DisplayTZ, west.DisplayTZ)
	}
	if len(east.AllDay) != 1 || len(west.AllDay) != 1 {
		t.Fatalf("all-day pieces across timezones = (%d, %d), want (1, 1)", len(east.AllDay), len(west.AllDay))
	}
	if east.AllDay[0].Date != "2026-03-02" || west.AllDay[0].Date != "2026-03-02" {
		t.Fatalf("ownership dates = (%q, %q), want both 2026-03-02", east.AllDay[0].Date, west.AllDay[0].Date)
	}
	if east.AllDayCount != 1 || west.AllDayCount != 1 {
		t.Fatalf("all-day counts across timezones = (%d, %d), want (1, 1)", east.AllDayCount, west.AllDayCount)
	}
}

func TestChangeDayBoundaryAffectsOnlyNewFragments(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-old", "cal", "2026-03-01", "2026-03-03")
	if err := i.ChangeDayBoundary(6); err != nil {
		t.Fatalf("ChangeDayBoundary failed: %v", err)
	}
	mustAllDay(t, i, "ad-new", "cal", "2026-03-01", "2026-03-03")
	oldNotes, err := i.ExplainDateOwnership("ad-old")
	if err != nil {
		t.Fatalf("ExplainDateOwnership(ad-old) failed: %v", err)
	}
	for idx, note := range oldNotes {
		if note.BoundaryHour != 0 {
			t.Fatalf("old fragment %d boundary = %d, want 0", idx, note.BoundaryHour)
		}
	}
	newNotes, err := i.ExplainDateOwnership("ad-new")
	if err != nil {
		t.Fatalf("ExplainDateOwnership(ad-new) failed: %v", err)
	}
	for idx, note := range newNotes {
		if note.BoundaryHour != 6 {
			t.Fatalf("new fragment %d boundary = %d, want 6", idx, note.BoundaryHour)
		}
	}
	ev, err := i.EventState("ad-new")
	if err != nil {
		t.Fatalf("EventState(ad-new) failed: %v", err)
	}
	if ev.BoundaryHour != 6 {
		t.Fatalf("new event boundary = %d, want 6", ev.BoundaryHour)
	}
}

func TestExplainDateOwnershipReportsBoundary(t *testing.T) {
	i := newIndex(t)
	mustAllDay(t, i, "ad-1", "cal", "2026-03-01", "2026-03-03")
	notes, err := i.ExplainDateOwnership("ad-1")
	if err != nil {
		t.Fatalf("ExplainDateOwnership failed: %v", err)
	}
	if len(notes) != 3 {
		t.Fatalf("ownership note count = %d, want 3", len(notes))
	}
	want := []string{"2026-03-01", "2026-03-02", "2026-03-03"}
	for idx, w := range want {
		if notes[idx].Date != w {
			t.Fatalf("note %d date = %q, want %q", idx, notes[idx].Date, w)
		}
		if notes[idx].BoundaryHour != 0 {
			t.Fatalf("note %d boundary = %d, want 0", idx, notes[idx].BoundaryHour)
		}
		if notes[idx].Reason == "" {
			t.Fatalf("note %d reason is empty", idx)
		}
		if !notes[idx].Active {
			t.Fatalf("note %d is not active", idx)
		}
	}
}

func TestQueryDayRejectsInvalidDate(t *testing.T) {
	i := newIndex(t)
	if _, err := i.QueryDay("cal", "2026-02-30", "UTC"); !errors.Is(err, impl.ErrInvalidDate) {
		t.Fatalf("invalid query date error = %v, want ErrInvalidDate", err)
	}
}
