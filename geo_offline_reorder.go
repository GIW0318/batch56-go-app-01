package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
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

// DefaultMaxOfflineBufferAge is the operational waiting limit for an in-window gap.
const DefaultMaxOfflineBufferAge = 2 * time.Hour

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
	Dropped  int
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
	Dropped   int
}

type gapRecord struct {
	info     GapInfo
	openedAt time.Time
}

type trackEpoch struct {
	id           int
	points       []OfflinePoint
	index        map[int64]int
	buffer       map[int64]OfflinePoint
	nextSeq      int64
	firstSeq     int64
	hasProcessed bool
	gap          *gapRecord
	createdAt    time.Time
}

type deviceState struct {
	id             string
	epochs         []*trackEpoch
	current        *trackEpoch
	nextEpochID    int
	duplicateTotal int
}

// GeoOfflineTrackReorderer reorders offline points by device sequence.
type GeoOfflineTrackReorderer struct {
	mu           sync.Mutex
	window       int64
	devices      map[string]*deviceState
	now          func() time.Time
	maxBufferAge time.Duration
}

// NewGeoOfflineTrackReorderer builds a reorderer with one gap window.
func NewGeoOfflineTrackReorderer(window int64) *GeoOfflineTrackReorderer {
	return &GeoOfflineTrackReorderer{
		window:       window,
		devices:      make(map[string]*deviceState),
		now:          time.Now,
		maxBufferAge: DefaultMaxOfflineBufferAge,
	}
}

// SetGapWindow changes how many missing sequence numbers are tolerated before interpolation.
func (r *GeoOfflineTrackReorderer) SetGapWindow(window int64) error {
	if window <= 0 {
		return fmt.Errorf("%w: window must be positive", ErrInvalidWindow)
	}
	r.mu.Lock()
	r.window = window
	r.mu.Unlock()
	return nil
}

// SetBufferMaxAge overrides the longest time an in-window gap may wait before recovery.
func (r *GeoOfflineTrackReorderer) SetBufferMaxAge(maxAge time.Duration) error {
	if maxAge <= 0 {
		return fmt.Errorf("%w: buffer max age must be positive", ErrInvalidWindow)
	}
	r.mu.Lock()
	r.maxBufferAge = maxAge
	r.mu.Unlock()
	return nil
}

// SetClock replaces the internal clock used by long-gap recovery.
func (r *GeoOfflineTrackReorderer) SetClock(now func() time.Time) {
	if now == nil {
		return
	}
	r.mu.Lock()
	r.now = now
	r.mu.Unlock()
}

// BeginDeviceGeneration closes the current sequence lineage and starts a replacement-device lineage.
func (r *GeoOfflineTrackReorderer) BeginDeviceGeneration(deviceID string) (int, error) {
	if deviceID == "" {
		return 0, fmt.Errorf("%w: device id is empty", ErrInvalidPoint)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	device := r.deviceLocked(deviceID)
	epoch := r.newEpochLocked(device)
	return epoch.id, nil
}

// BufferOffline accepts one batch of offline points for a device.
func (r *GeoOfflineTrackReorderer) BufferOffline(deviceID string, points []OfflinePoint) (BufferResult, error) {
	if deviceID == "" {
		return BufferResult{}, fmt.Errorf("%w: device id is empty", ErrInvalidPoint)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device := r.deviceLocked(deviceID)
	result := BufferResult{}
	valid := make([]OfflinePoint, 0, len(points))
	for _, point := range points {
		if point.Seq <= 0 {
			result.Rejected++
			continue
		}
		valid = append(valid, point)
	}

	if len(valid) > 0 {
		epoch := device.current
		if epoch != nil && epoch.hasProcessed && r.looksLikeDeviceResetLocked(epoch, valid) {
			epoch = r.newEpochLocked(device)
		}
		if epoch == nil {
			epoch = r.newEpochLocked(device)
		}

		acceptedAt := r.now()
		for _, point := range valid {
			if r.sequenceKnownLocked(epoch, point.Seq) {
				result.Duplicates++
				device.duplicateTotal++
				continue
			}
			epoch.buffer[point.Seq] = point
			if epoch.createdAt.IsZero() {
				epoch.createdAt = acceptedAt
			}
			result.Buffered++
		}
	}

	if result.Rejected > 0 {
		return result, fmt.Errorf("%w: %d point(s) have a non-positive sequence", ErrInvalidPoint, result.Rejected)
	}
	return result, nil
}

// OrderBySequence returns currently buffered points ordered by device sequence.
func (r *GeoOfflineTrackReorderer) OrderBySequence(deviceID string) ([]OfflinePoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrTrackNotFound, deviceID)
	}

	ordered := make([]OfflinePoint, 0)
	for _, epoch := range device.epochs {
		epochPoints := make([]OfflinePoint, 0, len(epoch.buffer))
		for _, point := range epoch.buffer {
			epochPoints = append(epochPoints, point)
		}
		sortPointsBySequence(epochPoints)
		ordered = append(ordered, epochPoints...)
	}
	return ordered, nil
}

