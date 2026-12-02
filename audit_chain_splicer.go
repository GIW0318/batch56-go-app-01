package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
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

const (
	snapshotMagic   = "gsb/batch56-go-app-audit-01:AuditChainSplicer:snapshot"
	snapshotVersion = 1
)

// chainNode is one committed node of a tenant chain. An ordinary node spans
// its single Seq; a break node spans its declared [FromSeq, ToSeq] interval.
type chainNode struct {
	entry    AuditEntry
	isBreak  bool
	breakRef BreakRange
}

// tenantState holds everything that belongs to one tenant chain.
type tenantState struct {
	id            string
	chain         []chainNode
	headDigest    string
	pending       []AuditEntry
	pendingByPrev map[string][]int64
	bySeq         map[int64]AuditEntry
	breaks        []BreakRange
	markerCounter int64
}

// AuditChainSplicer keeps one hash chain per tenant, holds out-of-order
// entries in a pending area and records break markers for gaps that cannot
// be filled.
//
// A single mutex guards every tenant's state. Break marker creation, break
// list registration and head advancement happen inside one critical section,
// so concurrent VerifyRange/Head/Snapshot readers never observe a
// half-updated chain head together with its break list.
type AuditChainSplicer struct {
	mu         sync.Mutex
	maxPending int
	tenants    map[string]*tenantState
}

// NewAuditChainSplicer creates a splicer with a bounded pending area.
func NewAuditChainSplicer(maxPending int) *AuditChainSplicer {
	if maxPending < 0 {
		maxPending = 0
	}
	return &AuditChainSplicer{
		maxPending: maxPending,
		tenants:    make(map[string]*tenantState),
	}
}

func validateArrival(tenantID string, seq int64, digest string) error {
	if tenantID == "" {
		return fmt.Errorf("%w: tenant id is empty", ErrInvalidTenant)
	}
	if digest == "" {
		return fmt.Errorf("%w: tenant=%s seq=%d", ErrDigestRequired, tenantID, seq)
	}
	if seq <= 0 {
		return fmt.Errorf("%w: tenant=%s seq=%d", ErrInvalidSeq, tenantID, seq)
	}
	return nil
}

func validateRange(fromSeq, toSeq int64) error {
	if fromSeq <= 0 || toSeq < fromSeq {
		return fmt.Errorf("%w: from=%d to=%d", ErrInvalidRange, fromSeq, toSeq)
	}
	return nil
}

func (a *AuditChainSplicer) ensureTenantLocked(tenantID string) *tenantState {
	tenant, ok := a.tenants[tenantID]
	if !ok {
		tenant = &tenantState{
			id:            tenantID,
			pendingByPrev: make(map[string][]int64),
			bySeq:         make(map[int64]AuditEntry),
		}
		a.tenants[tenantID] = tenant
	}
	return tenant
}

func (t *tenantState) breakCovers(seq int64) bool {
	for _, br := range t.breaks {
		if seq >= br.FromSeq && seq <= br.ToSeq {
			return true
		}
	}
	return false
}

