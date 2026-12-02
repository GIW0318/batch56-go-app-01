package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-geo-05"
)

func mustGeoFence(t *testing.T, s *impl.GeoDwellSegmentSettler, fenceID string) impl.Fence {
	t.Helper()
	fence, err := s.SetFence(fenceID, 0, 0, 100)
	if err != nil {
		t.Fatalf("SetFence(%q) failed: %v", fenceID, err)
	}
	return fence
}

func mustTrack(t *testing.T, s *impl.GeoDwellSegmentSettler, deviceID, fenceID string, p impl.Point) impl.DwellSegment {
	t.Helper()
	segment, err := s.TrackDwell(deviceID, fenceID, p)
	if err != nil {
		t.Fatalf("TrackDwell(%q, %q, %+v) failed: %v", deviceID, fenceID, p, err)
	}
	return segment
}

func TestSetFenceRejectsInvalidDefinition(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	if _, err := s.SetFence("  ", 0, 0, 100); !errors.Is(err, impl.ErrInvalidFence) {
		t.Fatalf("SetFence with blank id error = %v, want ErrInvalidFence", err)
	}
	if _, err := s.SetFence("f1", 0, 0, 0); !errors.Is(err, impl.ErrInvalidFence) {
		t.Fatalf("SetFence with zero radius error = %v, want ErrInvalidFence", err)
	}
	fence := mustGeoFence(t, s, "f1")
	if fence.FenceID != "f1" || fence.RadiusM != 100 {
		t.Fatalf("stored fence = %+v, want f1 radius 100", fence)
	}
}

func TestTrackDwellRejectsUnknownFence(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	if _, err := s.TrackDwell("dev-1", "missing", impl.Point{At: 10, X: 0, Y: 0, Speed: 1}); !errors.Is(err, impl.ErrFenceNotFound) {
		t.Fatalf("TrackDwell on missing fence error = %v, want ErrFenceNotFound", err)
	}
}

func TestTrackDwellAccumulatesInsideTime(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	first := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	if first.State != impl.DwellAccumulating || first.Start != 0 {
		t.Fatalf("first segment = %+v, want accumulating from 0", first)
	}
	second := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if second.SegmentID != first.SegmentID {
		t.Fatalf("segment id changed from %q to %q", first.SegmentID, second.SegmentID)
	}
	third := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 50, X: 2, Y: 0, Speed: 1})
	if third.Accum != 50 || third.End != 50 {
		t.Fatalf("accumulated segment = accum %d end %d, want 50/50", third.Accum, third.End)
	}
}

func TestTrackDwellPrunesAbnormalSpeedPoints(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	skipped := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 40, X: 1.5, Y: 0, Speed: 99})
	if skipped.Accum != 30 || skipped.End != 30 {
		t.Fatalf("segment after abnormal point = accum %d end %d, want 30/30", skipped.Accum, skipped.End)
	}
	after := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 50, X: 2, Y: 0, Speed: 1})
	if after.Accum != 50 || after.End != 50 {
		t.Fatalf("segment after next valid point = accum %d end %d, want 50/50", after.Accum, after.End)
	}
}

func TestTrackDwellRejectsPointOutsideFence(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	segment := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	if _, err := s.TrackDwell("dev-1", "f1", impl.Point{At: 30, X: 200, Y: 0, Speed: 1}); !errors.Is(err, impl.ErrPointOutside) {
		t.Fatalf("TrackDwell outside fence error = %v, want ErrPointOutside", err)
	}
	state, err := s.GetDwellState("dev-1", segment.SegmentID)
	if err != nil {
		t.Fatalf("GetDwellState failed: %v", err)
	}
	if state != impl.DwellAccumulating {
		t.Fatalf("segment state after outside point = %q, want accumulating", state)
	}
	explained, err := s.ExplainDwell("dev-1", segment.SegmentID)
	if err != nil {
		t.Fatalf("ExplainDwell failed: %v", err)
	}
	if explained.Accum != 0 {
		t.Fatalf("segment accum after outside point = %d, want 0", explained.Accum)
	}
}

func TestPruneNoiseFiltersBySpeed(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	points := []impl.Point{
		{At: 0, Speed: 1},
		{At: 10, Speed: 30},
		{At: 20, Speed: 2},
		{At: 30, Speed: 50},
	}
	kept, removed, err := s.PruneNoise(points, 10)
	if err != nil {
		t.Fatalf("PruneNoise failed: %v", err)
	}
	if len(kept) != 2 || removed != 2 {
		t.Fatalf("PruneNoise kept %d removed %d, want 2/2", len(kept), removed)
	}
	if kept[0].At != 0 || kept[1].At != 20 {
		t.Fatalf("kept points = %+v, want At 0 and 20", kept)
	}
}