// DetectGap reports the next hole after the processed prefix.
func (r *GeoOfflineTrackReorderer) DetectGap(deviceID string) (GapInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return GapInfo{}, fmt.Errorf("%w: %s", ErrGapNotFound, deviceID)
	}
	return r.detectGapLocked(device)
}

// Interpolate produces inferred points between two sequence numbers.
func (r *GeoOfflineTrackReorderer) Interpolate(deviceID string, fromSeq, toSeq int64) ([]OfflinePoint, error) {
	if fromSeq <= 0 || toSeq < fromSeq {
		return nil, fmt.Errorf("%w: invalid interpolation range %d..%d", ErrGapNotFound, fromSeq, toSeq)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrGapNotFound, deviceID)
	}

	for index := len(device.epochs) - 1; index >= 0; index-- {
		epoch := device.epochs[index]
		left, hasLeft := r.pointAnywhereLocked(epoch, fromSeq-1)
		right, hasRight := r.pointAnywhereLocked(epoch, toSeq+1)
		if !hasLeft || !hasRight || right.Seq <= left.Seq {
			continue
		}
		return interpolatePoints(left, right, fromSeq, toSeq), nil
	}
	return nil, fmt.Errorf("%w: no known sides for %s sequence %d..%d", ErrGapNotFound, deviceID, fromSeq, toSeq)
}

// MarkInferred flags one processed point as inferred.
func (r *GeoOfflineTrackReorderer) MarkInferred(deviceID string, seq int64) (OfflinePoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return OfflinePoint{}, fmt.Errorf("%w: device %s", ErrPointNotFound, deviceID)
	}

	for index := len(device.epochs) - 1; index >= 0; index-- {
		epoch := device.epochs[index]
		position, ok := epoch.index[seq]
		if !ok {
			continue
		}
		point := epoch.points[position]
		if !point.Inferred {
			point.Inferred = true
			epoch.points[position] = point
		}
		return point, nil
	}
	return OfflinePoint{}, fmt.Errorf("%w: sequence %d", ErrPointNotFound, seq)
}

// FlushBuffer drains the processed prefix and interpolates oversized gaps.
func (r *GeoOfflineTrackReorderer) FlushBuffer(deviceID string) (FlushResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return FlushResult{}, nil
	}

	result := FlushResult{}
	for _, epoch := range device.epochs {
		epochResult := r.flushEpochLocked(device, epoch)
		result.Processed += epochResult.Processed
		result.Inferred += epochResult.Inferred
		result.Dropped += epochResult.Dropped
		result.Held += len(epoch.buffer)
	}
	return result, nil
}

// GetTrack returns the ordered track and its segments.
func (r *GeoOfflineTrackReorderer) GetTrack(deviceID string) (Track, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return Track{}, fmt.Errorf("%w: %s", ErrTrackNotFound, deviceID)
	}

	points := make([]OfflinePoint, 0)
	segments := make([]TrackSegment, 0)
	for _, epoch := range device.epochs {
		epochPoints := append([]OfflinePoint(nil), epoch.points...)
		sortPointsBySequence(epochPoints)
		points = append(points, epochPoints...)
		segments = append(segments, buildSegments(epochPoints)...)
	}

	return Track{DeviceID: deviceID, Points: points, Segments: segments}, nil
}

// ExplainGap returns the current gap with a processing note.
func (r *GeoOfflineTrackReorderer) ExplainGap(deviceID string) (GapInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return GapInfo{}, fmt.Errorf("%w: %s", ErrGapNotFound, deviceID)
	}

	gap, err := r.detectGapLocked(device)
	if err == nil {
		return gap, nil
	}

	for index := len(device.epochs) - 1; index >= 0; index-- {
		if record := device.epochs[index].gap; record != nil {
			return record.info, nil
		}
	}
	return GapInfo{}, err
}

