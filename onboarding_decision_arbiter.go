package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const decisionBatchWindow = time.Millisecond

var (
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
	mu               sync.RWMutex
	cases            map[string]*caseRecord
	decisions        map[string][]*Decision
	decisionByID     map[string]*Decision
	effective        map[string]string
	objections       map[string]*Objection
	objectionsByCase map[string][]string
	tentative        map[string]map[string]struct{}
	batchUntil       map[string]time.Time
	decisionSeq      int64
	objectionSeq     int64
}

type caseRecord struct {
	ID               string
	Version          int
	IdentityVerified bool
	RiskReport       bool
}

type snapshotState struct {
	Schema       int                    `json:"schema"`
	Cases        []caseRecord           `json:"cases"`
	Decisions    map[string][]Decision  `json:"decisions"`
	Effective    map[string]string      `json:"effective"`
	Objections   map[string][]Objection `json:"objections"`
	DecisionSeq  int64                  `json:"decisionSeq"`
	ObjectionSeq int64                  `json:"objectionSeq"`
}

// NewOnboardingDecisionArbiter creates an empty arbiter.
func NewOnboardingDecisionArbiter() *OnboardingDecisionArbiter {
	return &OnboardingDecisionArbiter{
		cases:            make(map[string]*caseRecord),
		decisions:        make(map[string][]*Decision),
		decisionByID:     make(map[string]*Decision),
		effective:        make(map[string]string),
		objections:       make(map[string]*Objection),
		objectionsByCase: make(map[string][]string),
		tentative:        make(map[string]map[string]struct{}),
		batchUntil:       make(map[string]time.Time),
	}
}

// OpenCase registers one onboarding case with its version and entry facts.
func (a *OnboardingDecisionArbiter) OpenCase(caseID string, version int, identityVerified, riskReport bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if strings.TrimSpace(caseID) == "" || version <= 0 {
		return ErrInvalidCase
	}
	if _, exists := a.cases[caseID]; exists {
		return ErrCaseExists
	}
	a.cases[caseID] = &caseRecord{
		ID:               caseID,
		Version:          version,
		IdentityVerified: identityVerified,
		RiskReport:       riskReport,
	}
	a.decisions[caseID] = nil
	a.objectionsByCase[caseID] = nil
	return nil
}

