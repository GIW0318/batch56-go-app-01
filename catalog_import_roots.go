package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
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

type batchState struct {
	id       string
	rows     []ImportRow
	rowByID  map[string]ImportRow
	order    map[string]int
	graph    DependencyGraph
	inCycle  map[string]bool
	applied  map[string]RootResult
	outcomes map[string]RootResult
	rejected []RejectedRoot
	rejIndex map[string]bool
}

type rootState struct {
	businessKey string
	fingerprint string
	itemKeys    map[string]bool
	revision    int
}

// ImportRootAtomicPlanner imports a forest of product rows root by root.
type ImportRootAtomicPlanner struct {
	batches   map[string]*batchState
	catalog   map[string]*CatalogItem
	rootOwner map[string]string
	roots     map[string]*rootState
}

// NewImportRootAtomicPlanner builds an empty planner.
func NewImportRootAtomicPlanner() *ImportRootAtomicPlanner {
	return &ImportRootAtomicPlanner{
		batches:   make(map[string]*batchState),
		catalog:   make(map[string]*CatalogItem),
		rootOwner: make(map[string]string),
		roots:     make(map[string]*rootState),
	}
}

// ParseBatch validates one batch and recognises its forest structure.
func (p *ImportRootAtomicPlanner) ParseBatch(batchID string, rows []ImportRow) (ParsedBatch, error) {
	batch, err := p.newBatch(batchID, rows)
	if err != nil {
		return ParsedBatch{}, err
	}
	p.batches[batchID] = batch
	return batch.parsedBatch(), nil
}

// BuildDependencyGraph returns the parent-child structure and cycle groups of one batch.
func (p *ImportRootAtomicPlanner) BuildDependencyGraph(batchID string) (DependencyGraph, error) {
	batch, ok := p.batches[batchID]
	if !ok {
		return DependencyGraph{}, ErrBatchNotFound
	}
	return cloneGraph(batch.graph), nil
}

// ValidateRoot validates one root together with its whole subtree.
func (p *ImportRootAtomicPlanner) ValidateRoot(batchID, rootRowID string) (RootValidation, error) {
	batch, ok := p.batches[batchID]
	if !ok {
		return RootValidation{}, ErrBatchNotFound
	}
	return validateRoot(batch, rootRowID)
}

// ApplyRootSubtree atomically writes one validated subtree into the catalog.
func (p *ImportRootAtomicPlanner) ApplyRootSubtree(batchID, rootRowID string) (RootResult, error) {
	batch, ok := p.batches[batchID]
	if !ok {
		return RootResult{}, ErrBatchNotFound
	}
	row, ok := batch.rowByID[rootRowID]
	if !ok {
		return RootResult{}, ErrRootNotFound
	}
	if result, ok := batch.applied[rootRowID]; ok {
		return result, nil
	}

	validation, err := validateRoot(batch, rootRowID)
	if err != nil {
		return RootResult{}, err
	}
	if !validation.Valid {
		result := RootResult{
			RootRowID:   rootRowID,
			BusinessKey: row.BusinessKey,
			Status:      RootRejected,
			Reason:      validation.Reason,
		}
		batch.applied[rootRowID] = result
		batch.outcomes[rootRowID] = result
		addRejected(batch, rootRowID, row.BusinessKey, validation.Reason)
		return result, nil
	}

	subtree := subtreeRows(batch, rootRowID)
	if reason := p.catalogConflict(subtree, ""); reason != "" {
		result := RootResult{
			RootRowID:   rootRowID,
			BusinessKey: row.BusinessKey,
			Status:      RootRejected,
			Reason:      reason,
		}
		batch.applied[rootRowID] = result
		batch.outcomes[rootRowID] = result
		addRejected(batch, rootRowID, row.BusinessKey, reason)
		return result, nil
	}

	for _, item := range subtree {
		p.catalog[item.BusinessKey] = &CatalogItem{
			BusinessKey: item.BusinessKey,
			RowID:       item.RowID,
			Title:       item.Title,
			Price:       item.Price,
			Revision:    1,
		}
		p.rootOwner[item.BusinessKey] = row.BusinessKey
	}

	record := &rootState{
		businessKey: row.BusinessKey,
		fingerprint: fingerprintOf(subtree),
		itemKeys:    make(map[string]bool, len(subtree)),
		revision:    1,
	}
	for _, item := range subtree {
		record.itemKeys[item.BusinessKey] = true
	}
	p.roots[row.BusinessKey] = record

	result := RootResult{
		RootRowID:   rootRowID,
		BusinessKey: row.BusinessKey,
		Status:      RootAccepted,
		RowsApplied: len(subtree),
		Revision:    1,
	}
	batch.applied[rootRowID] = result
	batch.outcomes[rootRowID] = result
	return result, nil
}

