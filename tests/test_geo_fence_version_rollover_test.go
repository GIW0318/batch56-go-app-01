package task

import (
	"bytes"
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-geo-10"
)

const rolloverWindow int64 = 10000

func newRollover() *impl.GeoFenceVersionRollover {
	return impl.NewGeoFenceVersionRollover(rolloverWindow)
}

func mustCreateVersion(t *testing.T, g *impl.GeoFenceVersionRollover, versionID, fenceID string, priority int, effectiveAt int64) impl.FenceRuleVersion {
	t.Helper()
	version, err := g.CreateVersion(versionID, fenceID, priority, effectiveAt)
	if err != nil {
		t.Fatalf("create version %s: %v", versionID, err)
	}
	return version
}

func mustActivateVersion(t *testing.T, g *impl.GeoFenceVersionRollover, versionID string) impl.FenceRuleVersion {
	t.Helper()
	version, err := g.ActivateVersion(versionID)
	if err != nil {
		t.Fatalf("activate version %s: %v", versionID, err)
	}
	return version
}

func rolloverPoint(deviceID string, fences []string, inside bool, deviceTime, receiveTime int64, evidence string) impl.Point {
	return impl.Point{
		DeviceID:    deviceID,
		FenceIDs:    fences,
		DeviceTime:  deviceTime,
		ReceiveTime: receiveTime,
		Inside:      inside,
		Evidence:    evidence,
	}
}

func mustIngest(t *testing.T, g *impl.GeoFenceVersionRollover, p impl.Point) impl.IngestResult {
	t.Helper()
	result, err := g.IngestPoint(p)
	if err != nil {
		t.Fatalf("ingest point at %d: %v", p.DeviceTime, err)
	}
	return result
}

func TestCreateVersionStartsDraftAndRejectsDuplicate(t *testing.T) {
	g := newRollover()
	version := mustCreateVersion(t, g, "rule-v1", "fence-north", 10, 1000)
	if version.State != impl.VersionDraft {
		t.Fatalf("new version must start as draft, got %q", version.State)
	}
	if version.VersionID != "rule-v1" || version.FenceID != "fence-north" || version.Priority != 10 || version.EffectiveAt != 1000 {
		t.Fatalf("version fields not preserved: %+v", version)
	}
	if _, err := g.CreateVersion("rule-v1", "fence-north", 5, 2000); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("want ErrVersionExists for duplicate version id, got %v", err)
	}
	if _, err := g.CreateVersion("", "fence-north", 1, 1000); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("want ErrInvalidVersion for empty version id, got %v", err)
	}
	if versions := g.ListVersions("fence-north"); len(versions) != 1 {
		t.Fatalf("want 1 stored version, got %d", len(versions))
	}
}

func TestActivateVersionRetiresPreviousActive(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-east", 10, 1000)
	mustCreateVersion(t, g, "rule-v2", "fence-east", 20, 5000)
	first := mustActivateVersion(t, g, "rule-v1")
	if first.State != impl.VersionActive {
		t.Fatalf("want active state, got %q", first.State)
	}
	second := mustActivateVersion(t, g, "rule-v2")
	if second.State != impl.VersionActive {
		t.Fatalf("want active state, got %q", second.State)
	}
	versions := g.ListVersions("fence-east")
	if len(versions) != 2 {
		t.Fatalf("want 2 versions, got %d", len(versions))
	}
	if versions[0].VersionID != "rule-v1" || versions[0].State != impl.VersionRetired {
		t.Fatalf("older version must be retired after switch: %+v", versions[0])
	}
	if versions[1].VersionID != "rule-v2" || versions[1].State != impl.VersionActive {
		t.Fatalf("new version must be active: %+v", versions[1])
	}
}

func TestRetireVersionOnlyFromActive(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-south", 10, 1000)
	if _, err := g.RetireVersion("rule-v1"); !errors.Is(err, impl.ErrVersionState) {
		t.Fatalf("want ErrVersionState when retiring a draft, got %v", err)
	}
	mustActivateVersion(t, g, "rule-v1")
	retired := mustRetireVersion(t, g, "rule-v1")
	if retired.State != impl.VersionRetired {
		t.Fatalf("want retired state, got %q", retired.State)
	}
	if _, err := g.RetireVersion("rule-v1"); !errors.Is(err, impl.ErrVersionState) {
		t.Fatalf("want ErrVersionState when retiring twice, got %v", err)
	}
	if _, err := g.RetireVersion("rule-missing"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("want ErrVersionNotFound for unknown version, got %v", err)
	}
}

