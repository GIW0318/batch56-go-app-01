package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch56-go-app-dispatch-09"
)

func mustRoute(t *testing.T, routeID string, startMinute, hopMinutes int) *impl.MultiStopRoute {
	t.Helper()
	r, err := impl.NewRoute(routeID, startMinute, hopMinutes)
	if err != nil {
		t.Fatalf("new route: %v", err)
	}
	return r
}

func mustAddStop(t *testing.T, r *impl.MultiStopRoute, stopID string, openMinute, closeMinute int) impl.StopWindow {
	t.Helper()
	stop, err := r.AddStop(stopID, openMinute, closeMinute)
	if err != nil {
		t.Fatalf("add stop %s: %v", stopID, err)
	}
	return stop
}

func TestNewRouteRejectsEmptyRouteID(t *testing.T) {
	if _, err := impl.NewRoute("", 0, 10); !errors.Is(err, impl.ErrInvalidRoute) {
		t.Fatalf("want ErrInvalidRoute, got %v", err)
	}
}

func TestAddStopAssignsSeqAndPlannedArrival(t *testing.T) {
	r := mustRoute(t, "R-1", 0, 15)
	for i, stopID := range []string{"s-1", "s-2", "s-3"} {
		stop := mustAddStop(t, r, stopID, 0, 200)
		if stop.Seq != i+1 || stop.StopID != stopID || stop.PlannedMinute != 15*(i+1) {
			t.Fatalf("stop %d = %+v", i+1, stop)
		}
		if stop.State != impl.StopPending || stop.ActualMinute != -1 {
			t.Fatalf("stop %d initial state = %+v", i+1, stop)
		}
	}
}

func TestAddStopRejectsInvalidWindow(t *testing.T) {
	r := mustRoute(t, "R-2", 0, 10)
	if _, err := r.AddStop("s-1", 50, 40); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("want ErrInvalidWindow, got %v", err)
	}
}

func TestAddStopRejectedAfterDeparture(t *testing.T) {
	r := mustRoute(t, "R-3", 0, 10)
	mustAddStop(t, r, "s-1", 0, 100)
	if err := r.LockDepartedSegment(1); err != nil {
		t.Fatalf("lock departed segment: %v", err)
	}
	if _, err := r.AddStop("s-2", 0, 100); !errors.Is(err, impl.ErrRouteDeparted) {
		t.Fatalf("want ErrRouteDeparted, got %v", err)
	}
}

func TestLockDepartedSegmentRejectsOutOfRange(t *testing.T) {
	r := mustRoute(t, "R-4", 0, 10)
	mustAddStop(t, r, "s-1", 0, 100)
	mustAddStop(t, r, "s-2", 0, 100)
	mustAddStop(t, r, "s-3", 0, 100)
	if err := r.LockDepartedSegment(99); !errors.Is(err, impl.ErrInvalidSegment) {
		t.Fatalf("want ErrInvalidSegment, got %v", err)
	}
}

func TestProposeReorderRejectsLockedStop(t *testing.T) {
	r := mustRoute(t, "R-5", 0, 10)
	for _, stopID := range []string{"s-1", "s-2", "s-3", "s-4"} {
		mustAddStop(t, r, stopID, 0, 300)
	}
	if err := r.LockDepartedSegment(2); err != nil {
		t.Fatalf("lock departed segment: %v", err)
	}
	if _, err := r.ProposeReorder([]int{2, 4, 3}); !errors.Is(err, impl.ErrSegmentLocked) {
		t.Fatalf("want ErrSegmentLocked, got %v", err)
	}
}

func TestProposeReorderRejectsNonPermutation(t *testing.T) {
	r := mustRoute(t, "R-6", 0, 10)
	for _, stopID := range []string{"s-1", "s-2", "s-3"} {
		mustAddStop(t, r, stopID, 0, 300)
	}
	if _, err := r.ProposeReorder([]int{2, 2}); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("want ErrInvalidOrder, got %v", err)
	}
}

func TestValidateRemainingAcceptsFeasibleOrder(t *testing.T) {
	r := mustRoute(t, "R-7", 0, 10)
	mustAddStop(t, r, "s-1", 0, 100)
	mustAddStop(t, r, "s-2", 0, 60)
	mustAddStop(t, r, "s-3", 0, 60)
	if err := r.LockDepartedSegment(1); err != nil {
		t.Fatalf("lock departed segment: %v", err)
	}
	if err := r.ValidateRemaining(impl.ReorderPlan{Order: []int{2, 3}}); err != nil {
		t.Fatalf("feasible order rejected: %v", err)
	}
}

func TestValidateRemainingRejectsWindowViolation(t *testing.T) {
	r := mustRoute(t, "R-8", 0, 10)
	mustAddStop(t, r, "s-1", 0, 100)
	mustAddStop(t, r, "s-2", 0, 25)
	mustAddStop(t, r, "s-3", 0, 60)
	if err := r.LockDepartedSegment(1); err != nil {
		t.Fatalf("lock departed segment: %v", err)
	}
	if err := r.ValidateRemaining(impl.ReorderPlan{Order: []int{3, 2}}); !errors.Is(err, impl.ErrWindowViolation) {
		t.Fatalf("want ErrWindowViolation, got %v", err)
	}
}

