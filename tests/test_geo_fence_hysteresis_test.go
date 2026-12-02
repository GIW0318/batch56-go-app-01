package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-geo-01"
)

func newMachine(t *testing.T) *impl.GeoFenceHysteresisMachine {
	t.Helper()
	m := impl.NewGeoFenceHysteresisMachine()
	if m == nil {
		t.Fatal("NewGeoFenceHysteresisMachine returned nil")
	}
	return m
}

func mustRegisterFence(t *testing.T, m *impl.GeoFenceHysteresisMachine, fenceID string, enter, leave float64, minPoints int) impl.Fence {
	t.Helper()
	fence, err := m.RegisterFence(fenceID, enter, leave, minPoints)
	if err != nil {
		t.Fatalf("RegisterFence(%q, %v, %v, %d) failed: %v", fenceID, enter, leave, minPoints, err)
	}
	return fence
}

func mustIngest(t *testing.T, m *impl.GeoFenceHysteresisMachine, deviceID, fenceID string, margin float64, at int64) impl.Presence {
	t.Helper()
	presence, err := m.IngestPoint(deviceID, fenceID, margin, at)
	if err != nil {
		t.Fatalf("IngestPoint(%q, %q, %v, %d) failed: %v", deviceID, fenceID, margin, at, err)
	}
	return presence
}

func mustPresence(t *testing.T, m *impl.GeoFenceHysteresisMachine, deviceID, fenceID string) impl.Presence {
	t.Helper()
	presence, err := m.GetPresence(deviceID, fenceID)
	if err != nil {
		t.Fatalf("GetPresence(%q, %q) failed: %v", deviceID, fenceID, err)
	}
	return presence
}

func TestRegisterFenceValidatesParameters(t *testing.T) {
	m := newMachine(t)
	if _, err := m.RegisterFence("f", 0, 10, 3); !errors.Is(err, impl.ErrInvalidHysteresis) {
		t.Fatalf("zero enter margin error = %v, want ErrInvalidHysteresis", err)
	}
	if _, err := m.RegisterFence("f", 10, 0, 3); !errors.Is(err, impl.ErrInvalidHysteresis) {
		t.Fatalf("zero leave margin error = %v, want ErrInvalidHysteresis", err)
	}
	if _, err := m.RegisterFence("f", 10, 10, 0); !errors.Is(err, impl.ErrInvalidHysteresis) {
		t.Fatalf("zero point count error = %v, want ErrInvalidHysteresis", err)
	}
	fence := mustRegisterFence(t, m, "f", 10, 12, 3)
	if fence.FenceID != "f" || fence.EnterMargin != 10 || fence.LeaveMargin != 12 || fence.MinPoints != 3 {
		t.Fatalf("registered fence = %+v, want the given parameters", fence)
	}
	if _, err := m.RegisterFence("f", 10, 10, 3); !errors.Is(err, impl.ErrFenceExists) {
		t.Fatalf("duplicate fence error = %v, want ErrFenceExists", err)
	}
}

func TestSetHysteresisRequiresKnownFence(t *testing.T) {
	m := newMachine(t)
	if err := m.SetHysteresis("ghost", 10, 10, 2); !errors.Is(err, impl.ErrFenceNotFound) {
		t.Fatalf("unknown fence error = %v, want ErrFenceNotFound", err)
	}
	mustRegisterFence(t, m, "f", 10, 10, 2)
	if err := m.SetHysteresis("f", -1, 10, 2); !errors.Is(err, impl.ErrInvalidHysteresis) {
		t.Fatalf("negative enter margin error = %v, want ErrInvalidHysteresis", err)
	}
	if err := m.SetHysteresis("f", 10, 10, -2); !errors.Is(err, impl.ErrInvalidHysteresis) {
		t.Fatalf("negative point count error = %v, want ErrInvalidHysteresis", err)
	}
	if err := m.SetHysteresis("f", 6, 7, 3); err != nil {
		t.Fatalf("valid SetHysteresis failed: %v", err)
	}
}

func TestEnterNeedsConsecutivePoints(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 3)
	first := mustIngest(t, m, "d1", "f", 20, 10)
	if first.State != impl.PresenceOutside || first.InsideCandidate != 1 {
		t.Fatalf("presence after one point = %+v, want outside with one candidate", first)
	}
	if mustIngest(t, m, "d1", "f", 21, 20).State != impl.PresenceOutside {
		t.Fatal("presence flipped to inside after only two of three points")
	}
	evaluated, err := m.EvaluateFence("d1", "f")
	if err != nil {
		t.Fatalf("EvaluateFence failed: %v", err)
	}
	if evaluated.State != impl.PresenceOutside {
		t.Fatalf("evaluated presence = %+v, want still outside", evaluated)
	}
	if events := m.ListTransitions("d1"); len(events) != 0 {
		t.Fatalf("transitions before the flip = %+v, want none", events)
	}
	third := mustIngest(t, m, "d1", "f", 22, 30)
	if third.State != impl.PresenceInside {
		t.Fatalf("presence after the third point = %+v, want inside", third)
	}
	if events := m.ListTransitions("d1"); len(events) != 1 {
		t.Fatalf("transitions after the flip = %d, want exactly one", len(events))
	}
}

