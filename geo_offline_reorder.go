package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPoint  = errors.New("invalid offline point")
	ErrInvalidWindow = errors.New("invalid gap window")
	ErrTrackNotFound = errors.New("track not found")
	ErrGapNotFound   = errors.New("gap not found")
	ErrPointNotFound = errors.New("point not found")
	ErrBadSnapshot   = errors.New("malformed track snapshot")
)

// Segment kinds.
const (
	SegmentMeasured = "measured"
	SegmentInferred = "inferred"
)

// Gap states.
const (
	GapWaiting      = "waiting"
	GapInterpolated = "interpolated"
	GapFilled       = "filled"
)

// Event kinds.
const (
	EventEnter = "enter"
	EventLeave = "leave"
)

// OfflinePoint is one position reported by a device after it comes back online.
type OfflinePoint struct {
	Seq      int64
	Lat      float64
	Lng      float64
	At       int64
	Region   string
	Inferred bool
}

// TrackSegment is a run of consecutive measured or inferred points.
type TrackSegment struct {
	Kind    string
	FromSeq int64
	ToSeq   int64
	Points  int
}

// GapInfo describes a hole in one device sequence.
type GapInfo struct {
	DeviceID string
	FromSeq  int64
	ToSeq    int64
	Missing  int
	State    string
	Detail   string
}

// GeoEvent is one fence transition produced by measured points only.
type GeoEvent struct {
	Seq    int64
	Kind   string
	Region string
}

// Track is the ordered point sequence of one device.
type Track struct {
	DeviceID string
	Points   []OfflinePoint
	Segments []TrackSegment
}

// BufferResult reports what happened while accepting offline points.
type BufferResult struct {
	Buffered   int
	Duplicates int
	Rejected   int
}

// FlushResult reports what happened while draining the buffer.
type FlushResult struct {
	Processed int
	Inferred  int
	Held      int
}

// GeoOfflineTrackReorderer reorders offline points by device sequence.
type GeoOfflineTrackReorderer struct {
}

// NewGeoOfflineTrackReorderer builds a reorderer with one gap window.
func NewGeoOfflineTrackReorderer(window int64) *GeoOfflineTrackReorderer {
	return &GeoOfflineTrackReorderer{}
}

// SetGapWindow changes how many missing sequence numbers are tolerated before interpolation.
func (r *GeoOfflineTrackReorderer) SetGapWindow(window int64) error {
	return errNotImplemented
}

// BufferOffline accepts one batch of offline points for a device.
func (r *GeoOfflineTrackReorderer) BufferOffline(deviceID string, points []OfflinePoint) (BufferResult, error) {
	return BufferResult{}, errNotImplemented
}

// OrderBySequence returns currently buffered points ordered by device sequence.
func (r *GeoOfflineTrackReorderer) OrderBySequence(deviceID string) ([]OfflinePoint, error) {
	return nil, errNotImplemented
}

// DetectGap reports the next hole after the processed prefix.
func (r *GeoOfflineTrackReorderer) DetectGap(deviceID string) (GapInfo, error) {
	return GapInfo{}, errNotImplemented
}

// Interpolate produces inferred points between two sequence numbers.
func (r *GeoOfflineTrackReorderer) Interpolate(deviceID string, fromSeq, toSeq int64) ([]OfflinePoint, error) {
	return nil, errNotImplemented
}

// MarkInferred flags one processed point as inferred.
func (r *GeoOfflineTrackReorderer) MarkInferred(deviceID string, seq int64) (OfflinePoint, error) {
	return OfflinePoint{}, errNotImplemented
}

// FlushBuffer drains the processed prefix and interpolates oversized gaps.
func (r *GeoOfflineTrackReorderer) FlushBuffer(deviceID string) (FlushResult, error) {
	return FlushResult{}, errNotImplemented
}

// GetTrack returns the ordered track and its segments.
func (r *GeoOfflineTrackReorderer) GetTrack(deviceID string) (Track, error) {
	return Track{}, errNotImplemented
}

// ExplainGap returns the current gap with a processing note.
func (r *GeoOfflineTrackReorderer) ExplainGap(deviceID string) (GapInfo, error) {
	return GapInfo{}, errNotImplemented
}

// Events returns fence transitions computed from measured points only.
func (r *GeoOfflineTrackReorderer) Events(deviceID string) []GeoEvent {
	return nil
}

// StaySeconds returns the time between the first and last processed points.
func (r *GeoOfflineTrackReorderer) StaySeconds(deviceID string) int64 {
	return 0
}

// SeqRange returns the lowest and highest processed sequence numbers.
func (r *GeoOfflineTrackReorderer) SeqRange(deviceID string) (int64, int64, error) {
	return 0, 0, errNotImplemented
}
