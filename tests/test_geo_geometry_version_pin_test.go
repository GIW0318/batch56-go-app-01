package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-geo-04"
)

func geoRect(originX, originY, size float64) impl.Polygon {
	return impl.Polygon{Points: []impl.Point{
		{X: originX, Y: originY},
		{X: originX + size, Y: originY},
		{X: originX + size, Y: originY + size},
		{X: originX, Y: originY + size},
	}}
}

func geoFence(t *testing.T) (*impl.GeoGeometryVersionPin, time.Time, impl.Verdict) {
	t.Helper()
	validator := impl.NewGeoGeometryVersionPin()
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if _, err := validator.PublishGeometry("f1", "g1", geoRect(0, 0, 10)); err != nil {
		t.Fatalf("PublishGeometry(g1) failed: %v", err)
	}
	if _, err := validator.PinVersion("f1", "g1", base); err != nil {
		t.Fatalf("PinVersion(g1) failed: %v", err)
	}
	if _, err := validator.PublishGeometry("f1", "g2", geoRect(20, 20, 10)); err != nil {
		t.Fatalf("PublishGeometry(g2) failed: %v", err)
	}
	if _, err := validator.PinVersion("f1", "g2", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("PinVersion(g2) failed: %v", err)
	}
	record, err := validator.EvaluateAt("f1", impl.Point{X: 5, Y: 5}, base.Add(time.Hour))
	if err != nil {
		t.Fatalf("EvaluateAt failed: %v", err)
	}
	return validator, base, record
}

func TestPublishGeometryRejectsInvalidInput(t *testing.T) {
	validator := impl.NewGeoGeometryVersionPin()
	if _, err := validator.PublishGeometry("", "g1", geoRect(0, 0, 10)); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("empty fence error = %v, want ErrInvalidVersion", err)
	}
	if _, err := validator.PublishGeometry("f1", "", geoRect(0, 0, 10)); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("empty version error = %v, want ErrInvalidVersion", err)
	}
	short := impl.Polygon{Points: []impl.Point{{X: 0, Y: 0}, {X: 1, Y: 1}}}
	if _, err := validator.PublishGeometry("f1", "g1", short); !errors.Is(err, impl.ErrInvalidShape) {
		t.Fatalf("short shape error = %v, want ErrInvalidShape", err)
	}
	if _, err := validator.PublishGeometry("f1", "g1", geoRect(0, 0, 10)); err != nil {
		t.Fatalf("first publish failed: %v", err)
	}
	if _, err := validator.PublishGeometry("f1", "g1", geoRect(0, 0, 10)); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("duplicate version error = %v, want ErrVersionExists", err)
	}
}

func TestPublishGeometryTakesShapeSnapshot(t *testing.T) {
	validator := impl.NewGeoGeometryVersionPin()
	shape := geoRect(0, 0, 10)
	if _, err := validator.PublishGeometry("f1", "g1", shape); err != nil {
		t.Fatalf("PublishGeometry failed: %v", err)
	}
	shape.Points[0].X = 100
	shape.Points[1].X = 200
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if _, err := validator.PinVersion("f1", "g1", base); err != nil {
		t.Fatalf("PinVersion failed: %v", err)
	}
	record, err := validator.EvaluateAt("f1", impl.Point{X: 5, Y: 5}, base.Add(time.Minute))
	if err != nil {
		t.Fatalf("EvaluateAt failed: %v", err)
	}
	if !record.Inside {
		t.Fatalf("verdict = %+v, want point (5,5) inside the published rectangle", record)
	}
}

func TestPinVersionSetsEffectiveState(t *testing.T) {
	validator := impl.NewGeoGeometryVersionPin()
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if _, err := validator.PublishGeometry("f1", "g1", geoRect(0, 0, 10)); err != nil {
		t.Fatalf("PublishGeometry failed: %v", err)
	}
	pinned, err := validator.PinVersion("f1", "g1", base)
	if err != nil {
		t.Fatalf("PinVersion failed: %v", err)
	}
	if pinned.State != impl.VersionPublished || !pinned.EffectiveAt.Equal(base) {
		t.Fatalf("pinned version = %+v, want published at base time", pinned)
	}
	versions := validator.ListVersions("f1")
	if len(versions) != 1 || versions[0].VersionID != "g1" || versions[0].State != impl.VersionPublished {
		t.Fatalf("versions = %+v, want one published g1", versions)
	}
}

