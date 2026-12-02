package task

import (
	"errors"
	"fmt"
	"sort"
)

var (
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
	caseID        string
	maxRounds     int
	deadline      int64
	round         int
	extendedRound int
	state         string
	deficiencies  []Deficiency
	supplements   []Supplement
	suppSeq       int
	latestByItem  map[int]string
	voided        map[string]bool
}

// NewOnboardingDeficiencyRounds validates the case picture and starts review.
func NewOnboardingDeficiencyRounds(caseID string, maxRounds int, deadline int64) (*OnboardingDeficiencyRounds, error) {
	if caseID == "" || maxRounds <= 0 || deadline <= 0 {
		return nil, ErrInvalidCase
	}
	return &OnboardingDeficiencyRounds{
		caseID:       caseID,
		maxRounds:    maxRounds,
		deadline:     deadline,
		state:        CaseReviewing,
		latestByItem: make(map[int]string),
		voided:       make(map[string]bool),
	}, nil
}

// OpenRound starts the next supplement round.
func (c *OnboardingDeficiencyRounds) OpenRound(at int64) (int, error) {
	if c.state == CaseClosed {
		return 0, ErrCaseClosed
	}
	if c.roundOpen() {
		return 0, ErrRoundAlreadyOpen
	}
	if c.state != CaseRejected {
		return 0, ErrRoundNotOpen
	}
	if c.round >= c.maxRounds {
		return 0, ErrRoundsExhausted
	}
	if at > c.deadline {
		return 0, ErrDeadlinePassed
	}
	c.round++
	c.state = CaseSupplementOpen
	c.latestByItem = make(map[int]string)
	return c.round, nil
}

// RejectWithDeficiencies records a rejection with one defect line per item.
func (c *OnboardingDeficiencyRounds) RejectWithDeficiencies(items []DeficiencyInput) error {
	if c.state == CaseClosed {
		return ErrCaseClosed
	}
	if c.roundOpen() {
		return ErrRoundAlreadyOpen
	}
	if len(items) == 0 {
		return ErrNoDeficiencies
	}
	seen := make(map[int]bool, len(items))
	for _, item := range items {
		if item.ItemNo <= 0 || item.MaterialType == "" || item.EvidenceVersion <= 0 {
			return ErrInvalidDeficiency
		}
		if seen[item.ItemNo] {
			return ErrDuplicateDeficiency
		}
		seen[item.ItemNo] = true
	}
	deficiencies := make([]Deficiency, 0, len(items))
	for _, item := range items {
		deficiencies = append(deficiencies, Deficiency{
			ItemNo:          item.ItemNo,
			MaterialType:    item.MaterialType,
			EvidenceVersion: item.EvidenceVersion,
			State:           ItemOpen,
		})
	}
	sort.Slice(deficiencies, func(i, j int) bool {
		return deficiencies[i].ItemNo < deficiencies[j].ItemNo
	})
	c.deficiencies = deficiencies
	c.state = CaseRejected
	return nil
}

// SubmitSupplement records replacement material for the open items of one type.
func (c *OnboardingDeficiencyRounds) SubmitSupplement(materialType string, evidenceVersion int, at int64) (Supplement, error) {
	if c.state == CaseClosed {
		return Supplement{}, ErrCaseClosed
	}
	if !c.roundOpen() {
		return Supplement{}, ErrRoundNotOpen
	}
	if materialType == "" || evidenceVersion <= 0 {
		return Supplement{}, ErrInvalidSupplement
	}
	if at > c.deadline {
		return Supplement{}, ErrDeadlinePassed
	}
	var matched []int
	for _, item := range c.deficiencies {
		if item.State == ItemOpen && item.MaterialType == materialType {
			matched = append(matched, item.ItemNo)
		}
	}
	if len(matched) == 0 {
		return Supplement{}, ErrMaterialNotRequired
	}
	c.suppSeq++
	supplement := Supplement{
		ID:              fmt.Sprintf("%s-r%d-s%d", c.caseID, c.round, c.suppSeq),
		Round:           c.round,
		MaterialType:    materialType,
		EvidenceVersion: evidenceVersion,
		At:              at,
		Items:           matched,
	}
	c.supplements = append(c.supplements, supplement)
	for _, itemNo := range matched {
		c.latestByItem[itemNo] = supplement.ID
	}
	c.state = CaseSupplementSubmitted
	return supplement, nil
}

