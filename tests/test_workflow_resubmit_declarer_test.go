package task

import (
	"errors"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-workflow-05"
)

func newDeclarer(t *testing.T, maxResubmits int) *impl.WorkflowResubmitDeclarer {
	t.Helper()
	w := impl.NewWorkflowResubmitDeclarer(maxResubmits)
	if w == nil {
		t.Fatalf("NewWorkflowResubmitDeclarer returned nil")
	}
	return w
}

func fieldsOf(kv ...string) impl.FieldSet {
	fields := impl.FieldSet{}
	for i := 0; i+1 < len(kv); i += 2 {
		fields[kv[i]] = kv[i+1]
	}
	return fields
}

func mustCreate(t *testing.T, w *impl.WorkflowResubmitDeclarer, docID string, fields impl.FieldSet) {
	t.Helper()
	if err := w.CreateDocument(docID, fields); err != nil {
		t.Fatalf("CreateDocument(%q) failed: %v", docID, err)
	}
}

func mustSubmit(t *testing.T, w *impl.WorkflowResubmitDeclarer, docID string) impl.Submission {
	t.Helper()
	submission, err := w.Submit(docID)
	if err != nil {
		t.Fatalf("Submit(%q) failed: %v", docID, err)
	}
	return submission
}

func mustReject(t *testing.T, w *impl.WorkflowResubmitDeclarer, docID, reason string) {
	t.Helper()
	if err := w.Reject(docID, reason); err != nil {
		t.Fatalf("Reject(%q, %q) failed: %v", docID, reason, err)
	}
}

func mustDeclare(t *testing.T, w *impl.WorkflowResubmitDeclarer, docID string, fields ...string) []string {
	t.Helper()
	declared, err := w.DeclareChanged(docID, fields...)
	if err != nil {
		t.Fatalf("DeclareChanged(%q, %v) failed: %v", docID, fields, err)
	}
	return declared
}

func mustResubmit(t *testing.T, w *impl.WorkflowResubmitDeclarer, docID string, fields impl.FieldSet) impl.VerifyResult {
	t.Helper()
	result, err := w.ResubmitWithDelta(docID, fields)
	if err != nil {
		t.Fatalf("ResubmitWithDelta(%q) failed: %v", docID, err)
	}
	return result
}

func mustCurrent(t *testing.T, w *impl.WorkflowResubmitDeclarer, docID string) impl.FieldSet {
	t.Helper()
	fields, err := w.CurrentFields(docID)
	if err != nil {
		t.Fatalf("CurrentFields(%q) failed: %v", docID, err)
	}
	return fields
}

func TestCreateDocumentRejectsDuplicate(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "100"))
	if err := w.CreateDocument("doc-1", fieldsOf("amount", "200")); !errors.Is(err, impl.ErrDocumentExists) {
		t.Fatalf("duplicate document error = %v, want ErrDocumentExists", err)
	}
}

func TestSubmitRecordsBaseline(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "100", "vendor", "acme"))
	submission := mustSubmit(t, w, "doc-1")
	if !submission.Accepted || submission.Seq != 1 {
		t.Fatalf("submission = %+v, want accepted sequence 1", submission)
	}
	if state := w.DocumentState("doc-1"); state != impl.DocPending {
		t.Fatalf("state = %q, want %q", state, impl.DocPending)
	}
	if history := w.ListHistory("doc-1"); len(history) != 1 {
		t.Fatalf("history length = %d, want 1", len(history))
	}
	current := mustCurrent(t, w, "doc-1")
	if current["amount"] != "100" || current["vendor"] != "acme" {
		t.Fatalf("current fields = %v, want the submitted baseline", current)
	}
}

func TestResubmitRejectsUndeclaredChange(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "100", "vendor", "acme"))
	mustSubmit(t, w, "doc-1")
	mustReject(t, w, "doc-1", "missing invoice")
	mustDeclare(t, w, "doc-1", "amount")
	result, err := w.ResubmitWithDelta("doc-1", fieldsOf("amount", "200", "vendor", "other"))
	if !errors.Is(err, impl.ErrUndeclaredChange) {
		t.Fatalf("undeclared change error = %v, want ErrUndeclaredChange", err)
	}
	if len(result.Undeclared) != 1 || result.Undeclared[0] != "vendor" {
		t.Fatalf("undeclared fields = %v, want [vendor]", result.Undeclared)
	}
	if state := w.DocumentState("doc-1"); state != impl.DocRejected {
		t.Fatalf("state = %q, want %q", state, impl.DocRejected)
	}
	if history := w.ListHistory("doc-1"); len(history) != 1 {
		t.Fatalf("history length = %d, want 1", len(history))
	}
	current := mustCurrent(t, w, "doc-1")
	if current["amount"] != "100" || current["vendor"] != "acme" {
		t.Fatalf("current fields = %v, want the draft untouched by the rejected resubmit", current)
	}
}

