package task

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

var (
	ErrInvalidWeightVersion = errors.New("invalid question weight version")
	ErrWeightVersionExists  = errors.New("question weight version already registered")
	ErrUnknownWeightVersion = errors.New("unknown question weight version")
	ErrInvalidWeight        = errors.New("invalid question weight")
	ErrInvalidResponse      = errors.New("invalid response record")
	ErrInvalidWatermark     = errors.New("invalid watermark")
	ErrUnknownVoidRule      = errors.New("unknown void rule version")
	ErrSnapshotNotFound     = errors.New("snapshot not found")
	ErrSnapshotRetired      = errors.New("snapshot is retired")
	ErrSameSnapshot         = errors.New("cannot compare a snapshot with itself")
	ErrQuestionNotFound     = errors.New("question not found in either snapshot")
)

// Void rule versions understood by the registry.
const (
	VoidRuleKeepAll         = "keep-all"
	VoidRuleDropNonPositive = "drop-nonpositive"
)

// Snapshot status values.
const (
	SnapshotDraft      = "draft"
	SnapshotPublished  = "published"
	SnapshotSuperseded = "superseded"
	SnapshotRetired    = "retired"
)

// QuestionWeight is one question with the weight assigned by a weight version.
type QuestionWeight struct {
	QuestionID string
	Weight     float64
}

// Snapshot is one statistical caliber frozen from a response watermark, a
// question weight version and a void rule version.
type Snapshot struct {
	ID              string
	Watermark       int64
	WeightVersion   string
	VoidRuleVersion string
	Status          string
}

// QuestionStat is the per-question result under one snapshot.
type QuestionStat struct {
	QuestionID string
	Weight     float64
	ValidCount int
	Score      float64
}

// StatsResult is one computed statistics result belonging to a snapshot.
type StatsResult struct {
	SnapshotID    string
	QuestionCount int
	ResponseCount int
	Total         float64
	Questions     []QuestionStat
}

// SnapshotDelta is one question whose score differs between two snapshots.
type SnapshotDelta struct {
	QuestionID string
	FromCount  int
	ToCount    int
	FromScore  float64
	ToScore    float64
}

// SnapshotDiff lists what entered, what exited and what changed between two
// snapshots.
type SnapshotDiff struct {
	FromID  string
	ToID    string
	Entered []string
	Exited  []string
	Changed []SnapshotDelta
}

// ExportedNumber is one exported figure carrying the snapshot it belongs to.
type ExportedNumber struct {
	Name       string
	Value      float64
	SnapshotID string
}

// ExportBundle is one export of a snapshot.
type ExportBundle struct {
	SnapshotID string
	Numbers    []ExportedNumber
}

// DeltaExplanation explains how one question moved between two snapshots.
type DeltaExplanation struct {
	QuestionID string
	Kind       string
	FromCount  int
	ToCount    int
	FromScore  float64
	ToScore    float64
}

type responseRecord struct {
	seq          int64
	respondentID string
	questionID   string
	score        float64
}

type snapshotCaliber struct {
	watermark       int64
	weightVersion   string
	voidRuleVersion string
}

// SurveyStatsSnapshotRegistry freezes statistical calibers and recomputes
// results from them.
type SurveyStatsSnapshotRegistry struct {
	mu sync.Mutex

	weights      map[string][]QuestionWeight
	responses    []responseRecord
	responseSeqs map[int64]struct{}

	snapshots       []Snapshot
	snapshotIndex   map[string]int
	snapshotByCalib map[snapshotCaliber]string
	snapshotRecords map[string][]responseRecord
	cache           map[string]StatsResult
}

// NewSurveyStatsSnapshotRegistry builds an empty registry.
func NewSurveyStatsSnapshotRegistry() *SurveyStatsSnapshotRegistry {
	return &SurveyStatsSnapshotRegistry{
		weights:         make(map[string][]QuestionWeight),
		responseSeqs:    make(map[int64]struct{}),
		snapshotIndex:   make(map[string]int),
		snapshotByCalib: make(map[snapshotCaliber]string),
		snapshotRecords: make(map[string][]responseRecord),
		cache:           make(map[string]StatsResult),
	}
}

