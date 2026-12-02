package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-moderation-01"
)

func mustMerge(t *testing.T) *impl.ModerationReportMerge {
	t.Helper()
	return impl.NewModerationReportMerge(100)
}

func mustSubmitReport(t *testing.T, m *impl.ModerationReportMerge, reportID, contentID string, revision int64, reasonFamily, reporterID string, receivedAt int64) impl.SubmitOutcome {
	t.Helper()
	outcome, err := m.SubmitReport(reportID, contentID, revision, reasonFamily, reporterID, receivedAt)
	if err != nil {
		t.Fatalf("SubmitReport(%q, %q, %d, %q, %q, %d) failed: %v", reportID, contentID, revision, reasonFamily, reporterID, receivedAt, err)
	}
	return outcome
}

func mustMergeReport(t *testing.T, m *impl.ModerationReportMerge, reportID string) impl.Case {
	t.Helper()
	moderationCase, err := m.MergeReport(reportID)
	if err != nil {
		t.Fatalf("MergeReport(%q) failed: %v", reportID, err)
	}
	return moderationCase
}

func acceptedCase(t *testing.T, m *impl.ModerationReportMerge) impl.Case {
	t.Helper()
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	merged := mustMergeReport(t, m, "report-1")
	accepted, err := m.AcceptCase(merged.CaseID)
	if err != nil {
		t.Fatalf("AcceptCase failed: %v", err)
	}
	return accepted
}

func TestNewRejectsNonPositiveWindow(t *testing.T) {
	m := impl.NewModerationReportMerge(0)
	if _, err := m.SubmitReport("report-1", "post-1", 1, "spam", "user-1", 10); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("zero window error = %v, want ErrInvalidWindow", err)
	}
}

func TestSubmitReportRejectsEmptyContent(t *testing.T) {
	m := mustMerge(t)
	if _, err := m.SubmitReport("report-1", "", 1, "spam", "user-1", 10); !errors.Is(err, impl.ErrInvalidReport) {
		t.Fatalf("empty content error = %v, want ErrInvalidReport", err)
	}
}

func TestSubmitReportRejectsNonPositiveRevision(t *testing.T) {
	m := mustMerge(t)
	if _, err := m.SubmitReport("report-1", "post-1", 0, "spam", "user-1", 10); !errors.Is(err, impl.ErrInvalidRevision) {
		t.Fatalf("zero revision error = %v, want ErrInvalidRevision", err)
	}
}

func TestDuplicateKeyRegistersOnce(t *testing.T) {
	m := mustMerge(t)
	first := mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	second := mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-1", 20)
	if first.Duplicate {
		t.Fatalf("first submission marked duplicate")
	}
	if !second.Duplicate || second.Report.ReportID != first.Report.ReportID {
		t.Fatalf("replayed submission = %+v, want duplicate of %q", second, first.Report.ReportID)
	}
	merged := mustMergeReport(t, m, first.Report.ReportID)
	if got := len(m.CaseReports(merged.CaseID)); got != 1 {
		t.Fatalf("case reports = %d, want 1", got)
	}
}

func TestSameFamilyDifferentReporterAddsReport(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 20)
	first := mustMergeReport(t, m, "report-1")
	second := mustMergeReport(t, m, "report-2")
	if second.CaseID != first.CaseID {
		t.Fatalf("second case id = %q, want %q", second.CaseID, first.CaseID)
	}
	if got := len(m.CaseReports(first.CaseID)); got != 2 {
		t.Fatalf("case reports = %d, want 2", got)
	}
	if got := len(m.ReporterRoster(first.CaseID)); got != 2 {
		t.Fatalf("reporter roster = %d, want 2", got)
	}
}

func TestMergeCreatesSingleCaseForRepeatedReports(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 20)
	first := mustMergeReport(t, m, "report-1")
	mustMergeReport(t, m, "report-2")
	cases := m.Cases()
	if len(cases) != 1 || cases[0].CaseID != first.CaseID {
		t.Fatalf("cases = %+v, want the single case %q", cases, first.CaseID)
	}
	if cases[0].Reports != 2 || cases[0].Accepted {
		t.Fatalf("case = %+v, want two reports and no explicit acceptance yet", cases[0])
	}
}

func TestDifferentRevisionOpensNewCaseWithPrior(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	first := mustMergeReport(t, m, "report-1")
	mustSubmitReport(t, m, "report-2", "post-1", 2, "spam", "user-1", 20)
	second := mustMergeReport(t, m, "report-2")
	if second.CaseID == first.CaseID {
		t.Fatalf("revision 2 merged into the revision 1 case")
	}
	if second.PriorCaseID != first.CaseID {
		t.Fatalf("prior case id = %q, want %q", second.PriorCaseID, first.CaseID)
	}
	if got := len(m.Cases()); got != 2 {
		t.Fatalf("case count = %d, want 2", got)
	}
}

func TestDifferentReasonFamilyOpensSeparateCase(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustSubmitReport(t, m, "report-2", "post-1", 1, "abuse", "user-2", 20)
	first := mustMergeReport(t, m, "report-1")
	second := mustMergeReport(t, m, "report-2")
	if second.CaseID == first.CaseID {
		t.Fatalf("different reason families shared case %q", first.CaseID)
	}
	if got := len(m.Cases()); got != 2 {
		t.Fatalf("case count = %d, want 2", got)
	}
}

