package task

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrInvalidPeriod        = errors.New("allowance book: invalid billing period")
	ErrPoolExists           = errors.New("allowance book: monthly pool already opened")
	ErrPoolNotFound         = errors.New("allowance book: monthly pool not found")
	ErrPoolClosed           = errors.New("allowance book: monthly pool is closed")
	ErrNegativeAllowance    = errors.New("allowance book: allowance must not be negative")
	ErrInvalidUnits         = errors.New("allowance book: units must be positive")
	ErrPeriodMismatch       = errors.New("allowance book: usage time is outside the billing period")
	ErrPriceVersionExists   = errors.New("allowance book: price version already registered")
	ErrNoPriceVersion       = errors.New("allowance book: no price version covers the usage time")
	ErrInvalidDowngrade     = errors.New("allowance book: invalid downgrade target")
	ErrInvalidPriceVersion  = errors.New("allowance book: invalid price version")
	ErrInvalidUpgradeAmount = errors.New("allowance book: upgrade amount must be positive")
)

// MonthlyPool is the allowance of one account in one billing period.
type MonthlyPool struct {
	AccountID string
	Period    string
	Gift      int64
	Paid      int64
	GiftUsed  int64
	PaidUsed  int64
	Closed    bool
}

// ConsumptionResult describes how one usage record was settled.
type ConsumptionResult struct {
	Period        string
	PoolUsed      int64
	OverageUnits  int64
	OverageAmount int64
	PriceVersion  string
}

// PriceVersion is one published overage price and the moment it starts to apply.
type PriceVersion struct {
	ID          string
	EffectiveAt time.Time
	UnitPrice   int64
}

// AllowanceOverageSplit keeps monthly pools, overage charges and price versions.
type AllowanceOverageSplit struct {
	mu         sync.Mutex
	pools      map[string]*MonthlyPool
	prices     []PriceVersion
	overage    map[string]int64
	downgrades map[string]int64
}

func poolKey(accountID, period string) string {
	return accountID + "\x00" + period
}

func isValidPeriod(period string) bool {
	if len(period) != 7 || period[4] != '-' {
		return false
	}
	for i := 0; i < len(period); i++ {
		if i == 4 {
			continue
		}
		if period[i] < '0' || period[i] > '9' {
			return false
		}
	}
	parsed, err := time.Parse("2006-01", period)
	if err != nil {
		return false
	}
	return parsed.Format("2006-01") == period
}

func periodStartEnd(period string) (time.Time, time.Time) {
	start := time.Date(int(period[0]-'0')*1000+int(period[1]-'0')*100+int(period[2]-'0')*10+int(period[3]-'0'),
		time.Month(int(period[5]-'0')*10+int(period[6]-'0')), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0)
}

func belongsToPeriod(at time.Time, period string) bool {
	start, end := periodStartEnd(period)
	instant := at.UTC()
	return !instant.Before(start) && instant.Before(end)
}

// priceAt returns the price version in effect at at: the latest version whose
// EffectiveAt is not later than at. Caller must hold a.mu.
func (a *AllowanceOverageSplit) priceAt(at time.Time) (PriceVersion, bool) {
	instant := at.UTC()
	var found PriceVersion
	ok := false
	for _, version := range a.prices {
		if !version.EffectiveAt.UTC().After(instant) {
			if !ok || version.EffectiveAt.UTC().After(found.EffectiveAt.UTC()) {
				found = version
				ok = true
			}
		}
	}
	return found, ok
}

// NewAllowanceBook creates an empty allowance book.
func NewAllowanceBook() *AllowanceOverageSplit {
	return &AllowanceOverageSplit{
		pools:      make(map[string]*MonthlyPool),
		overage:    make(map[string]int64),
		downgrades: make(map[string]int64),
	}
}

