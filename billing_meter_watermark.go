// Package task holds the metering watermark ledger.
package task

import (
	"errors"
	"sync"
)

// Sentinel errors returned by the meter ledger.
var (
	ErrInvalidArgument     = errors.New("billing: invalid argument")
	ErrInvalidEvent        = errors.New("billing: invalid meter event")
	ErrUnknownMeter        = errors.New("billing: unknown meter")
	ErrGapWindowNotElapsed = errors.New("billing: gap wait window not elapsed")
	ErrNoGap               = errors.New("billing: no open gap")
	ErrNotEstimated        = errors.New("billing: sequence was not estimated")
)

// MeterEvent is one reported usage record of a metering point.
type MeterEvent struct {
	MeterID    string
	Seq        int64
	Quantity   int64
	Generation int
	At         int64
}

// RecordResult reports how a reported event was handled.
type RecordResult struct {
	Accepted  bool
	Duplicate bool
	Archived  bool
	Watermark int64
}

// Gap is the missing sequence span above the watermark.
type Gap struct {
	From int64
	To   int64
}

// Estimate is the estimated usage of an open gap.
type Estimate struct {
	MeterID  string
	From     int64
	To       int64
	Quantity int64
}

// LineKind classifies a ledger line.
type LineKind string

// Ledger line kinds.
const (
	LineNormal     LineKind = "normal"
	LineEstimated  LineKind = "estimated"
	LineDifference LineKind = "difference"
)

// LedgerLine is one billed line of a metering point.
type LedgerLine struct {
	MeterID    string
	Seq        int64
	To         int64
	Quantity   int64
	Kind       LineKind
	Generation int
}

// DiffLine is the difference produced when a late event fills an estimated sequence.
type DiffLine struct {
	MeterID    string
	Seq        int64
	Estimated  int64
	Actual     int64
	Difference int64
}

// generationState keeps the watermark, received events and estimates of one
// generation of a metering point.
type generationState struct {
	watermark int64
	events    map[int64]MeterEvent
	estimated map[int64]int64
	doneDiff  map[int64]MeterEvent
	gapFrom   int64
	gapSince  int64
}

func newGenerationState() *generationState {
	return &generationState{
		events:    make(map[int64]MeterEvent),
		estimated: make(map[int64]int64),
		doneDiff:  make(map[int64]MeterEvent),
	}
}

// meterState is the aggregate of one metering point across generations.
type meterState struct {
	currentGen  int
	generations map[int]*generationState
	lines       []LedgerLine
	// foreign archives events whose generation is not the current one,
	// keyed by generation then sequence. They are never billed.
	foreign map[int]map[int64]MeterEvent
}

func newMeterState(generation int) *meterState {
	return &meterState{
		currentGen:  generation,
		generations: map[int]*generationState{generation: newGenerationState()},
		foreign:     make(map[int]map[int64]MeterEvent),
	}
}

func (st *meterState) current() *generationState {
	return st.generations[st.currentGen]
}

// archiveForeign records a non-current-generation event. It reports whether
// the event was newly archived (false means the same generation/sequence
// had already been archived).
func (st *meterState) archiveForeign(ev MeterEvent) bool {
	byGeneration, ok := st.foreign[ev.Generation]
	if !ok {
		byGeneration = make(map[int64]MeterEvent)
		st.foreign[ev.Generation] = byGeneration
	}
	if _, seen := byGeneration[ev.Seq]; seen {
		return false
	}
	byGeneration[ev.Seq] = ev
	return true
}

// MeterLedger keeps per-meter watermarks, gaps and ledger lines.
type MeterLedger struct {
	mu         sync.Mutex
	waitWindow int64
	meters     map[string]*meterState
}

// NewMeterLedger returns a ledger with the given gap wait window in seconds.
func NewMeterLedger(waitWindow int64) (*MeterLedger, error) {
	if waitWindow <= 0 {
		return nil, ErrInvalidArgument
	}
	return &MeterLedger{
		waitWindow: waitWindow,
		meters:     make(map[string]*meterState),
	}, nil
}

func validateMeterEvent(ev MeterEvent) error {
	if ev.MeterID == "" || ev.Seq < 1 || ev.Quantity < 0 || ev.Generation < 1 {
		return ErrInvalidEvent
	}
	return nil
}

