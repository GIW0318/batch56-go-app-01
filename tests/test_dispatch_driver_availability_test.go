package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-dispatch-07"
)

func mustShift(t *testing.T, d *impl.DriverAvailability, driverID string, start, end int64) {
	t.Helper()
	if err := d.SetShift(driverID, start, end); err != nil {
		t.Fatalf("SetShift(%q,%d,%d) failed: %v", driverID, start, end, err)
	}
}

func mustHeartbeat(t *testing.T, d *impl.DriverAvailability, driverID string, at int64) {
	t.Helper()
	if err := d.Heartbeat(driverID, at); err != nil {
		t.Fatalf("Heartbeat(%q,%d) failed: %v", driverID, at, err)
	}
}

func mustEnterPool(t *testing.T, d *impl.DriverAvailability, driverID string, now int64) {
	t.Helper()
	if err := d.EnterPool(driverID, now); err != nil {
		t.Fatalf("EnterPool(%q,%d) failed: %v", driverID, now, err)
	}
}

func mustAssign(t *testing.T, d *impl.DriverAvailability, driverID, orderID string, now int64) {
	t.Helper()
	if err := d.AssignOrder(driverID, orderID, now); err != nil {
		t.Fatalf("AssignOrder(%q,%q,%d) failed: %v", driverID, orderID, now, err)
	}
}

func mustAccept(t *testing.T, d *impl.DriverAvailability, driverID string) {
	t.Helper()
	if err := d.AcceptOrder(driverID); err != nil {
		t.Fatalf("AcceptOrder(%q) failed: %v", driverID, err)
	}
}

func TestSetShiftValidatesWindow(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 200)
	shift, err := d.Shift("d1")
	if err != nil {
		t.Fatalf("Shift failed: %v", err)
	}
	if shift.Start != 100 || shift.End != 200 {
		t.Fatalf("shift = %+v want 100..200", shift)
	}
	if err := d.SetShift("d1", 200, 200); !errors.Is(err, impl.ErrInvalidShift) {
		t.Fatalf("empty window error = %v want ErrInvalidShift", err)
	}
	if err := d.SetShift("d1", 250, 200); !errors.Is(err, impl.ErrInvalidShift) {
		t.Fatalf("reversed window error = %v want ErrInvalidShift", err)
	}
	if err := d.SetShift("", 100, 200); !errors.Is(err, impl.ErrInvalidDriver) {
		t.Fatalf("empty driver error = %v want ErrInvalidDriver", err)
	}
	if _, err := d.Shift("missing"); !errors.Is(err, impl.ErrDriverNotFound) {
		t.Fatalf("missing shift error = %v want ErrDriverNotFound", err)
	}
}

func TestComposeStateUnknownDriver(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	if _, err := d.ComposeState("missing", 100); !errors.Is(err, impl.ErrDriverNotFound) {
		t.Fatalf("compose unknown error = %v want ErrDriverNotFound", err)
	}
	if _, ok := d.Driver("missing"); ok {
		t.Fatalf("Driver(missing) reported present")
	}
}

func TestHeartbeatRecordsTimestampAndAge(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 400)
	if _, err := d.HeartbeatAge("d1", 100); !errors.Is(err, impl.ErrNoHeartbeat) {
		t.Fatalf("age without heartbeat error = %v want ErrNoHeartbeat", err)
	}
	mustHeartbeat(t, d, "d1", 100)
	age, err := d.HeartbeatAge("d1", 130)
	if err != nil {
		t.Fatalf("HeartbeatAge failed: %v", err)
	}
	if age != 30 {
		t.Fatalf("age = %d want 30", age)
	}
	mustHeartbeat(t, d, "d1", 140)
	age, err = d.HeartbeatAge("d1", 140)
	if err != nil || age != 0 {
		t.Fatalf("fresh age = %d err=%v want 0", age, err)
	}
	if err := d.Heartbeat("missing", 100); !errors.Is(err, impl.ErrDriverNotFound) {
		t.Fatalf("heartbeat unknown error = %v want ErrDriverNotFound", err)
	}
	if err := d.Heartbeat("d1", 0); !errors.Is(err, impl.ErrInvalidTime) {
		t.Fatalf("heartbeat at zero error = %v want ErrInvalidTime", err)
	}
}

