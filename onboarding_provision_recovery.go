package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
)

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

const snapshotVersion = 1

// CapabilityStatus is a read-only view of one capability package.
type CapabilityStatus struct {
	Name     string
	State    CapabilityState
	Attempts int
}

// capability is the mutable recovery record of one declared package.
type capability struct {
	Name     string          `json:"name"`
	State    CapabilityState `json:"state"`
	Attempts int             `json:"attempts"`
}

// recoverySnapshot is the versioned, deterministic persistence image.
type recoverySnapshot struct {
	Version       int             `json:"version"`
	ApplicationID string          `json:"application_id"`
	Planned       bool            `json:"planned"`
	State         OnboardingState `json:"state"`
	ResubmitOpen  bool            `json:"resubmit_open"`
	Names         []string        `json:"names"`
	Caps          []capability    `json:"caps"`
	CompQueue     []string        `json:"comp_queue"`
}

// OnboardingProvisionRecovery coordinates stepwise provisioning and recovery for
// one onboarding application.
type OnboardingProvisionRecovery struct {
	mu sync.Mutex

	applicationID string
	planned       bool
	names         []string
	caps          map[string]*capability

	state OnboardingState

	// compQueue holds the remaining compensation targets in execution order
	// (reverse declaration order); compQueue[0] is the next package to compensate.
	compQueue []string

	// resubmitOpen records that a human release lifted the manual freeze and a
	// fresh provisioning round over the original list is sanctioned.
	resubmitOpen bool
}

// NewOnboardingProvisionRecovery creates an application in the pending state.
func NewOnboardingProvisionRecovery(applicationID string) *OnboardingProvisionRecovery {
	return &OnboardingProvisionRecovery{
		applicationID: applicationID,
		state:         OnboardingPending,
		caps:          make(map[string]*capability),
	}
}

// PlanCapabilities declares the capability packages and their provisioning order.
// The declaration order is frozen once the plan is accepted.
func (o *OnboardingProvisionRecovery) PlanCapabilities(names []string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if len(names) == 0 {
		return ErrInvalidPlan
	}

	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if _, dup := seen[name]; dup {
			return ErrInvalidPlan
		}
		seen[name] = struct{}{}
	}

	plannedNames := append([]string(nil), names...)

	if o.planned {
		if slices.Equal(o.names, plannedNames) {
			return nil
		}
		return ErrInvalidPlan
	}

	o.names = plannedNames
	o.caps = make(map[string]*capability, len(o.names))
	for _, name := range o.names {
		o.caps[name] = &capability{Name: name, State: CapPending}
	}
	o.planned = true
	o.state = OnboardingPending
	o.compQueue = nil
	o.resubmitOpen = false
	return nil
}

// Provision records the outcome of one provisioning attempt.
func (o *OnboardingProvisionRecovery) Provision(name string, ok bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return ErrNotPlanned
	}
	current := o.caps[name]
	if current == nil {
		return ErrUnknownCapability
	}

	switch current.State {
	case CapPending:
		// The first provisioning attempt for this package.
		current.Attempts++
		if ok {
			current.State = CapProvisioned
		} else {
			current.State = CapFailed
		}
	case CapFailed:
		// Receipt for a retry round already counted by RetryFailed; the outcome
		// updates the package state without opening a second attempt record.
		if ok {
			current.State = CapProvisioned
		}
	case CapPendingCompensation:
		// A late success receipt after the retry ceiling was reached but before
		// the package is compensated is attributed to the original package: it
		// never needs compensation and no second provisioning record is created.
		if ok {
			current.State = CapProvisioned
			o.removeCompensationLocked(name)
		}
	case CapProvisioned, CapRetained:
		return ErrAlreadyProvisioned
	case CapCompensated:
		// A compensated package is closed and must not be reopened in this round.
		return ErrAlreadyProvisioned
	case CapManual:
		return ErrManualFrozen
	}

	if o.state == OnboardingCompensating {
		o.settleCompensationIfEmptyLocked()
	} else {
		o.refreshStateLocked()
	}
	return nil
}

