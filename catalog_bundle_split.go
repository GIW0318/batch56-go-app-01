package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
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

// Legacy resolution targets.
const (
	LegacyResolvedAsBundle = "bundle"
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

// bundleRecord is the mutable internal state of one registered bundle.
type bundleRecord struct {
	bundle      Bundle
	snapshot    *PriceSnapshot
	plan        *SplitPlan
	children    map[string]*ChildSKU
	childOrder  []string
	committed   bool
	result      *SplitResult
	snapshotSeq int64
}

// BundleSplitPlanner plans and commits bundle splits while keeping price and
// legacy order snapshots intact.
type BundleSplitPlanner struct {
	mu          sync.Mutex
	opts        PlannerOptions
	bundles     map[string]*bundleRecord
	bundleOrder []string
	orders      map[string]*LegacyOrder
	orderOrder  []string
	planSeq     int64
	childSeq    int64
}

// NewBundleSplitPlanner builds an empty planner.
func NewBundleSplitPlanner(opts PlannerOptions) (*BundleSplitPlanner, error) {
	if opts.MaxComponents <= 0 {
		return nil, ErrInvalidOptions
	}
	return &BundleSplitPlanner{
		opts:    opts,
		bundles: make(map[string]*bundleRecord),
		orders:  make(map[string]*LegacyOrder),
	}, nil
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneComponents(in []ComponentRef) []ComponentRef {
	if in == nil {
		return nil
	}
	out := make([]ComponentRef, len(in))
	for i, component := range in {
		out[i] = ComponentRef{
			ComponentID:  component.ComponentID,
			SKU:          component.SKU,
			Qty:          component.Qty,
			Price:        component.Price,
			Attributes:   cloneStringMap(component.Attributes),
			Discontinued: component.Discontinued,
		}
	}
	return out
}

func cloneComponent(component ComponentRef) ComponentRef {
	return cloneComponents([]ComponentRef{component})[0]
}

func clonePriceLines(in []ComponentPrice) []ComponentPrice {
	if in == nil {
		return nil
	}
	out := make([]ComponentPrice, len(in))
	copy(out, in)
	return out
}

func cloneBundle(bundle Bundle) Bundle {
	return Bundle{
		BundleID:   bundle.BundleID,
		State:      bundle.State,
		Components: cloneComponents(bundle.Components),
		SplitSeq:   bundle.SplitSeq,
	}
}

func cloneSnapshot(snapshot *PriceSnapshot) PriceSnapshot {
	return PriceSnapshot{
		BundleID: snapshot.BundleID,
		Seq:      snapshot.Seq,
		Lines:    clonePriceLines(snapshot.Lines),
		Frozen:   snapshot.Frozen,
	}
}

func clonePlan(plan *SplitPlan) SplitPlan {
	return SplitPlan{
		PlanID:      plan.PlanID,
		BundleID:    plan.BundleID,
		SnapshotSeq: plan.SnapshotSeq,
		Components:  cloneComponents(plan.Components),
		CreatedAt:   plan.CreatedAt,
	}
}

func cloneChild(child *ChildSKU) ChildSKU {
	return ChildSKU{
		Code:        child.Code,
		BundleID:    child.BundleID,
		ComponentID: child.ComponentID,
		Qty:         child.Qty,
		Price:       child.Price,
		Attributes:  cloneStringMap(child.Attributes),
		State:       child.State,
		SupplyHold:  child.SupplyHold,
	}
}

func cloneResult(result *SplitResult) SplitResult {
	children := make([]ChildSKU, len(result.Children))
	for i := range result.Children {
		children[i] = cloneChild(&result.Children[i])
	}
	return SplitResult{
		BundleID: result.BundleID,
		PlanID:   result.PlanID,
		Children: children,
		Retired:  result.Retired,
	}
}

func cloneOrder(order *LegacyOrder) LegacyOrder {
	return LegacyOrder{
		OrderID:    order.OrderID,
		BundleID:   order.BundleID,
		Components: cloneComponents(order.Components),
		At:         order.At,
	}
}

func findComponent(components []ComponentRef, componentID string) (ComponentRef, bool) {
	for _, component := range components {
		if component.ComponentID == componentID {
			return component, true
		}
	}
	return ComponentRef{}, false
}

func findPriceLine(lines []ComponentPrice, componentID string) (ComponentPrice, bool) {
	for _, line := range lines {
		if line.ComponentID == componentID {
			return line, true
		}
	}
	return ComponentPrice{}, false
}

// RegisterBundle registers one bundle and its components.
func (p *BundleSplitPlanner) RegisterBundle(bundleID string, components []ComponentRef) (Bundle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if bundleID == "" {
		return Bundle{}, ErrInvalidBundle
	}
	if len(components) == 0 {
		return Bundle{}, ErrInvalidComponent
	}

	seenComponentIDs := make(map[string]struct{}, len(components))
	seenSKUs := make(map[string]struct{}, len(components))
	for _, component := range components {
		if component.ComponentID == "" || component.SKU == "" {
			return Bundle{}, ErrInvalidComponent
		}
		if component.Qty <= 0 {
			return Bundle{}, ErrInvalidComponent
		}
		if component.Price < 0 {
			return Bundle{}, ErrInvalidComponent
		}
		if _, duplicated := seenComponentIDs[component.ComponentID]; duplicated {
			return Bundle{}, ErrInvalidComponent
		}
		if _, duplicated := seenSKUs[component.SKU]; duplicated {
			return Bundle{}, ErrInvalidComponent
		}
		seenComponentIDs[component.ComponentID] = struct{}{}
		seenSKUs[component.SKU] = struct{}{}
	}

	if len(components) > p.opts.MaxComponents {
		return Bundle{}, ErrTooManyComponents
	}
	if _, exists := p.bundles[bundleID]; exists {
		return Bundle{}, ErrBundleExists
	}

	record := &bundleRecord{
		bundle: Bundle{
			BundleID:   bundleID,
			State:      BundleActive,
			Components: cloneComponents(components),
			SplitSeq:   0,
		},
		children: make(map[string]*ChildSKU),
	}
	p.bundles[bundleID] = record
	p.bundleOrder = append(p.bundleOrder, bundleID)

	return cloneBundle(record.bundle), nil
}

// RegisterLegacyOrder captures one historical order against the bundle. The
// bundle components and their prices are copied at registration time so later
// reprices and splits never redirect the order.
func (p *BundleSplitPlanner) RegisterLegacyOrder(orderID, bundleID string, at int64) (LegacyOrder, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return LegacyOrder{}, ErrBundleNotFound
	}
	if _, duplicated := p.orders[orderID]; duplicated {
		return LegacyOrder{}, ErrOrderExists
	}

	order := &LegacyOrder{
		OrderID:    orderID,
		BundleID:   bundleID,
		Components: cloneComponents(record.bundle.Components),
		At:         at,
	}
	p.orders[orderID] = order
	p.orderOrder = append(p.orderOrder, orderID)

	return cloneOrder(order), nil
}

// RepriceComponent changes the current price of one component across every
// bundle that references it. Frozen snapshots and derived children are
// unaffected because they own their price copies.
func (p *BundleSplitPlanner) RepriceComponent(componentID string, price int64) (ComponentPrice, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if price < 0 {
		return ComponentPrice{}, ErrInvalidPrice
	}

	updated, found := p.mutateComponentLocked(componentID, func(component *ComponentRef) {
		component.Price = price
	})
	if !found {
		return ComponentPrice{}, ErrComponentNotFound
	}
	return ComponentPrice{ComponentID: updated.ComponentID, SKU: updated.SKU, Price: updated.Price}, nil
}

// ReviseComponentAttributes replaces the current attributes of one component.
// Split plans and child skus keep the attribute copies they captured at split
// time.
func (p *BundleSplitPlanner) ReviseComponentAttributes(componentID string, attrs map[string]string) (ComponentRef, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	updated, found := p.mutateComponentLocked(componentID, func(component *ComponentRef) {
		component.Attributes = cloneStringMap(attrs)
	})
	if !found {
		return ComponentRef{}, ErrComponentNotFound
	}
	return updated, nil
}

func (p *BundleSplitPlanner) mutateComponentLocked(componentID string, mutate func(*ComponentRef)) (ComponentRef, bool) {
	var first *ComponentRef
	for _, bundleID := range p.bundleOrder {
		record := p.bundles[bundleID]
		for index := range record.bundle.Components {
			component := &record.bundle.Components[index]
			if component.ComponentID != componentID {
				continue
			}
			mutate(component)
			if first == nil {
				first = component
			}
		}
	}
	if first == nil {
		return ComponentRef{}, false
	}
	return cloneComponent(*first), true
}

// SnapshotComponentPrice freezes the current component prices of one bundle on
// its first call and returns the same frozen snapshot afterwards.
func (p *BundleSplitPlanner) SnapshotComponentPrice(bundleID string) (PriceSnapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return PriceSnapshot{}, ErrBundleNotFound
	}
	if record.snapshot != nil {
		return cloneSnapshot(record.snapshot), nil
	}

	record.snapshotSeq++
	lines := make([]ComponentPrice, 0, len(record.bundle.Components))
	for _, component := range record.bundle.Components {
		lines = append(lines, ComponentPrice{
			ComponentID: component.ComponentID,
			SKU:         component.SKU,
			Price:       component.Price,
		})
	}
	snapshot := &PriceSnapshot{
		BundleID: bundleID,
		Seq:      record.snapshotSeq,
		Lines:    lines,
		Frozen:   true,
	}
	record.snapshot = snapshot

	return cloneSnapshot(snapshot), nil
}