// ReportPartial summarises the batch by root.
func (p *ImportRootAtomicPlanner) ReportPartial(batchID string) (BatchReport, error) {
	batch, ok := p.batches[batchID]
	if !ok {
		return BatchReport{}, ErrBatchNotFound
	}

	report := BatchReport{BatchID: batchID}
	pending := 0
	for _, rootRowID := range batch.rootCandidates() {
		row := batch.rowByID[rootRowID]
		result, ok := batch.outcomes[rootRowID]
		if !ok {
			if rejected, found := batch.rejectionFor(rootRowID); found {
				result = RootResult{
					RootRowID:   rootRowID,
					BusinessKey: rejected.BusinessKey,
					Status:      RootRejected,
					Reason:      rejected.Reason,
				}
			} else {
				result = RootResult{
					RootRowID:   rootRowID,
					BusinessKey: row.BusinessKey,
					Status:      RootPending,
				}
			}
		}
		report.Roots = append(report.Roots, result)
		switch result.Status {
		case RootAccepted:
			report.Accepted++
		case RootRejected:
			report.Rejected++
		case RootDuplicate:
			report.Duplicates++
		case RootRevised:
			report.Revised++
		case RootPending:
			pending++
		}
	}

	switch {
	case pending > 0:
		report.Status = BatchProcessing
	case report.Rejected == 0:
		report.Status = BatchAllSuccess
	case report.Accepted+report.Duplicates+report.Revised > 0:
		report.Status = BatchPartialSuccess
	default:
		report.Status = BatchFailed
	}
	return report, nil
}

