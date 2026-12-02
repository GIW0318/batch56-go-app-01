package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Plan statuses.
const (
	PlanStatusAccepted = "accepted"
	PlanStatusCanceled = "canceled"
	PlanStatusMerged   = "merged"
)

// Partition statuses.
const (
	PartitionPending  = "pending"
	PartitionOK       = "ok"
	PartitionGap      = "gap"
	PartitionCanceled = "canceled"
)

// Result completeness values.
const (
	CompletenessComplete = "complete"
	CompletenessPartial  = "partial"
)

// Scope explanations returned by ExplainScope.
const (
	ScopeInScope            = "in_scope"
	ScopeNoGrant            = "no_grant"
	ScopeCredentialMismatch = "credential_version_mismatch"
	ScopeNotRequested       = "not_requested"
)

// Errors returned by AuditTenantScopeReader.
var (
	ErrInvalidArgument      = errors.New("invalid argument")
	ErrEmptyTenantSet       = errors.New("empty tenant set")
	ErrTenantLimitExceeded  = errors.New("tenant limit exceeded")
	ErrDuplicatePlan        = errors.New("duplicate plan")
	ErrUnknownPlan          = errors.New("unknown plan")
	ErrTenantNotInPlan      = errors.New("tenant not in plan")
	ErrPartitionsIncomplete = errors.New("partitions incomplete")
	ErrPlanCanceled         = errors.New("plan canceled")
	ErrPlanMerged           = errors.New("plan already merged")
	ErrAccessRecordFailed   = errors.New("access record failed")
)

// ChainEntry is one operation record on a tenant chain.
type ChainEntry struct {
	Tenant string
	Seq    int64
	At     int64
	Actor  string
	Action string
}

// QueryPlan is the immutable scope accepted for one cross-tenant query.
type QueryPlan struct {
	PlanID            string
	Tenants           []string
	From              int64
	To                int64
	CredentialVersion int
	Status            string
}

// PartitionResult is the outcome of one tenant partition.
type PartitionResult struct {
	Tenant  string
	Status  string
	Entries []ChainEntry
	Reason  string
}

// Gap is one partition that could not be answered.
type Gap struct {
	Tenant string
	Reason string
}

// MergedResult is the answer handed back to the requester.
type MergedResult struct {
	PlanID       string
	Completeness string
	Tenants      []string
	Entries      []ChainEntry
	Gaps         []Gap
}

// AccessRecord is one access entry appended to a tenant chain by a query.
type AccessRecord struct {
	PlanID string
	Tenant string
	At     int64
}

// AuditTenantScopeReader answers cross-tenant audit queries by partition.
type AuditTenantScopeReader struct {
	mu sync.Mutex

	maxTenants int

	grants            map[string]int
	chains            map[string][]ChainEntry
	partitionFailures map[string]string
	accessFailures    map[string]string

	plans       map[string]*planState
	accessIndex map[accessKey]AccessRecord
	accessLogs  map[string][]AccessRecord
}

type accessKey struct {
	planID string
	tenant string
}

type planState struct {
	plan       QueryPlan
	requested  []string
	scopes     map[string]string
	partial    bool
	partitions []*partitionState
	byTenant   map[string]*partitionState

	canceled bool
	merged   bool
	mergedAt MergedResult
}

type partitionState struct {
	result   PartitionResult
	executed bool
}

// NewAuditTenantScopeReader creates a reader with a hard cap on the tenants one
// query may name. Values below one are treated as one.
func NewAuditTenantScopeReader(maxTenants int) *AuditTenantScopeReader {
	if maxTenants < 1 {
		maxTenants = 1
	}
	return &AuditTenantScopeReader{
		maxTenants:        maxTenants,
		grants:            make(map[string]int),
		chains:            make(map[string][]ChainEntry),
		partitionFailures: make(map[string]string),
		accessFailures:    make(map[string]string),
		plans:             make(map[string]*planState),
		accessIndex:       make(map[accessKey]AccessRecord),
		accessLogs:        make(map[string][]AccessRecord),
	}
}

// GrantAccess records the credential version a caller holds for a tenant.
func (a *AuditTenantScopeReader) GrantAccess(tenant string, credentialVersion int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.grants[tenant] = credentialVersion
}

// AddChainEntries appends operation records to a tenant chain.
func (a *AuditTenantScopeReader) AddChainEntries(tenant string, entries []ChainEntry) {
	a.mu.Lock()
	defer a.mu.Unlock()

	for _, entry := range entries {
		entry.Tenant = tenant
		a.chains[tenant] = append(a.chains[tenant], entry)
	}
}

// FailPartition makes one tenant partition fail with the given reason.
func (a *AuditTenantScopeReader) FailPartition(tenant, reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.partitionFailures[tenant] = reason
}

