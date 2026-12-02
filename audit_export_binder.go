package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
)

var (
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

// tenantChain is the append-only hash chain of one tenant.
type tenantChain struct {
	entries []Entry
	head    string
}

// pageRecord keeps a delivered page together with its pinned-range start offset.
type pageRecord struct {
	page  Page
	start int
}

// exportRecord is the frozen acceptance snapshot plus the paging cursor.
type exportRecord struct {
	id          string
	state       string
	tenantOrder []string
	heads       map[string]string
	pinned      []Entry
	cursor      int
	nextPageNo  int
	pages       []*pageRecord
}

// AuditExportBinder delivers a page-addressable export over pinned chain heads.
type AuditExportBinder struct {
	mu         sync.Mutex
	maxPages   int
	maxEntries int
	pageSize   int
	entrySeq   uint64
	tenants    map[string]*tenantChain
	exports    map[string]*exportRecord
}

// NewAuditExportBinder builds a binder with page, entry and page-size limits.
func NewAuditExportBinder(maxPages, maxEntries, pageSize int) *AuditExportBinder {
	if pageSize <= 0 {
		pageSize = 1
	}
	return &AuditExportBinder{
		maxPages:   maxPages,
		maxEntries: maxEntries,
		pageSize:   pageSize,
		tenants:    make(map[string]*tenantChain),
		exports:    make(map[string]*exportRecord),
	}
}

// AppendEntry appends one record to a tenant chain and returns it.
func (b *AuditExportBinder) AppendEntry(tenant, payload string) (Entry, error) {
	if tenant == "" {
		return Entry{}, ErrInvalidTenant
	}
	if payload == "" {
		return Entry{}, ErrInvalidPayload
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.entrySeq++
	entry := Entry{
		Tenant:  tenant,
		ID:      fmt.Sprintf("audit-entry-%d", b.entrySeq),
		Payload: payload,
	}
	chain := b.tenants[tenant]
	if chain == nil {
		chain = &tenantChain{}
		b.tenants[tenant] = chain
	}
	chain.head = advanceChainHead(chain.head, entry)
	chain.entries = append(chain.entries, entry)
	return entry, nil
}

// ChainHead returns the current head of one tenant chain.
func (b *AuditExportBinder) ChainHead(tenant string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if chain := b.tenants[tenant]; chain != nil {
		return chain.head
	}
	return ""
}

// StartExport pins the current tenant heads and the entry count.
func (b *AuditExportBinder) StartExport(exportID string, tenants []string) (Manifest, error) {
	if exportID == "" {
		return Manifest{}, ErrInvalidExportID
	}
	if len(tenants) == 0 {
		return Manifest{}, ErrNoTenants
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if _, exists := b.exports[exportID]; exists {
		return Manifest{}, ErrExportExists
	}

	seen := make(map[string]struct{}, len(tenants))
	heads := make(map[string]string, len(tenants))
	order := make([]string, 0, len(tenants))
	pinned := make([]Entry, 0)

	for _, tenant := range tenants {
		if tenant == "" {
			return Manifest{}, ErrInvalidTenant
		}
		if _, duplicated := seen[tenant]; duplicated {
			return Manifest{}, ErrDuplicateTenant
		}
		chain := b.tenants[tenant]
		if chain == nil {
			return Manifest{}, ErrUnknownTenant
		}
		seen[tenant] = struct{}{}
		order = append(order, tenant)
		heads[tenant] = chain.head
		pinned = append(pinned, chain.entries...)
	}

	if len(pinned) > b.maxEntries {
		return Manifest{}, ErrEntryLimit
	}

	record := &exportRecord{
		id:          exportID,
		state:       ExportPaging,
		tenantOrder: order,
		heads:       heads,
		pinned:      pinned,
		nextPageNo:  1,
		pages:       make([]*pageRecord, 0),
	}
	b.exports[exportID] = record
	return b.manifestSnapshot(record), nil
}

// NextPage delivers the next page of the pinned range.
func (b *AuditExportBinder) NextPage(exportID string) (Page, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return Page{}, ErrExportNotFound
	}
	if record.state != ExportPaging {
		return Page{}, ErrExportClosed
	}
	if record.cursor >= len(record.pinned) {
		return Page{}, ErrNoMorePages
	}
	if len(record.pages) >= b.maxPages {
		return Page{}, ErrPageLimit
	}

	start := record.cursor
	end := start + b.pageSize
	if end > len(record.pinned) {
		end = len(record.pinned)
	}

	entries := make([]Entry, end-start)
	copy(entries, record.pinned[start:end])

	page := Page{
		ExportID:   record.id,
		No:         record.nextPageNo,
		Entries:    entries,
		TailDigest: digestEntryTail(entries[len(entries)-1]),
		Cumulative: int64(end),
		Status:     PageTaken,
	}
	record.nextPageNo++
	record.pages = append(record.pages, &pageRecord{page: page, start: start})
	record.cursor = end

	return clonePage(&page), nil
}

// Resume continues an export when the caller presents the pinned chain heads.
func (b *AuditExportBinder) Resume(exportID string, heads map[string]string) (Manifest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return Manifest{}, ErrExportNotFound
	}
	if record.state != ExportPaging {
		return Manifest{}, ErrExportClosed
	}
	for tenant, pinnedHead := range record.heads {
		if heads[tenant] != pinnedHead {
			return Manifest{}, ErrChainDiverged
		}
	}
	return b.manifestSnapshot(record), nil
}

// InvalidatePage voids the latest page and rewinds the page cursor to it.
func (b *AuditExportBinder) InvalidatePage(exportID string, pageNo int, reason string) (Page, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return Page{}, ErrExportNotFound
	}
	if record.state != ExportPaging {
		return Page{}, ErrExportClosed
	}
	if reason == "" {
		return Page{}, ErrInvalidReason
	}
	if len(record.pages) == 0 {
		return Page{}, ErrPageNotFound
	}

	latest := record.pages[len(record.pages)-1]
	if latest.page.No != pageNo {
		return Page{}, ErrPageNotFound
	}

	latest.page.Status = PageVoided
	latest.page.Reason = reason
	record.cursor = latest.start

	return clonePage(&latest.page), nil
}

