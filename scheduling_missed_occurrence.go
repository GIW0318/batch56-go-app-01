package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidSchedule        = errors.New("invalid schedule definition")
	ErrScheduleExists         = errors.New("schedule already registered")
	ErrScheduleNotFound       = errors.New("schedule not found")
	ErrInvalidDowntime        = errors.New("invalid downtime interval")
	ErrInvalidNominal         = errors.New("nominal time is not on the schedule grid")
	ErrReasonRequired         = errors.New("skip reason is required")
	ErrOccurrenceSkipped      = errors.New("occurrence is already skipped")
	ErrOccurrenceMaterialized = errors.New("occurrence is already materialized")
	ErrBatchNotFound          = errors.New("compensation batch not found")
	ErrCompensationLaneFull   = errors.New("compensation lane is at its concurrency limit")
	ErrNormalLaneFull         = errors.New("normal lane is at its concurrency limit")
	ErrNoActiveCompensation   = errors.New("no active compensation slot to release")
	ErrInvalidSnapshot        = errors.New("invalid snapshot")
)

// Occurrence states.
const (
	StateMaterialized = "materialized"
	StateClaimed      = "claimed"
	StateDone         = "done"
	StateSkipped      = "skipped"
)

// Skip reasons recorded on occurrences that are not materialized.
const (
	ReasonOutsideWindow  = "outside_compensation_window"
	ReasonCollapsePolicy = "collapse_policy"
	ReasonManual         = "manual"
)

// Schedule is one recurring plan. Nominal points are First plus a whole
// number of Interval steps.
type Schedule struct {
	ID       string
	First    time.Time
	Interval time.Duration
}

// Downtime is one recorded outage interval for a schedule.
type Downtime struct {
	ScheduleID string
	From       time.Time
	To         time.Time
}

// Occurrence is one nominal point of a schedule together with its recorded
// state. Its identity is the schedule ID plus the nominal time.
type Occurrence struct {
	ScheduleID string
	Nominal    time.Time
	State      string
	Reason     string
}

// RecoveryResult describes one recovery pass: which points were materialized,
// which were registered as skipped, and which compensation batch was created.
type RecoveryResult struct {
	ScheduleID   string
	BatchID      string
	Materialized []Occurrence
	Skipped      []Occurrence
}

// CompensationBatch is the independent lane that carries recovered points.
type CompensationBatch struct {
	ID          string
	ScheduleID  string
	Limit       int
	Active      int
	Occurrences []Occurrence
}

type occurrenceKey struct {
	scheduleID string
	nominal    int64
}

type compensationBatchState struct {
	id          string
	scheduleID  string
	limit       int
	active      int
	occurrences []occurrenceKey
}

// SchedulingMissedOccurrence tracks missed nominal points across outages and
// decides which points may be compensated after recovery.
type SchedulingMissedOccurrence struct {
	mu                 sync.Mutex
	compensationWindow time.Duration
	compensationLimit  int
	normalLimit        int
	schedules          map[string]Schedule
	downtimes          map[string][]Downtime
	occurrences        map[occurrenceKey]Occurrence
	collapsed          map[string]bool
	batches            map[string]compensationBatchState
	normalActive       map[string]int
	nextBatch          int
}

// NewSchedulingMissedOccurrence creates a ledger with a compensation window,
// an independent compensation lane limit and a separate normal lane limit.
func NewSchedulingMissedOccurrence(compensationWindow time.Duration, compensationLimit, normalLimit int) *SchedulingMissedOccurrence {
	return &SchedulingMissedOccurrence{
		compensationWindow: compensationWindow,
		compensationLimit:  compensationLimit,
		normalLimit:        normalLimit,
		schedules:          make(map[string]Schedule),
		downtimes:          make(map[string][]Downtime),
		occurrences:        make(map[occurrenceKey]Occurrence),
		collapsed:          make(map[string]bool),
		batches:            make(map[string]compensationBatchState),
		normalActive:       make(map[string]int),
		nextBatch:          1,
	}
}

// RegisterSchedule registers one recurring schedule.
func (m *SchedulingMissedOccurrence) RegisterSchedule(s Schedule) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if s.ID == "" || s.Interval <= 0 {
		return ErrInvalidSchedule
	}
	if _, exists := m.schedules[s.ID]; exists {
		return ErrScheduleExists
	}

	s.First = canonicalTime(s.First)
	m.schedules[s.ID] = s
	m.collapsed[s.ID] = false
	return nil
}