func TestEnterMarginBelowThresholdDoesNotFlip(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 2)
	first := mustIngest(t, m, "d1", "f", 5, 10)
	second := mustIngest(t, m, "d1", "f", 6, 20)
	if first.LastMargin != 5 || second.LastMargin != 6 {
		t.Fatalf("last margins = %v then %v, want the ingested values", first.LastMargin, second.LastMargin)
	}
	if events := m.ListTransitions("d1"); len(events) != 0 {
		t.Fatalf("transitions = %+v, want none when the enter margin is not reached", events)
	}
}

func TestLeaveNeedsConsecutiveOutsidePoints(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 2)
	mustIngest(t, m, "d1", "f", 20, 10)
	inside := mustIngest(t, m, "d1", "f", 21, 20)
	if inside.State != impl.PresenceInside {
		t.Fatalf("presence after entering = %+v, want inside", inside)
	}
	afterOne := mustIngest(t, m, "d1", "f", -15, 30)
	if afterOne.State != impl.PresenceInside {
		t.Fatalf("presence after one outside point = %+v, want still inside", afterOne)
	}
	afterTwo := mustIngest(t, m, "d1", "f", -16, 40)
	if afterTwo.State != impl.PresenceOutside {
		t.Fatalf("presence after two outside points = %+v, want outside", afterTwo)
	}
	events := m.ListTransitions("d1")
	if len(events) != 2 {
		t.Fatalf("transitions = %d, want an enter and a leave event", len(events))
	}
	if events[1].From != impl.PresenceInside || events[1].To != impl.PresenceOutside {
		t.Fatalf("leave event = %+v, want inside to outside", events[1])
	}
}

func TestTransitionCarriesEvidenceWindow(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 3)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 21, 20)
	mustIngest(t, m, "d1", "f", 22, 30)
	events := m.ListTransitions("d1")
	if len(events) != 1 {
		t.Fatalf("transitions = %d, want one", len(events))
	}
	event := events[0]
	if event.From != impl.PresenceOutside || event.To != impl.PresenceInside || event.At != 30 {
		t.Fatalf("transition = %+v, want outside to inside at 30", event)
	}
	window := event.Evidence
	if window.Points != 3 || window.InsidePoints != 3 || window.NeutralPoints != 0 {
		t.Fatalf("evidence window = %+v, want three inside points and no neutral point", window)
	}
	if window.FirstAt != 10 || window.LastAt != 30 {
		t.Fatalf("evidence range = %d..%d, want 10..30", window.FirstAt, window.LastAt)
	}
	if len(window.Margins) != 3 || window.Margins[0] != 20 || window.Margins[2] != 22 {
		t.Fatalf("evidence margins = %v, want the three ingested values", window.Margins)
	}
}

func TestListTransitionsScopedByDevice(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 2)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 21, 20)
	mustIngest(t, m, "d2", "f", 20, 30)
	mustIngest(t, m, "d2", "f", 21, 40)
	first := m.ListTransitions("d1")
	second := m.ListTransitions("d2")
	if len(first) != 1 || first[0].DeviceID != "d1" {
		t.Fatalf("device d1 transitions = %+v, want only its own event", first)
	}
	if len(second) != 1 || second[0].DeviceID != "d2" {
		t.Fatalf("device d2 transitions = %+v, want only its own event", second)
	}
	if second[0].Seq <= first[0].Seq {
		t.Fatalf("transition sequence = %d then %d, want increasing order", first[0].Seq, second[0].Seq)
	}
}

func TestDuplicatePointDoesNotRepeatEvent(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 3)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 21, 20)
	mustIngest(t, m, "d1", "f", 22, 30)
	again := mustIngest(t, m, "d1", "f", 22, 30)
	if again.State != impl.PresenceInside {
		t.Fatalf("presence after the repeated point = %+v, want inside", again)
	}
	if events := m.ListTransitions("d1"); len(events) != 1 {
		t.Fatalf("transitions = %d, want the repeated point not to emit a second event", len(events))
	}
	if again.Transitions != 1 {
		t.Fatalf("presence transition counter = %d, want 1", again.Transitions)
	}
}

func TestOlderPointIsRejected(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 3)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 21, 20)
	if _, err := m.IngestPoint("d1", "f", 22, 15); !errors.Is(err, impl.ErrPointOutOfOrder) {
		t.Fatalf("older point error = %v, want ErrPointOutOfOrder", err)
	}
	if events := m.ListTransitions("d1"); len(events) != 0 {
		t.Fatalf("transitions = %+v, want none after a rejected point", events)
	}
	if presence := mustPresence(t, m, "d1", "f"); presence.LastMargin != 21 {
		t.Fatalf("last margin = %v, want the last accepted 21", presence.LastMargin)
	}
}