func TestComposeStateOffShiftDespiteFreshHeartbeat(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 200)
	mustHeartbeat(t, d, "d1", 150)
	state, err := d.ComposeState("d1", 250)
	if err != nil {
		t.Fatalf("ComposeState failed: %v", err)
	}
	if state != impl.StateOffShift {
		t.Fatalf("state after shift end = %q want off_shift", state)
	}
	state, err = d.ComposeState("d1", 50)
	if err != nil {
		t.Fatalf("ComposeState before shift failed: %v", err)
	}
	if state != impl.StateOffShift {
		t.Fatalf("state before shift = %q want off_shift", state)
	}
}

func TestEnterPoolRejectedOutsideShift(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 200)
	mustHeartbeat(t, d, "d1", 150)
	if err := d.EnterPool("d1", 250); !errors.Is(err, impl.ErrOutsideShift) {
		t.Fatalf("enter pool after shift error = %v want ErrOutsideShift", err)
	}
	if err := d.EnterPool("d1", 90); !errors.Is(err, impl.ErrOutsideShift) {
		t.Fatalf("enter pool before shift error = %v want ErrOutsideShift", err)
	}
	if pool := d.PoolDrivers(150); len(pool) != 0 {
		t.Fatalf("pool = %v want empty", pool)
	}
}

func TestEnterPoolRejectedWithStaleHeartbeat(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 300)
	mustHeartbeat(t, d, "d1", 100)
	if err := d.EnterPool("d1", 200); !errors.Is(err, impl.ErrHeartbeatStale) {
		t.Fatalf("enter pool stale error = %v want ErrHeartbeatStale", err)
	}
	state, err := d.ComposeState("d1", 200)
	if err != nil {
		t.Fatalf("ComposeState failed: %v", err)
	}
	if state != impl.StateHeartbeatLost {
		t.Fatalf("state = %q want heartbeat_lost", state)
	}
	if pool := d.PoolDrivers(200); len(pool) != 0 {
		t.Fatalf("pool = %v want empty", pool)
	}
}

func TestEnterPoolWithFreshHeartbeat(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 300)
	mustHeartbeat(t, d, "d1", 150)
	mustEnterPool(t, d, "d1", 160)
	state, err := d.ComposeState("d1", 160)
	if err != nil {
		t.Fatalf("ComposeState failed: %v", err)
	}
	if state != impl.StateInPool {
		t.Fatalf("state = %q want in_pool", state)
	}
	pool := d.PoolDrivers(160)
	if len(pool) != 1 || pool[0] != "d1" {
		t.Fatalf("pool = %v want [d1]", pool)
	}
	if err := d.LeavePool("d1"); err != nil {
		t.Fatalf("LeavePool failed: %v", err)
	}
	state, err = d.ComposeState("d1", 160)
	if err != nil {
		t.Fatalf("ComposeState after leave failed: %v", err)
	}
	if state != impl.StateAwaitingHeartbeat {
		t.Fatalf("state after leave = %q want awaiting_heartbeat", state)
	}
}

func TestHeartbeatLossRemovesFromPool(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 400)
	mustHeartbeat(t, d, "d1", 100)
	mustEnterPool(t, d, "d1", 110)
	state, err := d.ComposeState("d1", 130)
	if err != nil {
		t.Fatalf("ComposeState at boundary failed: %v", err)
	}
	if state != impl.StateInPool {
		t.Fatalf("state at timeout boundary = %q want in_pool", state)
	}
	state, err = d.ComposeState("d1", 131)
	if err != nil {
		t.Fatalf("ComposeState after timeout failed: %v", err)
	}
	if state != impl.StateHeartbeatLost {
		t.Fatalf("state after timeout = %q want heartbeat_lost", state)
	}
	if pool := d.PoolDrivers(131); len(pool) != 0 {
		t.Fatalf("pool after timeout = %v want empty", pool)
	}
	state, err = d.ComposeState("d1", 120)
	if err != nil || state != impl.StateInPool {
		t.Fatalf("state at earlier time = %q err=%v want in_pool", state, err)
	}
}

