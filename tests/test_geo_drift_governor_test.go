package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-geo-08"
)

func setProfile(t *testing.T, g *impl.GeoDriftSignalGovernor, deviceType string, maxSpeed float64, threshold int) {
	t.Helper()
	if err := g.SetDeviceProfile(deviceType, maxSpeed, threshold); err != nil {
		t.Fatalf("SetDeviceProfile(%q) failed: %v", deviceType, err)
	}
}

func feed(t *testing.T, g *impl.GeoDriftSignalGovernor, deviceType string, p impl.GeoPoint) impl.PointVerdict {
	t.Helper()
	verdict, err := g.ValidatePoint(deviceType, p)
	if err != nil {
		t.Fatalf("ValidatePoint(%q) failed: %v", p.PointID, err)
	}
	return verdict
}

func point(id, device string, lat, lon float64, at int64, inside bool) impl.GeoPoint {
	return impl.GeoPoint{PointID: id, DeviceID: device, Lat: lat, Lon: lon, At: at, Inside: inside}
}

func TestSetDeviceProfileValidates(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	if err := g.SetDeviceProfile("", 30, 3); !errors.Is(err, impl.ErrInvalidProfile) {
		t.Fatalf("empty device type error = %v, want ErrInvalidProfile", err)
	}
	if err := g.SetDeviceProfile("car", 0, 3); !errors.Is(err, impl.ErrInvalidProfile) {
		t.Fatalf("zero speed error = %v, want ErrInvalidProfile", err)
	}
	if err := g.SetDeviceProfile("car", 30, 0); !errors.Is(err, impl.ErrInvalidProfile) {
		t.Fatalf("zero threshold error = %v, want ErrInvalidProfile", err)
	}
	if err := g.SetDeviceProfile("car", 30, 3); err != nil {
		t.Fatalf("valid profile rejected: %v", err)
	}
}

func TestValidatePointRejectsUnknownProfile(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	if _, err := g.ValidatePoint("car", point("p1", "d1", 0, 0, 1000, true)); !errors.Is(err, impl.ErrProfileNotFound) {
		t.Fatalf("unknown profile error = %v, want ErrProfileNotFound", err)
	}
	if _, err := g.DetectDrift("car", point("p1", "d1", 0, 0, 1000, true)); !errors.Is(err, impl.ErrProfileNotFound) {
		t.Fatalf("unknown profile in DetectDrift error = %v, want ErrProfileNotFound", err)
	}
}

func TestValidatePointRejectsInvalidPoint(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 3)
	if _, err := g.ValidatePoint("car", point("", "d1", 0, 0, 1000, true)); !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("empty point id error = %v, want ErrInvalidPoint", err)
	}
	if _, err := g.ValidatePoint("car", point("p1", "", 0, 0, 1000, true)); !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("empty device id error = %v, want ErrInvalidPoint", err)
	}
	if _, err := g.ValidatePoint("car", point("p1", "d1", 0, 0, 0, true)); !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("zero timestamp error = %v, want ErrInvalidPoint", err)
	}
}

func TestValidMoveInsideKeepsFenceAndEmitsNoEvent(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 500, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	verdict := feed(t, g, "car", point("p2", "d1", 0, 0.001, 2000, true))
	if !verdict.Valid || verdict.Drift {
		t.Fatalf("second point verdict = %+v, want valid move inside the fence", verdict)
	}
	state, err := g.FenceStateOf("d1")
	if err != nil {
		t.Fatalf("FenceStateOf failed: %v", err)
	}
	if state != impl.FenceInside {
		t.Fatalf("fence state = %q, want %q", state, impl.FenceInside)
	}
	if events := g.Events("d1"); len(events) != 0 {
		t.Fatalf("events = %+v, want none when the fence state does not change", events)
	}
}

func TestValidPointEmitsExitEvent(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 500, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	verdict := feed(t, g, "car", point("p2", "d1", 0, 0.001, 2000, false))
	if !verdict.Valid || verdict.Drift {
		t.Fatalf("second point verdict = %+v, want valid move", verdict)
	}
	events := g.Events("d1")
	if len(events) != 1 || events[0].Kind != impl.EventExit || events[0].At != 2000 || events[0].PointID != "p2" {
		t.Fatalf("events = %+v, want one exit event for p2 at 2000", events)
	}
	state, _ := g.FenceStateOf("d1")
	if state != impl.FenceOutside {
		t.Fatalf("fence state = %q, want %q", state, impl.FenceOutside)
	}
}

