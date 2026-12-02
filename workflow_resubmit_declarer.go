package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// WorkflowResubmitDeclarer checks that a resubmission declares every field it
// changed before the document leaves the rejected state.
type WorkflowResubmitDeclarer struct {
}

// NewWorkflowResubmitDeclarer builds a declarer with a resubmit cap.
func NewWorkflowResubmitDeclarer(maxResubmits int) *WorkflowResubmitDeclarer {
	return &WorkflowResubmitDeclarer{}
}

// CreateDocument creates one editable document from an initial field set.
func (w *WorkflowResubmitDeclarer) CreateDocument(docID string, fields FieldSet) error {
	return errNotImplemented
}

// UpdateField edits one field of the current draft.
func (w *WorkflowResubmitDeclarer) UpdateField(docID, key, value string) error {
	return errNotImplemented
}

// Submit records the first submission and makes it the comparison baseline.
func (w *WorkflowResubmitDeclarer) Submit(docID string) (Submission, error) {
	return Submission{}, errNotImplemented
}

// Reject returns one pending document with a reason.
func (w *WorkflowResubmitDeclarer) Reject(docID, reason string) error {
	return errNotImplemented
}

// DeclareChanged records which fields the next resubmission claims to change.
func (w *WorkflowResubmitDeclarer) DeclareChanged(docID string, fields ...string) ([]string, error) {
	return nil, errNotImplemented
}

// ResubmitWithDelta resubmits one rejected document with a changed field set.
func (w *WorkflowResubmitDeclarer) ResubmitWithDelta(docID string, fields FieldSet) (VerifyResult, error) {
	return VerifyResult{}, errNotImplemented
}

// VerifyDelta checks a declaration against the current draft without submitting.
func (w *WorkflowResubmitDeclarer) VerifyDelta(docID string, declared []string) (VerifyResult, error) {
	return VerifyResult{}, errNotImplemented
}

// GetDiffSummary returns the difference summary of the last accepted submission.
func (w *WorkflowResubmitDeclarer) GetDiffSummary(docID string) (DiffSummary, error) {
	return DiffSummary{}, errNotImplemented
}

// CurrentFields returns a copy of the current draft fields.
func (w *WorkflowResubmitDeclarer) CurrentFields(docID string) (FieldSet, error) {
	return nil, errNotImplemented
}

// DocumentState returns the state of one document.
func (w *WorkflowResubmitDeclarer) DocumentState(docID string) string {
	return ""
}

// LimitReached reports whether the document used up its resubmit budget.
func (w *WorkflowResubmitDeclarer) LimitReached(docID string) bool {
	return false
}

// ReopenNode explicitly reopens one approved node.
func (w *WorkflowResubmitDeclarer) ReopenNode(docID, nodeID string) (Node, error) {
	return Node{}, errNotImplemented
}

// ApproveNode records one decision on a pending or reopened node.
func (w *WorkflowResubmitDeclarer) ApproveNode(docID, nodeID, decision string) (Node, error) {
	return Node{}, errNotImplemented
}

// AddNode adds one approval node to a document.
func (w *WorkflowResubmitDeclarer) AddNode(docID, nodeID string, approved bool) error {
	return errNotImplemented
}

// Nodes lists every approval node of a document.
func (w *WorkflowResubmitDeclarer) Nodes(docID string) []Node {
	return nil
}

// ListHistory lists every accepted submission in order.
func (w *WorkflowResubmitDeclarer) ListHistory(docID string) []Submission {
	return nil
}

// ExplainReject returns the reason of the latest rejection.
func (w *WorkflowResubmitDeclarer) ExplainReject(docID string) string {
	return ""
}
