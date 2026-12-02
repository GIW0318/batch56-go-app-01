package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewDuplicateMasterMerger creates an empty merger.
func NewDuplicateMasterMerger() *DuplicateMasterMerger {
	return &DuplicateMasterMerger{}
}

// RegisterMaster registers one active product master.
func (m *DuplicateMasterMerger) RegisterMaster(code, brand, spec, barcode, title, category string) (Master, error) {
	return Master{}, errNotImplemented
}

// GetMaster returns one master record, including merged records.
func (m *DuplicateMasterMerger) GetMaster(code string) (Master, error) {
	return Master{}, errNotImplemented
}

// SetPendingOrders records the number of unfinished channel orders of a
// master.
func (m *DuplicateMasterMerger) SetPendingOrders(code string, count int) error {
	return errNotImplemented
}

// ProposeCandidate computes the strong key of a pair and queues or suggests
// it.
func (m *DuplicateMasterMerger) ProposeCandidate(codeA, codeB string, at int64) (Candidate, error) {
	return Candidate{}, errNotImplemented
}

// ClassifyStrongKey returns "strong" or "weak" for one candidate.
func (m *DuplicateMasterMerger) ClassifyStrongKey(candidateID string) (string, error) {
	return "", errNotImplemented
}

// QueueManualReview moves a weak candidate into the manual review list.
func (m *DuplicateMasterMerger) QueueManualReview(candidateID string, at int64) (Candidate, error) {
	return Candidate{}, errNotImplemented
}

// MergeMaster commits the merge of the secondary master into the primary one.
func (m *DuplicateMasterMerger) MergeMaster(candidateID string, at int64) (MergeRecord, error) {
	return MergeRecord{}, errNotImplemented
}

// MigrateMappings moves mappings still stored under a tombstone code to the
// master it resolves to.
func (m *DuplicateMasterMerger) MigrateMappings(retiredCode string) (int, error) {
	return 0, errNotImplemented
}

// RetireCode retires one master code as a tombstone of another master.
func (m *DuplicateMasterMerger) RetireCode(code, intoCode string, at int64) (MergeRecord, error) {
	return MergeRecord{}, errNotImplemented
}

// ResolveCode resolves a code to its active master, following tombstones.
func (m *DuplicateMasterMerger) ResolveCode(code string) (string, error) {
	return "", errNotImplemented
}

// AddMapping attaches one channel mapping to a code.
func (m *DuplicateMasterMerger) AddMapping(code, channel, externalID string) error {
	return errNotImplemented
}

// ListMappings lists the mappings stored under one master code.
func (m *DuplicateMasterMerger) ListMappings(masterCode string) []ChannelMapping {
	return nil
}

// AddPricePoint appends one historical price of a code.
func (m *DuplicateMasterMerger) AddPricePoint(code string, at, amount int64) error {
	return errNotImplemented
}

// ListPrices lists the price history of one master code in time order.
func (m *DuplicateMasterMerger) ListPrices(masterCode string) []PricePoint {
	return nil
}

// ListMerges lists every committed merge in commit order.
func (m *DuplicateMasterMerger) ListMerges() []MergeRecord {
	return nil
}

// ListCandidates lists every proposed candidate in creation order.
func (m *DuplicateMasterMerger) ListCandidates() []Candidate {
	return nil
}

// Snapshot serializes masters, candidates, mappings, prices and merges.
func (m *DuplicateMasterMerger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads masters, candidates, mappings, prices and merges.
func (m *DuplicateMasterMerger) Restore(data []byte) error {
	return errNotImplemented
}
