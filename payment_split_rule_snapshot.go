package task

import "errors"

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

// RuleVersion is one published split rule version.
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
}

// NewSplitRuleSnapshotter builds an empty snapshotter.
func NewSplitRuleSnapshotter(opts SnapshotterOptions) (*SplitRuleSnapshotter, error) {
	return nil, errNotImplemented
}

// DefineRuleVersion creates one draft rule version.
func (s *SplitRuleSnapshotter) DefineRuleVersion(version string, ratios []PayeeRatio) (RuleVersion, error) {
	return RuleVersion{}, errNotImplemented
}

// PublishRuleVersion publishes a draft or previously stopped version.
func (s *SplitRuleSnapshotter) PublishRuleVersion(version string) (RuleVersion, error) {
	return RuleVersion{}, errNotImplemented
}

// FreezeRule stops one published version from taking new payments.
func (s *SplitRuleSnapshotter) FreezeRule(version string) (RuleVersion, error) {
	return RuleVersion{}, errNotImplemented
}

// ListRuleVersions reports every rule version in definition order.
func (s *SplitRuleSnapshotter) ListRuleVersions() []RuleVersion {
	return nil
}

// PinAtCapture pins the currently published rule version to one payment.
func (s *SplitRuleSnapshotter) PinAtCapture(paymentID string, amount int64) (Pin, error) {
	return Pin{}, errNotImplemented
}

// PinOf returns the pinned rule of one payment.
func (s *SplitRuleSnapshotter) PinOf(paymentID string) (Pin, bool) {
	return Pin{}, false
}

// BuildSplitPlan builds the unique split plan of one pinned payment.
func (s *SplitRuleSnapshotter) BuildSplitPlan(paymentID string) (SplitPlan, error) {
	return SplitPlan{}, errNotImplemented
}

// SettlePlan marks one split plan as settled.
func (s *SplitRuleSnapshotter) SettlePlan(paymentID string) (SplitPlan, error) {
	return SplitPlan{}, errNotImplemented
}

// RequestAdjustment opens a delta-only adjustment against a pinned payment.
func (s *SplitRuleSnapshotter) RequestAdjustment(paymentID, newVersion string) (Adjustment, error) {
	return Adjustment{}, errNotImplemented
}

// ApplyDelta applies the stored deltas of one adjustment.
func (s *SplitRuleSnapshotter) ApplyDelta(adjustmentID string) (Adjustment, error) {
	return Adjustment{}, errNotImplemented
}

// RejectAdjustment rejects one pending adjustment.
func (s *SplitRuleSnapshotter) RejectAdjustment(adjustmentID string) (Adjustment, error) {
	return Adjustment{}, errNotImplemented
}

// CompareVersions lists the per payee difference between a plan and a rule
// version.
func (s *SplitRuleSnapshotter) CompareVersions(planID, newVersion string) ([]LineDelta, error) {
	return nil, errNotImplemented
}

// ExplainPlan reports the rule version referenced by one plan.
func (s *SplitRuleSnapshotter) ExplainPlan(paymentID string) (PlanExplanation, error) {
	return PlanExplanation{}, errNotImplemented
}

// ListAdjustments returns the adjustments of one payment in request order.
func (s *SplitRuleSnapshotter) ListAdjustments(paymentID string) []Adjustment {
	return nil
}