func TestAcceptCaseMarksAcceptedOnce(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	merged := mustMergeReport(t, m, "report-1")
	accepted, err := m.AcceptCase(merged.CaseID)
	if err != nil {
		t.Fatalf("AcceptCase failed: %v", err)
	}
	if !accepted.Accepted || accepted.Reports != merged.Reports {
		t.Fatalf("accepted case = %+v, want accepted with unchanged report count", accepted)
	}
	again, err := m.AcceptCase(merged.CaseID)
	if err != nil {
		t.Fatalf("repeated AcceptCase failed: %v", err)
	}
	if again.Reports != accepted.Reports {
		t.Fatalf("report count changed on repeat accept: %d -> %d", accepted.Reports, again.Reports)
	}
}

func TestCloseCaseRequiresAcceptedCase(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	merged := mustMergeReport(t, m, "report-1")
	if _, err := m.CloseCase(merged.CaseID, "violation"); !errors.Is(err, impl.ErrCaseState) {
		t.Fatalf("close before accept error = %v, want ErrCaseState", err)
	}
}

func TestRecurrenceAfterCloseReferencesPrior(t *testing.T) {
	m := mustMerge(t)
	accepted := acceptedCase(t, m)
	closed, err := m.CloseCase(accepted.CaseID, "violation_confirmed")
	if err != nil {
		t.Fatalf("CloseCase failed: %v", err)
	}
	if closed.State != impl.CaseClosed {
		t.Fatalf("closed case = %+v, want closed", closed)
	}
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 200)
	recurrence, err := m.OpenRecurrenceCase("report-2")
	if err != nil {
		t.Fatalf("OpenRecurrenceCase failed: %v", err)
	}
	if recurrence.State != impl.CaseRecurrence || recurrence.PriorCaseID != accepted.CaseID {
		t.Fatalf("recurrence case = %+v, want recurrence referencing %q", recurrence, accepted.CaseID)
	}
	if recurrence.PriorConclusion != "violation_confirmed" {
		t.Fatalf("prior conclusion = %q, want %q", recurrence.PriorConclusion, "violation_confirmed")
	}
}

func TestCloseCaseTwiceIsRejected(t *testing.T) {
	m := mustMerge(t)
	accepted := acceptedCase(t, m)
	if _, err := m.CloseCase(accepted.CaseID, "violation_confirmed"); err != nil {
		t.Fatalf("first CloseCase failed: %v", err)
	}
	if _, err := m.CloseCase(accepted.CaseID, "second"); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("second CloseCase error = %v, want ErrCaseClosed", err)
	}
}

func TestWindowAnchoredAtFirstReport(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustMergeReport(t, m, "report-1")
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 50)
	mustMergeReport(t, m, "report-2")
	window, ok := m.WindowState("post-1", 1, "spam")
	if !ok {
		t.Fatalf("WindowState returned no window for post-1 revision 1 spam")
	}
	if window.AnchorAt != 10 || window.EndsAt != 110 {
		t.Fatalf("window = %+v, want anchor 10 and end 110", window)
	}
}

func TestSnapshotRestorePreservesCases(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 20)
	merged := mustMergeReport(t, m, "report-1")
	mustMergeReport(t, m, "report-2")
	snapshot, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if _, err := m.AcceptCase(merged.CaseID); err != nil {
		t.Fatalf("AcceptCase failed: %v", err)
	}
	if err := m.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cases := m.Cases()
	if len(cases) != 1 || cases[0].Accepted {
		t.Fatalf("restored cases = %+v, want one not yet accepted case", cases)
	}
	if got := len(m.CaseReports(merged.CaseID)); got != 2 {
		t.Fatalf("restored case reports = %d, want 2", got)
	}
	if got := len(m.ReporterRoster(merged.CaseID)); got != 2 {
		t.Fatalf("restored reporter roster = %d, want 2", got)
	}
}

func TestConcurrentSameKeySubmitsRegisterOnce(t *testing.T) {
	m := mustMerge(t)
	var wg sync.WaitGroup
	outcomes := make(chan impl.SubmitOutcome, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			reportID := "report-" + string(rune('a'+i))
			outcome, err := m.SubmitReport(reportID, "post-1", 1, "spam", "user-1", 10)
			if err != nil {
				errs <- err
				return
			}
			outcomes <- outcome
		}(i)
	}
	wg.Wait()
	close(outcomes)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SubmitReport failed: %v", err)
	}
	var original string
	nonDuplicates := 0
	for outcome := range outcomes {
		if !outcome.Duplicate {
			nonDuplicates++
			original = outcome.Report.ReportID
		}
	}
	if nonDuplicates != 1 {
		t.Fatalf("non-duplicate submissions = %d, want exactly 1", nonDuplicates)
	}
	merged := mustMergeReport(t, m, original)
	if got := len(m.CaseReports(merged.CaseID)); got != 1 {
		t.Fatalf("case reports = %d, want 1", got)
	}
}
