package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidDocumentID   = errors.New("invalid document id")
	ErrDocumentExists      = errors.New("document already exists")
	ErrDocumentNotFound    = errors.New("document not found")
	ErrInvalidFields       = errors.New("fields must not be empty")
	ErrInvalidState        = errors.New("document is not in a resubmittable state")
	ErrNoDeclaration       = errors.New("changed fields were not declared")
	ErrUndeclaredChange    = errors.New("undeclared field changed")
	ErrResubmitLimit       = errors.New("resubmit limit reached")
	ErrNoHistory           = errors.New("document has no accepted submission")
	ErrNodeNotFound        = errors.New("approval node not found")
	ErrNodeNotApproved     = errors.New("approval node is not approved")
	ErrNodeAlreadyApproved = errors.New("approval node is already approved")
	ErrInvalidDecision     = errors.New("decision must not be empty")
)

const (
	DocDraft    = "draft"
	DocPending  = "pending"
	DocRejected = "rejected"

	NodePending  = "pending"
	NodeApproved = "approved"
	NodeReopened = "reopened"
)

// FieldSet is the editable field map of one document.
type FieldSet map[string]string

// Submission is one accepted submission kept in history.
type Submission struct {
	Seq      int
	Fields   FieldSet
	Declared []string
	Accepted bool
}

// VerifyResult is the field-by-field verdict of one delta check.
type VerifyResult struct {
	Accepted   bool
	Undeclared []string
	Unchanged  []string
	Warnings   []string
}

// DiffSummary is the stored difference summary of one accepted submission.
type DiffSummary struct {
	Seq           int
	ChangedFields []string
	Declared      []string
	Undeclared    []string
}

// Node is one approval node of a document.
type Node struct {
	ID       string
	State    string
	Decision string
	ReadOnly bool
}

// resubmitTicket is the one-shot declaration round of one rejection cycle.
type resubmitTicket int

const (
	ticketNone resubmitTicket = iota
	ticketActive
	ticketConsumed
)

// document is the per-document aggregate guarded by the declarer mutex.
type document struct {
	state        string
	current      FieldSet
	baseline     FieldSet
	history      []Submission
	rejectReason string
	declared     []string
	ticket       resubmitTicket
	resubmits    int
	lastSummary  DiffSummary
	nodes        []*Node
	nodeIndex    map[string]*Node
}

// WorkflowResubmitDeclarer checks that a resubmission declares every field it
// changed before the document leaves the rejected state.
type WorkflowResubmitDeclarer struct {
	maxResubmits int
	mu           sync.Mutex
	docs         map[string]*document
}

// NewWorkflowResubmitDeclarer builds a declarer with a resubmit cap.
func NewWorkflowResubmitDeclarer(maxResubmits int) *WorkflowResubmitDeclarer {
	return &WorkflowResubmitDeclarer{
		maxResubmits: maxResubmits,
		docs:         make(map[string]*document),
	}
}

