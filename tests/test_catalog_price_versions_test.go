package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-catalog-02"
)

var catalogBase = time.Unix(1800000000, 0)

func newQueue(t *testing.T) *impl.PriceEffectiveQueue {
	t.Helper()
	return impl.NewPriceEffectiveQueue()
}

func schedulePrice(t *testing.T, q *impl.PriceEffectiveQueue, skuID string, version int, price int64, from, to time.Time) impl.PriceVersion {
	t.Helper()
	scheduled, err := q.SchedulePrice(skuID, version, price, from, to, catalogBase)
	if err != nil {
		t.Fatalf("SchedulePrice(%s, %d) failed: %v", skuID, version, err)
	}
	return scheduled
}

func publishDue(t *testing.T, q *impl.PriceEffectiveQueue, skuID string, now time.Time) []impl.PriceVersion {
	t.Helper()
	published, err := q.PublishDue(skuID, now)
	if err != nil {
		t.Fatalf("PublishDue(%s) failed: %v", skuID, err)
	}
	return published
}

func TestSchedulePriceRejectsInvalidInput(t *testing.T) {
	q := impl.NewPriceEffectiveQueue()
	t0 := catalogBase
	t2 := catalogBase.Add(2 * time.Hour)
	if _, err := q.SchedulePrice("", 1, 100, t0, t2, t0); !errors.Is(err, impl.ErrInvalidSKU) {
		t.Fatalf("empty sku error = %v, want ErrInvalidSKU", err)
	}
	if _, err := q.SchedulePrice("sku-1", 1, -1, t0, t2, t0); !errors.Is(err, impl.ErrInvalidPrice) {
		t.Fatalf("negative price error = %v, want ErrInvalidPrice", err)
	}
	if _, err := q.SchedulePrice("sku-1", 0, 100, t0, t2, t0); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("zero version error = %v, want ErrVersionOrder", err)
	}
	if _, err := q.SchedulePrice("sku-1", 1, 100, t0, t0, t0); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("empty window error = %v, want ErrInvalidWindow", err)
	}
	if _, err := q.SchedulePrice("sku-1", 1, 100, t0.Add(-time.Hour), t2, t0); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("past window error = %v, want ErrInvalidWindow", err)
	}
}

func TestSchedulePriceRejectsNonMonotonicVersion(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	schedulePrice(t, q, "sku-1", 2, 100, t0, t0.Add(2*time.Hour))
	if _, err := q.SchedulePrice("sku-1", 1, 90, t0.Add(2*time.Hour), t0.Add(4*time.Hour), t0); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("decreasing version error = %v, want ErrVersionOrder", err)
	}
	if _, err := q.SchedulePrice("sku-1", 2, 90, t0.Add(2*time.Hour), t0.Add(4*time.Hour), t0); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("duplicate version error = %v, want ErrVersionExists", err)
	}
}

func TestSchedulePriceRejectsOverlap(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	schedulePrice(t, q, "sku-1", 1, 100, t0, t0.Add(2*time.Hour))
	if _, err := q.SchedulePrice("sku-1", 2, 120, t0.Add(time.Hour), t0.Add(3*time.Hour), t0); !errors.Is(err, impl.ErrWindowOverlap) {
		t.Fatalf("overlap error = %v, want ErrWindowOverlap", err)
	}
}

func TestValidateWindowDetectsOverlap(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	schedulePrice(t, q, "sku-1", 1, 100, t0, t0.Add(2*time.Hour))
	if err := q.ValidateWindow("sku-1", t0.Add(time.Hour), t0.Add(3*time.Hour)); !errors.Is(err, impl.ErrWindowOverlap) {
		t.Fatalf("overlap validation error = %v, want ErrWindowOverlap", err)
	}
	if err := q.ValidateWindow("sku-1", t0.Add(2*time.Hour), t0.Add(3*time.Hour)); err != nil {
		t.Fatalf("adjacent window validation failed: %v", err)
	}
	if err := q.ValidateWindow("sku-1", t0.Add(time.Hour), t0.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("invalid window error = %v, want ErrInvalidWindow", err)
	}
}