// PlanSplit creates the single split plan of one bundle. Repeated calls return
// the original plan without regenerating it.
func (p *BundleSplitPlanner) PlanSplit(bundleID string, at int64) (SplitPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return SplitPlan{}, ErrBundleNotFound
	}
	if record.bundle.State == BundleRetired {
		return SplitPlan{}, ErrBundleRetired
	}
	if record.plan != nil {
		return clonePlan(record.plan), nil
	}
	if record.snapshot == nil {
		return SplitPlan{}, ErrPriceNotSnapshotted
	}

	p.planSeq++
	plan := &SplitPlan{
		PlanID:      fmt.Sprintf("PLAN-%06d", p.planSeq),
		BundleID:    bundleID,
		SnapshotSeq: record.snapshot.Seq,
		Components:  cloneComponents(record.bundle.Components),
		CreatedAt:   at,
	}
	record.plan = plan
	record.bundle.State = BundlePlanning

	return clonePlan(plan), nil
}

// DeriveChildSKU derives one child sku from the frozen plan and snapshot. A
// fresh code is allocated once per component and reused on repeated calls.
func (p *BundleSplitPlanner) DeriveChildSKU(bundleID, componentID string) (ChildSKU, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return ChildSKU{}, ErrBundleNotFound
	}
	if child, duplicated := record.children[componentID]; duplicated {
		return cloneChild(child), nil
	}
	if record.bundle.State == BundleRetired {
		return ChildSKU{}, ErrBundleRetired
	}
	if record.plan == nil {
		return ChildSKU{}, ErrPlanNotFound
	}

	child, err := p.deriveChildLocked(record, componentID)
	if err != nil {
		return ChildSKU{}, err
	}
	return cloneChild(child), nil
}

