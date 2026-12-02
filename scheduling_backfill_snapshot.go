package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidPlan       = errors.New("invalid plan id")
	ErrInvalidDefinition = errors.New("invalid plan definition")
	ErrNoDefinition      = errors.New("no definition effective at the nominal instant")
	ErrPlanNotFound      = errors.New("plan has no published definition")
	ErrBatchExists       = errors.New("backfill batch already exists")
	ErrBatchNotFound     = errors.New("backfill batch not found")
	ErrInvalidBackfill   = errors.New("invalid backfill window or options")
	ErrBackfillCompleted = errors.New("backfill batch already completed")
	ErrSnapshotCorrupt   = errors.New("snapshot is corrupt")
)

const (
	// MaxBackfillConcurrency is the hard ceiling for one backfill batch.
	MaxBackfillConcurrency = 4

	BatchStatusPlanned   = "planned"
	BatchStatusCompleted = "completed"

	SkipReasonNoDefinition = "no_definition"

	snapshotFormat        = "scheduling-backfill-snapshot"
	snapshotFormatVersion = 1
)

// PlanDefinition is one immutable generation of a plan definition.
type PlanDefinition struct {
	PlanID      string
	Version     int
	EffectiveAt int64
	Slots       []string
}

// PlanPoint is one materialized plan point pinned to a definition version.
type PlanPoint struct {
	PlanID        string
	NominalAt     int64
	PinnedVersion int
}

// BackfillResult is the replayed or skipped outcome for one nominal instant.
type BackfillResult struct {
	NominalAt int64
	Version   int
	Slots     []string
	Skipped   bool
	Reason    string
}

// BackfillBatch is one independent replay batch over a past window.
type BackfillBatch struct {
	BatchID     string
	PlanID      string
	From        int64
	To          int64
	Step        int64
	Source      string
	Concurrency int
	Status      string
	Results     []BackfillResult
}

// PlanStats only counts points materialized by normal plan activity.
type PlanStats struct {
	PlanID       string
	Materialized int
}

type pointKey struct {
	planID    string
	nominalAt int64
}

// SchedulingBackfillSnapshot owns plan definition generations, materialized
// points and backfill batches. All public operations observe one complete
// state protected by mu.
type SchedulingBackfillSnapshot struct {
	mu sync.RWMutex

	definitions map[string][]PlanDefinition
	points      map[pointKey]PlanPoint
	batches     map[string]BackfillBatch
	batchOrder  []string
}

// NewSchedulingBackfillSnapshot returns an empty store.
func NewSchedulingBackfillSnapshot() *SchedulingBackfillSnapshot {
	return &SchedulingBackfillSnapshot{
		definitions: make(map[string][]PlanDefinition),
		points:      make(map[pointKey]PlanPoint),
		batches:     make(map[string]BackfillBatch),
	}
}