// Precheck reports whether one review entry may compete for the case.
func (a *OnboardingDecisionArbiter) Precheck(caseID, entry string) (bool, error) {
	if !validEntry(entry) {
		return false, ErrUnknownEntry
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	c, ok := a.cases[caseID]
	if !ok {
		return false, ErrCaseNotFound
	}
	return a.precheckLocked(c, entry, false), nil
}

// SubmitDecision records one decision and arbitrates it against the current one.
func (a *OnboardingDecisionArbiter) SubmitDecision(caseID, entry, outcome string, expectedVersion int) (Decision, error) {
	if !validEntry(entry) {
		return Decision{}, ErrUnknownEntry
	}
	if !validOutcome(outcome) {
		return Decision{}, ErrInvalidOutcome
	}

	a.mu.Lock()
	c, ok := a.cases[caseID]
	if !ok {
		a.mu.Unlock()
		return Decision{}, ErrCaseNotFound
	}
	if expectedVersion != c.Version {
		a.mu.Unlock()
		return Decision{}, ErrVersionConflict
	}
	if effective, ok := a.effectiveDecisionLocked(caseID); ok &&
		outcome != effective.Outcome &&
		a.hasReversedOutcomeLocked(caseID, outcome) {
		a.mu.Unlock()
		return Decision{}, ErrNotEffective
	}

	var batchDeadline time.Time
	if _, hasEffective := a.effectiveDecisionLocked(caseID); !hasEffective {
		now := time.Now()
		batchDeadline = a.batchUntil[caseID]
		if batchDeadline.IsZero() || now.After(batchDeadline) {
			batchDeadline = now.Add(decisionBatchWindow)
			a.batchUntil[caseID] = batchDeadline
		}
	}

	a.decisionSeq++
	d := &Decision{
		ID:      fmt.Sprintf("D-%d", a.decisionSeq),
		CaseID:  caseID,
		Entry:   entry,
		Outcome: outcome,
		Seq:     a.decisionSeq,
		State:   DecisionPending,
	}
	a.decisions[caseID] = append(a.decisions[caseID], d)
	a.decisionByID[d.ID] = d
	if a.tentative[caseID] == nil {
		a.tentative[caseID] = make(map[string]struct{})
	}
	a.tentative[caseID][d.ID] = struct{}{}
	a.mu.Unlock()

	// Decisions submitted while the case has no current decision share one
	// short batch window before being ordered by entry priority and sequence.
	if !batchDeadline.IsZero() {
		if wait := time.Until(batchDeadline); wait > 0 {
			time.Sleep(wait)
		}
	}
	runtime.Gosched()

	a.mu.Lock()
	a.arbitrateLocked(caseID)
	settled, ok := a.decisionByID[d.ID]
	if !ok {
		a.mu.Unlock()
		return Decision{}, ErrDecisionNotFound
	}
	result := *settled
	a.mu.Unlock()
	return result, nil
}

// EffectiveDecision returns the current effective decision of one case.
func (a *OnboardingDecisionArbiter) EffectiveDecision(caseID string) (Decision, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if _, ok := a.cases[caseID]; !ok {
		return Decision{}, false
	}
	d, ok := a.effectiveDecisionLocked(caseID)
	if !ok {
		return Decision{}, false
	}
	return *d, true
}

// RaiseObjection appends an objection that references one effective decision.
func (a *OnboardingDecisionArbiter) RaiseObjection(caseID, decisionID, reason string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.cases[caseID]; !ok {
		return "", ErrCaseNotFound
	}
	if strings.TrimSpace(reason) == "" {
		return "", ErrInvalidObjection
	}
	d, ok := a.decisionByID[decisionID]
	if !ok || d.CaseID != caseID {
		return "", ErrDecisionNotFound
	}
	if d.State != DecisionEffective || a.effective[caseID] != d.ID {
		return "", ErrNotEffective
	}
	return a.appendObjectionLocked(caseID, d.ID, reason), nil
}

// ReviewObjection returns one objection for review.
func (a *OnboardingDecisionArbiter) ReviewObjection(objectionID string) (Objection, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	o, ok := a.objections[objectionID]
	if !ok {
		return Objection{}, ErrObjectionNotFound
	}
	return *o, nil
}

// Uphold closes one objection and keeps the effective decision.
func (a *OnboardingDecisionArbiter) Uphold(objectionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	o, ok := a.objections[objectionID]
	if !ok {
		return ErrObjectionNotFound
	}
	if o.State != ObjectionOpen {
		return ErrObjectionClosed
	}
	o.State = ObjectionUpheld
	return nil
}

// Overturn closes one objection and installs a new current decision.
func (a *OnboardingDecisionArbiter) Overturn(objectionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	o, ok := a.objections[objectionID]
	if !ok {
		return ErrObjectionNotFound
	}
	if o.State != ObjectionOpen {
		return ErrObjectionClosed
	}
	original, ok := a.decisionByID[o.DecisionID]
	if !ok || original.CaseID != o.CaseID {
		return ErrDecisionNotFound
	}
	if original.State != DecisionEffective || a.effective[o.CaseID] != original.ID {
		return ErrNotEffective
	}

	newOutcome, ok := oppositeOutcome(original.Outcome)
	if !ok {
		return ErrInvalidOutcome
	}

	o.State = ObjectionOverturned
	original.State = DecisionReversed

	a.decisionSeq++
	replacement := &Decision{
		ID:           fmt.Sprintf("D-%d", a.decisionSeq),
		CaseID:       o.CaseID,
		Entry:        original.Entry,
		Outcome:      newOutcome,
		Seq:          a.decisionSeq,
		State:        DecisionEffective,
		Replaces:     original.ID,
		FromOverturn: true,
	}
	a.decisions[o.CaseID] = append(a.decisions[o.CaseID], replacement)
	a.decisionByID[replacement.ID] = replacement
	a.effective[o.CaseID] = replacement.ID
	return nil
}

// Decisions returns every decision of one case in submission order.
func (a *OnboardingDecisionArbiter) Decisions(caseID string) []Decision {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if _, ok := a.cases[caseID]; !ok {
		return nil
	}
	list := a.decisions[caseID]
	out := make([]Decision, 0, len(list))
	for _, d := range list {
		if a.isTentativeLocked(caseID, d.ID) {
			continue
		}
		out = append(out, *d)
	}
	return out
}

// Objections returns every objection of one case in creation order.
func (a *OnboardingDecisionArbiter) Objections(caseID string) []Objection {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if _, ok := a.cases[caseID]; !ok {
		return nil
	}
	ids := a.objectionsByCase[caseID]
	out := make([]Objection, 0, len(ids))
	for _, id := range ids {
		if o, ok := a.objections[id]; ok {
			out = append(out, *o)
		}
	}
	return out
}

// Snapshot serializes the whole arbiter state.
func (a *OnboardingDecisionArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.settleAllLocked()

	state := snapshotState{
		Schema:       1,
		Cases:        make([]caseRecord, 0, len(a.cases)),
		Decisions:    make(map[string][]Decision, len(a.decisions)),
		Effective:    make(map[string]string, len(a.effective)),
		Objections:   make(map[string][]Objection, len(a.objectionsByCase)),
		DecisionSeq:  a.decisionSeq,
		ObjectionSeq: a.objectionSeq,
	}
	for _, c := range a.cases {
		state.Cases = append(state.Cases, *c)
	}
	sort.Slice(state.Cases, func(i, j int) bool {
		return state.Cases[i].ID < state.Cases[j].ID
	})
	for caseID, list := range a.decisions {
		copies := make([]Decision, 0, len(list))
		for _, d := range list {
			copies = append(copies, *d)
		}
		state.Decisions[caseID] = copies
	}
	for caseID, id := range a.effective {
		state.Effective[caseID] = id
	}
	for caseID, ids := range a.objectionsByCase {
		copies := make([]Objection, 0, len(ids))
		for _, id := range ids {
			if o, ok := a.objections[id]; ok {
				copies = append(copies, *o)
			}
		}
		state.Objections[caseID] = copies
	}
	return json.Marshal(state)
}

// Restore replaces the arbiter state from a snapshot.
func (a *OnboardingDecisionArbiter) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("arbiter: decode snapshot: %w", err)
	}
	if state.Schema != 1 {
		return fmt.Errorf("arbiter: unsupported snapshot schema %d", state.Schema)
	}

	cases := make(map[string]*caseRecord, len(state.Cases))
	for i := range state.Cases {
		c := state.Cases[i]
		if strings.TrimSpace(c.ID) == "" || c.Version <= 0 {
			return fmt.Errorf("arbiter: snapshot contains an invalid case")
		}
		if _, exists := cases[c.ID]; exists {
			return fmt.Errorf("arbiter: snapshot contains duplicate case %q", c.ID)
		}
		cc := c
		cases[c.ID] = &cc
	}

	decisions := make(map[string][]*Decision, len(cases))
	for caseID := range cases {
		decisions[caseID] = nil
	}
	decisionByID := make(map[string]*Decision)
	seenSeq := make(map[int64]struct{})
	var maxDecisionSeq int64
	for caseID, list := range state.Decisions {
		if _, ok := cases[caseID]; !ok {
			return fmt.Errorf("arbiter: snapshot decision belongs to unknown case %q", caseID)
		}
		caseDecisions := make([]*Decision, 0, len(list))
		effectiveCount := 0
		for i := range list {
			d := list[i]
			if d.ID == "" || d.CaseID != caseID {
				return fmt.Errorf("arbiter: snapshot contains an invalid decision")
			}
			if !validEntry(d.Entry) || !validOutcome(d.Outcome) || !validDecisionState(d.State) {
				return fmt.Errorf("arbiter: snapshot decision %q is invalid", d.ID)
			}
			if d.Seq <= 0 {
				return fmt.Errorf("arbiter: snapshot decision %q has an invalid sequence", d.ID)
			}
			if _, exists := decisionByID[d.ID]; exists {
				return fmt.Errorf("arbiter: snapshot contains duplicate decision %q", d.ID)
			}
			if _, exists := seenSeq[d.Seq]; exists {
				return fmt.Errorf("arbiter: snapshot contains duplicate decision sequence %d", d.Seq)
			}
			if d.State == DecisionEffective {
				effectiveCount++
			}
			dd := d
			caseDecisions = append(caseDecisions, &dd)
			decisionByID[d.ID] = &dd
			seenSeq[d.Seq] = struct{}{}
			if d.Seq > maxDecisionSeq {
				maxDecisionSeq = d.Seq
			}
		}
		if effectiveCount > 1 {
			return fmt.Errorf("arbiter: case %q has multiple effective decisions", caseID)
		}
		decisions[caseID] = caseDecisions
	}

	for _, list := range decisions {
		for _, d := range list {
			if d.FromOverturn {
				if d.Replaces == "" {
					return fmt.Errorf("arbiter: overturned decision %q has no replaced decision", d.ID)
				}
				original, ok := decisionByID[d.Replaces]
				if !ok || original.CaseID != d.CaseID {
					return fmt.Errorf("arbiter: overturned decision %q references an unknown decision", d.ID)
				}
				if original.State != DecisionReversed || original.Seq >= d.Seq {
					return fmt.Errorf("arbiter: overturned decision %q has an invalid replaced decision", d.ID)
				}
				if opposite, _ := oppositeOutcome(original.Outcome); opposite != d.Outcome {
					return fmt.Errorf("arbiter: overturned decision %q does not reverse its original", d.ID)
				}
			} else if d.Replaces != "" {
				return fmt.Errorf("arbiter: decision %q has a replacement marker without overturn", d.ID)
			}
		}
	}

	effective := make(map[string]string)
	for caseID, list := range decisions {
		var effectiveID string
		for _, d := range list {
			if d.State == DecisionEffective {
				effectiveID = d.ID
				break
			}
		}
		pointer := state.Effective[caseID]
		if effectiveID == "" {
			if pointer != "" {
				return fmt.Errorf("arbiter: case %q has a dangling effective pointer", caseID)
			}
			continue
		}
		if pointer != effectiveID {
			return fmt.Errorf("arbiter: case %q effective pointer is inconsistent", caseID)
		}
		effective[caseID] = effectiveID
	}
	for caseID, pointer := range state.Effective {
		if pointer == "" {
			continue
		}
		if _, ok := cases[caseID]; !ok {
			return fmt.Errorf("arbiter: effective pointer belongs to unknown case %q", caseID)
		}
		if effective[caseID] != pointer {
			return fmt.Errorf("arbiter: case %q effective pointer is inconsistent", caseID)
		}
	}

	objections := make(map[string]*Objection, len(state.Objections))
	for caseID, list := range state.Objections {
		if _, ok := cases[caseID]; !ok {
			return fmt.Errorf("arbiter: snapshot objection belongs to unknown case %q", caseID)
		}
		for i := range list {
			o := list[i]
			if o.ID == "" || o.CaseID != caseID || strings.TrimSpace(o.Reason) == "" {
				return fmt.Errorf("arbiter: snapshot contains an invalid objection")
			}
			if !validObjectionState(o.State) {
				return fmt.Errorf("arbiter: snapshot objection %q has an invalid state", o.ID)
			}
			if _, exists := objections[o.ID]; exists {
				return fmt.Errorf("arbiter: snapshot contains duplicate objection %q", o.ID)
			}
			d, ok := decisionByID[o.DecisionID]
			if !ok || d.CaseID != caseID {
				return fmt.Errorf("arbiter: objection %q references an unknown decision", o.ID)
			}
			oo := o
			objections[o.ID] = &oo
		}
	}

	objectionsByCase := make(map[string][]string, len(cases))
	for caseID := range cases {
		objectionsByCase[caseID] = nil
	}
	for caseID, list := range state.Objections {
		for i := range list {
			objectionsByCase[caseID] = append(objectionsByCase[caseID], list[i].ID)
		}
	}

	decisionSeq := state.DecisionSeq
	if decisionSeq < maxDecisionSeq {
		decisionSeq = maxDecisionSeq
	}
	objectionSeq := state.ObjectionSeq
	for _, o := range objections {
		var seq int64
		if _, err := fmt.Sscanf(o.ID, "O-%d", &seq); err == nil && seq > objectionSeq {
			objectionSeq = seq
		}
	}

	a.mu.Lock()
	a.cases = cases
	a.decisions = decisions
	a.decisionByID = decisionByID
	a.effective = effective
	a.objections = objections
	a.objectionsByCase = objectionsByCase
	a.tentative = make(map[string]map[string]struct{})
	a.batchUntil = make(map[string]time.Time)
	a.decisionSeq = decisionSeq
	a.objectionSeq = objectionSeq
	a.mu.Unlock()
	return nil
}

