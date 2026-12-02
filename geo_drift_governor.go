package task

import (
	"errors"
	"math"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidProfile  = errors.New("invalid device profile")
	ErrProfileNotFound = errors.New("device profile not found")
	ErrInvalidPoint    = errors.New("invalid geo point")
	ErrDeviceUnknown   = errors.New("device unknown")
	ErrSignalState     = errors.New("signal state does not allow the operation")
	ErrPointNotFound   = errors.New("point not found")
)

// Signal states of one device.
const (
	SignalNormal     = "normal"
	SignalDegraded   = "degraded"
	SignalRecovering = "recovering"
)

// Fence states of one device.
const (
	FenceInside  = "inside"
	FenceOutside = "outside"
	FenceUnknown = "unknown"
)

// Fence event kinds.
const (
	EventEnter = "enter"
	EventExit  = "exit"
)

// Suspension causes.
const (
	CauseConsecutiveDrift = "consecutive_drift"
	CauseManual           = "manual"
)

// Drift reasons.
const (
	ReasonSpeedExceeded   = "speed_exceeded"
	ReasonNonPositiveGap  = "non_positive_interval"
	ReasonSignalSuspended = "signal_suspended"
)

// GeoPoint is one reported position of a device.
type GeoPoint struct {
	PointID  string
	DeviceID string
	Lat      float64
	Lon      float64
	At       int64
	Inside   bool
}

// DeviceProfile carries the reachable speed limit of one device type.
type DeviceProfile struct {
	DeviceType     string
	MaxSpeed       float64
	DriftThreshold int
}

// PointVerdict reports how one point was classified.
type PointVerdict struct {
	PointID   string
	DeviceID  string
	Valid     bool
	Drift     bool
	Suspended bool
	Speed     float64
	Reason    string
}

// SignalState is the drift signal of one device.
type SignalState struct {
	DeviceID         string
	State            string
	Cause            string
	ConsecutiveDrift int
	TotalDrift       int
	Since            int64
}

// DriftWindow is one run of consecutive drift points.
type DriftWindow struct {
	DeviceID string
	StartAt  int64
	EndAt    int64
	Points   int
	Open     bool
}

// FenceEvent is one enter or exit emitted from a valid point.
type FenceEvent struct {
	DeviceID  string
	Kind      string
	At        int64
	PointID   string
	Recovered bool
}

// DriftExplanation records why one point was classified as drift.
type DriftExplanation struct {
	DeviceID         string
	PointID          string
	DeviceType       string
	Drift            bool
	Speed            float64
	MaxSpeed         float64
	DriftThreshold   int
	Reason           string
	LastValidPointID string
	LastValidAt      int64
}

// GeoDriftSignalGovernor filters drift points and governs the fence signal.
type GeoDriftSignalGovernor struct {
	profiles map[string]DeviceProfile
	devices  map[string]*deviceState
}

// deviceState holds the per-device evaluation progress.
type deviceState struct {
	deviceID         string
	lastValid        *GeoPoint
	fence            string
	signal           string
	cause            string
	signalSince      int64
	consecutiveDrift int
	totalDrift       int
	windows          []DriftWindow
	events           []FenceEvent
	explanations     map[string]DriftExplanation
}

// NewGeoDriftSignalGovernor builds an empty governor.
func NewGeoDriftSignalGovernor() *GeoDriftSignalGovernor {
	return &GeoDriftSignalGovernor{
		profiles: map[string]DeviceProfile{},
		devices:  map[string]*deviceState{},
	}
}

// SetDeviceProfile configures the reachable speed limit of one device type.
func (g *GeoDriftSignalGovernor) SetDeviceProfile(deviceType string, maxSpeed float64, driftThreshold int) error {
	if deviceType == "" || maxSpeed <= 0 || driftThreshold <= 0 {
		return ErrInvalidProfile
	}
	g.profiles[deviceType] = DeviceProfile{
		DeviceType:     deviceType,
		MaxSpeed:       maxSpeed,
		DriftThreshold: driftThreshold,
	}
	return nil
}

// ValidatePoint classifies one point and advances the device only when it is valid.
func (g *GeoDriftSignalGovernor) ValidatePoint(deviceType string, p GeoPoint) (PointVerdict, error) {
	profile, ok := g.profiles[deviceType]
	if !ok {
		return PointVerdict{}, ErrProfileNotFound
	}
	if p.PointID == "" || p.DeviceID == "" || p.At <= 0 {
		return PointVerdict{}, ErrInvalidPoint
	}

	dev := g.deviceFor(p.DeviceID)
	verdict := PointVerdict{PointID: p.PointID, DeviceID: p.DeviceID}

	if dev.signal == SignalDegraded && dev.cause == CauseManual {
		verdict.Suspended = true
		return verdict, nil
	}

	if dev.lastValid == nil {
		first := p
		dev.lastValid = &first
		dev.fence = fenceOf(p)
		verdict.Valid = true
		return verdict, nil
	}

	drift, speed, reason := judgeDrift(profile, *dev.lastValid, p)
	verdict.Speed = speed
	if drift {
		return g.recordDrift(deviceType, profile, dev, p, speed, reason, verdict), nil
	}

	return g.acceptValid(dev, p, verdict), nil
}