// SealManifest freezes the export and forbids any further pages.
func (b *AuditExportBinder) SealManifest(exportID string) (Manifest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return Manifest{}, ErrExportNotFound
	}
	if record.state != ExportPaging {
		return Manifest{}, ErrExportClosed
	}
	record.state = ExportSealed
	return b.manifestSnapshot(record), nil
}

// GetManifest returns a copy of the export manifest.
func (b *AuditExportBinder) GetManifest(exportID string) (Manifest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return Manifest{}, ErrExportNotFound
	}
	return b.manifestSnapshot(record), nil
}

// ListPages lists every page of an export in delivery order.
func (b *AuditExportBinder) ListPages(exportID string) []Page {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return nil
	}
	pages := make([]Page, 0, len(record.pages))
	for _, delivered := range record.pages {
		pages = append(pages, clonePage(&delivered.page))
	}
	return pages
}

// CancelExport terminates an unsealed export.
func (b *AuditExportBinder) CancelExport(exportID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return ErrExportNotFound
	}
	if record.state == ExportSealed {
		return ErrExportClosed
	}
	record.state = ExportCancelled
	return nil
}

// ExportState returns the state of one export.
func (b *AuditExportBinder) ExportState(exportID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.exports[exportID]
	if !ok {
		return ""
	}
	return record.state
}

func (b *AuditExportBinder) manifestSnapshot(record *exportRecord) Manifest {
	heads := make(map[string]string, len(record.heads))
	for tenant, head := range record.heads {
		heads[tenant] = head
	}
	return Manifest{
		ExportID:     record.id,
		TenantHeads:  heads,
		Pages:        len(record.pages),
		TotalEntries: int64(len(record.pinned)),
		Sealed:       record.state == ExportSealed,
		State:        record.state,
		MaxPages:     b.maxPages,
		MaxEntries:   b.maxEntries,
	}
}

func clonePage(page *Page) Page {
	copied := *page
	if page.Entries != nil {
		copied.Entries = append(make([]Entry, 0, len(page.Entries)), page.Entries...)
	}
	return copied
}

func advanceChainHead(previous string, entry Entry) string {
	if previous == "" {
		previous = "audit-export-chain-genesis"
	}
	payload := previous + "|" + entry.Tenant + "|" + entry.ID + "|" + entry.Payload
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func digestEntryTail(last Entry) string {
	sum := sha256.Sum256([]byte("audit-page-tail|" + last.Tenant + "|" + last.ID + "|" + last.Payload))
	return hex.EncodeToString(sum[:])
}
