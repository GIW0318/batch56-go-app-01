package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch56-go-app-calendar-07"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func weekdayBase() []time.Weekday {
	return []time.Weekday{
		time.Monday,
		time.Tuesday,
		time.Wednesday,
		time.Thursday,
		time.Friday,
	}
}

func newRuleStack(t *testing.T) *impl.CalendarWorkdayRuleStack {
	t.Helper()
	c := impl.NewCalendarWorkdayRuleStack()
	if err := c.SetBaseWeek(weekdayBase()); err != nil {
		t.Fatalf("SetBaseWeek: %v", err)
	}
	return c
}

func mustPublish(t *testing.T, c *impl.CalendarWorkdayRuleStack) int {
	t.Helper()
	version, err := c.PublishRuleSet()
	if err != nil {
		t.Fatalf("PublishRuleSet: %v", err)
	}
	if version <= 0 {
		t.Fatalf("PublishRuleSet returned version %d", version)
	}
	return version
}

func TestResolveUsesBaseWeek(t *testing.T) {
	c := newRuleStack(t)
	mustPublish(t, c)
	cases := []struct {
		day  time.Time
		want bool
	}{
		{date(2026, time.October, 5), true},
		{date(2026, time.October, 3), false},
		{date(2026, time.October, 4), false},
	}
	for _, tc := range cases {
		got, err := c.ResolveWorkday("cn", tc.day)
		if err != nil {
			t.Fatalf("ResolveWorkday(%s): %v", tc.day.Format(impl.DateLayout), err)
		}
		if got != tc.want {
			t.Fatalf("ResolveWorkday(%s) = %v, want %v", tc.day.Format(impl.DateLayout), got, tc.want)
		}
	}
}

func TestSetBaseWeekRejectsEmpty(t *testing.T) {
	c := impl.NewCalendarWorkdayRuleStack()
	if err := c.SetBaseWeek(nil); !errors.Is(err, impl.ErrInvalidBaseWeek) {
		t.Fatalf("SetBaseWeek(nil) error = %v, want ErrInvalidBaseWeek", err)
	}
	if err := c.SetBaseWeek([]time.Weekday{}); !errors.Is(err, impl.ErrInvalidBaseWeek) {
		t.Fatalf("SetBaseWeek(empty) error = %v, want ErrInvalidBaseWeek", err)
	}
	if _, err := c.PublishRuleSet(); !errors.Is(err, impl.ErrNoBaseWeek) {
		t.Fatalf("PublishRuleSet without base week error = %v, want ErrNoBaseWeek", err)
	}
}

func TestHolidayOverridesBase(t *testing.T) {
	c := newRuleStack(t)
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 5), date(2026, time.October, 6)}); err != nil {
		t.Fatalf("ApplyHolidaySet: %v", err)
	}
	mustPublish(t, c)
	got, err := c.ResolveWorkday("cn", date(2026, time.October, 5))
	if err != nil {
		t.Fatalf("ResolveWorkday(holiday): %v", err)
	}
	if got {
		t.Fatalf("holiday resolved as a workday")
	}
	explain, err := c.ExplainWorkday("cn", date(2026, time.October, 5))
	if err != nil {
		t.Fatalf("ExplainWorkday(holiday): %v", err)
	}
	if explain.Layer != impl.LayerHoliday {
		t.Fatalf("holiday layer = %q, want %q", explain.Layer, impl.LayerHoliday)
	}
	regular, err := c.ResolveWorkday("cn", date(2026, time.October, 7))
	if err != nil {
		t.Fatalf("ResolveWorkday(regular): %v", err)
	}
	if !regular {
		t.Fatalf("regular Wednesday resolved as non-workday")
	}
}

func TestMakeupOverridesBase(t *testing.T) {
	c := newRuleStack(t)
	if err := c.MakeupWorkday("cn", []time.Time{date(2026, time.October, 3)}); err != nil {
		t.Fatalf("MakeupWorkday: %v", err)
	}
	mustPublish(t, c)
	got, err := c.ResolveWorkday("cn", date(2026, time.October, 3))
	if err != nil {
		t.Fatalf("ResolveWorkday(makeup): %v", err)
	}
	if !got {
		t.Fatalf("makeup Saturday resolved as non-workday")
	}
	explain, err := c.ExplainWorkday("cn", date(2026, time.October, 3))
	if err != nil {
		t.Fatalf("ExplainWorkday(makeup): %v", err)
	}
	if explain.Layer != impl.LayerMakeup {
		t.Fatalf("makeup layer = %q, want %q", explain.Layer, impl.LayerMakeup)
	}
}

