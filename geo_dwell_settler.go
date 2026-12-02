package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewGeoDwellSegmentSettler builds an empty dwell settler.
func NewGeoDwellSegmentSettler(radiusM, maxSpeedMPS float64, maxDwellSec int64) *GeoDwellSegmentSettler {
	return &GeoDwellSegmentSettler{}
}

// SetFence registers one circular geofence.
func (s *GeoDwellSegmentSettler) SetFence(fenceID string, centerX, centerY, radiusM float64) (Fence, error) {
	return Fence{}, errNotImplemented
}

// TrackDwell records one position sample for a device inside a fence.
func (s *GeoDwellSegmentSettler) TrackDwell(deviceID, fenceID string, p Point) (DwellSegment, error) {
	return DwellSegment{}, errNotImplemented
}

// PruneNoise removes samples whose speed exceeds the threshold.
func (s *GeoDwellSegmentSettler) PruneNoise(points []Point, maxSpeed float64) ([]Point, int, error) {
	return nil, 0, errNotImplemented
}

// CloseDwell closes an accumulating segment when the device leaves.
func (s *GeoDwellSegmentSettler) CloseDwell(deviceID, segmentID string, at int64) (DwellSegment, error) {
	return DwellSegment{}, errNotImplemented
}

// SettleDwell settles one closed dwell segment exactly once.
func (s *GeoDwellSegmentSettler) SettleDwell(deviceID, segmentID string, at int64) (Settlement, error) {
	return Settlement{}, errNotImplemented
}

// MergeDwellSegments merges overlapping segments of one device into one.
func (s *GeoDwellSegmentSettler) MergeDwellSegments(deviceID string, segmentIDs []string) (DwellSegment, error) {
	return DwellSegment{}, errNotImplemented
}

// ListDwells returns all dwell segments of one device in creation order.
func (s *GeoDwellSegmentSettler) ListDwells(deviceID string) []DwellSegment {
	return nil
}

// Settlements returns settled durations of one device in settlement order.
func (s *GeoDwellSegmentSettler) Settlements(deviceID string) []Settlement {
	return nil
}

// ExplainDwell describes one dwell segment and its provenance.
func (s *GeoDwellSegmentSettler) ExplainDwell(deviceID, segmentID string) (DwellExplanation, error) {
	return DwellExplanation{}, errNotImplemented
}

// GetDwellState returns the state of one dwell segment.
func (s *GeoDwellSegmentSettler) GetDwellState(deviceID, segmentID string) (string, error) {
	return "", errNotImplemented
}

// FenceDwellTotal returns the settled dwell seconds recorded for one fence.
func (s *GeoDwellSegmentSettler) FenceDwellTotal(fenceID string) int64 {
	return 0
}