// Events returns fence transitions computed from measured points only.
func (r *GeoOfflineTrackReorderer) Events(deviceID string) []GeoEvent {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return nil
	}

	events := make([]GeoEvent, 0)
	activeRegion := ""
	for _, epoch := range device.epochs {
		points := append([]OfflinePoint(nil), epoch.points...)
		sortPointsBySequence(points)
		for _, point := range points {
			if point.Inferred {
				continue
			}
			if point.Region == activeRegion {
				continue
			}
			if activeRegion != "" {
				events = append(events, GeoEvent{Seq: point.Seq, Kind: EventLeave, Region: activeRegion})
			}
			if point.Region != "" {
				events = append(events, GeoEvent{Seq: point.Seq, Kind: EventEnter, Region: point.Region})
			}
			activeRegion = point.Region
		}
	}
	return events
}

// StaySeconds returns the time between the first and last processed points.
func (r *GeoOfflineTrackReorderer) StaySeconds(deviceID string) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return 0
	}

	firstAt := int64(0)
	lastAt := int64(0)
	hasPoint := false
	for _, epoch := range device.epochs {
		if len(epoch.points) == 0 {
			continue
		}
		points := append([]OfflinePoint(nil), epoch.points...)
		sortPointsBySequence(points)
		if !hasPoint {
			firstAt = points[0].At
			hasPoint = true
		}
		lastAt = points[len(points)-1].At
	}
	if !hasPoint || lastAt <= firstAt {
		return 0
	}
	return (lastAt - firstAt) / 1000
}

// SeqRange returns the lowest and highest processed sequence numbers.
func (r *GeoOfflineTrackReorderer) SeqRange(deviceID string) (int64, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	device, ok := r.devices[deviceID]
	if !ok {
		return 0, 0, fmt.Errorf("%w: %s", ErrTrackNotFound, deviceID)
	}

	var lowest, highest int64
	found := false
	for _, epoch := range device.epochs {
		for _, point := range epoch.points {
			if !found || point.Seq < lowest {
				lowest = point.Seq
			}
			if !found || point.Seq > highest {
				highest = point.Seq
			}
			found = true
		}
	}
	if !found {
		return 0, 0, fmt.Errorf("%w: %s", ErrTrackNotFound, deviceID)
	}
	return lowest, highest, nil
}

func (r *GeoOfflineTrackReorderer) deviceLocked(deviceID string) *deviceState {
	device, ok := r.devices[deviceID]
	if !ok {
		device = &deviceState{id: deviceID}
		r.devices[deviceID] = device
	}
	return device
}

func (r *GeoOfflineTrackReorderer) newEpochLocked(device *deviceState) *trackEpoch {
	device.nextEpochID++
	epoch := &trackEpoch{
		id:        device.nextEpochID,
		index:     make(map[int64]int),
		buffer:    make(map[int64]OfflinePoint),
		createdAt: r.now(),
	}
	device.epochs = append(device.epochs, epoch)
	device.current = epoch
	return epoch
}

func (r *GeoOfflineTrackReorderer) looksLikeDeviceResetLocked(epoch *trackEpoch, batch []OfflinePoint) bool {
	if len(batch) < 2 {
		return false
	}
	sorted := append([]OfflinePoint(nil), batch...)
	sortPointsBySequence(sorted)
	if sorted[0].Seq != 1 {
		return false
	}
	if _, ok := epoch.index[1]; !ok {
		return false
	}
	return sorted[len(sorted)-1].Seq < epoch.nextSeq
}

func (r *GeoOfflineTrackReorderer) sequenceKnownLocked(epoch *trackEpoch, seq int64) bool {
	_, processed := epoch.index[seq]
	_, buffered := epoch.buffer[seq]
	return processed || buffered
}

func (r *GeoOfflineTrackReorderer) pointAnywhereLocked(epoch *trackEpoch, seq int64) (OfflinePoint, bool) {
	if position, ok := epoch.index[seq]; ok {
		return epoch.points[position], true
	}
	point, ok := epoch.buffer[seq]
	return point, ok
}

