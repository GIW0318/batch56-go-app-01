package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewAuditDualClockLedger builds a ledger whose ingest clock starts at the
// given epoch.
func NewAuditDualClockLedger(ingestEpoch int64) (*AuditDualClockLedger, error) {
	return nil, errNotImplemented
}

// AppendWithEventTime appends one entry with its source event time and assigns
// the next ingest time and sequence.
func (l *AuditDualClockLedger) AppendWithEventTime(tenantID, entryID string, eventAt int64, payload string) (AuditEntry, error) {
	return AuditEntry{}, errNotImplemented
}

// AdvanceWatermark moves the tenant event watermark forward.
func (l *AuditDualClockLedger) AdvanceWatermark(tenantID string, eventAt int64) (int64, error) {
	return 0, errNotImplemented
}

// GetWatermark reports the current tenant event watermark.
func (l *AuditDualClockLedger) GetWatermark(tenantID string) (int64, error) {
	return 0, errNotImplemented
}

// ListLate lists the entries marked late in ingest order.
func (l *AuditDualClockLedger) ListLate(tenantID string) []AuditEntry {
	return nil
}

// QueryByEventRange returns entries inside an event-time range.
func (l *AuditDualClockLedger) QueryByEventRange(tenantID string, from, to int64) ([]AuditEntry, error) {
	return nil, errNotImplemented
}

// QueryByIngestRange returns entries inside an ingest sequence range.
func (l *AuditDualClockLedger) QueryByIngestRange(tenantID string, fromSeq, toSeq int64) ([]AuditEntry, error) {
	return nil, errNotImplemented
}

// ReclassifyLate rewrites the late mark of one entry.
func (l *AuditDualClockLedger) ReclassifyLate(tenantID, entryID string, late bool) (AuditEntry, error) {
	return AuditEntry{}, errNotImplemented
}

// ChainDigest returns the digest of the ingest-ordered chain of one tenant.
func (l *AuditDualClockLedger) ChainDigest(tenantID string) (string, error) {
	return "", errNotImplemented
}

// SnapshotWatermark exports the watermark view of one tenant.
func (l *AuditDualClockLedger) SnapshotWatermark(tenantID string, at int64) (WatermarkSnapshot, error) {
	return WatermarkSnapshot{}, errNotImplemented
}

// Entries lists the tenant chain in ingest order.
func (l *AuditDualClockLedger) Entries(tenantID string) []AuditEntry {
	return nil
}

// EntryOf returns one entry of a tenant.
func (l *AuditDualClockLedger) EntryOf(tenantID, entryID string) (AuditEntry, error) {
	return AuditEntry{}, errNotImplemented
}

// Count reports how many entries a tenant has.
func (l *AuditDualClockLedger) Count(tenantID string) (int, error) {
	return 0, errNotImplemented
}

// CountLate reports how many entries of a tenant are marked late.
func (l *AuditDualClockLedger) CountLate(tenantID string) (int, error) {
	return 0, errNotImplemented
}