// MarkDowntime records an outage interval for one schedule.
func (m *SchedulingMissedOccurrence) MarkDowntime(scheduleID string, from, to time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.schedules[scheduleID]; !exists {
		return ErrScheduleNotFound
	}
	from = canonicalTime(from)
	to = canonicalTime(to)
	if !from.Before(to) {
		return ErrInvalidDowntime
	}

	m.downtimes[scheduleID] = append(m.downtimes[scheduleID], Downtime{
		ScheduleID: scheduleID,
		From:       from,
		To:         to,
	})
	return nil
}

// Collapse switches the collapse policy of one schedule.
func (m *SchedulingMissedOccurrence) Collapse(scheduleID string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.schedules[scheduleID]; !exists {
		return ErrScheduleNotFound
	}
	m.collapsed[scheduleID] = enabled
	return nil
}

// Recover scans the recorded downtime of a schedule and materializes the
// nominal points inside the compensation window.
func (m *SchedulingMissedOccurrence) Recover(scheduleID string, now time.Time) (RecoveryResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	schedule, exists := m.schedules[scheduleID]
	if !exists {
		return RecoveryResult{}, ErrScheduleNotFound
	}

	now = canonicalTime(now)
	pendingMap := make(map[occurrenceKey]time.Time)
	for _, downtime := range m.downtimes[scheduleID] {
		upper := downtime.To
		if upper.After(now) {
			upper = now
		}
		if downtime.From.After(upper) {
			continue
		}
		for _, nominal := range pointsInRange(schedule, downtime.From, upper) {
			key := makeOccurrenceKey(scheduleID, nominal)
			if _, recorded := m.occurrences[key]; recorded {
				continue
			}
			pendingMap[key] = nominal
		}
	}

	points := make([]time.Time, 0, len(pendingMap))
	for _, nominal := range pendingMap {
		points = append(points, nominal)
	}
	sort.Slice(points, func(i, j int) bool {
		return points[i].Before(points[j])
	})

	windowStart := now
	if m.compensationWindow > 0 {
		windowStart = now.Add(-m.compensationWindow)
	}

	result := RecoveryResult{
		ScheduleID:   scheduleID,
		Materialized: make([]Occurrence, 0),
		Skipped:      make([]Occurrence, 0),
	}
	var inWindow []Occurrence
	for _, nominal := range points {
		if nominal.Before(windowStart) {
			result.Skipped = append(result.Skipped, Occurrence{
				ScheduleID: scheduleID,
				Nominal:    nominal,
				State:      StateSkipped,
				Reason:     ReasonOutsideWindow,
			})
			continue
		}
		inWindow = append(inWindow, Occurrence{
			ScheduleID: scheduleID,
			Nominal:    nominal,
			State:      StateMaterialized,
		})
	}

	if m.collapsed[scheduleID] {
		for i := 0; i < len(inWindow)-1; i++ {
			inWindow[i].State = StateSkipped
			inWindow[i].Reason = ReasonCollapsePolicy
			result.Skipped = append(result.Skipped, inWindow[i])
		}
		if len(inWindow) > 0 {
			result.Materialized = append(result.Materialized, inWindow[len(inWindow)-1])
		}
	} else {
		result.Materialized = append(result.Materialized, inWindow...)
	}

	sortOccurrences(result.Skipped)
	sortOccurrences(result.Materialized)

	batchID := ""
	batchOccurrences := make([]occurrenceKey, 0, len(result.Materialized))
	if len(result.Materialized) > 0 {
		batchID = m.allocateBatchID()
		for _, occurrence := range result.Materialized {
			batchOccurrences = append(batchOccurrences, makeOccurrenceKey(scheduleID, occurrence.Nominal))
		}
	}

	for _, occurrence := range result.Skipped {
		m.occurrences[makeOccurrenceKey(scheduleID, occurrence.Nominal)] = occurrence
	}
	for _, occurrence := range result.Materialized {
		m.occurrences[makeOccurrenceKey(scheduleID, occurrence.Nominal)] = occurrence
	}
	if batchID != "" {
		m.batches[batchID] = compensationBatchState{
			id:          batchID,
			scheduleID:  scheduleID,
			limit:       m.compensationLimit,
			occurrences: batchOccurrences,
		}
	}

	result.BatchID = batchID
	return result, nil
}

