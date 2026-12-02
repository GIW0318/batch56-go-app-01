package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch56-go-app-moderation-09"
)

func openCase(t *testing.T, l *impl.ModerationOverturnLineage, caseID, contentID string) {
	t.Helper()
	if err := l.OpenCase(caseID, contentID, "n-"+caseID, "remove"); err != nil {
		t.Fatalf("open case %s: %v", caseID, err)
	}
}

func TestOpenCaseRegistersCaseForContent(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	if got := l.Cases("content-1"); !reflect.DeepEqual(got, []string{"case-a"}) {
		t.Fatalf("cases for content-1 = %v", got)
	}
	if got := l.Cases("content-2"); len(got) != 0 {
		t.Fatalf("cases for content-2 = %v", got)
	}
}

func TestOpenCaseRejectsDuplicateCaseID(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	if err := l.OpenCase("case-a", "content-2", "n-2", "warn"); !errors.Is(err, impl.ErrCaseExists) {
		t.Fatalf("want ErrCaseExists, got %v", err)
	}
}

func TestOpenCaseCreatesOriginalNode(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	node, err := l.CurrentDecision("case-a")
	if err != nil {
		t.Fatalf("current decision: %v", err)
	}
	if node.NodeID != "n-case-a" || node.Kind != impl.DecisionOriginal || node.Outcome != "remove" {
		t.Fatalf("current node = %+v", node)
	}
	if node.Seq != 1 || node.Overturned {
		t.Fatalf("current node flags = %+v", node)
	}
}

func TestCurrentDecisionRejectsUnknownCase(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	if _, err := l.CurrentDecision("case-missing"); !errors.Is(err, impl.ErrCaseUnknown) {
		t.Fatalf("want ErrCaseUnknown, got %v", err)
	}
}

func TestAppendDecisionMovesCurrentPointer(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	appended, err := l.AppendDecision("case-a", "n-review", "keep")
	if err != nil {
		t.Fatalf("append decision: %v", err)
	}
	if appended.Seq != 2 || appended.Kind != impl.DecisionReview {
		t.Fatalf("appended node = %+v", appended)
	}
	current, err := l.CurrentDecision("case-a")
	if err != nil {
		t.Fatalf("current decision: %v", err)
	}
	if current.NodeID != "n-review" || current.Seq != 2 {
		t.Fatalf("current = %+v", current)
	}
	lineage, err := l.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage: %v", err)
	}
	if len(lineage) != 2 {
		t.Fatalf("lineage length = %d", len(lineage))
	}
}

func TestAppendDecisionPreservesOriginalNode(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	if _, err := l.AppendDecision("case-a", "n-review", "keep"); err != nil {
		t.Fatalf("append decision: %v", err)
	}
	lineage, err := l.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage: %v", err)
	}
	if lineage[0].NodeID != "n-case-a" || lineage[0].Outcome != "remove" || lineage[0].Overturned {
		t.Fatalf("original node = %+v", lineage[0])
	}
}

func TestOverturnMarksPreviousNodeOverturned(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	overturned, err := l.Overturn("case-a", "n-overturn", "restore")
	if err != nil {
		t.Fatalf("overturn: %v", err)
	}
	if overturned.Kind != impl.DecisionOverturn || overturned.Seq != 2 || overturned.Overturned {
		t.Fatalf("overturn node = %+v", overturned)
	}
	current, err := l.CurrentDecision("case-a")
	if err != nil {
		t.Fatalf("current decision: %v", err)
	}
	if current.NodeID != "n-overturn" {
		t.Fatalf("current = %+v", current)
	}
	lineage, err := l.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage: %v", err)
	}
	if !lineage[0].Overturned {
		t.Fatalf("original node not marked overturned: %+v", lineage[0])
	}
}

func TestOverturnKeepsOverturnedNodeReadable(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	if _, err := l.Overturn("case-a", "n-overturn", "restore"); err != nil {
		t.Fatalf("overturn: %v", err)
	}
	lineage, err := l.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage: %v", err)
	}
	if lineage[0].NodeID != "n-case-a" || lineage[0].Outcome != "remove" || lineage[0].Kind != impl.DecisionOriginal {
		t.Fatalf("overturned node content = %+v", lineage[0])
	}
}