// FailAccessAppend makes the access chain of one tenant reject appends.
func (a *AuditTenantScopeReader) FailAccessAppend(tenant, reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.accessFailures[tenant] = reason
}

// PlanQuery pins the tenant set, the time range and the credential version.
func (a *AuditTenantScopeReader) PlanQuery(planID string, tenants []string, from, to int64, credentialVersion int) (QueryPlan, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if planID == "" {
		return QueryPlan{}, ErrInvalidArgument
	}
	if _, exists := a.plans[planID]; exists {
		return QueryPlan{}, ErrDuplicatePlan
	}
	if len(tenants) == 0 {
		return QueryPlan{}, ErrEmptyTenantSet
	}
	if from >= to || credentialVersion < 0 {
		return QueryPlan{}, ErrInvalidArgument
	}

	requested := make([]string, 0, len(tenants))
	seen := make(map[string]struct{}, len(tenants))
	for _, tenant := range tenants {
		if tenant == "" {
			return QueryPlan{}, ErrInvalidArgument
		}
		if _, ok := seen[tenant]; ok {
			continue
		}
		seen[tenant] = struct{}{}
		requested = append(requested, tenant)
	}
	if len(requested) > a.maxTenants {
		return QueryPlan{}, ErrTenantLimitExceeded
	}

	p := &planState{
		plan: QueryPlan{
			PlanID:            planID,
			From:              from,
			To:                to,
			CredentialVersion: credentialVersion,
			Status:            PlanStatusAccepted,
		},
		requested: append([]string(nil), requested...),
		scopes:    make(map[string]string, len(requested)),
		byTenant:  make(map[string]*partitionState),
	}

	for _, tenant := range requested {
		version, granted := a.grants[tenant]
		switch {
		case !granted:
			p.scopes[tenant] = ScopeNoGrant
			p.partial = true
		case version != credentialVersion:
			p.scopes[tenant] = ScopeCredentialMismatch
			p.partial = true
		default:
			p.scopes[tenant] = ScopeInScope
			p.plan.Tenants = append(p.plan.Tenants, tenant)
			part := &partitionState{
				result: PartitionResult{
					Tenant: tenant,
					Status: PartitionPending,
				},
			}
			p.partitions = append(p.partitions, part)
			p.byTenant[tenant] = part
		}
	}

	a.plans[planID] = p
	return clonePlan(p.plan), nil
}

// RunPartition evaluates one tenant partition of an accepted plan.
func (a *AuditTenantScopeReader) RunPartition(planID, tenant string) (PartitionResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.plans[planID]
	if !ok {
		return PartitionResult{}, ErrUnknownPlan
	}
	part, ok := p.byTenant[tenant]
	if !ok {
		return PartitionResult{}, ErrTenantNotInPlan
	}
	if part.executed {
		return clonePartition(part.result), nil
	}
	if p.canceled || part.result.Status == PartitionCanceled {
		return PartitionResult{}, ErrPlanCanceled
	}

	if reason, failed := a.partitionFailures[tenant]; failed {
		part.result.Status = PartitionGap
		part.result.Reason = reason
		part.result.Entries = nil
		part.executed = true
		return clonePartition(part.result), nil
	}

	entries := make([]ChainEntry, 0)
	for _, entry := range a.chains[tenant] {
		if entry.At >= p.plan.From && entry.At < p.plan.To {
			entry.Tenant = tenant
			entries = append(entries, entry)
		}
	}
	part.result.Status = PartitionOK
	part.result.Entries = entries
	part.result.Reason = ""
	part.executed = true
	return clonePartition(part.result), nil
}

// MergeResults merges executed partitions by chain sequence and records the
// access entries of every queried tenant.
func (a *AuditTenantScopeReader) MergeResults(planID string, at int64) (MergedResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.plans[planID]
	if !ok {
		return MergedResult{}, ErrUnknownPlan
	}
	if p.merged {
		return cloneMerged(p.mergedAt), nil
	}
	if p.canceled {
		return MergedResult{}, ErrPlanCanceled
	}
	for _, part := range p.partitions {
		if !part.executed {
			return MergedResult{}, ErrPartitionsIncomplete
		}
	}

	result := MergedResult{
		PlanID:       planID,
		Completeness: CompletenessComplete,
		Tenants:      append([]string(nil), p.plan.Tenants...),
	}
	if p.partial {
		result.Completeness = CompletenessPartial
	}
	for _, part := range p.partitions {
		switch part.result.Status {
		case PartitionOK:
			result.Entries = append(result.Entries, part.result.Entries...)
		case PartitionGap:
			result.Completeness = CompletenessPartial
			result.Gaps = append(result.Gaps, Gap{
				Tenant: part.result.Tenant,
				Reason: part.result.Reason,
			})
		default:
			result.Completeness = CompletenessPartial
		}
	}
	sort.SliceStable(result.Entries, func(i, j int) bool {
		return result.Entries[i].Seq < result.Entries[j].Seq
	})

	missingAccess := make([]string, 0, len(p.plan.Tenants))
	for _, tenant := range p.plan.Tenants {
		if _, recorded := a.accessIndex[accessKey{planID: planID, tenant: tenant}]; !recorded {
			missingAccess = append(missingAccess, tenant)
		}
	}
	for _, tenant := range missingAccess {
		if reason, failed := a.accessFailures[tenant]; failed {
			return MergedResult{}, fmt.Errorf("%w: tenant %s: %s", ErrAccessRecordFailed, tenant, reason)
		}
	}

	for _, tenant := range missingAccess {
		record := AccessRecord{PlanID: planID, Tenant: tenant, At: at}
		a.accessIndex[accessKey{planID: planID, tenant: tenant}] = record
		a.accessLogs[tenant] = append(a.accessLogs[tenant], record)
	}

	p.merged = true
	p.mergedAt = cloneMerged(result)
	p.plan.Status = PlanStatusMerged
	return cloneMerged(result), nil
}

