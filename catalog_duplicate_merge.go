package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidCode       = errors.New("invalid master code")
	ErrCodeExists        = errors.New("master code already registered")
	ErrCodeRetired       = errors.New("master code is retired")
	ErrCodeNotFound      = errors.New("master code not found")
	ErrCandidateNotFound = errors.New("merge candidate not found")
	ErrCandidateState    = errors.New("merge candidate is not in the required state")
	ErrNotStrongKey      = errors.New("candidate does not share an identical strong key")
	ErrNotWeakKey        = errors.New("candidate is not a weak key candidate")
	ErrNotRetired        = errors.New("master code is not a tombstone")
	ErrInvalidMapping    = errors.New("invalid channel mapping")
	ErrInvalidPrice      = errors.New("invalid price point")
)

// Master states.
const (
	MasterActive = "active"
	MasterMerged = "merged"
)

// Candidate strengths.
const (
	CandidateStrong = "strong"
	CandidateWeak   = "weak"
)

// Candidate states.
const (
	CandidateQueued    = "queued"
	CandidateSuggested = "suggested"
	CandidateManual    = "manual"
	CandidateMerged    = "merged"
)

// snapshotVersion is the on-disk JSON schema version.
const snapshotVersion = 1

// Master is one product master record.
type Master struct {
	Code          string
	Brand         string
	Spec          string
	Barcode       string
	Title         string
	Category      string
	State         string
	MergedInto    string
	PendingOrders int
}

// Candidate is one proposed duplicate pair.
type Candidate struct {
	CandidateID string
	CodeA       string
	CodeB       string
	StrongKey   string
	Strength    string
	State       string
	CreatedAt   int64
}

// MergeRecord is one committed merge or manual retirement.
type MergeRecord struct {
	MergeID          string
	MasterCode       string
	RetiredCode      string
	At               int64
	MigratedMappings int
	MigratedPrices   int
}

// ChannelMapping is one channel listing of a master code.
type ChannelMapping struct {
	Code       string
	Channel    string
	ExternalID string
}

// PricePoint is one historical price of a master code.
type PricePoint struct {
	Code   string
	At     int64
	Amount int64
}

// DuplicateMasterMerger keeps product masters, duplicate candidates,
// channel mappings, price history and code tombstones.
type DuplicateMasterMerger struct {
	mu sync.Mutex

	// masters is keyed by every registered code, including merged ones.
	masters map[string]Master
	// tombstones maps a retired code to the code it was committed into.
	tombstones map[string]string

	mappings   []ChannelMapping
	prices     []PricePoint
	candidates []Candidate
	candIndex  map[string]int
	merges     []MergeRecord

	idSeq int64
}

// NewDuplicateMasterMerger creates an empty merger.
func NewDuplicateMasterMerger() *DuplicateMasterMerger {
	return &DuplicateMasterMerger{
		masters:    make(map[string]Master),
		tombstones: make(map[string]string),
		candIndex:  make(map[string]int),
	}
}

// strongKeyValue renders the brand/spec/barcode triple as one comparable key.
// The separator is a NUL byte, which keeps the three components
// unambiguously separated.
func strongKeyValue(brand, spec, barcode string) string {
	return brand + "\x00" + spec + "\x00" + barcode
}

// sameStrongKey is the single strong-key predicate used by both candidate
// proposal and classification: brand, spec and barcode must match as a whole.
// Title and category never participate.
func sameStrongKey(primary, secondary Master) bool {
	return primary.Brand == secondary.Brand &&
		primary.Spec == secondary.Spec &&
		primary.Barcode == secondary.Barcode
}

// nextID allocates an identifier unique within the process and across a
// restored snapshot sequence. Caller must hold m.mu.
func (m *DuplicateMasterMerger) nextID(prefix string) string {
	m.idSeq++
	return fmt.Sprintf("%s-%d", prefix, m.idSeq)
}

// isRetiredLocked reports whether code is a tombstone directly or via a
// merged master record. Caller must hold m.mu.
func (m *DuplicateMasterMerger) isRetiredLocked(code string) bool {
	if _, ok := m.tombstones[code]; ok {
		return true
	}
	if master, ok := m.masters[code]; ok && master.State == MasterMerged {
		return true
	}
	return false
}