// RetryFailed returns the failed capabilities that may be retried and moves
// capabilities that reached the retry limit into pending compensation. The
// returned list is ordered by declaration order.
func (o *OnboardingProvisionRecovery) RetryFailed(maxAttempts int) ([]string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return nil, ErrNotPlanned
	}
	if maxAttempts <= 0 {
		return nil, ErrInvalidLimit
	}
	if o.state == OnboardingManual {
		return nil, ErrManualFrozen
	}

	retry := make([]string, 0)
	for _, name := range o.names {
		current := o.caps[name]
		if current.State != CapFailed {
			continue
		}
		if current.Attempts >= maxAttempts {
			// Ceiling reached: stop queueing retries and hand the package to
			// compensation. It is intentionally absent from the returned list.
			current.State = CapPendingCompensation
			continue
		}
		// Scheduling the retry records the next attempt round.
		current.Attempts++
		retry = append(retry, name)
	}

	o.refreshStateLocked()
	return retry, nil
}

// MarkRetained keeps a capability usable without retrying or compensating it.
func (o *OnboardingProvisionRecovery) MarkRetained(name string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return ErrNotPlanned
	}
	current := o.caps[name]
	if current == nil {
		return ErrUnknownCapability
	}

	switch current.State {
	case CapRetained, CapProvisioned:
		return nil
	case CapCompensated:
		return ErrAlreadyProvisioned
	case CapManual:
		return ErrManualFrozen
	case CapPending, CapFailed, CapPendingCompensation:
		current.State = CapRetained
		if o.state == OnboardingCompensating {
			o.removeCompensationLocked(name)
			o.settleCompensationIfEmptyLocked()
		} else {
			o.refreshStateLocked()
		}
	}
	return nil
}

// BeginCompensation starts compensation in reverse declaration order.
func (o *OnboardingProvisionRecovery) BeginCompensation() error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return ErrNotPlanned
	}
	if o.state == OnboardingManual {
		return ErrManualFrozen
	}

	queue := make([]string, 0)
	unresolved := make([]string, 0)
	for i := len(o.names) - 1; i >= 0; i-- {
		current := o.caps[o.names[i]]
		switch current.State {
		case CapPendingCompensation:
			queue = append(queue, current.Name)
		case CapFailed, CapPending:
			unresolved = append(unresolved, current.Name)
		}
	}

	if len(queue) == 0 {
		if len(unresolved) > 0 {
			return ErrRetriesRemaining
		}
		return ErrNothingToCompensate
	}
	if len(unresolved) > 0 {
		// Every failed package must exhaust its retry budget before compensation.
		return ErrRetriesRemaining
	}

	o.compQueue = queue
	o.resubmitOpen = false
	o.state = OnboardingCompensating
	return nil
}

// Compensate records the outcome of the next compensation action. Compensation
// must follow reverse declaration order; a failed outcome freezes the
// application for manual handling.
func (o *OnboardingProvisionRecovery) Compensate(name string, ok bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return ErrNotPlanned
	}
	if o.state == OnboardingManual {
		return ErrManualFrozen
	}
	if o.state != OnboardingCompensating {
		return ErrNotCompensating
	}
	current := o.caps[name]
	if current == nil {
		return ErrUnknownCapability
	}
	if len(o.compQueue) == 0 || o.compQueue[0] != name {
		return ErrCompensationOrder
	}

	if ok {
		current.State = CapCompensated
		o.compQueue = o.compQueue[1:]
		o.settleCompensationIfEmptyLocked()
		return nil
	}

	// The current compensation action failed: this package and every package
	// still queued for compensation move to manual handling. Already compensated
	// packages stay compensated and are never reopened.
	current.State = CapManual
	for _, queued := range o.compQueue[1:] {
		queuedCap := o.caps[queued]
		if queuedCap != nil && queuedCap.State == CapPendingCompensation {
			queuedCap.State = CapManual
		}
	}
	o.compQueue = nil
	o.resubmitOpen = false
	o.state = OnboardingManual
	return nil
}

// RecoveryState returns the overall state of the application.
func (o *OnboardingProvisionRecovery) RecoveryState() OnboardingState {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state == "" {
		return OnboardingPending
	}
	return o.state
}