// ListPartitions returns the per-tenant partition states of a plan.
func (a *AuditTenantScopeReader) ListPartitions(planID string) []PartitionResult {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.plans[planID]
	if !ok {
		return nil
	}
	out := make([]PartitionResult, 0, len(p.partitions))
	for _, part := range p.partitions {
		out = append(out, clonePartition(part.result))
	}
	return out
}

// GetGaps returns the partitions that failed.
func (a *AuditTenantScopeReader) GetGaps(planID string) []Gap {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.plans[planID]
	if !ok {
		return nil
	}
	var gaps []Gap
	for _, part := range p.partitions {
		if part.result.Status == PartitionGap {
			gaps = append(gaps, Gap{
				Tenant: part.result.Tenant,
				Reason: part.result.Reason,
			})
		}
	}
	return gaps
}

// RecordAccess appends one access entry for a plan and tenant, at most once.
func (a *AuditTenantScopeReader) RecordAccess(planID, tenant string, at int64) (AccessRecord, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.plans[planID]
	if !ok {
		return AccessRecord{}, ErrUnknownPlan
	}
	if _, inPlan := p.byTenant[tenant]; !inPlan {
		return AccessRecord{}, ErrTenantNotInPlan
	}
	key := accessKey{planID: planID, tenant: tenant}
	if record, exists := a.accessIndex[key]; exists {
		return record, nil
	}
	if p.canceled {
		return AccessRecord{}, ErrPlanCanceled
	}
	if reason, failed := a.accessFailures[tenant]; failed {
		return AccessRecord{}, fmt.Errorf("%w: tenant %s: %s", ErrAccessRecordFailed, tenant, reason)
	}

	record := AccessRecord{PlanID: planID, Tenant: tenant, At: at}
	a.accessIndex[key] = record
	a.accessLogs[tenant] = append(a.accessLogs[tenant], record)
	return record, nil
}

// ExplainScope tells why a tenant is or is not part of a plan.
func (a *AuditTenantScopeReader) ExplainScope(planID, tenant string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.plans[planID]
	if !ok {
		return "", ErrUnknownPlan
	}
	if _, inPlan := p.byTenant[tenant]; inPlan {
		return ScopeInScope, nil
	}
	if scope, requested := p.scopes[tenant]; requested {
		return scope, nil
	}
	return ScopeNotRequested, nil
}

// Cancel stops the partitions of a plan that have not run yet.
func (a *AuditTenantScopeReader) Cancel(planID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, ok := a.plans[planID]
	if !ok {
		return ErrUnknownPlan
	}
	if p.canceled {
		return nil
	}
	p.canceled = true
	if !p.merged {
		p.plan.Status = PlanStatusCanceled
	}
	for _, part := range p.partitions {
		if !part.executed {
			part.result.Status = PartitionCanceled
			part.result.Entries = nil
			part.result.Reason = ""
		}
	}
	return nil
}

// AccessLog returns the access entries appended to a tenant chain.
func (a *AuditTenantScopeReader) AccessLog(tenant string) []AccessRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]AccessRecord(nil), a.accessLogs[tenant]...)
}

func clonePlan(plan QueryPlan) QueryPlan {
	plan.Tenants = append([]string(nil), plan.Tenants...)
	return plan
}

func clonePartition(part PartitionResult) PartitionResult {
	part.Entries = append([]ChainEntry(nil), part.Entries...)
	return part
}

func cloneMerged(result MergedResult) MergedResult {
	result.Tenants = append([]string(nil), result.Tenants...)
	result.Entries = append([]ChainEntry(nil), result.Entries...)
	result.Gaps = append([]Gap(nil), result.Gaps...)
	return result
}