func TestMakeupWinsOverHoliday(t *testing.T) {
	c := newRuleStack(t)
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 5)}); err != nil {
		t.Fatalf("ApplyHolidaySet: %v", err)
	}
	if err := c.MakeupWorkday("cn", []time.Time{date(2026, time.October, 5)}); err != nil {
		t.Fatalf("MakeupWorkday: %v", err)
	}
	mustPublish(t, c)
	got, err := c.ResolveWorkday("cn", date(2026, time.October, 5))
	if err != nil {
		t.Fatalf("ResolveWorkday: %v", err)
	}
	if !got {
		t.Fatalf("makeup workday lost to the holiday layer")
	}
	explain, err := c.ExplainWorkday("cn", date(2026, time.October, 5))
	if err != nil {
		t.Fatalf("ExplainWorkday: %v", err)
	}
	if explain.Layer != impl.LayerMakeup {
		t.Fatalf("layer for makeup-over-holiday = %q, want %q", explain.Layer, impl.LayerMakeup)
	}
}

func TestPublishedRuleSetFrozenUntilNextPublish(t *testing.T) {
	c := newRuleStack(t)
	v1 := mustPublish(t, c)
	before, err := c.ResolveWorkday("cn", date(2026, time.October, 5))
	if err != nil {
		t.Fatalf("ResolveWorkday(before): %v", err)
	}
	if !before {
		t.Fatalf("Monday without holidays is not a workday")
	}
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 5)}); err != nil {
		t.Fatalf("ApplyHolidaySet(draft): %v", err)
	}
	during, err := c.ResolveWorkday("cn", date(2026, time.October, 5))
	if err != nil {
		t.Fatalf("ResolveWorkday(during): %v", err)
	}
	if !during {
		t.Fatalf("draft holiday changed the published rule set")
	}
	v2 := mustPublish(t, c)
	if v2 != v1+1 {
		t.Fatalf("second publish version = %d, want %d", v2, v1+1)
	}
	after, err := c.ResolveWorkday("cn", date(2026, time.October, 5))
	if err != nil {
		t.Fatalf("ResolveWorkday(after): %v", err)
	}
	if after {
		t.Fatalf("newly published holiday did not take effect")
	}
}

func TestResolveRejectsMissingInputs(t *testing.T) {
	c := newRuleStack(t)
	mustPublish(t, c)
	if _, err := c.ResolveWorkday("", date(2026, time.October, 5)); !errors.Is(err, impl.ErrEmptyRegion) {
		t.Fatalf("ResolveWorkday(empty region) error = %v, want ErrEmptyRegion", err)
	}
	fresh := impl.NewCalendarWorkdayRuleStack()
	if err := fresh.SetBaseWeek(weekdayBase()); err != nil {
		t.Fatalf("SetBaseWeek(fresh): %v", err)
	}
	if _, err := fresh.ResolveWorkday("cn", date(2026, time.October, 5)); !errors.Is(err, impl.ErrNoRuleSet) {
		t.Fatalf("ResolveWorkday(no rules) error = %v, want ErrNoRuleSet", err)
	}
}

func TestExplainWorkdayNamesLayer(t *testing.T) {
	c := newRuleStack(t)
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 5)}); err != nil {
		t.Fatalf("ApplyHolidaySet: %v", err)
	}
	if err := c.MakeupWorkday("cn", []time.Time{date(2026, time.October, 3)}); err != nil {
		t.Fatalf("MakeupWorkday: %v", err)
	}
	version := mustPublish(t, c)
	cases := []struct {
		day   time.Time
		layer string
		work  bool
	}{
		{date(2026, time.October, 5), impl.LayerHoliday, false},
		{date(2026, time.October, 3), impl.LayerMakeup, true},
		{date(2026, time.October, 7), impl.LayerBase, true},
		{date(2026, time.October, 4), impl.LayerBase, false},
	}
	for _, tc := range cases {
		explain, err := c.ExplainWorkday("cn", tc.day)
		if err != nil {
			t.Fatalf("ExplainWorkday(%s): %v", tc.day.Format(impl.DateLayout), err)
		}
		if explain.Layer != tc.layer || explain.Workday != tc.work {
			t.Fatalf("ExplainWorkday(%s) = layer %q work %v, want %q/%v",
				tc.day.Format(impl.DateLayout), explain.Layer, explain.Workday, tc.layer, tc.work)
		}
		if explain.RuleVersion != version {
			t.Fatalf("ExplainWorkday(%s) version = %d, want %d", tc.day.Format(impl.DateLayout), explain.RuleVersion, version)
		}
		if explain.Date != tc.day.Format(impl.DateLayout) {
			t.Fatalf("ExplainWorkday date = %q, want %q", explain.Date, tc.day.Format(impl.DateLayout))
		}
	}
}

