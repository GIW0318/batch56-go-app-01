package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-calendar-02"
)

const week int64 = 7 * 86400

func mustRegistry(t *testing.T) *impl.CalendarSeriesExceptionRegistry {
	t.Helper()
	return impl.NewCalendarSeriesExceptionRegistry()
}

func mustSeries(t *testing.T, r *impl.CalendarSeriesExceptionRegistry, seriesID string, startAt int64, intervalDays int, endAt int64) impl.Series {
	t.Helper()
	s, err := r.CreateSeries(seriesID, startAt, intervalDays, endAt)
	if err != nil {
		t.Fatalf("create %s: %v", seriesID, err)
	}
	return s
}

func mustMaterialize(t *testing.T, r *impl.CalendarSeriesExceptionRegistry, seriesID string, until int64, want int) {
	t.Helper()
	got, err := r.MaterializeOccurrences(seriesID, until)
	if err != nil {
		t.Fatalf("materialize %s: %v", seriesID, err)
	}
	if got != want {
		t.Fatalf("materialize %s created %d, want %d", seriesID, got, want)
	}
}

func mustOccurrence(t *testing.T, r *impl.CalendarSeriesExceptionRegistry, seriesID string, originalAt int64) impl.Occurrence {
	t.Helper()
	occ, err := r.ResolveOccurrence(seriesID, originalAt)
	if err != nil {
		t.Fatalf("resolve %s@%d: %v", seriesID, originalAt, err)
	}
	return occ
}

func TestCreateSeriesRejectsInvalidInterval(t *testing.T) {
	r := mustRegistry(t)
	if _, err := r.CreateSeries("", 1000, 7, 0); !errors.Is(err, impl.ErrInvalidSeries) {
		t.Fatalf("want ErrInvalidSeries for empty id, got %v", err)
	}
	if _, err := r.CreateSeries("s-1", 0, 7, 0); !errors.Is(err, impl.ErrInvalidSeries) {
		t.Fatalf("want ErrInvalidSeries for zero start, got %v", err)
	}
	if _, err := r.CreateSeries("s-1", 1000, 0, 0); !errors.Is(err, impl.ErrInvalidSeries) {
		t.Fatalf("want ErrInvalidSeries for zero interval, got %v", err)
	}
	if _, err := r.CreateSeries("s-1", 1000, 7, 500); !errors.Is(err, impl.ErrInvalidSeries) {
		t.Fatalf("want ErrInvalidSeries for end before start, got %v", err)
	}
	if got := r.SeriesCount(); got != 0 {
		t.Fatalf("invalid series must not be stored, got %d", got)
	}
}

func TestCreateSeriesRejectsDuplicate(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	if _, err := r.CreateSeries("s-1", 2000, 1, 0); !errors.Is(err, impl.ErrSeriesExists) {
		t.Fatalf("want ErrSeriesExists, got %v", err)
	}
	if got := r.SeriesCount(); got != 1 {
		t.Fatalf("want 1 series, got %d", got)
	}
	s, err := r.Series("s-1")
	if err != nil {
		t.Fatalf("series lookup: %v", err)
	}
	if s.StartAt != 1000 || s.IntervalDays != 7 || s.Status != impl.SeriesActive || s.TruncatedAt != 0 {
		t.Fatalf("series = %+v", s)
	}
	if _, err := r.Series("missing"); !errors.Is(err, impl.ErrSeriesUnknown) {
		t.Fatalf("want ErrSeriesUnknown, got %v", err)
	}
}

func TestMaterializeOccurrencesWeeklyGrid(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+3*week, 4)
	list := r.ListOccurrences("s-1")
	if len(list) != 4 {
		t.Fatalf("want 4 occurrences, got %d", len(list))
	}
	for i, occ := range list {
		want := 1000 + int64(i)*week
		if occ.OriginalAt != want || occ.CurrentAt != want || occ.Status != impl.OccurrenceMaterialized {
			t.Fatalf("occurrence %d = %+v, want original %d", i, occ, want)
		}
		if occ.SeriesID != "s-1" || occ.ExceptionVersion != 0 {
			t.Fatalf("occurrence %d = %+v", i, occ)
		}
	}
}

func TestMaterializeIsIdempotent(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+3*week, 4)
	mustMaterialize(t, r, "s-1", 1000+3*week, 0)
	mustMaterialize(t, r, "s-1", 1000+2*week, 0)
	if got := len(r.ListOccurrences("s-1")); got != 4 {
		t.Fatalf("want 4 occurrences, got %d", got)
	}
}

func TestMaterializeHonorsSeriesEnd(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 1000+2*week)
	mustMaterialize(t, r, "s-1", 1000+9*week, 3)
	list := r.ListOccurrences("s-1")
	if len(list) != 3 || list[2].OriginalAt != 1000+2*week {
		t.Fatalf("occurrences = %+v", list)
	}
}