func (p *BundleSplitPlanner) deriveChildLocked(record *bundleRecord, componentID string) (*ChildSKU, error) {
	if child, duplicated := record.children[componentID]; duplicated {
		return child, nil
	}
	planComponent, found := findComponent(record.plan.Components, componentID)
	if !found {
		return nil, ErrComponentNotFound
	}
	if record.snapshot == nil {
		return nil, ErrPriceNotSnapshotted
	}
	snapshotLine, found := findPriceLine(record.snapshot.Lines, componentID)
	if !found {
		return nil, ErrPriceNotSnapshotted
	}

	child := &ChildSKU{
		Code:        p.newChildCodeLocked(),
		BundleID:    record.bundle.BundleID,
		ComponentID: componentID,
		Qty:         planComponent.Qty,
		Price:       snapshotLine.Price,
		Attributes:  cloneStringMap(planComponent.Attributes),
		State:       ChildPendingListing,
		SupplyHold:  planComponent.Discontinued,
	}
	record.children[componentID] = child
	record.childOrder = append(record.childOrder, componentID)
	return child, nil
}

func (p *BundleSplitPlanner) newChildCodeLocked() string {
	for {
		p.childSeq++
		code := fmt.Sprintf("CHILD-SKU-%06d", p.childSeq)
		if !p.codeInUseLocked(code) {
			return code
		}
	}
}

