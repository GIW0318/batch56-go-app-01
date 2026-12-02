package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-geo-03"
)

func newReorderer(t *testing.T, window int64) *impl.GeoOfflineTrackReorderer {
	t.Helper()
	return impl.NewGeoOfflineTrackReorderer(window)
}

func bufferPoints(t *testing.T, r *impl.GeoOfflineTrackReorderer, deviceID string, points ...impl.OfflinePoint) impl.BufferResult {
	t.Helper()
	result, err := r.BufferOffline(deviceID, points)
	if err != nil {
		t.Fatalf("BufferOffline(%q) failed: %v", deviceID, err)
	}
	return result
}

func flushTrack(t *testing.T, r *impl.GeoOfflineTrackReorderer, deviceID string) impl.FlushResult {
	t.Helper()
	result, err := r.FlushBuffer(deviceID)
	if err != nil {
		t.Fatalf("FlushBuffer(%q) failed: %v", deviceID, err)
	}
	return result
}

func point(seq int64, lat float64, at int64, region string) impl.OfflinePoint {
	return impl.OfflinePoint{Seq: seq, Lat: lat, Lng: float64(seq), At: at, Region: region}
}

func TestBufferOutOfOrderOrdersBySequence(t *testing.T) {
	r := newReorderer(t, 5)
	result := bufferPoints(t, r, "dev-1", point(3, 30, 3000, ""), point(1, 10, 1000, ""), point(2, 20, 2000, ""))
	if result.Buffered != 3 {
		t.Fatalf("buffered = %d, want 3", result.Buffered)
	}
	ordered, err := r.OrderBySequence("dev-1")
	if err != nil {
		t.Fatalf("OrderBySequence failed: %v", err)
	}
	if len(ordered) != 3 {
		t.Fatalf("ordered length = %d, want 3", len(ordered))
	}
	for i, want := range []int64{1, 2, 3} {
		if ordered[i].Seq != want {
			t.Fatalf("ordered[%d].Seq = %d, want %d", i, ordered[i].Seq, want)
		}
	}
}

func TestBufferDuplicateKeepsFirstArrival(t *testing.T) {
	r := newReorderer(t, 5)
	result := bufferPoints(t, r, "dev-1", point(2, 20, 2000, "A"), point(2, 99, 9000, "B"))
	if result.Duplicates != 1 || result.Buffered != 1 {
		t.Fatalf("buffer result = %+v, want one buffered and one duplicate", result)
	}
	ordered, err := r.OrderBySequence("dev-1")
	if err != nil {
		t.Fatalf("OrderBySequence failed: %v", err)
	}
	if len(ordered) != 1 {
		t.Fatalf("ordered length = %d, want 1", len(ordered))
	}
	if ordered[0].Lat != 20 || ordered[0].Region != "A" {
		t.Fatalf("kept point = %+v, want first arrival", ordered[0])
	}
}

func TestBufferRejectsInvalidPoint(t *testing.T) {
	r := newReorderer(t, 5)
	if _, err := r.BufferOffline("dev-1", []impl.OfflinePoint{{Seq: 0}}); !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("zero sequence error = %v, want ErrInvalidPoint", err)
	}
	if _, err := r.BufferOffline("", []impl.OfflinePoint{{Seq: 1}}); !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("empty device error = %v, want ErrInvalidPoint", err)
	}
}

func TestDetectGapReportsMissingRange(t *testing.T) {
	r := newReorderer(t, 5)
	bufferPoints(t, r, "dev-1", point(1, 10, 1000, ""))
	flushTrack(t, r, "dev-1")
	bufferPoints(t, r, "dev-1", point(4, 40, 4000, ""))
	gap, err := r.DetectGap("dev-1")
	if err != nil {
		t.Fatalf("DetectGap failed: %v", err)
	}
	if gap.FromSeq != 2 || gap.ToSeq != 3 || gap.Missing != 2 {
		t.Fatalf("gap = %+v, want missing 2..3", gap)
	}
	if gap.State != impl.GapWaiting {
		t.Fatalf("gap state = %q, want waiting", gap.State)
	}
}

func TestFlushSmallGapHoldsUntilFilled(t *testing.T) {
	r := newReorderer(t, 5)
	bufferPoints(t, r, "dev-1", point(1, 10, 1000, ""), point(3, 30, 3000, ""))
	result := flushTrack(t, r, "dev-1")
	if result.Processed != 1 || result.Held != 1 {
		t.Fatalf("flush result = %+v, want one processed and one held", result)
	}
	track, err := r.GetTrack("dev-1")
	if err != nil {
		t.Fatalf("GetTrack failed: %v", err)
	}
	if len(track.Points) != 1 || track.Points[0].Seq != 1 {
		t.Fatalf("track points = %+v, want only seq 1", track.Points)
	}
	gap, err := r.DetectGap("dev-1")
	if err != nil {
		t.Fatalf("DetectGap failed: %v", err)
	}
	if gap.FromSeq != 2 || gap.ToSeq != 2 || gap.Missing != 1 {
		t.Fatalf("gap = %+v, want missing seq 2", gap)
	}
}