// headGapLocked returns the first open gap above the watermark.
//
// Received events with sequence greater than the watermark are cached. Let
// minCached be the smallest such sequence. A gap exists only when
// minCached > watermark+1; its span is [watermark+1, minCached-1]. When
// there is no cached event there is no gap.
func headGapLocked(g *generationState) (Gap, bool) {
	minCached := int64(0)
	found := false
	for seq := range g.events {
		if seq > g.watermark && (!found || seq < minCached) {
			minCached = seq
			found = true
		}
	}
	if !found || minCached <= g.watermark+1 {
		return Gap{}, false
	}
	return Gap{From: g.watermark + 1, To: minCached - 1}, true
}

// estimateUnitLocked returns the per-sequence usage used to price a gap.
// It uses the single usage of the last booked event immediately before the
// gap; when the watermark is zero it uses the nearest received event just
// after the gap instead.
func estimateUnitLocked(g *generationState, gap Gap) int64 {
	if g.watermark > 0 {
		if previous, ok := g.events[g.watermark]; ok {
			return previous.Quantity
		}
	}
	return g.events[gap.To+1].Quantity
}

// syncGapTimerLocked arms the wait timer of the head gap. A gap keeps its
// original first-appearance timestamp while the same span stays open; a
// newly exposed head gap starts its window at observedAt.
func syncGapTimerLocked(g *generationState, observedAt int64) {
	gap, open := headGapLocked(g)
	if !open {
		g.gapFrom = 0
		g.gapSince = 0
		return
	}
	if g.gapFrom != gap.From {
		g.gapFrom = gap.From
		g.gapSince = observedAt
	}
}

// drainLocked books every consecutive received event starting at
// watermark+1 and advances the watermark. It returns the new watermark.
func drainLocked(st *meterState, g *generationState) int64 {
	for {
		ev, ok := g.events[g.watermark+1]
		if !ok {
			return g.watermark
		}
		st.lines = append(st.lines, LedgerLine{
			MeterID:    ev.MeterID,
			Seq:        ev.Seq,
			To:         ev.Seq,
			Quantity:   ev.Quantity,
			Kind:       LineNormal,
			Generation: ev.Generation,
		})
		g.watermark++
	}
}

// reconcileLocked appends the difference between the actual usage and the
// per-sequence estimate of an already estimated sequence. Historical lines
// are never rewritten. Replaying the same fill is idempotent and appends
// nothing.
func reconcileLocked(st *meterState, g *generationState, ev MeterEvent) (DiffLine, bool, error) {
	estimatedUnit, ok := g.estimated[ev.Seq]
	if !ok {
		return DiffLine{}, false, ErrNotEstimated
	}
	if prior, done := g.doneDiff[ev.Seq]; done {
		return DiffLine{
			MeterID:    ev.MeterID,
			Seq:        ev.Seq,
			Estimated:  estimatedUnit,
			Actual:     prior.Quantity,
			Difference: prior.Quantity - estimatedUnit,
		}, false, nil
	}
	difference := ev.Quantity - estimatedUnit
	diff := DiffLine{
		MeterID:    ev.MeterID,
		Seq:        ev.Seq,
		Estimated:  estimatedUnit,
		Actual:     ev.Quantity,
		Difference: difference,
	}
	st.lines = append(st.lines, LedgerLine{
		MeterID:    ev.MeterID,
		Seq:        ev.Seq,
		To:         ev.Seq,
		Quantity:   difference,
		Kind:       LineDifference,
		Generation: st.currentGen,
	})
	g.doneDiff[ev.Seq] = ev
	g.events[ev.Seq] = ev
	return diff, true, nil
}

// RecordEvent records one metering event.
func (l *MeterLedger) RecordEvent(ev MeterEvent) (RecordResult, error) {
	if err := validateMeterEvent(ev); err != nil {
		return RecordResult{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	st := l.meters[ev.MeterID]
	if st == nil {
		// A metering point is established by its first valid event.
		st = newMeterState(ev.Generation)
		l.meters[ev.MeterID] = st
	}

	if ev.Generation != st.currentGen {
		newArchive := st.archiveForeign(ev)
		return RecordResult{
			Accepted:  false,
			Duplicate: !newArchive,
			Archived:  true,
			Watermark: st.current().watermark,
		}, nil
	}

	g := st.current()

	if _, duplicate := g.events[ev.Seq]; duplicate {
		return RecordResult{Accepted: false, Duplicate: true, Watermark: g.watermark}, nil
	}

	if _, estimated := g.estimated[ev.Seq]; estimated {
		_, appended, err := reconcileLocked(st, g, ev)
		if err != nil {
			return RecordResult{}, err
		}
		if !appended {
			return RecordResult{Accepted: false, Duplicate: true, Watermark: g.watermark}, nil
		}
		return RecordResult{Accepted: true, Watermark: g.watermark}, nil
	}

	g.events[ev.Seq] = ev
	if ev.Seq == g.watermark+1 {
		drainLocked(st, g)
	}
	syncGapTimerLocked(g, ev.At)

	return RecordResult{Accepted: true, Watermark: g.watermark}, nil
}

// AdvanceWatermark drains consecutive events and returns the current watermark.
func (l *MeterLedger) AdvanceWatermark(meterID string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return 0, ErrUnknownMeter
	}
	return drainLocked(st, st.current()), nil
}

// DetectGap reports the currently open gap of a metering point.
func (l *MeterLedger) DetectGap(meterID string) (Gap, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return Gap{}, false, ErrUnknownMeter
	}
	gap, open := headGapLocked(st.current())
	return gap, open, nil
}

