package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
)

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
	mu        sync.Mutex
	retention map[string]int64
	ranges    map[string]*rangeRecord
	order     []string
	proofs    []ProofEntry
	proofByID map[string]int
	proofByRg map[string]string
}

// rangeRecord is the internal state of one retention range.
type rangeRecord struct {
	rangeID   string
	category  string
	expiresAt int64
	count     int
	digest    string
	purged    bool
	holds     map[string]int64
}

// NewAuditExpiryProver builds a prover with per-category retention periods.
func NewAuditExpiryProver(retention map[string]int64) *AuditExpiryProver {
	copied := make(map[string]int64, len(retention))
	for category, period := range retention {
		copied[category] = period
	}
	return &AuditExpiryProver{
		retention: copied,
		ranges:    make(map[string]*rangeRecord),
		proofByID: make(map[string]int),
		proofByRg: make(map[string]string),
	}
}

// Ingest registers one retention range with its entries.
func (p *AuditExpiryProver) Ingest(rangeID, category string, at int64, entries []AuditEntry) (RetentionRange, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if rangeID == "" {
		return RetentionRange{}, ErrInvalidRange
	}
	period, ok := p.retention[category]
	if !ok {
		return RetentionRange{}, ErrUnknownCategory
	}
	if _, exists := p.ranges[rangeID]; exists {
		return RetentionRange{}, ErrRangeExists
	}
	if len(entries) == 0 {
		return RetentionRange{}, ErrInvalidRange
	}
	if len(entries) > MaxPurgeEntries {
		return RetentionRange{}, ErrRangeTooLarge
	}
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if entry.ID == "" {
			return RetentionRange{}, ErrInvalidRange
		}
		if _, dup := seen[entry.ID]; dup {
			return RetentionRange{}, ErrInvalidRange
		}
		seen[entry.ID] = struct{}{}
	}

	rec := &rangeRecord{
		rangeID:   rangeID,
		category:  category,
		expiresAt: at + period,
		count:     len(entries),
		digest:    digestEntries(entries),
		holds:     make(map[string]int64),
	}
	p.ranges[rangeID] = rec
	p.order = append(p.order, rangeID)
	return p.snapshot(rec), nil
}

// PlanExpiry lists due ranges that can be deleted right now.
func (p *AuditExpiryProver) PlanExpiry(now int64) ([]RetentionRange, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var out []RetentionRange
	for _, rangeID := range p.order {
		rec := p.ranges[rangeID]
		if rec.expiresAt > now || rec.purged || len(rec.holds) > 0 {
			continue
		}
		out = append(out, p.snapshot(rec))
	}
	return out, nil
}

// ListExpired lists every due range, including delayed and purged ones.
func (p *AuditExpiryProver) ListExpired(now int64) ([]RetentionRange, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var out []RetentionRange
	for _, rangeID := range p.order {
		rec := p.ranges[rangeID]
		if rec.expiresAt > now {
			continue
		}
		out = append(out, p.snapshot(rec))
	}
	return out, nil
}

// HoldRange registers a legal or export hold over one range.
func (p *AuditExpiryProver) HoldRange(rangeID, holdID string, until int64) (RetentionRange, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	rec, ok := p.ranges[rangeID]
	if !ok {
		return RetentionRange{}, ErrRangeNotFound
	}
	if holdID == "" {
		return RetentionRange{}, ErrInvalidHold
	}
	if rec.purged {
		return RetentionRange{}, ErrInvalidRange
	}
	if _, exists := rec.holds[holdID]; exists {
		return RetentionRange{}, ErrHoldExists
	}
	rec.holds[holdID] = until
	return p.snapshot(rec), nil
}

// ReleaseHold releases one hold and returns the range.
func (p *AuditExpiryProver) ReleaseHold(rangeID, holdID string) (RetentionRange, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	rec, ok := p.ranges[rangeID]
	if !ok {
		return RetentionRange{}, ErrRangeNotFound
	}
	if _, exists := rec.holds[holdID]; !exists {
		return RetentionRange{}, ErrHoldNotFound
	}
	delete(rec.holds, holdID)
	return p.snapshot(rec), nil
}

// ComputeDigest reports the entry count and content digest of a range.
func (p *AuditExpiryProver) ComputeDigest(rangeID string) (DigestInfo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	rec, ok := p.ranges[rangeID]
	if !ok {
		return DigestInfo{}, ErrRangeNotFound
	}
	return DigestInfo{RangeID: rec.rangeID, Count: rec.count, Digest: rec.digest}, nil
}