// resolveLocked follows tombstone edges to the terminal active master.
// It is read-only and safe for chained tombstones and cycles.
// Caller must hold m.mu.
func (m *DuplicateMasterMerger) resolveLocked(code string) (string, error) {
	current := code
	visited := make(map[string]struct{})
	for {
		if _, seen := visited[current]; seen {
			return "", ErrCodeNotFound
		}
		visited[current] = struct{}{}
		target, retired := m.tombstones[current]
		if !retired {
			if _, ok := m.masters[current]; !ok {
				return "", ErrCodeNotFound
			}
			return current, nil
		}
		current = target
	}
}

// requireActiveLocked returns the master only when it is still a live,
// non-retired master. Caller must hold m.mu.
func (m *DuplicateMasterMerger) requireActiveLocked(code string) (Master, error) {
	master, ok := m.masters[code]
	if !ok {
		return Master{}, ErrCodeNotFound
	}
	if master.State != MasterActive || m.isRetiredLocked(code) {
		return Master{}, ErrCodeRetired
	}
	return master, nil
}

// RegisterMaster registers one active product master.
func (m *DuplicateMasterMerger) RegisterMaster(code, brand, spec, barcode, title, category string) (Master, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if code == "" || brand == "" || spec == "" || barcode == "" {
		return Master{}, ErrInvalidCode
	}
	if m.isRetiredLocked(code) {
		return Master{}, ErrCodeRetired
	}
	if _, exists := m.masters[code]; exists {
		return Master{}, ErrCodeExists
	}

	master := Master{
		Code:     code,
		Brand:    brand,
		Spec:     spec,
		Barcode:  barcode,
		Title:    title,
		Category: category,
		State:    MasterActive,
	}
	m.masters[code] = master
	return master, nil
}

// GetMaster returns one master record, including merged records.
func (m *DuplicateMasterMerger) GetMaster(code string) (Master, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	master, ok := m.masters[code]
	if !ok {
		return Master{}, ErrCodeNotFound
	}
	return master, nil
}

// SetPendingOrders records the number of unfinished channel orders of a
// master.
func (m *DuplicateMasterMerger) SetPendingOrders(code string, count int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	master, ok := m.masters[code]
	if !ok {
		return ErrCodeNotFound
	}
	master.PendingOrders = count
	m.masters[code] = master
	return nil
}

// ProposeCandidate computes the strong key of a pair and queues or suggests
// it. The first code is the primary candidate, the second the secondary.
func (m *DuplicateMasterMerger) ProposeCandidate(codeA, codeB string, at int64) (Candidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	primary, err := m.requireActiveLocked(codeA)
	if err != nil {
		return Candidate{}, err
	}
	secondary, err := m.requireActiveLocked(codeB)
	if err != nil {
		return Candidate{}, err
	}
	if codeA == codeB {
		return Candidate{}, ErrInvalidCode
	}

	candidate := Candidate{
		CandidateID: m.nextID("candidate"),
		CodeA:       codeA,
		CodeB:       codeB,
		StrongKey:   strongKeyValue(primary.Brand, primary.Spec, primary.Barcode),
		CreatedAt:   at,
	}
	if sameStrongKey(primary, secondary) {
		candidate.Strength = CandidateStrong
		candidate.State = CandidateQueued
	} else {
		candidate.Strength = CandidateWeak
		candidate.State = CandidateSuggested
	}

	m.candidates = append(m.candidates, candidate)
	m.candIndex[candidate.CandidateID] = len(m.candidates) - 1
	return candidate, nil
}

// ClassifyStrongKey returns "strong" or "weak" for one candidate using the
// same whole-triple comparison as ProposeCandidate.
func (m *DuplicateMasterMerger) ClassifyStrongKey(candidateID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	index, ok := m.candIndex[candidateID]
	if !ok {
		return "", ErrCandidateNotFound
	}
	candidate := m.candidates[index]
	primary := m.masters[candidate.CodeA]
	secondary := m.masters[candidate.CodeB]
	if sameStrongKey(primary, secondary) {
		return CandidateStrong, nil
	}
	return CandidateWeak, nil
}

// QueueManualReview moves a weak candidate into the manual review list.
func (m *DuplicateMasterMerger) QueueManualReview(candidateID string, at int64) (Candidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	index, ok := m.candIndex[candidateID]
	if !ok {
		return Candidate{}, ErrCandidateNotFound
	}
	candidate := &m.candidates[index]
	if candidate.Strength != CandidateWeak {
		return Candidate{}, ErrNotWeakKey
	}
	candidate.State = CandidateManual
	return *candidate, nil
}