func TestResubmitDeclaredChangeAccepted(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "100", "vendor", "acme"))
	mustSubmit(t, w, "doc-1")
	mustReject(t, w, "doc-1", "bad total")
	mustDeclare(t, w, "doc-1", "amount")
	result := mustResubmit(t, w, "doc-1", fieldsOf("amount", "200", "vendor", "acme"))
	if !result.Accepted || len(result.Undeclared) != 0 || len(result.Unchanged) != 0 {
		t.Fatalf("result = %+v, want accepted with no undeclared or unchanged fields", result)
	}
	if state := w.DocumentState("doc-1"); state != impl.DocPending {
		t.Fatalf("state = %q, want %q", state, impl.DocPending)
	}
	if history := w.ListHistory("doc-1"); len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
}

func TestResubmitWithoutDeclarationRejected(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "100"))
	mustSubmit(t, w, "doc-1")
	mustReject(t, w, "doc-1", "bad total")
	if _, err := w.ResubmitWithDelta("doc-1", fieldsOf("amount", "200")); !errors.Is(err, impl.ErrNoDeclaration) {
		t.Fatalf("resubmit without declaration error = %v, want ErrNoDeclaration", err)
	}
}

func TestResubmitLimitEnforced(t *testing.T) {
	w := newDeclarer(t, 2)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1"))
	mustSubmit(t, w, "doc-1")
	for _, amount := range []string{"2", "3"} {
		mustReject(t, w, "doc-1", "again")
		mustDeclare(t, w, "doc-1", "amount")
		mustResubmit(t, w, "doc-1", fieldsOf("amount", amount))
	}
	mustReject(t, w, "doc-1", "again")
	mustDeclare(t, w, "doc-1", "amount")
	if _, err := w.ResubmitWithDelta("doc-1", fieldsOf("amount", "9")); !errors.Is(err, impl.ErrResubmitLimit) {
		t.Fatalf("resubmit over the limit error = %v, want ErrResubmitLimit", err)
	}
}

func TestLimitReachedFlag(t *testing.T) {
	w := newDeclarer(t, 2)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1"))
	mustSubmit(t, w, "doc-1")
	if w.LimitReached("doc-1") {
		t.Fatalf("limit reached before any resubmit")
	}
	mustReject(t, w, "doc-1", "again")
	mustDeclare(t, w, "doc-1", "amount")
	mustResubmit(t, w, "doc-1", fieldsOf("amount", "2"))
	if w.LimitReached("doc-1") {
		t.Fatalf("limit reached after one resubmit of two")
	}
	mustReject(t, w, "doc-1", "again")
	mustDeclare(t, w, "doc-1", "amount")
	mustResubmit(t, w, "doc-1", fieldsOf("amount", "3"))
	if !w.LimitReached("doc-1") {
		t.Fatalf("limit not reached after two resubmits of two")
	}
}

func TestApprovedNodeNotReopenedByResubmit(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1"))
	if err := w.AddNode("doc-1", "finance", true); err != nil {
		t.Fatalf("AddNode failed: %v", err)
	}
	mustSubmit(t, w, "doc-1")
	mustReject(t, w, "doc-1", "again")
	mustDeclare(t, w, "doc-1", "amount")
	mustResubmit(t, w, "doc-1", fieldsOf("amount", "2"))
	nodes := w.Nodes("doc-1")
	if len(nodes) != 1 || nodes[0].ID != "finance" || nodes[0].State != impl.NodeApproved {
		t.Fatalf("nodes = %+v, want finance still approved", nodes)
	}
}

func TestReopenNodeMarksReopened(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1"))
	if err := w.AddNode("doc-1", "finance", true); err != nil {
		t.Fatalf("AddNode failed: %v", err)
	}
	node, err := w.ReopenNode("doc-1", "finance")
	if err != nil {
		t.Fatalf("ReopenNode failed: %v", err)
	}
	if node.ID != "finance" || node.State != impl.NodeReopened {
		t.Fatalf("reopened node = %+v, want finance in reopened state", node)
	}
}

func TestReopenUnknownNodeRejected(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1"))
	if err := w.AddNode("doc-1", "finance", true); err != nil {
		t.Fatalf("AddNode failed: %v", err)
	}
	if _, err := w.ReopenNode("doc-1", "legal"); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("unknown node error = %v, want ErrNodeNotFound", err)
	}
}

