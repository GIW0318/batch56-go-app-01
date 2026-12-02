package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBatch       = errors.New("invalid batch id")
	ErrInvalidVersion     = errors.New("invalid batch version")
	ErrEmptyBatch         = errors.New("staged batch contains no rows")
	ErrBatchExists        = errors.New("staged batch already exists")
	ErrBatchNotFound      = errors.New("staged batch not found")
	ErrBatchState         = errors.New("staged batch state does not allow the operation")
	ErrBatchNotPromotable = errors.New("staged batch is not promotable")
	ErrInvalidRow         = errors.New("invalid staged row")
	ErrInvalidResponse    = errors.New("invalid online response")
	ErrResponseExists     = errors.New("respondent already answered online")
	ErrPromotionMissing   = errors.New("promotion has not been recorded")
	ErrRowNotFound        = errors.New("staged row not found")
)

// Staged batch states.
const (
	BatchReceived   = "received"
	BatchValidating = "validating"
	BatchPromotable = "promotable"
	BatchRejected   = "rejected"
	BatchPromoted   = "promoted"
	BatchDiscarded  = "discarded"
)

// Response sources.
const (
	SourceOnline = "online"
	SourceImport = "import"
)

// Promotion row outcomes.
const (
	RowPromoted  = "promoted"
	RowRejected  = "rejected"
	RowDuplicate = "duplicate"
)

// Validation reasons attached to one staged row.
const (
	ReasonMissingRowID      = "missing_row_id"
	ReasonMissingRespondent = "missing_respondent"
	ReasonInvalidSubmitted  = "invalid_submitted_at"
	ReasonEmptyAnswer       = "empty_answer"
	ReasonDuplicateInBatch  = "duplicate_in_batch"
	ReasonCollisionOnline   = "collision_online"
	ReasonCollisionImport   = "collision_import"
)

// StagedRow is one imported answer row living in the shadow area.
type StagedRow struct {
	RowID        string
	Respondent   string
	SubmittedAt  int64
	Answer       string
	RejectReason string
}

// StagedBatch is one imported batch version held in the shadow area.
type StagedBatch struct {
	BatchID     string
	Version     int64
	State       string
	Rows        []StagedRow
	ReceivedAt  int64
	ValidatedAt int64
	PromotedAt  int64
}

// ProductionResponse is one answer row of the production table.
type ProductionResponse struct {
	Respondent  string
	SubmittedAt int64
	Answer      string
	Source      string
	BatchID     string
	Version     int64
}

// PromotionRow reports the outcome of one staged row during promotion.
type PromotionRow struct {
	RowID      string
	Respondent string
	Status     string
	Reason     string
	OnlineAt   int64
	StagedAt   int64
}

// Promotion is the recorded result of one batch promotion.
type Promotion struct {
	BatchID    string
	Version    int64
	PromotedAt int64
	Promoted   int
	Rejected   int
	Rows       []PromotionRow
}

// CollisionDecision explains how one staged row competed with an online answer.
type CollisionDecision struct {
	RowID             string
	Respondent        string
	Winner            string
	OnlineSubmittedAt int64
	StagedSubmittedAt int64
	Reason            string
}

// SurveyStagingBatchPromoter keeps the shadow area and the production table apart.
type SurveyStagingBatchPromoter struct {
	mu         sync.RWMutex
	batches    map[batchVersion]*StagedBatch
	promotions map[batchVersion]Promotion
	collisions map[batchVersion]map[string]CollisionDecision
	production map[string]ProductionResponse
}

type batchVersion struct {
	batchID string
	version int64
}

// NewSurveyStagingBatchPromoter builds an empty promoter.
func NewSurveyStagingBatchPromoter() *SurveyStagingBatchPromoter {
	return &SurveyStagingBatchPromoter{
		batches:    make(map[batchVersion]*StagedBatch),
		promotions: make(map[batchVersion]Promotion),
		collisions: make(map[batchVersion]map[string]CollisionDecision),
		production: make(map[string]ProductionResponse),
	}
}

