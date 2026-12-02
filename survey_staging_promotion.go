package task

import "errors"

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
}

// NewSurveyStagingBatchPromoter builds an empty promoter.
func NewSurveyStagingBatchPromoter() *SurveyStagingBatchPromoter {
	return &SurveyStagingBatchPromoter{}
}

// StageBatch places one batch version into the shadow area.
func (p *SurveyStagingBatchPromoter) StageBatch(batchID string, version int64, rows []StagedRow, at int64) (StagedBatch, error) {
	return StagedBatch{}, errNotImplemented
}

// ValidateStaged runs the full validation of one staged batch version.
func (p *SurveyStagingBatchPromoter) ValidateStaged(batchID string, version int64, at int64) (StagedBatch, error) {
	return StagedBatch{}, errNotImplemented
}

// PromoteBatch atomically promotes one validated batch version into production.
func (p *SurveyStagingBatchPromoter) PromoteBatch(batchID string, version int64, at int64) (Promotion, error) {
	return Promotion{}, errNotImplemented
}

// ResolveCollision returns the recorded collision decision of one staged row.
func (p *SurveyStagingBatchPromoter) ResolveCollision(batchID string, version int64, rowID string) (CollisionDecision, error) {
	return CollisionDecision{}, errNotImplemented
}

// DiscardStaged drops one staged batch version without touching production.
func (p *SurveyStagingBatchPromoter) DiscardStaged(batchID string, version int64) (StagedBatch, error) {
	return StagedBatch{}, errNotImplemented
}

// ListStaged returns every staged batch version ordered by batch and version.
func (p *SurveyStagingBatchPromoter) ListStaged() []StagedBatch {
	return nil
}

// GetPromotion returns the recorded promotion of one batch version.
func (p *SurveyStagingBatchPromoter) GetPromotion(batchID string, version int64) (Promotion, bool) {
	return Promotion{}, false
}

// ExplainCollision returns every collision decision recorded for one batch version.
func (p *SurveyStagingBatchPromoter) ExplainCollision(batchID string, version int64) []CollisionDecision {
	return nil
}

// SubmitOnline records one answer submitted directly to the production table.
func (p *SurveyStagingBatchPromoter) SubmitOnline(respondent string, submittedAt int64, answer string) (ProductionResponse, error) {
	return ProductionResponse{}, errNotImplemented
}

// ResponseOf returns the production answer of one respondent.
func (p *SurveyStagingBatchPromoter) ResponseOf(respondent string) (ProductionResponse, bool) {
	return ProductionResponse{}, false
}

// ProductionCount returns how many answers the production table holds.
func (p *SurveyStagingBatchPromoter) ProductionCount() int {
	return 0
}