func mustRetireVersion(t *testing.T, g *impl.GeoFenceVersionRollover, versionID string) impl.FenceRuleVersion {
	t.Helper()
	version, err := g.RetireVersion(versionID)
	if err != nil {
		t.Fatalf("retire version %s: %v", versionID, err)
	}
	return version
}

func TestIngestPointSelectsVersionByDeviceTime(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-gate", 10, 1000)
	mustCreateVersion(t, g, "rule-v2", "fence-gate", 20, 5000)
	mustActivateVersion(t, g, "rule-v1")
	mustActivateVersion(t, g, "rule-v2")

	oldResult := mustIngest(t, g, rolloverPoint("dev-old", []string{"fence-gate"}, true, 3000, 5900, "gps-old"))
	if oldResult.Created != 1 || len(oldResult.Events) != 1 {
		t.Fatalf("want one enter event, got %+v", oldResult)
	}
	if oldResult.Events[0].VersionID != "rule-v1" || oldResult.Events[0].Direction != impl.DirectionEnter {
		t.Fatalf("device time 3000 must stay on rule-v1: %+v", oldResult.Events[0])
	}
	mustIngest(t, g, rolloverPoint("dev-old", nil, false, 4000, 6200, "gps-old-out"))
	for _, event := range g.ListEvents("dev-old") {
		if event.VersionID != "rule-v1" {
			t.Fatalf("events before the rollover must stay on rule-v1: %+v", event)
		}
	}

	newResult := mustIngest(t, g, rolloverPoint("dev-new", []string{"fence-gate"}, true, 6200, 6300, "gps-new"))
	if newResult.Created != 1 || len(newResult.Events) != 1 {
		t.Fatalf("want one enter event, got %+v", newResult)
	}
	if newResult.Events[0].VersionID != "rule-v2" {
		t.Fatalf("device time 6200 must use rule-v2: %+v", newResult.Events[0])
	}
}

func TestExplainAttributionReportsVersionForDeviceTime(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-hub", 10, 1000)
	mustCreateVersion(t, g, "rule-v2", "fence-hub", 30, 5000)
	mustActivateVersion(t, g, "rule-v1")
	mustActivateVersion(t, g, "rule-v2")

	before, err := g.ExplainAttribution("dev-hub", "fence-hub", 3000)
	if err != nil {
		t.Fatalf("explain before rollover: %v", err)
	}
	if before.VersionID != "rule-v1" || before.Priority != 10 || before.VersionState != impl.VersionRetired {
		t.Fatalf("unexpected early attribution: %+v", before)
	}
	after, err := g.ExplainAttribution("dev-hub", "fence-hub", 9000)
	if err != nil {
		t.Fatalf("explain after rollover: %v", err)
	}
	if after.VersionID != "rule-v2" || after.Priority != 30 {
		t.Fatalf("unexpected late attribution: %+v", after)
	}
	if before.Reason == "" || after.Reason == "" {
		t.Fatalf("attribution must carry a reason")
	}
	if _, err := g.ExplainAttribution("dev-hub", "fence-hub", 500); !errors.Is(err, impl.ErrFenceUnknown) {
		t.Fatalf("want ErrFenceUnknown before the first effective version, got %v", err)
	}
}

func TestIngestPointRejectsInvalidPoint(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-known", 10, 1000)
	mustActivateVersion(t, g, "rule-v1")

	cases := []struct {
		name  string
		point impl.Point
		want  error
	}{
		{"empty device", rolloverPoint("", []string{"fence-known"}, true, 2000, 2000, "gps"), impl.ErrInvalidPoint},
		{"zero device time", rolloverPoint("dev-a", []string{"fence-known"}, true, 0, 2000, "gps"), impl.ErrInvalidPoint},
		{"receive before device", rolloverPoint("dev-a", []string{"fence-known"}, true, 2000, 1900, "gps"), impl.ErrInvalidPoint},
		{"inside without fence", rolloverPoint("dev-a", nil, true, 2000, 2000, "gps"), impl.ErrInvalidPoint},
		{"unknown fence", rolloverPoint("dev-a", []string{"fence-known", "fence-missing"}, true, 2000, 2000, "gps"), impl.ErrFenceUnknown},
	}
	for _, tc := range cases {
		if _, err := g.IngestPoint(tc.point); !errors.Is(err, tc.want) {
			t.Fatalf("%s: want %v, got %v", tc.name, tc.want, err)
		}
	}
	if got := g.EventCount(); got != 0 {
		t.Fatalf("rejected points must not create events, got %d", got)
	}
}