// ReimportBatch re-imports the same batch file, judging each root by business key and fingerprint.
func (p *ImportRootAtomicPlanner) ReimportBatch(batchID string, rows []ImportRow) (BatchReport, error) {
	batch, err := p.newBatch(batchID, rows)
	if err != nil {
		return BatchReport{}, err
	}
	p.batches[batchID] = batch

	for _, rootRowID := range batch.graph.Roots {
		row := batch.rowByID[rootRowID]
		validation, err := validateRoot(batch, rootRowID)
		if err != nil {
			return BatchReport{}, err
		}
		if !validation.Valid {
			result := RootResult{
				RootRowID:   rootRowID,
				BusinessKey: row.BusinessKey,
				Status:      RootRejected,
				Reason:      validation.Reason,
			}
			batch.outcomes[rootRowID] = result
			addRejected(batch, rootRowID, row.BusinessKey, validation.Reason)
			continue
		}

		subtree := subtreeRows(batch, rootRowID)
		previous, existed := p.roots[row.BusinessKey]
		if existed {
			fingerprint := fingerprintOf(subtree)
			if fingerprint == previous.fingerprint {
				batch.outcomes[rootRowID] = RootResult{
					RootRowID:   rootRowID,
					BusinessKey: row.BusinessKey,
					Status:      RootDuplicate,
					Revision:    previous.revision,
				}
				continue
			}
			if reason := p.revisionConflict(subtree, previous); reason != "" {
				result := RootResult{
					RootRowID:   rootRowID,
					BusinessKey: row.BusinessKey,
					Status:      RootRejected,
					Reason:      reason,
				}
				batch.outcomes[rootRowID] = result
				addRejected(batch, rootRowID, row.BusinessKey, reason)
				continue
			}

			revision := previous.revision + 1
			for _, item := range subtree {
				p.catalog[item.BusinessKey] = &CatalogItem{
					BusinessKey: item.BusinessKey,
					RowID:       item.RowID,
					Title:       item.Title,
					Price:       item.Price,
					Revision:    revision,
				}
				p.rootOwner[item.BusinessKey] = previous.businessKey
				previous.itemKeys[item.BusinessKey] = true
			}
			previous.fingerprint = fingerprint
			previous.revision = revision
			batch.outcomes[rootRowID] = RootResult{
				RootRowID:   rootRowID,
				BusinessKey: row.BusinessKey,
				Status:      RootRevised,
				RowsApplied: len(subtree),
				Revision:    revision,
			}
			continue
		}

		if reason := p.catalogConflict(subtree, ""); reason != "" {
			result := RootResult{
				RootRowID:   rootRowID,
				BusinessKey: row.BusinessKey,
				Status:      RootRejected,
				Reason:      reason,
			}
			batch.outcomes[rootRowID] = result
			addRejected(batch, rootRowID, row.BusinessKey, reason)
			continue
		}
		for _, item := range subtree {
			p.catalog[item.BusinessKey] = &CatalogItem{
				BusinessKey: item.BusinessKey,
				RowID:       item.RowID,
				Title:       item.Title,
				Price:       item.Price,
				Revision:    1,
			}
			p.rootOwner[item.BusinessKey] = row.BusinessKey
		}
		record := &rootState{
			businessKey: row.BusinessKey,
			fingerprint: fingerprintOf(subtree),
			itemKeys:    make(map[string]bool, len(subtree)),
			revision:    1,
		}
		for _, item := range subtree {
			record.itemKeys[item.BusinessKey] = true
		}
		p.roots[row.BusinessKey] = record
		batch.outcomes[rootRowID] = RootResult{
			RootRowID:   rootRowID,
			BusinessKey: row.BusinessKey,
			Status:      RootAccepted,
			RowsApplied: len(subtree),
			Revision:    1,
		}
	}

	for _, cycle := range batch.graph.Cycles {
		if len(cycle) == 0 {
			continue
		}
		row := batch.rowByID[cycle[0]]
		addRejected(batch, row.RowID, row.BusinessKey, ReasonCycle)
	}
	for _, rowID := range batch.graph.Orphans {
		row := batch.rowByID[rowID]
		addRejected(batch, rowID, row.BusinessKey, ReasonMissingParent)
	}

	report, err := p.ReportPartial(batchID)
	if err != nil {
		return BatchReport{}, err
	}
	report.Status = reimportStatus(report)
	return report, nil
}

// RejectCycle moves every cycle and every missing-parent root into the rejected list.
func (p *ImportRootAtomicPlanner) RejectCycle(batchID string) ([]RejectedRoot, error) {
	batch, ok := p.batches[batchID]
	if !ok {
		return nil, ErrBatchNotFound
	}
	for _, cycle := range batch.graph.Cycles {
		if len(cycle) == 0 {
			continue
		}
		row := batch.rowByID[cycle[0]]
		addRejected(batch, row.RowID, row.BusinessKey, ReasonCycle)
	}
	for _, rowID := range batch.graph.Orphans {
		row := batch.rowByID[rowID]
		addRejected(batch, rowID, row.BusinessKey, ReasonMissingParent)
	}
	return cloneRejected(batch.rejected), nil
}

// ListRejected returns the rejected roots of one batch.
func (p *ImportRootAtomicPlanner) ListRejected(batchID string) []RejectedRoot {
	batch, ok := p.batches[batchID]
	if !ok {
		return nil
	}
	return cloneRejected(batch.rejected)
}

// CatalogCount returns how many items the catalog holds.
func (p *ImportRootAtomicPlanner) CatalogCount() int {
	return len(p.catalog)
}

