package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
}

// NewAuditTenantScopeReader creates a reader with a hard cap on the tenants one
// query may name. Values below one are treated as one.
func NewAuditTenantScopeReader(maxTenants int) *AuditTenantScopeReader {
	return &AuditTenantScopeReader{}
}

// GrantAccess records the credential version a caller holds for a tenant.
func (a *AuditTenantScopeReader) GrantAccess(tenant string, credentialVersion int) {
}

// AddChainEntries appends operation records to a tenant chain.
func (a *AuditTenantScopeReader) AddChainEntries(tenant string, entries []ChainEntry) {
}

// FailPartition makes one tenant partition fail with the given reason.
func (a *AuditTenantScopeReader) FailPartition(tenant, reason string) {
}

// FailAccessAppend makes the access chain of one tenant reject appends.
func (a *AuditTenantScopeReader) FailAccessAppend(tenant, reason string) {
}

// PlanQuery pins the tenant set, the time range and the credential version.
func (a *AuditTenantScopeReader) PlanQuery(planID string, tenants []string, from, to int64, credentialVersion int) (QueryPlan, error) {
	return QueryPlan{}, errNotImplemented
}

// RunPartition evaluates one tenant partition of an accepted plan.
func (a *AuditTenantScopeReader) RunPartition(planID, tenant string) (PartitionResult, error) {
	return PartitionResult{}, errNotImplemented
}

// MergeResults merges executed partitions by chain sequence and records the
// access entries of every queried tenant.
func (a *AuditTenantScopeReader) MergeResults(planID string, at int64) (MergedResult, error) {
	return MergedResult{}, errNotImplemented
}

// ListPartitions returns the per-tenant partition states of a plan.
func (a *AuditTenantScopeReader) ListPartitions(planID string) []PartitionResult {
	return nil
}

// GetGaps returns the partitions that failed.
func (a *AuditTenantScopeReader) GetGaps(planID string) []Gap {
	return nil
}

// RecordAccess appends one access entry for a plan and tenant, at most once.
func (a *AuditTenantScopeReader) RecordAccess(planID, tenant string, at int64) (AccessRecord, error) {
	return AccessRecord{}, errNotImplemented
}

// ExplainScope tells why a tenant is or is not part of a plan.
func (a *AuditTenantScopeReader) ExplainScope(planID, tenant string) (string, error) {
	return "", errNotImplemented
}

// Cancel stops the partitions of a plan that have not run yet.
func (a *AuditTenantScopeReader) Cancel(planID string) error {
	return errNotImplemented
}

// AccessLog returns the access entries appended to a tenant chain.
func (a *AuditTenantScopeReader) AccessLog(tenant string) []AccessRecord {
	return nil
}