// DetectDrift reports whether one point exceeds the reachable speed without changing state.
func (g *GeoDriftSignalGovernor) DetectDrift(deviceType string, p GeoPoint) (bool, error) {
	profile, ok := g.profiles[deviceType]
	if !ok {
		return false, ErrProfileNotFound
	}
	if p.PointID == "" || p.DeviceID == "" || p.At <= 0 {
		return false, ErrInvalidPoint
	}
	dev, ok := g.devices[p.DeviceID]
	if !ok || dev.lastValid == nil {
		return false, nil
	}
	drift, _, _ := judgeDrift(profile, *dev.lastValid, p)
	return drift, nil
}

// SuspendEvaluation pauses fence evaluation of one device.
func (g *GeoDriftSignalGovernor) SuspendEvaluation(deviceID string, at int64) (SignalState, error) {
	dev, ok := g.devices[deviceID]
	if !ok {
		return SignalState{}, ErrDeviceUnknown
	}
	dev.signal = SignalDegraded
	dev.cause = CauseManual
	dev.signalSince = at
	closeOpenWindow(dev)
	return signalSnapshot(dev), nil
}

// ResumeEvaluation resumes fence evaluation from the last valid point.
func (g *GeoDriftSignalGovernor) ResumeEvaluation(deviceID string, at int64) (SignalState, error) {
	dev, ok := g.devices[deviceID]
	if !ok {
		return SignalState{}, ErrDeviceUnknown
	}
	if dev.signal != SignalDegraded {
		return SignalState{}, ErrSignalState
	}
	dev.signal = SignalNormal
	dev.cause = ""
	dev.signalSince = 0
	dev.consecutiveDrift = 0
	closeOpenWindow(dev)
	return signalSnapshot(dev), nil
}

// CountDrift returns how many drift points one device has accumulated.
func (g *GeoDriftSignalGovernor) CountDrift(deviceID string) int {
	dev, ok := g.devices[deviceID]
	if !ok {
		return 0
	}
	return dev.totalDrift
}

// ListDriftWindows returns every drift window of one device in order.
func (g *GeoDriftSignalGovernor) ListDriftWindows(deviceID string) []DriftWindow {
	dev, ok := g.devices[deviceID]
	if !ok {
		return nil
	}
	windows := make([]DriftWindow, len(dev.windows))
	copy(windows, dev.windows)
	return windows
}

// ExplainDrift returns the recorded explanation of one drift point.
func (g *GeoDriftSignalGovernor) ExplainDrift(deviceID, pointID string) (DriftExplanation, error) {
	dev, ok := g.devices[deviceID]
	if !ok {
		return DriftExplanation{}, ErrPointNotFound
	}
	explanation, ok := dev.explanations[pointID]
	if !ok {
		return DriftExplanation{}, ErrPointNotFound
	}
	return explanation, nil
}

// GetSignalState returns the current signal state of one device.
func (g *GeoDriftSignalGovernor) GetSignalState(deviceID string) (SignalState, error) {
	dev, ok := g.devices[deviceID]
	if !ok {
		return SignalState{}, ErrDeviceUnknown
	}
	return signalSnapshot(dev), nil
}

// FenceStateOf returns the current fence state of one device.
func (g *GeoDriftSignalGovernor) FenceStateOf(deviceID string) (string, error) {
	dev, ok := g.devices[deviceID]
	if !ok {
		return "", ErrDeviceUnknown
	}
	return dev.fence, nil
}

// Events returns every fence event emitted for one device.
func (g *GeoDriftSignalGovernor) Events(deviceID string) []FenceEvent {
	dev, ok := g.devices[deviceID]
	if !ok {
		return nil
	}
	events := make([]FenceEvent, len(dev.events))
	copy(events, dev.events)
	return events
}

// LastValidPoint returns the last point that advanced the device.
func (g *GeoDriftSignalGovernor) LastValidPoint(deviceID string) (GeoPoint, bool) {
	dev, ok := g.devices[deviceID]
	if !ok || dev.lastValid == nil {
		return GeoPoint{}, false
	}
	return *dev.lastValid, true
}