func cloneFieldSet(in FieldSet) FieldSet {
	out := make(FieldSet, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneStringSlice(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneSubmission(in Submission) Submission {
	out := in
	out.Fields = cloneFieldSet(in.Fields)
	out.Declared = cloneStringSlice(in.Declared)
	return out
}

// normalizeNames returns the sorted, de-duplicated, non-empty field names.
func normalizeNames(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// diffFields returns every field whose value differs between the last
// submission baseline and the incoming submission. Added or removed keys
// count as changes; equal values do not. The result is sorted by field name.
func diffFields(baseline, incoming FieldSet) []string {
	changed := make([]string, 0)
	for key, next := range incoming {
		previous, ok := baseline[key]
		if !ok || previous != next {
			changed = append(changed, key)
		}
	}
	for key := range baseline {
		if _, ok := incoming[key]; !ok {
			changed = append(changed, key)
		}
	}
	sort.Strings(changed)
	return changed
}

// classifyDelta splits the changed fields into undeclared changes and declared
// fields that did not actually change. Both lists are sorted.
func classifyDelta(changed, declared []string) (undeclared, unchanged []string) {
	undeclared = make([]string, 0)
	unchanged = make([]string, 0)

	declaredSet := make(map[string]struct{}, len(declared))
	for _, name := range declared {
		declaredSet[name] = struct{}{}
	}
	changedSet := make(map[string]struct{}, len(changed))
	for _, name := range changed {
		changedSet[name] = struct{}{}
	}
	for _, name := range changed {
		if _, ok := declaredSet[name]; !ok {
			undeclared = append(undeclared, name)
		}
	}
	for _, name := range declared {
		if _, ok := changedSet[name]; !ok {
			unchanged = append(unchanged, name)
		}
	}
	sort.Strings(undeclared)
	sort.Strings(unchanged)
	return undeclared, unchanged
}

// unchangedWarnings builds stable, field-name-bearing hints for declared but
// unchanged fields. These never block a resubmission.
func unchangedWarnings(unchanged []string) []string {
	warnings := make([]string, 0, len(unchanged))
	for _, name := range unchanged {
		warnings = append(warnings, fmt.Sprintf(
			"declared field %q did not change compared with the last submission", name))
	}
	return warnings
}

// CreateDocument creates one editable document from an initial field set.
func (w *WorkflowResubmitDeclarer) CreateDocument(docID string, fields FieldSet) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.docs == nil {
		w.docs = make(map[string]*document)
	}
	if docID == "" {
		return ErrInvalidDocumentID
	}
	if len(fields) == 0 {
		return ErrInvalidFields
	}
	if _, exists := w.docs[docID]; exists {
		return fmt.Errorf("%w: %s", ErrDocumentExists, docID)
	}

	w.docs[docID] = &document{
		state:     DocDraft,
		current:   cloneFieldSet(fields),
		ticket:    ticketNone,
		nodes:     make([]*Node, 0),
		nodeIndex: make(map[string]*Node),
	}
	return nil
}

// UpdateField edits one field of the current working draft.
func (w *WorkflowResubmitDeclarer) UpdateField(docID, key, value string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return ErrDocumentNotFound
	}
	if doc.current == nil {
		doc.current = make(FieldSet)
	}
	doc.current[key] = value
	return nil
}

// Submit records the first submission and makes it the comparison baseline.
func (w *WorkflowResubmitDeclarer) Submit(docID string) (Submission, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return Submission{}, ErrDocumentNotFound
	}
	if doc.state != DocDraft {
		return Submission{}, fmt.Errorf("%w: %s is %s", ErrInvalidState, docID, doc.state)
	}

	seq := len(doc.history) + 1
	submission := Submission{
		Seq:      seq,
		Fields:   cloneFieldSet(doc.current),
		Declared: make([]string, 0),
		Accepted: true,
	}
	doc.history = append(doc.history, submission)
	doc.baseline = cloneFieldSet(doc.current)
	doc.state = DocPending
	doc.rejectReason = ""
	doc.lastSummary = DiffSummary{
		Seq:           seq,
		ChangedFields: make([]string, 0),
		Declared:      make([]string, 0),
		Undeclared:    make([]string, 0),
	}
	return cloneSubmission(submission), nil
}

// Reject marks a submitted document as rejected with the latest reason and
// opens a fresh one-shot declaration round for the next resubmission.
func (w *WorkflowResubmitDeclarer) Reject(docID, reason string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return ErrDocumentNotFound
	}

	doc.state = DocRejected
	doc.rejectReason = reason
	doc.ticket = ticketNone
	doc.declared = nil
	return nil
}

// DeclareChanged records which fields the next resubmission claims to change.
// The returned list is sorted and de-duplicated.
func (w *WorkflowResubmitDeclarer) DeclareChanged(docID string, fields ...string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return nil, ErrDocumentNotFound
	}

	declared := normalizeNames(fields)
	doc.declared = declared
	doc.ticket = ticketActive
	return cloneStringSlice(declared), nil
}

