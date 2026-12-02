package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch56-go-app-calendar-06"
)

func TestSingleDayAndYearBoundary(t *testing.T) {
	i, _ := impl.NewCalendarAllDayCoverageIndex(23)
	if _, err := i.CreateAllDay("one", "cal", "2026-12-31", "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	frags, _ := i.SplitAcrossDays("one")
	if len(frags) != 1 || frags[0].Date != "2026-12-31" || !frags[0].Active {
		t.Fatalf("single-day fragments = %+v", frags)
	}
	if _, err := i.CreateAllDay("year", "cal", "2026-12-31", "2027-01-02"); err != nil {
		t.Fatal(err)
	}
	if got, err := i.CountCoverage("cal", "2026-12-31", "2027-01-02"); err != nil || got != 4 {
		t.Fatalf("year coverage = %d, %v", got, err)
	}
}

func TestAllDayEventCapacity(t *testing.T) {
	i, _ := impl.NewCalendarAllDayCoverageIndex(0)
	for n := 0; n < 512; n++ {
		if _, err := i.CreateAllDay(fmt.Sprintf("e-%03d", n), "cal", "2026-01-01", "2026-01-01"); err != nil {
			t.Fatalf("event %d: %v", n, err)
		}
	}
	if _, err := i.CreateAllDay("too-many", "cal", "2026-01-01", "2026-01-01"); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("event cap error = %v", err)
	}
	if _, err := i.EventState("too-many"); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("failed event leaked: %v", err)
	}
}

func TestFragmentCapacityRollsBack(t *testing.T) {
	i, _ := impl.NewCalendarAllDayCoverageIndex(0)
	if _, err := i.CreateAllDay("full", "cal", "2020-01-01", "2025-08-09"); err != nil {
		t.Fatal(err)
	}
	if got := i.FragmentCount("full"); got != 2048 {
		t.Fatalf("full fragment count = %d", got)
	}
	if _, err := i.CreateAllDay("overflow", "cal", "2026-01-01", "2026-01-01"); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("fragment cap error = %v", err)
	}
	if _, err := i.EventState("overflow"); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("overflow event leaked: %v", err)
	}
	if got := i.FragmentCount("overflow"); got != 0 {
		t.Fatalf("overflow fragments = %d", got)
	}
}

func TestCancelIdempotentAndBoundaryPreserved(t *testing.T) {
	i, _ := impl.NewCalendarAllDayCoverageIndex(4)
	_, _ = i.CreateAllDay("e", "cal", "2026-02-27", "2026-03-01")
	if err := i.ChangeDayBoundary(9); err != nil {
		t.Fatal(err)
	}
	if got, err := i.CancelAllDay("e"); err != nil || got != 3 {
		t.Fatalf("cancel = %d, %v", got, err)
	}
	if got, err := i.CancelAllDay("e"); err != nil || got != 0 {
		t.Fatalf("second cancel = %d, %v", got, err)
	}
	notes, _ := i.ExplainDateOwnership("e")
	for _, note := range notes {
		if note.BoundaryHour != 4 || note.Active {
			t.Fatalf("note changed: %+v", note)
		}
	}
	if got := i.ListDayCoverage("cal", "2026-02-28"); len(got) != 0 {
		t.Fatalf("canceled coverage = %+v", got)
	}
}

func TestThreeDayCoverageKeepsOwnershipAcrossDisplayTimezone(t *testing.T) {
	i, _ := impl.NewCalendarAllDayCoverageIndex(0)
	_, _ = i.CreateAllDay("offsite", "cal", "2026-03-01", "2026-03-03")
	if err := i.ChangeDayBoundary(6); err != nil {
		t.Fatal(err)
	}

	for _, date := range []string{"2026-03-01", "2026-03-02", "2026-03-03"} {
		view, err := i.QueryDay("cal", date, "UTC+8")
		if err != nil {
			t.Fatal(err)
		}
		if view.DisplayTZ != "UTC+8" || view.AllDayCount != 1 ||
			len(view.AllDay) != 1 || view.AllDay[0].Date != date ||
			view.AllDay[0].BoundaryHour != 0 {
			t.Fatalf("view for %s = %+v", date, view)
		}
	}

	if got, err := i.CancelAllDay("offsite"); err != nil || got != 3 {
		t.Fatalf("cancel = %d, %v", got, err)
	}
	if got, err := i.CountCoverage("cal", "2026-03-01", "2026-03-03"); err != nil || got != 0 {
		t.Fatalf("coverage after cancel = %d, %v", got, err)
	}
	if got := i.FragmentCount("offsite"); got != 3 {
		t.Fatalf("fragment count after cancel = %d", got)
	}
}