// MergeMaster commits the merge of the secondary master into the primary one.
func (m *DuplicateMasterMerger) MergeMaster(candidateID string, at int64) (MergeRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	index, ok := m.candIndex[candidateID]
	if !ok {
		return MergeRecord{}, ErrCandidateNotFound
	}
	candidate := m.candidates[index]

	primary, ok := m.masters[candidate.CodeA]
	if !ok {
		return MergeRecord{}, ErrCandidateNotFound
	}
	secondary, ok := m.masters[candidate.CodeB]
	if !ok {
		return MergeRecord{}, ErrCandidateNotFound
	}

	// Re-check the strong boundary with the shared predicate: a weak pair can
	// never reach the commit path, regardless of its review state.
	if !sameStrongKey(primary, secondary) {
		return MergeRecord{}, ErrNotStrongKey
	}
	if candidate.State != CandidateQueued {
		return MergeRecord{}, ErrCandidateState
	}
	if primary.State != MasterActive || m.isRetiredLocked(candidate.CodeA) {
		return MergeRecord{}, ErrCandidateState
	}
	if secondary.State != MasterActive || m.isRetiredLocked(candidate.CodeB) {
		return MergeRecord{}, ErrCandidateState
	}

	// Migration and tombstone are one atomic commit under the lock; every
	// validation above completed before any state mutation.
	record := m.commitRetirementLocked(candidate.CodeA, candidate.CodeB, at)
	m.candidates[index].State = CandidateMerged
	return record, nil
}

// MigrateMappings moves mappings still stored under a tombstone code to the
// active master that code resolves to.
func (m *DuplicateMasterMerger) MigrateMappings(retiredCode string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.isRetiredLocked(retiredCode) {
		return 0, ErrNotRetired
	}
	target, err := m.resolveLocked(retiredCode)
	if err != nil {
		return 0, err
	}

	migrated := 0
	for i := range m.mappings {
		if m.mappings[i].Code == retiredCode {
			m.mappings[i].Code = target
			migrated++
		}
	}
	return migrated, nil
}

// RetireCode retires one master code as a tombstone of another master and
// commits the same migration/tombstone unit as a candidate merge.
func (m *DuplicateMasterMerger) RetireCode(code, intoCode string, at int64) (MergeRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if code == "" || intoCode == "" || code == intoCode {
		return MergeRecord{}, ErrInvalidCode
	}
	if m.isRetiredLocked(code) {
		return MergeRecord{}, ErrCodeRetired
	}
	retired, ok := m.masters[code]
	if !ok {
		return MergeRecord{}, ErrCodeNotFound
	}
	if retired.State != MasterActive {
		return MergeRecord{}, ErrCodeRetired
	}
	if _, ok := m.masters[intoCode]; !ok {
		return MergeRecord{}, ErrCodeNotFound
	}

	record := m.commitRetirementLocked(intoCode, code, at)
	return record, nil
}

// ResolveCode resolves a code to its active master, following tombstones.
// The lookup is read-only and never rewrites stored state.
func (m *DuplicateMasterMerger) ResolveCode(code string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resolveLocked(code)
}

// AddMapping attaches one channel mapping to a code. Writes against a retired
// (tombstone) code are accepted so late channel synchronization is not lost;
// MigrateMappings later moves those residual rows to the surviving master.
func (m *DuplicateMasterMerger) AddMapping(code, channel, externalID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if channel == "" || externalID == "" {
		return ErrInvalidMapping
	}
	if _, ok := m.masters[code]; !ok {
		return ErrCodeNotFound
	}
	m.mappings = append(m.mappings, ChannelMapping{
		Code:       code,
		Channel:    channel,
		ExternalID: externalID,
	})
	return nil
}

// ListMappings lists the mappings stored under one master code, sorted by
// channel name ascending (external id as a deterministic tie-break).
func (m *DuplicateMasterMerger) ListMappings(masterCode string) []ChannelMapping {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]ChannelMapping, 0)
	for _, mapping := range m.mappings {
		if mapping.Code == masterCode {
			out = append(out, mapping)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Channel != out[j].Channel {
			return out[i].Channel < out[j].Channel
		}
		if out[i].ExternalID != out[j].ExternalID {
			return out[i].ExternalID < out[j].ExternalID
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// AddPricePoint appends one historical price of a code.
func (m *DuplicateMasterMerger) AddPricePoint(code string, at, amount int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if amount < 0 {
		return ErrInvalidPrice
	}
	if _, ok := m.masters[code]; !ok {
		return ErrCodeNotFound
	}
	m.prices = append(m.prices, PricePoint{Code: code, At: at, Amount: amount})
	return nil
}

// ListPrices lists the price history of one master code in time order.
func (m *DuplicateMasterMerger) ListPrices(masterCode string) []PricePoint {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]PricePoint, 0)
	for _, point := range m.prices {
		if point.Code == masterCode {
			out = append(out, point)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].Amount < out[j].Amount
	})
	return out
}