func TestOverturnIsolatedToOneCase(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	openCase(t, l, "case-b", "content-1")
	if _, err := l.Overturn("case-a", "n-overturn", "restore"); err != nil {
		t.Fatalf("overturn case-a: %v", err)
	}
	currentB, err := l.CurrentDecision("case-b")
	if err != nil {
		t.Fatalf("current decision case-b: %v", err)
	}
	if currentB.NodeID != "n-case-b" || currentB.Seq != 1 || currentB.Overturned {
		t.Fatalf("case-b current = %+v", currentB)
	}
}

func TestFileAppealOnCurrentNodeAccepted(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	appeal, err := l.FileAppeal("case-a", "n-case-a", "ap-1")
	if err != nil {
		t.Fatalf("file appeal: %v", err)
	}
	if appeal.AppealID != "ap-1" || appeal.NodeID != "n-case-a" || appeal.Status != impl.AppealPending {
		t.Fatalf("appeal = %+v", appeal)
	}
	if got := l.Appeals("case-a"); len(got) != 1 {
		t.Fatalf("appeals length = %d", len(got))
	}
}

func TestFileAppealOnOverturnedNodeRejected(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	if _, err := l.Overturn("case-a", "n-overturn", "restore"); err != nil {
		t.Fatalf("overturn: %v", err)
	}
	if _, err := l.FileAppeal("case-a", "n-case-a", "ap-2"); !errors.Is(err, impl.ErrAppealStale) {
		t.Fatalf("want ErrAppealStale, got %v", err)
	}
}

func TestReviewUpholdKeepsPreviousEffective(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	node, err := l.Review("case-a", "n-review", true, "keep")
	if err != nil {
		t.Fatalf("review uphold: %v", err)
	}
	if node.Kind != impl.DecisionReview || node.NodeID != "n-review" {
		t.Fatalf("review node = %+v", node)
	}
	lineage, err := l.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage: %v", err)
	}
	if lineage[0].Overturned {
		t.Fatalf("original node must stay effective after uphold: %+v", lineage[0])
	}
}

func TestReviewReversalOverturnsPrevious(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	node, err := l.Review("case-a", "n-review", false, "restore")
	if err != nil {
		t.Fatalf("review reversal: %v", err)
	}
	if node.Kind != impl.DecisionOverturn {
		t.Fatalf("review node = %+v", node)
	}
	lineage, err := l.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage: %v", err)
	}
	if !lineage[0].Overturned {
		t.Fatalf("original node not overturned: %+v", lineage[0])
	}
	current, err := l.CurrentDecision("case-a")
	if err != nil {
		t.Fatalf("current decision: %v", err)
	}
	if current.NodeID != "n-review" {
		t.Fatalf("current = %+v", current)
	}
}

func TestLineageGrowsInAppendOrder(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	if _, err := l.AppendDecision("case-a", "n-review", "keep"); err != nil {
		t.Fatalf("append decision: %v", err)
	}
	if _, err := l.Overturn("case-a", "n-overturn", "restore"); err != nil {
		t.Fatalf("overturn: %v", err)
	}
	lineage, err := l.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage: %v", err)
	}
	wantIDs := []string{"n-case-a", "n-review", "n-overturn"}
	if len(lineage) != len(wantIDs) {
		t.Fatalf("lineage length = %d", len(lineage))
	}
	for i, want := range wantIDs {
		if lineage[i].NodeID != want || lineage[i].Seq != i+1 {
			t.Fatalf("node %d = %+v", i, lineage[i])
		}
	}
}

func TestSnapshotRestoreKeepsCurrentPointer(t *testing.T) {
	l := impl.NewModerationOverturnLineage()
	openCase(t, l, "case-a", "content-1")
	if _, err := l.Overturn("case-a", "n-overturn", "restore"); err != nil {
		t.Fatalf("overturn: %v", err)
	}
	payload, err := l.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewModerationOverturnLineage()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("restore: %v", err)
	}
	current, err := restored.CurrentDecision("case-a")
	if err != nil {
		t.Fatalf("current after restore: %v", err)
	}
	if current.NodeID != "n-overturn" {
		t.Fatalf("restored current = %+v", current)
	}
	lineage, err := restored.Lineage("case-a")
	if err != nil {
		t.Fatalf("lineage after restore: %v", err)
	}
	if len(lineage) != 2 || !lineage[0].Overturned {
		t.Fatalf("restored lineage = %+v", lineage)
	}
	if err := restored.Restore([]byte("not-a-lineage")); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}
