package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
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
	mu             sync.Mutex
	maxBeforeDepth int
	documents      map[string]*documentState
	nextAddSignID  uint64
	nextDecisionID uint64
}

type documentState struct {
	nodes        map[string]*nodeRecord
	nodeOrder    []string
	decisions    []Decision
	decisionByID map[string]Decision
}

type nodeRecord struct {
	nodeID         string
	owner          string
	kind           string
	position       string
	state          string
	parentNodeID   string
	rootOriginalID string
	depth          int
}

// NewWorkflowAddsignInserter creates an inserter with a before-sign depth
// limit.
func NewWorkflowAddsignInserter(maxBeforeDepth int) *WorkflowAddsignInserter {
	return &WorkflowAddsignInserter{
		maxBeforeDepth: maxBeforeDepth,
		documents:      make(map[string]*documentState),
	}
}

// RegisterNode registers one original approval node of a document.
func (w *WorkflowAddsignInserter) RegisterNode(documentID, nodeID, approver string) error {
	if isBlank(documentID) || isBlank(nodeID) || isBlank(approver) {
		return ErrInvalidNode
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc != nil {
		if _, exists := doc.nodes[nodeID]; exists {
			return ErrNodeExists
		}
	} else {
		doc = newDocumentState()
		w.documents[documentID] = doc
	}

	doc.nodes[nodeID] = &nodeRecord{
		nodeID:         nodeID,
		owner:          approver,
		kind:           KindOriginal,
		state:          NodePending,
		rootOriginalID: nodeID,
	}
	doc.nodeOrder = append(doc.nodeOrder, nodeID)
	return nil
}

// AddSignBefore inserts one add-sign node before the target node and makes
// the target wait.
func (w *WorkflowAddsignInserter) AddSignBefore(documentID, targetNodeID, signerID string) (AddSignNode, error) {
	if isBlank(documentID) || isBlank(targetNodeID) || isBlank(signerID) {
		return AddSignNode{}, ErrInvalidNode
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return AddSignNode{}, ErrNodeNotFound
	}
	target, exists := doc.nodes[targetNodeID]
	if !exists {
		return AddSignNode{}, ErrNodeNotFound
	}
	if target.kind == KindAddSign && target.position == PositionAfter {
		return AddSignNode{}, ErrNoNesting
	}

	rootOriginalID := target.rootOriginalID
	if target.kind == KindOriginal {
		rootOriginalID = target.nodeID
	}
	if existing := doc.findSignature(rootOriginalID, signerID, PositionBefore); existing != nil {
		return existing.addSignNode(documentID), nil
	}

	switch target.state {
	case NodePending:
	case NodeCompleted:
		return AddSignNode{}, ErrNodeCompleted
	case NodeCancelled:
		return AddSignNode{}, ErrNodeState
	default:
		return AddSignNode{}, ErrNodeState
	}

	depth := doc.beforeDepthTo(target)
	newDepth := depth + 1
	if newDepth > w.maxBeforeDepth {
		return AddSignNode{}, ErrDepthExceeded
	}

	nodeID := w.newAddSignIDLocked(doc)
	node := &nodeRecord{
		nodeID:         nodeID,
		owner:          signerID,
		kind:           KindAddSign,
		position:       PositionBefore,
		state:          NodePending,
		parentNodeID:   target.nodeID,
		rootOriginalID: rootOriginalID,
		depth:          newDepth,
	}
	doc.nodes[nodeID] = node
	doc.nodeOrder = append(doc.nodeOrder, nodeID)
	target.state = NodeWaiting
	return node.addSignNode(documentID), nil
}

// AddSignAfter inserts one add-sign node after the original node without
// blocking it.
func (w *WorkflowAddsignInserter) AddSignAfter(documentID, targetNodeID, signerID string) (AddSignNode, error) {
	if isBlank(documentID) || isBlank(targetNodeID) || isBlank(signerID) {
		return AddSignNode{}, ErrInvalidNode
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return AddSignNode{}, ErrNodeNotFound
	}
	target, exists := doc.nodes[targetNodeID]
	if !exists {
		return AddSignNode{}, ErrNodeNotFound
	}
	if target.kind != KindOriginal {
		return AddSignNode{}, ErrNoNesting
	}

	if existing := doc.findSignature(target.nodeID, signerID, PositionAfter); existing != nil {
		return existing.addSignNode(documentID), nil
	}

	switch target.state {
	case NodePending, NodeWaiting:
	case NodeCompleted:
		return AddSignNode{}, ErrNodeCompleted
	default:
		return AddSignNode{}, ErrNodeState
	}

	nodeID := w.newAddSignIDLocked(doc)
	node := &nodeRecord{
		nodeID:         nodeID,
		owner:          signerID,
		kind:           KindAddSign,
		position:       PositionAfter,
		state:          NodePending,
		parentNodeID:   target.nodeID,
		rootOriginalID: target.nodeID,
	}
	doc.nodes[nodeID] = node
	doc.nodeOrder = append(doc.nodeOrder, nodeID)
	return node.addSignNode(documentID), nil
}

// CompleteAddSign completes one add-sign node and records the signer decision.
func (w *WorkflowAddsignInserter) CompleteAddSign(documentID, addSignID, outcome string) (Decision, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return Decision{}, ErrAddSignNotFound
	}
	node, exists := doc.nodes[addSignID]
	if !exists || node.kind != KindAddSign {
		return Decision{}, ErrAddSignNotFound
	}
	if isBlank(outcome) {
		return Decision{}, ErrInvalidDecision
	}

	switch node.state {
	case NodePending:
	case NodeCompleted:
		return Decision{}, ErrNodeCompleted
	default:
		return Decision{}, ErrNodeState
	}

	decision := w.newDecisionLocked(doc, documentID, node, outcome)
	node.state = NodeCompleted
	if node.position == PositionBefore {
		doc.resumeParentIfReady(node.parentNodeID)
	}
	return decision, nil
}

