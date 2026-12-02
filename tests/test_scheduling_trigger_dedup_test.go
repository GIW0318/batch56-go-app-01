package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-scheduler-05"
)

func mustDedup(t *testing.T) *impl.SchedulingTriggerDedup {
	t.Helper()
	s := impl.NewSchedulingTriggerDedup()
	if s == nil {
		t.Fatalf("NewSchedulingTriggerDedup returned nil")
	}
	return s
}

func mustRegisterPlan(t *testing.T, s *impl.SchedulingTriggerDedup, planID string, ats ...int64) {
	t.Helper()
	if err := s.RegisterPlan(planID, ats); err != nil {
		t.Fatalf("RegisterPlan(%q, %v) failed: %v", planID, ats, err)
	}
}

func mustPointAt(t *testing.T, s *impl.SchedulingTriggerDedup, nominalAt int64) impl.Point {
	t.Helper()
	for _, p := range s.Points() {
		if p.NominalAt == nominalAt {
			return p
		}
	}
	t.Fatalf("no point at nominal moment %d", nominalAt)
	return impl.Point{}
}

func mustPointByID(t *testing.T, s *impl.SchedulingTriggerDedup, id string) impl.Point {
	t.Helper()
	for _, p := range s.Points() {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no point with id %q", id)
	return impl.Point{}
}

func mustClaim(t *testing.T, s *impl.SchedulingTriggerDedup, pointID string) impl.Point {
	t.Helper()
	p, err := s.Claim(pointID)
	if err != nil {
		t.Fatalf("Claim(%q) failed: %v", pointID, err)
	}
	return p
}

func mustComplete(t *testing.T, s *impl.SchedulingTriggerDedup, pointID, result string) impl.Point {
	t.Helper()
	p, err := s.Complete(pointID, result)
	if err != nil {
		t.Fatalf("Complete(%q) failed: %v", pointID, err)
	}
	return p
}

func TestManualTriggerMarksPendingPlannedPoint(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100, 200)
	outcome, err := s.ManualTrigger("nightly", 100, "req-1")
	if err != nil {
		t.Fatalf("ManualTrigger failed: %v", err)
	}
	if outcome.Action != impl.ActionMarked {
		t.Fatalf("action = %q, want %q", outcome.Action, impl.ActionMarked)
	}
	if !outcome.Point.Manual || outcome.Point.RequestKey != "req-1" {
		t.Fatalf("point = %+v, want manual mark with request key req-1", outcome.Point)
	}
	if !outcome.Point.Manual || outcome.Point.Kind != impl.KindPlanned {
		t.Fatalf("point kind = %q, want planned point with a manual mark", outcome.Point.Kind)
	}
	if len(s.Points()) != 2 {
		t.Fatalf("point count = %d, want 2 (no extra point)", len(s.Points()))
	}
}

func TestManualTriggerRaisesQueueOrder(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100, 200)
	if _, err := s.ManualTrigger("nightly", 200, "req-late"); err != nil {
		t.Fatalf("ManualTrigger failed: %v", err)
	}
	points := s.Points()
	if len(points) != 2 {
		t.Fatalf("point count = %d, want 2", len(points))
	}
	if points[0].NominalAt != 200 || !points[0].Manual {
		t.Fatalf("first point = %+v, want the marked 200 moment", points[0])
	}
}

func TestManualTriggerSameRequestKeyReturnsSamePoint(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	first, err := s.ManualTrigger("nightly", 100, "req-dup")
	if err != nil {
		t.Fatalf("first ManualTrigger failed: %v", err)
	}
	second, err := s.ManualTrigger("nightly", 100, "req-dup")
	if err != nil {
		t.Fatalf("second ManualTrigger failed: %v", err)
	}
	if !second.Reused || second.Point.ID != first.Point.ID {
		t.Fatalf("second outcome = %+v, want reuse of %q", second, first.Point.ID)
	}
	if len(s.Points()) != 1 {
		t.Fatalf("point count = %d, want 1", len(s.Points()))
	}
}

func TestManualTriggerOnDonePointOpensManualPoint(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	planned := mustPointAt(t, s, 100)
	mustClaim(t, s, planned.ID)
	mustComplete(t, s, planned.ID, "planned-run")
	outcome, err := s.ManualTrigger("nightly", 100, "req-after-done")
	if err != nil {
		t.Fatalf("ManualTrigger after completion failed: %v", err)
	}
	if outcome.Action != impl.ActionOpened {
		t.Fatalf("action = %q, want %q", outcome.Action, impl.ActionOpened)
	}
	if outcome.Point.Kind != impl.KindManual || outcome.Point.ID == planned.ID {
		t.Fatalf("manual point = %+v, want a new manual identity", outcome.Point)
	}
	original := mustPointByID(t, s, planned.ID)
	if original.State != impl.PointDone || original.Result != "planned-run" {
		t.Fatalf("original point = %+v, want untouched done result", original)
	}
}

func TestManualPointExcludedFromPlannedStats(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	planned := mustPointAt(t, s, 100)
	mustClaim(t, s, planned.ID)
	mustComplete(t, s, planned.ID, "planned-run")
	outcome, err := s.ManualTrigger("nightly", 100, "req-manual")
	if err != nil {
		t.Fatalf("ManualTrigger failed: %v", err)
	}
	mustClaim(t, s, outcome.Point.ID)
	mustComplete(t, s, outcome.Point.ID, "manual-run")
	stats := s.Stats()
	if stats.PlannedPoints != 1 || stats.ManualPoints != 1 {
		t.Fatalf("stats = %+v, want one planned and one manual point", stats)
	}
	if stats.PlannedCompleted != 1 || stats.ManualCompleted != 1 {
		t.Fatalf("stats = %+v, want one planned and one manual completion", stats)
	}
}