func TestRescheduleMovesOnlyOneOccurrence(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+2*week, 3)
	rec, err := r.AddException("s-1", 1000+week, impl.ExceptionReschedule, 1000+week+86400, "conflict")
	if err != nil {
		t.Fatalf("reschedule: %v", err)
	}
	if rec.Version != 1 || rec.Kind != impl.ExceptionReschedule || rec.NewAt != 1000+week+86400 {
		t.Fatalf("record = %+v", rec)
	}
	list := r.ListOccurrences("s-1")
	if len(list) != 3 {
		t.Fatalf("want 3 occurrences, got %d", len(list))
	}
	if list[0].OriginalAt != 1000 || list[0].CurrentAt != 1000 || list[0].Status != impl.OccurrenceMaterialized {
		t.Fatalf("first occurrence changed: %+v", list[0])
	}
	if list[1].OriginalAt != 1000+week || list[1].CurrentAt != 1000+week+86400 || list[1].Status != impl.OccurrenceRescheduled || list[1].ExceptionVersion != 1 {
		t.Fatalf("second occurrence = %+v", list[1])
	}
	if list[2].OriginalAt != 1000+2*week || list[2].CurrentAt != 1000+2*week {
		t.Fatalf("third occurrence changed: %+v", list[2])
	}
	s, err := r.Series("s-1")
	if err != nil {
		t.Fatalf("series: %v", err)
	}
	if s.StartAt != 1000 || s.IntervalDays != 7 || s.EndAt != 0 {
		t.Fatalf("series rule must stay unchanged: %+v", s)
	}
}

func TestAddExceptionReplacesByVersion(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+2*week, 3)
	if _, err := r.AddException("s-1", 1000+week, impl.ExceptionReschedule, 1000+week+3600, "first"); err != nil {
		t.Fatalf("first exception: %v", err)
	}
	second, err := r.AddException("s-1", 1000+week, impl.ExceptionReschedule, 1000+week+7200, "second")
	if err != nil {
		t.Fatalf("second exception: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("want version 2, got %d", second.Version)
	}
	if got := r.ExceptionCount("s-1"); got != 1 {
		t.Fatalf("want 1 exception record, got %d", got)
	}
	occ := mustOccurrence(t, r, "s-1", 1000+week)
	if occ.CurrentAt != 1000+week+7200 || occ.ExceptionVersion != 2 {
		t.Fatalf("occurrence = %+v", occ)
	}
	if got := len(r.ListOccurrences("s-1")); got != 3 {
		t.Fatalf("replacement must not add a second slot, got %d", got)
	}
	explained, err := r.ExplainException("s-1", 1000+week)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if explained.Version != 2 || explained.NewAt != 1000+week+7200 || explained.Reason != "second" {
		t.Fatalf("explained = %+v", explained)
	}
}

func TestCancelOccurrenceMarksCancelled(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+2*week, 3)
	if _, err := r.ResolveOccurrence("s-1", 999); !errors.Is(err, impl.ErrOccurrenceUnknown) {
		t.Fatalf("want ErrOccurrenceUnknown, got %v", err)
	}
	if _, err := r.ExplainException("s-1", 1000); !errors.Is(err, impl.ErrNoException) {
		t.Fatalf("want ErrNoException, got %v", err)
	}
	rec, err := r.CancelOccurrence("s-1", 1000+week, "holiday")
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if rec.Kind != impl.ExceptionCancel || rec.NewAt != 0 || rec.Version != 1 {
		t.Fatalf("record = %+v", rec)
	}
	occ := mustOccurrence(t, r, "s-1", 1000+week)
	if occ.Status != impl.OccurrenceCancelled || occ.CurrentAt != 1000+week {
		t.Fatalf("occurrence = %+v", occ)
	}
	if got := len(r.ListOccurrences("s-1")); got != 3 {
		t.Fatalf("cancel must keep the slot, got %d", got)
	}
	if rec.Reason != "holiday" {
		t.Fatalf("reason = %s", rec.Reason)
	}
	explained, err := r.ExplainException("s-1", 1000+week)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if explained.SeriesID != "s-1" || explained.OriginalAt != 1000+week || explained.Reason != "holiday" {
		t.Fatalf("explained = %+v", explained)
	}
	found, ok := r.OccurrenceAt("s-1", 1000+week)
	if !ok || found.Status != impl.OccurrenceCancelled {
		t.Fatalf("OccurrenceAt = %+v ok=%v", found, ok)
	}
}

func TestRematerializeKeepsCancelled(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+2*week, 3)
	if _, err := r.CancelOccurrence("s-1", 1000+week, "holiday"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	mustMaterialize(t, r, "s-1", 1000+2*week, 0)
	occ := mustOccurrence(t, r, "s-1", 1000+week)
	if occ.Status != impl.OccurrenceCancelled {
		t.Fatalf("cancelled occurrence revived: %+v", occ)
	}
}

