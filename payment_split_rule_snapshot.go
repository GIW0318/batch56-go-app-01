package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidOptions       = errors.New("invalid snapshotter options")
	ErrInvalidRatios        = errors.New("invalid payee ratios")
	ErrTooManyPayees        = errors.New("too many payees")
	ErrInvalidVersion       = errors.New("rule version must not be empty")
	ErrRuleVersionExists    = errors.New("rule version already defined")
	ErrRuleVersionNotFound  = errors.New("rule version not found")
	ErrRuleState            = errors.New("rule version is in an invalid state")
	ErrRuleAlreadyPublished = errors.New("rule version is already published")
	ErrRuleNotPublished     = errors.New("rule version is not published")
	ErrNoActiveRule         = errors.New("no published rule version")
	ErrInvalidPayment       = errors.New("invalid payment id")
	ErrInvalidAmount        = errors.New("payment amount must be positive")
	ErrPaymentNotPinned     = errors.New("payment has no pinned rule version")
	ErrPlanNotFound         = errors.New("split plan not found")
	ErrNoAdjustmentNeeded   = errors.New("new rule version equals the pinned version")
	ErrAdjustmentNotFound   = errors.New("adjustment not found")
	ErrAdjustmentState      = errors.New("adjustment is in an invalid state")
	ErrAdjustmentPending    = errors.New("payment already has a pending adjustment")
)

// Rule version states.
const (
	RuleDraft     = "draft"
	RulePublished = "published"
	RuleStopped   = "stopped"
)

// Adjustment states.
const (
	AdjustmentPending  = "pending"
	AdjustmentApplied  = "applied"
	AdjustmentRejected = "rejected"
)

// SnapshotterOptions configures the split rule snapshotter.
type SnapshotterOptions struct {
	MaxPayees int
}

// PayeeRatio is one payee share in basis points.
type PayeeRatio struct {
	Payee string
	Bps   int64
}

// RuleVersion is one split rule version.
type RuleVersion struct {
	Version string
	Ratios  []PayeeRatio
	State   string
	Seq     int64
}

// Pin is the rule version and ratios frozen when a payment succeeds.
type Pin struct {
	PaymentID   string
	RuleVersion string
	Amount      int64
	Ratios      []PayeeRatio
}

// SplitLine is one payee line of a split plan.
type SplitLine struct {
	Payee  string
	Bps    int64
	Amount int64
}

// SplitPlan is the unique split plan of one payment.
type SplitPlan struct {
	PlanID      string
	PaymentID   string
	RuleVersion string
	Amount      int64
	Lines       []SplitLine
	Settled     bool
}

// LineDelta is one payee difference between two allocations.
type LineDelta struct {
	Payee     string
	OldAmount int64
	NewAmount int64
	Delta     int64
}

// Adjustment is a delta-only correction of a pinned split plan.
type Adjustment struct {
	ID         string
	PaymentID  string
	PlanID     string
	OldVersion string
	NewVersion string
	Deltas     []LineDelta
	Status     string
}

// PlanExplanation reports which rule version a plan references.
type PlanExplanation struct {
	PaymentID   string
	PlanID      string
	RuleVersion string
	Amount      int64
	Lines       []SplitLine
	Settled     bool
}

// SplitRuleSnapshotter pins split rules to payments and keeps adjustments
// delta-only.
type SplitRuleSnapshotter struct {
	opts SnapshotterOptions

	// mu serializes every state transition. Rule publishing and capture
	// pinning run under the same lock, so their ordering is linearizable;
	// every payment-scoped operation is serialized as well.
	mu sync.Mutex

	ruleOrder []string
	rules     map[string]*RuleVersion

	pins map[string]*Pin

	plans     map[string]*SplitPlan // payment ID -> unique plan
	plansByID map[string]*SplitPlan // plan ID -> plan

	adjustments      map[string]*Adjustment   // adjustment ID -> adjustment
	adjustmentsByPay map[string][]*Adjustment // payment ID -> request order

	nextSeq int64
}

// NewSplitRuleSnapshotter builds an empty snapshotter.
func NewSplitRuleSnapshotter(opts SnapshotterOptions) (*SplitRuleSnapshotter, error) {
	if opts.MaxPayees < 1 || opts.MaxPayees > 20 {
		return nil, ErrInvalidOptions
	}
	return &SplitRuleSnapshotter{
		opts:             opts,
		rules:            make(map[string]*RuleVersion),
		pins:             make(map[string]*Pin),
		plans:            make(map[string]*SplitPlan),
		plansByID:        make(map[string]*SplitPlan),
		adjustments:      make(map[string]*Adjustment),
		adjustmentsByPay: make(map[string][]*Adjustment),
	}, nil
}

