package task

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrInvalidFence    = errors.New("invalid fence definition")
	ErrFenceNotFound   = errors.New("fence not found")
	ErrInvalidDevice   = errors.New("invalid device id")
	ErrInvalidPoint    = errors.New("invalid tracking point")
	ErrInvalidSpeed    = errors.New("invalid speed threshold")
	ErrInvalidMaxDwell = errors.New("invalid maximum dwell duration")
	ErrPointOutside    = errors.New("point is outside the fence")
	ErrSegmentNotFound = errors.New("dwell segment not found")
	ErrSegmentOpen     = errors.New("dwell segment is still accumulating")
	ErrSegmentState    = errors.New("dwell segment state does not allow the operation")
	ErrAlreadySettled  = errors.New("dwell segment already settled")
	ErrNoSegments      = errors.New("at least two segments are required")
	ErrNoOverlap       = errors.New("dwell segments do not overlap")
)

// Dwell segment states.
const (
	DwellAccumulating = "accumulating"
	DwellClosed       = "closed"
	DwellSettled      = "settled"
	DwellMerged       = "merged"
)

// Point is one position sample of a device.
type Point struct {
	At    int64
	X     float64
	Y     float64
	Speed float64
}

// Fence is one circular geofence.
type Fence struct {
	FenceID string
	CenterX float64
	CenterY float64
	RadiusM float64
}

// DwellSegment is one continuous stay inside a fence.
type DwellSegment struct {
	SegmentID  string
	DeviceID   string
	FenceID    string
	Start      int64
	End        int64
	Accum      int64
	State      string
	MergedFrom []string
	Settled    bool
}

// Settlement records one settled stay duration.
type Settlement struct {
	SegmentID  string
	DeviceID   string
	FenceID    string
	Duration   int64
	SettledAt  int64
	Settlement int
}

// DwellExplanation describes how one dwell segment was formed.
type DwellExplanation struct {
	SegmentID  string
	DeviceID   string
	FenceID    string
	State      string
	Accum      int64
	Settled    bool
	MergedFrom []string
}

// GeoDwellSegmentSettler owns geofences, dwell segments and their settlements.
type GeoDwellSegmentSettler struct {
	radiusM      float64
	maxSpeedMPS  float64
	maxDwellSec  int64
	fences       map[string]Fence
	devices      map[string]*deviceDwell
	fenceTotals  map[string]int64
	mergeCounter int64
}

// deviceDwell keeps the segments, settlement history and runtime tracking
// state of one device.
type deviceDwell struct {
	segments       []*DwellSegment
	byID           map[string]*DwellSegment
	settlements    []Settlement
	currentID      string
	lastValid      Point
	hasLastValid   bool
	segmentCounter int64
	settleCounter  int
}

// NewGeoDwellSegmentSettler builds an empty dwell settler.
func NewGeoDwellSegmentSettler(radiusM, maxSpeedMPS float64, maxDwellSec int64) *GeoDwellSegmentSettler {
	return &GeoDwellSegmentSettler{
		radiusM:     radiusM,
		maxSpeedMPS: maxSpeedMPS,
		maxDwellSec: maxDwellSec,
		fences:      make(map[string]Fence),
		devices:     make(map[string]*deviceDwell),
		fenceTotals: make(map[string]int64),
	}
}

// SetFence registers one circular geofence.
func (s *GeoDwellSegmentSettler) SetFence(fenceID string, centerX, centerY, radiusM float64) (Fence, error) {
	if strings.TrimSpace(fenceID) == "" || radiusM <= 0 {
		return Fence{}, ErrInvalidFence
	}
	fence := Fence{
		FenceID: fenceID,
		CenterX: centerX,
		CenterY: centerY,
		RadiusM: radiusM,
	}
	s.fences[fenceID] = fence
	return fence, nil
}

// TrackDwell records one position sample for a device inside a fence.
func (s *GeoDwellSegmentSettler) TrackDwell(deviceID, fenceID string, p Point) (DwellSegment, error) {
	fence, ok := s.fences[fenceID]
	if !ok {
		return DwellSegment{}, ErrFenceNotFound
	}
	if strings.TrimSpace(deviceID) == "" {
		return DwellSegment{}, ErrInvalidDevice
	}
	if !validPoint(p) {
		return DwellSegment{}, ErrInvalidPoint
	}
	if euclideanDistance(p.X, p.Y, fence.CenterX, fence.CenterY) > fence.RadiusM {
		return DwellSegment{}, ErrPointOutside
	}

	dev := s.getDevice(deviceID)

	// Abnormal-speed samples are dropped entirely: they neither accumulate
	// dwell nor become the reference for later displacement checks.
	if s.maxSpeedMPS > 0 && p.Speed > s.maxSpeedMPS {
		if dev.currentID != "" {
			return *dev.byID[dev.currentID], nil
		}
		return DwellSegment{}, nil
	}

	segment := s.pickSegment(dev, deviceID, fenceID, p)
	segment.End = p.At
	segment.Accum = p.At - segment.Start
	dev.lastValid = p
	dev.hasLastValid = true

	return *segment, nil
}