func TestPublishDueOnlyPublishesDueVersions(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	schedulePrice(t, q, "sku-1", 1, 100, t0, t0.Add(2*time.Hour))
	schedulePrice(t, q, "sku-1", 2, 150, t0.Add(2*time.Hour), t0.Add(4*time.Hour))
	published := publishDue(t, q, "sku-1", t0.Add(time.Hour))
	if len(published) != 1 || published[0].Version != 1 || published[0].State != impl.PriceEffective {
		t.Fatalf("published = %+v, want version 1 effective", published)
	}
	future, ok := q.VersionAt("sku-1", 2)
	if !ok || future.State != impl.PriceScheduled {
		t.Fatalf("future version = %+v, want scheduled", future)
	}
	effective := q.ListEffective("sku-1", t0.Add(time.Hour))
	if len(effective) != 1 || effective[0].Version != 1 {
		t.Fatalf("effective list = %+v, want version 1", effective)
	}
	scheduled := q.ListScheduled("sku-1", t0.Add(time.Hour))
	if len(scheduled) != 1 || scheduled[0].Version != 2 {
		t.Fatalf("scheduled list = %+v, want version 2", scheduled)
	}
}

func TestPublishDueExpiresPreviousVersion(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t2 := t0.Add(2 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	schedulePrice(t, q, "sku-1", 2, 150, t2, t0.Add(4*time.Hour))
	publishDue(t, q, "sku-1", t0.Add(time.Hour))
	published := publishDue(t, q, "sku-1", t2)
	if len(published) != 1 || published[0].Version != 2 || published[0].State != impl.PriceEffective {
		t.Fatalf("published at t2 = %+v, want version 2 effective", published)
	}
	old, ok := q.VersionAt("sku-1", 1)
	if !ok || old.State != impl.PriceExpired {
		t.Fatalf("old version = %+v, want expired", old)
	}
	current, ok := q.VersionAt("sku-1", 2)
	if !ok || current.State != impl.PriceEffective {
		t.Fatalf("current version = %+v, want effective", current)
	}
}

func TestCancelScheduledKeepsCurrentPrice(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t2 := t0.Add(2 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	schedulePrice(t, q, "sku-1", 2, 150, t2, t0.Add(4*time.Hour))
	publishDue(t, q, "sku-1", t0.Add(time.Hour))
	cancelled, err := q.CancelScheduled("sku-1", 2)
	if err != nil {
		t.Fatalf("CancelScheduled failed: %v", err)
	}
	if cancelled.State != impl.PriceCancelled || cancelled.Version != 2 {
		t.Fatalf("cancelled version = %+v, want version 2 cancelled", cancelled)
	}
	current, err := q.ResolveAt("sku-1", t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("ResolveAt failed: %v", err)
	}
	if current.Version != 1 || current.Price != 100 {
		t.Fatalf("current price = %+v, want version 1 at 100", current)
	}
	if got := q.ListEffective("sku-1", t0.Add(time.Hour)); len(got) != 1 {
		t.Fatalf("effective count = %d, want 1", len(got))
	}
	if _, err := q.ResolveAt("sku-1", t0.Add(3*time.Hour)); !errors.Is(err, impl.ErrNoEffectivePrice) {
		t.Fatalf("resolve cancelled window error = %v, want ErrNoEffectivePrice", err)
	}
}

func TestCancelScheduledRejectsEffectiveAndUnknown(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t2 := t0.Add(2 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	publishDue(t, q, "sku-1", t0.Add(time.Hour))
	if _, err := q.CancelScheduled("sku-1", 1); !errors.Is(err, impl.ErrVersionEffective) {
		t.Fatalf("cancel effective error = %v, want ErrVersionEffective", err)
	}
	if _, err := q.CancelScheduled("sku-1", 9); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("cancel unknown error = %v, want ErrVersionNotFound", err)
	}
	schedulePrice(t, q, "sku-1", 2, 150, t2, t0.Add(4*time.Hour))
	if _, err := q.CancelScheduled("sku-1", 2); err != nil {
		t.Fatalf("cancel scheduled failed: %v", err)
	}
	if _, err := q.CancelScheduled("sku-1", 2); !errors.Is(err, impl.ErrVersionNotScheduled) {
		t.Fatalf("repeated cancel error = %v, want ErrVersionNotScheduled", err)
	}
}

func TestResolveAtBoundaryIsLeftClosedRightOpen(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t2 := t0.Add(2 * time.Hour)
	t4 := t0.Add(4 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	schedulePrice(t, q, "sku-1", 2, 150, t2, t4)
	publishDue(t, q, "sku-1", t2)
	cases := []struct {
		at      time.Time
		version int
	}{
		{at: t0, version: 1},
		{at: t2.Add(-time.Nanosecond), version: 1},
		{at: t2, version: 2},
		{at: t4.Add(-time.Nanosecond), version: 2},
	}
	for _, tc := range cases {
		version, err := q.ResolveAt("sku-1", tc.at)
		if err != nil {
			t.Fatalf("ResolveAt(%v) failed: %v", tc.at, err)
		}
		if version.Version != tc.version {
			t.Fatalf("ResolveAt(%v) version = %d, want %d", tc.at, version.Version, tc.version)
		}
	}
	if _, err := q.ResolveAt("sku-1", t4); !errors.Is(err, impl.ErrNoEffectivePrice) {
		t.Fatalf("resolve at right edge error = %v, want ErrNoEffectivePrice", err)
	}
	if _, err := q.ResolveAt("sku-1", t0.Add(-time.Nanosecond)); !errors.Is(err, impl.ErrNoEffectivePrice) {
		t.Fatalf("resolve before left edge error = %v, want ErrNoEffectivePrice", err)
	}
}

func TestSnapshotForOrderFreezesPrice(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)
	t3 := t0.Add(3 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	publishDue(t, q, "sku-1", t0)
	snapshot, err := q.SnapshotForOrder("order-1", "sku-1", t1)
	if err != nil {
		t.Fatalf("SnapshotForOrder failed: %v", err)
	}
	if snapshot.Version != 1 || snapshot.Price != 100 || snapshot.SKUID != "sku-1" {
		t.Fatalf("snapshot = %+v, want version 1 at 100", snapshot)
	}
	schedulePrice(t, q, "sku-1", 2, 200, t2, t0.Add(4*time.Hour))
	publishDue(t, q, "sku-1", t2)
	current, err := q.ResolveAt("sku-1", t3)
	if err != nil {
		t.Fatalf("ResolveAt(t3) failed: %v", err)
	}
	if current.Version != 2 || current.Price != 200 {
		t.Fatalf("current price at t3 = %+v, want version 2 at 200", current)
	}
	stored, ok := q.OrderSnapshot("order-1")
	if !ok {
		t.Fatalf("order snapshot missing after repricing")
	}
	if stored.Version != 1 || stored.Price != 100 {
		t.Fatalf("stored snapshot = %+v, want unchanged version 1 at 100", stored)
	}
}

func TestSnapshotForOrderIsIdempotent(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	publishDue(t, q, "sku-1", t0)
	first, err := q.SnapshotForOrder("order-1", "sku-1", t1)
	if err != nil {
		t.Fatalf("first SnapshotForOrder failed: %v", err)
	}
	schedulePrice(t, q, "sku-1", 2, 200, t2, t0.Add(4*time.Hour))
	second, err := q.SnapshotForOrder("order-1", "sku-1", t0.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("repeated SnapshotForOrder failed: %v", err)
	}
	if second.Version != first.Version || second.Price != first.Price {
		t.Fatalf("repeated snapshot = %+v, want unchanged %+v", second, first)
	}
}

func TestSnapshotForOrderRejectsMissingPrice(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	if _, err := q.SnapshotForOrder("", "sku-1", t0); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("empty order error = %v, want ErrInvalidOrder", err)
	}
	if _, err := q.SnapshotForOrder("order-1", "sku-1", t0); !errors.Is(err, impl.ErrNoEffectivePrice) {
		t.Fatalf("order without price error = %v, want ErrNoEffectivePrice", err)
	}
	schedulePrice(t, q, "sku-1", 1, 100, t0, t0.Add(2*time.Hour))
	if _, err := q.SnapshotForOrder("order-2", "sku-1", t0.Add(3*time.Hour)); !errors.Is(err, impl.ErrNoEffectivePrice) {
		t.Fatalf("order after window error = %v, want ErrNoEffectivePrice", err)
	}
}

func TestCompareVersionsReportsDifferences(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t2 := t0.Add(2 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	schedulePrice(t, q, "sku-1", 2, 150, t2, t0.Add(4*time.Hour))
	diff, err := q.CompareVersions("sku-1", 1, 2)
	if err != nil {
		t.Fatalf("CompareVersions failed: %v", err)
	}
	if diff.PriceA != 100 || diff.PriceB != 150 || !diff.PriceChanged || !diff.FromChanged || !diff.ToChanged {
		t.Fatalf("diff = %+v, want price and window changes", diff)
	}
	same, err := q.CompareVersions("sku-1", 1, 1)
	if err != nil {
		t.Fatalf("self CompareVersions failed: %v", err)
	}
	if same.PriceChanged || same.FromChanged || same.ToChanged {
		t.Fatalf("self diff = %+v, want no changes", same)
	}
	if _, err := q.CompareVersions("sku-1", 1, 9); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unknown version error = %v, want ErrVersionNotFound", err)
	}
}

func TestListScheduledAndVersionLookup(t *testing.T) {
	q := newQueue(t)
	t0 := catalogBase
	t2 := t0.Add(2 * time.Hour)
	schedulePrice(t, q, "sku-1", 1, 100, t0, t2)
	schedulePrice(t, q, "sku-1", 2, 150, t2, t0.Add(4*time.Hour))
	scheduled := q.ListScheduled("sku-1", t0)
	if len(scheduled) != 2 || scheduled[0].Version != 1 || scheduled[1].Version != 2 {
		t.Fatalf("scheduled list = %+v, want versions 1 and 2", scheduled)
	}
	version, ok := q.VersionAt("sku-1", 2)
	if !ok || version.Price != 150 {
		t.Fatalf("version 2 = %+v, want price 150", version)
	}
	if _, ok := q.VersionAt("sku-1", 9); ok {
		t.Fatalf("unknown version unexpectedly found")
	}
	publishDue(t, q, "sku-1", t2)
	if got := q.ListScheduled("sku-1", t2); len(got) != 0 {
		t.Fatalf("scheduled after publish = %+v, want none", got)
	}
	effective := q.ListEffective("sku-1", t2)
	if len(effective) != 1 || effective[0].Version != 2 {
		t.Fatalf("effective after publish = %+v, want version 2", effective)
	}
}

func TestConcurrentPublishDueSerializes(t *testing.T) {
	q := newQueue(t)
	const versions = 10
	for i := 1; i <= versions; i++ {
		from := catalogBase.Add(time.Duration(i) * time.Hour)
		to := from.Add(time.Hour)
		schedulePrice(t, q, "sku-1", i, int64(100+i), from, to)
	}
	now := catalogBase.Add(time.Duration(versions+1) * time.Hour)
	results := make(chan []impl.PriceVersion, versions)
	errs := make(chan error, versions)
	var wg sync.WaitGroup
	for i := 0; i < versions; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			published, err := q.PublishDue("sku-1", now)
			if err != nil {
				errs <- err
				return
			}
			results <- published
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent PublishDue failed: %v", err)
	}
	seen := map[int]int{}
	for published := range results {
		last := 0
		for _, version := range published {
			if version.Version <= last {
				t.Fatalf("published versions not ascending: %+v", published)
			}
			last = version.Version
			seen[version.Version]++
		}
	}
	if len(seen) != versions {
		t.Fatalf("published distinct versions = %d, want %d: %v", len(seen), versions, seen)
	}
	for i := 1; i <= versions; i++ {
		if seen[i] != 1 {
			t.Fatalf("version %d published %d times, want 1", i, seen[i])
		}
		version, ok := q.VersionAt("sku-1", i)
		if !ok || version.State != impl.PriceExpired {
			t.Fatalf("version %d = %+v, want expired", i, version)
		}
	}
	if got := q.ListEffective("sku-1", now); len(got) != 0 {
		t.Fatalf("effective versions = %+v, want none after all windows closed", got)
	}
}
