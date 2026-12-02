package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidTiers        = errors.New("invalid tier schedule")
	ErrInvalidTierBound    = errors.New("tier bounds must increase")
	ErrInvalidUnitPrice    = errors.New("unit price must not be negative")
	ErrInvalidAccount      = errors.New("invalid account id")
	ErrAccountExists       = errors.New("account already attached")
	ErrAccountNotFound     = errors.New("account not found")
	ErrAccountNotActive    = errors.New("account is not active")
	ErrInvalidUnits        = errors.New("units must be positive")
	ErrReverseExceeds      = errors.New("reverse exceeds recorded usage")
	ErrInvalidFingerprint  = errors.New("invalid settlement fingerprint")
	ErrInvalidPeriodID     = errors.New("invalid period id")
	ErrPeriodExists        = errors.New("period already sealed")
	ErrPeriodNotFound      = errors.New("period not found")
	ErrPeriodSealed        = errors.New("period is sealed")
	ErrFingerprintMismatch = errors.New("settlement fingerprint does not match the sealed period")
)

// Tier is one band of the shared usage curve. The last tier must carry an
// open upper bound of -1.
type Tier struct {
	Code      string
	UpTo      int64
	UnitPrice float64
}

// SubaccountUsage is one account attached to the shared tier pool.
type SubaccountUsage struct {
	AccountID string
	Units     int64
	Attached  bool
	JoinedSeq int64
}

// TierEvaluation reports the band the shared pool currently sits in.
type TierEvaluation struct {
	PoolTotal int64
	TierCode  string
	TierIndex int
	Remaining int64
}

// SegmentPrice is one priced slice of a usage batch inside a single tier.
type SegmentPrice struct {
	TierCode  string
	Units     int64
	UnitPrice float64
	Amount    float64
}

// Settlement is one priced view of the pool total under a fingerprint.
type Settlement struct {
	Fingerprint string
	PoolTotal   int64
	Amount      float64
	Segments    []SegmentPrice
}

// PeriodSettlement is the sealed settlement of one billing period.
type PeriodSettlement struct {
	PeriodID    string
	Fingerprint string
	PoolTotal   int64
	Amount      float64
	Segments    []SegmentPrice
	Sealed      bool
}

// Allocation is one account line of a sealed period settlement.
type Allocation struct {
	AccountID string
	Units     int64
	Amount    float64
}

type usageLot struct {
	start int64
	end   int64
}

type accountState struct {
	usage SubaccountUsage
	lots  []usageLot
}

type sealedPeriod struct {
	settlement  PeriodSettlement
	allocations []Allocation
}

// SharedTierPool prices several subaccounts on one shared tier curve.
type SharedTierPool struct {
	mu            sync.RWMutex
	tiers         []Tier
	accounts      map[string]*accountState
	accountOrder  []string
	joinedSeq     int64
	poolTotal     int64
	highWaterTier int
	sealed        bool
	settlements   map[string]Settlement
	periods       map[string]*sealedPeriod
}

// NewTierPool builds a shared tier pool from an ordered tier schedule.
func NewTierPool(tiers []Tier) (*SharedTierPool, error) {
	if len(tiers) == 0 {
		return nil, ErrInvalidTiers
	}

	normalized := append([]Tier(nil), tiers...)
	for i, tier := range normalized {
		if tier.UnitPrice < 0 {
			return nil, ErrInvalidUnitPrice
		}
		if i == len(normalized)-1 {
			if tier.UpTo != -1 {
				return nil, ErrInvalidTierBound
			}
			continue
		}
		if tier.UpTo <= 0 {
			return nil, ErrInvalidTierBound
		}
		if i > 0 && tier.UpTo <= normalized[i-1].UpTo {
			return nil, ErrInvalidTierBound
		}
	}

	return &SharedTierPool{
		tiers:       normalized,
		accounts:    make(map[string]*accountState),
		settlements: make(map[string]Settlement),
		periods:     make(map[string]*sealedPeriod),
	}, nil
}

// Tiers returns a copy of the tier schedule.
func (p *SharedTierPool) Tiers() []Tier {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]Tier(nil), p.tiers...)
}

