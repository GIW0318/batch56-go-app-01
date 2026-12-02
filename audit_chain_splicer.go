package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidTenant   = errors.New("invalid tenant id")
	ErrInvalidSeq      = errors.New("invalid sequence number")
	ErrDigestRequired  = errors.New("entry digest is required")
	ErrTenantNotFound  = errors.New("tenant chain not found")
	ErrReasonRequired  = errors.New("break reason is required")
	ErrInvalidRange    = errors.New("invalid sequence range")
	ErrSeqOutOfOrder   = errors.New("sequence is out of order for the current chain")
	ErrSeqBehindBreak  = errors.New("sequence is behind the latest break marker")
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Audit entry states.
const (
	StateAppended = "appended"
	StatePending  = "pending"
	StateSpliced  = "spliced"
	StateBreak    = "break"
)

// AuditEntry is one record of a tenant audit chain. Its identity is the
// tenant ID plus the sequence number.
type AuditEntry struct {
	TenantID   string
	Seq        int64
	Digest     string
	PrevDigest string
	Payload    string
	State      string
	Reason     string
}

// EntryInput is one arrival of an audit entry before it is placed on a chain.
type EntryInput struct {
	Seq        int64
	Digest     string
	PrevDigest string
	Payload    string
}

// BreakRange is one broken sequence interval of a tenant chain.
type BreakRange struct {
	FromSeq int64
	ToSeq   int64
}

// RangeReport is the verification view of one sequence interval.
type RangeReport struct {
	TenantID    string
	FromSeq     int64
	ToSeq       int64
	Count       int
	Breaks      []BreakRange
	FirstDigest string
	LastDigest  string
}

// AuditChainSplicer keeps one hash chain per tenant, holds out-of-order
// entries in a pending area and records break markers for gaps that cannot
// be filled.
type AuditChainSplicer struct {
}

// NewAuditChainSplicer creates a splicer with a bounded pending area.
func NewAuditChainSplicer(maxPending int) *AuditChainSplicer {
	return &AuditChainSplicer{}
}

// Append records one arriving audit entry.
func (a *AuditChainSplicer) Append(tenantID string, seq int64, digest, prevDigest, payload string) (AuditEntry, error) {
	return AuditEntry{}, errNotImplemented
}

// AppendBatch records a batch in arrival order.
func (a *AuditChainSplicer) AppendBatch(tenantID string, entries []EntryInput) ([]AuditEntry, error) {
	return nil, errNotImplemented
}

// AttachPending splices pending entries onto the chain in sequence order.
func (a *AuditChainSplicer) AttachPending(tenantID string) (int, error) {
	return 0, errNotImplemented
}

// FillGap declares a missing sequence interval as unfillable and appends a
// break marker for it at the chain tail.
func (a *AuditChainSplicer) FillGap(tenantID string, fromSeq, toSeq int64) (int, error) {
	return 0, errNotImplemented
}

// MarkBreak appends a break marker with an explicit reason.
func (a *AuditChainSplicer) MarkBreak(tenantID string, fromSeq, toSeq int64, reason string) (AuditEntry, error) {
	return AuditEntry{}, errNotImplemented
}

// VerifyRange returns the break list and the boundary digests of one range.
func (a *AuditChainSplicer) VerifyRange(tenantID string, fromSeq, toSeq int64) (RangeReport, error) {
	return RangeReport{}, errNotImplemented
}

// Head returns the current chain head digest of a tenant.
func (a *AuditChainSplicer) Head(tenantID string) (string, error) {
	return "", errNotImplemented
}

// ListPending lists the hanging entries of a tenant in sequence order.
func (a *AuditChainSplicer) ListPending(tenantID string) []AuditEntry {
	return nil
}

// Snapshot serializes all tenant chains and pending areas.
func (a *AuditChainSplicer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads all tenant chains and pending areas from a snapshot.
func (a *AuditChainSplicer) Restore(data []byte) error {
	return errNotImplemented
}
