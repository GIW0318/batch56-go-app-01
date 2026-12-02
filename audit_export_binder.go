package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidExportID = errors.New("invalid export id")
	ErrInvalidTenant   = errors.New("invalid tenant")
	ErrInvalidPayload  = errors.New("invalid payload")
	ErrNoTenants       = errors.New("no tenants requested")
	ErrDuplicateTenant = errors.New("duplicate tenant")
	ErrUnknownTenant   = errors.New("unknown tenant")
	ErrExportExists    = errors.New("export already started")
	ErrExportNotFound  = errors.New("export not found")
	ErrExportClosed    = errors.New("export is sealed or cancelled")
	ErrEntryLimit      = errors.New("pinned entry count exceeds the limit")
	ErrPageLimit       = errors.New("page count exceeds the limit")
	ErrNoMorePages     = errors.New("no more pages in the pinned range")
	ErrPageNotFound    = errors.New("page not found")
	ErrInvalidReason   = errors.New("invalidation reason is empty")
	ErrChainDiverged   = errors.New("chain head does not match the pinned manifest")
)

const (
	ExportPaging    = "paging"
	ExportSealed    = "sealed"
	ExportCancelled = "cancelled"

	PageTaken  = "taken"
	PageVoided = "voided"
)

// Entry is one audit record on one tenant chain.
type Entry struct {
	Tenant  string
	ID      string
	Payload string
}

// Manifest pins the tenant chain heads of one export at acceptance time.
type Manifest struct {
	ExportID     string
	TenantHeads  map[string]string
	Pages        int
	TotalEntries int64
	Sealed       bool
	State        string
	MaxPages     int
	MaxEntries   int
}

// Page is one delivered slice of the pinned range.
type Page struct {
	ExportID   string
	No         int
	Entries    []Entry
	TailDigest string
	Cumulative int64
	Status     string
	Reason     string
}

// AuditExportBinder delivers a page-addressable export over pinned chain heads.
type AuditExportBinder struct {
}

// NewAuditExportBinder builds a binder with page, entry and page-size limits.
func NewAuditExportBinder(maxPages, maxEntries, pageSize int) *AuditExportBinder {
	return &AuditExportBinder{}
}

// AppendEntry appends one record to a tenant chain and returns it.
func (b *AuditExportBinder) AppendEntry(tenant, payload string) (Entry, error) {
	return Entry{}, errNotImplemented
}

// ChainHead returns the current head of one tenant chain.
func (b *AuditExportBinder) ChainHead(tenant string) string {
	return ""
}

// StartExport pins the current tenant heads and the entry count.
func (b *AuditExportBinder) StartExport(exportID string, tenants []string) (Manifest, error) {
	return Manifest{}, errNotImplemented
}

// NextPage delivers the next page of the pinned range.
func (b *AuditExportBinder) NextPage(exportID string) (Page, error) {
	return Page{}, errNotImplemented
}

// Resume continues an export when the caller presents the pinned chain heads.
func (b *AuditExportBinder) Resume(exportID string, heads map[string]string) (Manifest, error) {
	return Manifest{}, errNotImplemented
}

// InvalidatePage voids the latest page and rewinds the page cursor to it.
func (b *AuditExportBinder) InvalidatePage(exportID string, pageNo int, reason string) (Page, error) {
	return Page{}, errNotImplemented
}

// SealManifest freezes the export and forbids any further pages.
func (b *AuditExportBinder) SealManifest(exportID string) (Manifest, error) {
	return Manifest{}, errNotImplemented
}

// GetManifest returns a copy of the export manifest.
func (b *AuditExportBinder) GetManifest(exportID string) (Manifest, error) {
	return Manifest{}, errNotImplemented
}

// ListPages lists every page of an export in delivery order.
func (b *AuditExportBinder) ListPages(exportID string) []Page {
	return nil
}

// CancelExport terminates an unsealed export.
func (b *AuditExportBinder) CancelExport(exportID string) error {
	return errNotImplemented
}

// ExportState returns the state of one export.
func (b *AuditExportBinder) ExportState(exportID string) string {
	return ""
}
