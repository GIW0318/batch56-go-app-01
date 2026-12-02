package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-survey-05"
)

func mustOpenSurvey(t *testing.T, l *impl.SurveyBackfillWindowLedger, surveyID string) impl.SurveyWindow {
	t.Helper()
	window, err := l.OpenSurvey(surveyID)
	if err != nil {
		t.Fatalf("OpenSurvey(%q) failed: %v", surveyID, err)
	}
	return window
}

func mustCloseIntake(t *testing.T, l *impl.SurveyBackfillWindowLedger, surveyID string, at int64) impl.SurveyWindow {
	t.Helper()
	window, err := l.CloseIntake(surveyID, at)
	if err != nil {
		t.Fatalf("CloseIntake(%q, %d) failed: %v", surveyID, at, err)
	}
	return window
}

func mustOpenBackfill(t *testing.T, l *impl.SurveyBackfillWindowLedger, surveyID string, limit int, until int64) impl.SurveyWindow {
	t.Helper()
	window, err := l.OpenBackfill(surveyID, limit, until)
	if err != nil {
		t.Fatalf("OpenBackfill(%q, %d, %d) failed: %v", surveyID, limit, until, err)
	}
	return window
}

func mustFreeze(t *testing.T, l *impl.SurveyBackfillWindowLedger, surveyID string, at int64) impl.StatsVersion {
	t.Helper()
	version, err := l.FreezeStats(surveyID, at)
	if err != nil {
		t.Fatalf("FreezeStats(%q, %d) failed: %v", surveyID, at, err)
	}
	return version
}

func TestOpenSurveyRejectsEmptyIDAndDuplicate(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	if _, err := l.OpenSurvey("  "); !errors.Is(err, impl.ErrInvalidSurveyID) {
		t.Fatalf("OpenSurvey with blank id error = %v, want ErrInvalidSurveyID", err)
	}
	window := mustOpenSurvey(t, l, "s1")
	if window.State != impl.SurveyIntake {
		t.Fatalf("new survey state = %q, want %q", window.State, impl.SurveyIntake)
	}
	if _, err := l.OpenSurvey("s1"); !errors.Is(err, impl.ErrSurveyExists) {
		t.Fatalf("duplicate OpenSurvey error = %v, want ErrSurveyExists", err)
	}
}

func TestSubmitResponseRejectedAfterIntakeClosed(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	response, err := l.SubmitResponse("s1", "r1", 100)
	if err != nil {
		t.Fatalf("SubmitResponse before close failed: %v", err)
	}
	if response.SurveyID != "s1" || response.ResponseID != "r1" || response.SubmittedAt != 100 {
		t.Fatalf("recorded response = %+v, want s1/r1/100", response)
	}
	mustCloseIntake(t, l, "s1", 200)
	if _, err := l.SubmitResponse("s1", "r2", 210); !errors.Is(err, impl.ErrIntakeClosed) {
		t.Fatalf("SubmitResponse after close error = %v, want ErrIntakeClosed", err)
	}
}

func TestCloseIntakeRequiresOpenSurveyAndIsSingleStep(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	if _, err := l.CloseIntake("missing", 10); !errors.Is(err, impl.ErrSurveyNotFound) {
		t.Fatalf("CloseIntake on missing survey error = %v, want ErrSurveyNotFound", err)
	}
	mustOpenSurvey(t, l, "s1")
	window := mustCloseIntake(t, l, "s1", 50)
	if window.State != impl.SurveyClosed || window.IntakeClosedAt != 50 {
		t.Fatalf("closed window = %+v, want state %q at 50", window, impl.SurveyClosed)
	}
	if _, err := l.CloseIntake("s1", 60); !errors.Is(err, impl.ErrWindowState) {
		t.Fatalf("second CloseIntake error = %v, want ErrWindowState", err)
	}
}

