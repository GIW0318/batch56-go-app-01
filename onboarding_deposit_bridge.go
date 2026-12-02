// Package task holds the onboarding deposit bridge.
package task

import (
	"errors"
	"sync"
)

// Sentinel errors returned by the onboarding bridge.
var (
	ErrInvalidArgument       = errors.New("onboarding: invalid argument")
	ErrAccountUnknown        = errors.New("onboarding: account unknown")
	ErrNoObligation          = errors.New("onboarding: no deposit obligation")
	ErrInsufficientDeposit   = errors.New("onboarding: insufficient deposit balance")
	ErrCreditLimitBelowUsage = errors.New("onboarding: credit limit below current usage")
	ErrAccountClosed         = errors.New("onboarding: account already closed")
	ErrInvalidSnapshot       = errors.New("onboarding: invalid snapshot")
)

var errNotImplemented = errors.New("onboarding: not implemented")

// Account activation states.
const (
	StatusPending = "pending"
	StatusActive  = "active"
)

// Obligation is one deposit obligation of an account.
type Obligation struct {
	ID     string
	Amount int
	Paid   int
}

// DepositState is the accounting view of one account.
type DepositState struct {
	Obligations int
	Paid        int
	Deductible  int
	CreditLimit int
	CreditUsed  int
	Activated   bool
	Activations int
	Status      string
}

// ActivationOutcome reports the result of an activation request.
type ActivationOutcome struct {
	Activated     bool
	AlreadyActive bool
	CreditUsed    int
	Shortfall     int
}

// ApplyResult reports how a deposit payment was applied.
type ApplyResult struct {
	Applied     int
	Released    int
	CreditUsed  int
	Deductible  int
	Outstanding int
}

// RefundResult reports a deposit refund.
type RefundResult struct {
	Refunded  int
	Activated bool
}

// CloseSettlement is the settlement statement produced when an account closes.
type CloseSettlement struct {
	Refundable  int
	Outstanding int
	Net         int
	Shortfall   int
}

// OnboardingDepositBridge keeps deposit ledgers and credit usage per account.
type OnboardingDepositBridge struct {
	mu       sync.Mutex
	accounts map[string]*accountState
}

type accountState struct {
	obligations []Obligation
	total       int
	paid        int
	deductible  int
	creditLimit int
	creditUsed  int
	activated   bool
	activations int
	closed      bool
}

// NewOnboardingDepositBridge returns an empty bridge.
func NewOnboardingDepositBridge() *OnboardingDepositBridge {
	return &OnboardingDepositBridge{}
}

// RecordObligation registers a deposit obligation for an account.
func (b *OnboardingDepositBridge) RecordObligation(accountID, obligationID string, amount int) error {
	return errNotImplemented
}

// GrantCredit sets the deposit credit limit of an account.
func (b *OnboardingDepositBridge) GrantCredit(accountID string, limit int) error {
	return errNotImplemented
}

// ActivateOnCredit activates an account using its credit limit only.
func (b *OnboardingDepositBridge) ActivateOnCredit(accountID string) (ActivationOutcome, error) {
	return ActivationOutcome{}, errNotImplemented
}

// ApplyDeposit applies an incoming deposit payment.
func (b *OnboardingDepositBridge) ApplyDeposit(accountID string, amount int) (ApplyResult, error) {
	return ApplyResult{}, errNotImplemented
}

// ReleaseHold releases part of the credit hold of an account.
func (b *OnboardingDepositBridge) ReleaseHold(accountID string, amount int) (int, error) {
	return 0, errNotImplemented
}

// RefundDeposit refunds part of the deductible deposit balance.
func (b *OnboardingDepositBridge) RefundDeposit(accountID string, amount int) (RefundResult, error) {
	return RefundResult{}, errNotImplemented
}

// CloseAccount settles and closes an account.
func (b *OnboardingDepositBridge) CloseAccount(accountID string) (CloseSettlement, error) {
	return CloseSettlement{}, errNotImplemented
}

// DepositState returns the accounting view of an account.
func (b *OnboardingDepositBridge) DepositState(accountID string) (DepositState, error) {
	return DepositState{}, errNotImplemented
}

// CreditUsage returns the current credit hold of an account.
func (b *OnboardingDepositBridge) CreditUsage(accountID string) (int, error) {
	return 0, errNotImplemented
}

// Snapshot serializes the whole bridge state.
func (b *OnboardingDepositBridge) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the bridge state with a previously serialized snapshot.
func (b *OnboardingDepositBridge) Restore(data []byte) error {
	return errNotImplemented
}
