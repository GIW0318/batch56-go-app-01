// Package task holds the dispatch decision snapshot log.
package task

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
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

// Replay note tags. Notes state facts only and never change the recomputed
// winner.
const (
	NoteExternalQuoteMissing = "external-quote-missing"
	NoteChainBroken          = "chain-broken"
)

// DefaultRuleVersion is captured by rounds begun before any SetRuleVersion
// call.
const DefaultRuleVersion = "r1"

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

// roundState is the mutable working state of one order round. Once the
// embedded snapshot is sealed it is treated as read-only; the map only ever
// gains rounds and sealed records, never removes them.
type roundState struct {
	snapshot      DecisionSnapshot
	hasCandidates bool
	hasCapacity   bool
}

// NewSnapshotLog returns an empty snapshot log with the default rule version.
func NewSnapshotLog() *SnapshotLog {
	return &SnapshotLog{
		ruleVersion: DefaultRuleVersion,
		rounds:      make(map[string]map[int]*roundState),
	}
}

// RoundKey returns the idempotency key of an order round, formatted as
// "<orderID>#<round>".
func RoundKey(orderID string, round int) string {
	return orderID + "#" + strconv.Itoa(round)
}

// SetRuleVersion switches the rule version used by rounds begun afterwards.
// It never rewrites the rule version captured by an already existing round.
func (l *SnapshotLog) SetRuleVersion(version string) error {
	if version == "" {
		return fmt.Errorf("%w: rule version must not be empty", ErrInvalidArgument)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ruleVersion = version
	return nil
}

// BeginRound opens a decision round and captures the current rule version.
// Re-opening an existing round returns the stored snapshot as-is: its rule
// version, candidate set and capacity are never overwritten.
func (l *SnapshotLog) BeginRound(orderID string, round int, at int64) (DecisionSnapshot, error) {
	if err := validateRoundRef(orderID, round); err != nil {
		return DecisionSnapshot{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ruleVersion == "" {
		return DecisionSnapshot{}, fmt.Errorf("%w: rule version is not configured", ErrInvalidArgument)
	}
	orderRounds, exists := l.rounds[orderID]
	if !exists {
		orderRounds = make(map[int]*roundState)
		l.rounds[orderID] = orderRounds
	}
	if state, found := orderRounds[round]; found {
		return cloneSnapshot(state.snapshot), nil
	}
	state := &roundState{
		snapshot: DecisionSnapshot{
			OrderID:     orderID,
			Round:       round,
			RuleVersion: l.ruleVersion,
			CapturedAt:  at,
		},
	}
	orderRounds[round] = state
	return cloneSnapshot(state.snapshot), nil
}

// CaptureCandidates stores the validated candidate set of an open round. The
// whole set is validated before anything is stored, so a rejected capture
// leaves the previous data untouched.
func (l *SnapshotLog) CaptureCandidates(orderID string, round int, candidates []Candidate) error {
	if err := validateRoundRef(orderID, round); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	state, err := l.roundStateLocked(orderID, round)
	if err != nil {
		return err
	}
	if state.snapshot.Sealed {
		return fmt.Errorf("%w: %s", ErrSnapshotSealed, RoundKey(orderID, round))
	}
	if err := validateCandidates(candidates); err != nil {
		return err
	}
	stored := make([]Candidate, len(candidates))
	copy(stored, candidates)
	state.snapshot.Candidates = stored
	state.hasCandidates = true
	return nil
}

// CaptureCapacity stores the region capacity and external quote of an open
// round. Both values must be non-negative; validation happens before the
// state is mutated.
func (l *SnapshotLog) CaptureCapacity(orderID string, round int, capacity, externalQuote int) error {
	if err := validateRoundRef(orderID, round); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	state, err := l.roundStateLocked(orderID, round)
	if err != nil {
		return err
	}
	if state.snapshot.Sealed {
		return fmt.Errorf("%w: %s", ErrSnapshotSealed, RoundKey(orderID, round))
	}
	if capacity < 0 || externalQuote < 0 {
		return fmt.Errorf("%w: capacity and external quote must be non-negative", ErrInvalidArgument)
	}
	state.snapshot.RegionCapacity = capacity
	state.snapshot.ExternalQuote = externalQuote
	state.hasCapacity = true
	return nil
}

// SealSnapshot seals the round and records its winner: the highest score
// wins, with ties broken by ascending candidate ID. Sealing is idempotent:
// a repeated seal returns the same snapshot and the chain keeps one record.
// Sealing runs entirely under the log lock, so concurrent sealers produce
// exactly one sealed snapshot.
func (l *SnapshotLog) SealSnapshot(orderID string, round int) (DecisionSnapshot, error) {
	if err := validateRoundRef(orderID, round); err != nil {
		return DecisionSnapshot{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	state, err := l.roundStateLocked(orderID, round)
	if err != nil {
		return DecisionSnapshot{}, err
	}
	if state.snapshot.Sealed {
		return cloneSnapshot(state.snapshot), nil
	}
	if !state.hasCandidates || !state.hasCapacity || len(state.snapshot.Candidates) == 0 {
		return DecisionSnapshot{}, fmt.Errorf("%w: %s requires both candidates and capacity", ErrSnapshotIncomplete, RoundKey(orderID, round))
	}
	state.snapshot.Winner = selectWinner(state.snapshot.Candidates)
	state.snapshot.Sealed = true
	return cloneSnapshot(state.snapshot), nil
}

// SnapshotOf returns a defensive copy of the stored snapshot of one round.
func (l *SnapshotLog) SnapshotOf(orderID string, round int) (DecisionSnapshot, error) {
	if err := validateRoundRef(orderID, round); err != nil {
		return DecisionSnapshot{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	state, err := l.roundStateLocked(orderID, round)
	if err != nil {
		return DecisionSnapshot{}, err
	}
	return cloneSnapshot(state.snapshot), nil
}

// ChainOf returns the sealed rounds of an order in ascending round order.
// Unknown orders are rejected; open (not yet sealed) rounds are omitted.
func (l *SnapshotLog) ChainOf(orderID string) ([]int, error) {
	if orderID == "" {
		return nil, fmt.Errorf("%w: order id must not be empty", ErrInvalidArgument)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	orderRounds, exists := l.rounds[orderID]
	if !exists {
		return nil, fmt.Errorf("%w: %q", ErrOrderUnknown, orderID)
	}
	chain := make([]int, 0, len(orderRounds))
	for round, state := range orderRounds {
		if state.snapshot.Sealed {
			chain = append(chain, round)
		}
	}
	sort.Ints(chain)
	return chain, nil
}

// ReplayRound recomputes the conclusion of one sealed round from its
// snapshot fields only: the snapshot's own rule version and candidate set.
// It never reads the current rule version and never calls an external
// capacity/quote interface.
func (l *SnapshotLog) ReplayRound(orderID string, round int) (ReplayResult, error) {
	if err := validateRoundRef(orderID, round); err != nil {
		return ReplayResult{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.replayLocked(orderID, round)
}

// CompareOutcome returns both the sealed winner and the snapshot-only
// replay winner, together with whether they agree.
func (l *SnapshotLog) CompareOutcome(orderID string, round int) (Comparison, error) {
	if err := validateRoundRef(orderID, round); err != nil {
		return Comparison{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	state, err := l.roundStateLocked(orderID, round)
	if err != nil {
		return Comparison{}, err
	}
	if !state.snapshot.Sealed {
		return Comparison{}, fmt.Errorf("%w: %s is not sealed", ErrSnapshotIncomplete, RoundKey(orderID, round))
	}
	replay, err := l.replayLocked(orderID, round)
	if err != nil {
		return Comparison{}, err
	}
	return Comparison{
		Matched:  state.snapshot.Winner == replay.Winner,
		Recorded: state.snapshot.Winner,
		Replayed: replay.Winner,
	}, nil
}

// replayLocked recomputes one round from its sealed snapshot. The caller
// must hold l.mu.
func (l *SnapshotLog) replayLocked(orderID string, round int) (ReplayResult, error) {
	state, err := l.roundStateLocked(orderID, round)
	if err != nil {
		return ReplayResult{}, err
	}
	if !state.snapshot.Sealed {
		return ReplayResult{}, fmt.Errorf("%w: %s is not sealed", ErrSnapshotIncomplete, RoundKey(orderID, round))
	}
	snapshot := state.snapshot
	result := ReplayResult{
		OrderID:     orderID,
		Round:       round,
		RuleVersion: snapshot.RuleVersion,
		Winner:      selectWinner(snapshot.Candidates),
		Notes:       make([]string, 0, 2),
	}
	// The external quote is a plain int field; its zero value means the
	// round record carries no effective quote (negative quotes are rejected
	// at capture time).
	if snapshot.ExternalQuote == 0 {
		result.Notes = append(result.Notes, NoteExternalQuoteMissing)
	}
	// Walk the round sequence from 1 up to the round before the target.
	// The first number without a sealed snapshot is the first broken link;
	// adjacent rounds are never used to fill the gap.
	for prior := 1; prior < round; prior++ {
		priorState := l.rounds[orderID][prior]
		if priorState == nil || !priorState.snapshot.Sealed {
			result.BrokenChain = true
			result.MissingRound = prior
			result.Notes = append(result.Notes, NoteChainBroken)
			break
		}
	}
	return result, nil
}

// roundStateLocked returns the working state of an existing round. The
// caller must hold l.mu.
func (l *SnapshotLog) roundStateLocked(orderID string, round int) (*roundState, error) {
	orderRounds := l.rounds[orderID]
	state := orderRounds[round]
	if state == nil {
		return nil, fmt.Errorf("%w: %s", ErrRoundNotFound, RoundKey(orderID, round))
	}
	return state, nil
}

func validateRoundRef(orderID string, round int) error {
	if orderID == "" {
		return fmt.Errorf("%w: order id must not be empty", ErrInvalidArgument)
	}
	if round < 1 {
		return fmt.Errorf("%w: round must be >= 1, got %d", ErrInvalidArgument, round)
	}
	return nil
}

func validateCandidates(candidates []Candidate) error {
	if len(candidates) == 0 {
		return fmt.Errorf("%w: candidate set must not be empty", ErrInvalidCandidate)
	}
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		if candidate.ID == "" {
			return fmt.Errorf("%w: candidate id must not be empty", ErrInvalidCandidate)
		}
		if _, duplicated := seen[candidate.ID]; duplicated {
			return fmt.Errorf("%w: duplicate candidate id %q", ErrInvalidCandidate, candidate.ID)
		}
		seen[candidate.ID] = struct{}{}
	}
	return nil
}

// selectWinner applies the sealing rule: the highest score wins; equal
// scores are resolved by the lexicographically smallest candidate ID.
func selectWinner(candidates []Candidate) string {
	winnerID := ""
	winnerScore := 0
	for index, candidate := range candidates {
		if index == 0 || candidate.Score > winnerScore ||
			(candidate.Score == winnerScore && candidate.ID < winnerID) {
			winnerID = candidate.ID
			winnerScore = candidate.Score
		}
	}
	return winnerID
}

// cloneSnapshot returns a copy whose candidate slice does not alias the
// stored one, so callers can never mutate the log's record.
func cloneSnapshot(snapshot DecisionSnapshot) DecisionSnapshot {
	clone := snapshot
	if snapshot.Candidates != nil {
		clone.Candidates = append(make([]Candidate, 0, len(snapshot.Candidates)), snapshot.Candidates...)
	}
	return clone
}