// AllowResubmit reports whether the application may be submitted again.
func (o *OnboardingProvisionRecovery) AllowResubmit() (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return false, ErrNotPlanned
	}
	switch o.state {
	case OnboardingProvisioned, OnboardingCompensated:
		return true, nil
	case OnboardingCompensating, OnboardingManual:
		return false, nil
	}
	if o.resubmitOpen {
		return true, nil
	}
	return false, nil
}

// Provisioned reports whether every capability is provisioned or retained.
func (o *OnboardingProvisionRecovery) Provisioned() bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned || len(o.names) == 0 {
		return false
	}
	for _, name := range o.names {
		switch o.caps[name].State {
		case CapProvisioned, CapRetained:
		default:
			return false
		}
	}
	return true
}

// CapabilityOf returns the status of one capability package.
func (o *OnboardingProvisionRecovery) CapabilityOf(name string) (CapabilityStatus, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	current := o.caps[name]
	if current == nil {
		return CapabilityStatus{}, false
	}
	return CapabilityStatus{Name: current.Name, State: current.State, Attempts: current.Attempts}, true
}

// Capabilities returns the declared capability names in declaration order.
func (o *OnboardingProvisionRecovery) Capabilities() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.names...)
}

// NextCompensation returns the capability waiting for compensation.
func (o *OnboardingProvisionRecovery) NextCompensation() (string, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != OnboardingCompensating || len(o.compQueue) == 0 {
		return "", false
	}
	return o.compQueue[0], true
}

// ReleaseManual clears the manual freeze and allows a fresh submission. The
// manually handled packages restart from the first declaration with fresh
// attempt counters; already compensated packages are left closed.
func (o *OnboardingProvisionRecovery) ReleaseManual() error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return ErrNotPlanned
	}
	if o.state != OnboardingManual {
		return nil
	}

	for _, name := range o.names {
		current := o.caps[name]
		if current.State == CapManual {
			current.State = CapPending
			current.Attempts = 0
		}
	}
	o.compQueue = nil
	o.resubmitOpen = true
	o.state = OnboardingPending
	o.refreshStateLocked()
	return nil
}

// ProvisionKey returns the independent idempotency key of provisioning a package.
func (o *OnboardingProvisionRecovery) ProvisionKey(name string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return provisionKey(o.applicationID, name)
}

// CompensationKey returns the independent idempotency key of compensating a package.
func (o *OnboardingProvisionRecovery) CompensationKey(name string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return compensationKey(o.applicationID, name)
}

// Snapshot serializes states, attempt counters and the compensation queue.
func (o *OnboardingProvisionRecovery) Snapshot() ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	snap := recoverySnapshot{
		Version:       snapshotVersion,
		ApplicationID: o.applicationID,
		Planned:       o.planned,
		State:         o.state,
		ResubmitOpen:  o.resubmitOpen,
		Names:         append([]string(nil), o.names...),
		Caps:          make([]capability, 0, len(o.names)),
		CompQueue:     append([]string(nil), o.compQueue...),
	}
	for _, name := range o.names {
		current := o.caps[name]
		snap.Caps = append(snap.Caps, capability{
			Name:     current.Name,
			State:    current.State,
			Attempts: current.Attempts,
		})
	}
	if snap.CompQueue == nil {
		snap.CompQueue = []string{}
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("marshal onboarding snapshot: %w", err)
	}
	return data, nil
}

