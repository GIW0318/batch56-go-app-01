package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrPaymentExists       = errors.New("payment already exists")
	ErrPaymentNotFound     = errors.New("payment not found")
	ErrTransitionExists    = errors.New("transition already declared")
	ErrUnknownState        = errors.New("unknown payment state")
	ErrInvalidTransition   = errors.New("invalid transition declaration")
	ErrInvalidInitialState = errors.New("invalid initial payment state")
	ErrBadJournal          = errors.New("malformed journal entry")
	ErrNoRejection         = errors.New("no rejection recorded")
)

// Payment states.
const (
	StatePending           = "pending"
	StatePaid              = "paid"
	StateRefunding         = "refunding"
	StateRefunded          = "refunded"
	StatePartiallyRefunded = "partially_refunded"
	StateClosed            = "closed"
)

// Rejection reason codes.
const (
	ReasonIllegalTransition  = "illegal_transition"
	ReasonVersionConflict    = "version_conflict"
	ReasonStateMismatch      = "state_mismatch"
	ReasonTerminal           = "terminal_sealed"
	ReasonCredentialRequired = "credential_required"
	ReasonPaymentNotFound    = "payment_not_found"
	ReasonUnknownState       = "unknown_state"
)

// GuardError carries a stable rejection reason code.
type GuardError struct {
	Code      string
	PaymentID string
	Detail    string
}

// Error implements the error interface.
func (e *GuardError) Error() string {
	return e.Code + ": " + e.Detail
}

// Transition is one declared edge of the payment state machine.
type Transition struct {
	From               string
	To                 string
	Actor              string
	RequiresCredential bool
}

// Payment is the current state of one payment order.
type Payment struct {
	PaymentID string
	State     string
	Version   int
	Terminal  bool
}

// Rejection is one refused transition request kept for audit.
type Rejection struct {
	PaymentID       string
	From            string
	To              string
	Actor           string
	Reason          string
	ExpectedState   string
	ExpectedVersion int
	CurrentState    string
	CurrentVersion  int
}

// JournalEntry is one appended transition record.
type JournalEntry struct {
	PaymentID string
	Version   int
	From      string
	To        string
	Actor     string
}

// ApplyResult reports one successful or examined transition request.
type ApplyResult struct {
	Payment Payment
	Journal JournalEntry
	Changed bool
}

// RestoreResult reports one journal replay.
type RestoreResult struct {
	Replayed int
	Skipped  int
	Payments int
}

// VersionCompare reports how one payment version relates to a supplied version.
type VersionCompare struct {
	Current  int
	Version  int
	Relation int
}

var knownStates = map[string]bool{
	StatePending:           true,
	StatePaid:              true,
	StateRefunding:         true,
	StateRefunded:          true,
	StatePartiallyRefunded: true,
	StateClosed:            true,
}

type paymentRecord struct {
	payment    Payment
	journal    []JournalEntry
	rejections []Rejection
}

// PaymentTransitionGuard enforces the declared payment transition table.
type PaymentTransitionGuard struct {
	mu          sync.RWMutex
	transitions []Transition
	payments    map[string]*paymentRecord
}

// NewPaymentTransitionGuard builds an empty guard.
func NewPaymentTransitionGuard() *PaymentTransitionGuard {
	return &PaymentTransitionGuard{payments: make(map[string]*paymentRecord)}
}

// IsTerminal reports whether a state is an absolute terminal state.
func (g *PaymentTransitionGuard) IsTerminal(state string) bool {
	return state == StateClosed || state == StateRefunded
}

func guardError(code, paymentID, detail string) *GuardError {
	return &GuardError{Code: code, PaymentID: paymentID, Detail: detail}
}

func (g *PaymentTransitionGuard) recordRejectionLocked(record *paymentRecord, to, actor, expectedState string, expectedVersion int, reason string) Rejection {
	rejection := Rejection{
		PaymentID:       record.payment.PaymentID,
		From:            record.payment.State,
		To:              to,
		Actor:           actor,
		Reason:          reason,
		ExpectedState:   expectedState,
		ExpectedVersion: expectedVersion,
		CurrentState:    record.payment.State,
		CurrentVersion:  record.payment.Version,
	}
	record.rejections = append(record.rejections, rejection)
	return rejection
}

