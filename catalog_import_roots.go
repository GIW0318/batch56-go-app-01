package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBatch         = errors.New("invalid batch id")
	ErrEmptyBatch           = errors.New("import batch contains no rows")
	ErrInvalidRow           = errors.New("invalid import row")
	ErrDuplicateRowID       = errors.New("duplicate import row id")
	ErrBatchNotFound        = errors.New("import batch not found")
	ErrRootNotFound         = errors.New("import root not found")
	ErrItemNotFound         = errors.New("catalog item not found")
	ErrDuplicateBusinessKey = errors.New("business key already exists in the batch")
)

// Batch states.
const (
	BatchParsed         = "parsed"
	BatchProcessing     = "processing"
	BatchPartialSuccess = "partial_success"
	BatchAllSuccess     = "all_success"
	BatchFailed         = "failed"
)

// Root outcomes.
const (
	RootAccepted  = "accepted"
	RootRejected  = "rejected"
	RootDuplicate = "duplicate"
	RootRevised   = "revised"
	RootPending   = "pending"
)

// Rejection reasons.
const (
	ReasonCycle              = "cycle"
	ReasonMissingParent      = "missing_parent"
	ReasonInvalidBusinessKey = "invalid_business_key"
	ReasonInvalidPrice       = "invalid_price"
	ReasonDuplicateKey       = "duplicate_key"
)

// ImportRow is one imported row carrying its parent link and content fingerprint source.
type ImportRow struct {
	RowID       string
	ParentRowID string
	BusinessKey string
	Title       string
	Price       int64
}

// ParsedBatch is one batch after parsing into a forest.
type ParsedBatch struct {
	BatchID  string
	State    string
	Roots    []string
	Orphans  []string
	Cycles   [][]string
	RowCount int
}

// DependencyGraph is the parent-child structure of one parsed batch.
type DependencyGraph struct {
	BatchID  string
	Roots    []string
	Orphans  []string
	Children map[string][]string
	Cycles   [][]string
}

// RootValidation reports one root and its subtree validation.
type RootValidation struct {
	RootRowID   string
	BusinessKey string
	Valid       bool
	Reason      string
	Rows        int
}

// RootResult reports one root and its subtree apply outcome.
type RootResult struct {
	RootRowID   string
	BusinessKey string
	Status      string
	Reason      string
	RowsApplied int
	Revision    int
}

// BatchReport summarises a batch by root.
type BatchReport struct {
	BatchID    string
	Status     string
	Roots      []RootResult
	Accepted   int
	Rejected   int
	Duplicates int
	Revised    int
}

// RejectedRoot is one root that cannot be imported.
type RejectedRoot struct {
	RootRowID   string
	BusinessKey string
	Reason      string
}

// CatalogItem is one item of the product catalog.
type CatalogItem struct {
	BusinessKey string
	RowID       string
	Title       string
	Price       int64
	Revision    int
}

// ImportRootAtomicPlanner imports a forest of product rows root by root.
type ImportRootAtomicPlanner struct {
}

// NewImportRootAtomicPlanner builds an empty planner.
func NewImportRootAtomicPlanner() *ImportRootAtomicPlanner {
	return &ImportRootAtomicPlanner{}
}

// ParseBatch validates one batch and recognises its forest structure.
func (p *ImportRootAtomicPlanner) ParseBatch(batchID string, rows []ImportRow) (ParsedBatch, error) {
	return ParsedBatch{}, errNotImplemented
}

// BuildDependencyGraph returns the parent-child structure and cycle groups of one batch.
func (p *ImportRootAtomicPlanner) BuildDependencyGraph(batchID string) (DependencyGraph, error) {
	return DependencyGraph{}, errNotImplemented
}

// ValidateRoot validates one root together with its whole subtree.
func (p *ImportRootAtomicPlanner) ValidateRoot(batchID, rootRowID string) (RootValidation, error) {
	return RootValidation{}, errNotImplemented
}

// ApplyRootSubtree atomically writes one validated subtree into the catalog.
func (p *ImportRootAtomicPlanner) ApplyRootSubtree(batchID, rootRowID string) (RootResult, error) {
	return RootResult{}, errNotImplemented
}

// ReportPartial summarises the batch by root.
func (p *ImportRootAtomicPlanner) ReportPartial(batchID string) (BatchReport, error) {
	return BatchReport{}, errNotImplemented
}

// ReimportBatch re-imports the same batch file, judging each root by business key and fingerprint.
func (p *ImportRootAtomicPlanner) ReimportBatch(batchID string, rows []ImportRow) (BatchReport, error) {
	return BatchReport{}, errNotImplemented
}

// RejectCycle moves every cycle and every missing-parent root into the rejected list.
func (p *ImportRootAtomicPlanner) RejectCycle(batchID string) ([]RejectedRoot, error) {
	return nil, errNotImplemented
}

// ListRejected returns the rejected roots of one batch.
func (p *ImportRootAtomicPlanner) ListRejected(batchID string) []RejectedRoot {
	return nil
}

// CatalogCount returns how many items the catalog holds.
func (p *ImportRootAtomicPlanner) CatalogCount() int {
	return 0
}

// ItemOf returns one catalog item.
func (p *ImportRootAtomicPlanner) ItemOf(businessKey string) (CatalogItem, bool) {
	return CatalogItem{}, false
}

// RevisionOf returns the revision of one catalog item.
func (p *ImportRootAtomicPlanner) RevisionOf(businessKey string) (int, error) {
	return 0, errNotImplemented
}

// SubtreeOf returns one root and its descendants in dependency order.
func (p *ImportRootAtomicPlanner) SubtreeOf(batchID, rootRowID string) ([]ImportRow, error) {
	return nil, errNotImplemented
}
