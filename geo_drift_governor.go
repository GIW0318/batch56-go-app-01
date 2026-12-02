package task

import "errors"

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
}

// NewGeoDriftSignalGovernor builds an empty governor.
func NewGeoDriftSignalGovernor() *GeoDriftSignalGovernor {
	return &GeoDriftSignalGovernor{}
}

// SetDeviceProfile configures the reachable speed limit of one device type.
func (g *GeoDriftSignalGovernor) SetDeviceProfile(deviceType string, maxSpeed float64, driftThreshold int) error {
	return errNotImplemented
}

// ValidatePoint classifies one point and advances the device only when it is valid.
func (g *GeoDriftSignalGovernor) ValidatePoint(deviceType string, p GeoPoint) (PointVerdict, error) {
	return PointVerdict{}, errNotImplemented
}

// DetectDrift reports whether one point exceeds the reachable speed without changing state.
func (g *GeoDriftSignalGovernor) DetectDrift(deviceType string, p GeoPoint) (bool, error) {
	return false, errNotImplemented
}

// SuspendEvaluation pauses fence evaluation of one device.
func (g *GeoDriftSignalGovernor) SuspendEvaluation(deviceID string, at int64) (SignalState, error) {
	return SignalState{}, errNotImplemented
}

// ResumeEvaluation resumes fence evaluation from the last valid point.
func (g *GeoDriftSignalGovernor) ResumeEvaluation(deviceID string, at int64) (SignalState, error) {
	return SignalState{}, errNotImplemented
}

// CountDrift returns how many drift points one device has accumulated.
func (g *GeoDriftSignalGovernor) CountDrift(deviceID string) int {
	return 0
}

// ListDriftWindows returns every drift window of one device in order.
func (g *GeoDriftSignalGovernor) ListDriftWindows(deviceID string) []DriftWindow {
	return nil
}

// ExplainDrift returns the recorded explanation of one drift point.
func (g *GeoDriftSignalGovernor) ExplainDrift(deviceID, pointID string) (DriftExplanation, error) {
	return DriftExplanation{}, errNotImplemented
}

// GetSignalState returns the current signal state of one device.
func (g *GeoDriftSignalGovernor) GetSignalState(deviceID string) (SignalState, error) {
	return SignalState{}, errNotImplemented
}

// FenceStateOf returns the current fence state of one device.
func (g *GeoDriftSignalGovernor) FenceStateOf(deviceID string) (string, error) {
	return "", errNotImplemented
}

// Events returns every fence event emitted for one device.
func (g *GeoDriftSignalGovernor) Events(deviceID string) []FenceEvent {
	return nil
}

// LastValidPoint returns the last point that advanced the device.
func (g *GeoDriftSignalGovernor) LastValidPoint(deviceID string) (GeoPoint, bool) {
	return GeoPoint{}, false
}

// DistanceMeters returns the flat distance between two points in meters.
func DistanceMeters(a, b GeoPoint) float64 {
	return 0
}
