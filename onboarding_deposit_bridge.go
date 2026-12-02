// Package task holds the onboarding deposit bridge.
package task

import (
	"encoding/json"
	"errors"
	"fmt"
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

// Account activation states.
const (
	StatusPending = "pending"
	StatusActive  = "active"
)

// snapshotVersion is the serialized snapshot format version.
const snapshotVersion = 1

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

// OnboardingDepositBridge keeps the deposit ledger and the credit occupancy
// book per account. The two books are decoupled: activation only reads credit
// available headroom and never reads the deposit payment state, while deposit
// application only settles obligations and releases the matching hold. All
// compound operations run under mu so hold/release and activation are atomic
// and concurrent activation produces exactly one hold.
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
	arrears     int
}

// NewOnboardingDepositBridge returns an empty bridge.
func NewOnboardingDepositBridge() *OnboardingDepositBridge {
	return &OnboardingDepositBridge{accounts: make(map[string]*accountState)}
}

func invalidArgument(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidArgument, fmt.Sprintf(format, args...))
}

// accountLocked returns the account state. The caller must hold b.mu.
func (b *OnboardingDepositBridge) accountLocked(accountID string) (*accountState, error) {
	account := b.accounts[accountID]
	if account == nil {
		return nil, ErrAccountUnknown
	}
	return account, nil
}

// outstanding reports the unpaid obligation total (未缴应缴).
// The caller must hold b.mu.
func (a *accountState) outstanding() int {
	return a.total - a.paid
}

func (a *accountState) status() string {
	if a.activated {
		return StatusActive
	}
	return StatusPending
}

// applyToObligationsLocked offsets amount against obligations in registration
// (FIFO) order. It returns the amount actually applied to obligations; any
// leftover is the caller's responsibility as deductible balance. The caller
// must hold b.mu.
func (a *accountState) applyToObligationsLocked(amount int) int {
	remaining := amount
	applied := 0
	for i := range a.obligations {
		obligation := &a.obligations[i]
		if obligation.Paid >= obligation.Amount {
			continue
		}
		need := obligation.Amount - obligation.Paid
		part := min(remaining, need)
		obligation.Paid += part
		a.paid += part
		remaining -= part
		applied += part
		if remaining == 0 {
			break
		}
	}
	return applied
}

// releaseHoldLocked releases up to amount of the credit hold and returns the
// released amount. Usage never goes negative. The caller must hold b.mu.
func (a *accountState) releaseHoldLocked(amount int) int {
	released := min(amount, a.creditUsed)
	a.creditUsed -= released
	return released
}

// RecordObligation registers a deposit obligation for an account.
func (b *OnboardingDepositBridge) RecordObligation(accountID, obligationID string, amount int) error {
	if accountID == "" || obligationID == "" {
		return invalidArgument("account id and obligation id must be non-empty")
	}
	if amount <= 0 {
		return invalidArgument("obligation amount must be positive, got %d", amount)
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.accounts == nil {
		b.accounts = make(map[string]*accountState)
	}
	account := b.accounts[accountID]
	if account == nil {
		account = &accountState{}
		b.accounts[accountID] = account
	}
	if account.closed {
		return ErrAccountClosed
	}
	for _, obligation := range account.obligations {
		if obligation.ID == obligationID {
			return invalidArgument("duplicate obligation %q for account %q", obligationID, accountID)
		}
	}
	account.obligations = append(account.obligations, Obligation{ID: obligationID, Amount: amount})
	account.total += amount
	return nil
}

// GrantCredit sets the credit limit of an account. The limit must be
// non-negative and cannot be lowered below the current credit usage.
func (b *OnboardingDepositBridge) GrantCredit(accountID string, limit int) error {
	if limit < 0 {
		return invalidArgument("credit limit must be non-negative, got %d", limit)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return err
	}
	if account.closed {
		return ErrAccountClosed
	}
	if limit < account.creditUsed {
		return fmt.Errorf("%w: limit %d is below current usage %d",
			ErrCreditLimitBelowUsage, limit, account.creditUsed)
	}
	account.creditLimit = limit
	return nil
}

// ActivateOnCredit activates an account using credit available headroom only.
// When the unpaid obligation does not exceed the available credit, the
// account is activated and a hold equal to the unpaid amount is occupied.
// Otherwise the account stays pending and Shortfall reports the gap
// (unpaid minus available). A second call on an activated account is
// idempotent and returns AlreadyActive without touching the books.
func (b *OnboardingDepositBridge) ActivateOnCredit(accountID string) (ActivationOutcome, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return ActivationOutcome{}, err
	}
	if account.closed {
		return ActivationOutcome{}, ErrAccountClosed
	}
	if account.activated {
		return ActivationOutcome{
			Activated:     true,
			AlreadyActive: true,
			CreditUsed:    account.creditUsed,
		}, nil
	}

	outstanding := account.outstanding()
	available := account.creditLimit - account.creditUsed
	if outstanding <= available {
		account.creditUsed += outstanding
		account.activated = true
		account.activations++
		return ActivationOutcome{
			Activated:  true,
			CreditUsed: account.creditUsed,
		}, nil
	}
	return ActivationOutcome{
		CreditUsed: account.creditUsed,
		Shortfall:  outstanding - available,
	}, nil
}