// PruneNoise removes samples whose speed exceeds the threshold.
func (s *GeoDwellSegmentSettler) PruneNoise(points []Point, maxSpeed float64) ([]Point, int, error) {
	if maxSpeed <= 0 {
		return nil, 0, ErrInvalidSpeed
	}
	kept := make([]Point, 0, len(points))
	removed := 0
	for _, point := range points {
		if point.Speed > maxSpeed {
			removed++
			continue
		}
		kept = append(kept, point)
	}
	return kept, removed, nil
}

// CloseDwell closes an accumulating segment when the device leaves.
func (s *GeoDwellSegmentSettler) CloseDwell(deviceID, segmentID string, at int64) (DwellSegment, error) {
	segment, err := s.findSegment(deviceID, segmentID)
	if err != nil {
		return DwellSegment{}, err
	}
	if segment.State != DwellAccumulating {
		return DwellSegment{}, ErrSegmentState
	}

	end := at
	if s.maxDwellSec > 0 {
		cappedEnd := segment.Start + s.maxDwellSec
		if end > cappedEnd {
			end = cappedEnd
		}
	}
	segment.End = end
	segment.Accum = end - segment.Start
	segment.State = DwellClosed

	dev := s.devices[deviceID]
	if dev.currentID == segmentID {
		dev.currentID = ""
	}
	return *segment, nil
}

// SettleDwell settles one closed dwell segment exactly once.
func (s *GeoDwellSegmentSettler) SettleDwell(deviceID, segmentID string, at int64) (Settlement, error) {
	segment, err := s.findSegment(deviceID, segmentID)
	if err != nil {
		return Settlement{}, err
	}
	if segment.Settled {
		return Settlement{}, ErrAlreadySettled
	}
	isMergeResult := len(segment.MergedFrom) > 0
	if segment.State != DwellClosed && !(segment.State == DwellMerged && isMergeResult) {
		return Settlement{}, ErrSegmentOpen
	}

	dev := s.devices[deviceID]
	dev.settleCounter++
	settlement := Settlement{
		SegmentID:  segment.SegmentID,
		DeviceID:   deviceID,
		FenceID:    segment.FenceID,
		Duration:   segment.End - segment.Start,
		SettledAt:  at,
		Settlement: dev.settleCounter,
	}
	segment.State = DwellSettled
	segment.Settled = true
	// Source segments are consumed by the settled merge result, so they can
	// never be closed, merged or settled again.
	if isMergeResult {
		for _, sourceID := range segment.MergedFrom {
			if source, exists := dev.byID[sourceID]; exists {
				source.Settled = true
			}
		}
	}
	dev.settlements = append(dev.settlements, settlement)
	s.fenceTotals[segment.FenceID] += settlement.Duration

	return settlement, nil
}

// MergeDwellSegments merges overlapping segments of one device into one.
func (s *GeoDwellSegmentSettler) MergeDwellSegments(deviceID string, segmentIDs []string) (DwellSegment, error) {
	if len(segmentIDs) < 2 {
		return DwellSegment{}, ErrNoSegments
	}
	dev, ok := s.devices[deviceID]
	if !ok {
		dev = nil
	}

	// Validate everything first so a rejected merge leaves state untouched.
	participants := make([]*DwellSegment, 0, len(segmentIDs))
	for _, id := range segmentIDs {
		if dev == nil {
			return DwellSegment{}, ErrSegmentNotFound
		}
		segment, exists := dev.byID[id]
		if !exists {
			return DwellSegment{}, ErrSegmentNotFound
		}
		if segment.Settled {
			return DwellSegment{}, ErrAlreadySettled
		}
		if segment.State != DwellAccumulating && segment.State != DwellClosed {
			return DwellSegment{}, ErrSegmentState
		}
		participants = append(participants, segment)
	}

	sorted := make([]*DwellSegment, len(participants))
	copy(sorted, participants)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].End < sorted[j].End
	})
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Start > sorted[i-1].End {
			return DwellSegment{}, ErrNoOverlap
		}
	}

	start := sorted[0].Start
	end := sorted[0].End
	for _, segment := range sorted[1:] {
		if segment.End > end {
			end = segment.End
		}
	}

	s.mergeCounter++
	mergedID := deviceID + "-merged-" + strconv.FormatInt(s.mergeCounter, 10)
	merged := &DwellSegment{
		SegmentID:  mergedID,
		DeviceID:   deviceID,
		FenceID:    sorted[0].FenceID,
		Start:      start,
		End:        end,
		Accum:      end - start,
		State:      DwellMerged,
		MergedFrom: append([]string(nil), segmentIDs...),
		Settled:    false,
	}

	for _, segment := range participants {
		segment.State = DwellMerged
		if dev.currentID == segment.SegmentID {
			dev.currentID = ""
		}
	}
	dev.segments = append(dev.segments, merged)
	dev.byID[mergedID] = merged

	return *merged, nil
}

