package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-calendar-03"
)

func mustReserve(t *testing.T, c *impl.CalendarFreeBusyArbiter, calendarID, eventID, title string, start, end int64, attendees []string) {
	t.Helper()
	if err := c.ReserveTentative(calendarID, eventID, title, start, end, attendees); err != nil {
		t.Fatalf("ReserveTentative(%q) failed: %v", eventID, err)
	}
}

func mustQuery(t *testing.T, c *impl.CalendarFreeBusyArbiter, viewer, calendarID string, from, to int64, watermark int64) impl.FreeBusyResult {
	t.Helper()
	res, err := c.QueryFreeBusy(viewer, calendarID, from, to, watermark)
	if err != nil {
		t.Fatalf("QueryFreeBusy(%s, [%d,%d), wm %d) failed: %v", viewer, from, to, watermark, err)
	}
	return res
}

func TestBusyOnlyHidesTitleAndAttendees(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	if err := c.SetVisibility("viewer1", "cal1", impl.VisibilityBusyOnly); err != nil {
		t.Fatalf("SetVisibility failed: %v", err)
	}
	mustReserve(t, c, "cal1", "e1", "roadmap sync", 600, 660, []string{"ann"})
	wm := c.Watermark("cal1")

	res := mustQuery(t, c, "viewer1", "cal1", 0, 1440, wm)
	if len(res.Blocks) != 1 {
		t.Fatalf("blocks = %+v, want one busy block", res.Blocks)
	}
	block := res.Blocks[0]
	if block.EventID != "e1" || block.Start != 600 || block.End != 660 || block.Status != impl.EventTentative {
		t.Fatalf("block = %+v, want the e1 occupancy", block)
	}
	if block.Title != "" || len(block.Attendees) != 0 {
		t.Fatalf("busy-only block leaked details: %+v", block)
	}
}

func TestDetailVisibilityShowsTitleAndAttendees(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	if err := c.SetVisibility("viewer1", "cal1", impl.VisibilityDetail); err != nil {
		t.Fatalf("SetVisibility failed: %v", err)
	}
	mustReserve(t, c, "cal1", "e1", "roadmap sync", 600, 660, []string{"ann", "bob"})
	wm := c.Watermark("cal1")

	res := mustQuery(t, c, "viewer1", "cal1", 0, 1440, wm)
	if len(res.Blocks) != 1 {
		t.Fatalf("blocks = %+v, want one block", res.Blocks)
	}
	block := res.Blocks[0]
	if block.Title != "roadmap sync" {
		t.Fatalf("block title = %q, want roadmap sync", block.Title)
	}
	if len(block.Attendees) != 2 || block.Attendees[0] != "ann" || block.Attendees[1] != "bob" {
		t.Fatalf("block attendees = %v, want [ann bob]", block.Attendees)
	}
	if len(res.Fields) != 5 {
		t.Fatalf("fields = %v, want the five detail fields", res.Fields)
	}
}

func TestDefaultVisibilityIsBusyOnly(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "secret review", 600, 660, []string{"ann"})
	wm := c.Watermark("cal1")

	res := mustQuery(t, c, "stranger", "cal1", 0, 1440, wm)
	if len(res.Blocks) != 1 {
		t.Fatalf("blocks = %+v, want one block", res.Blocks)
	}
	if res.Blocks[0].Title != "" || len(res.Blocks[0].Attendees) != 0 {
		t.Fatalf("default visibility leaked details: %+v", res.Blocks[0])
	}
}

func TestListVisibleFieldsPerLevel(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	if err := c.SetVisibility("busy", "cal1", impl.VisibilityBusyOnly); err != nil {
		t.Fatalf("SetVisibility busy failed: %v", err)
	}
	if err := c.SetVisibility("detail", "cal1", impl.VisibilityDetail); err != nil {
		t.Fatalf("SetVisibility detail failed: %v", err)
	}
	busyFields, err := c.ListVisibleFields("busy", "cal1")
	if err != nil {
		t.Fatalf("ListVisibleFields(busy) failed: %v", err)
	}
	wantBusy := []string{impl.FieldStart, impl.FieldEnd, impl.FieldStatus}
	if !reflect.DeepEqual(busyFields, wantBusy) {
		t.Fatalf("busy fields = %v, want %v", busyFields, wantBusy)
	}
	detailFields, err := c.ListVisibleFields("detail", "cal1")
	if err != nil {
		t.Fatalf("ListVisibleFields(detail) failed: %v", err)
	}
	wantDetail := []string{impl.FieldStart, impl.FieldEnd, impl.FieldStatus, impl.FieldTitle, impl.FieldAttendees}
	if !reflect.DeepEqual(detailFields, wantDetail) {
		t.Fatalf("detail fields = %v, want %v", detailFields, wantDetail)
	}
	if _, err := c.ListVisibleFields("other", "cal1"); err != nil {
		t.Fatalf("ListVisibleFields(default) failed: %v", err)
	}
}