// removePendingLocked drops the pending entry with the given sequence from
// both the arrival-order slice and the predecessor index. The caller holds
// the splicer mutex.
func (a *AuditChainSplicer) removePendingLocked(tenant *tenantState, seq int64) {
	index := -1
	for i := range tenant.pending {
		if tenant.pending[i].Seq == seq {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	removed := tenant.pending[index]
	tenant.pending = append(tenant.pending[:index], tenant.pending[index+1:]...)

	indexed := tenant.pendingByPrev[removed.PrevDigest]
	kept := make([]int64, 0, len(indexed))
	for _, indexedSeq := range indexed {
		if indexedSeq != seq {
			kept = append(kept, indexedSeq)
		}
	}
	if len(kept) == 0 {
		delete(tenant.pendingByPrev, removed.PrevDigest)
	} else {
		tenant.pendingByPrev[removed.PrevDigest] = kept
	}
}

// writeBreakLocked appends one break marker at the chain tail, registers the
// break interval and advances the chain head. All three mutations are
// committed in the caller's critical section, so the marker and the new head
// become visible atomically together with the break list.
func (a *AuditChainSplicer) writeBreakLocked(tenant *tenantState, fromSeq, toSeq int64, reason string) AuditEntry {
	tenant.markerCounter++
	seed := fmt.Sprintf("break|%s|%d|%d|%s|%d|%s",
		tenant.id, fromSeq, toSeq, reason, tenant.markerCounter, tenant.headDigest)
	sum := sha256.Sum256([]byte(seed))
	markerDigest := "brk" + hex.EncodeToString(sum[:])[:16]

	marker := AuditEntry{
		TenantID:   tenant.id,
		Seq:        fromSeq,
		Digest:     markerDigest,
		PrevDigest: tenant.headDigest,
		State:      StateBreak,
		Reason:     reason,
	}

	// Commit order inside the lock: chain node -> break range -> head. The
	// head assignment is the linearization point: every reader holding the
	// mutex observes the marker and the break list whenever it observes the
	// new head.
	tenant.chain = append(tenant.chain, chainNode{
		entry:    marker,
		isBreak:  true,
		breakRef: BreakRange{FromSeq: fromSeq, ToSeq: toSeq},
	})
	tenant.breaks = append(tenant.breaks, BreakRange{FromSeq: fromSeq, ToSeq: toSeq})
	tenant.headDigest = markerDigest

	// Hanging records whose sequence belongs to the now-declared gap are
	// superseded by the single remedy marker. Their re-arrival is rejected by
	// the break-coverage check in appendLocked.
	purged := make([]int64, 0)
	for _, pending := range tenant.pending {
		if pending.Seq >= fromSeq && pending.Seq <= toSeq {
			purged = append(purged, pending.Seq)
		}
	}
	for _, seq := range purged {
		a.removePendingLocked(tenant, seq)
	}

	return marker
}

// appendLocked is the shared arrival pipeline. linkHead is the digest that the
// entry's PrevDigest must equal for a direct chain commit: a single Append
// passes the live head, while AppendBatch passes the head captured at batch
// start so links formed inside one batch are resolved by AttachPending.
func (a *AuditChainSplicer) appendLocked(tenant *tenantState, seq int64, digest, prevDigest, payload string, linkHead string) (AuditEntry, error) {
	if tenant.breakCovers(seq) {
		return AuditEntry{}, fmt.Errorf("%w: tenant=%s seq=%d covered by a break marker", ErrSeqBehindBreak, tenant.id, seq)
	}
	if existing, ok := tenant.bySeq[seq]; ok {
		return existing, nil
	}

	entry := AuditEntry{
		TenantID:   tenant.id,
		Seq:        seq,
		Digest:     digest,
		PrevDigest: prevDigest,
		Payload:    payload,
	}

	if prevDigest == linkHead {
		entry.State = StateAppended
		tenant.chain = append(tenant.chain, chainNode{entry: entry})
		tenant.headDigest = digest
		tenant.bySeq[seq] = entry
		return entry, nil
	}

	entry.State = StatePending
	tenant.pending = append(tenant.pending, entry)
	tenant.pendingByPrev[prevDigest] = append(tenant.pendingByPrev[prevDigest], seq)
	tenant.bySeq[seq] = entry

	// Bound the pending area. When the cap is exceeded the oldest arrival
	// (front of the arrival-order slice, never the smallest sequence) is
	// converted into a break marker. Nothing is silently discarded.
	for len(tenant.pending) > a.maxPending {
		oldest := tenant.pending[0]
		a.removePendingLocked(tenant, oldest.Seq)
		reason := fmt.Sprintf("pending area bound of %d entries exceeded; oldest arrival seq %d converted to break",
			a.maxPending, oldest.Seq)
		a.writeBreakLocked(tenant, oldest.Seq, oldest.Seq, reason)
	}

	return entry, nil
}

// Append records one arriving audit entry.
func (a *AuditChainSplicer) Append(tenantID string, seq int64, digest, prevDigest, payload string) (AuditEntry, error) {
	if err := validateArrival(tenantID, seq, digest); err != nil {
		return AuditEntry{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	tenant := a.ensureTenantLocked(tenantID)
	return a.appendLocked(tenant, seq, digest, prevDigest, payload, tenant.headDigest)
}

// AppendBatch records a batch in arrival order. Direct chain admission is
// judged against the head committed before the batch; entries that only link
// to another entry inside the same batch stay pending and are spliced by
// AttachPending in sequence order.
func (a *AuditChainSplicer) AppendBatch(tenantID string, entries []EntryInput) ([]AuditEntry, error) {
	if tenantID == "" {
		return nil, fmt.Errorf("%w: tenant id is empty", ErrInvalidTenant)
	}
	for _, input := range entries {
		if input.Digest == "" {
			return nil, fmt.Errorf("%w: tenant=%s seq=%d", ErrDigestRequired, tenantID, input.Seq)
		}
		if input.Seq <= 0 {
			return nil, fmt.Errorf("%w: tenant=%s seq=%d", ErrInvalidSeq, tenantID, input.Seq)
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	tenant := a.ensureTenantLocked(tenantID)
	batchHead := tenant.headDigest

	results := make([]AuditEntry, 0, len(entries))
	for _, input := range entries {
		entry, err := a.appendLocked(tenant, input.Seq, input.Digest, input.PrevDigest, input.Payload, batchHead)
		if err != nil {
			return results, err
		}
		results = append(results, entry)
	}
	return results, nil
}

// AttachPending splices pending entries onto the chain in sequence order.
// Each round picks the linkable pending entry with the smallest sequence,
// commits it at the chain tail and repeats, so one call can advance through
// multiple linked levels.
func (a *AuditChainSplicer) AttachPending(tenantID string) (int, error) {
	if tenantID == "" {
		return 0, fmt.Errorf("%w: tenant id is empty", ErrInvalidTenant)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	tenant, ok := a.tenants[tenantID]
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrTenantNotFound, tenantID)
	}

	spliced := 0
	for {
		// Resolve candidates through the predecessor-digest index of the
		// current head; when several are linkable, splice the smallest seq.
		candidateSeqs := tenant.pendingByPrev[tenant.headDigest]
		if len(candidateSeqs) == 0 {
			break
		}
		pickSeq := candidateSeqs[0]
		for _, seq := range candidateSeqs[1:] {
			if seq < pickSeq {
				pickSeq = seq
			}
		}
		chosen := tenant.bySeq[pickSeq]
		a.removePendingLocked(tenant, pickSeq)

		promoted := chosen
		promoted.State = StateSpliced
		tenant.chain = append(tenant.chain, chainNode{entry: promoted})
		tenant.headDigest = promoted.Digest
		tenant.bySeq[promoted.Seq] = promoted
		spliced++
	}
	return spliced, nil
}

// FillGap declares a missing sequence interval as unfillable and appends a
// break marker for it at the chain tail. It returns the number of sequence
// positions covered by the interval.
func (a *AuditChainSplicer) FillGap(tenantID string, fromSeq, toSeq int64) (int, error) {
	if tenantID == "" {
		return 0, fmt.Errorf("%w: tenant id is empty", ErrInvalidTenant)
	}
	if err := validateRange(fromSeq, toSeq); err != nil {
		return 0, err
	}
	covered := int(toSeq - fromSeq + 1)

	a.mu.Lock()
	defer a.mu.Unlock()
	tenant := a.ensureTenantLocked(tenantID)
	reason := fmt.Sprintf("FillGap registered interval %d..%d as unrecoverable", fromSeq, toSeq)
	a.writeBreakLocked(tenant, fromSeq, toSeq, reason)
	return covered, nil
}

// MarkBreak appends a break marker with an explicit reason.
func (a *AuditChainSplicer) MarkBreak(tenantID string, fromSeq, toSeq int64, reason string) (AuditEntry, error) {
	if tenantID == "" {
		return AuditEntry{}, fmt.Errorf("%w: tenant id is empty", ErrInvalidTenant)
	}
	if err := validateRange(fromSeq, toSeq); err != nil {
		return AuditEntry{}, err
	}
	if reason == "" {
		return AuditEntry{}, fmt.Errorf("%w: interval %d..%d", ErrReasonRequired, fromSeq, toSeq)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	tenant := a.ensureTenantLocked(tenantID)
	return a.writeBreakLocked(tenant, fromSeq, toSeq, reason), nil
}

// nodeSpan returns the sequence interval occupied by a chain node.
func nodeSpan(node chainNode) (int64, int64) {
	if node.isBreak {
		return node.breakRef.FromSeq, node.breakRef.ToSeq
	}
	return node.entry.Seq, node.entry.Seq
}

// VerifyRange returns the ordinary entry count, the break list and the
// boundary digests of one sequence interval.
func (a *AuditChainSplicer) VerifyRange(tenantID string, fromSeq, toSeq int64) (RangeReport, error) {
	if err := validateRange(fromSeq, toSeq); err != nil {
		return RangeReport{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	tenant, ok := a.tenants[tenantID]
	if !ok {
		return RangeReport{}, fmt.Errorf("%w: %s", ErrTenantNotFound, tenantID)
	}

	report := RangeReport{
		TenantID: tenantID,
		FromSeq:  fromSeq,
		ToSeq:    toSeq,
		Breaks:   make([]BreakRange, 0),
	}

	for _, node := range tenant.chain {
		spanFrom, spanTo := nodeSpan(node)
		overlaps := spanFrom <= toSeq && spanTo >= fromSeq
		if !node.isBreak && node.entry.Seq >= fromSeq && node.entry.Seq <= toSeq {
			report.Count++
		}
		if overlaps {
			if report.FirstDigest == "" {
				report.FirstDigest = node.entry.Digest
			}
			report.LastDigest = node.entry.Digest
		}
	}

	for _, br := range tenant.breaks {
		if br.FromSeq <= toSeq && br.ToSeq >= fromSeq {
			report.Breaks = append(report.Breaks, br)
		}
	}
	return report, nil
}

// Head returns the current chain head digest of a tenant.
func (a *AuditChainSplicer) Head(tenantID string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	tenant, ok := a.tenants[tenantID]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrTenantNotFound, tenantID)
	}
	return tenant.headDigest, nil
}

// ListPending lists the hanging entries of a tenant in sequence order. The
// returned slice is a copy and is sorted by sequence; the internal arrival
// order used for oldest-eviction is never reordered.
func (a *AuditChainSplicer) ListPending(tenantID string) []AuditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	tenant, ok := a.tenants[tenantID]
	if !ok {
		return nil
	}
	pending := make([]AuditEntry, len(tenant.pending))
	copy(pending, tenant.pending)
	sort.SliceStable(pending, func(i, j int) bool {
		return pending[i].Seq < pending[j].Seq
	})
	return pending
}

// snapshotFile is the versioned, JSON-encoded persistence form.
type snapshotFile struct {
	Magic      string                    `json:"magic"`
	Version    int                       `json:"version"`
	MaxPending int                       `json:"max_pending"`
	Tenants    map[string]tenantSnapshot `json:"tenants"`
}

type tenantSnapshot struct {
	Head          string         `json:"head"`
	MarkerCounter int64          `json:"marker_counter"`
	Chain         []nodeSnapshot `json:"chain"`
	Pending       []AuditEntry   `json:"pending"`
	Breaks        []BreakRange   `json:"breaks"`
}

type nodeSnapshot struct {
	Entry   AuditEntry `json:"entry"`
	IsBreak bool       `json:"is_break"`
	FromSeq int64      `json:"from_seq"`
	ToSeq   int64      `json:"to_seq"`
}

// Snapshot serializes all tenant chains, heads, pending areas and break
// intervals.
func (a *AuditChainSplicer) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snapshot := snapshotFile{
		Magic:      snapshotMagic,
		Version:    snapshotVersion,
		MaxPending: a.maxPending,
		Tenants:    make(map[string]tenantSnapshot, len(a.tenants)),
	}
	for tenantID, tenant := range a.tenants {
		tenantSnap := tenantSnapshot{
			Head:          tenant.headDigest,
			MarkerCounter: tenant.markerCounter,
			Pending:       append([]AuditEntry(nil), tenant.pending...),
			Breaks:        append([]BreakRange(nil), tenant.breaks...),
			Chain:         make([]nodeSnapshot, 0, len(tenant.chain)),
		}
		for _, node := range tenant.chain {
			fromSeq, toSeq := nodeSpan(node)
			tenantSnap.Chain = append(tenantSnap.Chain, nodeSnapshot{
				Entry:   node.entry,
				IsBreak: node.isBreak,
				FromSeq: fromSeq,
				ToSeq:   toSeq,
			})
		}
		snapshot.Tenants[tenantID] = tenantSnap
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal snapshot: %v", ErrInvalidSnapshot, err)
	}
	return data, nil
}

// Restore loads all tenant chains, heads, pending areas and break intervals
// from a snapshot, replacing the current state.
func (a *AuditChainSplicer) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot data", ErrInvalidSnapshot)
	}
	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: unmarshal snapshot: %v", ErrInvalidSnapshot, err)
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported magic or version", ErrInvalidSnapshot)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	restored := make(map[string]*tenantState, len(snapshot.Tenants))
	for tenantID, tenantSnap := range snapshot.Tenants {
		tenant := &tenantState{
			id:            tenantID,
			headDigest:    tenantSnap.Head,
			markerCounter: tenantSnap.MarkerCounter,
			pendingByPrev: make(map[string][]int64),
			bySeq:         make(map[int64]AuditEntry),
			breaks:        append([]BreakRange(nil), tenantSnap.Breaks...),
		}
		for _, nodeSnap := range tenantSnap.Chain {
			node := chainNode{entry: nodeSnap.Entry, isBreak: nodeSnap.IsBreak}
			if nodeSnap.IsBreak {
				node.breakRef = BreakRange{FromSeq: nodeSnap.FromSeq, ToSeq: nodeSnap.ToSeq}
			}
			tenant.chain = append(tenant.chain, node)
			if !nodeSnap.IsBreak {
				tenant.bySeq[nodeSnap.Entry.Seq] = nodeSnap.Entry
			}
		}
		for _, entry := range tenantSnap.Pending {
			tenant.pending = append(tenant.pending, entry)
			tenant.pendingByPrev[entry.PrevDigest] = append(tenant.pendingByPrev[entry.PrevDigest], entry.Seq)
			tenant.bySeq[entry.Seq] = entry
		}
		restored[tenantID] = tenant
	}

	a.tenants = restored
	if snapshot.MaxPending > 0 {
		a.maxPending = snapshot.MaxPending
	}
	return nil
}