// Materialize materializes one nominal point of a schedule.
func (m *SchedulingMissedOccurrence) Materialize(scheduleID string, nominal time.Time) (Occurrence, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	schedule, exists := m.schedules[scheduleID]
	if !exists {
		return Occurrence{}, ErrScheduleNotFound
	}
	nominal = canonicalTime(nominal)
	if !isOnGrid(schedule, nominal) {
		return Occurrence{}, ErrInvalidNominal
	}

	key := makeOccurrenceKey(scheduleID, nominal)
	if existing, recorded := m.occurrences[key]; recorded {
		if existing.State == StateSkipped {
			return existing, ErrOccurrenceSkipped
		}
		return existing, nil
	}

	occurrence := Occurrence{
		ScheduleID: scheduleID,
		Nominal:    nominal,
		State:      StateMaterialized,
	}
	m.occurrences[key] = occurrence
	return occurrence, nil
}

// SkipOccurrence registers one nominal point as skipped with a reason.
func (m *SchedulingMissedOccurrence) SkipOccurrence(scheduleID string, nominal time.Time, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if reason == "" {
		return ErrReasonRequired
	}
	schedule, exists := m.schedules[scheduleID]
	if !exists {
		return ErrScheduleNotFound
	}
	nominal = canonicalTime(nominal)
	if !isOnGrid(schedule, nominal) {
		return ErrInvalidNominal
	}

	key := makeOccurrenceKey(scheduleID, nominal)
	if existing, recorded := m.occurrences[key]; recorded {
		if existing.State != StateSkipped {
			return ErrOccurrenceMaterialized
		}
		return nil
	}

	m.occurrences[key] = Occurrence{
		ScheduleID: scheduleID,
		Nominal:    nominal,
		State:      StateSkipped,
		Reason:     reason,
	}
	return nil
}

// Occurrences lists all recorded points of a schedule in nominal order.
func (m *SchedulingMissedOccurrence) Occurrences(scheduleID string) []Occurrence {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.schedules[scheduleID]; !exists {
		return nil
	}
	occurrences := make([]Occurrence, 0)
	for key, occurrence := range m.occurrences {
		if key.scheduleID == scheduleID {
			occurrences = append(occurrences, occurrence)
		}
	}
	sortOccurrences(occurrences)
	return occurrences
}

// CompensationBatch returns one compensation batch by ID.
func (m *SchedulingMissedOccurrence) CompensationBatch(batchID string) (CompensationBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch, exists := m.batches[batchID]
	if !exists {
		return CompensationBatch{}, ErrBatchNotFound
	}

	occurrences := make([]Occurrence, 0, len(batch.occurrences))
	for _, key := range batch.occurrences {
		if occurrence, recorded := m.occurrences[key]; recorded {
			occurrences = append(occurrences, occurrence)
		}
	}
	sortOccurrences(occurrences)

	return CompensationBatch{
		ID:          batch.id,
		ScheduleID:  batch.scheduleID,
		Limit:       batch.limit,
		Active:      batch.active,
		Occurrences: occurrences,
	}, nil
}

// ReserveCompensation takes one slot in the compensation lane of a batch.
func (m *SchedulingMissedOccurrence) ReserveCompensation(batchID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch, exists := m.batches[batchID]
	if !exists {
		return 0, ErrBatchNotFound
	}
	if batch.active >= batch.limit {
		return batch.active, ErrCompensationLaneFull
	}
	batch.active++
	m.batches[batchID] = batch
	return batch.active, nil
}

// ReleaseCompensation returns one slot to the compensation lane of a batch.
func (m *SchedulingMissedOccurrence) ReleaseCompensation(batchID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch, exists := m.batches[batchID]
	if !exists {
		return ErrBatchNotFound
	}
	if batch.active <= 0 {
		return ErrNoActiveCompensation
	}
	batch.active--
	m.batches[batchID] = batch
	return nil
}