func TestAddExceptionRejectsUnknownOccurrence(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+week, 2)
	if _, err := r.AddException("s-1", 1500, impl.ExceptionReschedule, 2000, "off-grid"); !errors.Is(err, impl.ErrOccurrenceUnknown) {
		t.Fatalf("want ErrOccurrenceUnknown for off-grid time, got %v", err)
	}
	if _, err := r.AddException("s-1", 1000+2*week, impl.ExceptionReschedule, 2000, "not yet"); !errors.Is(err, impl.ErrOccurrenceUnknown) {
		t.Fatalf("want ErrOccurrenceUnknown for un-materialized time, got %v", err)
	}
	if _, err := r.AddException("missing", 1000, impl.ExceptionReschedule, 2000, "no series"); !errors.Is(err, impl.ErrSeriesUnknown) {
		t.Fatalf("want ErrSeriesUnknown, got %v", err)
	}
	if got := r.ExceptionCount("s-1"); got != 0 {
		t.Fatalf("want 0 exceptions, got %d", got)
	}
}

func TestAddExceptionValidatesKind(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000, 1)
	if _, err := r.AddException("s-1", 1000, "move", 2000, "bad kind"); !errors.Is(err, impl.ErrInvalidException) {
		t.Fatalf("want ErrInvalidException for unknown kind, got %v", err)
	}
	if _, err := r.AddException("s-1", 1000, impl.ExceptionReschedule, 0, "no target"); !errors.Is(err, impl.ErrInvalidException) {
		t.Fatalf("want ErrInvalidException for missing new time, got %v", err)
	}
	if _, err := r.AddException("s-1", 1000, impl.ExceptionCancel, 2000, "cancel with target"); !errors.Is(err, impl.ErrInvalidException) {
		t.Fatalf("want ErrInvalidException for cancel with target, got %v", err)
	}
	if _, err := r.CancelOccurrence("s-1", 1000, ""); !errors.Is(err, impl.ErrInvalidException) {
		t.Fatalf("want ErrInvalidException for empty reason, got %v", err)
	}
}

func TestTruncateDropsLaterOccurrences(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+3*week, 4)
	if err := r.TruncateSeries("s-1", 1000+week); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	s, err := r.Series("s-1")
	if err != nil {
		t.Fatalf("series: %v", err)
	}
	if s.Status != impl.SeriesTruncated || s.TruncatedAt != 1000+week {
		t.Fatalf("series after truncate = %+v", s)
	}
	list := r.ListOccurrences("s-1")
	if len(list) != 2 || list[0].OriginalAt != 1000 || list[1].OriginalAt != 1000+week {
		t.Fatalf("occurrences after truncate = %+v", list)
	}
	if _, ok := r.OccurrenceAt("s-1", 1000+2*week); ok {
		t.Fatalf("third occurrence must be dropped")
	}
	mustMaterialize(t, r, "s-1", 1000+3*week, 0)
	if got := len(r.ListOccurrences("s-1")); got != 2 {
		t.Fatalf("truncated series must not materialize again, got %d", got)
	}
}

func TestTruncateKeepsMaterializedException(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+3*week, 4)
	if _, err := r.CancelOccurrence("s-1", 1000+3*week, "holiday"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := r.TruncateSeries("s-1", 1000+week); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	list := r.ListOccurrences("s-1")
	if len(list) != 3 {
		t.Fatalf("want 3 occurrences, got %+v", list)
	}
	order := []int64{1000, 1000 + week, 1000 + 3*week}
	for i, want := range order {
		if list[i].OriginalAt != want {
			t.Fatalf("occurrences[%d] = %+v, want %d", i, list[i], want)
		}
	}
	if list[2].Status != impl.OccurrenceCancelled {
		t.Fatalf("exception occurrence must be kept: %+v", list[2])
	}
	if _, ok := r.OccurrenceAt("s-1", 1000+2*week); ok {
		t.Fatalf("plain occurrence after truncate must be dropped")
	}
}

func TestTruncateSeriesValidatesInput(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	mustMaterialize(t, r, "s-1", 1000+2*week, 3)
	if err := r.TruncateSeries("missing", 2000); !errors.Is(err, impl.ErrSeriesUnknown) {
		t.Fatalf("want ErrSeriesUnknown, got %v", err)
	}
	if err := r.TruncateSeries("s-1", 500); !errors.Is(err, impl.ErrInvalidSeries) {
		t.Fatalf("want ErrInvalidSeries for point before start, got %v", err)
	}
	if err := r.TruncateSeries("s-1", 1000+week); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if err := r.TruncateSeries("s-1", 1000); !errors.Is(err, impl.ErrTruncateBackwards) {
		t.Fatalf("want ErrTruncateBackwards, got %v", err)
	}
}

func TestConcurrentMaterializeCreatesEachSlotOnce(t *testing.T) {
	r := mustRegistry(t)
	mustSeries(t, r, "s-1", 1000, 7, 0)
	var mu sync.Mutex
	created := 0
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := r.MaterializeOccurrences("s-1", 1000+7*week)
			if err != nil {
				return
			}
			mu.Lock()
			created += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	if created != 8 {
		t.Fatalf("want 8 created slots in total, got %d", created)
	}
	list := r.ListOccurrences("s-1")
	if len(list) != 8 {
		t.Fatalf("want 8 occurrences, got %d", len(list))
	}
	for i, occ := range list {
		if occ.OriginalAt != 1000+int64(i)*week {
			t.Fatalf("occurrence %d = %+v", i, occ)
		}
	}
}