func (a *OnboardingDecisionArbiter) precheckLocked(c *caseRecord, entry string, includeTentative bool) bool {
	switch entry {
	case EntryInitial:
		return c.IdentityVerified
	case EntryReview:
		for _, d := range a.decisions[c.ID] {
			if d.Entry != EntryInitial {
				continue
			}
			if !includeTentative && a.isTentativeLocked(c.ID, d.ID) {
				continue
			}
			return true
		}
		return false
	case EntryRisk:
		return c.RiskReport
	default:
		return false
	}
}

func (a *OnboardingDecisionArbiter) arbitrateLocked(caseID string) {
	pendingIDs := a.tentative[caseID]
	if len(pendingIDs) == 0 {
		return
	}
	c, ok := a.cases[caseID]
	if !ok {
		delete(a.tentative, caseID)
		return
	}

	candidates := make([]*Decision, 0, len(pendingIDs))
	for _, d := range a.decisions[caseID] {
		if _, ok := pendingIDs[d.ID]; ok {
			candidates = append(candidates, d)
		}
	}
	delete(a.tentative, caseID)
	delete(a.batchUntil, caseID)
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := entryPriority(candidates[i].Entry), entryPriority(candidates[j].Entry)
		if left != right {
			return left < right
		}
		return candidates[i].Seq < candidates[j].Seq
	})

	for _, d := range candidates {
		d.State = DecisionPending
		if !a.precheckLocked(c, d.Entry, true) {
			continue
		}

		effective, exists := a.effectiveDecisionLocked(caseID)
		if !exists {
			d.State = DecisionEffective
			a.effective[caseID] = d.ID
			continue
		}
		if d.Outcome == effective.Outcome {
			d.State = DecisionRecorded
			continue
		}

		d.State = DecisionRecorded
		a.appendObjectionLocked(caseID, effective.ID,
			fmt.Sprintf("contrary %s decision %s", d.Entry, d.ID))
	}
}