// ItemOf returns one catalog item.
func (p *ImportRootAtomicPlanner) ItemOf(businessKey string) (CatalogItem, bool) {
	item, ok := p.catalog[businessKey]
	if !ok {
		return CatalogItem{}, false
	}
	return *item, true
}

// RevisionOf returns the revision of one catalog item.
func (p *ImportRootAtomicPlanner) RevisionOf(businessKey string) (int, error) {
	item, ok := p.catalog[businessKey]
	if !ok {
		return 0, ErrItemNotFound
	}
	return item.Revision, nil
}

// SubtreeOf returns one root and its descendants in dependency order.
func (p *ImportRootAtomicPlanner) SubtreeOf(batchID, rootRowID string) ([]ImportRow, error) {
	batch, ok := p.batches[batchID]
	if !ok {
		return nil, ErrBatchNotFound
	}
	if _, ok := batch.rowByID[rootRowID]; !ok {
		return nil, ErrRootNotFound
	}
	return subtreeRows(batch, rootRowID), nil
}

func (p *ImportRootAtomicPlanner) newBatch(batchID string, rows []ImportRow) (*batchState, error) {
	if strings.TrimSpace(batchID) == "" {
		return nil, ErrInvalidBatch
	}
	if len(rows) == 0 {
		return nil, ErrEmptyBatch
	}
	copied := make([]ImportRow, len(rows))
	copy(copied, rows)
	rowByID := make(map[string]ImportRow, len(copied))
	order := make(map[string]int, len(copied))
	for index, row := range copied {
		if strings.TrimSpace(row.RowID) == "" {
			return nil, ErrInvalidRow
		}
		if _, exists := rowByID[row.RowID]; exists {
			return nil, ErrDuplicateRowID
		}
		rowByID[row.RowID] = row
		order[row.RowID] = index
	}
	graph, inCycle := buildGraph(batchID, copied, rowByID, order)
	return &batchState{
		id:       batchID,
		rows:     copied,
		rowByID:  rowByID,
		order:    order,
		graph:    graph,
		inCycle:  inCycle,
		applied:  make(map[string]RootResult),
		outcomes: make(map[string]RootResult),
		rejIndex: make(map[string]bool),
	}, nil
}

func (b *batchState) parsedBatch() ParsedBatch {
	return ParsedBatch{
		BatchID:  b.id,
		State:    BatchParsed,
		Roots:    cloneStrings(b.graph.Roots),
		Orphans:  cloneStrings(b.graph.Orphans),
		Cycles:   cloneCycles(b.graph.Cycles),
		RowCount: len(b.rows),
	}
}

func (b *batchState) rootCandidates() []string {
	seen := make(map[string]bool)
	var roots []string
	add := func(rowID string) {
		if rowID == "" || seen[rowID] {
			return
		}
		seen[rowID] = true
		roots = append(roots, rowID)
	}
	for _, rowID := range b.graph.Roots {
		add(rowID)
	}
	for _, rowID := range b.graph.Orphans {
		add(rowID)
	}
	for _, cycle := range b.graph.Cycles {
		if len(cycle) > 0 {
			add(cycle[0])
		}
	}

	var extra []string
	for rowID := range b.outcomes {
		if !seen[rowID] {
			extra = append(extra, rowID)
		}
	}
	for _, rejected := range b.rejected {
		if !seen[rejected.RootRowID] {
			extra = append(extra, rejected.RootRowID)
		}
	}
	sort.SliceStable(extra, func(i, j int) bool {
		return b.order[extra[i]] < b.order[extra[j]]
	})
	for _, rowID := range extra {
		add(rowID)
	}
	return roots
}

func (b *batchState) rejectionFor(rowID string) (RejectedRoot, bool) {
	for _, rejected := range b.rejected {
		if rejected.RootRowID == rowID {
			return rejected, true
		}
	}
	return RejectedRoot{}, false
}