// ApplyDeposit applies an incoming deposit payment. The payment offsets the
// earliest registered obligations in order; every offset yuan releases the
// same amount of credit hold. It never re-triggers activation. Any amount
// beyond the total unpaid obligation is parked as deductible balance and is
// not merged into paid.
func (b *OnboardingDepositBridge) ApplyDeposit(accountID string, amount int) (ApplyResult, error) {
	if amount <= 0 {
		return ApplyResult{}, invalidArgument("deposit amount must be positive, got %d", amount)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return ApplyResult{}, err
	}
	if account.closed {
		return ApplyResult{}, ErrAccountClosed
	}

	applied := account.applyToObligationsLocked(amount)
	account.deductible += amount - applied
	released := account.releaseHoldLocked(applied)

	return ApplyResult{
		Applied:     applied,
		Released:    released,
		CreditUsed:  account.creditUsed,
		Deductible:  account.deductible,
		Outstanding: account.outstanding(),
	}, nil
}

// ReleaseHold releases part of the credit hold of an account and returns the
// remaining usage. Releasing more than the current hold fails atomically
// without changing the usage.
func (b *OnboardingDepositBridge) ReleaseHold(accountID string, amount int) (int, error) {
	if amount <= 0 {
		return 0, invalidArgument("release amount must be positive, got %d", amount)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return 0, err
	}
	if account.closed {
		return 0, ErrAccountClosed
	}
	if amount > account.creditUsed {
		return 0, fmt.Errorf("%w: release %d exceeds credit usage %d",
			ErrInvalidArgument, amount, account.creditUsed)
	}
	account.creditUsed -= amount
	return account.creditUsed, nil
}

// RefundDeposit refunds part of the deductible deposit balance. Refunds only
// come out of deductible, never revoke activation and never change credit
// usage. Refunding more than the deductible balance fails with
// ErrInsufficientDeposit.
func (b *OnboardingDepositBridge) RefundDeposit(accountID string, amount int) (RefundResult, error) {
	if amount <= 0 {
		return RefundResult{}, invalidArgument("refund amount must be positive, got %d", amount)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return RefundResult{}, err
	}
	if account.closed {
		return RefundResult{}, ErrAccountClosed
	}
	if amount > account.deductible {
		return RefundResult{}, fmt.Errorf("%w: refund %d exceeds deductible balance %d",
			ErrInsufficientDeposit, amount, account.deductible)
	}
	account.deductible -= amount
	return RefundResult{Refunded: amount, Activated: account.activated}, nil
}

// CloseAccount settles and closes an account. The refundable (deductible)
// pool is netted one-way against the unpaid obligation: when the pool exceeds
// the due amount the surplus is refunded as Net; when it is short the gap is
// registered as arrears in Shortfall and Net is zero, so no negative refund
// is ever produced. Closing does not revoke activation or alter credit usage.
// A second close returns ErrAccountClosed.
func (b *OnboardingDepositBridge) CloseAccount(accountID string) (CloseSettlement, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return CloseSettlement{}, err
	}
	if account.closed {
		return CloseSettlement{}, ErrAccountClosed
	}

	refundable := account.deductible
	outstanding := account.outstanding()

	offset := min(refundable, outstanding)
	if offset > 0 {
		account.applyToObligationsLocked(offset)
		account.deductible -= offset
	}
	net := refundable - offset
	if net > 0 {
		account.deductible -= net
	}
	shortfall := outstanding - offset
	account.arrears += shortfall
	account.closed = true

	return CloseSettlement{
		Refundable:  refundable,
		Outstanding: outstanding,
		Net:         net,
		Shortfall:   shortfall,
	}, nil
}

// DepositState returns the accounting view of an account.
func (b *OnboardingDepositBridge) DepositState(accountID string) (DepositState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return DepositState{}, err
	}
	return DepositState{
		Obligations: account.total,
		Paid:        account.paid,
		Deductible:  account.deductible,
		CreditLimit: account.creditLimit,
		CreditUsed:  account.creditUsed,
		Activated:   account.activated,
		Activations: account.activations,
		Status:      account.status(),
	}, nil
}