// ResumeOriginal resumes an original node whose before-sign work has finished.
func (w *WorkflowAddsignInserter) ResumeOriginal(documentID, originalNodeID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return ErrNodeNotFound
	}
	node, exists := doc.nodes[originalNodeID]
	if !exists || node.kind != KindOriginal {
		return ErrNodeNotFound
	}

	switch node.state {
	case NodeCompleted:
		return ErrNodeCompleted
	case NodeCancelled:
		return ErrNodeState
	}

	if doc.hasActiveBeforeChild(node.nodeID) {
		node.state = NodeWaiting
		return ErrOriginalWaiting
	}
	node.state = NodePending
	return nil
}

// ApproveOriginal completes an original node with the approver decision.
func (w *WorkflowAddsignInserter) ApproveOriginal(documentID, nodeID, approver, outcome string) (Decision, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return Decision{}, ErrNodeNotFound
	}
	node, exists := doc.nodes[nodeID]
	if !exists || node.kind != KindOriginal {
		return Decision{}, ErrNodeNotFound
	}
	if node.state == NodeCompleted {
		return Decision{}, ErrNodeCompleted
	}
	if node.state == NodeCancelled {
		return Decision{}, ErrNodeState
	}
	if node.state == NodeWaiting || doc.hasActiveBeforeChild(node.nodeID) {
		node.state = NodeWaiting
		return Decision{}, ErrOriginalWaiting
	}
	if approver != node.owner {
		return Decision{}, ErrInvalidApprover
	}
	if isBlank(outcome) {
		return Decision{}, ErrInvalidDecision
	}

	decision := w.newDecisionLocked(doc, documentID, node, outcome)
	node.state = NodeCompleted
	return decision, nil
}

// CancelAddSign cancels one add-sign node.
func (w *WorkflowAddsignInserter) CancelAddSign(documentID, addSignID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return ErrAddSignNotFound
	}
	node, exists := doc.nodes[addSignID]
	if !exists || node.kind != KindAddSign {
		return ErrAddSignNotFound
	}

	switch node.state {
	case NodePending:
	case NodeCompleted:
		return ErrNodeCompleted
	default:
		return ErrNodeState
	}

	node.state = NodeCancelled
	if node.position == PositionBefore {
		doc.resumeParentIfReady(node.parentNodeID)
	}
	return nil
}

// ListPending lists the actionable nodes of a document.
func (w *WorkflowAddsignInserter) ListPending(documentID string) []PendingItem {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return []PendingItem{}
	}

	items := make([]PendingItem, 0)
	for _, nodeID := range doc.nodeOrder {
		node := doc.nodes[nodeID]
		if node == nil || node.state != NodePending {
			continue
		}
		if doc.hasActiveBeforeChild(node.nodeID) {
			continue
		}

		depth := 0
		if node.kind == KindAddSign && node.position == PositionBefore {
			depth = doc.currentBeforeDepth(node)
		}
		items = append(items, PendingItem{
			NodeID: node.nodeID,
			Owner:  node.owner,
			Kind:   node.kind,
			State:  node.state,
			Depth:  depth,
		})
	}
	return items
}

// GetDepth returns the current before-sign depth of one original node.
func (w *WorkflowAddsignInserter) GetDepth(documentID, originalNodeID string) int {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return 0
	}
	node := doc.nodes[originalNodeID]
	if node == nil || node.kind != KindOriginal {
		return 0
	}
	if node.state == NodeCompleted || node.state == NodeCancelled {
		return 0
	}
	return doc.maxBeforeChain(node.nodeID)
}

// Decisions lists all recorded decisions of a document.
func (w *WorkflowAddsignInserter) Decisions(documentID string) []Decision {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return []Decision{}
	}
	out := make([]Decision, len(doc.decisions))
	copy(out, doc.decisions)
	return out
}