func buildGraph(batchID string, rows []ImportRow, rowByID map[string]ImportRow, order map[string]int) (DependencyGraph, map[string]bool) {
	graph := DependencyGraph{
		BatchID:  batchID,
		Children: make(map[string][]string),
	}
	for _, row := range rows {
		if row.ParentRowID == "" {
			graph.Roots = append(graph.Roots, row.RowID)
			continue
		}
		if _, exists := rowByID[row.ParentRowID]; !exists {
			graph.Orphans = append(graph.Orphans, row.RowID)
			continue
		}
		graph.Children[row.ParentRowID] = append(graph.Children[row.ParentRowID], row.RowID)
	}

	inCycle := make(map[string]bool)
	state := make(map[string]int, len(rows))
	for _, row := range rows {
		if state[row.RowID] != 0 {
			continue
		}
		path := make([]string, 0, len(rows))
		indexInPath := make(map[string]int)
		current := row.RowID
		for current != "" {
			if state[current] == 1 {
				start := indexInPath[current]
				cycle := append([]string(nil), path[start:]...)
				sort.SliceStable(cycle, func(i, j int) bool {
					return order[cycle[i]] < order[cycle[j]]
				})
				graph.Cycles = append(graph.Cycles, cycle)
				for _, id := range cycle {
					inCycle[id] = true
				}
				break
			}
			if state[current] == 2 {
				break
			}
			state[current] = 1
			indexInPath[current] = len(path)
			path = append(path, current)

			next, ok := rowByID[current]
			if !ok || next.ParentRowID == "" {
				break
			}
			if _, exists := rowByID[next.ParentRowID]; !exists {
				break
			}
			current = next.ParentRowID
		}
		for _, id := range path {
			state[id] = 2
		}
	}
	sort.SliceStable(graph.Cycles, func(i, j int) bool {
		if len(graph.Cycles[i]) == 0 {
			return false
		}
		if len(graph.Cycles[j]) == 0 {
			return true
		}
		return order[graph.Cycles[i][0]] < order[graph.Cycles[j][0]]
	})
	return graph, inCycle
}

func validateRoot(batch *batchState, rootRowID string) (RootValidation, error) {
	row, ok := batch.rowByID[rootRowID]
	if !ok {
		return RootValidation{}, ErrRootNotFound
	}
	validation := RootValidation{
		RootRowID:   rootRowID,
		BusinessKey: row.BusinessKey,
	}

	if issue := ancestorIssue(batch, rootRowID); issue != "" {
		validation.Reason = issue
		validation.Rows = len(subtreeRows(batch, rootRowID))
		return validation, nil
	}
	if strings.TrimSpace(row.BusinessKey) == "" {
		validation.Reason = ReasonInvalidBusinessKey
		validation.Rows = len(subtreeRows(batch, rootRowID))
		return validation, nil
	}
	if row.Price <= 0 {
		validation.Reason = ReasonInvalidPrice
		validation.Rows = len(subtreeRows(batch, rootRowID))
		return validation, nil
	}

	subtree := subtreeRows(batch, rootRowID)
	validation.Rows = len(subtree)
	for _, item := range subtree {
		if strings.TrimSpace(item.BusinessKey) == "" {
			validation.Reason = ReasonInvalidBusinessKey
			return validation, nil
		}
		if item.Price <= 0 {
			validation.Reason = ReasonInvalidPrice
			return validation, nil
		}
	}
	seenKeys := make(map[string]bool, len(subtree))
	for _, item := range subtree {
		if seenKeys[item.BusinessKey] {
			validation.Reason = ReasonDuplicateKey
			return validation, nil
		}
		seenKeys[item.BusinessKey] = true
	}

	validation.Valid = true
	return validation, nil
}

func ancestorIssue(batch *batchState, rowID string) string {
	seen := make(map[string]bool)
	current := rowID
	for current != "" {
		if seen[current] {
			return ReasonCycle
		}
		seen[current] = true
		if batch.inCycle[current] {
			return ReasonCycle
		}
		row := batch.rowByID[current]
		if row.ParentRowID == "" {
			return ""
		}
		parent, ok := batch.rowByID[row.ParentRowID]
		if !ok {
			return ReasonMissingParent
		}
		current = parent.RowID
	}
	return ""
}