func TestTouchingIntervalsDoNotConflict(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)

	after, err := c.CheckConflict("cal1", 660, 720)
	if err != nil {
		t.Fatalf("CheckConflict(after) failed: %v", err)
	}
	if len(after) != 0 {
		t.Fatalf("conflicts after the block = %+v, want none at a touching endpoint", after)
	}
	before, err := c.CheckConflict("cal1", 540, 600)
	if err != nil {
		t.Fatalf("CheckConflict(before) failed: %v", err)
	}
	if len(before) != 0 {
		t.Fatalf("conflicts before the block = %+v, want none at a touching endpoint", before)
	}
}

func TestOverlappingIntervalConflicts(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)

	conflicts, err := c.CheckConflict("cal1", 630, 690)
	if err != nil {
		t.Fatalf("CheckConflict failed: %v", err)
	}
	if len(conflicts) != 1 || conflicts[0].ID != "e1" {
		t.Fatalf("conflicts = %+v, want e1", conflicts)
	}
	if err := c.ReserveTentative("cal1", "e2", "overlap", 650, 700, nil); !errors.Is(err, impl.ErrOverlap) {
		t.Fatalf("overlapping reserve error = %v, want %v", err, impl.ErrOverlap)
	}
}

func TestTentativeCountsAsBusy(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	wm := c.Watermark("cal1")

	res := mustQuery(t, c, "viewer", "cal1", 0, 1440, wm)
	if len(res.Blocks) != 1 || res.Blocks[0].Status != impl.EventTentative {
		t.Fatalf("blocks = %+v, want one tentative block", res.Blocks)
	}
	conflicts, err := c.CheckConflict("cal1", 610, 620)
	if err != nil {
		t.Fatalf("CheckConflict failed: %v", err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %+v, want the tentative event to count as busy", conflicts)
	}
}

func TestReleasedBlockDisappears(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	if err := c.ReleaseEvent("cal1", "e1"); err != nil {
		t.Fatalf("ReleaseEvent failed: %v", err)
	}
	wm := c.Watermark("cal1")

	res := mustQuery(t, c, "viewer", "cal1", 0, 1440, wm)
	if len(res.Blocks) != 0 {
		t.Fatalf("blocks after release = %+v, want none", res.Blocks)
	}
	conflicts, err := c.CheckConflict("cal1", 610, 620)
	if err != nil {
		t.Fatalf("CheckConflict failed: %v", err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("conflicts after release = %+v, want none", conflicts)
	}
	if err := c.ReleaseEvent("cal1", "e1"); !errors.Is(err, impl.ErrNotBusy) {
		t.Fatalf("second ReleaseEvent error = %v, want %v", err, impl.ErrNotBusy)
	}
}

func TestConfirmEventKeepsBusyWithStatus(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	event, err := c.ConfirmEvent("cal1", "e1")
	if err != nil {
		t.Fatalf("ConfirmEvent failed: %v", err)
	}
	if event.Status != impl.EventConfirmed {
		t.Fatalf("confirmed event status = %q, want %q", event.Status, impl.EventConfirmed)
	}
	wm := c.Watermark("cal1")
	res := mustQuery(t, c, "viewer", "cal1", 0, 1440, wm)
	if len(res.Blocks) != 1 || res.Blocks[0].Status != impl.EventConfirmed {
		t.Fatalf("blocks = %+v, want one confirmed block", res.Blocks)
	}
	conflicts, err := c.CheckConflict("cal1", 610, 620)
	if err != nil {
		t.Fatalf("CheckConflict failed: %v", err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %+v, want the confirmed event to count as busy", conflicts)
	}
}

func TestConfirmRequiresTentative(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	if _, err := c.ConfirmEvent("cal1", "e1"); err != nil {
		t.Fatalf("first ConfirmEvent failed: %v", err)
	}
	if _, err := c.ConfirmEvent("cal1", "e1"); !errors.Is(err, impl.ErrNotTentative) {
		t.Fatalf("second ConfirmEvent error = %v, want %v", err, impl.ErrNotTentative)
	}
	if _, err := c.ConfirmEvent("cal1", "ghost"); !errors.Is(err, impl.ErrUnknownEvent) {
		t.Fatalf("ConfirmEvent(ghost) error = %v, want %v", err, impl.ErrUnknownEvent)
	}
}

func TestStaleWatermarkRejected(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	if _, err := c.QueryFreeBusy("viewer", "cal1", 0, 1440, 0); !errors.Is(err, impl.ErrWatermarkStale) {
		t.Fatalf("stale query error = %v, want %v", err, impl.ErrWatermarkStale)
	}
	advanced := c.AdvanceWatermark("cal1")
	if advanced != c.Watermark("cal1") {
		t.Fatalf("AdvanceWatermark returned %d but Watermark is %d", advanced, c.Watermark("cal1"))
	}
	if _, err := c.QueryFreeBusy("viewer", "cal1", 0, 1440, advanced-1); !errors.Is(err, impl.ErrWatermarkStale) {
		t.Fatalf("query at the previous watermark error = %v, want %v", err, impl.ErrWatermarkStale)
	}
	res := mustQuery(t, c, "viewer", "cal1", 0, 1440, advanced)
	if len(res.Blocks) != 1 {
		t.Fatalf("blocks at the current watermark = %+v, want one", res.Blocks)
	}
}

func TestQueryAtSameWatermarkIsDeterministic(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	mustReserve(t, c, "cal1", "e2", "review", 660, 720, nil)
	wm := c.Watermark("cal1")

	first := mustQuery(t, c, "viewer", "cal1", 0, 1440, wm)
	second := mustQuery(t, c, "viewer", "cal1", 0, 1440, wm)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("two queries at watermark %d differ: %+v vs %+v", wm, first, second)
	}
	if len(first.Blocks) != 2 {
		t.Fatalf("blocks = %+v, want two", first.Blocks)
	}
}

func TestQueryUsesHalfOpenRangeBoundaries(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	wm := c.Watermark("cal1")

	if res := mustQuery(t, c, "viewer", "cal1", 660, 720, wm); len(res.Blocks) != 0 {
		t.Fatalf("blocks for [660,720) = %+v, want none", res.Blocks)
	}
	if res := mustQuery(t, c, "viewer", "cal1", 600, 660, wm); len(res.Blocks) != 1 {
		t.Fatalf("blocks for [600,660) = %+v, want one", res.Blocks)
	}
	if res := mustQuery(t, c, "viewer", "cal1", 540, 600, wm); len(res.Blocks) != 0 {
		t.Fatalf("blocks for [540,600) = %+v, want none", res.Blocks)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	mustReserve(t, c, "cal1", "e1", "standup", 600, 660, nil)
	mustReserve(t, c, "cal1", "e2", "review", 700, 760, nil)
	wm := c.Watermark("cal1")
	before := mustQuery(t, c, "viewer", "cal1", 0, 1440, wm)

	data, err := c.SnapshotBusy("cal1")
	if err != nil {
		t.Fatalf("SnapshotBusy failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatalf("snapshot is empty")
	}
	if err := c.ReleaseEvent("cal1", "e2"); err != nil {
		t.Fatalf("ReleaseEvent failed: %v", err)
	}
	if res := mustQuery(t, c, "viewer", "cal1", 0, 1440, c.Watermark("cal1")); len(res.Blocks) != 1 {
		t.Fatalf("blocks after release = %+v, want one", res.Blocks)
	}

	if err := c.RestoreBusy("cal1", data); err != nil {
		t.Fatalf("RestoreBusy failed: %v", err)
	}
	if got := c.Watermark("cal1"); got != wm {
		t.Fatalf("watermark after restore = %d, want %d", got, wm)
	}
	after := mustQuery(t, c, "viewer", "cal1", 0, 1440, wm)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("restored query differs: %+v vs %+v", before, after)
	}
}

func TestConcurrentReserveKeepsWatermarkConsistent(t *testing.T) {
	c := impl.NewCalendarFreeBusyArbiter()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			eventID := fmt.Sprintf("e%d", n)
			start := int64(n) * 100
			if err := c.ReserveTentative("cal1", eventID, "block", start, start+50, nil); err != nil {
				t.Errorf("concurrent ReserveTentative(%q) failed: %v", eventID, err)
			}
		}(i)
	}
	wg.Wait()
	if wm := c.Watermark("cal1"); wm != 8 {
		t.Fatalf("watermark = %d, want one step per successful reserve (8)", wm)
	}
	res := mustQuery(t, c, "viewer", "cal1", 0, 800, 8)
	if len(res.Blocks) != 8 {
		t.Fatalf("blocks = %d, want 8", len(res.Blocks))
	}
}