// ListMerges lists every committed merge or manual retirement in commit order.
func (m *DuplicateMasterMerger) ListMerges() []MergeRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]MergeRecord(nil), m.merges...)
}

// ListCandidates lists every proposed candidate in creation order.
func (m *DuplicateMasterMerger) ListCandidates() []Candidate {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Candidate(nil), m.candidates...)
}

// snapshotPayload is the portable serialization of all merger state.
type snapshotPayload struct {
	Version    int               `json:"version"`
	IDSeq      int64             `json:"id_seq"`
	Masters    map[string]Master `json:"masters"`
	Tombstones map[string]string `json:"tombstones"`
	Mappings   []ChannelMapping  `json:"mappings"`
	Prices     []PricePoint      `json:"prices"`
	Candidates []Candidate       `json:"candidates"`
	Merges     []MergeRecord     `json:"merges"`
}

// Snapshot serializes masters, candidates, mappings, prices, tombstones and
// merge records.
func (m *DuplicateMasterMerger) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	payload := snapshotPayload{
		Version:    snapshotVersion,
		IDSeq:      m.idSeq,
		Masters:    m.masters,
		Tombstones: m.tombstones,
		Mappings:   append([]ChannelMapping(nil), m.mappings...),
		Prices:     append([]PricePoint(nil), m.prices...),
		Candidates: append([]Candidate(nil), m.candidates...),
		Merges:     append([]MergeRecord(nil), m.merges...),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal catalog snapshot: %w", err)
	}
	return data, nil
}

// Restore loads masters, candidates, mappings, prices, tombstones and merges.
func (m *DuplicateMasterMerger) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("unmarshal catalog snapshot: %w", err)
	}
	if payload.Version != snapshotVersion {
		return fmt.Errorf("unsupported catalog snapshot version %d", payload.Version)
	}

	masters := payload.Masters
	if masters == nil {
		masters = make(map[string]Master)
	}
	tombstones := payload.Tombstones
	if tombstones == nil {
		tombstones = make(map[string]string)
	}
	candidates := payload.Candidates
	if candidates == nil {
		candidates = make([]Candidate, 0)
	}

	candIndex := make(map[string]int, len(candidates))
	for index, candidate := range candidates {
		candIndex[candidate.CandidateID] = index
	}

	m.masters = masters
	m.tombstones = tombstones
	m.mappings = payload.Mappings
	m.prices = payload.Prices
	m.candidates = candidates
	m.candIndex = candIndex
	m.merges = payload.Merges
	m.idSeq = payload.IDSeq
	return nil
}

// commitRetirementLocked is the single atomic commit unit shared by
// MergeMaster and RetireCode. It migrates the secondary's mappings and price
// history, carries pending-order counts, flips the secondary to merged,
// writes the tombstone and appends the merge record. All validation happens
// before this call, so the unit runs to completion without a partial state.
// Caller must hold m.mu.
func (m *DuplicateMasterMerger) commitRetirementLocked(primaryCode, retiredCode string, at int64) MergeRecord {
	migratedMappings := 0
	for i := range m.mappings {
		if m.mappings[i].Code == retiredCode {
			m.mappings[i].Code = primaryCode
			migratedMappings++
		}
	}

	migratedPrices := 0
	for i := range m.prices {
		if m.prices[i].Code == retiredCode {
			m.prices[i].Code = primaryCode
			migratedPrices++
		}
	}

	// Policy choice: unfinished channel orders never block a merge. Their
	// count is carried onto the surviving primary so follow-up fulfillment
	// stays visible; order routing continues through the tombstone and the
	// migrated channel mappings.
	primary := m.masters[primaryCode]
	retired := m.masters[retiredCode]
	primary.PendingOrders += retired.PendingOrders
	m.masters[primaryCode] = primary

	retired.State = MasterMerged
	retired.MergedInto = primaryCode
	m.masters[retiredCode] = retired

	// The tombstone is written inside the same commit as the migrations, so
	// there is never a state where master fields moved but the code's
	// destination is untracked.
	m.tombstones[retiredCode] = primaryCode

	record := MergeRecord{
		MergeID:          m.nextID("merge"),
		MasterCode:       primaryCode,
		RetiredCode:      retiredCode,
		At:               at,
		MigratedMappings: migratedMappings,
		MigratedPrices:   migratedPrices,
	}
	m.merges = append(m.merges, record)
	return record
}