// AttachAccount adds one subaccount to the shared pool.
func (p *SharedTierPool) AttachAccount(accountID string) (SubaccountUsage, error) {
	if strings.TrimSpace(accountID) == "" {
		return SubaccountUsage{}, ErrInvalidAccount
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.accounts[accountID]; exists {
		return SubaccountUsage{}, ErrAccountExists
	}

	p.joinedSeq++
	account := &accountState{
		usage: SubaccountUsage{
			AccountID: accountID,
			Attached:  true,
			JoinedSeq: p.joinedSeq,
		},
	}
	p.accounts[accountID] = account
	p.accountOrder = append(p.accountOrder, accountID)
	return account.usage, nil
}

// DetachAccount marks one subaccount as exited while keeping its history.
func (p *SharedTierPool) DetachAccount(accountID string) (SubaccountUsage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	account, exists := p.accounts[accountID]
	if !exists {
		return SubaccountUsage{}, ErrAccountNotFound
	}
	account.usage.Attached = false
	return account.usage, nil
}

// RecordUsage adds one usage batch for an attached account.
func (p *SharedTierPool) RecordUsage(accountID string, units int64) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.sealed {
		return 0, ErrPeriodSealed
	}
	account, active := p.activeAccountLocked(accountID)
	if !active {
		return 0, ErrAccountNotActive
	}
	if units <= 0 {
		return 0, ErrInvalidUnits
	}

	start := p.poolTotal
	p.poolTotal += units
	account.usage.Units += units
	account.lots = append(account.lots, usageLot{start: start, end: p.poolTotal})
	p.advanceHighWaterLocked()
	return p.poolTotal, nil
}

// ReverseUsage subtracts usage from an account and the shared pool.
func (p *SharedTierPool) ReverseUsage(accountID string, units int64) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.sealed {
		return 0, ErrPeriodSealed
	}
	account, active := p.activeAccountLocked(accountID)
	if !active {
		return 0, ErrAccountNotActive
	}
	if units <= 0 {
		return 0, ErrInvalidUnits
	}
	if units > account.usage.Units {
		return 0, ErrReverseExceeds
	}

	removed := removeLatestLots(&account.lots, units)
	compactLotsLocked(p.accounts, removed)
	account.usage.Units -= units
	p.poolTotal -= units
	return p.poolTotal, nil
}

// EvaluateTiers reports the current band of the shared usage total.
func (p *SharedTierPool) EvaluateTiers() (TierEvaluation, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	index := p.tierIndexLocked(p.poolTotal)
	if index < p.highWaterTier {
		index = p.highWaterTier
	}

	evaluation := TierEvaluation{
		PoolTotal: p.poolTotal,
		TierIndex: index,
		TierCode:  p.tiers[index].Code,
	}
	if upper := p.tiers[index].UpTo; upper != -1 {
		evaluation.Remaining = upper - p.poolTotal
		if evaluation.Remaining < 0 {
			evaluation.Remaining = 0
		}
	}
	return evaluation, nil
}

// PriceSegment splits a prospective usage batch across the tier boundaries.
func (p *SharedTierPool) PriceSegment(units int64) ([]SegmentPrice, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if units <= 0 {
		return nil, ErrInvalidUnits
	}
	segments, _ := p.priceRangeLocked(p.poolTotal, units)
	return segments, nil
}