// ReviewSupplement reviews only the still-open items carried by a supplement.
func (c *OnboardingDeficiencyRounds) ReviewSupplement(supplementID string, decisions []ItemDecision) (ReviewResult, error) {
	if c.state == CaseClosed {
		return ReviewResult{}, ErrCaseClosed
	}
	supplement := c.findSupplement(supplementID)
	if supplement == nil {
		return ReviewResult{}, ErrSupplementNotFound
	}
	if c.voided[supplementID] {
		return ReviewResult{}, ErrInvalidSupplement
	}
	if supplement.Round != c.round || !c.roundOpen() {
		return ReviewResult{}, ErrRoundNotOpen
	}
	if len(decisions) == 0 {
		return ReviewResult{}, ErrNoDecisions
	}
	inSupplement := make(map[int]bool, len(supplement.Items))
	for _, itemNo := range supplement.Items {
		inSupplement[itemNo] = true
	}
	seen := make(map[int]bool, len(decisions))
	for _, decision := range decisions {
		if seen[decision.ItemNo] {
			return ReviewResult{}, ErrDuplicateDecision
		}
		seen[decision.ItemNo] = true
		item := c.findItem(decision.ItemNo)
		if item == nil || !inSupplement[decision.ItemNo] || item.State != ItemOpen {
			return ReviewResult{}, ErrItemNotInSupplement
		}
	}
	for _, itemNo := range supplement.Items {
		item := c.findItem(itemNo)
		if item.State == ItemOpen && c.latestByItem[itemNo] != supplementID {
			return ReviewResult{}, ErrInvalidSupplement
		}
	}
	var accepted []int
	for _, decision := range decisions {
		if !decision.Accepted {
			continue
		}
		item := c.findItem(decision.ItemNo)
		item.State = ItemLocked
		item.ClosedRound = supplement.Round
		accepted = append(accepted, decision.ItemNo)
	}
	sort.Ints(accepted)
	result := ReviewResult{
		Accepted: accepted,
		Open:     c.itemsByState(ItemOpen),
		Locked:   c.itemsByState(ItemLocked),
	}
	if len(result.Open) == 0 && len(c.deficiencies) > 0 {
		c.state = CaseReviewing
	} else {
		c.state = CaseRejected
	}
	return result, nil
}

// CloseItem accepts and locks one open item without a supplement.
func (c *OnboardingDeficiencyRounds) CloseItem(itemNo int) error {
	if c.state == CaseClosed {
		return ErrCaseClosed
	}
	item := c.findItem(itemNo)
	if item == nil {
		return ErrItemNotFound
	}
	if item.State != ItemOpen {
		return ErrItemNotOpen
	}
	item.State = ItemLocked
	item.ClosedRound = c.round
	if len(c.itemsByState(ItemOpen)) == 0 {
		c.state = CaseReviewing
	}
	return nil
}

// LockAccepted locks every accepted item and reports how many are locked.
func (c *OnboardingDeficiencyRounds) LockAccepted() int {
	return len(c.itemsByState(ItemLocked))
}

// AmendItem changes a locked item and sends the whole case back to round one.
func (c *OnboardingDeficiencyRounds) AmendItem(itemNo int, materialType string, evidenceVersion int, at int64) (AmendResult, error) {
	if c.state == CaseClosed {
		return AmendResult{}, ErrCaseClosed
	}
	item := c.findItem(itemNo)
	if item == nil {
		return AmendResult{}, ErrItemNotFound
	}
	if item.State != ItemLocked {
		return AmendResult{}, ErrItemNotLocked
	}
	if materialType == "" || evidenceVersion <= 0 {
		return AmendResult{}, ErrInvalidDeficiency
	}
	item.MaterialType = materialType
	item.EvidenceVersion = evidenceVersion
	for i := range c.deficiencies {
		c.deficiencies[i].State = ItemOpen
		c.deficiencies[i].ClosedRound = 0
	}
	c.round = 0
	c.extendedRound = 0
	c.state = CaseRejected
	c.latestByItem = make(map[int]string)
	for _, supplement := range c.supplements {
		c.voided[supplement.ID] = true
	}
	return AmendResult{
		Round:    0,
		Reopened: len(c.deficiencies),
		State:    c.state,
	}, nil
}

// ExtendDeadline extends the current deadline once for the current round.
func (c *OnboardingDeficiencyRounds) ExtendDeadline(newDeadline int64) error {
	if c.state == CaseClosed {
		return ErrCaseClosed
	}
	if newDeadline <= c.deadline {
		return ErrInvalidDeadline
	}
	if c.round >= 1 && c.extendedRound == c.round {
		return ErrDeadlineAlreadyExtended
	}
	c.deadline = newDeadline
	c.extendedRound = c.round
	return nil
}

// CloseFinal closes the case for good.
func (c *OnboardingDeficiencyRounds) CloseFinal(at int64) error {
	if c.state == CaseClosed {
		return ErrCaseClosed
	}
	roundsExhausted := c.round >= c.maxRounds && !c.roundOpen()
	deadlinePassed := at > c.deadline
	allClosed := len(c.deficiencies) > 0 && len(c.itemsByState(ItemOpen)) == 0
	if !roundsExhausted && !deadlinePassed && !allClosed {
		return ErrCloseNotAllowed
	}
	c.state = CaseClosed
	return nil
}

// Rounds reports how many supplement rounds have been used.
func (c *OnboardingDeficiencyRounds) Rounds() int {
	return c.round
}

// Deadline reports the current supplement deadline.
func (c *OnboardingDeficiencyRounds) Deadline() int64 {
	return c.deadline
}

