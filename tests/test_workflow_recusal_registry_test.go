package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-workflow-09"
)

var wfBase = time.Date(2026, 5, 12, 10, 0, 0, 0, time.UTC)

func mustRegistry(t *testing.T) *impl.WorkflowRecusalRegistry {
	t.Helper()
	registry := impl.NewWorkflowRecusalRegistry()
	if registry == nil {
		t.Fatal("NewWorkflowRecusalRegistry returned nil")
	}
	return registry
}

func mustDocument(t *testing.T, registry *impl.WorkflowRecusalRegistry, docID, nodeID, objectID, field, value string) impl.Document {
	t.Helper()
	doc := impl.Document{
		ID:       docID,
		NodeID:   nodeID,
		Role:     "reviewer",
		ObjectID: objectID,
		Fields:   map[string]string{field: value},
	}
	if err := registry.RegisterDocument(doc); err != nil {
		t.Fatalf("RegisterDocument(%s) failed: %v", docID, err)
	}
	return doc
}

func mustRecusal(t *testing.T, registry *impl.WorkflowRecusalRegistry, approverID, objectID, field, value string, from, to time.Time) impl.Recusal {
	t.Helper()
	rec := impl.Recusal{
		ID:         "rec-" + approverID + "-" + field,
		ApproverID: approverID,
		ObjectID:   objectID,
		Field:      field,
		Value:      value,
		From:       from,
		To:         to,
		DeclaredBy: "compliance",
	}
	if err := registry.DeclareRecusal(rec); err != nil {
		t.Fatalf("DeclareRecusal(%s) failed: %v", approverID, err)
	}
	return rec
}

func TestDeclareRecusalStoresEntry(t *testing.T) {
	registry := mustRegistry(t)
	rec := mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	if rec.ID == "" {
		t.Fatal("declared recusal has no id")
	}
	listed := registry.ListRecusals("approver-a")
	if len(listed) != 1 {
		t.Fatalf("recusal count = %d, want 1", len(listed))
	}
	if listed[0].ID != rec.ID || listed[0].Field != "supplier_group" || listed[0].Value != "acme" {
		t.Fatalf("stored recusal = %+v, want the declared relation", listed[0])
	}
	if got := len(registry.ListRecusals("approver-z")); got != 0 {
		t.Fatalf("recusal count for other approver = %d, want 0", got)
	}
}

func TestMatchConflictHitsField(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	report, matched, err := registry.MatchConflict("doc-1", "approver-a", wfBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("MatchConflict failed: %v", err)
	}
	if !matched {
		t.Fatal("MatchConflict did not match the same supplier group")
	}
	if report.Field != "supplier_group" || report.Value != "acme" || report.RecusalID == "" {
		t.Fatalf("match report = %+v, want the supplier group relation", report)
	}
	if _, matched, err := registry.MatchConflict("doc-1", "approver-b", wfBase.Add(time.Hour)); err != nil || matched {
		t.Fatalf("MatchConflict for unrelated approver = %v, %v; want no match", matched, err)
	}
}

func TestMatchConflictOutsideEffectiveWindow(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	if _, matched, err := registry.MatchConflict("doc-1", "approver-a", wfBase.Add(-time.Hour)); err != nil || matched {
		t.Fatalf("MatchConflict before the interval = %v, %v; want no match", matched, err)
	}
	if _, matched, err := registry.MatchConflict("doc-1", "approver-a", wfBase.Add(25*time.Hour)); err != nil || matched {
		t.Fatalf("MatchConflict after the interval = %v, %v; want no match", matched, err)
	}
}

func TestMatchConflictDifferentValue(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "beta")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	if _, matched, err := registry.MatchConflict("doc-1", "approver-a", wfBase.Add(time.Hour)); err != nil || matched {
		t.Fatalf("MatchConflict for a different group = %v, %v; want no match", matched, err)
	}
}