func subtreeRows(batch *batchState, rootRowID string) []ImportRow {
	var rows []ImportRow
	visited := make(map[string]bool)
	var walk func(string)
	walk = func(rowID string) {
		if visited[rowID] {
			return
		}
		row, ok := batch.rowByID[rowID]
		if !ok {
			return
		}
		visited[rowID] = true
		rows = append(rows, row)
		for _, childID := range batch.graph.Children[rowID] {
			walk(childID)
		}
	}
	walk(rootRowID)
	return rows
}

func (p *ImportRootAtomicPlanner) catalogConflict(rows []ImportRow, allowedRoot string) string {
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if seen[row.BusinessKey] {
			return ReasonDuplicateKey
		}
		seen[row.BusinessKey] = true
		if _, exists := p.catalog[row.BusinessKey]; !exists {
			continue
		}
		if allowedRoot != "" && p.rootOwner[row.BusinessKey] == allowedRoot {
			continue
		}
		return ReasonDuplicateKey
	}
	return ""
}

func (p *ImportRootAtomicPlanner) revisionConflict(rows []ImportRow, previous *rootState) string {
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if seen[row.BusinessKey] {
			return ReasonDuplicateKey
		}
		seen[row.BusinessKey] = true
		if _, exists := p.catalog[row.BusinessKey]; !exists {
			continue
		}
		if p.rootOwner[row.BusinessKey] != previous.businessKey {
			return ReasonDuplicateKey
		}
	}
	return ""
}

func addRejected(batch *batchState, rowID, businessKey, reason string) {
	key := rowID + "\x00" + reason
	if batch.rejIndex[key] {
		return
	}
	batch.rejIndex[key] = true
	batch.rejected = append(batch.rejected, RejectedRoot{
		RootRowID:   rowID,
		BusinessKey: businessKey,
		Reason:      reason,
	})
}

func fingerprintOf(rows []ImportRow) string {
	canonical := make([]ImportRow, len(rows))
	copy(canonical, rows)
	sort.SliceStable(canonical, func(i, j int) bool {
		if canonical[i].RowID != canonical[j].RowID {
			return canonical[i].RowID < canonical[j].RowID
		}
		if canonical[i].ParentRowID != canonical[j].ParentRowID {
			return canonical[i].ParentRowID < canonical[j].ParentRowID
		}
		return canonical[i].BusinessKey < canonical[j].BusinessKey
	})
	digest := sha256.New()
	for _, row := range canonical {
		fmt.Fprintf(digest, "%q|%q|%q|%q|%d\n", row.RowID, row.ParentRowID, row.BusinessKey, row.Title, row.Price)
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func reimportStatus(report BatchReport) string {
	if report.Rejected == 0 {
		return BatchAllSuccess
	}
	if report.Accepted+report.Duplicates+report.Revised > 0 {
		return BatchPartialSuccess
	}
	return BatchFailed
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}

func cloneCycles(cycles [][]string) [][]string {
	if cycles == nil {
		return nil
	}
	cloned := make([][]string, len(cycles))
	for i, cycle := range cycles {
		cloned[i] = append([]string(nil), cycle...)
	}
	return cloned
}

func cloneRejected(rejected []RejectedRoot) []RejectedRoot {
	if rejected == nil {
		return nil
	}
	return append([]RejectedRoot(nil), rejected...)
}

func cloneGraph(graph DependencyGraph) DependencyGraph {
	cloned := DependencyGraph{
		BatchID:  graph.BatchID,
		Roots:    cloneStrings(graph.Roots),
		Orphans:  cloneStrings(graph.Orphans),
		Children: make(map[string][]string, len(graph.Children)),
		Cycles:   cloneCycles(graph.Cycles),
	}
	for parent, children := range graph.Children {
		cloned.Children[parent] = append([]string(nil), children...)
	}
	return cloned
}
