package task

import (
	"errors"
	"strings"
)

var (
	ErrInvalidSKU        = errors.New("invalid sku id")
	ErrInvalidCode       = errors.New("invalid sku code")
	ErrSKUExists         = errors.New("sku already exists")
	ErrSKUNotFound       = errors.New("sku not found")
	ErrCodeInUse         = errors.New("sku code already in use")
	ErrCodeTombstoned    = errors.New("sku code is a tombstone")
	ErrIllegalTransition = errors.New("sku state transition is not allowed")
	ErrArchiveBlocked    = errors.New("sku archive is blocked")
	ErrInvalidInput      = errors.New("invalid archive input")
)

// SKU lifecycle states.
const (
	SKUDraft         = "draft"
	SKUPendingReview = "pending_review"
	SKUOnSale        = "on_sale"
	SKUSuspended     = "suspended"
	SKUArchived      = "archived"
)

// Archive blocker kinds.
const (
	BlockerOpenOrders     = "open_orders"
	BlockerActiveChannels = "active_channels"
	BlockerSellableStock  = "sellable_stock"
)

// SKU is one catalog item and its lifecycle state.
type SKU struct {
	SKUID           string
	Code            string
	State           string
	OpenOrders      int
	ActiveChannels  int
	PendingChannels int
	SellableStock   int64
}

// Blocker is one reason that prevents archiving a SKU.
type Blocker struct {
	Kind  string
	Count int
}

// ArchiveCheck is the complete result of an archive precondition check.
type ArchiveCheck struct {
	SKUID    string
	Blocked  bool
	Blockers []Blocker
}

// ArchiveRecord is one completed archive action.
type ArchiveRecord struct {
	SKUID      string
	Code       string
	Operator   string
	ArchivedAt int64
	Tombstone  bool
}

// CodeResolution explains how a SKU code resolves after archiving.
type CodeResolution struct {
	Code      string
	Found     bool
	Tombstone bool
	SKUID     string
}

// TransitionCheck explains whether one lifecycle move is allowed.
type TransitionCheck struct {
	From    string
	To      string
	Allowed bool
	Reason  string
}

// SKULifecycleArchive owns SKU states, archive prechecks and code tombstones.
type SKULifecycleArchive struct {
	skus       map[string]*SKU
	codeToSKU  map[string]string
	tombstones map[string]string
	archived   []ArchiveRecord
}

// NewSKULifecycleArchive builds an empty SKU lifecycle registry.
func NewSKULifecycleArchive() *SKULifecycleArchive {
	return &SKULifecycleArchive{
		skus:       make(map[string]*SKU),
		codeToSKU:  make(map[string]string),
		tombstones: make(map[string]string),
	}
}

// RegisterSKU creates one SKU in draft state with a unique code.
func (a *SKULifecycleArchive) RegisterSKU(skuID, code string) (SKU, error) {
	if strings.TrimSpace(skuID) == "" {
		return SKU{}, ErrInvalidSKU
	}
	if strings.TrimSpace(code) == "" {
		return SKU{}, ErrInvalidCode
	}
	if _, ok := a.skus[skuID]; ok {
		return SKU{}, ErrSKUExists
	}
	if _, ok := a.tombstones[code]; ok {
		return SKU{}, ErrCodeTombstoned
	}
	if _, ok := a.codeToSKU[code]; ok {
		return SKU{}, ErrCodeInUse
	}
	sku := &SKU{SKUID: skuID, Code: code, State: SKUDraft}
	a.skus[skuID] = sku
	a.codeToSKU[code] = skuID
	return *sku, nil
}

// GetSKU returns one SKU record.
func (a *SKULifecycleArchive) GetSKU(skuID string) (SKU, error) {
	sku, ok := a.skus[skuID]
	if !ok {
		return SKU{}, ErrSKUNotFound
	}
	return *sku, nil
}

// Transition moves one SKU along the lifecycle ladder.
func (a *SKULifecycleArchive) Transition(skuID, to, operator string) (SKU, error) {
	sku, ok := a.skus[skuID]
	if !ok {
		return SKU{}, ErrSKUNotFound
	}
	if !transitionAllowed(sku.State, to) {
		return SKU{}, ErrIllegalTransition
	}
	sku.State = to
	return *sku, nil
}

func transitionAllowed(from, to string) bool {
	switch from {
	case SKUDraft:
		return to == SKUPendingReview
	case SKUPendingReview:
		return to == SKUOnSale
	default:
		return false
	}
}

