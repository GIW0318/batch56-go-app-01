package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch56-go-app-calendar-01"
)

func newLedger(t *testing.T) *impl.CalendarZoneProjectionLedger {
	t.Helper()
	l := impl.NewCalendarZoneProjectionLedger()
	if l == nil {
		t.Fatal("NewCalendarZoneProjectionLedger returned nil")
	}
	return l
}

func mustCreateEvent(t *testing.T, l *impl.CalendarZoneProjectionLedger, eventID string, start time.Time, zone string) impl.Event {
	t.Helper()
	event, err := l.CreateEvent(eventID, start, zone)
	if err != nil {
		t.Fatalf("CreateEvent(%q, %v, %q) failed: %v", eventID, start, zone, err)
	}
	return event
}

func mustAddAttendee(t *testing.T, l *impl.CalendarZoneProjectionLedger, eventID, attendeeID, zone string) impl.Attendee {
	t.Helper()
	attendee, err := l.AddAttendee(eventID, attendeeID, zone)
	if err != nil {
		t.Fatalf("AddAttendee(%q, %q, %q) failed: %v", eventID, attendeeID, zone, err)
	}
	return attendee
}

func mustProject(t *testing.T, l *impl.CalendarZoneProjectionLedger, eventID, attendeeID string) impl.Projection {
	t.Helper()
	projection, err := l.ProjectLocal(eventID, attendeeID)
	if err != nil {
		t.Fatalf("ProjectLocal(%q, %q) failed: %v", eventID, attendeeID, err)
	}
	return projection
}

func TestCreateEventValidatesInput(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	if _, err := l.CreateEvent("", start, "Asia/Shanghai"); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("empty event id error = %v, want ErrInvalidEvent", err)
	}
	if _, err := l.CreateEvent("evt-1", start, "Not/AZone"); !errors.Is(err, impl.ErrInvalidZone) {
		t.Fatalf("invalid zone error = %v, want ErrInvalidZone", err)
	}
}

func TestCreateEventPinsRuleSetVersion(t *testing.T) {
	l := newLedger(t)
	if err := l.PinRuleSet("America/New_York", 2); err != nil {
		t.Fatalf("PinRuleSet failed: %v", err)
	}
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	pinned := mustCreateEvent(t, l, "evt-ny", start, "America/New_York")
	if pinned.RuleSetVersion != 2 {
		t.Fatalf("pinned version = %d, want 2", pinned.RuleSetVersion)
	}
	fresh := mustCreateEvent(t, l, "evt-tokyo", start, "Asia/Tokyo")
	if fresh.RuleSetVersion != 1 {
		t.Fatalf("default version = %d, want 1 for a zone without an upgrade", fresh.RuleSetVersion)
	}
}

func TestAddAttendeeValidatesInput(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	if _, err := l.AddAttendee("evt-1", "", "Europe/London"); !errors.Is(err, impl.ErrInvalidAttendee) {
		t.Fatalf("empty attendee error = %v, want ErrInvalidAttendee", err)
	}
	if _, err := l.AddAttendee("evt-1", "amy", "Bad/Zone"); !errors.Is(err, impl.ErrInvalidZone) {
		t.Fatalf("invalid attendee zone error = %v, want ErrInvalidZone", err)
	}
	mustAddAttendee(t, l, "evt-1", "amy", "Europe/London")
	if _, err := l.AddAttendee("evt-1", "amy", "Europe/London"); !errors.Is(err, impl.ErrAttendeeExists) {
		t.Fatalf("duplicate attendee error = %v, want ErrAttendeeExists", err)
	}
	if _, err := l.AddAttendee("ghost", "amy", "Europe/London"); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("unknown event error = %v, want ErrEventNotFound", err)
	}
}

func TestProjectLocalAcrossZones(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 9, 0, 0, 0, time.FixedZone("CST", 8*3600))
	mustCreateEvent(t, l, "evt-1", start, "Asia/Shanghai")
	mustAddAttendee(t, l, "evt-1", "newyork", "America/New_York")
	mustAddAttendee(t, l, "evt-1", "london", "Europe/London")

	ny := mustProject(t, l, "evt-1", "newyork")
	london := mustProject(t, l, "evt-1", "london")
	if ny.LocalTime.Day() != 9 || ny.LocalTime.Hour() != 21 {
		t.Fatalf("New York projection = %v, want 2025-06-09 21:00 local", ny.LocalTime)
	}
	if london.LocalTime.Day() != 10 || london.LocalTime.Hour() != 2 {
		t.Fatalf("London projection = %v, want 2025-06-10 02:00 local", london.LocalTime)
	}
}