// DistanceMeters returns the flat distance between two points in meters.
func DistanceMeters(a, b GeoPoint) float64 {
	const earthRadiusMeters = 6371000.0
	lat1 := degreesToRadians(a.Lat)
	lat2 := degreesToRadians(b.Lat)
	meanLat := (lat1 + lat2) / 2
	x := (degreesToRadians(b.Lon) - degreesToRadians(a.Lon)) * math.Cos(meanLat)
	y := lat2 - lat1
	return earthRadiusMeters * math.Sqrt(x*x+y*y)
}

func (g *GeoDriftSignalGovernor) deviceFor(deviceID string) *deviceState {
	dev, ok := g.devices[deviceID]
	if !ok {
		dev = &deviceState{
			deviceID:     deviceID,
			fence:        FenceUnknown,
			signal:       SignalNormal,
			explanations: map[string]DriftExplanation{},
		}
		g.devices[deviceID] = dev
	}
	return dev
}

// judgeDrift compares a point with the last valid point using a snapshot of
// the device-type profile. A non-positive time interval is always drift.
func judgeDrift(profile DeviceProfile, last, p GeoPoint) (bool, float64, string) {
	gap := p.At - last.At
	if gap <= 0 {
		return true, 0, ReasonNonPositiveGap
	}
	speed := DistanceMeters(last, p) / (float64(gap) / 1000.0)
	if speed > profile.MaxSpeed {
		return true, speed, ReasonSpeedExceeded
	}
	return false, speed, ""
}

func (g *GeoDriftSignalGovernor) recordDrift(deviceType string, profile DeviceProfile, dev *deviceState, p GeoPoint, speed float64, reason string, verdict PointVerdict) PointVerdict {
	verdict.Drift = true
	verdict.Reason = reason
	if dev.signal == SignalDegraded {
		verdict.Suspended = true
	}

	dev.totalDrift++
	dev.consecutiveDrift++

	if len(dev.windows) == 0 || !dev.windows[len(dev.windows)-1].Open {
		dev.windows = append(dev.windows, DriftWindow{
			DeviceID: p.DeviceID,
			StartAt:  p.At,
			EndAt:    p.At,
			Points:   1,
			Open:     true,
		})
	} else {
		window := &dev.windows[len(dev.windows)-1]
		window.EndAt = p.At
		window.Points++
	}

	dev.explanations[p.PointID] = DriftExplanation{
		DeviceID:         p.DeviceID,
		PointID:          p.PointID,
		DeviceType:       deviceType,
		Drift:            true,
		Speed:            speed,
		MaxSpeed:         profile.MaxSpeed,
		DriftThreshold:   profile.DriftThreshold,
		Reason:           reason,
		LastValidPointID: dev.lastValid.PointID,
		LastValidAt:      dev.lastValid.At,
	}

	if dev.signal != SignalDegraded && dev.consecutiveDrift >= profile.DriftThreshold {
		dev.signal = SignalDegraded
		dev.cause = CauseConsecutiveDrift
		dev.signalSince = p.At
	}
	return verdict
}

func (g *GeoDriftSignalGovernor) acceptValid(dev *deviceState, p GeoPoint, verdict PointVerdict) PointVerdict {
	wasDegraded := dev.signal == SignalDegraded
	next := p
	dev.lastValid = &next
	dev.consecutiveDrift = 0
	dev.signal = SignalNormal
	dev.cause = ""
	dev.signalSince = 0
	closeOpenWindow(dev)
	verdict.Valid = true

	newFence := fenceOf(p)
	if newFence != dev.fence {
		kind := EventExit
		if newFence == FenceInside {
			kind = EventEnter
		}
		dev.events = append(dev.events, FenceEvent{
			DeviceID:  p.DeviceID,
			Kind:      kind,
			At:        p.At,
			PointID:   p.PointID,
			Recovered: wasDegraded,
		})
		dev.fence = newFence
	}
	return verdict
}

func closeOpenWindow(dev *deviceState) {
	if len(dev.windows) == 0 {
		return
	}
	dev.windows[len(dev.windows)-1].Open = false
}

func signalSnapshot(dev *deviceState) SignalState {
	return SignalState{
		DeviceID:         dev.deviceID,
		State:            dev.signal,
		Cause:            dev.cause,
		ConsecutiveDrift: dev.consecutiveDrift,
		TotalDrift:       dev.totalDrift,
		Since:            dev.signalSince,
	}
}

func fenceOf(p GeoPoint) string {
	if p.Inside {
		return FenceInside
	}
	return FenceOutside
}

func degreesToRadians(degrees float64) float64 {
	return degrees * math.Pi / 180
}