func TestPruneNoiseRejectsInvalidThreshold(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	if _, _, err := s.PruneNoise(nil, 0); !errors.Is(err, impl.ErrInvalidSpeed) {
		t.Fatalf("PruneNoise with zero threshold error = %v, want ErrInvalidSpeed", err)
	}
	if _, _, err := s.PruneNoise(nil, -5); !errors.Is(err, impl.ErrInvalidSpeed) {
		t.Fatalf("PruneNoise with negative threshold error = %v, want ErrInvalidSpeed", err)
	}
}

func TestCloseDwellSetsEndAndState(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	segment := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	closed, err := s.CloseDwell("dev-1", segment.SegmentID, 60)
	if err != nil {
		t.Fatalf("CloseDwell failed: %v", err)
	}
	if closed.End != 60 || closed.State != impl.DwellClosed {
		t.Fatalf("closed segment = end %d state %q, want 60/closed", closed.End, closed.State)
	}
	if _, err := s.CloseDwell("dev-1", segment.SegmentID, 70); !errors.Is(err, impl.ErrSegmentState) {
		t.Fatalf("second CloseDwell error = %v, want ErrSegmentState", err)
	}
}

func TestSettleRequiresClosedSegmentAndCountsOnce(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	segment := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if _, err := s.SettleDwell("dev-1", segment.SegmentID, 31); !errors.Is(err, impl.ErrSegmentOpen) {
		t.Fatalf("SettleDwell on open segment error = %v, want ErrSegmentOpen", err)
	}
	if _, err := s.CloseDwell("dev-1", segment.SegmentID, 60); err != nil {
		t.Fatalf("CloseDwell failed: %v", err)
	}
	settlement, err := s.SettleDwell("dev-1", segment.SegmentID, 61)
	if err != nil {
		t.Fatalf("SettleDwell failed: %v", err)
	}
	if settlement.Duration != 60 || settlement.Settlement != 1 || settlement.SettledAt != 61 {
		t.Fatalf("settlement = %+v, want duration 60 count 1 at 61", settlement)
	}
	if _, err := s.SettleDwell("dev-1", segment.SegmentID, 62); !errors.Is(err, impl.ErrAlreadySettled) {
		t.Fatalf("second SettleDwell error = %v, want ErrAlreadySettled", err)
	}
	if got := len(s.Settlements("dev-1")); got != 1 {
		t.Fatalf("settlement count = %d, want 1", got)
	}
	if total := s.FenceDwellTotal("f1"); total != 60 {
		t.Fatalf("fence dwell total = %d, want 60", total)
	}
}

func TestMergeDwellSegmentsUsesOverlap(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	first := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", first.SegmentID, 100); err != nil {
		t.Fatalf("CloseDwell(first) failed: %v", err)
	}
	late := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 80, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 90, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", late.SegmentID, 95); err != nil {
		t.Fatalf("CloseDwell(late) failed: %v", err)
	}
	merged, err := s.MergeDwellSegments("dev-1", []string{first.SegmentID, late.SegmentID})
	if err != nil {
		t.Fatalf("MergeDwellSegments failed: %v", err)
	}
	if merged.Start != 0 || merged.End != 100 || merged.Accum != 100 {
		t.Fatalf("merged segment = start %d end %d accum %d, want 0/100/100", merged.Start, merged.End, merged.Accum)
	}
	if len(merged.MergedFrom) != 2 || merged.State != impl.DwellMerged {
		t.Fatalf("merged provenance = %+v, want two sources in merged state", merged)
	}
	settlement, err := s.SettleDwell("dev-1", merged.SegmentID, 101)
	if err != nil {
		t.Fatalf("SettleDwell(merged) failed: %v", err)
	}
	if settlement.Duration != 100 {
		t.Fatalf("merged settlement duration = %d, want 100", settlement.Duration)
	}
	if got := len(s.Settlements("dev-1")); got != 1 {
		t.Fatalf("settlement count after merge = %d, want 1", got)
	}
	if total := s.FenceDwellTotal("f1"); total != 100 {
		t.Fatalf("fence dwell total after merge = %d, want 100", total)
	}
}

