package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// SurveyStatsSnapshotRegistry freezes statistical calibers and recomputes
// results from them.
type SurveyStatsSnapshotRegistry struct {
	weights   map[string][]QuestionWeight
	responses []responseRecord
	snapshots []Snapshot
	cache     map[string]StatsResult
}

// NewSurveyStatsSnapshotRegistry builds an empty registry.
func NewSurveyStatsSnapshotRegistry() *SurveyStatsSnapshotRegistry {
	return nil
}

// RegisterWeightVersion registers one immutable question weight version.
func (r *SurveyStatsSnapshotRegistry) RegisterWeightVersion(version string, weights []QuestionWeight) error {
	return errNotImplemented
}

// RecordResponse appends one response at the given response watermark.
func (r *SurveyStatsSnapshotRegistry) RecordResponse(seq int64, respondentID, questionID string, score float64) error {
	return errNotImplemented
}

// TakeSnapshot freezes the three-element caliber into a snapshot.
func (r *SurveyStatsSnapshotRegistry) TakeSnapshot(watermark int64, weightVersion, voidRuleVersion string) (Snapshot, error) {
	return Snapshot{}, errNotImplemented
}

// ComputeStats computes and publishes the result of one snapshot.
func (r *SurveyStatsSnapshotRegistry) ComputeStats(snapshotID string) (StatsResult, error) {
	return StatsResult{}, errNotImplemented
}

// Reproduce recomputes a snapshot from its original caliber.
func (r *SurveyStatsSnapshotRegistry) Reproduce(snapshotID string) (StatsResult, error) {
	return StatsResult{}, errNotImplemented
}

// CompareSnapshots lists entered, exited and changed questions.
func (r *SurveyStatsSnapshotRegistry) CompareSnapshots(fromID, toID string) (SnapshotDiff, error) {
	return SnapshotDiff{}, errNotImplemented
}

// ExplainDelta explains one question between two snapshots.
func (r *SurveyStatsSnapshotRegistry) ExplainDelta(fromID, toID, questionID string) (DeltaExplanation, error) {
	return DeltaExplanation{}, errNotImplemented
}

// ExportWithSnapshot exports figures carrying the snapshot identifier.
func (r *SurveyStatsSnapshotRegistry) ExportWithSnapshot(snapshotID string) (ExportBundle, error) {
	return ExportBundle{}, errNotImplemented
}

// ListSnapshots returns every snapshot in creation order.
func (r *SurveyStatsSnapshotRegistry) ListSnapshots() []Snapshot {
	return nil
}

// RetireSnapshot retires one snapshot while keeping it reproducible.
func (r *SurveyStatsSnapshotRegistry) RetireSnapshot(snapshotID string) (Snapshot, error) {
	return Snapshot{}, errNotImplemented
}

// GetSnapshot returns one snapshot copy.
func (r *SurveyStatsSnapshotRegistry) GetSnapshot(snapshotID string) (Snapshot, bool) {
	return Snapshot{}, false
}

// SnapshotCount returns how many snapshots exist.
func (r *SurveyStatsSnapshotRegistry) SnapshotCount() int {
	return 0
}