func TestOpenBackfillRequiresClosedIntakeAndPositiveLimit(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	if _, err := l.OpenBackfill("s1", 5, 500); !errors.Is(err, impl.ErrWindowState) {
		t.Fatalf("OpenBackfill while intake open error = %v, want ErrWindowState", err)
	}
	mustCloseIntake(t, l, "s1", 100)
	if _, err := l.OpenBackfill("s1", 0, 500); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("OpenBackfill with zero limit error = %v, want ErrInvalidLimit", err)
	}
	if _, err := l.OpenBackfill("s1", 5, 100); !errors.Is(err, impl.ErrInvalidTime) {
		t.Fatalf("OpenBackfill with non-future deadline error = %v, want ErrInvalidTime", err)
	}
	window := mustOpenBackfill(t, l, "s1", 5, 500)
	if !window.BackfillOpen || window.BackfillLimit != 5 || window.BackfillUntil != 500 {
		t.Fatalf("backfill window = %+v, want open limit 5 until 500", window)
	}
	if _, err := l.OpenBackfill("s1", 6, 600); !errors.Is(err, impl.ErrWindowState) {
		t.Fatalf("second OpenBackfill error = %v, want ErrWindowState", err)
	}
}

func TestBackfillRejectsUnknownSurveyAndClosedWindow(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	if _, err := l.BackfillResponse("missing", "r1", impl.RoleBackfillOperator, 10, 20); !errors.Is(err, impl.ErrSurveyNotFound) {
		t.Fatalf("BackfillResponse on missing survey error = %v, want ErrSurveyNotFound", err)
	}
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 3, 300)
	if _, err := l.BackfillResponse("s1", "r1", impl.RoleBackfillOperator, 90, 301); !errors.Is(err, impl.ErrBackfillWindowClosed) {
		t.Fatalf("BackfillResponse past deadline error = %v, want ErrBackfillWindowClosed", err)
	}
}

func TestBackfillRequiresDesignatedRole(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 3, 300)
	if _, err := l.BackfillResponse("s1", "r1", "viewer", 90, 150); !errors.Is(err, impl.ErrInvalidRole) {
		t.Fatalf("BackfillResponse with viewer role error = %v, want ErrInvalidRole", err)
	}
	record, err := l.BackfillResponse("s1", "r1", impl.RoleBackfillOperator, 90, 150)
	if err != nil {
		t.Fatalf("BackfillResponse with operator role failed: %v", err)
	}
	if record.OperatorRole != impl.RoleBackfillOperator {
		t.Fatalf("recorded role = %q, want %q", record.OperatorRole, impl.RoleBackfillOperator)
	}
}

func TestBackfillCarriesOriginalTimeAndFlag(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 3, 300)
	record, err := l.BackfillResponse("s1", "r-late", impl.RoleBackfillSupervisor, 120, 180)
	if err != nil {
		t.Fatalf("BackfillResponse failed: %v", err)
	}
	if record.OriginalSubmittedAt != 120 || record.RegisteredAt != 180 {
		t.Fatalf("record times = %d/%d, want 120/180", record.OriginalSubmittedAt, record.RegisteredAt)
	}
	if !record.Backfill {
		t.Fatalf("record backfill flag = false, want true")
	}
	if record.SurveyID != "s1" || record.ResponseID != "r-late" {
		t.Fatalf("record identity = %+v, want s1/r-late", record)
	}
	if record.Placement != impl.PlacementCurrent || record.Version != 0 {
		t.Fatalf("placement before freeze = %q v%d, want current v0", record.Placement, record.Version)
	}
}

func TestBackfillIsIdempotentByResponseID(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 5, 300)
	first, err := l.BackfillResponse("s1", "r1", impl.RoleBackfillOperator, 90, 150)
	if err != nil {
		t.Fatalf("first BackfillResponse failed: %v", err)
	}
	second, err := l.BackfillResponse("s1", "r1", impl.RoleBackfillOperator, 90, 160)
	if err != nil {
		t.Fatalf("repeated BackfillResponse failed: %v", err)
	}
	if first != second {
		t.Fatalf("repeated backfill record = %+v, want original %+v", second, first)
	}
	window, err := l.GetWindow("s1")
	if err != nil {
		t.Fatalf("GetWindow failed: %v", err)
	}
	if window.BackfillUsed != 1 {
		t.Fatalf("backfill used = %d, want 1", window.BackfillUsed)
	}
	if got := l.ListBackfills("s1"); len(got) != 1 {
		t.Fatalf("backfill list length = %d, want 1", len(got))
	}
}