// ExplainOwner explains the owner and role of one decision.
func (w *WorkflowAddsignInserter) ExplainOwner(documentID, decisionID string) (OwnerExplanation, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := w.documents[documentID]
	if doc == nil {
		return OwnerExplanation{}, ErrDecisionNotFound
	}
	decision, exists := doc.decisionByID[decisionID]
	if !exists {
		return OwnerExplanation{}, ErrDecisionNotFound
	}
	return OwnerExplanation{
		DecisionID: decision.DecisionID,
		Owner:      decision.Owner,
		Role:       decision.Role,
		NodeID:     decision.NodeID,
	}, nil
}

func newDocumentState() *documentState {
	return &documentState{
		nodes:        make(map[string]*nodeRecord),
		nodeOrder:    make([]string, 0),
		decisions:    make([]Decision, 0),
		decisionByID: make(map[string]Decision),
	}
}

func (w *WorkflowAddsignInserter) newAddSignIDLocked(doc *documentState) string {
	for {
		w.nextAddSignID++
		nodeID := fmt.Sprintf("addsign-%d", w.nextAddSignID)
		if _, exists := doc.nodes[nodeID]; !exists {
			return nodeID
		}
	}
}

func (w *WorkflowAddsignInserter) newDecisionLocked(doc *documentState, documentID string, node *nodeRecord, outcome string) Decision {
	w.nextDecisionID++
	role := RoleSigner
	if node.kind == KindOriginal {
		role = RoleApprover
	}
	decision := Decision{
		DecisionID: fmt.Sprintf("decision-%d", w.nextDecisionID),
		DocumentID: documentID,
		NodeID:     node.nodeID,
		Owner:      node.owner,
		Role:       role,
		Outcome:    outcome,
	}
	doc.decisions = append(doc.decisions, decision)
	doc.decisionByID[decision.DecisionID] = decision
	return decision
}

func (doc *documentState) findSignature(rootOriginalID, signerID, position string) *nodeRecord {
	for _, nodeID := range doc.nodeOrder {
		node := doc.nodes[nodeID]
		if node == nil {
			continue
		}
		if node.kind == KindAddSign &&
			node.rootOriginalID == rootOriginalID &&
			node.owner == signerID &&
			node.position == position {
			return node
		}
	}
	return nil
}

func (doc *documentState) hasActiveBeforeChild(parentNodeID string) bool {
	for _, nodeID := range doc.nodeOrder {
		node := doc.nodes[nodeID]
		if node == nil || node.kind != KindAddSign || node.position != PositionBefore {
			continue
		}
		if node.parentNodeID == parentNodeID && isActiveState(node.state) {
			return true
		}
	}
	return false
}

func (doc *documentState) resumeParentIfReady(parentNodeID string) {
	parent := doc.nodes[parentNodeID]
	if parent == nil {
		return
	}
	if doc.hasActiveBeforeChild(parentNodeID) {
		if parent.state != NodeCompleted && parent.state != NodeCancelled {
			parent.state = NodeWaiting
		}
		return
	}
	if parent.state == NodeWaiting {
		parent.state = NodePending
	}
}

func (doc *documentState) beforeDepthTo(target *nodeRecord) int {
	if target.kind == KindOriginal {
		return 0
	}

	depth := 0
	for node := target; node != nil && node.kind == KindAddSign && node.position == PositionBefore; {
		if isActiveState(node.state) {
			depth++
		}
		node = doc.nodes[node.parentNodeID]
	}
	return depth
}

func (doc *documentState) currentBeforeDepth(node *nodeRecord) int {
	depth := 0
	for current := node; current != nil; current = doc.nodes[current.parentNodeID] {
		if current.kind == KindAddSign && current.position == PositionBefore && isActiveState(current.state) {
			depth++
		}
	}
	return depth
}

func (doc *documentState) maxBeforeChain(parentNodeID string) int {
	maxDepth := 0
	for _, nodeID := range doc.nodeOrder {
		node := doc.nodes[nodeID]
		if node == nil || node.kind != KindAddSign || node.position != PositionBefore {
			continue
		}
		if node.parentNodeID != parentNodeID || !isActiveState(node.state) {
			continue
		}
		depth := 1 + doc.maxBeforeChain(node.nodeID)
		if depth > maxDepth {
			maxDepth = depth
		}
	}
	return maxDepth
}

func (node *nodeRecord) addSignNode(documentID string) AddSignNode {
	return AddSignNode{
		DocumentID:   documentID,
		NodeID:       node.nodeID,
		SignerID:     node.owner,
		TargetNodeID: node.parentNodeID,
		Position:     node.position,
		State:        node.state,
		Depth:        node.depth,
	}
}

func isActiveState(state string) bool {
	return state == NodePending || state == NodeWaiting
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}