func (r *GeoOfflineTrackReorderer) detectGapLocked(device *deviceState) (GapInfo, error) {
	for _, epoch := range device.epochs {
		if !epoch.hasProcessed {
			continue
		}
		minimum, ok := minimumBufferSequence(epoch)
		if !ok || minimum <= epoch.nextSeq {
			continue
		}

		fromSeq := epoch.nextSeq
		toSeq := minimum - 1
		missing := int(toSeq - fromSeq + 1)
		detail := fmt.Sprintf("缺口序号 %d..%d，缺失 %d 个", fromSeq, toSeq, missing)
		if int64(missing) > r.window {
			detail += fmt.Sprintf("；超过窗口 %d，FlushBuffer 将按两侧实测点线性插值", r.window)
		} else {
			detail += fmt.Sprintf("；不超过窗口 %d，状态为等待补齐", r.window)
		}
		return GapInfo{
			DeviceID: device.id,
			FromSeq:  fromSeq,
			ToSeq:    toSeq,
			Missing:  missing,
			State:    GapWaiting,
			Detail:   detail,
		}, nil
	}

	for index := len(device.epochs) - 1; index >= 0; index-- {
		if record := device.epochs[index].gap; record != nil {
			return record.info, nil
		}
	}
	return GapInfo{}, fmt.Errorf("%w: no open gap for %s", ErrGapNotFound, device.id)
}

func (r *GeoOfflineTrackReorderer) flushEpochLocked(device *deviceState, epoch *trackEpoch) FlushResult {
	result := FlushResult{}
	now := r.now()

	for len(epoch.buffer) > 0 {
		minimum, ok := minimumBufferSequence(epoch)
		if !ok {
			break
		}

		if !epoch.hasProcessed {
			point := epoch.buffer[minimum]
			delete(epoch.buffer, minimum)
			appendProcessedPoint(epoch, point)
			epoch.hasProcessed = true
			epoch.firstSeq = minimum
			epoch.nextSeq = minimum + 1
			result.Processed++
			continue
		}

		if minimum == epoch.nextSeq {
			point := epoch.buffer[minimum]
			delete(epoch.buffer, minimum)
			appendProcessedPoint(epoch, point)
			epoch.nextSeq = point.Seq + 1
			result.Processed++
			continue
		}

		if minimum < epoch.nextSeq {
			delete(epoch.buffer, minimum)
			continue
		}

		fromSeq := epoch.nextSeq
		toSeq := minimum - 1
		missing := int(minimum - epoch.nextSeq)
		expired := r.gapExpiredLocked(epoch, fromSeq, toSeq, now)
		oversized := r.window <= 0 || int64(missing) > r.window

		if !oversized && !expired {
			info := GapInfo{
				DeviceID: device.id,
				FromSeq:  fromSeq,
				ToSeq:    toSeq,
				Missing:  missing,
				State:    GapWaiting,
				Detail: fmt.Sprintf("缺口序号 %d..%d 共 %d 个，不超过窗口 %d；剩余点保持缓冲，不跳号处理",
					fromSeq, toSeq, missing, r.window),
			}
			r.rememberGapLocked(epoch, info, now)
			break
		}

		leftPosition, hasLeft := epoch.index[fromSeq-1]
		if !hasLeft {
			break
		}
		left := epoch.points[leftPosition]
		right := epoch.buffer[minimum]
		inferred := interpolatePoints(left, right, fromSeq, toSeq)

		dropped := 0
		detail := ""
		switch {
		case expired && !oversized:
			dropped = missing
			detail = fmt.Sprintf(
				"缺口序号 %d..%d 共 %d 个在窗口 %d 内超过最长缓冲时长 %s；已按两侧已知点插值 %d 个推断点，并丢弃 %d 个仍缺失的占位",
				fromSeq, toSeq, missing, r.window, r.maxBufferAge, len(inferred), dropped)
		case expired:
			dropped = missing
			detail = fmt.Sprintf(
				"缺口序号 %d..%d 共 %d 个超过窗口 %d 且超过最长缓冲时长 %s；已插值 %d 个推断点，并丢弃 %d 个仍缺失的占位",
				fromSeq, toSeq, missing, r.window, r.maxBufferAge, len(inferred), dropped)
		default:
			detail = fmt.Sprintf(
				"缺口序号 %d..%d 共 %d 个超过窗口 %d；已依据实测点 %d 与 %d 线性插值生成 %d 个推断点，推断段不产生围栏进出事件",
				fromSeq, toSeq, missing, r.window, left.Seq, right.Seq, len(inferred))
		}

		for _, point := range inferred {
			appendProcessedPoint(epoch, point)
			result.Inferred++
		}
		epoch.nextSeq = minimum
		result.Dropped += dropped
		epoch.gap = &gapRecord{
			info: GapInfo{
				DeviceID: device.id,
				FromSeq:  fromSeq,
				ToSeq:    toSeq,
				Missing:  missing,
				State:    GapInterpolated,
				Detail:   detail,
				Dropped:  dropped,
			},
			openedAt: now,
		}
	}

	if epoch.gap != nil &&
		epoch.gap.info.State == GapWaiting &&
		len(epoch.buffer) == 0 &&
		epoch.hasProcessed &&
		epoch.nextSeq > epoch.gap.info.ToSeq {
		epoch.gap.info.State = GapFilled
		epoch.gap.info.Detail = fmt.Sprintf(
			"缺口序号 %d..%d 已由后续补传按设备序号补齐，按序处理全部实测点，未生成推断点",
			epoch.gap.info.FromSeq, epoch.gap.info.ToSeq)
	}

	return result
}