func (a *OnboardingDecisionArbiter) settleAllLocked() {
	keys := make([]string, 0, len(a.tentative))
	for caseID := range a.tentative {
		keys = append(keys, caseID)
	}
	sort.Strings(keys)
	for _, caseID := range keys {
		a.arbitrateLocked(caseID)
	}
}

func (a *OnboardingDecisionArbiter) effectiveDecisionLocked(caseID string) (*Decision, bool) {
	id := a.effective[caseID]
	if id == "" {
		return nil, false
	}
	d, ok := a.decisionByID[id]
	if !ok || d.State != DecisionEffective {
		return nil, false
	}
	return d, true
}

func (a *OnboardingDecisionArbiter) hasReversedOutcomeLocked(caseID, outcome string) bool {
	for _, d := range a.decisions[caseID] {
		if d.State == DecisionReversed && d.Outcome == outcome {
			return true
		}
	}
	return false
}

func (a *OnboardingDecisionArbiter) isTentativeLocked(caseID, decisionID string) bool {
	ids, ok := a.tentative[caseID]
	if !ok {
		return false
	}
	_, ok = ids[decisionID]
	return ok
}

func (a *OnboardingDecisionArbiter) appendObjectionLocked(caseID, decisionID, reason string) string {
	a.objectionSeq++
	o := &Objection{
		ID:         fmt.Sprintf("O-%d", a.objectionSeq),
		CaseID:     caseID,
		DecisionID: decisionID,
		Reason:     reason,
		State:      ObjectionOpen,
	}
	a.objections[o.ID] = o
	a.objectionsByCase[caseID] = append(a.objectionsByCase[caseID], o.ID)
	return o.ID
}

func validEntry(entry string) bool {
	return entry == EntryInitial || entry == EntryReview || entry == EntryRisk
}

func validOutcome(outcome string) bool {
	return outcome == OutcomeApprove || outcome == OutcomeReject
}

func validDecisionState(state string) bool {
	switch state {
	case DecisionPending, DecisionEffective, DecisionRecorded, DecisionReversed:
		return true
	default:
		return false
	}
}

func validObjectionState(state string) bool {
	switch state {
	case ObjectionOpen, ObjectionUpheld, ObjectionOverturned:
		return true
	default:
		return false
	}
}

func entryPriority(entry string) int {
	switch entry {
	case EntryInitial:
		return 0
	case EntryReview:
		return 1
	case EntryRisk:
		return 2
	default:
		return 3
	}
}

func oppositeOutcome(outcome string) (string, bool) {
	switch outcome {
	case OutcomeApprove:
		return OutcomeReject, true
	case OutcomeReject:
		return OutcomeApprove, true
	default:
		return "", false
	}
}
