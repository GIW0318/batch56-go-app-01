// Package task holds the dispatch decision snapshot log.
package task

import (
	"errors"
	"sync"
)

// Sentinel errors returned by the snapshot log.
var (
	ErrInvalidArgument    = errors.New("dispatch: invalid argument")
	ErrRoundNotFound      = errors.New("dispatch: round not found")
	ErrOrderUnknown       = errors.New("dispatch: order unknown")
	ErrSnapshotIncomplete = errors.New("dispatch: snapshot incomplete")
	ErrSnapshotSealed     = errors.New("dispatch: snapshot already sealed")
	ErrInvalidCandidate   = errors.New("dispatch: invalid candidate")
)

var errNotImplemented = errors.New("dispatch: not implemented")

// Candidate is one dispatch candidate captured for a decision round.
type Candidate struct {
	ID     string
	Score  int
	Region string
}

// DecisionSnapshot is the immutable record of one decision round.
type DecisionSnapshot struct {
	OrderID        string
	Round          int
	RuleVersion    string
	Candidates     []Candidate
	RegionCapacity int
	ExternalQuote  int
	Sealed         bool
	Winner         string
	CapturedAt     int64
}

// ReplayResult is the replayed conclusion of one decision round.
type ReplayResult struct {
	OrderID      string
	Round        int
	RuleVersion  string
	Winner       string
	BrokenChain  bool
	MissingRound int
	Notes        []string
}

// Comparison compares the recorded outcome with the replayed outcome.
type Comparison struct {
	Matched  bool
	Recorded string
	Replayed string
}

// SnapshotLog keeps decision snapshots keyed by order and round.
type SnapshotLog struct {
	mu          sync.Mutex
	ruleVersion string
	rounds      map[string]map[int]*roundState
}

type roundState struct {
	snapshot      DecisionSnapshot
	hasCandidates bool
	hasCapacity   bool
}

// NewSnapshotLog returns an empty snapshot log with the default rule version.
func NewSnapshotLog() *SnapshotLog {
	return &SnapshotLog{}
}

// RoundKey returns the idempotency key of an order round.
func RoundKey(orderID string, round int) string {
	return ""
}

// SetRuleVersion switches the rule version used by rounds begun afterwards.
func (l *SnapshotLog) SetRuleVersion(version string) error {
	return errNotImplemented
}

// BeginRound opens a decision round and captures the current rule version.
func (l *SnapshotLog) BeginRound(orderID string, round int, at int64) (DecisionSnapshot, error) {
	return DecisionSnapshot{}, errNotImplemented
}

// CaptureCandidates stores the candidate set of an open round.
func (l *SnapshotLog) CaptureCandidates(orderID string, round int, candidates []Candidate) error {
	return errNotImplemented
}

// CaptureCapacity stores the region capacity and external quote of an open round.
func (l *SnapshotLog) CaptureCapacity(orderID string, round int, capacity, externalQuote int) error {
	return errNotImplemented
}

// SealSnapshot seals the round and records its winner.
func (l *SnapshotLog) SealSnapshot(orderID string, round int) (DecisionSnapshot, error) {
	return DecisionSnapshot{}, errNotImplemented
}

// SnapshotOf returns the stored snapshot of one round.
func (l *SnapshotLog) SnapshotOf(orderID string, round int) (DecisionSnapshot, error) {
	return DecisionSnapshot{}, errNotImplemented
}

// ChainOf returns the sealed rounds of an order in ascending order.
func (l *SnapshotLog) ChainOf(orderID string) ([]int, error) {
	return nil, errNotImplemented
}

// ReplayRound replays the conclusion of one round from its snapshot.
func (l *SnapshotLog) ReplayRound(orderID string, round int) (ReplayResult, error) {
	return ReplayResult{}, errNotImplemented
}

// CompareOutcome compares the sealed outcome with the replayed outcome.
func (l *SnapshotLog) CompareOutcome(orderID string, round int) (Comparison, error) {
	return Comparison{}, errNotImplemented
}