// ResubmitWithDelta resubmits one rejected document with a changed field set.
// The declaration check, field delta, baseline update and history append all
// run inside one critical section.
func (w *WorkflowResubmitDeclarer) ResubmitWithDelta(docID string, fields FieldSet) (VerifyResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return VerifyResult{}, ErrDocumentNotFound
	}

	// The declaration is a one-shot ticket per rejection round. A missing or
	// already consumed ticket means no usable declaration exists; the
	// concurrent loser observes exactly this after the winner consumes it.
	if doc.ticket != ticketActive {
		return VerifyResult{
			Accepted:   false,
			Undeclared: make([]string, 0),
			Unchanged:  make([]string, 0),
			Warnings:   make([]string, 0),
		}, fmt.Errorf("%w: %s", ErrNoDeclaration, docID)
	}

	if doc.state != DocRejected {
		return VerifyResult{}, fmt.Errorf("%w: %s is %s", ErrInvalidState, docID, doc.state)
	}

	if doc.resubmits >= w.maxResubmits {
		return VerifyResult{}, fmt.Errorf("%w: %s: %d resubmission(s) used, cap %d",
			ErrResubmitLimit, docID, doc.resubmits, w.maxResubmits)
	}

	declared := cloneStringSlice(doc.declared)
	incoming := cloneFieldSet(fields)
	changed := diffFields(doc.baseline, incoming)
	undeclared, unchanged := classifyDelta(changed, declared)

	result := VerifyResult{
		Accepted:   len(undeclared) == 0,
		Undeclared: undeclared,
		Unchanged:  unchanged,
		Warnings:   unchangedWarnings(unchanged),
	}

	if len(undeclared) > 0 {
		// Whole-order rejection: keep the declaration ticket and leave the
		// state, baseline, history and current draft untouched.
		return result, fmt.Errorf("%w: undeclared field(s): %s",
			ErrUndeclaredChange, strings.Join(undeclared, ", "))
	}

	// Commit the accepted resubmission together with the verdict above.
	doc.ticket = ticketConsumed
	doc.declared = nil
	doc.resubmits++

	seq := len(doc.history) + 1
	submission := Submission{
		Seq:      seq,
		Fields:   cloneFieldSet(incoming),
		Declared: cloneStringSlice(declared),
		Accepted: true,
	}
	doc.history = append(doc.history, submission)

	doc.current = cloneFieldSet(incoming)
	doc.baseline = cloneFieldSet(incoming)
	doc.lastSummary = DiffSummary{
		Seq:           seq,
		ChangedFields: changed,
		Declared:      cloneStringSlice(declared),
		Undeclared:    make([]string, 0),
	}
	doc.state = DocPending
	doc.rejectReason = ""

	return result, nil
}

// VerifyDelta checks a declaration against the current draft without
// submitting, consuming the declaration or changing the baseline.
func (w *WorkflowResubmitDeclarer) VerifyDelta(docID string, declared []string) (VerifyResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return VerifyResult{}, ErrDocumentNotFound
	}

	declaredNames := normalizeNames(declared)
	changed := diffFields(doc.baseline, doc.current)
	undeclared, unchanged := classifyDelta(changed, declaredNames)

	return VerifyResult{
		Accepted:   len(undeclared) == 0,
		Undeclared: undeclared,
		Unchanged:  unchanged,
		Warnings:   unchangedWarnings(unchanged),
	}, nil
}