func TestIngestPointDuplicateTripleIsIdempotent(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-dup", 10, 1000)
	mustActivateVersion(t, g, "rule-v1")

	point := rolloverPoint("dev-dup", []string{"fence-dup"}, true, 2000, 2000, "gps-1")
	first := mustIngest(t, g, point)
	if first.Created != 1 || first.Duplicate {
		t.Fatalf("first ingest must create one event: %+v", first)
	}
	second, err := g.IngestPoint(point)
	if err != nil {
		t.Fatalf("duplicate ingest: %v", err)
	}
	if !second.Duplicate || second.Created != 0 || len(second.Events) != 0 {
		t.Fatalf("duplicate triple must not create another event: %+v", second)
	}
	if got := g.EventCount(); got != 1 {
		t.Fatalf("want 1 event after duplicate ingest, got %d", got)
	}
	if events := g.ListEvents("dev-dup"); len(events) != 1 {
		t.Fatalf("want 1 listed event, got %d", len(events))
	}
}

func TestConcurrentIngestSameTripleCreatesOneEvent(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-race", 10, 1000)
	mustActivateVersion(t, g, "rule-v1")

	point := rolloverPoint("dev-race", []string{"fence-race"}, true, 2000, 2000, "gps-race")
	const workers = 8
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := g.IngestPoint(point); err != nil {
				errs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ingest: %v", err)
	}
	if got := g.EventCount(); got != 1 {
		t.Fatalf("concurrent duplicate triple must yield 1 event, got %d", got)
	}
	if events := g.ListEvents("dev-race"); len(events) != 1 {
		t.Fatalf("want 1 listed event, got %d", len(events))
	}
}

func TestCrossVersionPresenceSplitIntoSegments(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-split", 10, 1000)
	mustCreateVersion(t, g, "rule-v2", "fence-split", 20, 5000)
	mustActivateVersion(t, g, "rule-v1")
	mustActivateVersion(t, g, "rule-v2")

	mustIngest(t, g, rolloverPoint("dev-split", []string{"fence-split"}, true, 2000, 2000, "gps-in"))
	segmentResult := mustIngest(t, g, rolloverPoint("dev-split", []string{"fence-split"}, true, 6000, 6000, "gps-stay"))
	if segmentResult.Created != 1 {
		t.Fatalf("version change during a continuous presence must create one segment record: %+v", segmentResult)
	}
	mustIngest(t, g, rolloverPoint("dev-split", nil, false, 7000, 7000, "gps-out"))

	events := g.ListEvents("dev-split")
	if len(events) != 3 {
		t.Fatalf("want enter, segment and exit records, got %d: %+v", len(events), events)
	}
	if events[0].Direction != impl.DirectionEnter || events[0].VersionID != "rule-v1" || events[0].Segment != 1 {
		t.Fatalf("unexpected enter record: %+v", events[0])
	}
	if events[1].Direction != impl.DirectionSegment || events[1].VersionID != "rule-v2" || events[1].Segment != 2 {
		t.Fatalf("unexpected segment record: %+v", events[1])
	}
	if events[2].Direction != impl.DirectionExit || events[2].VersionID != "rule-v2" {
		t.Fatalf("unexpected exit record: %+v", events[2])
	}
}

func TestBackfillPointsSortsByDeviceTime(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-backfill", 10, 1000)
	mustActivateVersion(t, g, "rule-v1")

	points := []impl.Point{
		rolloverPoint("dev-backfill", nil, false, 3000, 3000, "p-3000"),
		rolloverPoint("dev-backfill", []string{"fence-backfill"}, true, 1500, 1600, "p-1500"),
		rolloverPoint("dev-backfill", []string{"fence-backfill"}, true, 2000, 2000, "p-2000"),
		rolloverPoint("dev-backfill", nil, false, 2500, 2600, "p-2500"),
	}
	result, err := g.BackfillPoints("dev-backfill", points)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	wantTimes := []int64{1500, 2000, 2500, 3000}
	if len(result.Sorted) != len(wantTimes) {
		t.Fatalf("want sorted times %v, got %v", wantTimes, result.Sorted)
	}
	for i, want := range wantTimes {
		if result.Sorted[i] != want {
			t.Fatalf("sorted times mismatch at %d: want %v, got %v", i, wantTimes, result.Sorted)
		}
	}
	if len(result.Events) != 2 || result.Created != 2 {
		t.Fatalf("want enter and exit after sorting, got %+v", result)
	}
	if result.Events[0].DeviceTime != 1500 || result.Events[0].Direction != impl.DirectionEnter {
		t.Fatalf("first event must be the 1500 enter: %+v", result.Events[0])
	}
	if result.Events[1].DeviceTime != 2500 || result.Events[1].Direction != impl.DirectionExit {
		t.Fatalf("second event must be the 2500 exit: %+v", result.Events[1])
	}
}