// AppendProof writes the deletion proof before any entry is removed.
func (p *AuditExpiryProver) AppendProof(rangeID string, at int64) (ProofEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	rec, ok := p.ranges[rangeID]
	if !ok {
		return ProofEntry{}, ErrRangeNotFound
	}
	if proofID, exists := p.proofByRg[rangeID]; exists {
		return p.proofs[p.proofByID[proofID]], nil
	}
	if at < rec.expiresAt {
		return ProofEntry{}, ErrNotDue
	}

	prevDigest := ""
	if len(p.proofs) > 0 {
		prevDigest = p.proofs[len(p.proofs)-1].ChainDigest
	}
	proof := ProofEntry{
		ProofID:    fmt.Sprintf("proof-%d-%s", len(p.proofs)+1, rec.rangeID),
		RangeID:    rec.rangeID,
		Category:   rec.category,
		Count:      rec.count,
		Digest:     rec.digest,
		DeletedAt:  at,
		PrevDigest: prevDigest,
	}
	proof.ChainDigest = chainDigest(proof)

	p.proofByID[proof.ProofID] = len(p.proofs)
	p.proofByRg[rec.rangeID] = proof.ProofID
	p.proofs = append(p.proofs, proof)
	return proof, nil
}

// PurgeRange removes the entries of a proven, unheld, due range.
func (p *AuditExpiryProver) PurgeRange(rangeID string, at int64) (PurgeResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	rec, ok := p.ranges[rangeID]
	if !ok {
		return PurgeResult{}, ErrRangeNotFound
	}
	proofID, proven := p.proofByRg[rangeID]
	if rec.purged {
		return PurgeResult{
			ProofID:       proofID,
			RangeID:       rec.rangeID,
			Count:         rec.count,
			AlreadyPurged: true,
		}, nil
	}
	if len(rec.holds) > 0 {
		return PurgeResult{}, ErrRangeHeld
	}
	if !proven {
		return PurgeResult{}, ErrNoProof
	}
	if at < rec.expiresAt {
		return PurgeResult{}, ErrNotDue
	}

	rec.purged = true
	return PurgeResult{
		ProofID: proofID,
		RangeID: rec.rangeID,
		Count:   rec.count,
	}, nil
}

// VerifyProof verifies one proof and its chain position.
func (p *AuditExpiryProver) VerifyProof(proofID string) (VerifyResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	idx, ok := p.proofByID[proofID]
	if !ok {
		return VerifyResult{}, ErrProofNotFound
	}
	proof := p.proofs[idx]

	chainValid := proof.ChainDigest != "" && chainDigest(proof) == proof.ChainDigest
	if idx == 0 {
		chainValid = chainValid && proof.PrevDigest == ""
	} else {
		chainValid = chainValid && proof.PrevDigest == p.proofs[idx-1].ChainDigest
	}

	return VerifyResult{
		ProofID:    proof.ProofID,
		RangeID:    proof.RangeID,
		Count:      proof.Count,
		Digest:     proof.Digest,
		ChainValid: chainValid,
	}, nil
}

// Proofs lists the deletion proofs in chain order.
func (p *AuditExpiryProver) Proofs() []ProofEntry {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := make([]ProofEntry, len(p.proofs))
	copy(out, p.proofs)
	return out
}

// snapshot converts internal state into the public view of a range.
func (p *AuditExpiryProver) snapshot(rec *rangeRecord) RetentionRange {
	state := RangeStateLive
	switch {
	case rec.purged:
		state = RangeStatePurged
	case len(rec.holds) > 0:
		state = RangeStateDelayed
	}
	return RetentionRange{
		RangeID:   rec.rangeID,
		Category:  rec.category,
		ExpiresAt: rec.expiresAt,
		State:     state,
		Count:     rec.count,
		Held:      len(rec.holds) > 0,
	}
}

// digestEntries hashes the ordered entry contents of one range.
func digestEntries(entries []AuditEntry) string {
	ids := make([]string, 0, len(entries))
	byID := make(map[string]string, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
		byID[entry.ID] = entry.Payload
	}
	sort.Strings(ids)

	h := sha256.New()
	for _, id := range ids {
		h.Write([]byte(id))
		h.Write([]byte{0})
		h.Write([]byte(byID[id]))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// chainDigest binds one proof to its predecessor in the chain.
func chainDigest(proof ProofEntry) string {
	h := sha256.New()
	h.Write([]byte(proof.PrevDigest))
	h.Write([]byte{0})
	h.Write([]byte(proof.ProofID))
	h.Write([]byte{0})
	h.Write([]byte(proof.RangeID))
	h.Write([]byte{0})
	h.Write([]byte(proof.Category))
	h.Write([]byte{0})
	h.Write([]byte(fmt.Sprintf("%d", proof.Count)))
	h.Write([]byte{0})
	h.Write([]byte(proof.Digest))
	h.Write([]byte{0})
	h.Write([]byte(fmt.Sprintf("%d", proof.DeletedAt)))
	return hex.EncodeToString(h.Sum(nil))
}
