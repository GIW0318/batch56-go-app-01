package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-workflow-01"
)

func newInserter(t *testing.T, maxDepth int) *impl.WorkflowAddsignInserter {
	t.Helper()
	w := impl.NewWorkflowAddsignInserter(maxDepth)
	if w == nil {
		t.Fatal("NewWorkflowAddsignInserter returned nil")
	}
	return w
}

func mustRegisterNode(t *testing.T, w *impl.WorkflowAddsignInserter, documentID, nodeID, approver string) {
	t.Helper()
	if err := w.RegisterNode(documentID, nodeID, approver); err != nil {
		t.Fatalf("RegisterNode(%q, %q, %q) failed: %v", documentID, nodeID, approver, err)
	}
}

func mustAddSignBefore(t *testing.T, w *impl.WorkflowAddsignInserter, documentID, target, signer string) impl.AddSignNode {
	t.Helper()
	node, err := w.AddSignBefore(documentID, target, signer)
	if err != nil {
		t.Fatalf("AddSignBefore(%q, %q, %q) failed: %v", documentID, target, signer, err)
	}
	return node
}

func findPending(items []impl.PendingItem, nodeID string) (impl.PendingItem, bool) {
	for _, item := range items {
		if item.NodeID == nodeID {
			return item, true
		}
	}
	return impl.PendingItem{}, false
}

func TestRegisterNodeValidatesInput(t *testing.T) {
	w := newInserter(t, 3)
	if err := w.RegisterNode("", "n1", "alice"); !errors.Is(err, impl.ErrInvalidNode) {
		t.Fatalf("empty document error = %v, want ErrInvalidNode", err)
	}
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	if err := w.RegisterNode("doc-1", "orig", "bob"); !errors.Is(err, impl.ErrNodeExists) {
		t.Fatalf("duplicate node error = %v, want ErrNodeExists", err)
	}
}

func TestBeforeAddSignBlocksOriginal(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	if _, err := w.ApproveOriginal("doc-1", "orig", "alice", "approved"); !errors.Is(err, impl.ErrOriginalWaiting) {
		t.Fatalf("approve while waiting error = %v, want ErrOriginalWaiting", err)
	}
}

func TestCompleteBeforeAddSignResumesOriginal(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	sign := mustAddSignBefore(t, w, "doc-1", "orig", "carol")

	decision, err := w.CompleteAddSign("doc-1", sign.NodeID, "agree")
	if err != nil {
		t.Fatalf("CompleteAddSign failed: %v", err)
	}
	if decision.Owner != "carol" || decision.Role != impl.RoleSigner {
		t.Fatalf("sign decision = %+v, want owner carol with role signer", decision)
	}
	approved, err := w.ApproveOriginal("doc-1", "orig", "alice", "approved")
	if err != nil {
		t.Fatalf("ApproveOriginal after add-sign completion failed: %v", err)
	}
	if approved.Owner != "alice" || approved.Role != impl.RoleApprover {
		t.Fatalf("original decision = %+v, want owner alice with role approver", approved)
	}
}

func TestAddSignAfterCreatesPendingNode(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	node, err := w.AddSignAfter("doc-1", "orig", "dave")
	if err != nil {
		t.Fatalf("AddSignAfter failed: %v", err)
	}
	if node.Position != impl.PositionAfter || node.State != impl.NodePending {
		t.Fatalf("after-sign node = %+v, want a pending after node", node)
	}
	if node.SignerID != "dave" || node.TargetNodeID != "orig" {
		t.Fatalf("after-sign node = %+v, want signer dave after orig", node)
	}
	item, ok := findPending(w.ListPending("doc-1"), node.NodeID)
	if !ok {
		t.Fatalf("pending list does not contain the after-sign node %q", node.NodeID)
	}
	if item.Kind != impl.KindAddSign {
		t.Fatalf("pending kind = %q, want %q", item.Kind, impl.KindAddSign)
	}
}

func TestDuplicateAddSignKeepsSingleNode(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	first := mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	second := mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	if second.NodeID != first.NodeID {
		t.Fatalf("duplicate add-sign node = %q, want the original %q", second.NodeID, first.NodeID)
	}
	count := 0
	for _, item := range w.ListPending("doc-1") {
		if item.Kind == impl.KindAddSign && item.Owner == "carol" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("carol add-sign nodes = %d, want 1", count)
	}
}

