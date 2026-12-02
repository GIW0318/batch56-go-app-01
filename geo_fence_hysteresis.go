package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrFenceExists       = errors.New("fence already registered")
	ErrFenceNotFound     = errors.New("fence not found")
	ErrInvalidHysteresis = errors.New("invalid hysteresis parameters")
	ErrInvalidPoint      = errors.New("invalid point")
	ErrPointOutOfOrder   = errors.New("point is older than the last accepted point")
	ErrPointConflict     = errors.New("point repeats an accepted timestamp with another margin")
)

// Presence states of one device inside one fence.
const (
	PresenceUnknown = "unknown"
	PresenceOutside = "outside"
	PresenceInside  = "inside"
)

// Fence is one registered fence with its hysteresis parameters.
type Fence struct {
	FenceID     string
	EnterMargin float64
	LeaveMargin float64
	MinPoints   int
}

// Presence is the current state of one device inside one fence.
type Presence struct {
	DeviceID         string
	FenceID          string
	State            string
	Since            int64
	InsideCandidate  int
	OutsideCandidate int
	LastMargin       float64
	EvidencePoints   int
	Transitions      int
}

// Point is one location sample expressed by its margin to the fence border.
// A positive margin means the device is inside the fence.
type Point struct {
	DeviceID string
	FenceID  string
	At       int64
	Margin   float64
}

// EvidenceWindow summarizes the points accumulated since the last transition.
type EvidenceWindow struct {
	DeviceID      string
	FenceID       string
	Points        int
	InsidePoints  int
	OutsidePoints int
	NeutralPoints int
	FirstAt       int64
	LastAt        int64
	Margins       []float64
}

// Transition is one emitted fence state change.
type Transition struct {
	Seq      int64
	DeviceID string
	FenceID  string
	From     string
	To       string
	At       int64
	Evidence EvidenceWindow
}

// GeoFenceHysteresisMachine keeps fence definitions and per device, per fence
// presence state with double threshold hysteresis.
type GeoFenceHysteresisMachine struct {
}

// NewGeoFenceHysteresisMachine creates an empty machine.
func NewGeoFenceHysteresisMachine() *GeoFenceHysteresisMachine {
	return &GeoFenceHysteresisMachine{}
}

// RegisterFence registers one fence with its enter margin, leave margin and
// the number of consecutive points required to flip.
func (m *GeoFenceHysteresisMachine) RegisterFence(fenceID string, enterMargin, leaveMargin float64, minPoints int) (Fence, error) {
	return Fence{}, errNotImplemented
}

// SetHysteresis replaces the hysteresis parameters of a registered fence.
func (m *GeoFenceHysteresisMachine) SetHysteresis(fenceID string, enterMargin, leaveMargin float64, minPoints int) error {
	return errNotImplemented
}

// IngestPoint accepts one sample and flips the presence when both the point
// count and the margin condition are met.
func (m *GeoFenceHysteresisMachine) IngestPoint(deviceID, fenceID string, margin float64, at int64) (Presence, error) {
	return Presence{}, errNotImplemented
}

// EvaluateFence re-runs the decision on the accumulated window without a new
// point.
func (m *GeoFenceHysteresisMachine) EvaluateFence(deviceID, fenceID string) (Presence, error) {
	return Presence{}, errNotImplemented
}

// GetPresence returns the current presence of one device inside one fence.
func (m *GeoFenceHysteresisMachine) GetPresence(deviceID, fenceID string) (Presence, error) {
	return Presence{}, errNotImplemented
}

// ExplainWindow returns the accumulated evidence window of one presence.
func (m *GeoFenceHysteresisMachine) ExplainWindow(deviceID, fenceID string) (EvidenceWindow, error) {
	return EvidenceWindow{}, errNotImplemented
}

// GetEvidence returns the raw points of the current window in arrival order.
func (m *GeoFenceHysteresisMachine) GetEvidence(deviceID, fenceID string) []Point {
	return nil
}

// ListTransitions lists the emitted transitions of one device in sequence
// order.
func (m *GeoFenceHysteresisMachine) ListTransitions(deviceID string) []Transition {
	return nil
}

// ListPresences lists the current presences of one device.
func (m *GeoFenceHysteresisMachine) ListPresences(deviceID string) []Presence {
	return nil
}

// ResetPresence clears the state and the window of one presence while keeping
// the transition history.
func (m *GeoFenceHysteresisMachine) ResetPresence(deviceID, fenceID string) error {
	return errNotImplemented
}

// Snapshot serializes fences, presences, windows and transitions.
func (m *GeoFenceHysteresisMachine) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads fences, presences, windows and transitions from a snapshot.
func (m *GeoFenceHysteresisMachine) Restore(data []byte) error {
	return errNotImplemented
}