func TestPinVersionRejectsEarlierEffectiveTime(t *testing.T) {
	validator := impl.NewGeoGeometryVersionPin()
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if _, err := validator.PublishGeometry("f1", "g1", geoRect(0, 0, 10)); err != nil {
		t.Fatalf("PublishGeometry(g1) failed: %v", err)
	}
	if _, err := validator.PinVersion("f1", "g1", base); err != nil {
		t.Fatalf("PinVersion(g1) failed: %v", err)
	}
	if _, err := validator.PublishGeometry("f1", "g2", geoRect(20, 20, 10)); err != nil {
		t.Fatalf("PublishGeometry(g2) failed: %v", err)
	}
	if _, err := validator.PinVersion("f1", "g2", base.Add(-time.Hour)); !errors.Is(err, impl.ErrEffectiveOrder) {
		t.Fatalf("earlier effective time error = %v, want ErrEffectiveOrder", err)
	}
	versions := validator.ListVersions("f1")
	if len(versions) != 2 || versions[1].State != impl.VersionDraft {
		t.Fatalf("versions = %+v, want g2 still draft", versions)
	}
}

func TestEvaluateAtRequiresActiveVersion(t *testing.T) {
	validator := impl.NewGeoGeometryVersionPin()
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if _, err := validator.PublishGeometry("f1", "g1", geoRect(0, 0, 10)); err != nil {
		t.Fatalf("PublishGeometry failed: %v", err)
	}
	if _, err := validator.EvaluateAt("f1", impl.Point{X: 1, Y: 1}, base); !errors.Is(err, impl.ErrNoActiveVersion) {
		t.Fatalf("unpinned fence error = %v, want ErrNoActiveVersion", err)
	}
	if _, err := validator.EvaluateAt("missing", impl.Point{X: 1, Y: 1}, base); !errors.Is(err, impl.ErrFenceNotFound) {
		t.Fatalf("unknown fence error = %v, want ErrFenceNotFound", err)
	}
}

func TestEvaluateBeforeSwitchPinsOldVersion(t *testing.T) {
	validator, base, _ := geoFence(t)
	record, err := validator.EvaluateAt("f1", impl.Point{X: 5, Y: 5}, base.Add(2*time.Hour-time.Millisecond))
	if err != nil {
		t.Fatalf("EvaluateAt before switch failed: %v", err)
	}
	if record.VersionID != "g1" || !record.Inside || record.Replayed {
		t.Fatalf("verdict = %+v, want g1 inside not replayed", record)
	}
}

func TestEvaluateAfterSwitchPinsNewVersion(t *testing.T) {
	validator, base, _ := geoFence(t)
	record, err := validator.EvaluateAt("f1", impl.Point{X: 5, Y: 5}, base.Add(2*time.Hour+time.Millisecond))
	if err != nil {
		t.Fatalf("EvaluateAt after switch failed: %v", err)
	}
	if record.VersionID != "g2" || record.Inside {
		t.Fatalf("verdict = %+v, want g2 outside", record)
	}
}

func TestGetPinnedVerdictReturnsVersion(t *testing.T) {
	validator, base, record := geoFence(t)
	stored, ok := validator.GetPinnedVerdict(record.RecordID)
	if !ok {
		t.Fatalf("GetPinnedVerdict(%q) not found", record.RecordID)
	}
	if stored.VersionID != "g1" || !stored.Inside || !stored.EvaluatedAt.Equal(base.Add(time.Hour)) {
		t.Fatalf("stored verdict = %+v, want g1 inside at the original instant", stored)
	}
	if _, ok := validator.GetPinnedVerdict("rec-missing"); ok {
		t.Fatalf("unknown record was found")
	}
}

func TestPinCountsPerVersion(t *testing.T) {
	validator, base, _ := geoFence(t)
	if _, err := validator.EvaluateAt("f1", impl.Point{X: 6, Y: 6}, base.Add(time.Hour)); err != nil {
		t.Fatalf("second EvaluateAt failed: %v", err)
	}
	if _, err := validator.EvaluateAt("f1", impl.Point{X: 25, Y: 25}, base.Add(3*time.Hour)); err != nil {
		t.Fatalf("third EvaluateAt failed: %v", err)
	}
	if got := validator.VersionPinCount("f1", "g1"); got != 2 {
		t.Fatalf("g1 pin count = %d, want 2", got)
	}
	if got := validator.VersionPinCount("f1", "g2"); got != 1 {
		t.Fatalf("g2 pin count = %d, want 1", got)
	}
	if got := validator.RecordCount("f1"); got != 3 {
		t.Fatalf("record count = %d, want 3", got)
	}
	explanation := validator.ExplainVersion("f1", "g1")
	if explanation.PinnedCount != 2 || explanation.State != impl.VersionSuperseded || explanation.SupersededBy != "g2" {
		t.Fatalf("explanation = %+v, want superseded by g2 with 2 pins", explanation)
	}
}