func TestBeforeAddSignDepthLimit(t *testing.T) {
	w := newInserter(t, 2)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	first := mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	second := mustAddSignBefore(t, w, "doc-1", first.NodeID, "dave")
	if _, err := w.AddSignBefore("doc-1", second.NodeID, "erin"); !errors.Is(err, impl.ErrDepthExceeded) {
		t.Fatalf("depth overflow error = %v, want ErrDepthExceeded", err)
	}
}

func TestAddSignAfterOnAddSignNodeRejected(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	sign := mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	if _, err := w.AddSignAfter("doc-1", sign.NodeID, "dave"); !errors.Is(err, impl.ErrNoNesting) {
		t.Fatalf("after-sign nesting error = %v, want ErrNoNesting", err)
	}
}

func TestApproveOriginalRecordsOwner(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	decision, err := w.ApproveOriginal("doc-1", "orig", "alice", "approved")
	if err != nil {
		t.Fatalf("ApproveOriginal failed: %v", err)
	}
	if decision.Owner != "alice" || decision.Role != impl.RoleApprover || decision.NodeID != "orig" {
		t.Fatalf("decision = %+v, want alice as approver of orig", decision)
	}
	if len(w.Decisions("doc-1")) != 1 {
		t.Fatalf("decisions = %d, want 1", len(w.Decisions("doc-1")))
	}
}

func TestAddSignDecisionOwnerIsSigner(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	sign := mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	decision, err := w.CompleteAddSign("doc-1", sign.NodeID, "agree")
	if err != nil {
		t.Fatalf("CompleteAddSign failed: %v", err)
	}
	explained, err := w.ExplainOwner("doc-1", decision.DecisionID)
	if err != nil {
		t.Fatalf("ExplainOwner failed: %v", err)
	}
	if explained.Owner != "carol" || explained.Role != impl.RoleSigner {
		t.Fatalf("explanation = %+v, want owner carol with role signer", explained)
	}
	if explained.NodeID != sign.NodeID {
		t.Fatalf("explanation node = %q, want the add-sign node %q", explained.NodeID, sign.NodeID)
	}
}

func TestApproveOriginalTwiceRejected(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	if _, err := w.ApproveOriginal("doc-1", "orig", "alice", "approved"); err != nil {
		t.Fatalf("first approval failed: %v", err)
	}
	if _, err := w.ApproveOriginal("doc-1", "orig", "alice", "approved"); !errors.Is(err, impl.ErrNodeCompleted) {
		t.Fatalf("second approval error = %v, want ErrNodeCompleted", err)
	}
}

func TestCompleteAddSignUnknown(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	if _, err := w.CompleteAddSign("doc-1", "ghost", "agree"); !errors.Is(err, impl.ErrAddSignNotFound) {
		t.Fatalf("unknown add-sign completion error = %v, want ErrAddSignNotFound", err)
	}
}

func TestCancelAddSignUnknown(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	if err := w.CancelAddSign("doc-1", "ghost"); !errors.Is(err, impl.ErrAddSignNotFound) {
		t.Fatalf("unknown add-sign cancellation error = %v, want ErrAddSignNotFound", err)
	}
}

func TestListPendingExcludesWaitingOriginal(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	sign := mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	items := w.ListPending("doc-1")
	if _, ok := findPending(items, "orig"); ok {
		t.Fatal("waiting original node still appears in the pending list")
	}
	if _, ok := findPending(items, sign.NodeID); !ok {
		t.Fatalf("add-sign node %q is missing from the pending list", sign.NodeID)
	}
}

func TestExplainOwnerRejectsUnknownDecision(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	if _, err := w.ExplainOwner("doc-1", "ghost"); !errors.Is(err, impl.ErrDecisionNotFound) {
		t.Fatalf("unknown decision error = %v, want ErrDecisionNotFound", err)
	}
}

func TestGetDepthCountsNestedBeforeAddSigns(t *testing.T) {
	w := newInserter(t, 3)
	mustRegisterNode(t, w, "doc-1", "orig", "alice")
	first := mustAddSignBefore(t, w, "doc-1", "orig", "carol")
	mustAddSignBefore(t, w, "doc-1", first.NodeID, "dave")
	if depth := w.GetDepth("doc-1", "orig"); depth != 2 {
		t.Fatalf("depth = %d, want 2 for two nested before-sign nodes", depth)
	}
}