// DefineRuleVersion creates one draft rule version.
func (s *SplitRuleSnapshotter) DefineRuleVersion(version string, ratios []PayeeRatio) (RuleVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if version == "" {
		return RuleVersion{}, ErrInvalidVersion
	}
	if err := validateRatios(ratios, s.opts.MaxPayees); err != nil {
		return RuleVersion{}, err
	}
	if _, exists := s.rules[version]; exists {
		return RuleVersion{}, ErrRuleVersionExists
	}

	s.nextSeq++
	rule := &RuleVersion{
		Version: version,
		Ratios:  clonePayeeRatios(ratios),
		State:   RuleDraft,
		Seq:     s.nextSeq,
	}
	s.rules[version] = rule
	s.ruleOrder = append(s.ruleOrder, version)
	return cloneRuleVersion(rule), nil
}

// PublishRuleVersion publishes a draft or previously stopped version.
func (s *SplitRuleSnapshotter) PublishRuleVersion(version string) (RuleVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rule, ok := s.rules[version]
	if !ok {
		return RuleVersion{}, ErrRuleVersionNotFound
	}
	if rule.State == RulePublished {
		return RuleVersion{}, ErrRuleAlreadyPublished
	}

	for _, name := range s.ruleOrder {
		if name == version {
			continue
		}
		if previous := s.rules[name]; previous.State == RulePublished {
			previous.State = RuleStopped
		}
	}
	rule.State = RulePublished
	return cloneRuleVersion(rule), nil
}

// FreezeRule stops one published version from taking new payments.
func (s *SplitRuleSnapshotter) FreezeRule(version string) (RuleVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rule, ok := s.rules[version]
	if !ok {
		return RuleVersion{}, ErrRuleVersionNotFound
	}
	if rule.State != RulePublished {
		return RuleVersion{}, ErrRuleState
	}
	rule.State = RuleStopped
	return cloneRuleVersion(rule), nil
}

// ListRuleVersions reports every rule version in definition order.
func (s *SplitRuleSnapshotter) ListRuleVersions() []RuleVersion {
	s.mu.Lock()
	defer s.mu.Unlock()

	versions := make([]RuleVersion, 0, len(s.ruleOrder))
	for _, name := range s.ruleOrder {
		versions = append(versions, cloneRuleVersion(s.rules[name]))
	}
	return versions
}

// PinAtCapture pins the currently published rule version to one payment.
func (s *SplitRuleSnapshotter) PinAtCapture(paymentID string, amount int64) (Pin, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if paymentID == "" {
		return Pin{}, ErrInvalidPayment
	}
	if amount <= 0 {
		return Pin{}, ErrInvalidAmount
	}
	if existing, ok := s.pins[paymentID]; ok {
		return clonePin(existing), nil
	}

	rule := s.activeRuleLocked()
	if rule == nil {
		return Pin{}, ErrNoActiveRule
	}

	pin := &Pin{
		PaymentID:   paymentID,
		RuleVersion: rule.Version,
		Amount:      amount,
		Ratios:      clonePayeeRatios(rule.Ratios),
	}
	s.pins[paymentID] = pin
	return clonePin(pin), nil
}

// PinOf returns the pinned rule of one payment.
func (s *SplitRuleSnapshotter) PinOf(paymentID string) (Pin, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pin, ok := s.pins[paymentID]
	if !ok {
		return Pin{}, false
	}
	return clonePin(pin), true
}

// BuildSplitPlan builds the unique split plan of one pinned payment.
func (s *SplitRuleSnapshotter) BuildSplitPlan(paymentID string) (SplitPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if plan, ok := s.plans[paymentID]; ok {
		return clonePlan(plan), nil
	}
	pin, ok := s.pins[paymentID]
	if !ok {
		return SplitPlan{}, ErrPaymentNotPinned
	}

	s.nextSeq++
	plan := &SplitPlan{
		PlanID:      fmt.Sprintf("plan-%d", s.nextSeq),
		PaymentID:   paymentID,
		RuleVersion: pin.RuleVersion,
		Amount:      pin.Amount,
		Lines:       allocateLines(pin.Amount, pin.Ratios),
		Settled:     false,
	}
	s.plans[paymentID] = plan
	s.plansByID[plan.PlanID] = plan
	return clonePlan(plan), nil
}

// SettlePlan marks one split plan as settled.
func (s *SplitRuleSnapshotter) SettlePlan(paymentID string) (SplitPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	plan, ok := s.plans[paymentID]
	if !ok {
		return SplitPlan{}, ErrPlanNotFound
	}
	plan.Settled = true
	return clonePlan(plan), nil
}