func TestRetiredVersionIsReadOnlyButHistorical(t *testing.T) {
	validator, base, _ := geoFence(t)
	if err := validator.RetireVersion("f1", "g1"); err != nil {
		t.Fatalf("RetireVersion(g1) failed: %v", err)
	}
	explanation := validator.ExplainVersion("f1", "g1")
	if explanation.State != impl.VersionRetired {
		t.Fatalf("state = %q, want retired", explanation.State)
	}
	if _, err := validator.PinVersion("f1", "g1", base.Add(4*time.Hour)); !errors.Is(err, impl.ErrVersionRetired) {
		t.Fatalf("pin retired version error = %v, want ErrVersionRetired", err)
	}
	record, err := validator.EvaluateAt("f1", impl.Point{X: 5, Y: 5}, base.Add(time.Hour))
	if err != nil {
		t.Fatalf("historical EvaluateAt failed: %v", err)
	}
	if record.VersionID != "g1" || !record.Inside {
		t.Fatalf("historical verdict = %+v, want g1 inside", record)
	}
}

func TestRetireActiveVersionRejected(t *testing.T) {
	validator, _, _ := geoFence(t)
	if err := validator.RetireVersion("f1", "g2"); !errors.Is(err, impl.ErrVersionActive) {
		t.Fatalf("retire active version error = %v, want ErrVersionActive", err)
	}
}

func TestReplayUsesOriginVersion(t *testing.T) {
	validator, _, record := geoFence(t)
	replayAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	replayed, err := validator.ReplayHistorical("f1", record.RecordID, replayAt)
	if err != nil {
		t.Fatalf("ReplayHistorical failed: %v", err)
	}
	if replayed.VersionID != "g1" || !replayed.Inside {
		t.Fatalf("replayed verdict = %+v, want g1 inside", replayed)
	}
	if !replayed.Replayed || !replayed.ReplayAt.Equal(replayAt) {
		t.Fatalf("replay markers = %+v, want replayed at %v", replayed, replayAt)
	}
	stored, ok := validator.GetPinnedVerdict(record.RecordID)
	if !ok || !stored.Replayed {
		t.Fatalf("stored verdict = %+v/%v, want replayed marker", stored, ok)
	}
}

func TestReplayRejectsUnknownAndInvertedTime(t *testing.T) {
	validator, base, record := geoFence(t)
	if _, err := validator.ReplayHistorical("f1", "rec-missing", base.Add(5*time.Hour)); !errors.Is(err, impl.ErrRecordNotFound) {
		t.Fatalf("unknown replay error = %v, want ErrRecordNotFound", err)
	}
	if _, err := validator.ReplayHistorical("f1", record.RecordID, base.Add(30*time.Minute)); !errors.Is(err, impl.ErrInvalidReplay) {
		t.Fatalf("inverted replay error = %v, want ErrInvalidReplay", err)
	}
}

func TestListVersionsAndActiveSelection(t *testing.T) {
	validator, base, _ := geoFence(t)
	versions := validator.ListVersions("f1")
	if len(versions) != 2 || versions[0].VersionID != "g1" || versions[1].VersionID != "g2" {
		t.Fatalf("versions = %+v, want g1 then g2", versions)
	}
	active, err := validator.ActiveVersion("f1", base.Add(time.Hour))
	if err != nil || active != "g1" {
		t.Fatalf("ActiveVersion at +1h = %q/%v, want g1", active, err)
	}
	active, err = validator.ActiveVersion("f1", base.Add(3*time.Hour))
	if err != nil || active != "g2" {
		t.Fatalf("ActiveVersion at +3h = %q/%v, want g2", active, err)
	}
}

func TestConcurrentEvaluatePinsSingleVersion(t *testing.T) {
	validator, base, _ := geoFence(t)
	const workers = 16
	var wg sync.WaitGroup
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			record, err := validator.EvaluateAt("f1", impl.Point{X: 25, Y: 25}, base.Add(3*time.Hour))
			if err != nil {
				errs <- err
				return
			}
			ids <- record.RecordID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent EvaluateAt failed: %v", err)
	}
	seen := make(map[string]bool)
	for id := range ids {
		if id == "" || seen[id] {
			t.Fatalf("record id %q is empty or duplicated", id)
		}
		seen[id] = true
	}
	if got := validator.RecordCount("f1"); got != workers+1 {
		t.Fatalf("record count = %d, want %d", got, workers+1)
	}
	if got := validator.VersionPinCount("f1", "g2"); got != workers {
		t.Fatalf("g2 pin count = %d, want %d", got, workers)
	}
}

