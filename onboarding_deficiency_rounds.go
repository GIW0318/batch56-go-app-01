package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCase             = errors.New("invalid onboarding case")
	ErrNoDeficiencies          = errors.New("no deficiencies supplied")
	ErrDuplicateDeficiency     = errors.New("duplicate deficiency item")
	ErrInvalidDeficiency       = errors.New("invalid deficiency item")
	ErrRoundNotOpen            = errors.New("supplement round is not open")
	ErrRoundAlreadyOpen        = errors.New("supplement round is already open")
	ErrRoundsExhausted         = errors.New("supplement rounds exhausted")
	ErrDeadlinePassed          = errors.New("supplement deadline passed")
	ErrDeadlineAlreadyExtended = errors.New("deadline already extended for this round")
	ErrInvalidDeadline         = errors.New("invalid deadline")
	ErrMaterialNotRequired     = errors.New("material type does not match an open deficiency")
	ErrInvalidSupplement       = errors.New("invalid supplement")
	ErrSupplementNotFound      = errors.New("supplement not found")
	ErrNoDecisions             = errors.New("no review decisions")
	ErrItemNotInSupplement     = errors.New("item is not part of the supplement")
	ErrDuplicateDecision       = errors.New("duplicate review decision")
	ErrItemNotFound            = errors.New("deficiency item not found")
	ErrItemNotOpen             = errors.New("deficiency item is not open")
	ErrItemNotLocked           = errors.New("deficiency item is not locked")
	ErrCloseNotAllowed         = errors.New("final close is not allowed")
	ErrCaseClosed              = errors.New("onboarding case is closed")
	ErrBadSnapshot             = errors.New("malformed onboarding snapshot")
)

// Case state values.
const (
	CaseReviewing           = "reviewing"
	CaseRejected            = "rejected"
	CaseSupplementOpen      = "supplement_open"
	CaseSupplementSubmitted = "supplement_submitted"
	CaseClosed              = "closed"
)

// Deficiency state values.
const (
	ItemOpen   = "open"
	ItemLocked = "locked"
)

// DeficiencyInput is one defect line supplied with a rejection.
type DeficiencyInput struct {
	ItemNo          int
	MaterialType    string
	EvidenceVersion int
}

// Deficiency is one tracked defect item of the case.
type Deficiency struct {
	ItemNo          int
	MaterialType    string
	EvidenceVersion int
	State           string
	ClosedRound     int
}

// Supplement is one submitted batch of replacement material.
type Supplement struct {
	ID              string
	Round           int
	MaterialType    string
	EvidenceVersion int
	At              int64
	Items           []int
}

// ItemDecision is one review verdict for a supplement item.
type ItemDecision struct {
	ItemNo   int
	Accepted bool
	Reason   string
}

// ReviewResult reports the outcome of one supplement review.
type ReviewResult struct {
	Accepted []int
	Open     []int
	Locked   []int
}

// AmendResult reports the effect of changing a locked item.
type AmendResult struct {
	Round    int
	Reopened int
	State    string
}

// OnboardingSnapshot is the recoverable picture of one onboarding case.
type OnboardingSnapshot struct {
	CaseID        string
	MaxRounds     int
	Deadline      int64
	Round         int
	ExtendedRound int
	State         string
	Deficiencies  []Deficiency
	Supplements   []Supplement
}

// OnboardingDeficiencyRounds runs rejection and supplement rounds by defect item.
type OnboardingDeficiencyRounds struct {
}

// NewOnboardingDeficiencyRounds validates the case picture and starts review.
func NewOnboardingDeficiencyRounds(caseID string, maxRounds int, deadline int64) (*OnboardingDeficiencyRounds, error) {
	return &OnboardingDeficiencyRounds{}, errNotImplemented
}

// OpenRound starts the next supplement round.
func (c *OnboardingDeficiencyRounds) OpenRound(at int64) (int, error) {
	return 0, errNotImplemented
}

// RejectWithDeficiencies records a rejection with one defect line per item.
func (c *OnboardingDeficiencyRounds) RejectWithDeficiencies(items []DeficiencyInput) error {
	return errNotImplemented
}

// SubmitSupplement records replacement material for the open items of one type.
func (c *OnboardingDeficiencyRounds) SubmitSupplement(materialType string, evidenceVersion int, at int64) (Supplement, error) {
	return Supplement{}, errNotImplemented
}

// ReviewSupplement reviews only the still-open items carried by a supplement.
func (c *OnboardingDeficiencyRounds) ReviewSupplement(supplementID string, decisions []ItemDecision) (ReviewResult, error) {
	return ReviewResult{}, errNotImplemented
}

// CloseItem accepts and locks one open item without a supplement.
func (c *OnboardingDeficiencyRounds) CloseItem(itemNo int) error {
	return errNotImplemented
}

// LockAccepted locks every accepted item and reports how many are locked.
func (c *OnboardingDeficiencyRounds) LockAccepted() int {
	return 0
}

// AmendItem changes a locked item and sends the whole case back to round one.
func (c *OnboardingDeficiencyRounds) AmendItem(itemNo int, materialType string, evidenceVersion int, at int64) (AmendResult, error) {
	return AmendResult{}, errNotImplemented
}

// ExtendDeadline extends the current deadline once for the current round.
func (c *OnboardingDeficiencyRounds) ExtendDeadline(newDeadline int64) error {
	return errNotImplemented
}

// CloseFinal closes the case for good.
func (c *OnboardingDeficiencyRounds) CloseFinal(at int64) error {
	return errNotImplemented
}

// Rounds reports how many supplement rounds have been used.
func (c *OnboardingDeficiencyRounds) Rounds() int {
	return 0
}

// Deadline reports the current supplement deadline.
func (c *OnboardingDeficiencyRounds) Deadline() int64 {
	return 0
}

// Deficiencies returns the defect items in item-number order.
func (c *OnboardingDeficiencyRounds) Deficiencies() []Deficiency {
	return nil
}

// State reports the case state.
func (c *OnboardingDeficiencyRounds) State() string {
	return ""
}

// Snapshot exports the recoverable state of the case.
func (c *OnboardingDeficiencyRounds) Snapshot() OnboardingSnapshot {
	return OnboardingSnapshot{}
}

// Restore replaces the case state with a validated snapshot.
func (c *OnboardingDeficiencyRounds) Restore(snap OnboardingSnapshot) error {
	return errNotImplemented
}