func TestShiftSkipsNonWorkdays(t *testing.T) {
	c := newRuleStack(t)
	mustPublish(t, c)
	got, err := c.ShiftToWorkday("cn", date(2026, time.October, 3), 5)
	if err != nil {
		t.Fatalf("ShiftToWorkday(Saturday): %v", err)
	}
	if !got.Equal(date(2026, time.October, 5)) {
		t.Fatalf("ShiftToWorkday(Saturday) = %s, want 2026-10-05", got.Format(impl.DateLayout))
	}
	same, err := c.ShiftToWorkday("cn", date(2026, time.October, 7), 3)
	if err != nil {
		t.Fatalf("ShiftToWorkday(Wednesday): %v", err)
	}
	if !same.Equal(date(2026, time.October, 7)) {
		t.Fatalf("ShiftToWorkday(workday) = %s, want the same day", same.Format(impl.DateLayout))
	}
}

func TestShiftFailsAtLimit(t *testing.T) {
	c := newRuleStack(t)
	holidays := make([]time.Time, 0, 31)
	for d := 1; d <= 31; d++ {
		holidays = append(holidays, date(2026, time.December, d))
	}
	if err := c.ApplyHolidaySet("cn", holidays); err != nil {
		t.Fatalf("ApplyHolidaySet(December): %v", err)
	}
	mustPublish(t, c)
	if _, err := c.ShiftToWorkday("cn", date(2026, time.December, 1), 10); !errors.Is(err, impl.ErrShiftLimit) {
		t.Fatalf("ShiftToWorkday over a full holiday month error = %v, want ErrShiftLimit", err)
	}
}

func TestShiftStopsAtMakeupDay(t *testing.T) {
	c := newRuleStack(t)
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 9)}); err != nil {
		t.Fatalf("ApplyHolidaySet: %v", err)
	}
	if err := c.MakeupWorkday("cn", []time.Time{date(2026, time.October, 10)}); err != nil {
		t.Fatalf("MakeupWorkday: %v", err)
	}
	mustPublish(t, c)
	got, err := c.ShiftToWorkday("cn", date(2026, time.October, 9), 5)
	if err != nil {
		t.Fatalf("ShiftToWorkday(Friday holiday): %v", err)
	}
	if !got.Equal(date(2026, time.October, 10)) {
		t.Fatalf("ShiftToWorkday = %s, want the makeup Saturday 2026-10-10", got.Format(impl.DateLayout))
	}
}

func TestSchedulePinnedToRuleVersion(t *testing.T) {
	c := newRuleStack(t)
	v1 := mustPublish(t, c)
	item, err := c.ScheduleItem("item-1", "cn", date(2026, time.October, 8))
	if err != nil {
		t.Fatalf("ScheduleItem: %v", err)
	}
	if item.RuleVersion != v1 {
		t.Fatalf("scheduled item version = %d, want %d", item.RuleVersion, v1)
	}
	if !item.Date.Equal(date(2026, time.October, 8)) {
		t.Fatalf("scheduled item date = %s, want 2026-10-08", item.Date.Format(impl.DateLayout))
	}
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 8)}); err != nil {
		t.Fatalf("ApplyHolidaySet: %v", err)
	}
	v2 := mustPublish(t, c)
	if v2 == v1 {
		t.Fatalf("publish did not advance the version")
	}
	stored, ok := c.Item("item-1")
	if !ok {
		t.Fatalf("Item(item-1) missing")
	}
	if stored.RuleVersion != v1 {
		t.Fatalf("stored item moved to version %d without a reflow", stored.RuleVersion)
	}
	if !stored.Date.Equal(date(2026, time.October, 8)) {
		t.Fatalf("stored item moved to %s without a reflow", stored.Date.Format(impl.DateLayout))
	}
}

