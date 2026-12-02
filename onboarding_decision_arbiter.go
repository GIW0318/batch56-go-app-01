package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCase         = errors.New("arbiter: invalid case")
	ErrCaseExists          = errors.New("arbiter: case already opened")
	ErrCaseNotFound        = errors.New("arbiter: case not found")
	ErrUnknownEntry        = errors.New("arbiter: unknown review entry")
	ErrInvalidOutcome      = errors.New("arbiter: invalid decision outcome")
	ErrVersionConflict     = errors.New("arbiter: case version conflict")
	ErrDecisionNotFound    = errors.New("arbiter: decision not found")
	ErrNotEffective        = errors.New("arbiter: decision is not effective")
	ErrInvalidObjection    = errors.New("arbiter: invalid objection")
	ErrObjectionNotFound   = errors.New("arbiter: objection not found")
	ErrObjectionClosed     = errors.New("arbiter: objection already closed")
	ErrNoEffectiveDecision = errors.New("arbiter: no effective decision")
)

// Review entries.
const (
	EntryInitial = "initial"
	EntryReview  = "review"
	EntryRisk    = "risk"
)

// Decision outcomes.
const (
	OutcomeApprove = "approve"
	OutcomeReject  = "reject"
)

// Decision states.
const (
	DecisionPending   = "pending"
	DecisionEffective = "effective"
	DecisionRecorded  = "recorded"
	DecisionReversed  = "reversed"
)

// Objection states.
const (
	ObjectionOpen       = "open"
	ObjectionUpheld     = "upheld"
	ObjectionOverturned = "overturned"
)

// Decision is one submitted review result of an onboarding case.
type Decision struct {
	ID           string
	CaseID       string
	Entry        string
	Outcome      string
	Seq          int64
	State        string
	Replaces     string
	FromOverturn bool
}

// Objection is one review request that references an effective decision.
type Objection struct {
	ID         string
	CaseID     string
	DecisionID string
	Reason     string
	State      string
}

// OnboardingDecisionArbiter keeps cases, decisions and objections.
type OnboardingDecisionArbiter struct {
	cases            map[string]*caseRecord
	decisions        map[string][]*Decision
	effective        map[string]string
	objections       map[string]*Objection
	objectionsByCase map[string][]string
	decisionSeq      int64
	objectionSeq     int64
}

type caseRecord struct {
	ID               string
	Version          int
	IdentityVerified bool
	RiskReport       bool
}

// NewOnboardingDecisionArbiter creates an empty arbiter.
func NewOnboardingDecisionArbiter() *OnboardingDecisionArbiter {
	return &OnboardingDecisionArbiter{
		cases:            make(map[string]*caseRecord),
		decisions:        make(map[string][]*Decision),
		effective:        make(map[string]string),
		objections:       make(map[string]*Objection),
		objectionsByCase: make(map[string][]string),
	}
}

// OpenCase registers one onboarding case with its version and entry facts.
func (a *OnboardingDecisionArbiter) OpenCase(caseID string, version int, identityVerified, riskReport bool) error {
	return errNotImplemented
}

// Precheck reports whether one review entry may compete for the case.
func (a *OnboardingDecisionArbiter) Precheck(caseID, entry string) (bool, error) {
	return false, errNotImplemented
}

// SubmitDecision records one decision and arbitrates it against the current one.
func (a *OnboardingDecisionArbiter) SubmitDecision(caseID, entry, outcome string, expectedVersion int) (Decision, error) {
	return Decision{}, errNotImplemented
}

// EffectiveDecision returns the current effective decision of one case.
func (a *OnboardingDecisionArbiter) EffectiveDecision(caseID string) (Decision, bool) {
	return Decision{}, false
}

// RaiseObjection appends an objection that references one effective decision.
func (a *OnboardingDecisionArbiter) RaiseObjection(caseID, decisionID, reason string) (string, error) {
	return "", errNotImplemented
}

// ReviewObjection returns one objection for review.
func (a *OnboardingDecisionArbiter) ReviewObjection(objectionID string) (Objection, error) {
	return Objection{}, errNotImplemented
}

// Uphold closes one objection and keeps the effective decision.
func (a *OnboardingDecisionArbiter) Uphold(objectionID string) error {
	return errNotImplemented
}

// Overturn closes one objection and installs a new current decision.
func (a *OnboardingDecisionArbiter) Overturn(objectionID string) error {
	return errNotImplemented
}

// Decisions returns every decision of one case in submission order.
func (a *OnboardingDecisionArbiter) Decisions(caseID string) []Decision {
	return nil
}

// Objections returns every objection of one case in creation order.
func (a *OnboardingDecisionArbiter) Objections(caseID string) []Objection {
	return nil
}

// Snapshot serializes the whole arbiter state.
func (a *OnboardingDecisionArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *OnboardingDecisionArbiter) Restore(data []byte) error {
	return errNotImplemented
}