// ReserveNormal takes one slot in the normal lane of a schedule.
func (m *SchedulingMissedOccurrence) ReserveNormal(scheduleID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.schedules[scheduleID]; !exists {
		return 0, ErrScheduleNotFound
	}
	active := m.normalActive[scheduleID]
	if active >= m.normalLimit {
		return active, ErrNormalLaneFull
	}
	active++
	m.normalActive[scheduleID] = active
	return active, nil
}

type snapshotCollapse struct {
	ScheduleID string
	Enabled    bool
}

type snapshotLane struct {
	ScheduleID string
	Active     int
}

type snapshotBatch struct {
	ID          string
	ScheduleID  string
	Limit       int
	Active      int
	Occurrences []Occurrence
}

type snapshotData struct {
	Version            int
	CompensationWindow time.Duration
	CompensationLimit  int
	NormalLimit        int
	Schedules          []Schedule
	Downtimes          []Downtime
	Occurrences        []Occurrence
	Collapse           []snapshotCollapse
	NormalLanes        []snapshotLane
	Batches            []snapshotBatch
	NextBatch          int
}

// Snapshot serializes the whole ledger.
func (m *SchedulingMissedOccurrence) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	data := snapshotData{
		Version:            1,
		CompensationWindow: m.compensationWindow,
		CompensationLimit:  m.compensationLimit,
		NormalLimit:        m.normalLimit,
		NextBatch:          m.nextBatch,
	}

	for _, schedule := range m.schedules {
		data.Schedules = append(data.Schedules, schedule)
	}
	sort.Slice(data.Schedules, func(i, j int) bool {
		return data.Schedules[i].ID < data.Schedules[j].ID
	})

	for _, downtimes := range m.downtimes {
		data.Downtimes = append(data.Downtimes, downtimes...)
	}
	sort.Slice(data.Downtimes, func(i, j int) bool {
		if data.Downtimes[i].ScheduleID != data.Downtimes[j].ScheduleID {
			return data.Downtimes[i].ScheduleID < data.Downtimes[j].ScheduleID
		}
		if !data.Downtimes[i].From.Equal(data.Downtimes[j].From) {
			return data.Downtimes[i].From.Before(data.Downtimes[j].From)
		}
		return data.Downtimes[i].To.Before(data.Downtimes[j].To)
	})

	for _, occurrence := range m.occurrences {
		data.Occurrences = append(data.Occurrences, occurrence)
	}
	sort.Slice(data.Occurrences, func(i, j int) bool {
		if data.Occurrences[i].ScheduleID != data.Occurrences[j].ScheduleID {
			return data.Occurrences[i].ScheduleID < data.Occurrences[j].ScheduleID
		}
		return data.Occurrences[i].Nominal.Before(data.Occurrences[j].Nominal)
	})

	for scheduleID, enabled := range m.collapsed {
		data.Collapse = append(data.Collapse, snapshotCollapse{
			ScheduleID: scheduleID,
			Enabled:    enabled,
		})
	}
	sort.Slice(data.Collapse, func(i, j int) bool {
		return data.Collapse[i].ScheduleID < data.Collapse[j].ScheduleID
	})

	for scheduleID, active := range m.normalActive {
		data.NormalLanes = append(data.NormalLanes, snapshotLane{
			ScheduleID: scheduleID,
			Active:     active,
		})
	}
	sort.Slice(data.NormalLanes, func(i, j int) bool {
		return data.NormalLanes[i].ScheduleID < data.NormalLanes[j].ScheduleID
	})

	for _, batch := range m.batches {
		record := snapshotBatch{
			ID:         batch.id,
			ScheduleID: batch.scheduleID,
			Limit:      batch.limit,
			Active:     batch.active,
		}
		for _, key := range batch.occurrences {
			if occurrence, exists := m.occurrences[key]; exists {
				record.Occurrences = append(record.Occurrences, occurrence)
			}
		}
		data.Batches = append(data.Batches, record)
	}
	sort.Slice(data.Batches, func(i, j int) bool {
		return data.Batches[i].ID < data.Batches[j].ID
	})

	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