func TestResetPresenceKeepsHistory(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 2)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 21, 20)
	if err := m.ResetPresence("d1", "f"); err != nil {
		t.Fatalf("ResetPresence failed: %v", err)
	}
	presence := mustPresence(t, m, "d1", "f")
	if presence.State != impl.PresenceUnknown || presence.EvidencePoints != 0 {
		t.Fatalf("presence after reset = %+v, want unknown with an empty window", presence)
	}
	if evidence := m.GetEvidence("d1", "f"); len(evidence) != 0 {
		t.Fatalf("evidence after reset = %+v, want empty", evidence)
	}
	if events := m.ListTransitions("d1"); len(events) != 1 {
		t.Fatalf("transitions after reset = %d, want the history kept", len(events))
	}
}

func TestExplainWindowCountsPoints(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 3)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 25, 20)
	window, err := m.ExplainWindow("d1", "f")
	if err != nil {
		t.Fatalf("ExplainWindow failed: %v", err)
	}
	if window.Points != 2 || window.InsidePoints != 2 || window.OutsidePoints != 0 {
		t.Fatalf("window = %+v, want two inside points", window)
	}
	if window.FirstAt != 10 || window.LastAt != 20 {
		t.Fatalf("window range = %d..%d, want 10..20", window.FirstAt, window.LastAt)
	}
}

func TestGetEvidenceReturnsPointsInOrder(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 3)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 25, 20)
	evidence := m.GetEvidence("d1", "f")
	if len(evidence) != 2 {
		t.Fatalf("evidence length = %d, want 2", len(evidence))
	}
	if evidence[0].At != 10 || evidence[0].Margin != 20 || evidence[1].At != 20 || evidence[1].Margin != 25 {
		t.Fatalf("evidence = %+v, want the two points in arrival order", evidence)
	}
	if evidence[0].DeviceID != "d1" || evidence[1].FenceID != "f" {
		t.Fatalf("evidence identity = %+v, want the device and fence of the query", evidence)
	}
}

func TestSetHysteresisAppliesToFreshWindow(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 5, 5, 2)
	if err := m.SetHysteresis("f", 5, 5, 4); err != nil {
		t.Fatalf("SetHysteresis failed: %v", err)
	}
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 20, 20)
	mustIngest(t, m, "d1", "f", 20, 30)
	if events := m.ListTransitions("d1"); len(events) != 0 {
		t.Fatalf("transitions = %+v, want none under the raised point count", events)
	}
	mustIngest(t, m, "d1", "f", 20, 40)
	if events := m.ListTransitions("d1"); len(events) != 1 {
		t.Fatalf("transitions = %d, want one after the fourth point", len(events))
	}
}

func TestSnapshotRestorePreservesPresence(t *testing.T) {
	m := newMachine(t)
	mustRegisterFence(t, m, "f", 10, 10, 2)
	mustIngest(t, m, "d1", "f", 20, 10)
	mustIngest(t, m, "d1", "f", 21, 20)
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMachine(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	presence := mustPresence(t, restored, "d1", "f")
	if presence.State != impl.PresenceInside || presence.Transitions != 1 {
		t.Fatalf("restored presence = %+v, want inside with one transition", presence)
	}
	if events := restored.ListTransitions("d1"); len(events) != 1 || events[0].To != impl.PresenceInside {
		t.Fatalf("restored transitions = %+v, want the enter event", events)
	}
	window, err := restored.ExplainWindow("d1", "f")
	if err != nil {
		t.Fatalf("ExplainWindow after restore failed: %v", err)
	}
	if window.Points != 0 {
		t.Fatalf("restored window = %+v, want it cleared by the flip", window)
	}
}

func TestPresenceDefaultsAndInputErrors(t *testing.T) {
	m := newMachine(t)
	if _, err := m.GetPresence("d1", "ghost"); !errors.Is(err, impl.ErrFenceNotFound) {
		t.Fatalf("unknown fence error = %v, want ErrFenceNotFound", err)
	}
	mustRegisterFence(t, m, "f", 10, 10, 2)
	presence := mustPresence(t, m, "d1", "f")
	if presence.State != impl.PresenceUnknown || presence.EvidencePoints != 0 {
		t.Fatalf("presence of an unseen device = %+v, want unknown", presence)
	}
	if _, err := m.IngestPoint("", "f", 20, 10); !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("blank device error = %v, want ErrInvalidPoint", err)
	}
	if _, err := m.IngestPoint("d1", "ghost", 20, 10); !errors.Is(err, impl.ErrFenceNotFound) {
		t.Fatalf("unknown fence ingest error = %v, want ErrFenceNotFound", err)
	}
	presence = mustIngest(t, m, "d1", "f", 20, 10)
	if presence.Since != 10 {
		t.Fatalf("presence since = %d, want the first point time 10", presence.Since)
	}
	if listed := m.ListPresences("d1"); len(listed) != 1 || listed[0].FenceID != "f" {
		t.Fatalf("presence list = %+v, want the one fence of the device", listed)
	}
}
