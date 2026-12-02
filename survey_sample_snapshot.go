package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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
	scored     bool
	history    []int
}

type batchRecord struct {
	batchID      string
	state        string
	pool         map[string]Response
	order        []string
	strata       map[string][]string
	stratumNames []string
	samples      map[string]*sampleRecord
}

// SurveySampleSnapshotDraw 负责在冻结答卷池上分层抽样并维护评分快照。
type SurveySampleSnapshotDraw struct {
	mu      sync.Mutex
	batches map[string]*batchRecord
}

// NewSurveySampleSnapshotDraw 建立一个空的抽样台账。
func NewSurveySampleSnapshotDraw() *SurveySampleSnapshotDraw {
	return &SurveySampleSnapshotDraw{batches: make(map[string]*batchRecord)}
}

// FreezePool 冻结一个批次的答卷池。
func (d *SurveySampleSnapshotDraw) FreezePool(batchID string, responses []Response) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if batchID == "" {
		return ErrInvalidBatch
	}
	if _, ok := d.batches[batchID]; ok {
		return ErrPoolFrozen
	}
	if len(responses) == 0 {
		return ErrEmptyPool
	}

	batch := &batchRecord{
		batchID: batchID,
		state:   BatchFrozen,
		pool:    make(map[string]Response, len(responses)),
		strata:  make(map[string][]string),
		samples: make(map[string]*sampleRecord),
	}
	for _, resp := range responses {
		if resp.ResponseID == "" || resp.Stratum == "" || resp.Content == "" {
			return ErrInvalidResponse
		}
		if _, dup := batch.pool[resp.ResponseID]; dup {
			return ErrDuplicateResponse
		}
		batch.pool[resp.ResponseID] = resp
		batch.order = append(batch.order, resp.ResponseID)
		if _, ok := batch.strata[resp.Stratum]; !ok {
			batch.stratumNames = append(batch.stratumNames, resp.Stratum)
		}
		batch.strata[resp.Stratum] = append(batch.strata[resp.Stratum], resp.ResponseID)
	}
	sort.Strings(batch.stratumNames)
	d.batches[batchID] = batch
	return nil
}

// DrawSample 在冻结池上按分层比例抽取指定数量的答卷并生成评分快照。
func (d *SurveySampleSnapshotDraw) DrawSample(batchID string, size int) ([]Sample, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return nil, ErrUnknownBatch
	}
	remaining := len(batch.order) - len(batch.samples)
	if size <= 0 || size > remaining {
		return nil, ErrInvalidSize
	}

	quota := allocateQuota(batch, size)
	drawn := make([]Sample, 0, size)
	for _, stratum := range batch.stratumNames {
		need := quota[stratum]
		if need == 0 {
			continue
		}
		for _, responseID := range batch.strata[stratum] {
			if need == 0 {
				break
			}
			if _, taken := batch.samples[responseID]; taken {
				continue
			}
			drawn = append(drawn, batch.newSampleLocked(responseID))
			need--
		}
	}
	sort.Slice(drawn, func(i, j int) bool { return drawn[i].ResponseID < drawn[j].ResponseID })
	return drawn, nil
}

// allocateQuota 按各层冻结时人数比例把 size 个名额分配到各层，
// 使用最大余数法，并以各层尚未抽中的答卷数为上限，超出部分在
// 仍有剩余的层之间按层名顺序再分配。
func allocateQuota(batch *batchRecord, size int) map[string]int {
	quota := make(map[string]int, len(batch.stratumNames))
	type remainder struct {
		stratum string
		frac    float64
	}
	remainders := make([]remainder, 0, len(batch.stratumNames))
	total := float64(len(batch.order))
	assigned := 0
	for _, stratum := range batch.stratumNames {
		exact := float64(size) * float64(len(batch.strata[stratum])) / total
		base := int(exact)
		quota[stratum] = base
		assigned += base
		remainders = append(remainders, remainder{stratum: stratum, frac: exact - float64(base)})
	}
	sort.Slice(remainders, func(i, j int) bool {
		if remainders[i].frac != remainders[j].frac {
			return remainders[i].frac > remainders[j].frac
		}
		return remainders[i].stratum < remainders[j].stratum
	})
	for i := 0; assigned < size && i < len(remainders); i++ {
		quota[remainders[i].stratum]++
		assigned++
	}

	capacity := func(stratum string) int {
		free := 0
		for _, responseID := range batch.strata[stratum] {
			if _, taken := batch.samples[responseID]; !taken {
				free++
			}
		}
		return free
	}
	excess := 0
	for _, stratum := range batch.stratumNames {
		if cap := capacity(stratum); quota[stratum] > cap {
			excess += quota[stratum] - cap
			quota[stratum] = cap
		}
	}
	for excess > 0 {
		progressed := false
		for _, stratum := range batch.stratumNames {
			if excess == 0 {
				break
			}
			if quota[stratum] < capacity(stratum) {
				quota[stratum]++
				excess--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return quota
}

// newSampleLocked 为一份答卷生成版本 1 的评分快照，调用方须持有锁。
func (b *batchRecord) newSampleLocked(responseID string) Sample {
	resp := b.pool[responseID]
	rec := &sampleRecord{
		responseID: responseID,
		stratum:    resp.Stratum,
		content:    resp.Content,
		version:    1,
		state:      SampleOpen,
	}
	b.samples[responseID] = rec
	b.state = BatchDrawn
	return rec.toSample(b)
}

func (r *sampleRecord) toSample(b *batchRecord) Sample {
	return Sample{
		BatchID:         b.batchID,
		ResponseID:      r.responseID,
		Stratum:         r.stratum,
		SnapshotContent: r.content,
		SnapshotVersion: r.version,
		State:           r.state,
		Score:           r.score,
	}
}

// MarkSampled 把一份已抽中的答卷登记为已抽样并生成评分快照。
func (d *SurveySampleSnapshotDraw) MarkSampled(batchID, responseID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return ErrUnknownBatch
	}
	if _, ok := batch.pool[responseID]; !ok {
		return ErrInvalidResponse
	}
	if _, ok := batch.samples[responseID]; ok {
		return ErrAlreadySampled
	}
	batch.newSampleLocked(responseID)
	return nil
}

// ListSample 返回批次内所有抽样记录。
func (d *SurveySampleSnapshotDraw) ListSample(batchID string) []Sample {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return nil
	}
	samples := make([]Sample, 0, len(batch.samples))
	for _, rec := range batch.samples {
		samples = append(samples, rec.toSample(batch))
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].ResponseID < samples[j].ResponseID })
	return samples
}

