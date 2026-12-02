package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBatch      = errors.New("batch id is required")
	ErrEmptyPool         = errors.New("response pool is empty")
	ErrInvalidResponse   = errors.New("response is invalid")
	ErrDuplicateResponse = errors.New("duplicate response id in pool")
	ErrPoolFrozen        = errors.New("pool already frozen")
	ErrNotFrozen         = errors.New("pool is not frozen")
	ErrUnknownBatch      = errors.New("batch not found")
	ErrInvalidSize       = errors.New("invalid sample size")
	ErrNotSampled        = errors.New("response is not sampled in this batch")
	ErrAlreadySampled    = errors.New("response already sampled in this batch")
	ErrInvalidScore      = errors.New("score must be between 0 and 100")
	ErrAlreadyScored     = errors.New("snapshot already scored")
	ErrSnapshotExpired   = errors.New("snapshot expired")
	ErrNotExpired        = errors.New("snapshot is not expired")
	ErrUnknownStratum    = errors.New("stratum not found")
)

const (
	BatchFrozen = "frozen"
	BatchDrawn  = "drawn"

	SampleOpen    = "open"
	SampleScored  = "scored"
	SampleExpired = "expired"
)

// Response 是冻结答卷池里的一份答卷，Content 为冻结时可见的正文。
type Response struct {
	ResponseID string
	Stratum    string
	Content    string
	Revision   int
}

// Sample 是一次抽样结果，SnapshotContent 是抽中时刻的只读副本。
type Sample struct {
	BatchID         string
	ResponseID      string
	Stratum         string
	SnapshotContent string
	SnapshotVersion int
	State           string
	Score           int
}

// SnapshotState 描述某份答卷当前快照的状态。
type SnapshotState struct {
	ResponseID      string
	Content         string
	SnapshotVersion int
	State           string
	Score           int
	Expired         bool
}

// StratumReport 是某一层的抽中与剩余情况。
type StratumReport struct {
	Stratum    string
	Population int
	Sampled    int
	Remaining  int
}

type sampleRecord struct {
	responseID string
	stratum    string
	content    string
	version    int
	state      string
	score      int
	history    []int
}

type batchRecord struct {
	state   string
	pool    map[string]Response
	order   []string
	samples map[string]*sampleRecord
}

// SurveySampleSnapshotDraw 负责在冻结答卷池上分层抽样并维护评分快照。
type SurveySampleSnapshotDraw struct {
	mu      sync.Mutex
	batches map[string]*batchRecord
}

// NewSurveySampleSnapshotDraw 建立一个空的抽样台账。
func NewSurveySampleSnapshotDraw() *SurveySampleSnapshotDraw {
	return &SurveySampleSnapshotDraw{}
}

// FreezePool 冻结一个批次的答卷池。
func (d *SurveySampleSnapshotDraw) FreezePool(batchID string, responses []Response) error {
	return errNotImplemented
}

// DrawSample 在冻结池上按分层比例抽取指定数量的答卷并生成评分快照。
func (d *SurveySampleSnapshotDraw) DrawSample(batchID string, size int) ([]Sample, error) {
	return nil, errNotImplemented
}

// MarkSampled 把一份已抽中的答卷登记为已抽样并生成评分快照。
func (d *SurveySampleSnapshotDraw) MarkSampled(batchID, responseID string) error {
	return errNotImplemented
}

// ListSample 返回批次内所有抽样记录。
func (d *SurveySampleSnapshotDraw) ListSample(batchID string) []Sample {
	return nil
}

// ReopenForReview 为已过期的快照重新抽样并生成新版本快照。
func (d *SurveySampleSnapshotDraw) ReopenForReview(batchID, responseID string) (Sample, error) {
	return Sample{}, errNotImplemented
}

// RecordScore 给当前有效快照录入评分。
func (d *SurveySampleSnapshotDraw) RecordScore(batchID, responseID string, score int) error {
	return errNotImplemented
}

// ExplainStratum 返回某一层的样本总量、已抽中数与剩余数。
func (d *SurveySampleSnapshotDraw) ExplainStratum(batchID, stratum string) (StratumReport, error) {
	return StratumReport{}, errNotImplemented
}

// GetSnapshotState 返回某份答卷当前快照的内容与状态。
func (d *SurveySampleSnapshotDraw) GetSnapshotState(batchID, responseID string) (SnapshotState, error) {
	return SnapshotState{}, errNotImplemented
}

// CorrectResponse 更正答卷正文，已抽中的快照随之标记过期。
func (d *SurveySampleSnapshotDraw) CorrectResponse(batchID, responseID, content string) error {
	return errNotImplemented
}

// ScoreHistory 返回某份答卷历次快照留下的评分。
func (d *SurveySampleSnapshotDraw) ScoreHistory(batchID, responseID string) []int {
	return nil
}

// BatchState 返回批次当前状态。
func (d *SurveySampleSnapshotDraw) BatchState(batchID string) (string, error) {
	return "", errNotImplemented
}