func TestAssignOrderOnlyFromPool(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 400)
	mustHeartbeat(t, d, "d1", 150)
	mustEnterPool(t, d, "d1", 160)
	if err := d.AssignOrder("d1", "order-1", 170); err != nil {
		t.Fatalf("AssignOrder failed: %v", err)
	}
	state, err := d.ComposeState("d1", 170)
	if err != nil {
		t.Fatalf("ComposeState failed: %v", err)
	}
	if state != impl.StateAssigned {
		t.Fatalf("state = %q want assigned", state)
	}
	if pool := d.PoolDrivers(170); len(pool) != 0 {
		t.Fatalf("pool = %v want empty after assignment", pool)
	}
	if err := d.AssignOrder("d1", "order-2", 170); !errors.Is(err, impl.ErrOrderActive) {
		t.Fatalf("second assign error = %v want ErrOrderActive", err)
	}
}

func TestAssignOrderRequiresPoolAndOrderID(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 400)
	mustHeartbeat(t, d, "d1", 150)
	if err := d.AssignOrder("d1", "order-1", 160); !errors.Is(err, impl.ErrNotInPool) {
		t.Fatalf("assign outside pool error = %v want ErrNotInPool", err)
	}
	mustEnterPool(t, d, "d1", 160)
	if err := d.AssignOrder("d1", "", 160); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("empty order error = %v want ErrInvalidOrder", err)
	}
	if err := d.AssignOrder("missing", "order-1", 160); !errors.Is(err, impl.ErrDriverNotFound) {
		t.Fatalf("assign unknown driver error = %v want ErrDriverNotFound", err)
	}
}

func TestAcceptOrderMovesToOnTrip(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 400)
	mustHeartbeat(t, d, "d1", 150)
	mustEnterPool(t, d, "d1", 160)
	mustAssign(t, d, "d1", "order-1", 170)
	mustAccept(t, d, "d1")
	state, err := d.ComposeState("d1", 170)
	if err != nil {
		t.Fatalf("ComposeState failed: %v", err)
	}
	if state != impl.StateOnTrip {
		t.Fatalf("state = %q want on_trip", state)
	}
	if err := d.AcceptOrder("d1"); !errors.Is(err, impl.ErrOrderActive) {
		t.Fatalf("second accept error = %v want ErrOrderActive", err)
	}
	mustShift(t, d, "d2", 100, 400)
	if err := d.AcceptOrder("d2"); !errors.Is(err, impl.ErrNoOrder) {
		t.Fatalf("accept without order error = %v want ErrNoOrder", err)
	}
}

func TestCompleteOrderWaitsForNextHeartbeat(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 500)
	mustHeartbeat(t, d, "d1", 190)
	mustEnterPool(t, d, "d1", 195)
	mustAssign(t, d, "d1", "order-1", 200)
	mustAccept(t, d, "d1")
	if err := d.CompleteOrder("d1", 210); err != nil {
		t.Fatalf("CompleteOrder failed: %v", err)
	}
	state, err := d.ComposeState("d1", 210)
	if err != nil {
		t.Fatalf("ComposeState after complete failed: %v", err)
	}
	if state != impl.StateAwaitingHeartbeat {
		t.Fatalf("state after complete = %q want awaiting_heartbeat", state)
	}
	if pool := d.PoolDrivers(210); len(pool) != 0 {
		t.Fatalf("pool after complete = %v want empty", pool)
	}
	mustHeartbeat(t, d, "d1", 215)
	state, err = d.ComposeState("d1", 215)
	if err != nil {
		t.Fatalf("ComposeState after heartbeat failed: %v", err)
	}
	if state != impl.StateInPool {
		t.Fatalf("state after next heartbeat = %q want in_pool", state)
	}
	pool := d.PoolDrivers(215)
	if len(pool) != 1 || pool[0] != "d1" {
		t.Fatalf("pool = %v want [d1]", pool)
	}
}