// RequestAdjustment opens a delta-only adjustment against a pinned payment.
func (s *SplitRuleSnapshotter) RequestAdjustment(paymentID, newVersion string) (Adjustment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	plan, ok := s.plans[paymentID]
	if !ok {
		return Adjustment{}, ErrPlanNotFound
	}
	newRule, ok := s.rules[newVersion]
	if !ok {
		return Adjustment{}, ErrRuleVersionNotFound
	}
	if newVersion == plan.RuleVersion {
		return Adjustment{}, ErrNoAdjustmentNeeded
	}
	if newRule.State != RulePublished {
		return Adjustment{}, ErrRuleNotPublished
	}
	for _, pending := range s.adjustmentsByPay[paymentID] {
		if pending.Status == AdjustmentPending {
			return Adjustment{}, ErrAdjustmentPending
		}
	}

	s.nextSeq++
	adjustment := &Adjustment{
		ID:         fmt.Sprintf("adj-%d", s.nextSeq),
		PaymentID:  paymentID,
		PlanID:     plan.PlanID,
		OldVersion: plan.RuleVersion,
		NewVersion: newVersion,
		Deltas:     buildLineDeltas(plan, newRule),
		Status:     AdjustmentPending,
	}
	s.adjustments[adjustment.ID] = adjustment
	s.adjustmentsByPay[paymentID] = append(s.adjustmentsByPay[paymentID], adjustment)
	return cloneAdjustment(adjustment), nil
}

// ApplyDelta applies the stored deltas of one adjustment. The original plan
// lines are never rewritten; the adjustment record itself is the per-line
// recovery/charge registration.
func (s *SplitRuleSnapshotter) ApplyDelta(adjustmentID string) (Adjustment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	adjustment, ok := s.adjustments[adjustmentID]
	if !ok {
		return Adjustment{}, ErrAdjustmentNotFound
	}
	if adjustment.Status != AdjustmentPending {
		return Adjustment{}, ErrAdjustmentState
	}
	adjustment.Status = AdjustmentApplied
	return cloneAdjustment(adjustment), nil
}

// RejectAdjustment rejects one pending adjustment.
func (s *SplitRuleSnapshotter) RejectAdjustment(adjustmentID string) (Adjustment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	adjustment, ok := s.adjustments[adjustmentID]
	if !ok {
		return Adjustment{}, ErrAdjustmentNotFound
	}
	if adjustment.Status != AdjustmentPending {
		return Adjustment{}, ErrAdjustmentState
	}
	adjustment.Status = AdjustmentRejected
	return cloneAdjustment(adjustment), nil
}

// CompareVersions lists the per payee difference between a plan and a rule
// version.
func (s *SplitRuleSnapshotter) CompareVersions(planID, newVersion string) ([]LineDelta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	plan, ok := s.plansByID[planID]
	if !ok {
		return nil, ErrPlanNotFound
	}
	newRule, ok := s.rules[newVersion]
	if !ok {
		return nil, ErrRuleVersionNotFound
	}
	return buildLineDeltas(plan, newRule), nil
}

// ExplainPlan reports the rule version referenced by one plan.
func (s *SplitRuleSnapshotter) ExplainPlan(paymentID string) (PlanExplanation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	plan, ok := s.plans[paymentID]
	if !ok {
		return PlanExplanation{}, ErrPlanNotFound
	}
	return PlanExplanation{
		PaymentID:   plan.PaymentID,
		PlanID:      plan.PlanID,
		RuleVersion: plan.RuleVersion,
		Amount:      plan.Amount,
		Lines:       cloneSplitLines(plan.Lines),
		Settled:     plan.Settled,
	}, nil
}

// ListAdjustments returns the adjustments of one payment in request order.
func (s *SplitRuleSnapshotter) ListAdjustments(paymentID string) []Adjustment {
	s.mu.Lock()
	defer s.mu.Unlock()

	source := s.adjustmentsByPay[paymentID]
	if len(source) == 0 {
		return nil
	}
	adjustments := make([]Adjustment, 0, len(source))
	for _, adjustment := range source {
		adjustments = append(adjustments, cloneAdjustment(adjustment))
	}
	return adjustments
}

// activeRuleLocked returns the currently published rule. The caller must hold
// s.mu.
func (s *SplitRuleSnapshotter) activeRuleLocked() *RuleVersion {
	for _, name := range s.ruleOrder {
		if rule := s.rules[name]; rule.State == RulePublished {
			return rule
		}
	}
	return nil
}

