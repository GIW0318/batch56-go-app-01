package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidRange    = errors.New("invalid retention range")
	ErrUnknownCategory = errors.New("unknown retention category")
	ErrRangeExists     = errors.New("retention range already registered")
	ErrRangeNotFound   = errors.New("retention range not found")
	ErrRangeTooLarge   = errors.New("retention range exceeds the purge limit")
	ErrNotDue          = errors.New("retention range is not due")
	ErrRangeHeld       = errors.New("retention range is under hold")
	ErrNoProof         = errors.New("retention range has no deletion proof")
	ErrProofNotFound   = errors.New("deletion proof not found")
	ErrInvalidHold     = errors.New("invalid hold request")
	ErrHoldExists      = errors.New("hold already registered")
	ErrHoldNotFound    = errors.New("hold not found")
)

const (
	// MaxPurgeEntries caps how many entries one retention range may hold.
	MaxPurgeEntries = 500

	RangeStateLive    = "live"
	RangeStateDelayed = "delayed"
	RangeStatePurged  = "purged"
)

// AuditEntry is one operation record inside a retention range.
type AuditEntry struct {
	ID      string
	Payload string
}

// RetentionRange is one retention window tracked by the prover.
type RetentionRange struct {
	RangeID   string
	Category  string
	ExpiresAt int64
	State     string
	Count     int
	Held      bool
}

// DigestInfo is the count and content digest of one retention range.
type DigestInfo struct {
	RangeID string
	Count   int
	Digest  string
}

// ProofEntry is the deletion proof written before the entries disappear.
type ProofEntry struct {
	ProofID     string
	RangeID     string
	Category    string
	Count       int
	Digest      string
	DeletedAt   int64
	PrevDigest  string
	ChainDigest string
}

// PurgeResult reports one purge attempt.
type PurgeResult struct {
	ProofID       string
	RangeID       string
	Count         int
	AlreadyPurged bool
}

// VerifyResult reports one proof verification.
type VerifyResult struct {
	ProofID    string
	RangeID    string
	Count      int
	Digest     string
	ChainValid bool
}

// AuditExpiryProver owns retention ranges, holds and deletion proofs.
type AuditExpiryProver struct {
}

// NewAuditExpiryProver builds a prover with per-category retention periods.
func NewAuditExpiryProver(retention map[string]int64) *AuditExpiryProver {
	return &AuditExpiryProver{}
}

// Ingest registers one retention range with its entries.
func (p *AuditExpiryProver) Ingest(rangeID, category string, at int64, entries []AuditEntry) (RetentionRange, error) {
	return RetentionRange{}, errNotImplemented
}

// PlanExpiry lists due ranges that can be deleted right now.
func (p *AuditExpiryProver) PlanExpiry(now int64) ([]RetentionRange, error) {
	return nil, errNotImplemented
}

// ListExpired lists every due range, including delayed and purged ones.
func (p *AuditExpiryProver) ListExpired(now int64) ([]RetentionRange, error) {
	return nil, errNotImplemented
}

// HoldRange registers a legal or export hold over one range.
func (p *AuditExpiryProver) HoldRange(rangeID, holdID string, until int64) (RetentionRange, error) {
	return RetentionRange{}, errNotImplemented
}

// ReleaseHold releases one hold and returns the range.
func (p *AuditExpiryProver) ReleaseHold(rangeID, holdID string) (RetentionRange, error) {
	return RetentionRange{}, errNotImplemented
}

// ComputeDigest reports the entry count and content digest of a range.
func (p *AuditExpiryProver) ComputeDigest(rangeID string) (DigestInfo, error) {
	return DigestInfo{}, errNotImplemented
}

// AppendProof writes the deletion proof before any entry is removed.
func (p *AuditExpiryProver) AppendProof(rangeID string, at int64) (ProofEntry, error) {
	return ProofEntry{}, errNotImplemented
}

// PurgeRange removes the entries of a proven, unheld, due range.
func (p *AuditExpiryProver) PurgeRange(rangeID string, at int64) (PurgeResult, error) {
	return PurgeResult{}, errNotImplemented
}

// VerifyProof verifies one proof and its chain position.
func (p *AuditExpiryProver) VerifyProof(proofID string) (VerifyResult, error) {
	return VerifyResult{}, errNotImplemented
}

// Proofs lists the deletion proofs in chain order.
func (p *AuditExpiryProver) Proofs() []ProofEntry {
	return nil
}
