package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	pools      map[string]*MonthlyPool
	prices     []PriceVersion
	overage    map[string]int64
	downgrades map[string]int64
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
	return errNotImplemented
}

// ConsumeAllowance settles one usage record against the monthly pool and overage.
func (a *AllowanceOverageSplit) ConsumeAllowance(accountID, period string, units int64, at time.Time) (ConsumptionResult, error) {
	return ConsumptionResult{}, errNotImplemented
}

// PriceOverage quotes the overage price of units at one moment.
func (a *AllowanceOverageSplit) PriceOverage(accountID, period string, units int64, at time.Time) (int64, error) {
	return 0, errNotImplemented
}

// SetPriceVersion registers one overage price version.
func (a *AllowanceOverageSplit) SetPriceVersion(versionID string, effectiveAt time.Time, unitPrice int64) error {
	return errNotImplemented
}

// UpgradeProrate adds the prorated part of a mid-period upgrade to the paid pool.
func (a *AllowanceOverageSplit) UpgradeProrate(accountID, period string, additionalPaid int64, at time.Time) (int64, error) {
	return 0, errNotImplemented
}

// DowngradeNextPeriod schedules a downgrade for one later billing period.
func (a *AllowanceOverageSplit) DowngradeNextPeriod(accountID, fromPeriod, toPeriod string, nextPaid int64) error {
	return errNotImplemented
}

// ExpireUnused closes a pool and returns the unused allowance.
func (a *AllowanceOverageSplit) ExpireUnused(accountID, period string) (int64, error) {
	return 0, errNotImplemented
}

// RemainingBySource returns the unused gift and paid allowance separately.
func (a *AllowanceOverageSplit) RemainingBySource(accountID, period string) (int64, int64, error) {
	return 0, 0, errNotImplemented
}

// OverageTotal returns the accumulated overage charge of one period.
func (a *AllowanceOverageSplit) OverageTotal(accountID, period string) (int64, error) {
	return 0, errNotImplemented
}

// Pool returns a copy of one monthly pool.
func (a *AllowanceOverageSplit) Pool(accountID, period string) (MonthlyPool, bool) {
	return MonthlyPool{}, false
}