func TestReopenOnlyApprovedNode(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1"))
	if err := w.AddNode("doc-1", "vetting", false); err != nil {
		t.Fatalf("AddNode failed: %v", err)
	}
	if _, err := w.ReopenNode("doc-1", "vetting"); !errors.Is(err, impl.ErrNodeNotApproved) {
		t.Fatalf("reopen pending node error = %v, want ErrNodeNotApproved", err)
	}
}

func TestVerifyDeltaReportsUndeclaredAndUnchanged(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1", "vendor", "acme"))
	mustSubmit(t, w, "doc-1")
	if err := w.UpdateField("doc-1", "amount", "2"); err != nil {
		t.Fatalf("UpdateField failed: %v", err)
	}
	result, err := w.VerifyDelta("doc-1", []string{"amount", "vendor"})
	if err != nil {
		t.Fatalf("VerifyDelta failed: %v", err)
	}
	if !result.Accepted || len(result.Undeclared) != 0 {
		t.Fatalf("result = %+v, want accepted with no undeclared fields", result)
	}
	if len(result.Unchanged) != 1 || result.Unchanged[0] != "vendor" {
		t.Fatalf("unchanged fields = %v, want [vendor]", result.Unchanged)
	}
	if history := w.ListHistory("doc-1"); len(history) != 1 {
		t.Fatalf("history length = %d, want 1 (verification must not submit)", len(history))
	}
	if current := mustCurrent(t, w, "doc-1"); current["amount"] != "2" {
		t.Fatalf("current amount = %q, want the edited draft 2", current["amount"])
	}
}

func TestGetDiffSummaryMatchesAcceptedResubmit(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1", "vendor", "acme", "note", "first"))
	mustSubmit(t, w, "doc-1")
	mustReject(t, w, "doc-1", "again")
	mustDeclare(t, w, "doc-1", "amount", "note")
	mustResubmit(t, w, "doc-1", fieldsOf("amount", "2", "vendor", "acme", "note", "third"))
	summary, err := w.GetDiffSummary("doc-1")
	if err != nil {
		t.Fatalf("GetDiffSummary failed: %v", err)
	}
	if summary.Seq != 2 {
		t.Fatalf("summary sequence = %d, want 2", summary.Seq)
	}
	if len(summary.ChangedFields) != 2 || summary.ChangedFields[0] != "amount" || summary.ChangedFields[1] != "note" {
		t.Fatalf("changed fields = %v, want [amount note]", summary.ChangedFields)
	}
	if len(summary.Declared) != 2 || summary.Declared[0] != "amount" || summary.Declared[1] != "note" {
		t.Fatalf("declared fields = %v, want [amount note]", summary.Declared)
	}
	if len(summary.Undeclared) != 0 {
		t.Fatalf("undeclared fields = %v, want none", summary.Undeclared)
	}
}

func TestListHistoryOrderAndExplainReject(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1"))
	mustSubmit(t, w, "doc-1")
	mustReject(t, w, "doc-1", "missing invoice")
	if reason := w.ExplainReject("doc-1"); !strings.Contains(reason, "missing invoice") {
		t.Fatalf("reject reason = %q, want it to mention the invoice", reason)
	}
	mustDeclare(t, w, "doc-1", "amount")
	mustResubmit(t, w, "doc-1", fieldsOf("amount", "2"))
	if reason := w.ExplainReject("doc-1"); reason != "" {
		t.Fatalf("reject reason after acceptance = %q, want empty", reason)
	}
	history := w.ListHistory("doc-1")
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
	if history[0].Seq != 1 || history[1].Seq != 2 {
		t.Fatalf("history sequences = %d, %d, want 1, 2", history[0].Seq, history[1].Seq)
	}
	if !history[0].Accepted || !history[1].Accepted {
		t.Fatalf("history = %+v, want both submissions accepted", history)
	}
}

func TestConcurrentResubmitSingleAccepted(t *testing.T) {
	w := newDeclarer(t, 3)
	mustCreate(t, w, "doc-1", fieldsOf("amount", "1", "vendor", "acme"))
	mustSubmit(t, w, "doc-1")
	mustReject(t, w, "doc-1", "again")
	mustDeclare(t, w, "doc-1", "amount")
	const workers = 2
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := w.ResubmitWithDelta("doc-1", fieldsOf("amount", "2", "vendor", "acme"))
			errs[idx] = err
		}(i)
	}
	wg.Wait()
	accepted := 0
	rejected := 0
	for i, err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrNoDeclaration):
			rejected++
		default:
			t.Fatalf("worker %d unexpected error: %v", i, err)
		}
	}
	if accepted != 1 || rejected != 1 {
		t.Fatalf("accepted=%d rejected=%d, want exactly one accepted and one rejected", accepted, rejected)
	}
	if history := w.ListHistory("doc-1"); len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
}