// Deficiencies returns the defect items in item-number order.
func (c *OnboardingDeficiencyRounds) Deficiencies() []Deficiency {
	items := make([]Deficiency, len(c.deficiencies))
	copy(items, c.deficiencies)
	return items
}

// State reports the case state.
func (c *OnboardingDeficiencyRounds) State() string {
	return c.state
}

// Snapshot exports the recoverable state of the case.
func (c *OnboardingDeficiencyRounds) Snapshot() OnboardingSnapshot {
	snap := OnboardingSnapshot{
		CaseID:        c.caseID,
		MaxRounds:     c.maxRounds,
		Deadline:      c.deadline,
		Round:         c.round,
		ExtendedRound: c.extendedRound,
		State:         c.state,
		Deficiencies:  make([]Deficiency, len(c.deficiencies)),
		Supplements:   make([]Supplement, len(c.supplements)),
	}
	copy(snap.Deficiencies, c.deficiencies)
	for i, supplement := range c.supplements {
		items := make([]int, len(supplement.Items))
		copy(items, supplement.Items)
		supplement.Items = items
		snap.Supplements[i] = supplement
	}
	return snap
}

// Restore replaces the case state with a validated snapshot.
func (c *OnboardingDeficiencyRounds) Restore(snap OnboardingSnapshot) error {
	if err := validateSnapshot(snap); err != nil {
		return err
	}
	deficiencies := make([]Deficiency, len(snap.Deficiencies))
	copy(deficiencies, snap.Deficiencies)
	supplements := make([]Supplement, len(snap.Supplements))
	latestByItem := make(map[int]string)
	for i, supplement := range snap.Supplements {
		items := make([]int, len(supplement.Items))
		copy(items, supplement.Items)
		supplement.Items = items
		supplements[i] = supplement
		if supplement.Round == snap.Round {
			for _, itemNo := range supplement.Items {
				latestByItem[itemNo] = supplement.ID
			}
		}
	}
	c.caseID = snap.CaseID
	c.maxRounds = snap.MaxRounds
	c.deadline = snap.Deadline
	c.round = snap.Round
	c.extendedRound = snap.ExtendedRound
	c.state = snap.State
	c.deficiencies = deficiencies
	c.supplements = supplements
	c.suppSeq = len(supplements)
	c.latestByItem = latestByItem
	c.voided = make(map[string]bool)
	return nil
}

func (c *OnboardingDeficiencyRounds) roundOpen() bool {
	return c.state == CaseSupplementOpen || c.state == CaseSupplementSubmitted
}

func (c *OnboardingDeficiencyRounds) findItem(itemNo int) *Deficiency {
	for i := range c.deficiencies {
		if c.deficiencies[i].ItemNo == itemNo {
			return &c.deficiencies[i]
		}
	}
	return nil
}

func (c *OnboardingDeficiencyRounds) findSupplement(id string) *Supplement {
	for i := range c.supplements {
		if c.supplements[i].ID == id {
			return &c.supplements[i]
		}
	}
	return nil
}

func (c *OnboardingDeficiencyRounds) itemsByState(state string) []int {
	var items []int
	for _, item := range c.deficiencies {
		if item.State == state {
			items = append(items, item.ItemNo)
		}
	}
	return items
}

func validateSnapshot(snap OnboardingSnapshot) error {
	if snap.CaseID == "" || snap.MaxRounds <= 0 || snap.Deadline <= 0 {
		return ErrBadSnapshot
	}
	if snap.Round < 0 || snap.Round > snap.MaxRounds {
		return ErrBadSnapshot
	}
	if snap.ExtendedRound < 0 || snap.ExtendedRound > snap.MaxRounds {
		return ErrBadSnapshot
	}
	switch snap.State {
	case CaseReviewing, CaseRejected, CaseSupplementOpen, CaseSupplementSubmitted, CaseClosed:
	default:
		return ErrBadSnapshot
	}
	seenItems := make(map[int]bool, len(snap.Deficiencies))
	for _, item := range snap.Deficiencies {
		if item.ItemNo <= 0 || item.MaterialType == "" || item.EvidenceVersion <= 0 {
			return ErrBadSnapshot
		}
		if seenItems[item.ItemNo] {
			return ErrBadSnapshot
		}
		seenItems[item.ItemNo] = true
		if item.State != ItemOpen && item.State != ItemLocked {
			return ErrBadSnapshot
		}
		if item.ClosedRound < 0 || item.ClosedRound > snap.MaxRounds {
			return ErrBadSnapshot
		}
	}
	seenSupplements := make(map[string]bool, len(snap.Supplements))
	for _, supplement := range snap.Supplements {
		if supplement.ID == "" || seenSupplements[supplement.ID] {
			return ErrBadSnapshot
		}
		seenSupplements[supplement.ID] = true
		if supplement.Round < 1 || supplement.Round > snap.MaxRounds {
			return ErrBadSnapshot
		}
		if supplement.MaterialType == "" || supplement.EvidenceVersion <= 0 {
			return ErrBadSnapshot
		}
		for _, itemNo := range supplement.Items {
			if !seenItems[itemNo] {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}