// GetDiffSummary returns the field-delta summary of the latest accepted
// submission.
func (w *WorkflowResubmitDeclarer) GetDiffSummary(docID string) (DiffSummary, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return DiffSummary{}, ErrDocumentNotFound
	}
	if len(doc.history) == 0 {
		return DiffSummary{}, fmt.Errorf("%w: %s", ErrNoHistory, docID)
	}

	summary := doc.lastSummary
	summary.ChangedFields = cloneStringSlice(doc.lastSummary.ChangedFields)
	summary.Declared = cloneStringSlice(doc.lastSummary.Declared)
	summary.Undeclared = cloneStringSlice(doc.lastSummary.Undeclared)
	return summary, nil
}

// CurrentFields returns a copy of the current draft fields.
func (w *WorkflowResubmitDeclarer) CurrentFields(docID string) (FieldSet, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return nil, ErrDocumentNotFound
	}
	return cloneFieldSet(doc.current), nil
}

// DocumentState returns the state of one document.
func (w *WorkflowResubmitDeclarer) DocumentState(docID string) string {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return ""
	}
	return doc.state
}

// LimitReached reports whether the document used up its resubmit budget.
func (w *WorkflowResubmitDeclarer) LimitReached(docID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return false
	}
	return doc.resubmits >= w.maxResubmits
}

// ReopenNode explicitly reopens one approved node so it can be approved
// again. Resubmission itself never reopens nodes.
func (w *WorkflowResubmitDeclarer) ReopenNode(docID, nodeID string) (Node, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return Node{}, ErrDocumentNotFound
	}
	node, ok := doc.nodeIndex[nodeID]
	if !ok {
		return Node{}, fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
	}
	if node.State != NodeApproved {
		return Node{}, fmt.Errorf("%w: node %s is %s", ErrNodeNotApproved, nodeID, node.State)
	}

	node.State = NodeReopened
	node.ReadOnly = false
	return *node, nil
}

// ApproveNode records one decision on a pending or reopened node.
func (w *WorkflowResubmitDeclarer) ApproveNode(docID, nodeID, decision string) (Node, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return Node{}, ErrDocumentNotFound
	}
	node, ok := doc.nodeIndex[nodeID]
	if !ok {
		return Node{}, fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
	}
	if strings.TrimSpace(decision) == "" {
		return Node{}, ErrInvalidDecision
	}
	if node.State == NodeApproved {
		return Node{}, fmt.Errorf("%w: %s", ErrNodeAlreadyApproved, nodeID)
	}

	node.State = NodeApproved
	node.Decision = decision
	node.ReadOnly = true
	return *node, nil
}

// AddNode adds one approval node to a document. An approved node keeps its
// approved decision record until an explicit ReopenNode action.
func (w *WorkflowResubmitDeclarer) AddNode(docID, nodeID string, approved bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return ErrDocumentNotFound
	}
	if _, exists := doc.nodeIndex[nodeID]; exists {
		return fmt.Errorf("%w: node %s", ErrNodeAlreadyApproved, nodeID)
	}

	node := &Node{
		ID:       nodeID,
		State:    NodePending,
		ReadOnly: false,
	}
	if approved {
		node.State = NodeApproved
		node.ReadOnly = true
	}
	doc.nodes = append(doc.nodes, node)
	doc.nodeIndex[nodeID] = node
	return nil
}

// Nodes lists every approval node of a document in insertion order.
func (w *WorkflowResubmitDeclarer) Nodes(docID string) []Node {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return nil
	}
	nodes := make([]Node, 0, len(doc.nodes))
	for _, node := range doc.nodes {
		nodes = append(nodes, *node)
	}
	return nodes
}

// ListHistory lists every submitted record in ascending sequence order.
func (w *WorkflowResubmitDeclarer) ListHistory(docID string) []Submission {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return nil
	}
	history := make([]Submission, 0, len(doc.history))
	for _, submission := range doc.history {
		history = append(history, cloneSubmission(submission))
	}
	return history
}

// ExplainReject returns the reason of the latest rejection.
func (w *WorkflowResubmitDeclarer) ExplainReject(docID string) string {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc, ok := w.docs[docID]
	if !ok {
		return ""
	}
	return doc.rejectReason
}