func TestHeartbeatTimeoutKeepsActiveOrder(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "d1", 100, 500)
	mustHeartbeat(t, d, "d1", 100)
	mustEnterPool(t, d, "d1", 110)
	mustAssign(t, d, "d1", "order-9", 110)
	mustAccept(t, d, "d1")
	state, err := d.ComposeState("d1", 200)
	if err != nil {
		t.Fatalf("ComposeState failed: %v", err)
	}
	if state != impl.StateOnTrip {
		t.Fatalf("state with stale heartbeat = %q want on_trip", state)
	}
	stored, ok := d.Driver("d1")
	if !ok || stored.CurrentOrder != "order-9" {
		t.Fatalf("driver = %+v ok=%v want order-9 retained", stored, ok)
	}
	if pool := d.PoolDrivers(200); len(pool) != 0 {
		t.Fatalf("pool = %v want empty", pool)
	}
}

func TestApplyEventAppliesInOrder(t *testing.T) {
	d := impl.NewAvailabilityBoard(50)
	mustShift(t, d, "dave", 1, 2)
	if err := d.ApplyEvent(impl.Event{DriverID: "dave", Seq: 1, Kind: impl.EventShift, At: 10, Shift: impl.ShiftWindow{Start: 100, End: 300}}); err != nil {
		t.Fatalf("shift event failed: %v", err)
	}
	if err := d.ApplyEvent(impl.Event{DriverID: "dave", Seq: 2, Kind: impl.EventHeartbeat, At: 150}); err != nil {
		t.Fatalf("heartbeat event failed: %v", err)
	}
	if err := d.ApplyEvent(impl.Event{DriverID: "dave", Seq: 3, Kind: impl.EventEnterPool, At: 160}); err != nil {
		t.Fatalf("enter pool event failed: %v", err)
	}
	state, err := d.ComposeState("dave", 160)
	if err != nil {
		t.Fatalf("ComposeState failed: %v", err)
	}
	if state != impl.StateInPool {
		t.Fatalf("state = %q want in_pool", state)
	}
	if err := d.ApplyEvent(impl.Event{DriverID: "dave", Seq: 4, Kind: impl.EventShift, At: 170, Shift: impl.ShiftWindow{Start: 200, End: 400}}); err != nil {
		t.Fatalf("second shift event failed: %v", err)
	}
	shift, err := d.Shift("dave")
	if err != nil || shift.Start != 200 || shift.End != 400 {
		t.Fatalf("shift = %+v err=%v want 200..400", shift, err)
	}
	if err := d.ApplyEvent(impl.Event{DriverID: "dave", Seq: 5, Kind: "teleport", At: 180}); !errors.Is(err, impl.ErrInvalidEventKind) {
		t.Fatalf("unknown kind error = %v want ErrInvalidEventKind", err)
	}
	if err := d.ApplyEvent(impl.Event{DriverID: "dave", Seq: 0, Kind: impl.EventHeartbeat, At: 180}); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("zero seq error = %v want ErrInvalidEvent", err)
	}
}

func TestPoolDriversSortedAndDriverCopy(t *testing.T) {
	d := impl.NewAvailabilityBoard(30)
	mustShift(t, d, "zoe", 100, 400)
	mustShift(t, d, "anna", 100, 400)
	mustHeartbeat(t, d, "zoe", 150)
	mustHeartbeat(t, d, "anna", 150)
	mustEnterPool(t, d, "zoe", 160)
	mustEnterPool(t, d, "anna", 160)
	pool := d.PoolDrivers(160)
	if len(pool) != 2 || pool[0] != "anna" || pool[1] != "zoe" {
		t.Fatalf("pool = %v want [anna zoe]", pool)
	}
	stored, ok := d.Driver("zoe")
	if !ok {
		t.Fatalf("Driver(zoe) missing")
	}
	if stored.DriverID != "zoe" || stored.LastHeartbeat != 150 || !stored.Pool {
		t.Fatalf("driver = %+v", stored)
	}
	stored.Shift.Start = 999
	again, _ := d.Driver("zoe")
	if again.Shift.Start != 100 {
		t.Fatalf("stored shift mutated through returned copy: %+v", again.Shift)
	}
}