func (r *GeoOfflineTrackReorderer) rememberGapLocked(epoch *trackEpoch, info GapInfo, now time.Time) {
	if epoch.gap != nil &&
		epoch.gap.info.FromSeq == info.FromSeq &&
		epoch.gap.info.ToSeq == info.ToSeq &&
		epoch.gap.info.State == GapWaiting {
		epoch.gap.info = info
		return
	}
	epoch.gap = &gapRecord{info: info, openedAt: now}
}

func (r *GeoOfflineTrackReorderer) gapExpiredLocked(epoch *trackEpoch, fromSeq, toSeq int64, now time.Time) bool {
	if r.maxBufferAge <= 0 {
		return false
	}
	openedAt := epoch.createdAt
	if epoch.gap != nil &&
		epoch.gap.info.FromSeq == fromSeq &&
		epoch.gap.info.ToSeq == toSeq {
		openedAt = epoch.gap.openedAt
	}
	if openedAt.IsZero() {
		openedAt = now
	}
	return !now.Before(openedAt.Add(r.maxBufferAge))
}

func appendProcessedPoint(epoch *trackEpoch, point OfflinePoint) {
	epoch.index[point.Seq] = len(epoch.points)
	epoch.points = append(epoch.points, point)
}

func minimumBufferSequence(epoch *trackEpoch) (int64, bool) {
	var minimum int64
	found := false
	for seq := range epoch.buffer {
		if !found || seq < minimum {
			minimum = seq
			found = true
		}
	}
	return minimum, found
}

func sortPointsBySequence(points []OfflinePoint) {
	sort.SliceStable(points, func(i, j int) bool {
		return points[i].Seq < points[j].Seq
	})
}

func buildSegments(points []OfflinePoint) []TrackSegment {
	if len(points) == 0 {
		return nil
	}
	segments := make([]TrackSegment, 0)
	start := 0
	currentKind := segmentKind(points[0])
	for index := 1; index < len(points); index++ {
		kind := segmentKind(points[index])
		continuous := points[index].Seq == points[index-1].Seq+1
		if kind != currentKind || !continuous {
			segments = append(segments, TrackSegment{
				Kind:    currentKind,
				FromSeq: points[start].Seq,
				ToSeq:   points[index-1].Seq,
				Points:  index - start,
			})
			start = index
			currentKind = kind
		}
	}
	segments = append(segments, TrackSegment{
		Kind:    currentKind,
		FromSeq: points[start].Seq,
		ToSeq:   points[len(points)-1].Seq,
		Points:  len(points) - start,
	})
	return segments
}

func segmentKind(point OfflinePoint) string {
	if point.Inferred {
		return SegmentInferred
	}
	return SegmentMeasured
}

func interpolatePoints(left, right OfflinePoint, fromSeq, toSeq int64) []OfflinePoint {
	count := int(toSeq - fromSeq + 1)
	points := make([]OfflinePoint, 0, count)
	sequenceSpan := float64(right.Seq - left.Seq)
	for seq := fromSeq; seq <= toSeq; seq++ {
		ratio := float64(seq-left.Seq) / sequenceSpan
		points = append(points, OfflinePoint{
			Seq:      seq,
			Lat:      left.Lat + (right.Lat-left.Lat)*ratio,
			Lng:      left.Lng + (right.Lng-left.Lng)*ratio,
			At:       int64(float64(left.At) + float64(right.At-left.At)*ratio),
			Region:   "",
			Inferred: true,
		})
	}
	return points
}