func (g *PaymentTransitionGuard) findEdgeLocked(from, to, actor string) (Transition, bool) {
	for _, transition := range g.transitions {
		if transition.From == from && transition.To == to && transition.Actor == actor {
			return transition, true
		}
	}
	return Transition{}, false
}

// DeclareTransition registers one legal edge with its actor and credential requirement.
func (g *PaymentTransitionGuard) DeclareTransition(from, to, actor string, requiresCredential bool) (Transition, error) {
	if !knownStates[from] || !knownStates[to] {
		return Transition{}, ErrUnknownState
	}
	if actor == "" || from == to {
		return Transition{}, ErrInvalidTransition
	}
	if g.IsTerminal(from) {
		return Transition{}, ErrInvalidTransition
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.findEdgeLocked(from, to, actor); exists {
		return Transition{}, ErrTransitionExists
	}
	transition := Transition{
		From:               from,
		To:                 to,
		Actor:              actor,
		RequiresCredential: requiresCredential,
	}
	g.transitions = append(g.transitions, transition)
	return transition, nil
}

// ListAllowed returns the declared targets of one state.
func (g *PaymentTransitionGuard) ListAllowed(state string) []Transition {
	g.mu.RLock()
	defer g.mu.RUnlock()

	allowed := make([]Transition, 0)
	for _, transition := range g.transitions {
		if transition.From == state {
			allowed = append(allowed, transition)
		}
	}
	sort.SliceStable(allowed, func(i, j int) bool {
		if allowed[i].To != allowed[j].To {
			return allowed[i].To < allowed[j].To
		}
		return allowed[i].Actor < allowed[j].Actor
	})
	return allowed
}

// CreatePayment opens one payment order in the pending state.
func (g *PaymentTransitionGuard) CreatePayment(paymentID string, initial string) (Payment, error) {
	if initial != StatePending {
		return Payment{}, ErrInvalidInitialState
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.payments[paymentID]; exists {
		return Payment{}, ErrPaymentExists
	}
	payment := Payment{
		PaymentID: paymentID,
		State:     StatePending,
		Version:   0,
		Terminal:  false,
	}
	g.payments[paymentID] = &paymentRecord{
		payment: payment,
		journal: make([]JournalEntry, 0),
	}
	return payment, nil
}

// ApplyWithExpected applies one transition when expected state and version both match.
func (g *PaymentTransitionGuard) ApplyWithExpected(paymentID, to, actor, expectedState string, expectedVersion int, credential string) (ApplyResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, exists := g.payments[paymentID]
	if !exists {
		return ApplyResult{}, guardError(ReasonPaymentNotFound, paymentID, "payment not found")
	}

	if record.payment.Terminal || g.IsTerminal(record.payment.State) {
		rejection := g.recordRejectionLocked(record, to, actor, expectedState, expectedVersion, ReasonTerminal)
		return ApplyResult{}, guardError(ReasonTerminal, paymentID, "terminal payment cannot transition: "+rejection.CurrentState)
	}

	if record.payment.Version != expectedVersion {
		g.recordRejectionLocked(record, to, actor, expectedState, expectedVersion, ReasonVersionConflict)
		return ApplyResult{}, guardError(ReasonVersionConflict, paymentID, "expected version does not match current version")
	}

	if record.payment.State != expectedState {
		rejection := g.recordRejectionLocked(record, to, actor, expectedState, expectedVersion, ReasonStateMismatch)
		return ApplyResult{}, guardError(ReasonStateMismatch, paymentID, "expected state "+expectedState+" but current state is "+rejection.CurrentState)
	}

	edge, found := g.findEdgeLocked(record.payment.State, to, actor)
	if !found {
		g.recordRejectionLocked(record, to, actor, expectedState, expectedVersion, ReasonIllegalTransition)
		return ApplyResult{}, guardError(ReasonIllegalTransition, paymentID, "no declared transition from "+record.payment.State+" to "+to+" by "+actor)
	}

	if edge.RequiresCredential && credential == "" {
		g.recordRejectionLocked(record, to, actor, expectedState, expectedVersion, ReasonCredentialRequired)
		return ApplyResult{}, guardError(ReasonCredentialRequired, paymentID, "channel credential required for this transition")
	}

	nextVersion := record.payment.Version + 1
	entry := JournalEntry{
		PaymentID: paymentID,
		Version:   nextVersion,
		From:      record.payment.State,
		To:        to,
		Actor:     actor,
	}
	record.journal = append(record.journal, entry)
	record.payment.State = to
	record.payment.Version = nextVersion

	return ApplyResult{
		Payment: record.payment,
		Journal: entry,
		Changed: true,
	}, nil
}

// RejectIllegal records one externally refused transition request.
func (g *PaymentTransitionGuard) RejectIllegal(paymentID, to, actor, expectedState string, expectedVersion int) (Rejection, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, exists := g.payments[paymentID]
	if !exists {
		return Rejection{}, guardError(ReasonPaymentNotFound, paymentID, "payment not found")
	}
	return g.recordRejectionLocked(record, to, actor, expectedState, expectedVersion, ReasonIllegalTransition), nil
}

// SealTerminal seals one settled payment so every later transition is refused.
func (g *PaymentTransitionGuard) SealTerminal(paymentID string) (Payment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, exists := g.payments[paymentID]
	if !exists {
		return Payment{}, guardError(ReasonPaymentNotFound, paymentID, "payment not found")
	}
	record.payment.Terminal = true
	return record.payment, nil
}

// RestoreFromJournal replays journal entries by version.
func (g *PaymentTransitionGuard) RestoreFromJournal(entries []JournalEntry) (RestoreResult, error) {
	for _, entry := range entries {
		if entry.PaymentID == "" || !knownStates[entry.From] || !knownStates[entry.To] || entry.Version <= 0 {
			return RestoreResult{}, ErrBadJournal
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	result := RestoreResult{}
	involved := make(map[string]bool)

	for _, entry := range entries {
		record, exists := g.payments[entry.PaymentID]
		if !exists {
			result.Skipped++
			continue
		}
		involved[entry.PaymentID] = true

		alreadyRecorded := false
		for _, logged := range record.journal {
			if logged.Version == entry.Version {
				alreadyRecorded = true
				break
			}
		}

		if alreadyRecorded ||
			entry.Version <= record.payment.Version ||
			entry.Version != record.payment.Version+1 ||
			entry.From != record.payment.State {
			result.Skipped++
			continue
		}

		record.journal = append(record.journal, entry)
		record.payment.State = entry.To
		record.payment.Version = entry.Version
		result.Replayed++
	}

	result.Payments = len(involved)
	return result, nil
}

// ExplainRejection returns the latest rejection recorded for one payment.
func (g *PaymentTransitionGuard) ExplainRejection(paymentID string) (Rejection, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	record, exists := g.payments[paymentID]
	if !exists || len(record.rejections) == 0 {
		return Rejection{}, ErrNoRejection
	}
	return record.rejections[len(record.rejections)-1], nil
}

// CompareVersion compares one payment version with a supplied version.
func (g *PaymentTransitionGuard) CompareVersion(paymentID string, version int) (VersionCompare, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	record, exists := g.payments[paymentID]
	if !exists {
		return VersionCompare{}, guardError(ReasonPaymentNotFound, paymentID, "payment not found")
	}
	relation := 0
	if record.payment.Version > version {
		relation = 1
	} else if record.payment.Version < version {
		relation = -1
	}
	return VersionCompare{
		Current:  record.payment.Version,
		Version:  version,
		Relation: relation,
	}, nil
}

// GetPayment returns one payment order.
func (g *PaymentTransitionGuard) GetPayment(paymentID string) (Payment, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	record, exists := g.payments[paymentID]
	if !exists {
		return Payment{}, guardError(ReasonPaymentNotFound, paymentID, "payment not found")
	}
	return record.payment, nil
}

// JournalOf returns the journal of one payment ordered by version.
func (g *PaymentTransitionGuard) JournalOf(paymentID string) []JournalEntry {
	g.mu.RLock()
	defer g.mu.RUnlock()

	record, exists := g.payments[paymentID]
	if !exists {
		return []JournalEntry{}
	}
	journal := make([]JournalEntry, len(record.journal))
	copy(journal, record.journal)
	sort.SliceStable(journal, func(i, j int) bool {
		return journal[i].Version < journal[j].Version
	})
	return journal
}