func TestBackfillLimitRejectsAndKeepsApplication(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 2, 300)
	for _, id := range []string{"r1", "r2"} {
		if _, err := l.BackfillResponse("s1", id, impl.RoleBackfillOperator, 90, 150); err != nil {
			t.Fatalf("BackfillResponse(%q) failed: %v", id, err)
		}
	}
	if _, err := l.BackfillResponse("s1", "r3", impl.RoleBackfillOperator, 90, 160); !errors.Is(err, impl.ErrBackfillLimitReached) {
		t.Fatalf("over-limit BackfillResponse error = %v, want ErrBackfillLimitReached", err)
	}
	window, err := l.GetWindow("s1")
	if err != nil {
		t.Fatalf("GetWindow failed: %v", err)
	}
	if window.BackfillUsed != 2 {
		t.Fatalf("backfill used = %d, want 2", window.BackfillUsed)
	}
	rejected := l.RejectedBackfills("s1")
	if len(rejected) != 1 || rejected[0].ResponseID != "r3" || rejected[0].Reason == "" {
		t.Fatalf("rejected applications = %+v, want one r3 record with reason", rejected)
	}
}

func TestFreezeRequiresClosedIntake(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	if _, err := l.FreezeStats("s1", 10); !errors.Is(err, impl.ErrWindowState) {
		t.Fatalf("FreezeStats while intake open error = %v, want ErrWindowState", err)
	}
	if _, err := l.SubmitResponse("s1", "r1", 20); err != nil {
		t.Fatalf("SubmitResponse failed: %v", err)
	}
	mustCloseIntake(t, l, "s1", 100)
	version := mustFreeze(t, l, "s1", 200)
	if version.Version != 1 || version.ResponseCount != 1 || version.BackfillCount != 0 {
		t.Fatalf("frozen version = %+v, want v1 response 1 backfill 0", version)
	}
	if version.Published || version.FrozenAt != 200 {
		t.Fatalf("frozen version publish/time = %v/%d, want false/200", version.Published, version.FrozenAt)
	}
	window, err := l.GetWindow("s1")
	if err != nil {
		t.Fatalf("GetWindow failed: %v", err)
	}
	if window.State != impl.SurveyFrozen || window.FrozenVersion != 1 || window.PendingVersion != 2 {
		t.Fatalf("frozen window = %+v, want frozen v1 pending v2", window)
	}
}

func TestPublishedVersionImmutableAfterBackfill(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	if _, err := l.SubmitResponse("s1", "r1", 20); err != nil {
		t.Fatalf("SubmitResponse failed: %v", err)
	}
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 5, 500)
	mustFreeze(t, l, "s1", 200)
	if _, err := l.PublishStats("s1", 1); err != nil {
		t.Fatalf("PublishStats(v1) failed: %v", err)
	}
	record, err := l.BackfillResponse("s1", "r-late", impl.RoleBackfillOperator, 90, 210)
	if err != nil {
		t.Fatalf("BackfillResponse after publish failed: %v", err)
	}
	if record.Placement != impl.PlacementNext || record.Version != 2 {
		t.Fatalf("post-freeze placement = %q v%d, want next v2", record.Placement, record.Version)
	}
	version, err := l.StatsVersionOf("s1", 1)
	if err != nil {
		t.Fatalf("StatsVersionOf(v1) failed: %v", err)
	}
	if version.ResponseCount != 1 || version.BackfillCount != 0 || !version.Published {
		t.Fatalf("published version changed to %+v, want response 1 backfill 0 published", version)
	}
	window, err := l.GetWindow("s1")
	if err != nil {
		t.Fatalf("GetWindow failed: %v", err)
	}
	if window.PendingBackfills != 1 {
		t.Fatalf("pending backfills = %d, want 1", window.PendingBackfills)
	}
}