func TestProjectLocalIsIdempotent(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	mustAddAttendee(t, l, "evt-1", "amy", "America/New_York")
	first := mustProject(t, l, "evt-1", "amy")
	second := mustProject(t, l, "evt-1", "amy")
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated projection = %+v, want the identical %+v", second, first)
	}
	if len(l.ListProjections("evt-1")) != 1 {
		t.Fatalf("projections = %d, want one stable projection", len(l.ListProjections("evt-1")))
	}
}

func TestProjectLocalLondonSummerOffset(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	mustAddAttendee(t, l, "evt-1", "london", "Europe/London")
	projection := mustProject(t, l, "evt-1", "london")
	if projection.OffsetSeconds != 3600 {
		t.Fatalf("London offset = %d, want 3600 during summer time", projection.OffsetSeconds)
	}
	if projection.LocalTime.Hour() != 2 {
		t.Fatalf("London local hour = %d, want 2", projection.LocalTime.Hour())
	}
}

func TestDSTGapShiftsForward(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 3, 9, 7, 30, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	mustAddAttendee(t, l, "evt-1", "newyork", "America/New_York")
	projection := mustProject(t, l, "evt-1", "newyork")
	if projection.LocalTime.Hour() != 3 || projection.LocalTime.Minute() != 30 {
		t.Fatalf("gap projection local = %v, want 03:30 after the spring-forward gap", projection.LocalTime)
	}
	if projection.OffsetSeconds != -14400 {
		t.Fatalf("gap projection offset = %d, want -14400", projection.OffsetSeconds)
	}
	if projection.Disambiguation != impl.DisambiguationGapForward {
		t.Fatalf("gap disambiguation = %q, want %q", projection.Disambiguation, impl.DisambiguationGapForward)
	}
}

func TestDSTAmbiguousUsesEarlierOffset(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 11, 2, 5, 30, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	mustAddAttendee(t, l, "evt-1", "newyork", "America/New_York")
	projection := mustProject(t, l, "evt-1", "newyork")
	if projection.LocalTime.Hour() != 1 || projection.LocalTime.Minute() != 30 {
		t.Fatalf("ambiguous projection local = %v, want 01:30", projection.LocalTime)
	}
	if projection.OffsetSeconds != -14400 {
		t.Fatalf("ambiguous projection offset = %d, want the earlier -14400", projection.OffsetSeconds)
	}
	if projection.Disambiguation != impl.DisambiguationAmbiguousEarlier {
		t.Fatalf("ambiguous disambiguation = %q, want %q", projection.Disambiguation, impl.DisambiguationAmbiguousEarlier)
	}
}

func TestExplainOffsetReportsDisambiguation(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	mustAddAttendee(t, l, "evt-1", "shanghai", "Asia/Shanghai")
	mustProject(t, l, "evt-1", "shanghai")
	explained, err := l.ExplainOffset("evt-1", "shanghai")
	if err != nil {
		t.Fatalf("ExplainOffset failed: %v", err)
	}
	if explained.OffsetSeconds != 28800 {
		t.Fatalf("explained offset = %d, want 28800", explained.OffsetSeconds)
	}
	if explained.Disambiguation != impl.DisambiguationNormal {
		t.Fatalf("explained disambiguation = %q, want %q", explained.Disambiguation, impl.DisambiguationNormal)
	}
}

func TestPinRuleSetUpgradeKeepsExistingProjection(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-old", start, "America/New_York")
	mustAddAttendee(t, l, "evt-old", "amy", "America/New_York")
	before := mustProject(t, l, "evt-old", "amy")

	if err := l.PinRuleSet("America/New_York", 2); err != nil {
		t.Fatalf("PinRuleSet upgrade failed: %v", err)
	}
	after := mustProject(t, l, "evt-old", "amy")
	if after.RuleSetVersion != 1 || after.Version != before.Version {
		t.Fatalf("old event projection = version %d ruleset %d, want the pinned version 1 unchanged", after.Version, after.RuleSetVersion)
	}
	if !after.LocalTime.Equal(before.LocalTime) {
		t.Fatalf("old event local time changed from %v to %v", before.LocalTime, after.LocalTime)
	}
	fresh := mustCreateEvent(t, l, "evt-new", start, "America/New_York")
	if fresh.RuleSetVersion != 2 {
		t.Fatalf("new event version = %d, want 2 after the upgrade", fresh.RuleSetVersion)
	}
}

