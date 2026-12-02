package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// PaymentTransitionGuard enforces the declared payment transition table.
type PaymentTransitionGuard struct {
}

// NewPaymentTransitionGuard builds an empty guard.
func NewPaymentTransitionGuard() *PaymentTransitionGuard {
	return &PaymentTransitionGuard{}
}

// DeclareTransition registers one legal edge with its actor and credential requirement.
func (g *PaymentTransitionGuard) DeclareTransition(from, to, actor string, requiresCredential bool) (Transition, error) {
	return Transition{}, errNotImplemented
}

// ListAllowed returns the declared targets of one state.
func (g *PaymentTransitionGuard) ListAllowed(state string) []Transition {
	return nil
}

// CreatePayment opens one payment order in the pending state.
func (g *PaymentTransitionGuard) CreatePayment(paymentID string, initial string) (Payment, error) {
	return Payment{}, errNotImplemented
}

// ApplyWithExpected applies one transition when expected state and version both match.
func (g *PaymentTransitionGuard) ApplyWithExpected(paymentID, to, actor, expectedState string, expectedVersion int, credential string) (ApplyResult, error) {
	return ApplyResult{}, errNotImplemented
}

// RejectIllegal records one externally refused transition request.
func (g *PaymentTransitionGuard) RejectIllegal(paymentID, to, actor, expectedState string, expectedVersion int) (Rejection, error) {
	return Rejection{}, errNotImplemented
}

// SealTerminal seals one settled payment so every later transition is refused.
func (g *PaymentTransitionGuard) SealTerminal(paymentID string) (Payment, error) {
	return Payment{}, errNotImplemented
}

// RestoreFromJournal replays journal entries by version.
func (g *PaymentTransitionGuard) RestoreFromJournal(entries []JournalEntry) (RestoreResult, error) {
	return RestoreResult{}, errNotImplemented
}

// ExplainRejection returns the latest rejection recorded for one payment.
func (g *PaymentTransitionGuard) ExplainRejection(paymentID string) (Rejection, error) {
	return Rejection{}, errNotImplemented
}

// CompareVersion compares one payment version with a supplied version.
func (g *PaymentTransitionGuard) CompareVersion(paymentID string, version int) (VersionCompare, error) {
	return VersionCompare{}, errNotImplemented
}

// GetPayment returns one payment order.
func (g *PaymentTransitionGuard) GetPayment(paymentID string) (Payment, error) {
	return Payment{}, errNotImplemented
}

// JournalOf returns the journal of one payment ordered by version.
func (g *PaymentTransitionGuard) JournalOf(paymentID string) []JournalEntry {
	return nil
}

// IsTerminal reports whether a state is an absolute terminal state.
func (g *PaymentTransitionGuard) IsTerminal(state string) bool {
	return false
}