// StageBatch places one batch version into the shadow area.
func (p *SurveyStagingBatchPromoter) StageBatch(batchID string, version int64, rows []StagedRow, at int64) (StagedBatch, error) {
	if batchID == "" {
		return StagedBatch{}, ErrInvalidBatch
	}
	if version <= 0 {
		return StagedBatch{}, ErrInvalidVersion
	}
	if len(rows) == 0 {
		return StagedBatch{}, ErrEmptyBatch
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	key := batchVersion{batchID: batchID, version: version}
	if _, exists := p.batches[key]; exists {
		return StagedBatch{}, ErrBatchExists
	}

	batch := &StagedBatch{
		BatchID:    batchID,
		Version:    version,
		State:      BatchReceived,
		Rows:       cloneRows(rows),
		ReceivedAt: at,
	}
	p.batches[key] = batch
	return cloneBatch(*batch), nil
}

// ValidateStaged runs the full validation of one staged batch version.
func (p *SurveyStagingBatchPromoter) ValidateStaged(batchID string, version int64, at int64) (StagedBatch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	key := batchVersion{batchID: batchID, version: version}
	batch, ok := p.batches[key]
	if !ok {
		return StagedBatch{}, ErrBatchNotFound
	}
	if batch.State != BatchReceived {
		return cloneBatch(*batch), nil
	}

	rows := cloneRows(batch.Rows)
	validateRows(rows)
	batch.Rows = rows
	batch.ValidatedAt = at
	if anyRowRejected(rows) {
		batch.State = BatchRejected
	} else {
		batch.State = BatchPromotable
	}
	return cloneBatch(*batch), nil
}

// PromoteBatch atomically promotes one validated batch version into production.
func (p *SurveyStagingBatchPromoter) PromoteBatch(batchID string, version int64, at int64) (Promotion, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	key := batchVersion{batchID: batchID, version: version}
	batch, ok := p.batches[key]
	if !ok {
		return Promotion{}, ErrBatchNotFound
	}
	switch batch.State {
	case BatchPromoted:
		promotion, ok := p.promotions[key]
		if !ok {
			return Promotion{}, ErrPromotionMissing
		}
		return clonePromotion(promotion), nil
	case BatchDiscarded:
		return Promotion{}, ErrBatchState
	case BatchPromotable:
		// Continue below.
	default:
		return Promotion{}, ErrBatchNotPromotable
	}

	nextProduction := make(map[string]ProductionResponse, len(p.production)+len(batch.Rows))
	for respondent, response := range p.production {
		nextProduction[respondent] = response
	}

	updatedRows := cloneRows(batch.Rows)
	decisions := make(map[string]CollisionDecision)
	rows := make([]PromotionRow, 0, len(batch.Rows))
	promoted := 0
	rejected := 0

	for i, row := range batch.Rows {
		if row.RejectReason != "" {
			rows = append(rows, PromotionRow{
				RowID:      row.RowID,
				Respondent: row.Respondent,
				Status:     RowRejected,
				Reason:     row.RejectReason,
				StagedAt:   row.SubmittedAt,
			})
			rejected++
			continue
		}

		existing, exists := nextProduction[row.Respondent]
		if !exists {
			nextProduction[row.Respondent] = ProductionResponse{
				Respondent:  row.Respondent,
				SubmittedAt: row.SubmittedAt,
				Answer:      row.Answer,
				Source:      SourceImport,
				BatchID:     batch.BatchID,
				Version:     batch.Version,
			}
			rows = append(rows, PromotionRow{
				RowID:      row.RowID,
				Respondent: row.Respondent,
				Status:     RowPromoted,
				StagedAt:   row.SubmittedAt,
			})
			promoted++
			continue
		}

		sameAnswer := existing.Answer == row.Answer
		decision := CollisionDecision{
			RowID:             row.RowID,
			Respondent:        row.Respondent,
			OnlineSubmittedAt: existing.SubmittedAt,
			StagedSubmittedAt: row.SubmittedAt,
		}

		if row.SubmittedAt < existing.SubmittedAt {
			nextProduction[row.Respondent] = ProductionResponse{
				Respondent:  row.Respondent,
				SubmittedAt: row.SubmittedAt,
				Answer:      row.Answer,
				Source:      SourceImport,
				BatchID:     batch.BatchID,
				Version:     batch.Version,
			}
			decision.Winner = SourceImport
			decision.Reason = collisionReason(ReasonCollisionImport, sameAnswer)
			rows = append(rows, PromotionRow{
				RowID:      row.RowID,
				Respondent: row.Respondent,
				Status:     RowPromoted,
				Reason:     decision.Reason,
				OnlineAt:   existing.SubmittedAt,
				StagedAt:   row.SubmittedAt,
			})
			promoted++
		} else {
			reason := ReasonCollisionOnline
			if existing.Source != SourceOnline {
				reason = "collision_import_kept"
			}
			decision.Winner = existing.Source
			decision.Reason = collisionReason(reason, sameAnswer)
			updatedRows[i].RejectReason = decision.Reason
			rows = append(rows, PromotionRow{
				RowID:      row.RowID,
				Respondent: row.Respondent,
				Status:     RowRejected,
				Reason:     decision.Reason,
				OnlineAt:   existing.SubmittedAt,
				StagedAt:   row.SubmittedAt,
			})
			rejected++
		}
		decisions[row.RowID] = decision
	}

	promotion := Promotion{
		BatchID:    batch.BatchID,
		Version:    batch.Version,
		PromotedAt: at,
		Promoted:   promoted,
		Rejected:   rejected,
		Rows:       rows,
	}

	p.production = nextProduction
	batch.Rows = updatedRows
	batch.State = BatchPromoted
	batch.PromotedAt = at
	p.promotions[key] = promotion
	p.collisions[key] = decisions
	return clonePromotion(promotion), nil
}

// ResolveCollision returns the recorded collision decision of one staged row.
func (p *SurveyStagingBatchPromoter) ResolveCollision(batchID string, version int64, rowID string) (CollisionDecision, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	key := batchVersion{batchID: batchID, version: version}
	if _, ok := p.batches[key]; !ok {
		return CollisionDecision{}, ErrBatchNotFound
	}
	decision, ok := p.collisions[key][rowID]
	if !ok {
		return CollisionDecision{}, ErrRowNotFound
	}
	return decision, nil
}

// DiscardStaged drops one staged batch version without touching production.
func (p *SurveyStagingBatchPromoter) DiscardStaged(batchID string, version int64) (StagedBatch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	key := batchVersion{batchID: batchID, version: version}
	batch, ok := p.batches[key]
	if !ok {
		return StagedBatch{}, ErrBatchNotFound
	}
	if batch.State == BatchPromoted || batch.State == BatchDiscarded {
		return StagedBatch{}, ErrBatchState
	}
	batch.State = BatchDiscarded
	return cloneBatch(*batch), nil
}

// ListStaged returns every staged batch version ordered by batch and version.
func (p *SurveyStagingBatchPromoter) ListStaged() []StagedBatch {
	p.mu.RLock()
	defer p.mu.RUnlock()

	list := make([]StagedBatch, 0, len(p.batches))
	for _, batch := range p.batches {
		list = append(list, cloneBatch(*batch))
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].BatchID != list[j].BatchID {
			return list[i].BatchID < list[j].BatchID
		}
		return list[i].Version < list[j].Version
	})
	return list
}

