package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidEpoch     = errors.New("ingest epoch must not be negative")
	ErrInvalidEntry     = errors.New("tenant and entry id must not be empty")
	ErrInvalidEventTime = errors.New("event time must not be negative")
	ErrEntryExists      = errors.New("entry already exists for this tenant")
	ErrEntryNotFound    = errors.New("entry not found")
	ErrTenantNotFound   = errors.New("tenant not found")
	ErrInvalidRange     = errors.New("range bounds are inverted")
)

// AuditEntry is one operation record that carries both the source event time
// and the ingest time assigned by the ledger.
type AuditEntry struct {
	TenantID  string
	EntryID   string
	EventAt   int64
	IngestAt  int64
	IngestSeq int64
	Payload   string
	Late      bool
}

// WatermarkSnapshot is the exported watermark view of one tenant.
type WatermarkSnapshot struct {
	TenantID   string
	Watermark  int64
	EntryCount int
	Digest     string
	ExportedAt int64
}

// AuditDualClockLedger keeps one ingest-ordered chain per tenant and one event
// watermark per tenant.
type AuditDualClockLedger struct {
	mu          sync.RWMutex
	ingestEpoch int64
	tenants     map[string]*tenantLedger
}

type tenantLedger struct {
	entries    []AuditEntry
	entryIndex map[string]int
	watermark  int64
}

// NewAuditDualClockLedger builds a ledger whose ingest clock starts at the
// given epoch.
func NewAuditDualClockLedger(ingestEpoch int64) (*AuditDualClockLedger, error) {
	if ingestEpoch < 0 {
		return nil, ErrInvalidEpoch
	}
	return &AuditDualClockLedger{
		ingestEpoch: ingestEpoch,
		tenants:     make(map[string]*tenantLedger),
	}, nil
}

// AppendWithEventTime appends one entry with its source event time and assigns
// the next ingest time and sequence.
func (l *AuditDualClockLedger) AppendWithEventTime(tenantID, entryID string, eventAt int64, payload string) (AuditEntry, error) {
	if tenantID == "" || entryID == "" {
		return AuditEntry{}, ErrInvalidEntry
	}
	if eventAt < 0 {
		return AuditEntry{}, ErrInvalidEventTime
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	tl := l.tenants[tenantID]
	if tl == nil {
		tl = &tenantLedger{entryIndex: make(map[string]int)}
		l.tenants[tenantID] = tl
	}
	if _, exists := tl.entryIndex[entryID]; exists {
		return AuditEntry{}, ErrEntryExists
	}

	seq := int64(len(tl.entries)) + 1
	entry := AuditEntry{
		TenantID:  tenantID,
		EntryID:   entryID,
		EventAt:   eventAt,
		IngestAt:  l.ingestEpoch + seq,
		IngestSeq: seq,
		Payload:   payload,
		Late:      eventAt < tl.watermark,
	}
	tl.entries = append(tl.entries, entry)
	tl.entryIndex[entryID] = len(tl.entries) - 1
	return entry, nil
}

// AdvanceWatermark moves the tenant event watermark forward.
func (l *AuditDualClockLedger) AdvanceWatermark(tenantID string, eventAt int64) (int64, error) {
	if tenantID == "" {
		return 0, ErrInvalidEntry
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	tl := l.tenants[tenantID]
	if tl == nil {
		tl = &tenantLedger{entryIndex: make(map[string]int)}
		l.tenants[tenantID] = tl
	}
	if eventAt > tl.watermark {
		tl.watermark = eventAt
	}
	return tl.watermark, nil
}

// GetWatermark reports the current tenant event watermark.
func (l *AuditDualClockLedger) GetWatermark(tenantID string) (int64, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return 0, ErrTenantNotFound
	}
	return tl.watermark, nil
}

// ListLate lists the entries marked late in ingest order.
func (l *AuditDualClockLedger) ListLate(tenantID string) []AuditEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return []AuditEntry{}
	}
	late := make([]AuditEntry, 0)
	for _, entry := range tl.entries {
		if entry.Late {
			late = append(late, entry)
		}
	}
	return late
}