// PublishDefinition appends a new definition generation for a plan.
func (s *SchedulingBackfillSnapshot) PublishDefinition(planID string, effectiveAt int64, slots []string) (PlanDefinition, error) {
	if err := validateDefinitionInput(planID, slots); err != nil {
		return PlanDefinition{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitializedLocked()

	version := len(s.definitions[planID]) + 1
	def := PlanDefinition{
		PlanID:      planID,
		Version:     version,
		EffectiveAt: effectiveAt,
		Slots:       append([]string(nil), slots...),
	}
	s.definitions[planID] = append(s.definitions[planID], def)
	return cloneDefinition(def), nil
}

// Materialize pins the definition effective at the nominal instant.
func (s *SchedulingBackfillSnapshot) Materialize(planID string, nominalAt int64) (PlanPoint, error) {
	if strings.TrimSpace(planID) == "" {
		return PlanPoint{}, ErrInvalidPlan
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitializedLocked()

	key := pointKey{planID: planID, nominalAt: nominalAt}
	if point, ok := s.points[key]; ok {
		return point, nil
	}

	defs, ok := s.definitions[planID]
	if !ok {
		return PlanPoint{}, ErrPlanNotFound
	}
	def, ok := selectDefinitionLocked(defs, nominalAt)
	if !ok {
		return PlanPoint{}, ErrNoDefinition
	}

	point := PlanPoint{
		PlanID:        planID,
		NominalAt:     nominalAt,
		PinnedVersion: def.Version,
	}
	s.points[key] = point
	return point, nil
}

// SelectDefinition reports the definition effective at the nominal instant.
func (s *SchedulingBackfillSnapshot) SelectDefinition(planID string, nominalAt int64) (PlanDefinition, error) {
	if strings.TrimSpace(planID) == "" {
		return PlanDefinition{}, ErrInvalidPlan
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	defs, ok := s.definitions[planID]
	if !ok {
		return PlanDefinition{}, ErrPlanNotFound
	}
	def, ok := selectDefinitionLocked(defs, nominalAt)
	if !ok {
		return PlanDefinition{}, ErrNoDefinition
	}
	return def, nil
}

// PlanBackfill registers an independent backfill batch.
func (s *SchedulingBackfillSnapshot) PlanBackfill(batchID, planID string, from, to, step int64, source string, concurrency int) (BackfillBatch, error) {
	if err := validateBackfillInput(batchID, planID, from, to, step, source, concurrency); err != nil {
		return BackfillBatch{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitializedLocked()

	if _, ok := s.definitions[planID]; !ok {
		return BackfillBatch{}, ErrPlanNotFound
	}
	if _, ok := s.batches[batchID]; ok {
		return BackfillBatch{}, ErrBatchExists
	}

	batch := BackfillBatch{
		BatchID:     batchID,
		PlanID:      planID,
		From:        from,
		To:          to,
		Step:        step,
		Source:      source,
		Concurrency: concurrency,
		Status:      BatchStatusPlanned,
	}
	s.batches[batchID] = batch
	s.batchOrder = append(s.batchOrder, batchID)
	return cloneBatch(batch), nil
}

// RunBackfill replays every nominal instant in the batch with its own version.
func (s *SchedulingBackfillSnapshot) RunBackfill(batchID string) (BackfillBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureInitializedLocked()

	batch, ok := s.batches[batchID]
	if !ok {
		return BackfillBatch{}, ErrBatchNotFound
	}
	if batch.Status == BatchStatusCompleted {
		return BackfillBatch{}, ErrBackfillCompleted
	}
	if batch.Status != BatchStatusPlanned {
		return BackfillBatch{}, ErrInvalidBackfill
	}

	defs := s.definitions[batch.PlanID]
	results := make([]BackfillResult, 0)
	for nominalAt := batch.From; ; {
		if def, ok := selectDefinitionLocked(defs, nominalAt); ok {
			results = append(results, BackfillResult{
				NominalAt: nominalAt,
				Version:   def.Version,
				Slots:     append([]string(nil), def.Slots...),
			})
		} else {
			results = append(results, BackfillResult{
				NominalAt: nominalAt,
				Skipped:   true,
				Reason:    SkipReasonNoDefinition,
			})
		}

		next, more := nextInstant(nominalAt, batch.To, batch.Step)
		if !more {
			break
		}
		nominalAt = next
	}

	batch.Results = results
	batch.Status = BatchStatusCompleted
	s.batches[batchID] = batch
	return cloneBatch(batch), nil
}

// SkipMissing lists the points that had no definition inside the batch window.
func (s *SchedulingBackfillSnapshot) SkipMissing(batchID string) ([]BackfillResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	batch, ok := s.batches[batchID]
	if !ok {
		return nil, ErrBatchNotFound
	}
	skipped := make([]BackfillResult, 0)
	for _, result := range batch.Results {
		if result.Skipped {
			skipped = append(skipped, cloneResult(result))
		}
	}
	return skipped, nil
}

// Versions lists the definition generations of a plan in version order.
func (s *SchedulingBackfillSnapshot) Versions(planID string) ([]PlanDefinition, error) {
	if strings.TrimSpace(planID) == "" {
		return nil, ErrInvalidPlan
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	defs, ok := s.definitions[planID]
	if !ok {
		return nil, ErrPlanNotFound
	}
	versions := make([]PlanDefinition, len(defs))
	for i, def := range defs {
		versions[i] = cloneDefinition(def)
	}
	return versions, nil
}

// Backfills lists the replay batches of a plan.
func (s *SchedulingBackfillSnapshot) Backfills(planID string) ([]BackfillBatch, error) {
	if strings.TrimSpace(planID) == "" {
		return nil, ErrInvalidPlan
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.definitions[planID]; !ok {
		return nil, ErrPlanNotFound
	}
	batches := make([]BackfillBatch, 0)
	for _, batchID := range s.batchOrder {
		batch, ok := s.batches[batchID]
		if ok && batch.PlanID == planID {
			batches = append(batches, cloneBatch(batch))
		}
	}
	return batches, nil
}

// PlanStats reports normal plan statistics only.
func (s *SchedulingBackfillSnapshot) PlanStats(planID string) (PlanStats, error) {
	if strings.TrimSpace(planID) == "" {
		return PlanStats{}, ErrInvalidPlan
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.definitions[planID]; !ok {
		return PlanStats{}, ErrPlanNotFound
	}
	materialized := 0
	for key := range s.points {
		if key.planID == planID {
			materialized++
		}
	}
	return PlanStats{PlanID: planID, Materialized: materialized}, nil
}

type snapshotPayload struct {
	Definitions map[string][]PlanDefinition `json:"definitions"`
	Points      []PlanPoint                 `json:"points"`
	Batches     []BackfillBatch             `json:"batches"`
}

type snapshotDocument struct {
	Format        string          `json:"format"`
	FormatVersion int             `json:"format_version"`
	Payload       json.RawMessage `json:"payload"`
	Checksum      string          `json:"checksum"`
}

// Snapshot serializes definitions, points and backfill batches.
func (s *SchedulingBackfillSnapshot) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	definitions := make(map[string][]PlanDefinition, len(s.definitions))
	planIDs := make([]string, 0, len(s.definitions))
	for planID := range s.definitions {
		planIDs = append(planIDs, planID)
	}
	sort.Strings(planIDs)
	for _, planID := range planIDs {
		defs := s.definitions[planID]
		cloned := make([]PlanDefinition, len(defs))
		for i, def := range defs {
			cloned[i] = cloneDefinition(def)
		}
		definitions[planID] = cloned
	}

	points := make([]PlanPoint, 0, len(s.points))
	for _, point := range s.points {
		points = append(points, point)
	}
	sort.Slice(points, func(i, j int) bool {
		if points[i].PlanID != points[j].PlanID {
			return points[i].PlanID < points[j].PlanID
		}
		return points[i].NominalAt < points[j].NominalAt
	})

	batches := make([]BackfillBatch, 0, len(s.batches))
	for _, batchID := range s.batchOrder {
		if batch, ok := s.batches[batchID]; ok {
			batches = append(batches, cloneBatch(batch))
		}
	}
	// A valid store always indexes every stored batch in batchOrder. Keep the
	// remainder deterministic as a defensive measure for zero-value stores.
	if len(batches) != len(s.batches) {
		included := make(map[string]struct{}, len(batches))
		for _, batch := range batches {
			included[batch.BatchID] = struct{}{}
		}
		extraIDs := make([]string, 0, len(s.batches)-len(batches))
		for batchID := range s.batches {
			if _, ok := included[batchID]; !ok {
				extraIDs = append(extraIDs, batchID)
			}
		}
		sort.Strings(extraIDs)
		for _, batchID := range extraIDs {
			batches = append(batches, cloneBatch(s.batches[batchID]))
		}
	}

	payload := snapshotPayload{
		Definitions: definitions,
		Points:      points,
		Batches:     batches,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payloadBytes)
	doc := snapshotDocument{
		Format:        snapshotFormat,
		FormatVersion: snapshotFormatVersion,
		Payload:       payloadBytes,
		Checksum:      hex.EncodeToString(sum[:]),
	}
	return json.Marshal(doc)
}

// Restore replaces the store content from a snapshot.
func (s *SchedulingBackfillSnapshot) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrSnapshotCorrupt
	}

	var doc snapshotDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrSnapshotCorrupt
	}
	if doc.Format != snapshotFormat || doc.FormatVersion != snapshotFormatVersion {
		return ErrSnapshotCorrupt
	}
	if len(doc.Payload) == 0 || len(doc.Checksum) == 0 {
		return ErrSnapshotCorrupt
	}
	sum := sha256.Sum256(doc.Payload)
	if hex.EncodeToString(sum[:]) != doc.Checksum {
		return ErrSnapshotCorrupt
	}

	var payload snapshotPayload
	if err := json.Unmarshal(doc.Payload, &payload); err != nil {
		return ErrSnapshotCorrupt
	}
	definitions, points, batches, batchOrder, err := stateFromSnapshot(payload)
	if err != nil {
		return ErrSnapshotCorrupt
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.definitions = definitions
	s.points = points
	s.batches = batches
	s.batchOrder = batchOrder
	return nil
}

func stateFromSnapshot(payload snapshotPayload) (map[string][]PlanDefinition, map[pointKey]PlanPoint, map[string]BackfillBatch, []string, error) {
	if payload.Definitions == nil || payload.Points == nil || payload.Batches == nil {
		return nil, nil, nil, nil, ErrSnapshotCorrupt
	}

	definitions := make(map[string][]PlanDefinition, len(payload.Definitions))
	for planID, defs := range payload.Definitions {
		if strings.TrimSpace(planID) == "" || len(defs) == 0 {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		cloned := make([]PlanDefinition, len(defs))
		for i, def := range defs {
			if def.PlanID != planID || def.Version != i+1 {
				return nil, nil, nil, nil, ErrSnapshotCorrupt
			}
			if err := validateDefinitionInput(def.PlanID, def.Slots); err != nil {
				return nil, nil, nil, nil, ErrSnapshotCorrupt
			}
			cloned[i] = cloneDefinition(def)
		}
		definitions[planID] = cloned
	}

	points := make(map[pointKey]PlanPoint, len(payload.Points))
	for _, point := range payload.Points {
		if strings.TrimSpace(point.PlanID) == "" {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		defs, ok := definitions[point.PlanID]
		if !ok || point.PinnedVersion < 1 || point.PinnedVersion > len(defs) {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		if defs[point.PinnedVersion-1].EffectiveAt > point.NominalAt {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		key := pointKey{planID: point.PlanID, nominalAt: point.NominalAt}
		if _, exists := points[key]; exists {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		points[key] = point
	}

	batches := make(map[string]BackfillBatch, len(payload.Batches))
	batchOrder := make([]string, 0, len(payload.Batches))
	for _, batch := range payload.Batches {
		if err := validateBackfillInput(batch.BatchID, batch.PlanID, batch.From, batch.To, batch.Step, batch.Source, batch.Concurrency); err != nil {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		if _, ok := definitions[batch.PlanID]; !ok {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		if _, exists := batches[batch.BatchID]; exists {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		cloned, err := validateSnapshotBatch(batch, definitions[batch.PlanID])
		if err != nil {
			return nil, nil, nil, nil, ErrSnapshotCorrupt
		}
		batches[batch.BatchID] = cloned
		batchOrder = append(batchOrder, batch.BatchID)
	}

	return definitions, points, batches, batchOrder, nil
}

func validateSnapshotBatch(batch BackfillBatch, defs []PlanDefinition) (BackfillBatch, error) {
	switch batch.Status {
	case BatchStatusPlanned:
		if len(batch.Results) != 0 {
			return BackfillBatch{}, ErrSnapshotCorrupt
		}
		return cloneBatch(batch), nil
	case BatchStatusCompleted:
		if len(batch.Results) == 0 {
			return BackfillBatch{}, ErrSnapshotCorrupt
		}
	default:
		return BackfillBatch{}, ErrSnapshotCorrupt
	}

	cloned := cloneBatch(batch)
	cloned.Results = make([]BackfillResult, len(batch.Results))
	expectedAt := batch.From
	for i, result := range batch.Results {
		if i > 0 {
			next, more := nextInstant(expectedAt, batch.To, batch.Step)
			if !more {
				return BackfillBatch{}, ErrSnapshotCorrupt
			}
			expectedAt = next
		}
		if result.NominalAt != expectedAt {
			return BackfillBatch{}, ErrSnapshotCorrupt
		}

		if result.Skipped {
			if result.Reason != SkipReasonNoDefinition || result.Version != 0 || len(result.Slots) != 0 {
				return BackfillBatch{}, ErrSnapshotCorrupt
			}
		} else {
			if result.Reason != "" || result.Version < 1 || result.Version > len(defs) {
				return BackfillBatch{}, ErrSnapshotCorrupt
			}
			def := defs[result.Version-1]
			if def.EffectiveAt > result.NominalAt || !equalStrings(def.Slots, result.Slots) {
				return BackfillBatch{}, ErrSnapshotCorrupt
			}
		}
		cloned.Results[i] = cloneResult(result)
	}

	if _, more := nextInstant(expectedAt, batch.To, batch.Step); more {
		return BackfillBatch{}, ErrSnapshotCorrupt
	}
	return cloned, nil
}

func validateDefinitionInput(planID string, slots []string) error {
	if strings.TrimSpace(planID) == "" {
		return ErrInvalidPlan
	}
	if len(slots) == 0 {
		return ErrInvalidDefinition
	}
	seen := make(map[string]struct{}, len(slots))
	for _, slot := range slots {
		if strings.TrimSpace(slot) == "" {
			return ErrInvalidDefinition
		}
		if _, exists := seen[slot]; exists {
			return ErrInvalidDefinition
		}
		seen[slot] = struct{}{}
	}
	return nil
}

func validateBackfillInput(batchID, planID string, from, to, step int64, source string, concurrency int) error {
	if strings.TrimSpace(planID) == "" {
		return ErrInvalidPlan
	}
	if strings.TrimSpace(batchID) == "" || from > to || step <= 0 ||
		strings.TrimSpace(source) == "" || concurrency < 1 || concurrency > MaxBackfillConcurrency {
		return ErrInvalidBackfill
	}
	return nil
}

func selectDefinitionLocked(defs []PlanDefinition, nominalAt int64) (PlanDefinition, bool) {
	var selected PlanDefinition
	found := false
	for _, def := range defs {
		if def.EffectiveAt > nominalAt {
			continue
		}
		if !found || def.EffectiveAt > selected.EffectiveAt ||
			(def.EffectiveAt == selected.EffectiveAt && def.Version > selected.Version) {
			selected = def
			found = true
		}
	}
	if !found {
		return PlanDefinition{}, false
	}
	return cloneDefinition(selected), true
}

func nextInstant(current, to, step int64) (int64, bool) {
	next := current + step
	if next <= current || next > to {
		return current, false
	}
	return next, true
}

func cloneDefinition(def PlanDefinition) PlanDefinition {
	def.Slots = append([]string(nil), def.Slots...)
	return def
}

func cloneResult(result BackfillResult) BackfillResult {
	result.Slots = append([]string(nil), result.Slots...)
	return result
}

func cloneBatch(batch BackfillBatch) BackfillBatch {
	if batch.Results != nil {
		results := make([]BackfillResult, len(batch.Results))
		for i, result := range batch.Results {
			results[i] = cloneResult(result)
		}
		batch.Results = results
	}
	return batch
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func (s *SchedulingBackfillSnapshot) ensureInitializedLocked() {
	if s.definitions == nil {
		s.definitions = make(map[string][]PlanDefinition)
	}
	if s.points == nil {
		s.points = make(map[pointKey]PlanPoint)
	}
	if s.batches == nil {
		s.batches = make(map[string]BackfillBatch)
	}
}
