package task

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBillID      = errors.New("invalid bill id")
	ErrInvalidLine        = errors.New("invalid bill line")
	ErrDuplicateLineKey   = errors.New("duplicate bill line key")
	ErrBillNotFound       = errors.New("bill not found")
	ErrVersionNotFound    = errors.New("bill version not found")
	ErrNoChanges          = errors.New("no changed lines")
	ErrDeltaNotFound      = errors.New("delta bill not found")
	ErrInvalidReason      = errors.New("invalid reason code")
	ErrMissingReason      = errors.New("delta line missing reason code")
	ErrDeltaState         = errors.New("delta bill state does not allow this operation")
	ErrInvalidRedrawLimit = errors.New("invalid redraw limit")
	ErrRedrawLimit        = errors.New("redraw limit reached")
	ErrDeltaLineNotFound  = errors.New("delta line not found")
	ErrInvalidVersion     = errors.New("invalid bill version")
)

// Bill version states.
const (
	BillStateSent     = "sent"
	BillStateAdjusted = "adjusted"
)

// Delta bill states.
const (
	DeltaStateDraft     = "draft"
	DeltaStateSent      = "sent"
	DeltaStateConfirmed = "confirmed"
	DeltaStateRejected  = "rejected"
)

// Delta line kinds.
const (
	DeltaKindAdded   = "added"
	DeltaKindRemoved = "removed"
	DeltaKindChanged = "changed"
)

// DefaultRedrawLimit is the default number of delta bills per original bill.
const DefaultRedrawLimit = 3

// BillLine is one keyed line of a bill version.
type BillLine struct {
	LineKey     string
	Description string
	Amount      int64
}

// BillVersion is one immutable snapshot of a bill.
type BillVersion struct {
	BillID  string
	Version int
	Lines   []BillLine
	Total   int64
	State   string
}

// DeltaLine is one added, removed or changed line of a delta bill.
type DeltaLine struct {
	LineKey    string
	Kind       string
	OldAmount  int64
	NewAmount  int64
	ReasonCode string
}

// DeltaBillRecord is one drafted delta bill against a base version.
type DeltaBillRecord struct {
	DeltaID     string
	BillID      string
	BaseVersion int
	Lines       []DeltaLine
	State       string
}

// billStore keeps the append-only versions, the redraw budget and the delta
// ledger of one bill. All fields are guarded by DeltaBill.mu.
type billStore struct {
	versions  []BillVersion
	limit     int
	used      int
	deltaIDs  []string
	firstLine map[string]DeltaLine
}

// DeltaBill owns original bill versions and delta bill records.
type DeltaBill struct {
	mu     sync.Mutex
	bills  map[string]*billStore
	deltas map[string]*DeltaBillRecord
	seq    int
}

// NewDeltaBillBook builds an empty bill book.
func NewDeltaBillBook() *DeltaBill {
	return &DeltaBill{
		bills:  make(map[string]*billStore),
		deltas: make(map[string]*DeltaBillRecord),
	}
}

func cloneBillLines(lines []BillLine) []BillLine {
	if lines == nil {
		return nil
	}
	out := make([]BillLine, len(lines))
	copy(out, lines)
	return out
}

func cloneDeltaLines(lines []DeltaLine) []DeltaLine {
	if lines == nil {
		return nil
	}
	out := make([]DeltaLine, len(lines))
	copy(out, lines)
	return out
}

func (v BillVersion) clone() BillVersion {
	v.Lines = cloneBillLines(v.Lines)
	return v
}

func (r *DeltaBillRecord) clone() DeltaBillRecord {
	return DeltaBillRecord{
		DeltaID:     r.DeltaID,
		BillID:      r.BillID,
		BaseVersion: r.BaseVersion,
		Lines:       cloneDeltaLines(r.Lines),
		State:       r.State,
	}
}

func sumBillLines(lines []BillLine) int64 {
	var total int64
	for _, line := range lines {
		total += line.Amount
	}
	return total
}

func billLineMap(lines []BillLine) map[string]BillLine {
	index := make(map[string]BillLine, len(lines))
	for _, line := range lines {
		index[line.LineKey] = line
	}
	return index
}