func TestManualTriggerOnClaimedPointRejected(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	planned := mustPointAt(t, s, 100)
	mustClaim(t, s, planned.ID)
	if _, err := s.ManualTrigger("nightly", 100, "req-late"); !errors.Is(err, impl.ErrPointInFlight) {
		t.Fatalf("manual trigger on claimed point error = %v, want ErrPointInFlight", err)
	}
}

func TestManualTriggerRejectsEmptyRequestKey(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	if _, err := s.ManualTrigger("nightly", 100, ""); !errors.Is(err, impl.ErrInvalidRequestKey) {
		t.Fatalf("empty request key error = %v, want ErrInvalidRequestKey", err)
	}
}

func TestAttachManualOnDonePointRejected(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	planned := mustPointAt(t, s, 100)
	mustClaim(t, s, planned.ID)
	mustComplete(t, s, planned.ID, "done")
	if _, err := s.AttachManual(planned.ID, "req-late"); !errors.Is(err, impl.ErrPointDone) {
		t.Fatalf("attach on done point error = %v, want ErrPointDone", err)
	}
}

func TestClaimOnlyOnce(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	planned := mustPointAt(t, s, 100)
	claimed := mustClaim(t, s, planned.ID)
	if claimed.State != impl.PointClaimed {
		t.Fatalf("state after claim = %q, want %q", claimed.State, impl.PointClaimed)
	}
	if _, err := s.Claim(planned.ID); !errors.Is(err, impl.ErrPointInFlight) {
		t.Fatalf("second claim error = %v, want ErrPointInFlight", err)
	}
}

func TestCompleteRequiresClaim(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	planned := mustPointAt(t, s, 100)
	if _, err := s.Complete(planned.ID, "early"); !errors.Is(err, impl.ErrPointNotClaimed) {
		t.Fatalf("complete before claim error = %v, want ErrPointNotClaimed", err)
	}
}

func TestCompleteRecordsResultOnce(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	planned := mustPointAt(t, s, 100)
	mustClaim(t, s, planned.ID)
	done := mustComplete(t, s, planned.ID, "report-ok")
	if done.State != impl.PointDone || done.Result != "report-ok" {
		t.Fatalf("completed point = %+v, want done with result report-ok", done)
	}
	if _, err := s.Complete(planned.ID, "again"); !errors.Is(err, impl.ErrPointDone) {
		t.Fatalf("second complete error = %v, want ErrPointDone", err)
	}
}

func TestRequestKeyStableAndDistinct(t *testing.T) {
	s := mustDedup(t)
	first := s.RequestKey("nightly", 100)
	second := s.RequestKey("nightly", 100)
	if first == "" || first != second {
		t.Fatalf("request key = %q then %q, want a stable non-empty key", first, second)
	}
	if other := s.RequestKey("nightly", 200); other == first {
		t.Fatalf("request key for a different moment = %q, want a distinct key", other)
	}
	if other := s.RequestKey("weekly", 100); other == first {
		t.Fatalf("request key for a different plan = %q, want a distinct key", other)
	}
}

func TestSnapshotRestoreKeepsManualMark(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100, 200)
	marked, err := s.ManualTrigger("nightly", 100, "req-snap")
	if err != nil {
		t.Fatalf("ManualTrigger failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := mustDedup(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	points := restored.Points()
	if len(points) != 2 {
		t.Fatalf("restored point count = %d, want 2", len(points))
	}
	again, err := restored.ManualTrigger("nightly", 100, "req-snap")
	if err != nil {
		t.Fatalf("ManualTrigger after restore failed: %v", err)
	}
	if !again.Reused || again.Point.ID != marked.Point.ID {
		t.Fatalf("restored outcome = %+v, want reuse of %q", again, marked.Point.ID)
	}
}

func TestPointsKeepOrderAndState(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100, 200, 300)
	points := s.Points()
	if len(points) != 3 {
		t.Fatalf("point count = %d, want 3", len(points))
	}
	for i, want := range []int64{100, 200, 300} {
		if points[i].NominalAt != want || points[i].State != impl.PointPending {
			t.Fatalf("point %d = %+v, want pending moment %d", i, points[i], want)
		}
	}
	mustClaim(t, s, points[0].ID)
	after := s.Points()
	if after[0].State != impl.PointClaimed {
		t.Fatalf("first point state = %q, want %q", after[0].State, impl.PointClaimed)
	}
	if after[1].State != impl.PointPending || after[2].State != impl.PointPending {
		t.Fatalf("later points = %+v, want still pending", after[1:])
	}
}

func TestConcurrentManualTriggerSameKeySinglePoint(t *testing.T) {
	s := mustDedup(t)
	mustRegisterPlan(t, s, "nightly", 100)
	const workers = 8
	var wg sync.WaitGroup
	ids := make([]string, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			outcome, err := s.ManualTrigger("nightly", 100, "req-race")
			if err != nil {
				errs[idx] = err
				return
			}
			ids[idx] = outcome.Point.ID
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed: %v", i, err)
		}
		if ids[i] != ids[0] {
			t.Fatalf("worker %d got point %q, want %q", i, ids[i], ids[0])
		}
	}
	if len(s.Points()) != 1 {
		t.Fatalf("point count = %d, want 1", len(s.Points()))
	}
}
