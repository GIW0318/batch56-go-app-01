package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidNode      = errors.New("invalid approval node")
	ErrNodeExists       = errors.New("approval node already exists")
	ErrNodeNotFound     = errors.New("approval node not found")
	ErrNodeState        = errors.New("approval node is not in a compatible state")
	ErrNodeCompleted    = errors.New("approval node is already completed")
	ErrOriginalWaiting  = errors.New("original node is waiting for an add-sign node")
	ErrInvalidApprover  = errors.New("approver does not own the node")
	ErrAddSignNotFound  = errors.New("add-sign node not found")
	ErrDepthExceeded    = errors.New("add-sign depth limit exceeded")
	ErrNoNesting        = errors.New("after-sign nodes cannot be nested")
	ErrDecisionNotFound = errors.New("decision not found")
	ErrInvalidDecision  = errors.New("invalid decision")
)

// Node kinds.
const (
	KindOriginal = "original"
	KindAddSign  = "addsign"
)

// Add-sign positions.
const (
	PositionBefore = "before"
	PositionAfter  = "after"
)

// Node states.
const (
	NodePending   = "pending"
	NodeWaiting   = "waiting"
	NodeCompleted = "completed"
	NodeCancelled = "cancelled"
)

// Decision roles.
const (
	RoleApprover = "approver"
	RoleSigner   = "signer"
)

// AddSignNode is one inserted approval node.
type AddSignNode struct {
	DocumentID   string
	NodeID       string
	SignerID     string
	TargetNodeID string
	Position     string
	State        string
	Depth        int
}

// PendingItem is one actionable node of a document.
type PendingItem struct {
	NodeID string
	Owner  string
	Kind   string
	State  string
	Depth  int
}

// Decision is one approval outcome stored against a node.
type Decision struct {
	DecisionID string
	DocumentID string
	NodeID     string
	Owner      string
	Role       string
	Outcome    string
}

// OwnerExplanation explains who owns one recorded decision.
type OwnerExplanation struct {
	DecisionID string
	Owner      string
	Role       string
	NodeID     string
}

// WorkflowAddsignInserter inserts before-sign and after-sign nodes around
// original approval nodes and keeps their decisions separately owned.
type WorkflowAddsignInserter struct {
}

// NewWorkflowAddsignInserter creates an inserter with a before-sign depth
// limit.
func NewWorkflowAddsignInserter(maxBeforeDepth int) *WorkflowAddsignInserter {
	return &WorkflowAddsignInserter{}
}

// RegisterNode registers one original approval node of a document.
func (w *WorkflowAddsignInserter) RegisterNode(documentID, nodeID, approver string) error {
	return errNotImplemented
}

// AddSignBefore inserts one add-sign node before the target node and makes
// the target wait.
func (w *WorkflowAddsignInserter) AddSignBefore(documentID, targetNodeID, signerID string) (AddSignNode, error) {
	return AddSignNode{}, errNotImplemented
}

// AddSignAfter inserts one add-sign node after the original node without
// blocking it.
func (w *WorkflowAddsignInserter) AddSignAfter(documentID, targetNodeID, signerID string) (AddSignNode, error) {
	return AddSignNode{}, errNotImplemented
}

// CompleteAddSign completes one add-sign node and records the signer decision.
func (w *WorkflowAddsignInserter) CompleteAddSign(documentID, addSignID, outcome string) (Decision, error) {
	return Decision{}, errNotImplemented
}

// ResumeOriginal resumes an original node whose before-sign work has finished.
func (w *WorkflowAddsignInserter) ResumeOriginal(documentID, originalNodeID string) error {
	return errNotImplemented
}

// ApproveOriginal completes an original node with the approver decision.
func (w *WorkflowAddsignInserter) ApproveOriginal(documentID, nodeID, approver, outcome string) (Decision, error) {
	return Decision{}, errNotImplemented
}

// CancelAddSign cancels one add-sign node.
func (w *WorkflowAddsignInserter) CancelAddSign(documentID, addSignID string) error {
	return errNotImplemented
}

// ListPending lists the actionable nodes of a document.
func (w *WorkflowAddsignInserter) ListPending(documentID string) []PendingItem {
	return nil
}

// GetDepth returns the current before-sign depth of one original node.
func (w *WorkflowAddsignInserter) GetDepth(documentID, originalNodeID string) int {
	return 0
}

// Decisions lists all recorded decisions of a document.
func (w *WorkflowAddsignInserter) Decisions(documentID string) []Decision {
	return nil
}

// ExplainOwner explains the owner and role of one decision.
func (w *WorkflowAddsignInserter) ExplainOwner(documentID, decisionID string) (OwnerExplanation, error) {
	return OwnerExplanation{}, errNotImplemented
}