// OpenMonthlyPool opens the allowance pool of one account and one billing period.
func (a *AllowanceOverageSplit) OpenMonthlyPool(accountID, period string, gift, paid int64) error {
	if !isValidPeriod(period) {
		return ErrInvalidPeriod
	}
	if gift < 0 || paid < 0 {
		return ErrNegativeAllowance
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key := poolKey(accountID, period)
	if _, exists := a.pools[key]; exists {
		return ErrPoolExists
	}
	effectivePaid := paid
	if downgradePaid, scheduled := a.downgrades[key]; scheduled {
		effectivePaid = downgradePaid
		delete(a.downgrades, key)
	}
	a.pools[key] = &MonthlyPool{
		AccountID: accountID,
		Period:    period,
		Gift:      gift,
		Paid:      effectivePaid,
	}
	return nil
}

// ConsumeAllowance settles one usage record against the monthly pool and overage.
func (a *AllowanceOverageSplit) ConsumeAllowance(accountID, period string, units int64, at time.Time) (ConsumptionResult, error) {
	if !isValidPeriod(period) {
		return ConsumptionResult{}, ErrInvalidPeriod
	}
	if units <= 0 {
		return ConsumptionResult{}, ErrInvalidUnits
	}
	if !belongsToPeriod(at, period) {
		return ConsumptionResult{}, ErrPeriodMismatch
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	pool, ok := a.pools[poolKey(accountID, period)]
	if !ok {
		return ConsumptionResult{}, ErrPoolNotFound
	}
	if pool.Closed {
		return ConsumptionResult{}, ErrPoolClosed
	}

	giftRemaining := pool.Gift - pool.GiftUsed
	paidRemaining := pool.Paid - pool.PaidUsed
	giftTake := units
	if giftTake > giftRemaining {
		giftTake = giftRemaining
	}
	afterGift := units - giftTake
	paidTake := afterGift
	if paidTake > paidRemaining {
		paidTake = paidRemaining
	}
	poolUsed := giftTake + paidTake
	overageUnits := units - poolUsed

	var overageAmount int64
	var priceVersion string
	if overageUnits > 0 {
		version, found := a.priceAt(at)
		if !found {
			return ConsumptionResult{}, ErrNoPriceVersion
		}
		overageAmount = overageUnits * version.UnitPrice
		priceVersion = version.ID
	}

	pool.GiftUsed += giftTake
	pool.PaidUsed += paidTake

	result := ConsumptionResult{
		Period:        period,
		PoolUsed:      poolUsed,
		OverageUnits:  overageUnits,
		OverageAmount: overageAmount,
		PriceVersion:  priceVersion,
	}
	if overageUnits > 0 {
		a.overage[poolKey(accountID, period)] += result.OverageAmount
	}
	return result, nil
}

// PriceOverage quotes the overage price of units at one moment.
func (a *AllowanceOverageSplit) PriceOverage(accountID, period string, units int64, at time.Time) (int64, error) {
	if !isValidPeriod(period) {
		return 0, ErrInvalidPeriod
	}
	if units <= 0 {
		return 0, ErrInvalidUnits
	}
	if !belongsToPeriod(at, period) {
		return 0, ErrPeriodMismatch
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.pools[poolKey(accountID, period)]; !ok {
		return 0, ErrPoolNotFound
	}
	version, found := a.priceAt(at)
	if !found {
		return 0, ErrNoPriceVersion
	}
	return units * version.UnitPrice, nil
}

// SetPriceVersion registers one overage price version.
func (a *AllowanceOverageSplit) SetPriceVersion(versionID string, effectiveAt time.Time, unitPrice int64) error {
	if versionID == "" {
		return ErrInvalidPriceVersion
	}
	if unitPrice < 0 {
		return ErrInvalidPriceVersion
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, version := range a.prices {
		if version.ID == versionID {
			return ErrPriceVersionExists
		}
	}
	a.prices = append(a.prices, PriceVersion{
		ID:          versionID,
		EffectiveAt: effectiveAt.UTC(),
		UnitPrice:   unitPrice,
	})
	return nil
}

// UpgradeProrate adds the prorated part of a mid-period upgrade to the paid pool.
func (a *AllowanceOverageSplit) UpgradeProrate(accountID, period string, additionalPaid int64, at time.Time) (int64, error) {
	if !isValidPeriod(period) {
		return 0, ErrInvalidPeriod
	}
	if additionalPaid <= 0 {
		return 0, ErrInvalidUpgradeAmount
	}
	if !belongsToPeriod(at, period) {
		return 0, ErrPeriodMismatch
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	pool, ok := a.pools[poolKey(accountID, period)]
	if !ok {
		return 0, ErrPoolNotFound
	}
	if pool.Closed {
		return 0, ErrPoolClosed
	}
	start, _ := periodStartEnd(period)
	year, month, _ := start.Date()
	daysInMonth := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	remainingDays := daysInMonth - int(at.UTC().Day()) + 1
	added := additionalPaid * int64(remainingDays) / int64(daysInMonth)
	pool.Paid += added
	return added, nil
}

// DowngradeNextPeriod schedules a downgrade for one later billing period.
func (a *AllowanceOverageSplit) DowngradeNextPeriod(accountID, fromPeriod, toPeriod string, nextPaid int64) error {
	if !isValidPeriod(fromPeriod) || !isValidPeriod(toPeriod) {
		return ErrInvalidPeriod
	}
	if nextPaid < 0 {
		return ErrNegativeAllowance
	}
	fromStart, _ := periodStartEnd(fromPeriod)
	toStart, _ := periodStartEnd(toPeriod)
	if !toStart.After(fromStart) {
		return ErrInvalidDowngrade
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.downgrades[poolKey(accountID, toPeriod)] = nextPaid
	return nil
}

// ExpireUnused closes a pool and returns the unused allowance.
func (a *AllowanceOverageSplit) ExpireUnused(accountID, period string) (int64, error) {
	if !isValidPeriod(period) {
		return 0, ErrInvalidPeriod
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	pool, ok := a.pools[poolKey(accountID, period)]
	if !ok {
		return 0, ErrPoolNotFound
	}
	if pool.Closed {
		return 0, nil
	}
	unused := (pool.Gift - pool.GiftUsed) + (pool.Paid - pool.PaidUsed)
	pool.GiftUsed = pool.Gift
	pool.PaidUsed = pool.Paid
	pool.Closed = true
	return unused, nil
}

// RemainingBySource returns the unused gift and paid allowance separately.
func (a *AllowanceOverageSplit) RemainingBySource(accountID, period string) (int64, int64, error) {
	if !isValidPeriod(period) {
		return 0, 0, ErrInvalidPeriod
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	pool, ok := a.pools[poolKey(accountID, period)]
	if !ok {
		return 0, 0, ErrPoolNotFound
	}
	if pool.Closed {
		return 0, 0, nil
	}
	return pool.Gift - pool.GiftUsed, pool.Paid - pool.PaidUsed, nil
}

// OverageTotal returns the accumulated overage charge of one period.
func (a *AllowanceOverageSplit) OverageTotal(accountID, period string) (int64, error) {
	if !isValidPeriod(period) {
		return 0, ErrInvalidPeriod
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.pools[poolKey(accountID, period)]; !ok {
		return 0, ErrPoolNotFound
	}
	return a.overage[poolKey(accountID, period)], nil
}

// Pool returns a copy of one monthly pool.
func (a *AllowanceOverageSplit) Pool(accountID, period string) (MonthlyPool, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	pool, ok := a.pools[poolKey(accountID, period)]
	if !ok {
		return MonthlyPool{}, false
	}
	return *pool, true
}
