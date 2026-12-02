package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-geo-03"
)

func zzGeoSpecPoint(seq int64, at int64, region string) impl.OfflinePoint {
	return impl.OfflinePoint{Seq: seq, Lat: float64(seq) * 10, Lng: float64(seq), At: at * 1000, Region: region}
}

func TestZZGeoMixedInvalidBatchPartiallyAccepts(t *testing.T) {
	r := impl.NewGeoOfflineTrackReorderer(5)
	res, err := r.BufferOffline("d", []impl.OfflinePoint{zzGeoSpecPoint(1, 1, "A"), {Seq: 0}, zzGeoSpecPoint(2, 2, "A")})
	if !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("err=%v want ErrInvalidPoint", err)
	}
	if res.Buffered != 2 || res.Rejected != 1 || res.Duplicates != 0 {
		t.Fatalf("result=%+v", res)
	}
	fr, err := r.FlushBuffer("d")
	if err != nil || fr.Processed != 2 {
		t.Fatalf("flush=%+v err=%v", fr, err)
	}
}

func TestZZGeoDuplicateAcrossCallsKeepsFirst(t *testing.T) {
	r := impl.NewGeoOfflineTrackReorderer(5)
	if _, err := r.BufferOffline("d", []impl.OfflinePoint{zzGeoSpecPoint(1, 100, "F1")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.FlushBuffer("d"); err != nil {
		t.Fatal(err)
	}
	res, err := r.BufferOffline("d", []impl.OfflinePoint{zzGeoSpecPoint(1, 999, "F2")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Buffered != 0 || res.Duplicates != 1 {
		t.Fatalf("dup result=%+v", res)
	}
	track, _ := r.GetTrack("d")
	if track.Points[0].At != 100000 || track.Points[0].Region != "F1" {
		t.Fatalf("first point overwritten: %+v", track.Points[0])
	}
	events := r.Events("d")
	if len(events) != 1 || events[0] != (impl.GeoEvent{Seq: 1, Kind: impl.EventEnter, Region: "F1"}) {
		t.Fatalf("events=%+v", events)
	}
	if got := r.StaySeconds("d"); got != 0 {
		t.Fatalf("stay=%d", got)
	}
}

func TestZZGeoAutomaticDeviceResetSegments(t *testing.T) {
	r := impl.NewGeoOfflineTrackReorderer(5)
	old := make([]impl.OfflinePoint, 0, 30)
	for seq := int64(1); seq <= 30; seq++ {
		region := "OLD-A"
		if seq >= 16 {
			region = "OLD-B"
		}
		old = append(old, zzGeoSpecPoint(seq, seq, region))
	}
	if _, err := r.BufferOffline("chen", old); err != nil {
		t.Fatal(err)
	}
	if fr, err := r.FlushBuffer("chen"); err != nil || fr.Processed != 30 {
		t.Fatalf("old flush=%+v err=%v", fr, err)
	}
	newBatch := []impl.OfflinePoint{zzGeoSpecPoint(1, 31, "NEW-C"), zzGeoSpecPoint(2, 32, "NEW-C"), zzGeoSpecPoint(3, 33, "NEW-D")}
	res, err := r.BufferOffline("chen", newBatch)
	if err != nil || res.Buffered != 3 || res.Duplicates != 0 {
		t.Fatalf("new buffer=%+v err=%v", res, err)
	}
	fr, err := r.FlushBuffer("chen")
	if err != nil || fr.Processed != 3 || fr.Inferred != 0 {
		t.Fatalf("new flush=%+v err=%v", fr, err)
	}
	track, err := r.GetTrack("chen")
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Points) != 33 {
		t.Fatalf("points=%d want33", len(track.Points))
	}
	if track.Points[29].Seq != 30 || track.Points[30].Seq != 1 || track.Points[32].Seq != 3 {
		t.Fatalf("registration order wrong: %+v ... %+v", track.Points[28:31], track.Points[30:])
	}
	if len(track.Segments) != 2 || track.Segments[0].Points != 30 || track.Segments[1].Points != 3 {
		t.Fatalf("segments=%+v want one measured run per registration lineage", track.Segments)
	}
	events := r.Events("chen")
	want := []impl.GeoEvent{
		{Seq: 1, Kind: impl.EventEnter, Region: "OLD-A"},
		{Seq: 16, Kind: impl.EventLeave, Region: "OLD-A"},
		{Seq: 16, Kind: impl.EventEnter, Region: "OLD-B"},
		{Seq: 1, Kind: impl.EventLeave, Region: "OLD-B"},
		{Seq: 1, Kind: impl.EventEnter, Region: "NEW-C"},
		{Seq: 3, Kind: impl.EventLeave, Region: "NEW-C"},
		{Seq: 3, Kind: impl.EventEnter, Region: "NEW-D"},
	}
	if fmt.Sprint(events) != fmt.Sprint(want) {
		t.Fatalf("events\n got=%+v\nwant=%+v", events, want)
	}
}

func TestZZGeoTTLWithinWindowDiscardsPlaceholders(t *testing.T) {
	clock := time.Unix(1_000_000, 0)
	r := impl.NewGeoOfflineTrackReorderer(10)
	r.SetClock(func() time.Time { return clock })
	if err := r.SetBufferMaxAge(time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := r.BufferOffline("d", []impl.OfflinePoint{zzGeoSpecPoint(1, 1, "A"), zzGeoSpecPoint(4, 4, "B")}); err != nil {
		t.Fatal(err)
	}
	first, err := r.FlushBuffer("d")
	if err != nil || first.Processed != 1 || first.Held != 1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	clock = clock.Add(2 * time.Minute)
	second, err := r.FlushBuffer("d")
	if err != nil {
		t.Fatal(err)
	}
	if second.Processed != 1 || second.Inferred != 2 || second.Dropped != 2 || second.Held != 0 {
		t.Fatalf("second=%+v", second)
	}
	gap, err := r.ExplainGap("d")
	if err != nil || gap.State != impl.GapInterpolated || gap.Missing != 2 || gap.Dropped != 2 {
		t.Fatalf("gap=%+v err=%v", gap, err)
	}
	track, _ := r.GetTrack("d")
	if len(track.Segments) != 3 || track.Segments[1].Kind != impl.SegmentInferred || track.Segments[1].FromSeq != 2 || track.Segments[1].ToSeq != 3 {
		t.Fatalf("segments=%+v", track.Segments)
	}
	if events := r.Events("d"); len(events) != 3 {
		t.Fatalf("events=%+v", events)
	}
	if got := r.StaySeconds("d"); got != 3 {
		t.Fatalf("stay=%d want3", got)
	}
}

func TestZZGeoConcurrentBufferFlushAndReadsRaceFree(t *testing.T) {
	r := impl.NewGeoOfflineTrackReorderer(1000)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for base := int64(0); base < 200; base += 10 {
			batch := make([]impl.OfflinePoint, 0, 10)
			for seq := base + 1; seq <= base+10; seq++ {
				batch = append(batch, zzGeoSpecPoint(seq, seq, "F"))
			}
			if _, err := r.BufferOffline("c", batch); err != nil {
				t.Errorf("buffer: %v", err)
				return
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 250; i++ {
			_, _ = r.FlushBuffer("c")
		}
	}()
	for reader := 0; reader < 4; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				_ = r.Events("c")
				_, _ = r.GetTrack("c")
				_, _ = r.DetectGap("c")
				_ = r.StaySeconds("c")
			}
		}()
	}
	wg.Wait()
	if _, err := r.FlushBuffer("c"); err != nil {
		t.Fatal(err)
	}
	track, err := r.GetTrack("c")
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Points) != 200 {
		t.Fatalf("points=%d want200", len(track.Points))
	}
	for i, point := range track.Points {
		if point.Seq != int64(i+1) {
			t.Fatalf("point %d seq=%d want%d", i, point.Seq, i+1)
		}
	}
}