func TestApplyReorderRejectedLeavesRouteUnchanged(t *testing.T) {
	r := mustRoute(t, "R-9", 0, 10)
	mustAddStop(t, r, "s-1", 0, 100)
	mustAddStop(t, r, "s-2", 0, 25)
	mustAddStop(t, r, "s-3", 0, 60)
	if err := r.LockDepartedSegment(1); err != nil {
		t.Fatalf("lock departed segment: %v", err)
	}
	if _, err := r.ApplyReorder(impl.ReorderPlan{Order: []int{3, 2}}); !errors.Is(err, impl.ErrWindowViolation) {
		t.Fatalf("want ErrWindowViolation, got %v", err)
	}
	if got := r.Order(); !reflect.DeepEqual(got, []string{"s-1", "s-2", "s-3"}) {
		t.Fatalf("route order changed to %v", got)
	}
	stop, err := r.Stop(2)
	if err != nil {
		t.Fatalf("stop 2: %v", err)
	}
	if stop.StopID != "s-2" {
		t.Fatalf("stop 2 = %+v", stop)
	}
	if got := r.LockedPrefix(); got != 1 {
		t.Fatalf("locked prefix = %d", got)
	}
}

func TestApplyReorderAppliesFeasibleOrder(t *testing.T) {
	r := mustRoute(t, "R-10", 0, 10)
	mustAddStop(t, r, "s-1", 0, 100)
	mustAddStop(t, r, "s-2", 0, 60)
	mustAddStop(t, r, "s-3", 0, 60)
	if err := r.LockDepartedSegment(1); err != nil {
		t.Fatalf("lock departed segment: %v", err)
	}
	if _, err := r.ApplyReorder(impl.ReorderPlan{Order: []int{3, 2}}); err != nil {
		t.Fatalf("apply feasible reorder: %v", err)
	}
	if got := r.Order(); !reflect.DeepEqual(got, []string{"s-1", "s-3", "s-2"}) {
		t.Fatalf("route order = %v", got)
	}
	second, err := r.Stop(2)
	if err != nil {
		t.Fatalf("stop 2: %v", err)
	}
	if second.StopID != "s-3" || second.Seq != 2 || second.PlannedMinute != 20 {
		t.Fatalf("stop 2 = %+v", second)
	}
	third, err := r.Stop(3)
	if err != nil {
		t.Fatalf("stop 3: %v", err)
	}
	if third.StopID != "s-2" || third.Seq != 3 || third.PlannedMinute != 30 {
		t.Fatalf("stop 3 = %+v", third)
	}
}

func TestArriveStopRecordsActualMinute(t *testing.T) {
	r := mustRoute(t, "R-11", 0, 20)
	mustAddStop(t, r, "s-1", 0, 100)
	stop, err := r.ArriveStop(1, 45)
	if err != nil {
		t.Fatalf("arrive stop 1: %v", err)
	}
	if stop.ActualMinute != 45 || stop.State != impl.StopArrived {
		t.Fatalf("arrived stop = %+v", stop)
	}
	stored, err := r.Stop(1)
	if err != nil {
		t.Fatalf("stop 1: %v", err)
	}
	if stored.ActualMinute != 45 || stored.State != impl.StopArrived {
		t.Fatalf("stored stop = %+v", stored)
	}
}

func TestArriveStopRejectsOutOfOrder(t *testing.T) {
	r := mustRoute(t, "R-12", 0, 10)
	for _, stopID := range []string{"s-1", "s-2", "s-3"} {
		mustAddStop(t, r, stopID, 0, 200)
	}
	if _, err := r.ArriveStop(1, 10); err != nil {
		t.Fatalf("arrive stop 1: %v", err)
	}
	if _, err := r.ArriveStop(3, 30); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("want ErrOutOfOrder, got %v", err)
	}
}

func TestShiftWindowsShiftsFollowingStops(t *testing.T) {
	r := mustRoute(t, "R-13", 0, 20)
	mustAddStop(t, r, "s-1", 0, 100)
	mustAddStop(t, r, "s-2", 20, 120)
	mustAddStop(t, r, "s-3", 40, 140)
	if _, err := r.ArriveStop(1, 45); err != nil {
		t.Fatalf("arrive stop 1: %v", err)
	}
	shifted, err := r.ShiftWindows(1)
	if err != nil {
		t.Fatalf("shift windows: %v", err)
	}
	if len(shifted) == 0 {
		t.Fatalf("shift windows returned no shifted stops")
	}
	second, err := r.Stop(2)
	if err != nil {
		t.Fatalf("stop 2: %v", err)
	}
	if second.OpenMinute != 45 || second.CloseMinute != 145 || second.PlannedMinute != 65 {
		t.Fatalf("stop 2 after shift = %+v", second)
	}
	third, err := r.Stop(3)
	if err != nil {
		t.Fatalf("stop 3: %v", err)
	}
	if third.OpenMinute != 65 || third.CloseMinute != 165 || third.PlannedMinute != 85 {
		t.Fatalf("stop 3 after shift = %+v", third)
	}
}

func TestShiftWindowsRejectsUnarrivedStop(t *testing.T) {
	r := mustRoute(t, "R-14", 0, 10)
	for _, stopID := range []string{"s-1", "s-2", "s-3"} {
		mustAddStop(t, r, stopID, 0, 200)
	}
	if err := r.LockDepartedSegment(1); err != nil {
		t.Fatalf("lock departed segment: %v", err)
	}
	if _, err := r.ShiftWindows(1); !errors.Is(err, impl.ErrNotArrived) {
		t.Fatalf("want ErrNotArrived, got %v", err)
	}
}