func TestBackfillDuplicatesDoNotDoubleCount(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-repeat", 10, 1000)
	mustActivateVersion(t, g, "rule-v1")

	points := []impl.Point{
		rolloverPoint("dev-repeat", []string{"fence-repeat"}, true, 2000, 2000, "first-copy"),
		rolloverPoint("dev-repeat", []string{"fence-repeat"}, true, 2000, 2100, "second-copy"),
	}
	result, err := g.BackfillPoints("dev-repeat", points)
	if err != nil {
		t.Fatalf("backfill duplicates: %v", err)
	}
	if result.Created != 1 || result.Duplicates != 1 || len(result.Events) != 1 {
		t.Fatalf("duplicate triple must count once: %+v", result)
	}
	if got := g.EventCount(); got != 1 {
		t.Fatalf("want 1 event, got %d", got)
	}
	replay, err := g.IngestPoint(rolloverPoint("dev-repeat", []string{"fence-repeat"}, true, 2000, 2200, "third-copy"))
	if err != nil {
		t.Fatalf("duplicate ingest after backfill: %v", err)
	}
	if !replay.Duplicate || replay.Created != 0 {
		t.Fatalf("backfilled triple must be recognized as duplicate: %+v", replay)
	}
	if got := g.EventCount(); got != 1 {
		t.Fatalf("duplicate ingest must not change event count, got %d", got)
	}
}

func TestBackfillOutOfWindowOnlyRecordsEvidence(t *testing.T) {
	g := impl.NewGeoFenceVersionRollover(300)
	mustCreateVersion(t, g, "rule-v1", "fence-window", 10, 1000)
	mustActivateVersion(t, g, "rule-v1")

	points := []impl.Point{
		rolloverPoint("dev-window", []string{"fence-window"}, true, 2000, 9000, "too-late"),
		rolloverPoint("dev-window", []string{"fence-window"}, true, 5000, 5100, "in-window"),
	}
	result, err := g.BackfillPoints("dev-window", points)
	if err != nil {
		t.Fatalf("backfill out of window: %v", err)
	}
	if result.OutOfWindow != 1 {
		t.Fatalf("want 1 out-of-window point, got %+v", result)
	}
	if len(result.Evidence) != 1 || result.Evidence[0].DeviceTime != 2000 {
		t.Fatalf("out-of-window point must remain as evidence: %+v", result.Evidence)
	}
	if result.Created != 1 || len(result.Events) != 1 {
		t.Fatalf("only the in-window point may produce an event: %+v", result)
	}
	if result.Events[0].DeviceTime != 5000 {
		t.Fatalf("in-window event must stay at 5000: %+v", result.Events[0])
	}
	if got := g.EventCount(); got != 1 {
		t.Fatalf("want 1 event, got %d", got)
	}
}

func TestOverlappingFencesProduceSinglePrimaryEvent(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-a", "fence-a", 10, 1000)
	mustCreateVersion(t, g, "rule-b", "fence-b", 5, 1000)
	mustActivateVersion(t, g, "rule-a")
	mustActivateVersion(t, g, "rule-b")

	result := mustIngest(t, g, rolloverPoint("dev-overlap", []string{"fence-a", "fence-b"}, true, 2000, 2000, "gps-overlap"))
	if len(result.Events) != 2 || result.Created != 2 {
		t.Fatalf("want two candidate records, got %+v", result)
	}
	primaryCount := 0
	bypassCount := 0
	for _, event := range result.Events {
		switch event.Kind {
		case impl.KindPrimary:
			primaryCount++
			if event.FenceID != "fence-a" || event.State != impl.EventConfirmed {
				t.Fatalf("higher priority fence must own the primary event: %+v", event)
			}
		case impl.KindBypass:
			bypassCount++
			if event.FenceID != "fence-b" || event.State != impl.EventBypassed {
				t.Fatalf("lower priority fence must be bypass evidence: %+v", event)
			}
		default:
			t.Fatalf("unexpected event kind: %+v", event)
		}
	}
	if primaryCount != 1 || bypassCount != 1 {
		t.Fatalf("want exactly one primary and one bypass, got %d/%d", primaryCount, bypassCount)
	}
}