// GetPromotion returns the recorded promotion of one batch version.
func (p *SurveyStagingBatchPromoter) GetPromotion(batchID string, version int64) (Promotion, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	promotion, ok := p.promotions[batchVersion{batchID: batchID, version: version}]
	if !ok {
		return Promotion{}, false
	}
	return clonePromotion(promotion), true
}

// ExplainCollision returns every collision decision recorded for one batch version.
func (p *SurveyStagingBatchPromoter) ExplainCollision(batchID string, version int64) []CollisionDecision {
	p.mu.RLock()
	defer p.mu.RUnlock()

	key := batchVersion{batchID: batchID, version: version}
	decisions := p.collisions[key]
	if len(decisions) == 0 {
		return nil
	}
	batch := p.batches[key]
	if batch == nil {
		rowIDs := make([]string, 0, len(decisions))
		for rowID := range decisions {
			rowIDs = append(rowIDs, rowID)
		}
		sort.Strings(rowIDs)
		result := make([]CollisionDecision, 0, len(rowIDs))
		for _, rowID := range rowIDs {
			result = append(result, decisions[rowID])
		}
		return result
	}
	result := make([]CollisionDecision, 0, len(decisions))
	seen := make(map[string]bool, len(decisions))
	for _, row := range batch.Rows {
		if decision, ok := decisions[row.RowID]; ok {
			result = append(result, decision)
			seen[row.RowID] = true
		}
	}
	if len(result) == len(decisions) {
		return result
	}
	rowIDs := make([]string, 0, len(decisions)-len(seen))
	for rowID := range decisions {
		if !seen[rowID] {
			rowIDs = append(rowIDs, rowID)
		}
	}
	sort.Strings(rowIDs)
	for _, rowID := range rowIDs {
		result = append(result, decisions[rowID])
	}
	return result
}