// CreditUsage returns the current credit hold of an account.
func (b *OnboardingDepositBridge) CreditUsage(accountID string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	account, err := b.accountLocked(accountID)
	if err != nil {
		return 0, err
	}
	return account.creditUsed, nil
}

// snapshotEnvelope is the serialized whole-bridge state.
type snapshotEnvelope struct {
	Version  int                    `json:"version"`
	Accounts map[string]accountSnap `json:"accounts"`
}

type accountSnap struct {
	Obligations []Obligation `json:"obligations"`
	Total       int          `json:"total"`
	Paid        int          `json:"paid"`
	Deductible  int          `json:"deductible"`
	CreditLimit int          `json:"credit_limit"`
	CreditUsed  int          `json:"credit_used"`
	Activated   bool         `json:"activated"`
	Activations int          `json:"activations"`
	Closed      bool         `json:"closed"`
	Arrears     int          `json:"arrears"`
}

// Snapshot serializes the complete state of both ledgers for every account,
// including obligations, paid, deductible, credit limit/usage, activation
// marker and activation count.
func (b *OnboardingDepositBridge) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snapshot := snapshotEnvelope{
		Version:  snapshotVersion,
		Accounts: make(map[string]accountSnap, len(b.accounts)),
	}
	for accountID, account := range b.accounts {
		obligations := make([]Obligation, len(account.obligations))
		copy(obligations, account.obligations)
		snapshot.Accounts[accountID] = accountSnap{
			Obligations: obligations,
			Total:       account.total,
			Paid:        account.paid,
			Deductible:  account.deductible,
			CreditLimit: account.creditLimit,
			CreditUsed:  account.creditUsed,
			Activated:   account.activated,
			Activations: account.activations,
			Closed:      account.closed,
			Arrears:     account.arrears,
		}
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	return data, nil
}

// Restore replaces the bridge state with a previously serialized snapshot.
// Malformed or internally inconsistent snapshots are rejected with
// ErrInvalidSnapshot and the current bridge state is left untouched.
func (b *OnboardingDepositBridge) Restore(data []byte) error {
	var snapshot snapshotEnvelope
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrInvalidSnapshot, snapshot.Version)
	}

	restored := make(map[string]*accountState, len(snapshot.Accounts))
	for accountID, snapAccount := range snapshot.Accounts {
		if accountID == "" {
			return fmt.Errorf("%w: empty account id", ErrInvalidSnapshot)
		}
		account := &accountState{
			total:       snapAccount.Total,
			paid:        snapAccount.Paid,
			deductible:  snapAccount.Deductible,
			creditLimit: snapAccount.CreditLimit,
			creditUsed:  snapAccount.CreditUsed,
			activated:   snapAccount.Activated,
			activations: snapAccount.Activations,
			closed:      snapAccount.Closed,
			arrears:     snapAccount.Arrears,
			obligations: make([]Obligation, 0, len(snapAccount.Obligations)),
		}
		seen := make(map[string]struct{}, len(snapAccount.Obligations))
		var sumAmount, sumPaid int
		for _, obligation := range snapAccount.Obligations {
			if obligation.ID == "" {
				return fmt.Errorf("%w: empty obligation id", ErrInvalidSnapshot)
			}
			if _, duplicate := seen[obligation.ID]; duplicate {
				return fmt.Errorf("%w: duplicate obligation id %q", ErrInvalidSnapshot, obligation.ID)
			}
			seen[obligation.ID] = struct{}{}
			if obligation.Amount <= 0 || obligation.Paid < 0 || obligation.Paid > obligation.Amount {
				return fmt.Errorf("%w: inconsistent obligation %q", ErrInvalidSnapshot, obligation.ID)
			}
			sumAmount += obligation.Amount
			sumPaid += obligation.Paid
			account.obligations = append(account.obligations, obligation)
		}
		if sumAmount != account.total || sumPaid != account.paid {
			return fmt.Errorf("%w: obligation totals do not match ledger totals", ErrInvalidSnapshot)
		}
		if account.paid < 0 || account.deductible < 0 || account.creditLimit < 0 ||
			account.creditUsed < 0 || account.arrears < 0 {
			return fmt.Errorf("%w: negative ledger balance", ErrInvalidSnapshot)
		}
		if account.creditUsed > account.creditLimit {
			return fmt.Errorf("%w: credit usage exceeds limit", ErrInvalidSnapshot)
		}
		if account.activations < 0 || (account.activations > 0 && !account.activated) {
			return fmt.Errorf("%w: activation counter is inconsistent with marker", ErrInvalidSnapshot)
		}
		restored[accountID] = account
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.accounts = restored
	return nil
}