// Restore loads a snapshot produced by Snapshot without triggering any
// provisioning or compensation action.
func (o *OnboardingProvisionRecovery) Restore(data []byte) error {
	var snap recoverySnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("unmarshal onboarding snapshot: %w", err)
	}
	if snap.Version != snapshotVersion {
		return fmt.Errorf("unsupported onboarding snapshot version %d", snap.Version)
	}
	if len(snap.Names) == 0 {
		return ErrInvalidPlan
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	seen := make(map[string]struct{}, len(snap.Names))
	for _, name := range snap.Names {
		if _, dup := seen[name]; dup {
			return ErrInvalidPlan
		}
		seen[name] = struct{}{}
	}

	restoredCaps := make(map[string]*capability, len(snap.Names))
	for _, name := range snap.Names {
		restoredCaps[name] = &capability{Name: name, State: CapPending}
	}
	for _, recorded := range snap.Caps {
		current, ok := restoredCaps[recorded.Name]
		if !ok {
			return fmt.Errorf("snapshot records unknown capability %q", recorded.Name)
		}
		current.State = recorded.State
		current.Attempts = recorded.Attempts
	}

	queueSeen := make(map[string]struct{}, len(snap.CompQueue))
	for _, queued := range snap.CompQueue {
		current, ok := restoredCaps[queued]
		if !ok {
			return fmt.Errorf("snapshot compensation queue references unknown capability %q", queued)
		}
		if current.State != CapPendingCompensation {
			return fmt.Errorf("snapshot queue item %q has state %q, want %q", queued, current.State, CapPendingCompensation)
		}
		if _, dup := queueSeen[queued]; dup {
			return fmt.Errorf("snapshot compensation queue contains duplicate %q", queued)
		}
		queueSeen[queued] = struct{}{}
	}

	if snap.State == OnboardingCompensating {
		wantQueue := make([]string, 0)
		for i := len(snap.Names) - 1; i >= 0; i-- {
			if restoredCaps[snap.Names[i]].State == CapPendingCompensation {
				wantQueue = append(wantQueue, snap.Names[i])
			}
		}
		if !slices.Equal(wantQueue, snap.CompQueue) {
			return fmt.Errorf("snapshot compensation queue %v is inconsistent with pending-compensation set %v", snap.CompQueue, wantQueue)
		}
	}

	o.applicationID = snap.ApplicationID
	o.planned = true
	o.state = snap.State
	o.resubmitOpen = snap.ResubmitOpen
	o.names = append([]string(nil), snap.Names...)
	o.caps = restoredCaps
	o.compQueue = append([]string(nil), snap.CompQueue...)
	return nil
}

// removeCompensationLocked drops a package from the remaining compensation
// queue while preserving the reverse-declaration order of the survivors.
func (o *OnboardingProvisionRecovery) removeCompensationLocked(name string) {
	kept := o.compQueue[:0]
	for _, queued := range o.compQueue {
		if queued != name {
			kept = append(kept, queued)
		}
	}
	o.compQueue = kept
}

// settleCompensationIfEmptyLocked advances the overall state once the
// compensation queue has been fully drained.
func (o *OnboardingProvisionRecovery) settleCompensationIfEmptyLocked() {
	if len(o.compQueue) > 0 {
		return
	}
	allSettled := true
	hasCompensated := false
	for _, name := range o.names {
		switch o.caps[name].State {
		case CapCompensated:
			hasCompensated = true
		case CapProvisioned, CapRetained:
		default:
			allSettled = false
		}
	}
	if !allSettled {
		return
	}
	if hasCompensated {
		o.state = OnboardingCompensated
	} else {
		o.state = OnboardingProvisioned
	}
}

// refreshStateLocked derives the overall state for the provisioning phase.
// Compensation-phase states are driven by the compensation transitions.
func (o *OnboardingProvisionRecovery) refreshStateLocked() {
	if o.state == OnboardingCompensating || o.state == OnboardingManual {
		return
	}

	allLiveGood := true
	someGood := false
	hasFailed := false
	for _, name := range o.names {
		switch o.caps[name].State {
		case CapProvisioned, CapRetained:
			someGood = true
		case CapFailed:
			hasFailed = true
		case CapCompensated:
			// Closed by an earlier compensation round and intentionally not
			// reopened during the sanctioned resubmission round.
		}
		if o.caps[name].State != CapProvisioned &&
			o.caps[name].State != CapRetained &&
			o.caps[name].State != CapCompensated {
			allLiveGood = false
		}
	}

	if allLiveGood {
		o.state = OnboardingProvisioned
		return
	}
	if hasFailed {
		o.state = OnboardingRetrying
		return
	}
	if someGood {
		o.state = OnboardingPartial
		return
	}
	o.state = OnboardingPending
}

func provisionKey(applicationID, name string) string {
	return "gsb/batch56-go-app-onboarding-08:" + applicationID + ":provision:" + name
}

func compensationKey(applicationID, name string) string {
	return "gsb/batch56-go-app-onboarding-08:" + applicationID + ":compensation:" + name
}