func sortedLineKeys(maps ...map[string]BillLine) []string {
	keySet := make(map[string]struct{})
	for _, index := range maps {
		for key := range index {
			keySet[key] = struct{}{}
		}
	}
	keys := make([]string, 0, len(keySet))
	for key := range keySet {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func newDeltaID(seq int) string {
	return "delta-" + strconv.Itoa(seq)
}

// compareLocked computes the sorted changed lines from fromVersion (baseline)
// to toVersion (target). The caller must hold b.mu.
func (b *DeltaBill) compareLocked(store *billStore, fromVersion, toVersion int) ([]DeltaLine, error) {
	versionCount := len(store.versions)
	if fromVersion < 1 || toVersion < 1 || fromVersion > versionCount || toVersion > versionCount {
		return nil, ErrVersionNotFound
	}
	if fromVersion == toVersion {
		return nil, ErrNoChanges
	}
	fromIndex := billLineMap(store.versions[fromVersion-1].Lines)
	toIndex := billLineMap(store.versions[toVersion-1].Lines)
	changes := make([]DeltaLine, 0)
	for _, key := range sortedLineKeys(fromIndex, toIndex) {
		oldLine, inFrom := fromIndex[key]
		newLine, inTo := toIndex[key]
		switch {
		case inFrom && !inTo:
			changes = append(changes, DeltaLine{
				LineKey:    key,
				Kind:       DeltaKindRemoved,
				OldAmount:  oldLine.Amount,
				NewAmount:  0,
				ReasonCode: "",
			})
		case !inFrom && inTo:
			changes = append(changes, DeltaLine{
				LineKey:    key,
				Kind:       DeltaKindAdded,
				OldAmount:  0,
				NewAmount:  newLine.Amount,
				ReasonCode: "",
			})
		case oldLine.Amount != newLine.Amount:
			changes = append(changes, DeltaLine{
				LineKey:    key,
				Kind:       DeltaKindChanged,
				OldAmount:  oldLine.Amount,
				NewAmount:  newLine.Amount,
				ReasonCode: "",
			})
		}
	}
	if len(changes) == 0 {
		return nil, ErrNoChanges
	}
	return changes, nil
}

// RecordBill appends one new sent version of a bill.
func (b *DeltaBill) RecordBill(billID string, lines []BillLine) (BillVersion, error) {
	if billID == "" {
		return BillVersion{}, ErrInvalidBillID
	}
	if len(lines) == 0 {
		return BillVersion{}, ErrInvalidLine
	}
	copiedLines := make([]BillLine, len(lines))
	seenKeys := make(map[string]struct{}, len(lines))
	for index, line := range lines {
		if strings.TrimSpace(line.LineKey) == "" || strings.TrimSpace(line.Description) == "" {
			return BillVersion{}, ErrInvalidLine
		}
		if _, duplicate := seenKeys[line.LineKey]; duplicate {
			return BillVersion{}, ErrDuplicateLineKey
		}
		seenKeys[line.LineKey] = struct{}{}
		copiedLines[index] = line
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok {
		store = &billStore{
			limit:     DefaultRedrawLimit,
			firstLine: make(map[string]DeltaLine),
		}
		b.bills[billID] = store
	}
	version := BillVersion{
		BillID:  billID,
		Version: len(store.versions) + 1,
		Lines:   copiedLines,
		Total:   sumBillLines(copiedLines),
		State:   BillStateSent,
	}
	store.versions = append(store.versions, version)
	return version.clone(), nil
}

// BillAt returns one bill version.
func (b *DeltaBill) BillAt(billID string, version int) (BillVersion, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok || version < 1 || version > len(store.versions) {
		return BillVersion{}, false
	}
	return store.versions[version-1].clone(), true
}

// LatestBill returns the newest version of a bill.
func (b *DeltaBill) LatestBill(billID string) (BillVersion, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok || len(store.versions) == 0 {
		return BillVersion{}, false
	}
	return store.versions[len(store.versions)-1].clone(), true
}

// CompareVersions lists only the changed lines between two versions.
func (b *DeltaBill) CompareVersions(billID string, fromVersion, toVersion int) ([]DeltaLine, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok {
		return nil, ErrBillNotFound
	}
	return b.compareLocked(store, fromVersion, toVersion)
}

// DraftDelta creates one draft delta bill against the previous version.
func (b *DeltaBill) DraftDelta(billID string) (DeltaBillRecord, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok {
		return DeltaBillRecord{}, ErrBillNotFound
	}
	versionCount := len(store.versions)
	if versionCount < 2 {
		return DeltaBillRecord{}, ErrVersionNotFound
	}
	if store.limit-store.used <= 0 {
		return DeltaBillRecord{}, ErrRedrawLimit
	}
	baseVersion := versionCount - 1
	changes, err := b.compareLocked(store, baseVersion, versionCount)
	if err != nil {
		return DeltaBillRecord{}, err
	}

	lines := make([]DeltaLine, 0, len(changes))
	for _, change := range changes {
		line := change
		if first, seen := store.firstLine[line.LineKey]; seen {
			// A recurring key keeps the amounts of its first delta line;
			// later redraws only carry a refreshed reason code.
			line.OldAmount = first.OldAmount
			line.NewAmount = first.NewAmount
		} else {
			store.firstLine[line.LineKey] = line
		}
		lines = append(lines, line)
	}

	b.seq++
	record := &DeltaBillRecord{
		DeltaID:     newDeltaID(b.seq),
		BillID:      billID,
		BaseVersion: baseVersion,
		Lines:       lines,
		State:       DeltaStateDraft,
	}
	b.deltas[record.DeltaID] = record
	store.deltaIDs = append(store.deltaIDs, record.DeltaID)
	store.used++
	return record.clone(), nil
}

// AttachReason sets the reason code of one delta line.
func (b *DeltaBill) AttachReason(deltaID, lineKey, reason string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	record, ok := b.deltas[deltaID]
	if !ok {
		return ErrDeltaNotFound
	}
	if record.State != DeltaStateDraft {
		return ErrDeltaState
	}
	reasonCode := strings.TrimSpace(reason)
	if reasonCode == "" {
		return ErrInvalidReason
	}
	for index := range record.Lines {
		if record.Lines[index].LineKey == lineKey {
			record.Lines[index].ReasonCode = reasonCode
			return nil
		}
	}
	return ErrDeltaLineNotFound
}

// SendDelta freezes one draft delta bill and marks it sent.
func (b *DeltaBill) SendDelta(deltaID string) (DeltaBillRecord, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	record, ok := b.deltas[deltaID]
	if !ok {
		return DeltaBillRecord{}, ErrDeltaNotFound
	}
	if record.State != DeltaStateDraft {
		return DeltaBillRecord{}, ErrDeltaState
	}
	for _, line := range record.Lines {
		if strings.TrimSpace(line.ReasonCode) == "" {
			return DeltaBillRecord{}, ErrMissingReason
		}
	}
	record.State = DeltaStateSent
	return record.clone(), nil
}

// ConfirmDelta marks one sent delta bill as confirmed by the customer.
func (b *DeltaBill) ConfirmDelta(deltaID string) (DeltaBillRecord, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	record, ok := b.deltas[deltaID]
	if !ok {
		return DeltaBillRecord{}, ErrDeltaNotFound
	}
	if record.State != DeltaStateSent {
		return DeltaBillRecord{}, ErrDeltaState
	}
	// Confirmation and marking the referenced base version adjusted happen in
	// the same critical section, so they take effect together.
	record.State = DeltaStateConfirmed
	if store, ok := b.bills[record.BillID]; ok &&
		record.BaseVersion >= 1 && record.BaseVersion <= len(store.versions) {
		store.versions[record.BaseVersion-1].State = BillStateAdjusted
	}
	return record.clone(), nil
}

// RejectDelta marks one sent delta bill as rejected by the customer.
func (b *DeltaBill) RejectDelta(deltaID string) (DeltaBillRecord, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	record, ok := b.deltas[deltaID]
	if !ok {
		return DeltaBillRecord{}, ErrDeltaNotFound
	}
	if record.State != DeltaStateSent {
		return DeltaBillRecord{}, ErrDeltaState
	}
	record.State = DeltaStateRejected
	return record.clone(), nil
}

// MarkOriginalAdjusted marks the newest version of a bill as adjusted.
func (b *DeltaBill) MarkOriginalAdjusted(billID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok || len(store.versions) == 0 {
		return ErrBillNotFound
	}
	store.versions[len(store.versions)-1].State = BillStateAdjusted
	return nil
}

// SetRedrawLimit sets the remaining redraw budget of one bill.
func (b *DeltaBill) SetRedrawLimit(billID string, limit int) error {
	if limit < 0 {
		return ErrInvalidRedrawLimit
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok {
		return ErrBillNotFound
	}
	store.limit = limit
	return nil
}

// RemainingRedraws returns the remaining redraw budget of one bill.
func (b *DeltaBill) RemainingRedraws(billID string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok {
		return 0
	}
	remaining := store.limit - store.used
	if remaining < 0 {
		return 0
	}
	return remaining
}

// Delta returns one delta bill record.
func (b *DeltaBill) Delta(deltaID string) (DeltaBillRecord, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	record, ok := b.deltas[deltaID]
	if !ok {
		return DeltaBillRecord{}, false
	}
	return record.clone(), true
}

// Deltas lists all delta bill records of one bill in creation order.
func (b *DeltaBill) Deltas(billID string) []DeltaBillRecord {
	b.mu.Lock()
	defer b.mu.Unlock()
	store, ok := b.bills[billID]
	if !ok {
		return []DeltaBillRecord{}
	}
	records := make([]DeltaBillRecord, 0, len(store.deltaIDs))
	for _, deltaID := range store.deltaIDs {
		if record, ok := b.deltas[deltaID]; ok {
			records = append(records, record.clone())
		}
	}
	return records
}