// Restore loads a ledger from a snapshot.
func (m *SchedulingMissedOccurrence) Restore(data []byte) error {
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	if snapshot.Version != 1 {
		return fmt.Errorf("%w: unsupported version", ErrInvalidSnapshot)
	}

	restored := &SchedulingMissedOccurrence{
		compensationWindow: snapshot.CompensationWindow,
		compensationLimit:  snapshot.CompensationLimit,
		normalLimit:        snapshot.NormalLimit,
		schedules:          make(map[string]Schedule),
		downtimes:          make(map[string][]Downtime),
		occurrences:        make(map[occurrenceKey]Occurrence),
		collapsed:          make(map[string]bool),
		batches:            make(map[string]compensationBatchState),
		normalActive:       make(map[string]int),
		nextBatch:          snapshot.NextBatch,
	}
	if restored.nextBatch < 1 {
		return fmt.Errorf("%w: invalid batch sequence", ErrInvalidSnapshot)
	}

	for _, schedule := range snapshot.Schedules {
		if schedule.ID == "" || schedule.Interval <= 0 {
			return fmt.Errorf("%w: invalid schedule %q", ErrInvalidSnapshot, schedule.ID)
		}
		if _, exists := restored.schedules[schedule.ID]; exists {
			return fmt.Errorf("%w: duplicate schedule %q", ErrInvalidSnapshot, schedule.ID)
		}
		schedule.First = canonicalTime(schedule.First)
		restored.schedules[schedule.ID] = schedule
	}

	for _, downtime := range snapshot.Downtimes {
		schedule, exists := restored.schedules[downtime.ScheduleID]
		if !exists {
			return fmt.Errorf("%w: downtime for unknown schedule %q", ErrInvalidSnapshot, downtime.ScheduleID)
		}
		downtime.From = canonicalTime(downtime.From)
		downtime.To = canonicalTime(downtime.To)
		if !downtime.From.Before(downtime.To) {
			return fmt.Errorf("%w: invalid downtime for %q", ErrInvalidSnapshot, schedule.ID)
		}
		restored.downtimes[downtime.ScheduleID] = append(
			restored.downtimes[downtime.ScheduleID],
			downtime,
		)
	}

	for _, occurrence := range snapshot.Occurrences {
		schedule, exists := restored.schedules[occurrence.ScheduleID]
		if !exists {
			return fmt.Errorf("%w: occurrence for unknown schedule %q", ErrInvalidSnapshot, occurrence.ScheduleID)
		}
		occurrence.Nominal = canonicalTime(occurrence.Nominal)
		if !isOnGrid(schedule, occurrence.Nominal) {
			return fmt.Errorf("%w: off-grid occurrence for %q", ErrInvalidSnapshot, occurrence.ScheduleID)
		}
		switch occurrence.State {
		case StateMaterialized, StateClaimed, StateDone:
			if occurrence.Reason != "" {
				return fmt.Errorf("%w: reason on active occurrence", ErrInvalidSnapshot)
			}
		case StateSkipped:
			if occurrence.Reason == "" {
				return fmt.Errorf("%w: skipped occurrence without reason", ErrInvalidSnapshot)
			}
		default:
			return fmt.Errorf("%w: invalid occurrence state", ErrInvalidSnapshot)
		}
		key := makeOccurrenceKey(occurrence.ScheduleID, occurrence.Nominal)
		if _, exists := restored.occurrences[key]; exists {
			return fmt.Errorf("%w: duplicate occurrence", ErrInvalidSnapshot)
		}
		restored.occurrences[key] = occurrence
	}

	for _, collapse := range snapshot.Collapse {
		if _, exists := restored.schedules[collapse.ScheduleID]; !exists {
			return fmt.Errorf("%w: collapse state for unknown schedule", ErrInvalidSnapshot)
		}
		if _, exists := restored.collapsed[collapse.ScheduleID]; exists {
			return fmt.Errorf("%w: duplicate collapse state", ErrInvalidSnapshot)
		}
		restored.collapsed[collapse.ScheduleID] = collapse.Enabled
	}

	for _, lane := range snapshot.NormalLanes {
		if _, exists := restored.schedules[lane.ScheduleID]; !exists {
			return fmt.Errorf("%w: lane for unknown schedule", ErrInvalidSnapshot)
		}
		if lane.Active < 0 || lane.Active > restored.normalLimit {
			return fmt.Errorf("%w: invalid normal lane occupancy", ErrInvalidSnapshot)
		}
		if _, exists := restored.normalActive[lane.ScheduleID]; exists {
			return fmt.Errorf("%w: duplicate normal lane", ErrInvalidSnapshot)
		}
		restored.normalActive[lane.ScheduleID] = lane.Active
	}

	for _, batch := range snapshot.Batches {
		if batch.ID == "" || batch.Limit < 0 || batch.Active < 0 || batch.Active > batch.Limit {
			return fmt.Errorf("%w: invalid compensation batch", ErrInvalidSnapshot)
		}
		if _, exists := restored.batches[batch.ID]; exists {
			return fmt.Errorf("%w: duplicate compensation batch", ErrInvalidSnapshot)
		}
		if _, exists := restored.schedules[batch.ScheduleID]; !exists {
			return fmt.Errorf("%w: batch for unknown schedule", ErrInvalidSnapshot)
		}

		state := compensationBatchState{
			id:         batch.ID,
			scheduleID: batch.ScheduleID,
			limit:      batch.Limit,
			active:     batch.Active,
		}
		seen := make(map[occurrenceKey]bool)
		for _, occurrence := range batch.Occurrences {
			if occurrence.ScheduleID != batch.ScheduleID {
				return fmt.Errorf("%w: batch occurrence for another schedule", ErrInvalidSnapshot)
			}
			occurrence.Nominal = canonicalTime(occurrence.Nominal)
			key := makeOccurrenceKey(occurrence.ScheduleID, occurrence.Nominal)
			recorded, exists := restored.occurrences[key]
			if !exists || recorded.State == StateSkipped {
				return fmt.Errorf("%w: batch occurrence is not materialized", ErrInvalidSnapshot)
			}
			if seen[key] {
				return fmt.Errorf("%w: duplicate batch occurrence", ErrInvalidSnapshot)
			}
			seen[key] = true
			state.occurrences = append(state.occurrences, key)
		}
		restored.batches[batch.ID] = state
	}
	for {
		id := fmt.Sprintf("batch-%d", restored.nextBatch)
		if _, exists := restored.batches[id]; !exists {
			break
		}
		restored.nextBatch++
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.compensationWindow = restored.compensationWindow
	m.compensationLimit = restored.compensationLimit
	m.normalLimit = restored.normalLimit
	m.schedules = restored.schedules
	m.downtimes = restored.downtimes
	m.occurrences = restored.occurrences
	m.collapsed = restored.collapsed
	m.batches = restored.batches
	m.normalActive = restored.normalActive
	m.nextBatch = restored.nextBatch
	return nil
}

func canonicalTime(t time.Time) time.Time {
	return t.UTC()
}

func makeOccurrenceKey(scheduleID string, nominal time.Time) occurrenceKey {
	return occurrenceKey{
		scheduleID: scheduleID,
		nominal:    nominal.UTC().UnixNano(),
	}
}

func isOnGrid(schedule Schedule, nominal time.Time) bool {
	delta := nominal.Sub(schedule.First)
	return delta >= 0 && delta%schedule.Interval == 0
}

func pointsInRange(schedule Schedule, from, to time.Time) []time.Time {
	if to.Before(from) {
		return nil
	}
	lower := from
	if lower.Before(schedule.First) {
		lower = schedule.First
	}
	if lower.After(to) {
		return nil
	}

	delta := lower.Sub(schedule.First)
	offset := delta - delta%schedule.Interval
	current := schedule.First.Add(offset)
	if current.Before(lower) {
		current = current.Add(schedule.Interval)
	}

	points := make([]time.Time, 0)
	for !current.After(to) {
		points = append(points, current)
		next := current.Add(schedule.Interval)
		if !next.After(current) {
			break
		}
		current = next
	}
	return points
}

func (m *SchedulingMissedOccurrence) allocateBatchID() string {
	next := m.nextBatch
	if next < 1 {
		next = 1
	}
	for {
		id := fmt.Sprintf("batch-%d", next)
		if _, exists := m.batches[id]; !exists {
			m.nextBatch = next + 1
			return id
		}
		next++
	}
}

func sortOccurrences(occurrences []Occurrence) {
	sort.Slice(occurrences, func(i, j int) bool {
		if occurrences[i].ScheduleID != occurrences[j].ScheduleID {
			return occurrences[i].ScheduleID < occurrences[j].ScheduleID
		}
		return occurrences[i].Nominal.Before(occurrences[j].Nominal)
	})
}
