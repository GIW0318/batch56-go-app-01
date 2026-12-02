package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRecusal      = errors.New("invalid recusal declaration")
	ErrRecusalOverlap      = errors.New("recusal interval overlaps an existing entry")
	ErrRecusalLimitReached = errors.New("approver reached the recusal entry limit")
	ErrInvalidDocument     = errors.New("invalid document")
	ErrDocumentExists      = errors.New("document already registered")
	ErrDocumentNotFound    = errors.New("document not found")
	ErrNoEligibleApprover  = errors.New("no eligible approver")
	ErrMustRecuse          = errors.New("approver must recuse from this document")
	ErrInvalidApprover     = errors.New("invalid approver id")
	ErrNodeDecided         = errors.New("node already has a decision")
	ErrDecisionExists      = errors.New("decision already recorded")
	ErrDecisionNotFound    = errors.New("decision not found")
	ErrNotVoidable         = errors.New("decision cannot be voided")
	ErrNothingToReopen     = errors.New("node has no voided decision to reopen")
)

const (
	DecisionPendingReview = "pending_review"
	DecisionValid         = "valid"
	DecisionFlagged       = "flagged"
	DecisionVoid          = "void"

	NodePending  = "pending"
	NodeDecided  = "decided"
	NodeReopened = "reopened"
)

// Recusal is one declared conflict between an approver and a document field
// over an effective interval.
type Recusal struct {
	ID         string
	ApproverID string
	ObjectID   string
	Field      string
	Value      string
	From       time.Time
	To         time.Time
	DeclaredBy string
}

// Document is one approval document with its association fields.
type Document struct {
	ID         string
	NodeID     string
	Role       string
	ObjectID   string
	Fields     map[string]string
	ApproverID string
}

// Decision is one recorded approval decision.
type Decision struct {
	ID         string
	DocumentID string
	NodeID     string
	ApproverID string
	Verdict    string
	Summary    string
	At         time.Time
	State      string
	ReadOnly   bool
}

// MatchReport explains why an approver is considered conflicted with a
// document.
type MatchReport struct {
	RecusalID  string
	ApproverID string
	DocumentID string
	Field      string
	Value      string
	Reason     string
}

// NodeState is the workflow node attached to a document.
type NodeState struct {
	DocumentID string
	NodeID     string
	State      string
	ApproverID string
	Reopened   bool
}

// WorkflowRecusalRegistry stores recusal declarations, documents, decisions
// and the review that voids decisions made by a conflicted approver.
type WorkflowRecusalRegistry struct {
	mu            sync.Mutex
	recusals      map[string]Recusal
	recusalOrder  []string
	documents     map[string]Document
	decisions     map[string]Decision
	decisionOrder []string
	nodes         map[string]NodeState
	nextID        int64
}

// NewWorkflowRecusalRegistry builds an empty registry.
func NewWorkflowRecusalRegistry() *WorkflowRecusalRegistry {
	return nil
}

// RegisterDocument registers a document and opens its node as pending.
func (r *WorkflowRecusalRegistry) RegisterDocument(doc Document) error {
	return errNotImplemented
}

// DeclareRecusal records a recusal relation with its effective interval.
func (r *WorkflowRecusalRegistry) DeclareRecusal(rec Recusal) error {
	return errNotImplemented
}

// MatchConflict reports whether an approver is conflicted with a document at
// the given instant.
func (r *WorkflowRecusalRegistry) MatchConflict(documentID, approverID string, at time.Time) (MatchReport, bool, error) {
	return MatchReport{}, false, errNotImplemented
}

// Reassign picks an eligible approver from the same role and moves the node.
func (r *WorkflowRecusalRegistry) Reassign(documentID, role string, candidates []string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// RecordDecision records a decision after enforcing recusal.
func (r *WorkflowRecusalRegistry) RecordDecision(documentID, approverID, verdict, summary string, at time.Time) (Decision, error) {
	return Decision{}, errNotImplemented
}

// ImportDecision records a decision carried over from before this registry, so
// the recusal rule is not enforced at import time.
func (r *WorkflowRecusalRegistry) ImportDecision(dec Decision) error {
	return errNotImplemented
}

// ReviewDecision reviews a recorded decision against the recusal rules.
func (r *WorkflowRecusalRegistry) ReviewDecision(decisionID string, at time.Time) (Decision, error) {
	return Decision{}, errNotImplemented
}

// VoidDecision voids a decision that review flagged as a must-recuse decision.
func (r *WorkflowRecusalRegistry) VoidDecision(decisionID string, at time.Time) error {
	return errNotImplemented
}

// ReopenNode reopens the original node after its decision was voided.
func (r *WorkflowRecusalRegistry) ReopenNode(documentID, nodeID string, at time.Time) (NodeState, error) {
	return NodeState{}, errNotImplemented
}

// ListRecusals lists the recusals declared for an approver.
func (r *WorkflowRecusalRegistry) ListRecusals(approverID string) []Recusal {
	return nil
}

// ExplainMatch explains the first recusal that matches a document and an
// approver.
func (r *WorkflowRecusalRegistry) ExplainMatch(documentID, approverID string, at time.Time) (MatchReport, bool, error) {
	return MatchReport{}, false, errNotImplemented
}

// Decisions lists the decisions recorded for a document.
func (r *WorkflowRecusalRegistry) Decisions(documentID string) []Decision {
	return nil
}

// Node returns the node state of a document.
func (r *WorkflowRecusalRegistry) Node(documentID string) (NodeState, bool) {
	return NodeState{}, false
}