func TestFlushProcessesGapAfterFill(t *testing.T) {
	r := newReorderer(t, 5)
	bufferPoints(t, r, "dev-1", point(1, 10, 1000, ""), point(3, 30, 3000, ""))
	flushTrack(t, r, "dev-1")
	bufferPoints(t, r, "dev-1", point(2, 20, 2000, ""))
	result := flushTrack(t, r, "dev-1")
	if result.Processed != 2 || result.Held != 0 || result.Inferred != 0 {
		t.Fatalf("flush result = %+v, want two processed and no inference", result)
	}
	track, err := r.GetTrack("dev-1")
	if err != nil {
		t.Fatalf("GetTrack failed: %v", err)
	}
	if len(track.Points) != 3 {
		t.Fatalf("track length = %d, want 3", len(track.Points))
	}
	for i, p := range track.Points {
		if p.Inferred {
			t.Fatalf("point %d is inferred, want measured", p.Seq)
		}
		if p.Seq != int64(i+1) {
			t.Fatalf("track point %d seq = %d, want %d", i, p.Seq, i+1)
		}
	}
}

func TestFlushOversizeGapInterpolates(t *testing.T) {
	r := newReorderer(t, 2)
	bufferPoints(t, r, "dev-1", point(1, 0, 1000, ""), point(6, 10, 11000, ""))
	result := flushTrack(t, r, "dev-1")
	if result.Processed != 2 || result.Inferred != 4 {
		t.Fatalf("flush result = %+v, want two processed and four inferred", result)
	}
	track, err := r.GetTrack("dev-1")
	if err != nil {
		t.Fatalf("GetTrack failed: %v", err)
	}
	if len(track.Points) != 6 {
		t.Fatalf("track length = %d, want 6", len(track.Points))
	}
	for i := 1; i <= 4; i++ {
		if !track.Points[i].Inferred {
			t.Fatalf("point seq %d is not inferred", track.Points[i].Seq)
		}
	}
	if track.Points[0].Inferred || track.Points[5].Inferred {
		t.Fatalf("measured endpoints marked inferred: %+v", track.Points)
	}
}

func TestInterpolateLinearlyBetweenNeighbors(t *testing.T) {
	r := newReorderer(t, 2)
	bufferPoints(t, r, "dev-1", point(1, 0, 1000, ""), point(6, 10, 11000, ""))
	points, err := r.Interpolate("dev-1", 2, 5)
	if err != nil {
		t.Fatalf("Interpolate failed: %v", err)
	}
	if len(points) != 4 {
		t.Fatalf("interpolated length = %d, want 4", len(points))
	}
	for i, p := range points {
		wantSeq := int64(i + 2)
		wantLat := float64(i+1) * 2
		wantAt := int64(3000 + i*2000)
		if p.Seq != wantSeq || p.Lat != wantLat || p.At != wantAt || !p.Inferred {
			t.Fatalf("point[%d] = %+v, want seq %d lat %.1f at %d inferred", i, p, wantSeq, wantLat, wantAt)
		}
	}
}

func TestMarkInferredMarksPointAndSegment(t *testing.T) {
	r := newReorderer(t, 5)
	bufferPoints(t, r, "dev-1", point(1, 10, 1000, ""), point(2, 20, 2000, ""), point(3, 30, 3000, ""))
	flushTrack(t, r, "dev-1")
	marked, err := r.MarkInferred("dev-1", 2)
	if err != nil {
		t.Fatalf("MarkInferred failed: %v", err)
	}
	if !marked.Inferred {
		t.Fatalf("marked point = %+v, want inferred", marked)
	}
	track, err := r.GetTrack("dev-1")
	if err != nil {
		t.Fatalf("GetTrack failed: %v", err)
	}
	if len(track.Segments) != 3 {
		t.Fatalf("segment count = %d, want 3", len(track.Segments))
	}
	wantKinds := []string{impl.SegmentMeasured, impl.SegmentInferred, impl.SegmentMeasured}
	for i, want := range wantKinds {
		if track.Segments[i].Kind != want {
			t.Fatalf("segment[%d].Kind = %q, want %q", i, track.Segments[i].Kind, want)
		}
	}
	if _, err := r.MarkInferred("dev-1", 99); !errors.Is(err, impl.ErrPointNotFound) {
		t.Fatalf("missing point error = %v, want ErrPointNotFound", err)
	}
}