func TestDriftAboveMaxSpeedRejected(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	verdict := feed(t, g, "car", point("p2", "d1", 0, 0.01, 1100, false))
	if verdict.Valid || !verdict.Drift {
		t.Fatalf("verdict = %+v, want drift and not valid", verdict)
	}
	state, _ := g.FenceStateOf("d1")
	if state != impl.FenceInside {
		t.Fatalf("fence state = %q, want %q after drift", state, impl.FenceInside)
	}
	if events := g.Events("d1"); len(events) != 0 {
		t.Fatalf("events = %+v, want none for drift point", events)
	}
	last, _ := g.LastValidPoint("d1")
	if last.PointID != "p1" {
		t.Fatalf("last valid point = %q, want p1 to stay", last.PointID)
	}
}

func TestDriftIncrementsCountAndWindow(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	feed(t, g, "car", point("p2", "d1", 0, 0.01, 1100, false))
	feed(t, g, "car", point("p3", "d1", 0, 0.02, 1200, false))
	if got := g.CountDrift("d1"); got != 2 {
		t.Fatalf("drift count = %d, want 2", got)
	}
	windows := g.ListDriftWindows("d1")
	if len(windows) != 1 {
		t.Fatalf("windows = %+v, want one window", windows)
	}
	window := windows[0]
	if window.Points != 2 || window.StartAt != 1100 || window.EndAt != 1200 || !window.Open {
		t.Fatalf("window = %+v, want two points from 1100 to 1200 still open", window)
	}
}

func TestValidPointClosesDriftWindow(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	feed(t, g, "car", point("p2", "d1", 0, 0.01, 1100, false))
	feed(t, g, "car", point("p3", "d1", 0, 0.02, 1200, false))
	verdict := feed(t, g, "car", point("p4", "d1", 0, 0.0001, 2000, true))
	if !verdict.Valid {
		t.Fatalf("verdict = %+v, want valid point to end the drift run", verdict)
	}
	windows := g.ListDriftWindows("d1")
	if len(windows) != 1 {
		t.Fatalf("windows = %+v, want one window", windows)
	}
	if windows[0].Open || windows[0].Points != 2 || windows[0].EndAt != 1200 {
		t.Fatalf("window = %+v, want closed after two points ending at 1200", windows[0])
	}
}

func TestConsecutiveDriftDegradesSignal(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 2)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	feed(t, g, "car", point("p2", "d1", 0, 0.01, 1100, false))
	feed(t, g, "car", point("p3", "d1", 0, 0.02, 1200, false))
	state, err := g.GetSignalState("d1")
	if err != nil {
		t.Fatalf("GetSignalState failed: %v", err)
	}
	if state.State != impl.SignalDegraded || state.Cause != impl.CauseConsecutiveDrift {
		t.Fatalf("state = %+v, want degraded by consecutive drift", state)
	}
	if state.ConsecutiveDrift != 2 || state.TotalDrift != 2 {
		t.Fatalf("state counters = %+v, want 2 consecutive and 2 total", state)
	}
}

func TestDegradedSuppressesEventsAndFenceAdvance(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 1)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	feed(t, g, "car", point("p2", "d1", 0, 0.01, 1100, false))
	verdict := feed(t, g, "car", point("p3", "d1", 0, 0.05, 1200, false))
	if !verdict.Suspended || verdict.Valid {
		t.Fatalf("verdict = %+v, want suspended point while signal is degraded", verdict)
	}
	if events := g.Events("d1"); len(events) != 0 {
		t.Fatalf("events = %+v, want none while degraded", events)
	}
	state, _ := g.FenceStateOf("d1")
	if state != impl.FenceInside {
		t.Fatalf("fence state = %q, want unchanged %q", state, impl.FenceInside)
	}
}

func TestResumeAfterDriftDoesNotBackfill(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 2)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	feed(t, g, "car", point("p2", "d1", 0, 0.01, 1100, false))
	feed(t, g, "car", point("p3", "d1", 0, 0.02, 1200, false))
	verdict := feed(t, g, "car", point("p4", "d1", 0, 0.0001, 2000, true))
	if !verdict.Valid || verdict.Suspended {
		t.Fatalf("resume verdict = %+v, want valid point", verdict)
	}
	state, _ := g.GetSignalState("d1")
	if state.State != impl.SignalNormal || state.ConsecutiveDrift != 0 {
		t.Fatalf("state = %+v, want normal with cleared consecutive drift", state)
	}
	if events := g.Events("d1"); len(events) != 0 {
		t.Fatalf("events = %+v, want no backfilled events after resume", events)
	}
	last, _ := g.LastValidPoint("d1")
	if last.PointID != "p4" {
		t.Fatalf("last valid point = %q, want p4 after resume", last.PointID)
	}
}