// ListDwells returns all dwell segments of one device in creation order.
func (s *GeoDwellSegmentSettler) ListDwells(deviceID string) []DwellSegment {
	dev, ok := s.devices[deviceID]
	if !ok {
		return []DwellSegment{}
	}
	list := make([]DwellSegment, 0, len(dev.segments))
	for _, segment := range dev.segments {
		copySegment := *segment
		copySegment.MergedFrom = append([]string(nil), segment.MergedFrom...)
		list = append(list, copySegment)
	}
	return list
}

// Settlements returns settled durations of one device in settlement order.
func (s *GeoDwellSegmentSettler) Settlements(deviceID string) []Settlement {
	dev, ok := s.devices[deviceID]
	if !ok {
		return []Settlement{}
	}
	return append([]Settlement(nil), dev.settlements...)
}

// ExplainDwell describes one dwell segment and its provenance.
func (s *GeoDwellSegmentSettler) ExplainDwell(deviceID, segmentID string) (DwellExplanation, error) {
	segment, err := s.findSegment(deviceID, segmentID)
	if err != nil {
		return DwellExplanation{}, err
	}
	return DwellExplanation{
		SegmentID:  segment.SegmentID,
		DeviceID:   segment.DeviceID,
		FenceID:    segment.FenceID,
		State:      segment.State,
		Accum:      segment.Accum,
		Settled:    segment.Settled,
		MergedFrom: append([]string(nil), segment.MergedFrom...),
	}, nil
}

// GetDwellState returns the state of one dwell segment.
func (s *GeoDwellSegmentSettler) GetDwellState(deviceID, segmentID string) (string, error) {
	segment, err := s.findSegment(deviceID, segmentID)
	if err != nil {
		return "", err
	}
	return segment.State, nil
}

// FenceDwellTotal returns the settled dwell seconds recorded for one fence.
func (s *GeoDwellSegmentSettler) FenceDwellTotal(fenceID string) int64 {
	return s.fenceTotals[fenceID]
}

func (s *GeoDwellSegmentSettler) getDevice(deviceID string) *deviceDwell {
	dev, ok := s.devices[deviceID]
	if !ok {
		dev = &deviceDwell{byID: make(map[string]*DwellSegment)}
		s.devices[deviceID] = dev
	}
	return dev
}

func (s *GeoDwellSegmentSettler) findSegment(deviceID, segmentID string) (*DwellSegment, error) {
	dev, ok := s.devices[deviceID]
	if !ok {
		return nil, ErrSegmentNotFound
	}
	segment, exists := dev.byID[segmentID]
	if !exists {
		return nil, ErrSegmentNotFound
	}
	return segment, nil
}

func (s *GeoDwellSegmentSettler) pickSegment(dev *deviceDwell, deviceID, fenceID string, p Point) *DwellSegment {
	current := dev.currentID
	switch {
	case current == "":
		return s.startSegment(dev, deviceID, fenceID, p)
	case dev.hasLastValid && p.At < dev.byID[current].End:
		// Backfilled sample registered before the previous segment ended:
		// start a separate segment so the overlapping ranges can be merged.
		return s.startSegment(dev, deviceID, fenceID, p)
	case dev.hasLastValid &&
		euclideanDistance(p.X, p.Y, dev.lastValid.X, dev.lastValid.Y) >= s.radiusM:
		// The device moved far enough from its last valid position for this
		// sample to start a new stay.
		return s.startSegment(dev, deviceID, fenceID, p)
	default:
		return dev.byID[current]
	}
}

func (s *GeoDwellSegmentSettler) startSegment(dev *deviceDwell, deviceID, fenceID string, p Point) *DwellSegment {
	dev.segmentCounter++
	segment := &DwellSegment{
		SegmentID: deviceID + "-seg-" + strconv.FormatInt(dev.segmentCounter, 10),
		DeviceID:  deviceID,
		FenceID:   fenceID,
		Start:     p.At,
		End:       p.At,
		Accum:     0,
		State:     DwellAccumulating,
	}
	dev.segments = append(dev.segments, segment)
	dev.byID[segment.SegmentID] = segment
	dev.currentID = segment.SegmentID
	return segment
}

func validPoint(p Point) bool {
	if p.At < 0 {
		return false
	}
	return isFinite(p.X) && isFinite(p.Y)
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func euclideanDistance(x1, y1, x2, y2 float64) float64 {
	dx := x1 - x2
	dy := y1 - y2
	return math.Sqrt(dx*dx + dy*dy)
}