func TestSnapshotRestorePreservesRolloverState(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-snap", 10, 1000)
	mustCreateVersion(t, g, "rule-v2", "fence-snap", 20, 5000)
	mustActivateVersion(t, g, "rule-v1")
	mustActivateVersion(t, g, "rule-v2")
	mustIngest(t, g, rolloverPoint("dev-snap", []string{"fence-snap"}, true, 2000, 2000, "gps-in"))
	mustIngest(t, g, rolloverPoint("dev-snap", nil, false, 3000, 3000, "gps-out"))

	before := g.EventCount()
	first, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(first) == 0 {
		t.Fatalf("snapshot must not be empty")
	}

	mustCreateVersion(t, g, "rule-v3", "fence-snap", 30, 8000)
	mustActivateVersion(t, g, "rule-v3")
	mustIngest(t, g, rolloverPoint("dev-snap", []string{"fence-snap"}, true, 9000, 9000, "gps-late"))
	if g.EventCount() == before {
		t.Fatalf("mutation before restore must be visible")
	}

	if err := g.Restore(first); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := g.EventCount(); got != before {
		t.Fatalf("event count after restore: want %d, got %d", before, got)
	}
	if versions := g.ListVersions("fence-snap"); len(versions) != 2 {
		t.Fatalf("restore must remove versions created after the snapshot, got %d", len(versions))
	}
	explanation, err := g.ExplainAttribution("dev-snap", "fence-snap", 2500)
	if err != nil {
		t.Fatalf("explain after restore: %v", err)
	}
	if explanation.VersionID != "rule-v1" {
		t.Fatalf("restored attribution must use rule-v1: %+v", explanation)
	}
	replay, err := g.IngestPoint(rolloverPoint("dev-snap", []string{"fence-snap"}, true, 2000, 2000, "gps-in"))
	if err != nil {
		t.Fatalf("duplicate after restore: %v", err)
	}
	if !replay.Duplicate {
		t.Fatalf("restore must rebuild the idempotency index: %+v", replay)
	}
	second, err := g.Snapshot()
	if err != nil {
		t.Fatalf("second snapshot: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("two snapshots of the same state must be byte-identical")
	}
	if err := g.Restore([]byte("{not-a-snapshot")); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for a corrupt payload, got %v", err)
	}
}

func TestEvaluateCrossingFiltersAndSortsEvents(t *testing.T) {
	g := newRollover()
	mustCreateVersion(t, g, "rule-v1", "fence-cross", 10, 1000)
	mustActivateVersion(t, g, "rule-v1")

	mustIngest(t, g, rolloverPoint("dev-cross", []string{"fence-cross"}, true, 2000, 2000, "in-1"))
	mustIngest(t, g, rolloverPoint("dev-cross", nil, false, 4000, 4000, "out-1"))
	mustIngest(t, g, rolloverPoint("dev-cross", []string{"fence-cross"}, true, 6000, 6000, "in-2"))

	events, err := g.EvaluateCrossing("dev-cross", "fence-cross", 3500, 6500)
	if err != nil {
		t.Fatalf("evaluate crossing: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("want only events in range, got %d: %+v", len(events), events)
	}
	if events[0].DeviceTime != 4000 || events[0].Direction != impl.DirectionExit {
		t.Fatalf("first in-range event must be the 4000 exit: %+v", events[0])
	}
	if events[1].DeviceTime != 6000 || events[1].Direction != impl.DirectionEnter {
		t.Fatalf("second in-range event must be the 6000 enter: %+v", events[1])
	}
	if _, err := g.EvaluateCrossing("dev-cross", "fence-cross", 6500, 3500); !errors.Is(err, impl.ErrInvalidPoint) {
		t.Fatalf("want ErrInvalidPoint for an inverted range, got %v", err)
	}
}