func TestReassignPicksUnconflictedCandidate(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	chosen, err := registry.Reassign("doc-1", "reviewer", []string{"approver-a", "approver-b"}, wfBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Reassign failed: %v", err)
	}
	if chosen != "approver-b" {
		t.Fatalf("reassigned approver = %q, want approver-b", chosen)
	}
	node, ok := registry.Node("doc-1")
	if !ok || node.ApproverID != "approver-b" {
		t.Fatalf("node = %+v, %v; want approver-b", node, ok)
	}
}

func TestReassignAllConflictedRejected(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	mustRecusal(t, registry, "approver-b", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	if _, err := registry.Reassign("doc-1", "reviewer", []string{"approver-a", "approver-b"}, wfBase.Add(time.Hour)); !errors.Is(err, impl.ErrNoEligibleApprover) {
		t.Fatalf("Reassign with all conflicted error = %v, want ErrNoEligibleApprover", err)
	}
}

func TestReassignUnknownDocument(t *testing.T) {
	registry := mustRegistry(t)
	if _, err := registry.Reassign("missing-doc", "reviewer", []string{"approver-a"}, wfBase); !errors.Is(err, impl.ErrDocumentNotFound) {
		t.Fatalf("Reassign(missing) error = %v, want ErrDocumentNotFound", err)
	}
}

func TestRecordDecisionRejectsConflictedApprover(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	if _, err := registry.RecordDecision("doc-1", "approver-a", "approved", "looks fine", wfBase.Add(time.Hour)); !errors.Is(err, impl.ErrMustRecuse) {
		t.Fatalf("RecordDecision by conflicted approver error = %v, want ErrMustRecuse", err)
	}
	if got := len(registry.Decisions("doc-1")); got != 0 {
		t.Fatalf("decision count = %d, want 0", got)
	}
	node, ok := registry.Node("doc-1")
	if !ok || node.State != impl.NodePending {
		t.Fatalf("node = %+v, %v; want pending", node, ok)
	}
}

func TestRecordDecisionStoresPending(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	decision, err := registry.RecordDecision("doc-1", "approver-b", "approved", "checked invoices", wfBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("RecordDecision failed: %v", err)
	}
	if decision.ID == "" || decision.State != impl.DecisionPendingReview {
		t.Fatalf("stored decision = %+v, want an id and pending review state", decision)
	}
	if got := len(registry.Decisions("doc-1")); got != 1 {
		t.Fatalf("decision count = %d, want 1", got)
	}
	node, ok := registry.Node("doc-1")
	if !ok || node.State != impl.NodeDecided {
		t.Fatalf("node = %+v, %v; want decided", node, ok)
	}
	if _, err := registry.RecordDecision("doc-1", "approver-c", "approved", "second", wfBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrNodeDecided) {
		t.Fatalf("second decision error = %v, want ErrNodeDecided", err)
	}
}

func TestImportReviewFlagsViolatingDecision(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	legacy := impl.Decision{
		ID:         "legacy-1",
		DocumentID: "doc-1",
		NodeID:     "node-1",
		ApproverID: "approver-a",
		Verdict:    "approved",
		Summary:    "legacy approval",
		At:         wfBase.Add(30 * time.Minute),
	}
	if err := registry.ImportDecision(legacy); err != nil {
		t.Fatalf("ImportDecision failed: %v", err)
	}
	reviewed, err := registry.ReviewDecision("legacy-1", wfBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ReviewDecision failed: %v", err)
	}
	if reviewed.State != impl.DecisionFlagged {
		t.Fatalf("reviewed state = %q, want flagged", reviewed.State)
	}
}

func TestVoidFlaggedDecision(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	legacy := impl.Decision{
		ID:         "legacy-1",
		DocumentID: "doc-1",
		NodeID:     "node-1",
		ApproverID: "approver-a",
		Verdict:    "approved",
		Summary:    "legacy approval",
		At:         wfBase.Add(30 * time.Minute),
	}
	if err := registry.ImportDecision(legacy); err != nil {
		t.Fatalf("ImportDecision failed: %v", err)
	}
	if _, err := registry.ReviewDecision("legacy-1", wfBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("ReviewDecision failed: %v", err)
	}
	if err := registry.VoidDecision("legacy-1", wfBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("VoidDecision failed: %v", err)
	}
	var voided impl.Decision
	for _, dec := range registry.Decisions("doc-1") {
		if dec.ID == "legacy-1" {
			voided = dec
		}
	}
	if voided.State != impl.DecisionVoid || !voided.ReadOnly {
		t.Fatalf("voided decision = %+v, want void and read only", voided)
	}
}

func TestReopenNodeAfterVoid(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	legacy := impl.Decision{
		ID:         "legacy-1",
		DocumentID: "doc-1",
		NodeID:     "node-1",
		ApproverID: "approver-a",
		Verdict:    "approved",
		Summary:    "legacy approval",
		At:         wfBase.Add(30 * time.Minute),
	}
	if err := registry.ImportDecision(legacy); err != nil {
		t.Fatalf("ImportDecision failed: %v", err)
	}
	if _, err := registry.ReviewDecision("legacy-1", wfBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("ReviewDecision failed: %v", err)
	}
	if err := registry.VoidDecision("legacy-1", wfBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("VoidDecision failed: %v", err)
	}
	node, err := registry.ReopenNode("doc-1", "node-1", wfBase.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("ReopenNode failed: %v", err)
	}
	if node.State != impl.NodePending || !node.Reopened {
		t.Fatalf("reopened node = %+v, want pending and reopened", node)
	}
	stored, ok := registry.Node("doc-1")
	if !ok || stored.State != impl.NodePending || !stored.Reopened {
		t.Fatalf("stored node = %+v, %v; want pending and reopened", stored, ok)
	}
}

func TestVoidLawfulDecisionRejected(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	decision, err := registry.RecordDecision("doc-1", "approver-b", "approved", "clean", wfBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("RecordDecision failed: %v", err)
	}
	if _, err := registry.ReviewDecision(decision.ID, wfBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("ReviewDecision failed: %v", err)
	}
	if err := registry.VoidDecision(decision.ID, wfBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrNotVoidable) {
		t.Fatalf("VoidDecision on lawful decision error = %v, want ErrNotVoidable", err)
	}
}

func TestExplainMatchReturnsBasis(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	rec := mustRecusal(t, registry, "approver-a", "supplier-1", "supplier_group", "acme", wfBase, wfBase.Add(24*time.Hour))
	report, matched, err := registry.ExplainMatch("doc-1", "approver-a", wfBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("ExplainMatch failed: %v", err)
	}
	if !matched || report.RecusalID != rec.ID || report.Field != "supplier_group" || report.Value != "acme" {
		t.Fatalf("explanation = %+v, %v; want the declared relation", report, matched)
	}
	if report.Reason == "" {
		t.Fatal("explanation has no reason")
	}
	if _, matched, err := registry.ExplainMatch("doc-1", "approver-b", wfBase.Add(time.Hour)); err != nil || matched {
		t.Fatalf("ExplainMatch for unrelated approver = %v, %v; want no match", matched, err)
	}
}

func TestConcurrentDecisionOnlyOneWins(t *testing.T) {
	registry := mustRegistry(t)
	mustDocument(t, registry, "doc-1", "node-1", "supplier-1", "supplier_group", "acme")
	const workers = 4
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	conflicts := 0
	failures := make([]error, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := registry.RecordDecision("doc-1", "approver-b", "approved", "concurrent", wfBase.Add(time.Duration(index)*time.Second))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrNodeDecided):
				conflicts++
			default:
				failures = append(failures, err)
			}
		}(i)
	}
	wg.Wait()
	if len(failures) != 0 {
		t.Fatalf("unexpected concurrent decision errors: %v", failures)
	}
	if successes != 1 || conflicts != workers-1 {
		t.Fatalf("successes=%d conflicts=%d, want one success and %d conflicts", successes, conflicts, workers-1)
	}
	if got := len(registry.Decisions("doc-1")); got != 1 {
		t.Fatalf("decision count = %d, want 1", got)
	}
}