// ReopenForReview 为已过期的快照重新抽样并生成新版本快照。
func (d *SurveySampleSnapshotDraw) ReopenForReview(batchID, responseID string) (Sample, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return Sample{}, ErrUnknownBatch
	}
	rec, ok := batch.samples[responseID]
	if !ok {
		return Sample{}, ErrNotSampled
	}
	if rec.state != SampleExpired {
		return Sample{}, ErrNotExpired
	}
	if rec.scored {
		rec.history = append(rec.history, rec.score)
	}
	rec.content = batch.pool[responseID].Content
	rec.version++
	rec.state = SampleOpen
	rec.score = 0
	rec.scored = false
	return rec.toSample(batch), nil
}

// RecordScore 给当前有效快照录入评分。
func (d *SurveySampleSnapshotDraw) RecordScore(batchID, responseID string, score int) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return ErrUnknownBatch
	}
	rec, ok := batch.samples[responseID]
	if !ok {
		return ErrNotSampled
	}
	if score < 0 || score > 100 {
		return ErrInvalidScore
	}
	if rec.state == SampleExpired {
		return ErrSnapshotExpired
	}
	if rec.state == SampleScored {
		return ErrAlreadyScored
	}
	rec.score = score
	rec.scored = true
	rec.state = SampleScored
	return nil
}

// ExplainStratum 返回某一层的样本总量、已抽中数与剩余数。
func (d *SurveySampleSnapshotDraw) ExplainStratum(batchID, stratum string) (StratumReport, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return StratumReport{}, ErrUnknownBatch
	}
	members, ok := batch.strata[stratum]
	if !ok {
		return StratumReport{}, ErrUnknownStratum
	}
	sampled := 0
	for _, responseID := range members {
		if _, taken := batch.samples[responseID]; taken {
			sampled++
		}
	}
	return StratumReport{
		Stratum:    stratum,
		Population: len(members),
		Sampled:    sampled,
		Remaining:  len(members) - sampled,
	}, nil
}

// GetSnapshotState 返回某份答卷当前快照的内容与状态。
func (d *SurveySampleSnapshotDraw) GetSnapshotState(batchID, responseID string) (SnapshotState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return SnapshotState{}, ErrUnknownBatch
	}
	rec, ok := batch.samples[responseID]
	if !ok {
		return SnapshotState{}, ErrNotSampled
	}
	return SnapshotState{
		ResponseID:      rec.responseID,
		Content:         rec.content,
		SnapshotVersion: rec.version,
		State:           rec.state,
		Score:           rec.score,
		Expired:         rec.state == SampleExpired,
	}, nil
}

// CorrectResponse 更正答卷正文，已抽中的快照随之标记过期。
func (d *SurveySampleSnapshotDraw) CorrectResponse(batchID, responseID, content string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return ErrUnknownBatch
	}
	resp, ok := batch.pool[responseID]
	if !ok {
		return ErrInvalidResponse
	}
	resp.Content = content
	batch.pool[responseID] = resp
	if rec, ok := batch.samples[responseID]; ok && rec.state != SampleExpired {
		rec.state = SampleExpired
	}
	return nil
}

// ScoreHistory 返回某份答卷历次快照留下的评分。
func (d *SurveySampleSnapshotDraw) ScoreHistory(batchID, responseID string) []int {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return nil
	}
	rec, ok := batch.samples[responseID]
	if !ok || len(rec.history) == 0 {
		return nil
	}
	history := make([]int, len(rec.history))
	copy(history, rec.history)
	return history
}

// BatchState 返回批次当前状态。
func (d *SurveySampleSnapshotDraw) BatchState(batchID string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	batch, ok := d.batches[batchID]
	if !ok {
		return "", ErrUnknownBatch
	}
	return batch.state, nil
}