// RegisterWeightVersion registers one immutable question weight version.
func (r *SurveyStatsSnapshotRegistry) RegisterWeightVersion(version string, weights []QuestionWeight) error {
	if strings.TrimSpace(version) == "" {
		return ErrInvalidWeightVersion
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.weights[version]; exists {
		return ErrWeightVersionExists
	}
	if len(weights) == 0 {
		return ErrInvalidWeightVersion
	}

	seen := make(map[string]struct{}, len(weights))
	copied := make([]QuestionWeight, len(weights))
	for i, weight := range weights {
		if strings.TrimSpace(weight.QuestionID) == "" ||
			math.IsNaN(weight.Weight) ||
			math.IsInf(weight.Weight, 0) ||
			weight.Weight < 0 {
			return ErrInvalidWeight
		}
		if _, exists := seen[weight.QuestionID]; exists {
			return ErrInvalidWeight
		}
		seen[weight.QuestionID] = struct{}{}
		copied[i] = weight
	}

	r.weights[version] = copied
	return nil
}

// RecordResponse appends one response at the given response watermark.
func (r *SurveyStatsSnapshotRegistry) RecordResponse(seq int64, respondentID, questionID string, score float64) error {
	if seq <= 0 ||
		strings.TrimSpace(respondentID) == "" ||
		strings.TrimSpace(questionID) == "" ||
		math.IsNaN(score) ||
		math.IsInf(score, 0) ||
		score < 0 ||
		score > 100 {
		return ErrInvalidResponse
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.responseSeqs[seq]; exists {
		return ErrInvalidResponse
	}

	r.responses = append(r.responses, responseRecord{
		seq:          seq,
		respondentID: respondentID,
		questionID:   questionID,
		score:        score,
	})
	r.responseSeqs[seq] = struct{}{}
	return nil
}

// TakeSnapshot freezes the three-element caliber into a snapshot.
func (r *SurveyStatsSnapshotRegistry) TakeSnapshot(watermark int64, weightVersion, voidRuleVersion string) (Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.weights[weightVersion]; !exists {
		return Snapshot{}, ErrUnknownWeightVersion
	}
	if voidRuleVersion != VoidRuleKeepAll && voidRuleVersion != VoidRuleDropNonPositive {
		return Snapshot{}, ErrUnknownVoidRule
	}
	if watermark < 0 {
		return Snapshot{}, ErrInvalidWatermark
	}

	caliber := snapshotCaliber{
		watermark:       watermark,
		weightVersion:   weightVersion,
		voidRuleVersion: voidRuleVersion,
	}
	if snapshotID, exists := r.snapshotByCalib[caliber]; exists {
		return r.snapshots[r.snapshotIndex[snapshotID]], nil
	}

	for i := range r.snapshots {
		if r.snapshots[i].Status == SnapshotPublished {
			r.snapshots[i].Status = SnapshotSuperseded
		}
	}

	snapshot := Snapshot{
		ID:              fmt.Sprintf("snap-%d", len(r.snapshots)+1),
		Watermark:       watermark,
		WeightVersion:   weightVersion,
		VoidRuleVersion: voidRuleVersion,
		Status:          SnapshotDraft,
	}

	records := make([]responseRecord, 0, len(r.responses))
	for _, response := range r.responses {
		if response.seq <= watermark {
			records = append(records, response)
		}
	}

	r.snapshotIndex[snapshot.ID] = len(r.snapshots)
	r.snapshotByCalib[caliber] = snapshot.ID
	r.snapshotRecords[snapshot.ID] = records
	r.snapshots = append(r.snapshots, snapshot)
	return snapshot, nil
}

// ComputeStats computes and publishes the result of one snapshot.
func (r *SurveyStatsSnapshotRegistry) ComputeStats(snapshotID string) (StatsResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, ok := r.snapshotLocked(snapshotID)
	if !ok {
		return StatsResult{}, ErrSnapshotNotFound
	}
	if snapshot.Status == SnapshotRetired {
		return StatsResult{}, ErrSnapshotRetired
	}
	if cached, ok := r.cache[snapshotID]; ok {
		return copyStatsResult(cached), nil
	}

	result, err := r.computeLocked(snapshot)
	if err != nil {
		return StatsResult{}, err
	}
	if snapshot.Status == SnapshotDraft {
		for i := range r.snapshots {
			if r.snapshots[i].Status == SnapshotPublished {
				r.snapshots[i].Status = SnapshotSuperseded
			}
		}
		index := r.snapshotIndex[snapshotID]
		r.snapshots[index].Status = SnapshotPublished
	}
	r.cache[snapshotID] = copyStatsResult(result)
	return result, nil
}

// Reproduce recomputes a snapshot from its original caliber.
func (r *SurveyStatsSnapshotRegistry) Reproduce(snapshotID string) (StatsResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, ok := r.snapshotLocked(snapshotID)
	if !ok {
		return StatsResult{}, ErrSnapshotNotFound
	}
	return r.computeLocked(snapshot)
}

// CompareSnapshots lists entered, exited and changed questions.
func (r *SurveyStatsSnapshotRegistry) CompareSnapshots(fromID, toID string) (SnapshotDiff, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	from, fromOK := r.snapshotLocked(fromID)
	to, toOK := r.snapshotLocked(toID)
	if !fromOK || !toOK {
		return SnapshotDiff{}, ErrSnapshotNotFound
	}
	if fromID == toID {
		return SnapshotDiff{}, ErrSameSnapshot
	}

	fromResult, err := r.computeLocked(from)
	if err != nil {
		return SnapshotDiff{}, err
	}
	toResult, err := r.computeLocked(to)
	if err != nil {
		return SnapshotDiff{}, err
	}

	fromQuestions := questionStatsByID(fromResult.Questions)
	toQuestions := questionStatsByID(toResult.Questions)

	diff := SnapshotDiff{
		FromID: fromID,
		ToID:   toID,
	}

	for _, stat := range toResult.Questions {
		if _, exists := fromQuestions[stat.QuestionID]; !exists {
			diff.Entered = append(diff.Entered, stat.QuestionID)
		}
	}
	for _, stat := range fromResult.Questions {
		if _, exists := toQuestions[stat.QuestionID]; !exists {
			diff.Exited = append(diff.Exited, stat.QuestionID)
			continue
		}
		if stat.Score != toQuestions[stat.QuestionID].Score {
			toStat := toQuestions[stat.QuestionID]
			diff.Changed = append(diff.Changed, SnapshotDelta{
				QuestionID: stat.QuestionID,
				FromCount:  stat.ValidCount,
				ToCount:    toStat.ValidCount,
				FromScore:  stat.Score,
				ToScore:    toStat.Score,
			})
		}
	}

	return diff, nil
}

// ExplainDelta explains one question between two snapshots.
func (r *SurveyStatsSnapshotRegistry) ExplainDelta(fromID, toID, questionID string) (DeltaExplanation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	from, fromOK := r.snapshotLocked(fromID)
	to, toOK := r.snapshotLocked(toID)
	if !fromOK || !toOK {
		return DeltaExplanation{}, ErrSnapshotNotFound
	}
	if fromID == toID {
		return DeltaExplanation{}, ErrSameSnapshot
	}

	fromResult, err := r.computeLocked(from)
	if err != nil {
		return DeltaExplanation{}, err
	}
	toResult, err := r.computeLocked(to)
	if err != nil {
		return DeltaExplanation{}, err
	}

	fromStat, fromExists := questionStatsByID(fromResult.Questions)[questionID]
	toStat, toExists := questionStatsByID(toResult.Questions)[questionID]
	if !fromExists && !toExists {
		return DeltaExplanation{}, ErrQuestionNotFound
	}

	explanation := DeltaExplanation{
		QuestionID: questionID,
		FromCount:  fromStat.ValidCount,
		ToCount:    toStat.ValidCount,
		FromScore:  fromStat.Score,
		ToScore:    toStat.Score,
	}
	switch {
	case !fromExists:
		explanation.Kind = "entered"
	case !toExists:
		explanation.Kind = "exited"
	case fromStat.Score != toStat.Score:
		explanation.Kind = "changed"
	default:
		explanation.Kind = "unchanged"
	}
	return explanation, nil
}

// ExportWithSnapshot exports figures carrying the snapshot identifier.
func (r *SurveyStatsSnapshotRegistry) ExportWithSnapshot(snapshotID string) (ExportBundle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, ok := r.snapshotLocked(snapshotID)
	if !ok {
		return ExportBundle{}, ErrSnapshotNotFound
	}
	result, err := r.computeLocked(snapshot)
	if err != nil {
		return ExportBundle{}, err
	}

	bundle := ExportBundle{
		SnapshotID: snapshotID,
		Numbers:    make([]ExportedNumber, 0, len(result.Questions)+1),
	}
	for _, stat := range result.Questions {
		bundle.Numbers = append(bundle.Numbers, ExportedNumber{
			Name:       stat.QuestionID,
			Value:      stat.Score,
			SnapshotID: snapshotID,
		})
	}
	bundle.Numbers = append(bundle.Numbers, ExportedNumber{
		Name:       "total",
		Value:      result.Total,
		SnapshotID: snapshotID,
	})
	return bundle, nil
}

// ListSnapshots returns every snapshot in creation order.
func (r *SurveyStatsSnapshotRegistry) ListSnapshots() []Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshots := make([]Snapshot, len(r.snapshots))
	copy(snapshots, r.snapshots)
	return snapshots
}

// RetireSnapshot retires one snapshot while keeping it reproducible.
func (r *SurveyStatsSnapshotRegistry) RetireSnapshot(snapshotID string) (Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	index, ok := r.snapshotIndex[snapshotID]
	if !ok {
		return Snapshot{}, ErrSnapshotNotFound
	}
	if r.snapshots[index].Status == SnapshotRetired {
		return Snapshot{}, ErrSnapshotRetired
	}
	r.snapshots[index].Status = SnapshotRetired
	return r.snapshots[index], nil
}

// GetSnapshot returns one snapshot copy.
func (r *SurveyStatsSnapshotRegistry) GetSnapshot(snapshotID string) (Snapshot, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot, ok := r.snapshotLocked(snapshotID)
	return snapshot, ok
}

// SnapshotCount returns how many snapshots exist.
func (r *SurveyStatsSnapshotRegistry) SnapshotCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.snapshots)
}

