// Command case-ledger replays a moderation shift scenario and exports the
// six-column case ledger used by the on-call reviewers.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	impl "gsb/batch56-go-app-moderation-01"
)

func main() {
	outPath := flag.String("out", "artifacts/case-ledger.tsv", "ledger output path")
	flag.Parse()

	ledger, err := buildLedger()
	if err != nil {
		fmt.Fprintf(os.Stderr, "case-ledger failed: %v\n", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create output directory: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*outPath, ledger, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write ledger: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("case ledger written to %s\n", *outPath)
}

func buildLedger() ([]byte, error) {
	m := impl.NewModerationReportMerge(100)

	reports := []struct {
		reportID   string
		contentID  string
		revision   int64
		reason     string
		reporterID string
		receivedAt int64
	}{
		{"r1", "post-1", 1, "spam", "user-1", 10},
		{"r2", "post-1", 1, "spam", "user-2", 20},
		{"r3", "post-1", 1, "spam", "user-3", 30},
		{"r4", "post-1", 1, "spam", "user-4", 40},
		{"r5", "post-1", 2, "spam", "user-1", 50},
		{"r6", "post-1", 1, "abuse", "user-2", 60},
	}
	for _, item := range reports {
		outcome, err := m.SubmitReport(item.reportID, item.contentID, item.revision, item.reason, item.reporterID, item.receivedAt)
		if err != nil {
			return nil, fmt.Errorf("submit %s: %w", item.reportID, err)
		}
		if outcome.Duplicate {
			return nil, fmt.Errorf("unexpected duplicate for %s", item.reportID)
		}
		if _, err := m.MergeReport(item.reportID); err != nil {
			return nil, fmt.Errorf("merge %s: %w", item.reportID, err)
		}
	}

	duplicate, err := m.SubmitReport("r1-replay", "post-1", 1, "spam", "user-1", 70)
	if err != nil {
		return nil, fmt.Errorf("submit replay: %w", err)
	}
	if !duplicate.Duplicate || duplicate.CaseID == "" {
		return nil, fmt.Errorf("replayed report was not recognized as duplicate: %+v", duplicate)
	}

	cases := m.Cases()
	if len(cases) != 3 {
		return nil, fmt.Errorf("case count = %d, want 3", len(cases))
	}
	accepted, err := m.AcceptCase(cases[0].CaseID)
	if err != nil {
		return nil, fmt.Errorf("accept first case: %w", err)
	}
	closed, err := m.CloseCase(accepted.CaseID, "violation_confirmed")
	if err != nil {
		return nil, fmt.Errorf("close first case: %w", err)
	}
	if closed.Reports != 4 || closed.Reporters != 4 {
		return nil, fmt.Errorf("closed first case = %+v, want four reports and four reporters", closed)
	}

	if _, err := m.SubmitReport("r7", "post-1", 1, "spam", "user-5", 200); err != nil {
		return nil, fmt.Errorf("submit recurrence: %w", err)
	}
	recurrence, err := m.OpenRecurrenceCase("r7")
	if err != nil {
		return nil, fmt.Errorf("open recurrence: %w", err)
	}
	if recurrence.PriorCaseID != closed.CaseID || recurrence.PriorConclusion != "violation_confirmed" {
		return nil, fmt.Errorf("recurrence = %+v, want prior case %s", recurrence, closed.CaseID)
	}

	snapshot, err := m.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	if err := m.Restore(snapshot); err != nil {
		return nil, fmt.Errorf("restore: %w", err)
	}
	if got := len(m.Cases()); got != 4 {
		return nil, fmt.Errorf("restored case count = %d, want 4", got)
	}

	var builder strings.Builder
	builder.WriteString("案件\t修订\t理由族\t举报条数\t举报人数\t前案\n")
	for _, moderationCase := range m.Cases() {
		prior := moderationCase.PriorCaseID
		if prior == "" {
			prior = "-"
		}
		fmt.Fprintf(
			&builder,
			"%s\t%d\t%s\t%d\t%d\t%s\n",
			moderationCase.CaseID,
			moderationCase.Revision,
			moderationCase.ReasonFamily,
			moderationCase.Reports,
			moderationCase.Reporters,
			prior,
		)
	}
	return []byte(builder.String()), nil
}