func TestDetectDriftIsReadOnly(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	drift, err := g.DetectDrift("car", point("p2", "d1", 0, 0.01, 1100, false))
	if err != nil {
		t.Fatalf("DetectDrift failed: %v", err)
	}
	if !drift {
		t.Fatal("DetectDrift = false, want true for unreachable jump")
	}
	if got := g.CountDrift("d1"); got != 0 {
		t.Fatalf("drift count = %d, want 0 after read-only detection", got)
	}
	state, _ := g.GetSignalState("d1")
	if state.State != impl.SignalNormal {
		t.Fatalf("state = %+v, want normal after read-only detection", state)
	}
}

func TestSuspendAndResumeExplicit(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 500, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	state, err := g.SuspendEvaluation("d1", 1500)
	if err != nil {
		t.Fatalf("SuspendEvaluation failed: %v", err)
	}
	if state.State != impl.SignalDegraded || state.Cause != impl.CauseManual {
		t.Fatalf("state = %+v, want manual suspension", state)
	}
	verdict := feed(t, g, "car", point("p2", "d1", 0, 0.001, 2000, false))
	if !verdict.Suspended || verdict.Valid {
		t.Fatalf("verdict = %+v, want suppressed during manual suspension", verdict)
	}
	if events := g.Events("d1"); len(events) != 0 {
		t.Fatalf("events = %+v, want none during manual suspension", events)
	}
	if _, err := g.ResumeEvaluation("d1", 2500); err != nil {
		t.Fatalf("ResumeEvaluation failed: %v", err)
	}
	verdict = feed(t, g, "car", point("p3", "d1", 0, 0.002, 3000, true))
	if !verdict.Valid {
		t.Fatalf("verdict = %+v, want valid point after resume", verdict)
	}
	if events := g.Events("d1"); len(events) != 0 {
		t.Fatalf("events = %+v, want none while the fence state stays inside after resume", events)
	}
	if _, err := g.ResumeEvaluation("d1", 3500); !errors.Is(err, impl.ErrSignalState) {
		t.Fatalf("resume of normal signal error = %v, want ErrSignalState", err)
	}
}

func TestExplainDriftSnapshotAndDistance(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 3)
	feed(t, g, "car", point("p1", "d1", 0, 0, 1000, true))
	feed(t, g, "car", point("p2", "d1", 0, 0.01, 1100, false))
	explanation, err := g.ExplainDrift("d1", "p2")
	if err != nil {
		t.Fatalf("ExplainDrift failed: %v", err)
	}
	if !explanation.Drift || explanation.MaxSpeed != 30 || explanation.LastValidPointID != "p1" {
		t.Fatalf("explanation = %+v, want drift against p1 with max speed 30", explanation)
	}
	if explanation.Reason != impl.ReasonSpeedExceeded {
		t.Fatalf("reason = %q, want %q", explanation.Reason, impl.ReasonSpeedExceeded)
	}
	setProfile(t, g, "car", 10, 5)
	again, err := g.ExplainDrift("d1", "p2")
	if err != nil {
		t.Fatalf("ExplainDrift after profile change failed: %v", err)
	}
	if again.MaxSpeed != 30 {
		t.Fatalf("recorded max speed = %v, want snapshot 30", again.MaxSpeed)
	}
	if _, err := g.ExplainDrift("d1", "p9"); !errors.Is(err, impl.ErrPointNotFound) {
		t.Fatalf("unknown point error = %v, want ErrPointNotFound", err)
	}
	origin := impl.GeoPoint{Lat: 0, Lon: 0}
	if d := impl.DistanceMeters(origin, origin); d != 0 {
		t.Fatalf("distance to itself = %v, want 0", d)
	}
	if d := impl.DistanceMeters(origin, impl.GeoPoint{Lat: 0, Lon: 1}); d <= 100000 {
		t.Fatalf("distance of one degree = %v, want more than 100 km", d)
	}
}

func TestDriftJudgedPerDeviceTypeProfile(t *testing.T) {
	g := impl.NewGeoDriftSignalGovernor()
	setProfile(t, g, "car", 30, 3)
	setProfile(t, g, "truck", 3000, 3)
	feed(t, g, "car", point("c1", "car-1", 0, 0, 1000, true))
	carVerdict := feed(t, g, "car", point("c2", "car-1", 0, 0.001, 2000, false))
	if !carVerdict.Drift {
		t.Fatalf("car verdict = %+v, want drift for 111 m/s under 30 m/s limit", carVerdict)
	}
	feed(t, g, "truck", point("t1", "truck-1", 0, 0, 1000, true))
	truckVerdict := feed(t, g, "truck", point("t2", "truck-1", 0, 0.001, 2000, false))
	if !truckVerdict.Valid || truckVerdict.Drift {
		t.Fatalf("truck verdict = %+v, want accepted under 3000 m/s limit", truckVerdict)
	}
}
