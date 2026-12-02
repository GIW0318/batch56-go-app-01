package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// SharedTierPool prices several subaccounts on one shared tier curve.
type SharedTierPool struct {
}

// NewTierPool builds a shared tier pool from an ordered tier schedule.
func NewTierPool(tiers []Tier) (*SharedTierPool, error) {
	return nil, errNotImplemented
}

// Tiers returns a copy of the tier schedule.
func (p *SharedTierPool) Tiers() []Tier {
	return nil
}

// AttachAccount adds one subaccount to the shared pool.
func (p *SharedTierPool) AttachAccount(accountID string) (SubaccountUsage, error) {
	return SubaccountUsage{}, errNotImplemented
}

// DetachAccount marks one subaccount as exited while keeping its history.
func (p *SharedTierPool) DetachAccount(accountID string) (SubaccountUsage, error) {
	return SubaccountUsage{}, errNotImplemented
}

// RecordUsage adds one usage batch for an attached account.
func (p *SharedTierPool) RecordUsage(accountID string, units int64) (int64, error) {
	return 0, errNotImplemented
}

// ReverseUsage subtracts usage from an account and the shared pool.
func (p *SharedTierPool) ReverseUsage(accountID string, units int64) (int64, error) {
	return 0, errNotImplemented
}

// EvaluateTiers reports the current band of the shared usage total.
func (p *SharedTierPool) EvaluateTiers() (TierEvaluation, error) {
	return TierEvaluation{}, errNotImplemented
}

// PriceSegment splits a prospective usage batch across the tier boundaries.
func (p *SharedTierPool) PriceSegment(units int64) ([]SegmentPrice, error) {
	return nil, errNotImplemented
}

// Settle prices the current pool total under one settlement fingerprint.
func (p *SharedTierPool) Settle(fingerprint string) (Settlement, error) {
	return Settlement{}, errNotImplemented
}

// ClosePeriod seals one billing period under a settlement fingerprint.
func (p *SharedTierPool) ClosePeriod(periodID, fingerprint string) (PeriodSettlement, error) {
	return PeriodSettlement{}, errNotImplemented
}

// ReplaySettlement returns the sealed settlement of a period for one fingerprint.
func (p *SharedTierPool) ReplaySettlement(periodID, fingerprint string) (PeriodSettlement, error) {
	return PeriodSettlement{}, errNotImplemented
}

// Allocation lists the per-account share of one sealed period.
func (p *SharedTierPool) Allocation(periodID string) []Allocation {
	return nil
}

// PoolTotal returns the shared cumulative usage.
func (p *SharedTierPool) PoolTotal() int64 {
	return 0
}