func TestExactSwitchInstantAlwaysUsesNewVersion(t *testing.T) {
	validator, base, _ := geoFence(t)
	switchAt := base.Add(2 * time.Hour)
	for i := 0; i < 10; i++ {
		record, err := validator.EvaluateAt("f1", impl.Point{X: 25, Y: 25}, switchAt)
		if err != nil {
			t.Fatalf("EvaluateAt at switch failed: %v", err)
		}
		if record.VersionID != "g2" || !record.Inside {
			t.Fatalf("verdict at switch = %+v, want g2 inside", record)
		}
	}
	record, err := validator.EvaluateAt("f1", impl.Point{X: 25, Y: 25}, switchAt.Add(-time.Nanosecond))
	if err != nil {
		t.Fatalf("EvaluateAt before switch failed: %v", err)
	}
	if record.VersionID != "g1" || record.Inside {
		t.Fatalf("verdict before switch = %+v, want g1 outside", record)
	}
}

func TestReturnedVersionsCannotMutateStoredGeometry(t *testing.T) {
	validator := impl.NewGeoGeometryVersionPin()
	shape := geoRect(0, 0, 10)
	published, err := validator.PublishGeometry("f1", "g1", shape)
	if err != nil {
		t.Fatalf("PublishGeometry failed: %v", err)
	}
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if _, err := validator.PinVersion("f1", "g1", base); err != nil {
		t.Fatalf("PinVersion failed: %v", err)
	}
	published.Shape.Points[0].X = 100
	versions := validator.ListVersions("f1")
	versions[0].Shape.Points[0].X = 200
	record, err := validator.EvaluateAt("f1", impl.Point{X: 5, Y: 5}, base.Add(time.Minute))
	if err != nil {
		t.Fatalf("EvaluateAt failed: %v", err)
	}
	if !record.Inside {
		t.Fatalf("stored geometry changed through returned value: %+v", record)
	}
}

func TestRetiredHistoricalRecordRemainsReplayable(t *testing.T) {
	validator, _, record := geoFence(t)
	if err := validator.RetireVersion("f1", "g1"); err != nil {
		t.Fatalf("RetireVersion failed: %v", err)
	}
	replayAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	replayed, err := validator.ReplayHistorical("f1", record.RecordID, replayAt)
	if err != nil {
		t.Fatalf("ReplayHistorical failed after retirement: %v", err)
	}
	if replayed.VersionID != "g1" || !replayed.Inside {
		t.Fatalf("retired replay = %+v, want g1 inside", replayed)
	}
	stored, ok := validator.GetPinnedVerdict(record.RecordID)
	if !ok || stored.VersionID != "g1" || !stored.Replayed {
		t.Fatalf("stored retired replay = %+v/%v", stored, ok)
	}
}

func TestThreeSegmentVersionReconciliation(t *testing.T) {
	validator := impl.NewGeoGeometryVersionPin()
	g1At := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	g2At := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	g3At := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	replayAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	versions := []struct {
		id     string
		at     time.Time
		origin float64
	}{
		{id: "g1", at: g1At, origin: 0},
		{id: "g2", at: g2At, origin: 20},
		{id: "g3", at: g3At, origin: 0},
	}
	for _, version := range versions {
		if _, err := validator.PublishGeometry("f1", version.id, geoRect(version.origin, version.origin, 10)); err != nil {
			t.Fatalf("PublishGeometry(%s) failed: %v", version.id, err)
		}
		if _, err := validator.PinVersion("f1", version.id, version.at); err != nil {
			t.Fatalf("PinVersion(%s) failed: %v", version.id, err)
		}
	}

	judgements := []struct {
		at       time.Time
		version  string
		expected bool
	}{
		{at: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC), version: "g1", expected: true},
		{at: time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC), version: "g2", expected: false},
		{at: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC), version: "g3", expected: true},
	}
	for _, judgement := range judgements {
		record, err := validator.EvaluateAt("f1", impl.Point{X: 5, Y: 5}, judgement.at)
		if err != nil {
			t.Fatalf("EvaluateAt(%v) failed: %v", judgement.at, err)
		}
		if record.VersionID != judgement.version || record.Inside != judgement.expected {
			t.Fatalf("record at %v = %+v, want version %s/%v", judgement.at, record, judgement.version, judgement.expected)
		}
		replayed, err := validator.ReplayHistorical("f1", record.RecordID, replayAt)
		if err != nil {
			t.Fatalf("ReplayHistorical(%s) failed: %v", record.RecordID, err)
		}
		if replayed.VersionID != judgement.version || replayed.Inside != judgement.expected {
			t.Fatalf("replay at %v = %+v, want version %s/%v", judgement.at, replayed, judgement.version, judgement.expected)
		}
		t.Logf("%s | %s | %s | %t | %s", record.RecordID, judgement.at.Format(time.RFC3339), replayAt.Format(time.RFC3339), replayed.Inside, replayed.VersionID)
	}
}