// QueryByEventRange returns entries inside an event-time range.
func (l *AuditDualClockLedger) QueryByEventRange(tenantID string, from, to int64) ([]AuditEntry, error) {
	if from > to {
		return nil, ErrInvalidRange
	}

	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return []AuditEntry{}, nil
	}
	matched := make([]AuditEntry, 0)
	for _, entry := range tl.entries {
		if entry.EventAt >= from && entry.EventAt <= to {
			matched = append(matched, entry)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].EventAt != matched[j].EventAt {
			return matched[i].EventAt < matched[j].EventAt
		}
		return matched[i].IngestSeq < matched[j].IngestSeq
	})
	return matched, nil
}

// QueryByIngestRange returns entries inside an ingest sequence range.
func (l *AuditDualClockLedger) QueryByIngestRange(tenantID string, fromSeq, toSeq int64) ([]AuditEntry, error) {
	if fromSeq > toSeq {
		return nil, ErrInvalidRange
	}

	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return []AuditEntry{}, nil
	}
	matched := make([]AuditEntry, 0)
	for _, entry := range tl.entries {
		if entry.IngestSeq >= fromSeq && entry.IngestSeq <= toSeq {
			matched = append(matched, entry)
		}
	}
	return matched, nil
}

// ReclassifyLate rewrites the late mark of one entry.
func (l *AuditDualClockLedger) ReclassifyLate(tenantID, entryID string, late bool) (AuditEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return AuditEntry{}, ErrEntryNotFound
	}
	idx, ok := tl.entryIndex[entryID]
	if !ok {
		return AuditEntry{}, ErrEntryNotFound
	}
	tl.entries[idx].Late = late
	return tl.entries[idx], nil
}

// ChainDigest returns the digest of the ingest-ordered chain of one tenant.
func (l *AuditDualClockLedger) ChainDigest(tenantID string) (string, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return "", ErrTenantNotFound
	}
	return computeChainDigest(tl.entries), nil
}

// SnapshotWatermark exports the watermark view of one tenant.
func (l *AuditDualClockLedger) SnapshotWatermark(tenantID string, at int64) (WatermarkSnapshot, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return WatermarkSnapshot{}, ErrTenantNotFound
	}
	return WatermarkSnapshot{
		TenantID:   tenantID,
		Watermark:  tl.watermark,
		EntryCount: len(tl.entries),
		Digest:     computeChainDigest(tl.entries),
		ExportedAt: at,
	}, nil
}

// Entries lists the tenant chain in ingest order.
func (l *AuditDualClockLedger) Entries(tenantID string) []AuditEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return []AuditEntry{}
	}
	return append([]AuditEntry(nil), tl.entries...)
}

// EntryOf returns one entry of a tenant.
func (l *AuditDualClockLedger) EntryOf(tenantID, entryID string) (AuditEntry, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return AuditEntry{}, ErrEntryNotFound
	}
	idx, ok := tl.entryIndex[entryID]
	if !ok {
		return AuditEntry{}, ErrEntryNotFound
	}
	return tl.entries[idx], nil
}

// Count reports how many entries a tenant has.
func (l *AuditDualClockLedger) Count(tenantID string) (int, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return 0, ErrTenantNotFound
	}
	return len(tl.entries), nil
}

// CountLate reports how many entries of a tenant are marked late.
func (l *AuditDualClockLedger) CountLate(tenantID string) (int, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	tl, ok := l.tenants[tenantID]
	if !ok {
		return 0, ErrTenantNotFound
	}
	count := 0
	for _, entry := range tl.entries {
		if entry.Late {
			count++
		}
	}
	return count, nil
}

// computeChainDigest hashes only the immutable chain facts: ingest sequence,
// ingest time, source event time, ids and payload. The late mark is excluded,
// so ReclassifyLate cannot change the digest.
func computeChainDigest(entries []AuditEntry) string {
	hasher := sha256.New()
	var length [8]byte
	writeString := func(value string) {
		binary.BigEndian.PutUint64(length[:], uint64(len(value)))
		hasher.Write(length[:])
		hasher.Write([]byte(value))
	}
	writeInt64 := func(value int64) {
		binary.BigEndian.PutUint64(length[:], uint64(value))
		hasher.Write(length[:])
	}
	for _, entry := range entries {
		writeInt64(entry.IngestSeq)
		writeInt64(entry.IngestAt)
		writeInt64(entry.EventAt)
		writeString(entry.TenantID)
		writeString(entry.EntryID)
		writeString(entry.Payload)
	}
	return hex.EncodeToString(hasher.Sum(nil))
}
