package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidOptions      = errors.New("invalid planner options")
	ErrInvalidBundle       = errors.New("invalid bundle id")
	ErrBundleExists        = errors.New("bundle already registered")
	ErrBundleNotFound      = errors.New("bundle not found")
	ErrBundleRetired       = errors.New("bundle is retired")
	ErrInvalidComponent    = errors.New("invalid component")
	ErrTooManyComponents   = errors.New("too many components")
	ErrComponentNotFound   = errors.New("component not found")
	ErrComponentConflict   = errors.New("component sku conflicts with its registry entry")
	ErrInvalidPrice        = errors.New("component price must not be negative")
	ErrPriceNotSnapshotted = errors.New("component price snapshot is missing")
	ErrPlanNotFound        = errors.New("split plan not found")
	ErrOrderExists         = errors.New("legacy order already registered")
	ErrOrderNotFound       = errors.New("legacy order not found")
	ErrChildNotFound       = errors.New("child sku not found")
)

// Bundle states.
const (
	BundleActive   = "active"
	BundlePlanning = "planning"
	BundleRetired  = "retired"
)

// Child sku states.
const (
	ChildPendingListing = "pending_listing"
)

// PlannerOptions configures the bundle split planner.
type PlannerOptions struct {
	MaxComponents int
}

// ComponentRef is one component of a bundle.
type ComponentRef struct {
	ComponentID  string
	SKU          string
	Qty          int
	Price        int64
	Attributes   map[string]string
	Discontinued bool
}

// Bundle is one registered bundle.
type Bundle struct {
	BundleID   string
	State      string
	Components []ComponentRef
	SplitSeq   int64
}

// ComponentPrice is one frozen component price line.
type ComponentPrice struct {
	ComponentID string
	SKU         string
	Price       int64
}

// PriceSnapshot is the frozen component price set of one bundle.
type PriceSnapshot struct {
	BundleID string
	Seq      int64
	Lines    []ComponentPrice
	Frozen   bool
}

// SplitPlan is the single split plan of one bundle.
type SplitPlan struct {
	PlanID      string
	BundleID    string
	SnapshotSeq int64
	Components  []ComponentRef
	CreatedAt   int64
}

// ChildSKU is one generated child sku.
type ChildSKU struct {
	Code        string
	BundleID    string
	ComponentID string
	Qty         int
	Price       int64
	Attributes  map[string]string
	State       string
	SupplyHold  bool
}

// SplitResult is the outcome of one committed split.
type SplitResult struct {
	BundleID string
	PlanID   string
	Children []ChildSKU
	Retired  bool
}

// LegacyOrder is one historical order that still references the bundle.
type LegacyOrder struct {
	OrderID    string
	BundleID   string
	Components []ComponentRef
	At         int64
}

// LegacyResolution is how one historical order resolves after a split.
type LegacyResolution struct {
	OrderID    string
	BundleID   string
	ResolvedAs string
	Lines      []ComponentPrice
	At         int64
}

// BundleSplitPlanner plans and commits bundle splits while keeping price and
// legacy order snapshots intact.
type BundleSplitPlanner struct {
	opts PlannerOptions
}

// NewBundleSplitPlanner builds an empty planner.
func NewBundleSplitPlanner(opts PlannerOptions) (*BundleSplitPlanner, error) {
	return nil, errNotImplemented
}

// RegisterBundle registers one bundle and its components.
func (p *BundleSplitPlanner) RegisterBundle(bundleID string, components []ComponentRef) (Bundle, error) {
	return Bundle{}, errNotImplemented
}

// RegisterLegacyOrder captures one historical order against the bundle.
func (p *BundleSplitPlanner) RegisterLegacyOrder(orderID, bundleID string, at int64) (LegacyOrder, error) {
	return LegacyOrder{}, errNotImplemented
}

// RepriceComponent changes the current price of one component.
func (p *BundleSplitPlanner) RepriceComponent(componentID string, price int64) (ComponentPrice, error) {
	return ComponentPrice{}, errNotImplemented
}

// ReviseComponentAttributes changes the current attributes of one component.
func (p *BundleSplitPlanner) ReviseComponentAttributes(componentID string, attrs map[string]string) (ComponentRef, error) {
	return ComponentRef{}, errNotImplemented
}

// SnapshotComponentPrice freezes the component prices of one bundle.
func (p *BundleSplitPlanner) SnapshotComponentPrice(bundleID string) (PriceSnapshot, error) {
	return PriceSnapshot{}, errNotImplemented
}

// PlanSplit creates the single split plan of one bundle.
func (p *BundleSplitPlanner) PlanSplit(bundleID string, at int64) (SplitPlan, error) {
	return SplitPlan{}, errNotImplemented
}

// DeriveChildSKU derives one child sku from the frozen plan.
func (p *BundleSplitPlanner) DeriveChildSKU(bundleID, componentID string) (ChildSKU, error) {
	return ChildSKU{}, errNotImplemented
}

// CommitSplit commits the plan, generates all children and retires the bundle.
func (p *BundleSplitPlanner) CommitSplit(bundleID string) (SplitResult, error) {
	return SplitResult{}, errNotImplemented
}

// RetireBundle turns one bundle read-only.
func (p *BundleSplitPlanner) RetireBundle(bundleID string) (Bundle, error) {
	return Bundle{}, errNotImplemented
}

// ResolveLegacyOrder resolves one historical order against the bundle snapshot.
func (p *BundleSplitPlanner) ResolveLegacyOrder(orderID string) (LegacyResolution, error) {
	return LegacyResolution{}, errNotImplemented
}

// ListChildren lists the child skus of one bundle.
func (p *BundleSplitPlanner) ListChildren(bundleID string) []ChildSKU {
	return nil
}

// BundleState returns one bundle.
func (p *BundleSplitPlanner) BundleState(bundleID string) (Bundle, error) {
	return Bundle{}, errNotImplemented
}

// SplitPlanOf returns the split plan of one bundle.
func (p *BundleSplitPlanner) SplitPlanOf(bundleID string) (SplitPlan, bool) {
	return SplitPlan{}, false
}

// ListBundles lists every bundle in registration order.
func (p *BundleSplitPlanner) ListBundles() []Bundle {
	return nil
}

// ChildSKUOf returns one child sku of one bundle.
func (p *BundleSplitPlanner) ChildSKUOf(bundleID, componentID string) (ChildSKU, bool) {
	return ChildSKU{}, false
}
