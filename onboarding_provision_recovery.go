package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// CapabilityState is the provisioning state of one capability package.
type CapabilityState string

// Capability package states.
const (
	CapPending             CapabilityState = "pending"
	CapProvisioned         CapabilityState = "provisioned"
	CapRetained            CapabilityState = "retained"
	CapFailed              CapabilityState = "failed"
	CapPendingCompensation CapabilityState = "pending_compensation"
	CapCompensated         CapabilityState = "compensated"
	CapManual              CapabilityState = "manual"
)

// OnboardingState is the overall state of one onboarding application.
type OnboardingState string

// Onboarding application states.
const (
	OnboardingPending      OnboardingState = "pending"
	OnboardingPartial      OnboardingState = "partial"
	OnboardingRetrying     OnboardingState = "retrying"
	OnboardingCompensating OnboardingState = "compensating"
	OnboardingCompensated  OnboardingState = "compensated"
	OnboardingManual       OnboardingState = "manual"
	OnboardingProvisioned  OnboardingState = "provisioned"
)

// Errors returned by OnboardingProvisionRecovery.
var (
	ErrNotPlanned          = errors.New("capabilities not planned")
	ErrInvalidPlan         = errors.New("invalid capability plan")
	ErrUnknownCapability   = errors.New("unknown capability")
	ErrAlreadyProvisioned  = errors.New("capability already provisioned")
	ErrRetriesRemaining    = errors.New("retries still available")
	ErrNothingToCompensate = errors.New("nothing to compensate")
	ErrCompensationOrder   = errors.New("compensation order violated")
	ErrNotCompensating     = errors.New("application not compensating")
	ErrManualFrozen        = errors.New("application frozen for manual handling")
	ErrInvalidLimit        = errors.New("invalid retry limit")
)

// CapabilityStatus is a read-only view of one capability package.
type CapabilityStatus struct {
	Name     string
	State    CapabilityState
	Attempts int
}

// OnboardingProvisionRecovery coordinates stepwise provisioning and recovery for
// one onboarding application.
type OnboardingProvisionRecovery struct {
	mu sync.Mutex
}

// NewOnboardingProvisionRecovery creates an application in the pending state.
func NewOnboardingProvisionRecovery(applicationID string) *OnboardingProvisionRecovery {
	return &OnboardingProvisionRecovery{}
}

// PlanCapabilities declares the capability packages and their provisioning order.
func (o *OnboardingProvisionRecovery) PlanCapabilities(names []string) error {
	return errNotImplemented
}

// Provision records the outcome of one provisioning attempt.
func (o *OnboardingProvisionRecovery) Provision(name string, ok bool) error {
	return errNotImplemented
}

// RetryFailed returns the failed capabilities that may be retried and moves
// capabilities that reached the retry limit into pending compensation.
func (o *OnboardingProvisionRecovery) RetryFailed(maxAttempts int) ([]string, error) {
	return nil, errNotImplemented
}

// MarkRetained keeps a capability usable without retrying or compensating it.
func (o *OnboardingProvisionRecovery) MarkRetained(name string) error {
	return errNotImplemented
}

// BeginCompensation starts compensation in reverse declaration order.
func (o *OnboardingProvisionRecovery) BeginCompensation() error {
	return errNotImplemented
}

// Compensate records the outcome of the next compensation action.
func (o *OnboardingProvisionRecovery) Compensate(name string, ok bool) error {
	return errNotImplemented
}

// RecoveryState returns the overall state of the application.
func (o *OnboardingProvisionRecovery) RecoveryState() OnboardingState {
	return OnboardingPending
}

// AllowResubmit reports whether the application may be submitted again.
func (o *OnboardingProvisionRecovery) AllowResubmit() (bool, error) {
	return false, errNotImplemented
}

// Provisioned reports whether every capability is provisioned or retained.
func (o *OnboardingProvisionRecovery) Provisioned() bool {
	return false
}

// CapabilityOf returns the status of one capability package.
func (o *OnboardingProvisionRecovery) CapabilityOf(name string) (CapabilityStatus, bool) {
	return CapabilityStatus{}, false
}

// Capabilities returns the declared capability names in declaration order.
func (o *OnboardingProvisionRecovery) Capabilities() []string {
	return nil
}

// NextCompensation returns the capability waiting for compensation.
func (o *OnboardingProvisionRecovery) NextCompensation() (string, bool) {
	return "", false
}

// ReleaseManual clears the manual freeze and allows a fresh submission.
func (o *OnboardingProvisionRecovery) ReleaseManual() error {
	return errNotImplemented
}

// ProvisionKey returns the independent idempotency key of provisioning a package.
func (o *OnboardingProvisionRecovery) ProvisionKey(name string) string {
	return ""
}

// CompensationKey returns the independent idempotency key of compensating a package.
func (o *OnboardingProvisionRecovery) CompensationKey(name string) string {
	return ""
}

// Snapshot serializes states, attempt counters and the compensation queue.
func (o *OnboardingProvisionRecovery) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a snapshot produced by Snapshot.
func (o *OnboardingProvisionRecovery) Restore(data []byte) error {
	return errNotImplemented
}