func TestBackfillAfterFreezePlacesNextVersion(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 5, 500)
	before, err := l.BackfillResponse("s1", "r-early", impl.RoleBackfillOperator, 95, 140)
	if err != nil {
		t.Fatalf("pre-freeze BackfillResponse failed: %v", err)
	}
	if before.Placement != impl.PlacementCurrent || before.Version != 0 {
		t.Fatalf("pre-freeze placement = %q v%d, want current v0", before.Placement, before.Version)
	}
	mustFreeze(t, l, "s1", 150)
	after, err := l.BackfillResponse("s1", "r-late", impl.RoleBackfillOperator, 90, 160)
	if err != nil {
		t.Fatalf("post-freeze BackfillResponse failed: %v", err)
	}
	if after.Placement != impl.PlacementNext || after.Version != 2 {
		t.Fatalf("post-freeze placement = %q v%d, want next v2", after.Placement, after.Version)
	}
	placement, err := l.ExplainPlacement("s1", "r-late")
	if err != nil {
		t.Fatalf("ExplainPlacement failed: %v", err)
	}
	if !placement.Next || placement.Version != 2 {
		t.Fatalf("explained placement = %+v, want next v2", placement)
	}
	if _, err := l.ExplainPlacement("s1", "missing"); !errors.Is(err, impl.ErrResponseNotFound) {
		t.Fatalf("ExplainPlacement on missing response error = %v, want ErrResponseNotFound", err)
	}
}

func TestPublishRequiresFrozenVersionAndRefusesRepeat(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustFreeze(t, l, "s1", 200)
	if _, err := l.PublishStats("s1", 99); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("PublishStats on missing version error = %v, want ErrVersionNotFound", err)
	}
	published, err := l.PublishStats("s1", 1)
	if err != nil {
		t.Fatalf("PublishStats(v1) failed: %v", err)
	}
	if !published.Published {
		t.Fatalf("published version flag = false, want true")
	}
	if _, err := l.PublishStats("s1", 1); !errors.Is(err, impl.ErrVersionImmutable) {
		t.Fatalf("repeat PublishStats error = %v, want ErrVersionImmutable", err)
	}
}

func TestListBackfillsOrderAndReturnsCopies(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 5, 500)
	if _, err := l.BackfillResponse("s1", "r1", impl.RoleBackfillOperator, 10, 130); err != nil {
		t.Fatalf("BackfillResponse(r1) failed: %v", err)
	}
	if _, err := l.BackfillResponse("s1", "r2", impl.RoleBackfillOperator, 20, 140); err != nil {
		t.Fatalf("BackfillResponse(r2) failed: %v", err)
	}
	list := l.ListBackfills("s1")
	if len(list) != 2 || list[0].ResponseID != "r1" || list[1].ResponseID != "r2" {
		t.Fatalf("backfill list = %+v, want r1 then r2", list)
	}
	list[0].ResponseID = "tampered"
	again := l.ListBackfills("s1")
	if again[0].ResponseID != "r1" {
		t.Fatalf("ListBackfills exposed internal record: %q", again[0].ResponseID)
	}
}

func TestConcurrentBackfillsRespectLimit(t *testing.T) {
	l := impl.NewSurveyBackfillWindowLedger()
	mustOpenSurvey(t, l, "s1")
	mustCloseIntake(t, l, "s1", 100)
	mustOpenBackfill(t, l, "s1", 3, 500)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := l.BackfillResponse("s1", "r"+string(rune('a'+i)), impl.RoleBackfillOperator, 90, 150)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	accepted, limited := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrBackfillLimitReached):
			limited++
		default:
			t.Fatalf("unexpected concurrent backfill error: %v", err)
		}
	}
	if accepted != 3 || limited != 5 {
		t.Fatalf("concurrent outcome accepted=%d limited=%d, want 3/5", accepted, limited)
	}
	if got := len(l.ListBackfills("s1")); got != 3 {
		t.Fatalf("accepted backfills = %d, want 3", got)
	}
	if got := len(l.RejectedBackfills("s1")); got != 5 {
		t.Fatalf("rejected applications = %d, want 5", got)
	}
}
