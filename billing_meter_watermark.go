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

var errNotImplemented = errors.New("billing: not implemented")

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

// MeterLedger keeps per-meter watermarks, gaps and ledger lines.
type MeterLedger struct {
	mu         sync.Mutex
	waitWindow int64
	meters     map[string]*meterState
}

type meterState struct {
	generation int
	watermark  int64
	received   map[int64]MeterEvent
	estimated  map[int64]int64
	gapSince   int64
	lines      []LedgerLine
}

// NewMeterLedger returns a ledger with the given gap wait window in seconds.
func NewMeterLedger(waitWindow int64) (*MeterLedger, error) {
	return nil, errNotImplemented
}

// RecordEvent records one metering event.
func (l *MeterLedger) RecordEvent(ev MeterEvent) (RecordResult, error) {
	return RecordResult{}, errNotImplemented
}

// AdvanceWatermark drains consecutive events and returns the current watermark.
func (l *MeterLedger) AdvanceWatermark(meterID string) (int64, error) {
	return 0, errNotImplemented
}

// DetectGap reports the currently open gap of a metering point.
func (l *MeterLedger) DetectGap(meterID string) (Gap, bool, error) {
	return Gap{}, false, errNotImplemented
}

// EstimateGap estimates the missing usage of an open gap.
func (l *MeterLedger) EstimateGap(meterID string, now int64) (Estimate, error) {
	return Estimate{}, errNotImplemented
}

// SettleEstimated bills the estimated usage of an open gap.
func (l *MeterLedger) SettleEstimated(meterID string, now int64) (LedgerLine, error) {
	return LedgerLine{}, errNotImplemented
}

// ReconcileLate fills an estimated sequence with its actual event.
func (l *MeterLedger) ReconcileLate(ev MeterEvent) (DiffLine, bool, error) {
	return DiffLine{}, false, errNotImplemented
}

// ResetMeter starts a new generation of a metering point.
func (l *MeterLedger) ResetMeter(meterID string) (int, error) {
	return 0, errNotImplemented
}

// WatermarkOf returns the current watermark of a metering point.
func (l *MeterLedger) WatermarkOf(meterID string) (int64, error) {
	return 0, errNotImplemented
}

// GenerationOf returns the current generation of a metering point.
func (l *MeterLedger) GenerationOf(meterID string) (int, error) {
	return 0, errNotImplemented
}

// Lines returns the billed lines of a metering point in booking order.
func (l *MeterLedger) Lines(meterID string) ([]LedgerLine, error) {
	return nil, errNotImplemented
}

// TotalQuantity returns the sum of all billed lines of a metering point.
func (l *MeterLedger) TotalQuantity(meterID string) (int64, error) {
	return 0, errNotImplemented
}