// SubmitOnline records one answer submitted directly to the production table.
func (p *SurveyStagingBatchPromoter) SubmitOnline(respondent string, submittedAt int64, answer string) (ProductionResponse, error) {
	if respondent == "" || submittedAt <= 0 || answer == "" {
		return ProductionResponse{}, ErrInvalidResponse
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	if existing, ok := p.production[respondent]; ok && existing.Source == SourceOnline {
		return ProductionResponse{}, ErrResponseExists
	}
	response := ProductionResponse{
		Respondent:  respondent,
		SubmittedAt: submittedAt,
		Answer:      answer,
		Source:      SourceOnline,
	}
	p.production[respondent] = response
	return response, nil
}

// ResponseOf returns the production answer of one respondent.
func (p *SurveyStagingBatchPromoter) ResponseOf(respondent string) (ProductionResponse, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	response, ok := p.production[respondent]
	return response, ok
}

// ProductionCount returns how many answers the production table holds.
func (p *SurveyStagingBatchPromoter) ProductionCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.production)
}

func (p *SurveyStagingBatchPromoter) initLocked() {
	if p.batches == nil {
		p.batches = make(map[batchVersion]*StagedBatch)
	}
	if p.promotions == nil {
		p.promotions = make(map[batchVersion]Promotion)
	}
	if p.collisions == nil {
		p.collisions = make(map[batchVersion]map[string]CollisionDecision)
	}
	if p.production == nil {
		p.production = make(map[string]ProductionResponse)
	}
}

func validateRows(rows []StagedRow) {
	earliest := make(map[string]int, len(rows))
	for i := range rows {
		rows[i].RejectReason = rowValidationReason(rows[i])
		if rows[i].Respondent == "" {
			continue
		}
		first, ok := earliest[rows[i].Respondent]
		if !ok || rows[i].SubmittedAt < rows[first].SubmittedAt {
			earliest[rows[i].Respondent] = i
		}
	}
	for i := range rows {
		if rows[i].RejectReason != "" || rows[i].Respondent == "" {
			continue
		}
		if earliest[rows[i].Respondent] != i {
			rows[i].RejectReason = ReasonDuplicateInBatch
		}
	}
}

func rowValidationReason(row StagedRow) string {
	switch {
	case row.RowID == "":
		return ReasonMissingRowID
	case row.Respondent == "":
		return ReasonMissingRespondent
	case row.SubmittedAt <= 0:
		return ReasonInvalidSubmitted
	case row.Answer == "":
		return ReasonEmptyAnswer
	default:
		return ""
	}
}

func anyRowRejected(rows []StagedRow) bool {
	for _, row := range rows {
		if row.RejectReason != "" {
			return true
		}
	}
	return false
}

func collisionReason(reason string, sameAnswer bool) string {
	if sameAnswer {
		return reason + ":same_answer"
	}
	return reason
}

func cloneRows(rows []StagedRow) []StagedRow {
	if rows == nil {
		return nil
	}
	cloned := make([]StagedRow, len(rows))
	copy(cloned, rows)
	return cloned
}

func cloneBatch(batch StagedBatch) StagedBatch {
	batch.Rows = cloneRows(batch.Rows)
	return batch
}

func clonePromotion(promotion Promotion) Promotion {
	if promotion.Rows == nil {
		return promotion
	}
	rows := make([]PromotionRow, len(promotion.Rows))
	copy(rows, promotion.Rows)
	promotion.Rows = rows
	return promotion
}