func (p *BundleSplitPlanner) codeInUseLocked(code string) bool {
	for _, bundleID := range p.bundleOrder {
		record := p.bundles[bundleID]
		for _, component := range record.bundle.Components {
			if component.SKU == code {
				return true
			}
		}
		for _, child := range record.children {
			if child.Code == code {
				return true
			}
		}
	}
	return false
}

// CommitSplit generates the complete child set once, retires the bundle and
// returns the same result on every repeated or concurrent call.
func (p *BundleSplitPlanner) CommitSplit(bundleID string) (SplitResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return SplitResult{}, ErrBundleNotFound
	}
	if record.committed && record.result != nil {
		return cloneResult(record.result), nil
	}
	if record.bundle.State == BundleRetired {
		return SplitResult{}, ErrBundleRetired
	}
	if record.plan == nil {
		return SplitResult{}, ErrPlanNotFound
	}

	for _, component := range record.plan.Components {
		if _, err := p.deriveChildLocked(record, component.ComponentID); err != nil {
			return SplitResult{}, err
		}
	}

	children := make([]ChildSKU, 0, len(record.plan.Components))
	for _, component := range record.plan.Components {
		children = append(children, cloneChild(record.children[component.ComponentID]))
	}
	result := &SplitResult{
		BundleID: bundleID,
		PlanID:   record.plan.PlanID,
		Children: children,
		Retired:  true,
	}
	record.result = result
	record.committed = true
	record.bundle.State = BundleRetired
	record.bundle.SplitSeq++

	return cloneResult(result), nil
}

// RetireBundle turns one bundle read-only. Retiring an already retired bundle
// keeps its state and returns the same retired bundle.
func (p *BundleSplitPlanner) RetireBundle(bundleID string) (Bundle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return Bundle{}, ErrBundleNotFound
	}
	record.bundle.State = BundleRetired
	return cloneBundle(record.bundle), nil
}

// ResolveLegacyOrder resolves one historical order against the bundle
// snapshot captured at registration. Rows always carry component codes and
// snapshot prices; they are never redirected to derived child skus.
func (p *BundleSplitPlanner) ResolveLegacyOrder(orderID string) (LegacyResolution, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	order, exists := p.orders[orderID]
	if !exists {
		return LegacyResolution{}, ErrOrderNotFound
	}

	lines := make([]ComponentPrice, 0, len(order.Components))
	for _, component := range order.Components {
		lines = append(lines, ComponentPrice{
			ComponentID: component.ComponentID,
			SKU:         component.SKU,
			Price:       component.Price,
		})
	}

	return LegacyResolution{
		OrderID:    order.OrderID,
		BundleID:   order.BundleID,
		ResolvedAs: LegacyResolvedAsBundle,
		Lines:      lines,
		At:         order.At,
	}, nil
}

// ListChildren lists the child skus of one bundle in derivation order.
func (p *BundleSplitPlanner) ListChildren(bundleID string) []ChildSKU {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return nil
	}
	children := make([]ChildSKU, 0, len(record.childOrder))
	for _, componentID := range record.childOrder {
		if child, ok := record.children[componentID]; ok {
			children = append(children, cloneChild(child))
		}
	}
	return children
}

// BundleState returns one bundle as an independent copy.
func (p *BundleSplitPlanner) BundleState(bundleID string) (Bundle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return Bundle{}, ErrBundleNotFound
	}
	return cloneBundle(record.bundle), nil
}

// SplitPlanOf returns the split plan of one bundle.
func (p *BundleSplitPlanner) SplitPlanOf(bundleID string) (SplitPlan, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists || record.plan == nil {
		return SplitPlan{}, false
	}
	return clonePlan(record.plan), true
}

// ListBundles lists every bundle in registration order.
func (p *BundleSplitPlanner) ListBundles() []Bundle {
	p.mu.Lock()
	defer p.mu.Unlock()

	bundles := make([]Bundle, 0, len(p.bundleOrder))
	for _, bundleID := range p.bundleOrder {
		bundles = append(bundles, cloneBundle(p.bundles[bundleID].bundle))
	}
	return bundles
}

// ChildSKUOf returns one child sku of one bundle as an independent copy.
func (p *BundleSplitPlanner) ChildSKUOf(bundleID, componentID string) (ChildSKU, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.bundles[bundleID]
	if !exists {
		return ChildSKU{}, false
	}
	child, exists := record.children[componentID]
	if !exists {
		return ChildSKU{}, false
	}
	return cloneChild(child), true
}
