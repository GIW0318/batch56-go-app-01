package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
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

// maxRecusalsPerApprover is the hard capacity of recusal entries one
// approver may hold. Once reached, new declarations are rejected and
// existing entries are never evicted or rewritten.
const maxRecusalsPerApprover = 64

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
	return &WorkflowRecusalRegistry{
		recusals:  make(map[string]Recusal),
		documents: make(map[string]Document),
		decisions: make(map[string]Decision),
		nodes:     make(map[string]NodeState),
	}
}

// RegisterDocument registers a document and opens its node as pending.
func (r *WorkflowRecusalRegistry) RegisterDocument(doc Document) error {
	if doc.ID == "" || doc.NodeID == "" {
		return ErrInvalidDocument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.documents[doc.ID]; exists {
		return ErrDocumentExists
	}
	r.documents[doc.ID] = doc
	r.nodes[doc.ID] = NodeState{
		DocumentID: doc.ID,
		NodeID:     doc.NodeID,
		State:      NodePending,
		ApproverID: doc.ApproverID,
	}
	return nil
}

// DeclareRecusal records a recusal relation with its effective interval.
func (r *WorkflowRecusalRegistry) DeclareRecusal(rec Recusal) error {
	if rec.ApproverID == "" || rec.ObjectID == "" || rec.Field == "" || rec.Value == "" {
		return ErrInvalidRecusal
	}
	if !rec.From.Before(rec.To) {
		return ErrInvalidRecusal
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, id := range r.recusalOrder {
		existing := r.recusals[id]
		if existing.ApproverID != rec.ApproverID {
			continue
		}
		count++
		if existing.ObjectID == rec.ObjectID &&
			existing.From.Before(rec.To) && rec.From.Before(existing.To) {
			return ErrRecusalOverlap
		}
	}
	if count >= maxRecusalsPerApprover {
		return ErrRecusalLimitReached
	}
	if rec.ID == "" {
		rec.ID = r.nextRecusalID()
	}
	if _, exists := r.recusals[rec.ID]; exists {
		return ErrInvalidRecusal
	}
	r.recusals[rec.ID] = rec
	r.recusalOrder = append(r.recusalOrder, rec.ID)
	return nil
}

// MatchConflict reports whether an approver is conflicted with a document at
// the given instant.
func (r *WorkflowRecusalRegistry) MatchConflict(documentID, approverID string, at time.Time) (MatchReport, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.matchLocked(documentID, approverID, at)
}

// Reassign picks an eligible approver from the same role and moves the node.
func (r *WorkflowRecusalRegistry) Reassign(documentID, role string, candidates []string, at time.Time) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.documents[documentID]; !ok {
		return "", ErrDocumentNotFound
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if _, matched, err := r.matchLocked(documentID, candidate, at); err != nil {
			return "", err
		} else if !matched {
			node := r.nodes[documentID]
			node.ApproverID = candidate
			r.nodes[documentID] = node
			return candidate, nil
		}
	}
	return "", ErrNoEligibleApprover
}

// RecordDecision records a decision after enforcing recusal.
func (r *WorkflowRecusalRegistry) RecordDecision(documentID, approverID, verdict, summary string, at time.Time) (Decision, error) {
	if approverID == "" {
		return Decision{}, ErrInvalidApprover
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.documents[documentID]; !ok {
		return Decision{}, ErrDocumentNotFound
	}
	node := r.nodes[documentID]
	if node.State != NodePending {
		return Decision{}, ErrNodeDecided
	}
	if _, matched, err := r.matchLocked(documentID, approverID, at); err != nil {
		return Decision{}, err
	} else if matched {
		return Decision{}, ErrMustRecuse
	}
	decision := Decision{
		ID:         r.nextDecisionID(),
		DocumentID: documentID,
		NodeID:     node.NodeID,
		ApproverID: approverID,
		Verdict:    verdict,
		Summary:    summary,
		At:         at,
		State:      DecisionPendingReview,
	}
	r.decisions[decision.ID] = decision
	r.decisionOrder = append(r.decisionOrder, decision.ID)
	node.State = NodeDecided
	node.ApproverID = approverID
	r.nodes[documentID] = node
	return decision, nil
}

// ImportDecision records a decision carried over from before this registry, so
// the recusal rule is not enforced at import time.
func (r *WorkflowRecusalRegistry) ImportDecision(dec Decision) error {
	if dec.DocumentID == "" {
		return ErrDocumentNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.documents[dec.DocumentID]; !ok {
		return ErrDocumentNotFound
	}
	if dec.ID == "" {
		dec.ID = r.nextDecisionID()
	} else if _, exists := r.decisions[dec.ID]; exists {
		return ErrDecisionExists
	}
	if dec.State == "" {
		dec.State = DecisionPendingReview
	}
	if dec.NodeID == "" {
		dec.NodeID = r.nodes[dec.DocumentID].NodeID
	}
	r.decisions[dec.ID] = dec
	r.decisionOrder = append(r.decisionOrder, dec.ID)
	node := r.nodes[dec.DocumentID]
	if node.State == NodePending {
		node.State = NodeDecided
		node.ApproverID = dec.ApproverID
		r.nodes[dec.DocumentID] = node
	}
	return nil
}

// ReviewDecision reviews a recorded decision against the recusal rules.
func (r *WorkflowRecusalRegistry) ReviewDecision(decisionID string, at time.Time) (Decision, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	decision, ok := r.decisions[decisionID]
	if !ok {
		return Decision{}, ErrDecisionNotFound
	}
	if decision.ReadOnly {
		return decision, nil
	}
	_, matched, err := r.matchLocked(decision.DocumentID, decision.ApproverID, decision.At)
	if err != nil {
		return Decision{}, err
	}
	if matched {
		decision.State = DecisionFlagged
	} else {
		decision.State = DecisionValid
	}
	r.decisions[decisionID] = decision
	return decision, nil
}

// VoidDecision voids a decision that review flagged as a must-recuse decision.
func (r *WorkflowRecusalRegistry) VoidDecision(decisionID string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	decision, ok := r.decisions[decisionID]
	if !ok {
		return ErrDecisionNotFound
	}
	if decision.State != DecisionFlagged || decision.ReadOnly {
		return ErrNotVoidable
	}
	decision.State = DecisionVoid
	decision.ReadOnly = true
	r.decisions[decisionID] = decision
	return nil
}

// ReopenNode reopens the original node after its decision was voided.
func (r *WorkflowRecusalRegistry) ReopenNode(documentID, nodeID string, at time.Time) (NodeState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	node, ok := r.nodes[documentID]
	if !ok {
		return NodeState{}, ErrDocumentNotFound
	}
	if nodeID != "" && node.NodeID != nodeID {
		return NodeState{}, ErrDocumentNotFound
	}
	voided := false
	for _, id := range r.decisionOrder {
		decision := r.decisions[id]
		if decision.DocumentID == documentID && decision.NodeID == node.NodeID &&
			decision.State == DecisionVoid {
			voided = true
			break
		}
	}
	if !voided {
		return NodeState{}, ErrNothingToReopen
	}
	node.State = NodePending
	node.Reopened = true
	node.ApproverID = ""
	r.nodes[documentID] = node
	return node, nil
}

// ListRecusals lists the recusals declared for an approver.
func (r *WorkflowRecusalRegistry) ListRecusals(approverID string) []Recusal {
	r.mu.Lock()
	defer r.mu.Unlock()
	var listed []Recusal
	for _, id := range r.recusalOrder {
		if rec := r.recusals[id]; rec.ApproverID == approverID {
			listed = append(listed, rec)
		}
	}
	return listed
}

// ExplainMatch explains the first recusal that matches a document and an
// approver.
func (r *WorkflowRecusalRegistry) ExplainMatch(documentID, approverID string, at time.Time) (MatchReport, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.matchLocked(documentID, approverID, at)
}

// Decisions lists the decisions recorded for a document.
func (r *WorkflowRecusalRegistry) Decisions(documentID string) []Decision {
	r.mu.Lock()
	defer r.mu.Unlock()
	var listed []Decision
	for _, id := range r.decisionOrder {
		if decision := r.decisions[id]; decision.DocumentID == documentID {
			listed = append(listed, decision)
		}
	}
	return listed
}

// Node returns the node state of a document.
func (r *WorkflowRecusalRegistry) Node(documentID string) (NodeState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	node, ok := r.nodes[documentID]
	return node, ok
}

// matchLocked finds the first recusal, in declaration order, that binds the
// approver to the document's object, whose declared field equals the
// document's field value and whose effective interval covers the instant.
func (r *WorkflowRecusalRegistry) matchLocked(documentID, approverID string, at time.Time) (MatchReport, bool, error) {
	doc, ok := r.documents[documentID]
	if !ok {
		return MatchReport{}, false, ErrDocumentNotFound
	}
	for _, id := range r.recusalOrder {
		rec := r.recusals[id]
		if rec.ApproverID != approverID || rec.ObjectID != doc.ObjectID {
			continue
		}
		if at.Before(rec.From) || !at.Before(rec.To) {
			continue
		}
		if doc.Fields[rec.Field] != rec.Value {
			continue
		}
		report := MatchReport{
			RecusalID:  rec.ID,
			ApproverID: approverID,
			DocumentID: documentID,
			Field:      rec.Field,
			Value:      rec.Value,
			Reason: fmt.Sprintf(
				"approver %s declared recusal %s on object %s: document field %q=%q matches declared value %q and %s falls within [%s, %s)",
				approverID, rec.ID, rec.ObjectID, rec.Field, doc.Fields[rec.Field], rec.Value,
				at.Format(time.RFC3339), rec.From.Format(time.RFC3339), rec.To.Format(time.RFC3339)),
		}
		return report, true, nil
	}
	return MatchReport{}, false, nil
}

func (r *WorkflowRecusalRegistry) nextRecusalID() string {
	r.nextID++
	return fmt.Sprintf("rec-%d", r.nextID)
}

func (r *WorkflowRecusalRegistry) nextDecisionID() string {
	r.nextID++
	return fmt.Sprintf("dec-%d", r.nextID)
}
