package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-moderation-01"
)

func TestMergeReportUnknownAndRepeated(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	if _, err := m.MergeReport("missing"); !errors.Is(err, impl.ErrReportNotFound) {
		t.Fatalf("unknown report error = %v, want ErrReportNotFound", err)
	}
	first := mustMergeReport(t, m, "report-1")
	again := mustMergeReport(t, m, "report-1")
	if again.CaseID != first.CaseID || again.Reports != 1 {
		t.Fatalf("repeated merge = %+v, want unchanged case %+v", again, first)
	}
}

func TestWindowDoesNotSlideWithLaterReport(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustMergeReport(t, m, "report-1")
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 200)
	mustMergeReport(t, m, "report-2")

	window, ok := m.WindowState("post-1", 1, "spam")
	if !ok || window.AnchorAt != 10 || window.EndsAt != 110 {
		t.Fatalf("window after later report = %+v, want anchor 10 and end 110", window)
	}
	cases := m.Cases()
	if len(cases) != 1 || cases[0].Reports != 2 || cases[0].Reporters != 2 {
		t.Fatalf("cases after later report = %+v, want one case with two reports and reporters", cases)
	}
}

func TestMergeAfterCloseLeavesOriginalUntouched(t *testing.T) {
	m := mustMerge(t)
	accepted := acceptedCase(t, m)
	closed, err := m.CloseCase(accepted.CaseID, "violation_confirmed")
	if err != nil {
		t.Fatalf("CloseCase failed: %v", err)
	}
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 200)
	if _, err := m.MergeReport("report-2"); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("merge after close error = %v, want ErrCaseClosed", err)
	}
	reports := m.CaseReports(closed.CaseID)
	if len(reports) != 1 || reports[0].ReportID != "report-1" {
		t.Fatalf("closed case reports = %+v, want only report-1", reports)
	}
}

func TestOpenRecurrenceRequiresClosedCase(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustMergeReport(t, m, "report-1")
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 20)
	if _, err := m.OpenRecurrenceCase("report-2"); !errors.Is(err, impl.ErrNotRecurrence) {
		t.Fatalf("recurrence before close error = %v, want ErrNotRecurrence", err)
	}
	if _, err := m.OpenRecurrenceCase("missing"); !errors.Is(err, impl.ErrReportNotFound) {
		t.Fatalf("unknown recurrence report error = %v, want ErrReportNotFound", err)
	}
}

func TestSnapshotRestoreClosedAndRecurrence(t *testing.T) {
	m := mustMerge(t)
	accepted := acceptedCase(t, m)
	closed, err := m.CloseCase(accepted.CaseID, "violation_confirmed")
	if err != nil {
		t.Fatalf("CloseCase failed: %v", err)
	}
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 200)
	recurrence, err := m.OpenRecurrenceCase("report-2")
	if err != nil {
		t.Fatalf("OpenRecurrenceCase failed: %v", err)
	}
	snapshot, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if err := m.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cases := m.Cases()
	if len(cases) != 2 {
		t.Fatalf("restored cases = %+v, want two cases", cases)
	}
	if cases[0].State != impl.CaseClosed || cases[0].Conclusion != "violation_confirmed" {
		t.Fatalf("restored closed case = %+v", cases[0])
	}
	if cases[1].State != impl.CaseRecurrence ||
		cases[1].PriorCaseID != closed.CaseID ||
		cases[1].PriorConclusion != "violation_confirmed" {
		t.Fatalf("restored recurrence case = %+v", cases[1])
	}
	if got := m.CaseReports(recurrence.CaseID); len(got) != 1 || got[0].ReportID != "report-2" {
		t.Fatalf("restored recurrence reports = %+v", got)
	}
}

func TestConcurrentMergeAndCloseHaveSingleTerminalState(t *testing.T) {
	m := mustMerge(t)
	mustSubmitReport(t, m, "report-1", "post-1", 1, "spam", "user-1", 10)
	mustSubmitReport(t, m, "report-2", "post-1", 1, "spam", "user-2", 20)
	merged := mustMergeReport(t, m, "report-1")
	accepted, err := m.AcceptCase(merged.CaseID)
	if err != nil {
		t.Fatalf("AcceptCase failed: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = m.MergeReport("report-2")
	}()
	go func() {
		defer wg.Done()
		_, _ = m.CloseCase(accepted.CaseID, "violation_confirmed")
	}()
	wg.Wait()

	cases := m.Cases()
	if len(cases) != 1 || cases[0].State != impl.CaseClosed {
		t.Fatalf("terminal cases = %+v, want one closed case", cases)
	}
	if got := len(m.CaseReports(accepted.CaseID)); got != cases[0].Reports {
		t.Fatalf("case reports = %d, ledger reports = %d", got, cases[0].Reports)
	}
}