// EstimateGap estimates the missing usage of an open gap without booking it.
func (l *MeterLedger) EstimateGap(meterID string, now int64) (Estimate, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return Estimate{}, ErrUnknownMeter
	}
	g := st.current()
	gap, open := headGapLocked(g)
	if !open {
		return Estimate{}, ErrNoGap
	}
	if now-g.gapSince < l.waitWindow {
		return Estimate{}, ErrGapWindowNotElapsed
	}
	count := gap.To - gap.From + 1
	return Estimate{
		MeterID:  meterID,
		From:     gap.From,
		To:       gap.To,
		Quantity: estimateUnitLocked(g, gap) * count,
	}, nil
}

// SettleEstimated books the estimated usage of an open gap, appends one
// estimated line covering the whole span and advances the watermark so the
// estimated sequences and the following consecutive events are booked in
// sequence order.
func (l *MeterLedger) SettleEstimated(meterID string, now int64) (LedgerLine, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return LedgerLine{}, ErrUnknownMeter
	}
	g := st.current()
	gap, open := headGapLocked(g)
	if !open {
		return LedgerLine{}, ErrNoGap
	}
	if now-g.gapSince < l.waitWindow {
		return LedgerLine{}, ErrGapWindowNotElapsed
	}

	unit := estimateUnitLocked(g, gap)
	count := gap.To - gap.From + 1
	quantity := unit * count

	line := LedgerLine{
		MeterID:    meterID,
		Seq:        gap.From,
		To:         gap.To,
		Quantity:   quantity,
		Kind:       LineEstimated,
		Generation: st.currentGen,
	}
	st.lines = append(st.lines, line)

	for seq := gap.From; seq <= gap.To; seq++ {
		g.estimated[seq] = unit
	}
	g.watermark = gap.To
	drainLocked(st, g)
	syncGapTimerLocked(g, now)

	return line, nil
}

// ReconcileLate fills an estimated sequence with its actual event and appends
// only the quantity difference as a new line.
func (l *MeterLedger) ReconcileLate(ev MeterEvent) (DiffLine, bool, error) {
	if err := validateMeterEvent(ev); err != nil {
		return DiffLine{}, false, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[ev.MeterID]
	if !ok {
		return DiffLine{}, false, ErrUnknownMeter
	}
	if ev.Generation != st.currentGen {
		st.archiveForeign(ev)
		return DiffLine{}, false, nil
	}

	return reconcileLocked(st, st.current(), ev)
}

// ResetMeter starts a new generation of a metering point: the generation
// increments, the watermark returns to zero and all previous history is
// retained.
func (l *MeterLedger) ResetMeter(meterID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return 0, ErrUnknownMeter
	}
	st.currentGen++
	st.generations[st.currentGen] = newGenerationState()
	return st.currentGen, nil
}

// WatermarkOf returns the current watermark of a metering point.
func (l *MeterLedger) WatermarkOf(meterID string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return 0, ErrUnknownMeter
	}
	return st.current().watermark, nil
}

// GenerationOf returns the current generation of a metering point.
func (l *MeterLedger) GenerationOf(meterID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return 0, ErrUnknownMeter
	}
	return st.currentGen, nil
}

// Lines returns the billed lines of a metering point in booking order as a
// copy; mutating the returned slice never touches the ledger.
func (l *MeterLedger) Lines(meterID string) ([]LedgerLine, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return nil, ErrUnknownMeter
	}
	lines := make([]LedgerLine, len(st.lines))
	copy(lines, st.lines)
	return lines, nil
}

// TotalQuantity returns the sum of all billed lines of a metering point.
func (l *MeterLedger) TotalQuantity(meterID string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.meters[meterID]
	if !ok {
		return 0, ErrUnknownMeter
	}
	var total int64
	for _, line := range st.lines {
		total += line.Quantity
	}
	return total, nil
}