func TestReflowMovesOnlyExplicitly(t *testing.T) {
	c := newRuleStack(t)
	v1 := mustPublish(t, c)
	if _, err := c.ScheduleItem("item-1", "cn", date(2026, time.October, 8)); err != nil {
		t.Fatalf("ScheduleItem: %v", err)
	}
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 8), date(2026, time.October, 9)}); err != nil {
		t.Fatalf("ApplyHolidaySet: %v", err)
	}
	if err := c.MakeupWorkday("cn", []time.Time{date(2026, time.October, 10)}); err != nil {
		t.Fatalf("MakeupWorkday: %v", err)
	}
	v2 := mustPublish(t, c)
	stored, ok := c.Item("item-1")
	if !ok {
		t.Fatalf("Item(item-1) missing")
	}
	result, err := c.ReflowByRule([]impl.ScheduledItem{stored}, v2)
	if err != nil {
		t.Fatalf("ReflowByRule(item-1, %d): %v", v2, err)
	}
	if result.FromVersion != v1 || result.ToVersion != v2 {
		t.Fatalf("reflow versions = %d -> %d, want %d -> %d", result.FromVersion, result.ToVersion, v1, v2)
	}
	if len(result.Previous) != 1 || !result.Previous[0].Date.Equal(date(2026, time.October, 8)) {
		t.Fatalf("reflow previous snapshot = %+v, want the original 2026-10-08", result.Previous)
	}
	if len(result.Items) != 1 {
		t.Fatalf("reflow returned %d items, want 1", len(result.Items))
	}
	if !result.Items[0].Date.Equal(date(2026, time.October, 10)) {
		t.Fatalf("reflowed date = %s, want 2026-10-10", result.Items[0].Date.Format(impl.DateLayout))
	}
	if result.Items[0].RuleVersion != v2 {
		t.Fatalf("reflowed item version = %d, want %d", result.Items[0].RuleVersion, v2)
	}
	after, _ := c.Item("item-1")
	if !after.Date.Equal(date(2026, time.October, 10)) {
		t.Fatalf("stored item was not moved by the explicit reflow")
	}
	if _, err := c.ReflowByRule([]impl.ScheduledItem{stored}, 99); !errors.Is(err, impl.ErrRuleVersionNotFound) {
		t.Fatalf("ReflowByRule(unknown version) error = %v, want ErrRuleVersionNotFound", err)
	}
}

func TestSnapshotIsImmutableCopy(t *testing.T) {
	c := newRuleStack(t)
	if err := c.ApplyHolidaySet("cn", []time.Time{date(2026, time.October, 5)}); err != nil {
		t.Fatalf("ApplyHolidaySet: %v", err)
	}
	version := mustPublish(t, c)
	snap, err := c.SnapshotRuleSet()
	if err != nil {
		t.Fatalf("SnapshotRuleSet: %v", err)
	}
	if snap.Version != version {
		t.Fatalf("snapshot version = %d, want %d", snap.Version, version)
	}
	if len(snap.BaseWeek) != 5 {
		t.Fatalf("snapshot base week length = %d, want 5", len(snap.BaseWeek))
	}
	if len(snap.Holidays["cn"]) != 1 {
		t.Fatalf("snapshot holidays for cn = %v, want one date", snap.Holidays["cn"])
	}
	snap.BaseWeek[0] = time.Sunday
	snap.Holidays["cn"] = append(snap.Holidays["cn"], "2026-10-06")
	stillWorkday, err := c.ResolveWorkday("cn", date(2026, time.October, 6))
	if err != nil {
		t.Fatalf("ResolveWorkday(after snapshot mutation): %v", err)
	}
	if !stillWorkday {
		t.Fatalf("mutating the snapshot changed the live rule set")
	}
	again, err := c.SnapshotRuleSet()
	if err != nil {
		t.Fatalf("SnapshotRuleSet(second): %v", err)
	}
	if len(again.Holidays["cn"]) != 1 {
		t.Fatalf("second snapshot holidays = %v, want one date", again.Holidays["cn"])
	}
}

func TestListRuleVersionsAscending(t *testing.T) {
	c := newRuleStack(t)
	mustPublish(t, c)
	mustPublish(t, c)
	mustPublish(t, c)
	versions := c.ListRuleVersions()
	if len(versions) != 3 {
		t.Fatalf("ListRuleVersions() = %v, want three versions", versions)
	}
	for i, v := range versions {
		if v != i+1 {
			t.Fatalf("ListRuleVersions() = %v, want [1 2 3]", versions)
		}
	}
}