func TestGetTrackSegmentsForOversizeGap(t *testing.T) {
	r := newReorderer(t, 2)
	bufferPoints(t, r, "dev-1", point(1, 0, 1000, ""), point(6, 10, 11000, ""))
	flushTrack(t, r, "dev-1")
	track, err := r.GetTrack("dev-1")
	if err != nil {
		t.Fatalf("GetTrack failed: %v", err)
	}
	if len(track.Segments) != 3 {
		t.Fatalf("segment count = %d, want 3", len(track.Segments))
	}
	wantKinds := []string{impl.SegmentMeasured, impl.SegmentInferred, impl.SegmentMeasured}
	wantCounts := []int{1, 4, 1}
	for i := range wantKinds {
		if track.Segments[i].Kind != wantKinds[i] || track.Segments[i].Points != wantCounts[i] {
			t.Fatalf("segment[%d] = %+v, want kind %q with %d points", i, track.Segments[i], wantKinds[i], wantCounts[i])
		}
	}
	if track.Segments[1].FromSeq != 2 || track.Segments[1].ToSeq != 5 {
		t.Fatalf("inferred segment = %+v, want seq 2..5", track.Segments[1])
	}
}

func TestEventsSkipInferredSegment(t *testing.T) {
	r := newReorderer(t, 2)
	bufferPoints(t, r, "dev-1", point(1, 0, 1000, "A"), point(6, 10, 11000, "B"))
	flushTrack(t, r, "dev-1")
	events := r.Events("dev-1")
	if len(events) != 3 {
		t.Fatalf("event count = %d, want 3 (enter A, leave A, enter B)", len(events))
	}
	want := []impl.GeoEvent{
		{Seq: 1, Kind: impl.EventEnter, Region: "A"},
		{Seq: 6, Kind: impl.EventLeave, Region: "A"},
		{Seq: 6, Kind: impl.EventEnter, Region: "B"},
	}
	for i, w := range want {
		if events[i] != w {
			t.Fatalf("event[%d] = %+v, want %+v", i, events[i], w)
		}
	}
	for _, e := range events {
		if e.Seq >= 2 && e.Seq <= 5 {
			t.Fatalf("event inside inferred segment: %+v", e)
		}
	}
}

func TestStaySecondsIncludesInferredTime(t *testing.T) {
	r := newReorderer(t, 2)
	bufferPoints(t, r, "dev-1", point(1, 0, 5000, ""), point(6, 10, 15000, ""))
	flushTrack(t, r, "dev-1")
	if got := r.StaySeconds("dev-1"); got != 10 {
		t.Fatalf("stay seconds = %d, want 10", got)
	}
	minSeq, maxSeq, err := r.SeqRange("dev-1")
	if err != nil {
		t.Fatalf("SeqRange failed: %v", err)
	}
	if minSeq != 1 || maxSeq != 6 {
		t.Fatalf("seq range = %d..%d, want 1..6", minSeq, maxSeq)
	}
}

func TestExplainGapReportsInterpolatedDetail(t *testing.T) {
	r := newReorderer(t, 2)
	bufferPoints(t, r, "dev-1", point(1, 0, 1000, ""), point(6, 10, 11000, ""))
	flushTrack(t, r, "dev-1")
	gap, err := r.ExplainGap("dev-1")
	if err != nil {
		t.Fatalf("ExplainGap failed: %v", err)
	}
	if gap.State != impl.GapInterpolated || gap.Missing != 4 || gap.Detail == "" {
		t.Fatalf("gap = %+v, want interpolated with four missing and detail", gap)
	}
	if _, err := r.ExplainGap("dev-missing"); !errors.Is(err, impl.ErrGapNotFound) {
		t.Fatalf("unknown device gap error = %v, want ErrGapNotFound", err)
	}
}

func TestSetGapWindowRejectsNonPositive(t *testing.T) {
	r := newReorderer(t, 5)
	if err := r.SetGapWindow(0); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("zero window error = %v, want ErrInvalidWindow", err)
	}
	if err := r.SetGapWindow(10); err != nil {
		t.Fatalf("SetGapWindow failed: %v", err)
	}
	bufferPoints(t, r, "dev-1", point(1, 10, 1000, ""), point(5, 50, 5000, ""))
	result := flushTrack(t, r, "dev-1")
	if result.Processed != 1 || result.Held != 1 || result.Inferred != 0 {
		t.Fatalf("flush result = %+v, want held gap inside window", result)
	}
}

func TestFlushIsIdempotent(t *testing.T) {
	r := newReorderer(t, 2)
	bufferPoints(t, r, "dev-1", point(1, 0, 1000, ""), point(6, 10, 11000, ""))
	first := flushTrack(t, r, "dev-1")
	second := flushTrack(t, r, "dev-1")
	if first.Processed != 2 || first.Inferred != 4 {
		t.Fatalf("first flush = %+v, want two processed and four inferred", first)
	}
	if second.Processed != 0 || second.Inferred != 0 || second.Held != 0 {
		t.Fatalf("second flush = %+v, want no additional work", second)
	}
	track, err := r.GetTrack("dev-1")
	if err != nil {
		t.Fatalf("GetTrack failed: %v", err)
	}
	if len(track.Points) != 6 {
		t.Fatalf("track length = %d, want 6", len(track.Points))
	}
}