// Settle prices the current pool total under one settlement fingerprint.
func (p *SharedTierPool) Settle(fingerprint string) (Settlement, error) {
	if strings.TrimSpace(fingerprint) == "" {
		return Settlement{}, ErrInvalidFingerprint
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if settlement, exists := p.settlements[fingerprint]; exists {
		return cloneSettlement(settlement), nil
	}

	segments, amount := p.priceRangeLocked(0, p.poolTotal)
	settlement := Settlement{
		Fingerprint: fingerprint,
		PoolTotal:   p.poolTotal,
		Amount:      amount,
		Segments:    segments,
	}
	p.settlements[fingerprint] = settlement
	return cloneSettlement(settlement), nil
}

// ClosePeriod seals one billing period under a settlement fingerprint.
func (p *SharedTierPool) ClosePeriod(periodID, fingerprint string) (PeriodSettlement, error) {
	if strings.TrimSpace(periodID) == "" {
		return PeriodSettlement{}, ErrInvalidPeriodID
	}
	if strings.TrimSpace(fingerprint) == "" {
		return PeriodSettlement{}, ErrInvalidFingerprint
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.periods[periodID]; exists {
		return PeriodSettlement{}, ErrPeriodExists
	}
	if p.sealed {
		return PeriodSettlement{}, ErrPeriodExists
	}

	segments, amount := p.priceRangeLocked(0, p.poolTotal)
	settlement := PeriodSettlement{
		PeriodID:    periodID,
		Fingerprint: fingerprint,
		PoolTotal:   p.poolTotal,
		Amount:      amount,
		Segments:    segments,
		Sealed:      true,
	}
	record := &sealedPeriod{
		settlement:  settlement,
		allocations: p.allocationsLocked(),
	}
	p.periods[periodID] = record
	if _, exists := p.settlements[fingerprint]; !exists {
		p.settlements[fingerprint] = Settlement{
			Fingerprint: fingerprint,
			PoolTotal:   p.poolTotal,
			Amount:      amount,
			Segments:    cloneSegments(segments),
		}
	}
	p.sealed = true
	return clonePeriodSettlement(settlement), nil
}

// ReplaySettlement returns the sealed settlement of a period for one fingerprint.
func (p *SharedTierPool) ReplaySettlement(periodID, fingerprint string) (PeriodSettlement, error) {
	if strings.TrimSpace(fingerprint) == "" {
		return PeriodSettlement{}, ErrInvalidFingerprint
	}

	p.mu.RLock()
	defer p.mu.RUnlock()

	record, exists := p.periods[periodID]
	if !exists {
		return PeriodSettlement{}, ErrPeriodNotFound
	}
	if record.settlement.Fingerprint != fingerprint {
		return PeriodSettlement{}, ErrFingerprintMismatch
	}
	return clonePeriodSettlement(record.settlement), nil
}

// Allocation lists the per-account share of one sealed period.
func (p *SharedTierPool) Allocation(periodID string) []Allocation {
	p.mu.RLock()
	defer p.mu.RUnlock()

	record, exists := p.periods[periodID]
	if !exists {
		return nil
	}
	return cloneAllocations(record.allocations)
}

// PoolTotal returns the shared cumulative usage.
func (p *SharedTierPool) PoolTotal() int64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.poolTotal
}

func (p *SharedTierPool) activeAccountLocked(accountID string) (*accountState, bool) {
	account, exists := p.accounts[accountID]
	if !exists || !account.usage.Attached {
		return nil, false
	}
	return account, true
}

func (p *SharedTierPool) tierIndexLocked(total int64) int {
	for i, tier := range p.tiers {
		if tier.UpTo == -1 || total <= tier.UpTo {
			return i
		}
	}
	return len(p.tiers) - 1
}

func (p *SharedTierPool) advanceHighWaterLocked() {
	index := p.tierIndexLocked(p.poolTotal)
	if index > p.highWaterTier {
		p.highWaterTier = index
	}
}

func (p *SharedTierPool) priceRangeLocked(start, units int64) ([]SegmentPrice, float64) {
	if units <= 0 {
		return nil, 0
	}

	cursor := start
	remaining := units
	amount := 0.0
	segments := make([]SegmentPrice, 0, len(p.tiers))

	for _, tier := range p.tiers {
		if remaining == 0 {
			break
		}
		if tier.UpTo != -1 && cursor >= tier.UpTo {
			continue
		}

		take := remaining
		if tier.UpTo != -1 {
			available := tier.UpTo - cursor
			if available < take {
				take = available
			}
		}
		if take <= 0 {
			continue
		}

		segmentAmount := float64(take) * tier.UnitPrice
		segments = append(segments, SegmentPrice{
			TierCode:  tier.Code,
			Units:     take,
			UnitPrice: tier.UnitPrice,
			Amount:    segmentAmount,
		})
		cursor += take
		remaining -= take
		amount += segmentAmount
	}
	return segments, amount
}

func (p *SharedTierPool) allocationsLocked() []Allocation {
	allocations := make([]Allocation, 0, len(p.accounts))
	for _, accountID := range p.accountOrder {
		account := p.accounts[accountID]
		if !account.usage.Attached {
			continue
		}
		amount := 0.0
		for _, lot := range account.lots {
			_, lotAmount := p.priceRangeLocked(lot.start, lot.end-lot.start)
			amount += lotAmount
		}
		allocations = append(allocations, Allocation{
			AccountID: accountID,
			Units:     account.usage.Units,
			Amount:    amount,
		})
	}
	return allocations
}

func removeLatestLots(lots *[]usageLot, units int64) []usageLot {
	remaining := units
	removed := make([]usageLot, 0)
	for remaining > 0 {
		last := len(*lots) - 1
		lot := &(*lots)[last]
		size := lot.end - lot.start
		if size <= remaining {
			removed = append(removed, *lot)
			removedUnits := size
			*lots = (*lots)[:last]
			remaining -= removedUnits
			continue
		}
		cut := lot.end - remaining
		removed = append(removed, usageLot{start: cut, end: lot.end})
		lot.end = cut
		remaining = 0
	}
	return removed
}

func compactLotsLocked(accounts map[string]*accountState, removed []usageLot) {
	if len(removed) == 0 {
		return
	}
	sort.Slice(removed, func(i, j int) bool {
		return removed[i].start < removed[j].start
	})

	shift := func(position int64) int64 {
		var delta int64
		for _, gap := range removed {
			if position >= gap.end {
				delta += gap.end - gap.start
				continue
			}
			break
		}
		return position - delta
	}

	for _, account := range accounts {
		for i := range account.lots {
			lot := &account.lots[i]
			lot.start = shift(lot.start)
			lot.end = shift(lot.end)
		}
	}
}

func cloneSettlement(settlement Settlement) Settlement {
	settlement.Segments = cloneSegments(settlement.Segments)
	return settlement
}

func clonePeriodSettlement(settlement PeriodSettlement) PeriodSettlement {
	settlement.Segments = cloneSegments(settlement.Segments)
	return settlement
}

func cloneSegments(segments []SegmentPrice) []SegmentPrice {
	return append([]SegmentPrice(nil), segments...)
}

func cloneAllocations(allocations []Allocation) []Allocation {
	return append([]Allocation(nil), allocations...)
}