func TestRepinRuleSetCreatesNewVersion(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "America/New_York")
	mustAddAttendee(t, l, "evt-1", "amy", "America/New_York")
	first := mustProject(t, l, "evt-1", "amy")
	if first.Version != 1 {
		t.Fatalf("initial projection version = %d, want 1", first.Version)
	}
	if err := l.PinRuleSet("America/New_York", 2); err != nil {
		t.Fatalf("PinRuleSet failed: %v", err)
	}
	repinned, err := l.RepinRuleSet("evt-1", 2)
	if err != nil {
		t.Fatalf("RepinRuleSet failed: %v", err)
	}
	if len(repinned) != 1 {
		t.Fatalf("repinned projections = %d, want 1", len(repinned))
	}
	if repinned[0].RuleSetVersion != 2 || repinned[0].Version != 2 {
		t.Fatalf("repinned projection = ruleset %d version %d, want ruleset 2 version 2", repinned[0].RuleSetVersion, repinned[0].Version)
	}
	current := mustProject(t, l, "evt-1", "amy")
	if current.RuleSetVersion != 2 || current.Version != 2 {
		t.Fatalf("current projection = ruleset %d version %d, want the repinned one", current.RuleSetVersion, current.Version)
	}
}

func TestRepinRejectsUnavailableRuleSet(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "America/New_York")
	mustAddAttendee(t, l, "evt-1", "amy", "America/New_York")
	if _, err := l.RepinRuleSet("evt-1", 7); !errors.Is(err, impl.ErrUnknownRuleSet) {
		t.Fatalf("unavailable ruleset error = %v, want ErrUnknownRuleSet", err)
	}
}

func TestCancelEventBlocksNewProjections(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "America/New_York")
	mustAddAttendee(t, l, "evt-1", "amy", "America/New_York")
	if err := l.CancelEvent("evt-1"); err != nil {
		t.Fatalf("CancelEvent failed: %v", err)
	}
	if _, err := l.ProjectLocal("evt-1", "amy"); !errors.Is(err, impl.ErrEventCancelled) {
		t.Fatalf("projection after cancel error = %v, want ErrEventCancelled", err)
	}
	if err := l.PinRuleSet("America/New_York", 2); err != nil {
		t.Fatalf("PinRuleSet failed: %v", err)
	}
	if _, err := l.RepinRuleSet("evt-1", 2); !errors.Is(err, impl.ErrEventCancelled) {
		t.Fatalf("repin after cancel error = %v, want ErrEventCancelled", err)
	}
}

func TestQueryDayWindowFiltersByStart(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	mustAddAttendee(t, l, "evt-1", "amy", "Europe/London")

	before, err := l.QueryDayWindow("evt-1", time.Date(2025, 6, 9, 0, 0, 0, 0, time.UTC), time.Date(2025, 6, 9, 23, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("QueryDayWindow before event failed: %v", err)
	}
	if len(before) != 0 {
		t.Fatalf("projections before the event = %d, want 0", len(before))
	}
	covering, err := l.QueryDayWindow("evt-1", time.Date(2025, 6, 10, 0, 0, 0, 0, time.UTC), time.Date(2025, 6, 10, 23, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("QueryDayWindow covering event failed: %v", err)
	}
	if len(covering) != 1 {
		t.Fatalf("projections inside the window = %d, want 1", len(covering))
	}
}

func TestListProjectionsOnePerAttendee(t *testing.T) {
	l := newLedger(t)
	start := time.Date(2025, 6, 10, 1, 0, 0, 0, time.UTC)
	mustCreateEvent(t, l, "evt-1", start, "UTC")
	mustAddAttendee(t, l, "evt-1", "amy", "America/New_York")
	mustAddAttendee(t, l, "evt-1", "bob", "Europe/London")
	mustProject(t, l, "evt-1", "amy")
	mustProject(t, l, "evt-1", "bob")
	projections := l.ListProjections("evt-1")
	if len(projections) != 2 {
		t.Fatalf("projections = %d, want one per attendee", len(projections))
	}
	zones := map[string]bool{}
	for _, projection := range projections {
		if !projection.Valid {
			t.Fatalf("projection for %q is not valid", projection.AttendeeID)
		}
		zones[projection.Zone] = true
	}
	if !zones["America/New_York"] || !zones["Europe/London"] {
		t.Fatalf("projection zones = %v, want both attendee zones", zones)
	}
}