func TestMergeRejectsNonOverlappingSegments(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	first := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", first.SegmentID, 60); err != nil {
		t.Fatalf("CloseDwell(first) failed: %v", err)
	}
	second := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 70, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 90, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", second.SegmentID, 100); err != nil {
		t.Fatalf("CloseDwell(second) failed: %v", err)
	}
	if _, err := s.MergeDwellSegments("dev-1", []string{first.SegmentID, second.SegmentID}); !errors.Is(err, impl.ErrNoOverlap) {
		t.Fatalf("MergeDwellSegments with a gap error = %v, want ErrNoOverlap", err)
	}
	state, err := s.GetDwellState("dev-1", second.SegmentID)
	if err != nil {
		t.Fatalf("GetDwellState failed: %v", err)
	}
	if state != impl.DwellClosed {
		t.Fatalf("segment state after rejected merge = %q, want closed", state)
	}
}

func TestMergeRejectsUnknownOrSingleSegment(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	segment := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", segment.SegmentID, 60); err != nil {
		t.Fatalf("CloseDwell failed: %v", err)
	}
	if _, err := s.MergeDwellSegments("dev-1", []string{segment.SegmentID}); !errors.Is(err, impl.ErrNoSegments) {
		t.Fatalf("MergeDwellSegments with one id error = %v, want ErrNoSegments", err)
	}
	if _, err := s.MergeDwellSegments("dev-1", []string{segment.SegmentID, "missing"}); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("MergeDwellSegments with missing id error = %v, want ErrSegmentNotFound", err)
	}
}

func TestListDwellsOrderAndCopies(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	first := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", first.SegmentID, 60); err != nil {
		t.Fatalf("CloseDwell(first) failed: %v", err)
	}
	second := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 70, X: 0, Y: 0, Speed: 1})
	list := s.ListDwells("dev-1")
	if len(list) != 2 || list[0].SegmentID != first.SegmentID || list[1].SegmentID != second.SegmentID {
		t.Fatalf("dwell list = %+v, want first then second", list)
	}
	list[0].State = "tampered"
	again := s.ListDwells("dev-1")
	if again[0].State == "tampered" {
		t.Fatalf("ListDwells exposed internal segment")
	}
}

func TestExplainDwellReportsProvenance(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	first := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", first.SegmentID, 100); err != nil {
		t.Fatalf("CloseDwell(first) failed: %v", err)
	}
	late := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 80, X: 0, Y: 0, Speed: 1})
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 90, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", late.SegmentID, 95); err != nil {
		t.Fatalf("CloseDwell(late) failed: %v", err)
	}
	merged, err := s.MergeDwellSegments("dev-1", []string{first.SegmentID, late.SegmentID})
	if err != nil {
		t.Fatalf("MergeDwellSegments failed: %v", err)
	}
	if _, err := s.SettleDwell("dev-1", merged.SegmentID, 101); err != nil {
		t.Fatalf("SettleDwell(merged) failed: %v", err)
	}
	explained, err := s.ExplainDwell("dev-1", merged.SegmentID)
	if err != nil {
		t.Fatalf("ExplainDwell failed: %v", err)
	}
	if len(explained.MergedFrom) != 2 || !explained.Settled || explained.State != impl.DwellSettled {
		t.Fatalf("explanation = %+v, want two sources settled", explained)
	}
	if explained.Accum != 100 {
		t.Fatalf("explained accum = %d, want 100", explained.Accum)
	}
	if _, err := s.ExplainDwell("dev-1", "missing"); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("ExplainDwell on missing segment error = %v, want ErrSegmentNotFound", err)
	}
}

func TestGetDwellStateTransitions(t *testing.T) {
	s := impl.NewGeoDwellSegmentSettler(10, 20, 3600)
	mustGeoFence(t, s, "f1")
	segment := mustTrack(t, s, "dev-1", "f1", impl.Point{At: 0, X: 0, Y: 0, Speed: 1})
	if _, err := s.GetDwellState("dev-1", "missing"); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("GetDwellState on missing segment error = %v, want ErrSegmentNotFound", err)
	}
	mustTrack(t, s, "dev-1", "f1", impl.Point{At: 30, X: 1, Y: 0, Speed: 1})
	if _, err := s.CloseDwell("dev-1", segment.SegmentID, 60); err != nil {
		t.Fatalf("CloseDwell failed: %v", err)
	}
	if _, err := s.SettleDwell("dev-1", segment.SegmentID, 61); err != nil {
		t.Fatalf("SettleDwell failed: %v", err)
	}
	state, err := s.GetDwellState("dev-1", segment.SegmentID)
	if err != nil {
		t.Fatalf("GetDwellState failed: %v", err)
	}
	if state != impl.DwellSettled {
		t.Fatalf("final state = %q, want settled", state)
	}
}