func (r *SurveyStatsSnapshotRegistry) snapshotLocked(snapshotID string) (Snapshot, bool) {
	index, ok := r.snapshotIndex[snapshotID]
	if !ok {
		return Snapshot{}, false
	}
	return r.snapshots[index], true
}

func (r *SurveyStatsSnapshotRegistry) computeLocked(snapshot Snapshot) (StatsResult, error) {
	weights, ok := r.weights[snapshot.WeightVersion]
	if !ok {
		return StatsResult{}, ErrUnknownWeightVersion
	}
	if snapshot.VoidRuleVersion != VoidRuleKeepAll && snapshot.VoidRuleVersion != VoidRuleDropNonPositive {
		return StatsResult{}, ErrUnknownVoidRule
	}

	result := StatsResult{
		SnapshotID:    snapshot.ID,
		QuestionCount: len(weights),
		Questions:     make([]QuestionStat, len(weights)),
	}
	questionIndexes := make(map[string]int, len(weights))
	sums := make([]float64, len(weights))
	for i, weight := range weights {
		result.Questions[i] = QuestionStat{
			QuestionID: weight.QuestionID,
			Weight:     weight.Weight,
		}
		questionIndexes[weight.QuestionID] = i
	}

	for _, response := range r.snapshotRecords[snapshot.ID] {
		if response.seq > snapshot.Watermark {
			continue
		}
		if snapshot.VoidRuleVersion == VoidRuleDropNonPositive && response.score <= 0 {
			continue
		}
		index, exists := questionIndexes[response.questionID]
		if !exists {
			continue
		}

		result.Questions[index].ValidCount++
		sums[index] += response.score
		result.ResponseCount++
	}

	var weightedSum float64
	var weightSum float64
	for i := range result.Questions {
		stat := &result.Questions[i]
		if stat.ValidCount > 0 {
			stat.Score = sums[i] / float64(stat.ValidCount)
			weightedSum += stat.Score * stat.Weight
			weightSum += stat.Weight
		}
	}
	if weightSum > 0 {
		result.Total = weightedSum / weightSum
	}
	return result, nil
}

func questionStatsByID(stats []QuestionStat) map[string]QuestionStat {
	byID := make(map[string]QuestionStat, len(stats))
	for _, stat := range stats {
		byID[stat.QuestionID] = stat
	}
	return byID
}

func copyStatsResult(result StatsResult) StatsResult {
	copied := result
	if result.Questions != nil {
		copied.Questions = make([]QuestionStat, len(result.Questions))
		copy(copied.Questions, result.Questions)
	}
	return copied
}