func validateRatios(ratios []PayeeRatio, maxPayees int) error {
	if len(ratios) > maxPayees {
		return ErrTooManyPayees
	}
	if len(ratios) == 0 {
		return ErrInvalidRatios
	}

	seen := make(map[string]struct{}, len(ratios))
	var total int64
	for _, ratio := range ratios {
		if ratio.Payee == "" {
			return ErrInvalidRatios
		}
		if _, duplicated := seen[ratio.Payee]; duplicated {
			return ErrInvalidRatios
		}
		seen[ratio.Payee] = struct{}{}
		if ratio.Bps <= 0 {
			return ErrInvalidRatios
		}
		total += ratio.Bps
	}
	if total != 10000 {
		return ErrInvalidRatios
	}
	return nil
}

// allocateLines splits amount by basis points. Floors are taken per payee and
// the rounding tail is assigned to the first payee so the line totals equal
// the payment amount exactly.
func allocateLines(amount int64, ratios []PayeeRatio) []SplitLine {
	lines := make([]SplitLine, 0, len(ratios))
	var allocated int64
	for _, ratio := range ratios {
		share := basisShare(amount, ratio.Bps)
		lines = append(lines, SplitLine{
			Payee:  ratio.Payee,
			Bps:    ratio.Bps,
			Amount: share,
		})
		allocated += share
	}
	if len(lines) > 0 {
		lines[0].Amount += amount - allocated
	}
	return lines
}

// basisShare returns floor(amount*bps/10000) without overflowing for large
// positive amounts and bps <= 10000.
func basisShare(amount, bps int64) int64 {
	return (amount/10000)*bps + (amount%10000)*bps/10000
}

// buildLineDeltas aligns the immutable plan lines with a fresh allocation
// under newRule and returns new-minus-old differences per payee.
func buildLineDeltas(plan *SplitPlan, newRule *RuleVersion) []LineDelta {
	oldAmount := make(map[string]int64, len(plan.Lines))
	for _, line := range plan.Lines {
		oldAmount[line.Payee] = line.Amount
	}

	newLines := allocateLines(plan.Amount, newRule.Ratios)
	newAmount := make(map[string]int64, len(newLines))
	for _, line := range newLines {
		newAmount[line.Payee] = line.Amount
	}

	deltas := make([]LineDelta, 0, len(plan.Lines)+len(newLines))
	aligned := make(map[string]struct{}, len(plan.Lines))
	for _, line := range plan.Lines {
		newAmountValue := newAmount[line.Payee]
		deltas = append(deltas, LineDelta{
			Payee:     line.Payee,
			OldAmount: line.Amount,
			NewAmount: newAmountValue,
			Delta:     newAmountValue - line.Amount,
		})
		aligned[line.Payee] = struct{}{}
	}
	for _, line := range newLines {
		if _, ok := aligned[line.Payee]; ok {
			continue
		}
		deltas = append(deltas, LineDelta{
			Payee:     line.Payee,
			OldAmount: 0,
			NewAmount: line.Amount,
			Delta:     line.Amount,
		})
	}
	return deltas
}

func clonePayeeRatios(ratios []PayeeRatio) []PayeeRatio {
	if ratios == nil {
		return nil
	}
	cloned := make([]PayeeRatio, len(ratios))
	copy(cloned, ratios)
	return cloned
}

func cloneSplitLines(lines []SplitLine) []SplitLine {
	if lines == nil {
		return nil
	}
	cloned := make([]SplitLine, len(lines))
	copy(cloned, lines)
	return cloned
}

func cloneLineDeltas(deltas []LineDelta) []LineDelta {
	if deltas == nil {
		return nil
	}
	cloned := make([]LineDelta, len(deltas))
	copy(cloned, deltas)
	return cloned
}

func cloneRuleVersion(rule *RuleVersion) RuleVersion {
	return RuleVersion{
		Version: rule.Version,
		Ratios:  clonePayeeRatios(rule.Ratios),
		State:   rule.State,
		Seq:     rule.Seq,
	}
}

func clonePin(pin *Pin) Pin {
	return Pin{
		PaymentID:   pin.PaymentID,
		RuleVersion: pin.RuleVersion,
		Amount:      pin.Amount,
		Ratios:      clonePayeeRatios(pin.Ratios),
	}
}

func clonePlan(plan *SplitPlan) SplitPlan {
	return SplitPlan{
		PlanID:      plan.PlanID,
		PaymentID:   plan.PaymentID,
		RuleVersion: plan.RuleVersion,
		Amount:      plan.Amount,
		Lines:       cloneSplitLines(plan.Lines),
		Settled:     plan.Settled,
	}
}

func cloneAdjustment(adjustment *Adjustment) Adjustment {
	return Adjustment{
		ID:         adjustment.ID,
		PaymentID:  adjustment.PaymentID,
		PlanID:     adjustment.PlanID,
		OldVersion: adjustment.OldVersion,
		NewVersion: adjustment.NewVersion,
		Deltas:     cloneLineDeltas(adjustment.Deltas),
		Status:     adjustment.Status,
	}
}