// BlockTransition reports whether a move is allowed and why not.
func (a *SKULifecycleArchive) BlockTransition(skuID, to string) (TransitionCheck, error) {
	sku, ok := a.skus[skuID]
	if !ok {
		return TransitionCheck{}, ErrSKUNotFound
	}
	check := TransitionCheck{From: sku.State, To: to}
	if transitionAllowed(sku.State, to) {
		check.Allowed = true
		return check, nil
	}
	check.Reason = "transition from " + sku.State + " to " + to + " is not allowed"
	return check, ErrIllegalTransition
}

// Suspend moves an on-sale SKU to suspended.
func (a *SKULifecycleArchive) Suspend(skuID, reason string) (SKU, error) {
	sku, ok := a.skus[skuID]
	if !ok {
		return SKU{}, ErrSKUNotFound
	}
	if sku.State != SKUOnSale {
		return SKU{}, ErrIllegalTransition
	}
	sku.State = SKUSuspended
	return *sku, nil
}

// Resume moves a suspended SKU back to on sale with the same code.
func (a *SKULifecycleArchive) Resume(skuID string) (SKU, error) {
	sku, ok := a.skus[skuID]
	if !ok {
		return SKU{}, ErrSKUNotFound
	}
	if sku.State != SKUSuspended {
		return SKU{}, ErrIllegalTransition
	}
	sku.State = SKUOnSale
	return *sku, nil
}

// SetArchiveInputs updates the archive preconditions of one SKU.
func (a *SKULifecycleArchive) SetArchiveInputs(skuID string, openOrders, activeChannels, pendingChannels int, sellableStock int64) (SKU, error) {
	if openOrders < 0 || activeChannels < 0 || pendingChannels < 0 || sellableStock < 0 {
		return SKU{}, ErrInvalidInput
	}
	sku, ok := a.skus[skuID]
	if !ok {
		return SKU{}, ErrSKUNotFound
	}
	sku.OpenOrders = openOrders
	sku.ActiveChannels = activeChannels
	sku.PendingChannels = pendingChannels
	sku.SellableStock = sellableStock
	return *sku, nil
}

// PrecheckArchive lists every blocker that prevents archiving.
func (a *SKULifecycleArchive) PrecheckArchive(skuID string) (ArchiveCheck, error) {
	sku, ok := a.skus[skuID]
	if !ok {
		return ArchiveCheck{}, ErrSKUNotFound
	}
	check := ArchiveCheck{SKUID: skuID}
	if sku.OpenOrders > 0 {
		check.Blockers = append(check.Blockers, Blocker{Kind: BlockerOpenOrders, Count: sku.OpenOrders})
	}
	if sku.ActiveChannels > 0 {
		check.Blockers = append(check.Blockers, Blocker{Kind: BlockerActiveChannels, Count: sku.ActiveChannels})
	}
	if sku.SellableStock > 0 {
		check.Blockers = append(check.Blockers, Blocker{Kind: BlockerSellableStock, Count: int(sku.SellableStock)})
	}
	check.Blocked = len(check.Blockers) > 0
	return check, nil
}

// Archive seals one suspended SKU when every precondition is clear.
func (a *SKULifecycleArchive) Archive(skuID, operator string, at int64) (ArchiveRecord, error) {
	sku, ok := a.skus[skuID]
	if !ok {
		return ArchiveRecord{}, ErrSKUNotFound
	}
	if sku.State != SKUSuspended {
		return ArchiveRecord{}, ErrIllegalTransition
	}
	check, err := a.PrecheckArchive(skuID)
	if err != nil {
		return ArchiveRecord{}, err
	}
	if check.Blocked {
		return ArchiveRecord{}, ErrArchiveBlocked
	}
	sku.State = SKUArchived
	delete(a.codeToSKU, sku.Code)
	a.tombstones[sku.Code] = skuID
	record := ArchiveRecord{
		SKUID:      skuID,
		Code:       sku.Code,
		Operator:   operator,
		ArchivedAt: at,
		Tombstone:  true,
	}
	a.archived = append(a.archived, record)
	return record, nil
}

// ResolveCode resolves one SKU code, including archived tombstones.
func (a *SKULifecycleArchive) ResolveCode(code string) (CodeResolution, error) {
	if skuID, ok := a.tombstones[code]; ok {
		return CodeResolution{Code: code, Found: true, Tombstone: true, SKUID: skuID}, nil
	}
	if skuID, ok := a.codeToSKU[code]; ok {
		return CodeResolution{Code: code, Found: true, Tombstone: false, SKUID: skuID}, nil
	}
	return CodeResolution{Code: code, Found: false}, nil
}

// ListArchived returns archive records in archive order.
func (a *SKULifecycleArchive) ListArchived() []ArchiveRecord {
	out := make([]ArchiveRecord, len(a.archived))
	copy(out, a.archived)
	return out
}
