package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
)

var (
	ErrFenceExists       = errors.New("fence already registered")
	ErrFenceNotFound     = errors.New("fence not found")
	ErrInvalidHysteresis = errors.New("invalid hysteresis parameters")
	ErrInvalidPoint      = errors.New("invalid point")
	ErrPointOutOfOrder   = errors.New("point is older than the last accepted point")
	ErrPointConflict     = errors.New("point repeats an accepted timestamp with another margin")

	errInvalidSnapshot = errors.New("invalid snapshot")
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

type presenceState struct {
	State            string  `json:"state"`
	Since            int64   `json:"since"`
	LastAt           int64   `json:"last_at"`
	LastMargin       float64 `json:"last_margin"`
	InsideCandidate  int     `json:"inside_candidate"`
	OutsideCandidate int     `json:"outside_candidate"`
	TransitionCount  int     `json:"transition_count"`
	Window           []Point `json:"window"`
}

type snapshotDocument struct {
	Version     int                                  `json:"version"`
	NextSeq     int64                                `json:"next_seq"`
	Fences      map[string]Fence                     `json:"fences"`
	Presences   map[string]map[string]*presenceState `json:"presences"`
	Transitions []Transition                         `json:"transitions"`
}

// GeoFenceHysteresisMachine keeps fence definitions and per device, per fence
// presence state with double threshold hysteresis.
type GeoFenceHysteresisMachine struct {
	mu sync.RWMutex

	fences      map[string]Fence
	presences   map[string]map[string]*presenceState
	transitions []Transition
	nextSeq     int64
}

// NewGeoFenceHysteresisMachine creates an empty machine.
func NewGeoFenceHysteresisMachine() *GeoFenceHysteresisMachine {
	return &GeoFenceHysteresisMachine{
		fences:    make(map[string]Fence),
		presences: make(map[string]map[string]*presenceState),
		nextSeq:   1,
	}
}

// RegisterFence registers one fence with its enter margin, leave margin and
// the number of consecutive points required to flip.
func (m *GeoFenceHysteresisMachine) RegisterFence(fenceID string, enterMargin, leaveMargin float64, minPoints int) (Fence, error) {
	if fenceID == "" || !validHysteresisParameters(enterMargin, leaveMargin, minPoints) {
		return Fence{}, ErrInvalidHysteresis
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initializeLocked()

	if _, exists := m.fences[fenceID]; exists {
		return Fence{}, ErrFenceExists
	}

	fence := Fence{
		FenceID:     fenceID,
		EnterMargin: enterMargin,
		LeaveMargin: leaveMargin,
		MinPoints:   minPoints,
	}
	m.fences[fenceID] = fence
	return fence, nil
}

// SetHysteresis replaces the hysteresis parameters of a registered fence.
func (m *GeoFenceHysteresisMachine) SetHysteresis(fenceID string, enterMargin, leaveMargin float64, minPoints int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initializeLocked()

	fence, exists := m.fences[fenceID]
	if !exists {
		return ErrFenceNotFound
	}
	if !validHysteresisParameters(enterMargin, leaveMargin, minPoints) {
		return ErrInvalidHysteresis
	}

	fence.EnterMargin = enterMargin
	fence.LeaveMargin = leaveMargin
	fence.MinPoints = minPoints
	m.fences[fenceID] = fence

	for _, byFence := range m.presences {
		if state, ok := byFence[fenceID]; ok {
			rebuildCandidates(state, fence)
		}
	}
	return nil
}

// IngestPoint accepts one sample and flips the presence when both the point
// count and the margin condition are met.
func (m *GeoFenceHysteresisMachine) IngestPoint(deviceID, fenceID string, margin float64, at int64) (Presence, error) {
	if err := validatePoint(deviceID, margin, at); err != nil {
		return Presence{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initializeLocked()

	fence, exists := m.fences[fenceID]
	if !exists {
		return Presence{}, ErrFenceNotFound
	}

	state := m.presenceLocked(deviceID, fenceID)
	if state != nil && state.LastAt > 0 {
		switch {
		case at < state.LastAt:
			return m.presenceViewLocked(deviceID, fenceID, state), ErrPointOutOfOrder
		case at == state.LastAt:
			if margin == state.LastMargin {
				return m.presenceViewLocked(deviceID, fenceID, state), nil
			}
			return m.presenceViewLocked(deviceID, fenceID, state), ErrPointConflict
		}
	}

	if state == nil {
		state = &presenceState{State: PresenceUnknown}
		if m.presences[deviceID] == nil {
			m.presences[deviceID] = make(map[string]*presenceState)
		}
		m.presences[deviceID][fenceID] = state
	}

	state.Window = append(state.Window, Point{
		DeviceID: deviceID,
		FenceID:  fenceID,
		At:       at,
		Margin:   margin,
	})
	state.LastAt = at
	state.LastMargin = margin
	updateCandidates(state, fence, margin)

	if state.State == PresenceUnknown {
		state.State = PresenceOutside
		state.Since = at
	}

	m.evaluateLocked(deviceID, fenceID, state, fence)
	return m.presenceViewLocked(deviceID, fenceID, state), nil
}

// EvaluateFence re-runs the decision on the accumulated window without a new
// point.
func (m *GeoFenceHysteresisMachine) EvaluateFence(deviceID, fenceID string) (Presence, error) {
	if deviceID == "" {
		return Presence{}, ErrInvalidPoint
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initializeLocked()

	fence, exists := m.fences[fenceID]
	if !exists {
		return Presence{}, ErrFenceNotFound
	}

	state := m.presenceLocked(deviceID, fenceID)
	if state == nil {
		return unknownPresence(deviceID, fenceID), nil
	}

	rebuildCandidates(state, fence)
	m.evaluateLocked(deviceID, fenceID, state, fence)
	return m.presenceViewLocked(deviceID, fenceID, state), nil
}

// GetPresence returns the current presence of one device inside one fence.
func (m *GeoFenceHysteresisMachine) GetPresence(deviceID, fenceID string) (Presence, error) {
	if deviceID == "" {
		return Presence{}, ErrInvalidPoint
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if _, exists := m.fences[fenceID]; !exists {
		return Presence{}, ErrFenceNotFound
	}
	return m.presenceViewLocked(deviceID, fenceID, m.presenceLocked(deviceID, fenceID)), nil
}

// ExplainWindow returns the accumulated evidence window of one presence.
func (m *GeoFenceHysteresisMachine) ExplainWindow(deviceID, fenceID string) (EvidenceWindow, error) {
	if deviceID == "" {
		return EvidenceWindow{}, ErrInvalidPoint
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	fence, exists := m.fences[fenceID]
	if !exists {
		return EvidenceWindow{}, ErrFenceNotFound
	}

	state := m.presenceLocked(deviceID, fenceID)
	if state == nil {
		return EvidenceWindow{DeviceID: deviceID, FenceID: fenceID}, nil
	}
	return summarizeWindow(deviceID, fenceID, state.Window, fence), nil
}

// GetEvidence returns the raw points of the current window in arrival order.
func (m *GeoFenceHysteresisMachine) GetEvidence(deviceID, fenceID string) []Point {
	if deviceID == "" {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	state := m.presenceLocked(deviceID, fenceID)
	if state == nil {
		return []Point{}
	}
	return clonePoints(state.Window)
}

// ListTransitions lists the emitted transitions of one device in sequence
// order.
func (m *GeoFenceHysteresisMachine) ListTransitions(deviceID string) []Transition {
	if deviceID == "" {
		return []Transition{}
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]Transition, 0)
	for _, event := range m.transitions {
		if event.DeviceID != deviceID {
			continue
		}
		copied := event
		copied.Evidence.Margins = append([]float64(nil), event.Evidence.Margins...)
		result = append(result, copied)
	}
	return result
}

// ListPresences lists the current presences of one device.
func (m *GeoFenceHysteresisMachine) ListPresences(deviceID string) []Presence {
	if deviceID == "" {
		return []Presence{}
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	byFence := m.presences[deviceID]
	if len(byFence) == 0 {
		return []Presence{}
	}

	fenceIDs := make([]string, 0, len(byFence))
	for fenceID := range byFence {
		fenceIDs = append(fenceIDs, fenceID)
	}
	sort.Strings(fenceIDs)

	result := make([]Presence, 0, len(fenceIDs))
	for _, fenceID := range fenceIDs {
		result = append(result, m.presenceViewLocked(deviceID, fenceID, byFence[fenceID]))
	}
	return result
}

// ResetPresence clears the state and the window of one presence while keeping
// the transition history.
func (m *GeoFenceHysteresisMachine) ResetPresence(deviceID, fenceID string) error {
	if deviceID == "" {
		return ErrInvalidPoint
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initializeLocked()

	if _, exists := m.fences[fenceID]; !exists {
		return ErrFenceNotFound
	}

	state := m.presenceLocked(deviceID, fenceID)
	if state == nil {
		state = &presenceState{State: PresenceUnknown}
		if m.presences[deviceID] == nil {
			m.presences[deviceID] = make(map[string]*presenceState)
		}
		m.presences[deviceID][fenceID] = state
	}

	state.State = PresenceUnknown
	state.Since = 0
	state.LastAt = 0
	state.LastMargin = 0
	state.InsideCandidate = 0
	state.OutsideCandidate = 0
	state.Window = nil
	return nil
}

// Snapshot serializes fences, presences, windows and transitions.
func (m *GeoFenceHysteresisMachine) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	document := snapshotDocument{
		Version:     1,
		NextSeq:     m.nextSeq,
		Fences:      m.fences,
		Presences:   m.presences,
		Transitions: m.transitions,
	}
	return json.Marshal(document)
}

// Restore loads fences, presences, windows and transitions from a snapshot.
func (m *GeoFenceHysteresisMachine) Restore(data []byte) error {
	var document snapshotDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("%w: %v", errInvalidSnapshot, err)
	}
	if document.Version != 1 {
		return fmt.Errorf("%w: unsupported version %d", errInvalidSnapshot, document.Version)
	}

	if document.Fences == nil {
		document.Fences = make(map[string]Fence)
	}
	for fenceID, fence := range document.Fences {
		if fenceID == "" || !validHysteresisParameters(fence.EnterMargin, fence.LeaveMargin, fence.MinPoints) {
			return ErrInvalidHysteresis
		}
		fence.FenceID = fenceID
		document.Fences[fenceID] = fence
	}

	maxSequence := int64(0)
	for _, event := range document.Transitions {
		if event.Seq <= 0 {
			return fmt.Errorf("%w: non-positive transition sequence", errInvalidSnapshot)
		}
		if event.DeviceID == "" {
			return fmt.Errorf("%w: blank transition device", errInvalidSnapshot)
		}
		if _, exists := document.Fences[event.FenceID]; !exists {
			return ErrFenceNotFound
		}
		if !validPresenceState(event.From) || event.From == PresenceUnknown ||
			!validPresenceState(event.To) || event.To == PresenceUnknown || event.From == event.To {
			return fmt.Errorf("%w: invalid transition states", errInvalidSnapshot)
		}
		if event.At <= 0 {
			return fmt.Errorf("%w: invalid transition time", errInvalidSnapshot)
		}
		if event.Seq > maxSequence {
			maxSequence = event.Seq
		}
	}

	for deviceID, byFence := range document.Presences {
		if deviceID == "" || byFence == nil {
			return fmt.Errorf("%w: invalid presence map", errInvalidSnapshot)
		}
		for fenceID, state := range byFence {
			if fenceID == "" || state == nil {
				return fmt.Errorf("%w: invalid presence record", errInvalidSnapshot)
			}
			if _, exists := document.Fences[fenceID]; !exists {
				return ErrFenceNotFound
			}
			if !validPresenceState(state.State) || state.InsideCandidate < 0 || state.OutsideCandidate < 0 || state.TransitionCount < 0 {
				return fmt.Errorf("%w: invalid presence counters", errInvalidSnapshot)
			}
			if state.LastAt < 0 {
				return fmt.Errorf("%w: invalid last accepted time", errInvalidSnapshot)
			}
			for _, point := range state.Window {
				if point.DeviceID != deviceID || point.FenceID != fenceID || point.At <= 0 {
					return fmt.Errorf("%w: invalid window point", errInvalidSnapshot)
				}
				if math.IsNaN(point.Margin) || math.IsInf(point.Margin, 0) {
					return fmt.Errorf("%w: invalid window margin", errInvalidSnapshot)
				}
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.fences = document.Fences
	m.presences = document.Presences
	m.transitions = document.Transitions
	sort.SliceStable(m.transitions, func(i, j int) bool {
		return m.transitions[i].Seq < m.transitions[j].Seq
	})

	m.nextSeq = document.NextSeq
	if m.nextSeq <= maxSequence {
		m.nextSeq = maxSequence + 1
	}
	if m.nextSeq < 1 {
		m.nextSeq = 1
	}
	return nil
}

func (m *GeoFenceHysteresisMachine) initializeLocked() {
	if m.fences == nil {
		m.fences = make(map[string]Fence)
	}
	if m.presences == nil {
		m.presences = make(map[string]map[string]*presenceState)
	}
	if m.nextSeq <= 0 {
		m.nextSeq = 1
	}
}

func (m *GeoFenceHysteresisMachine) presenceLocked(deviceID, fenceID string) *presenceState {
	byFence := m.presences[deviceID]
	if byFence == nil {
		return nil
	}
	return byFence[fenceID]
}

func (m *GeoFenceHysteresisMachine) evaluateLocked(deviceID, fenceID string, state *presenceState, fence Fence) {
	var target string
	switch state.State {
	case PresenceOutside:
		if state.InsideCandidate < fence.MinPoints {
			return
		}
		target = PresenceInside
	case PresenceInside:
		if state.OutsideCandidate < fence.MinPoints {
			return
		}
		target = PresenceOutside
	default:
		return
	}

	from := state.State
	evidence := summarizeWindow(deviceID, fenceID, state.Window, fence)
	event := Transition{
		Seq:      m.nextSeq,
		DeviceID: deviceID,
		FenceID:  fenceID,
		From:     from,
		To:       target,
		At:       state.LastAt,
		Evidence: evidence,
	}
	m.nextSeq++
	m.transitions = append(m.transitions, event)

	state.State = target
	state.Since = state.LastAt
	state.TransitionCount++
	state.InsideCandidate = 0
	state.OutsideCandidate = 0
	state.Window = nil
}

func (m *GeoFenceHysteresisMachine) presenceViewLocked(deviceID, fenceID string, state *presenceState) Presence {
	if state == nil {
		return unknownPresence(deviceID, fenceID)
	}
	return Presence{
		DeviceID:         deviceID,
		FenceID:          fenceID,
		State:            state.State,
		Since:            state.Since,
		InsideCandidate:  state.InsideCandidate,
		OutsideCandidate: state.OutsideCandidate,
		LastMargin:       state.LastMargin,
		EvidencePoints:   len(state.Window),
		Transitions:      state.TransitionCount,
	}
}

func unknownPresence(deviceID, fenceID string) Presence {
	return Presence{
		DeviceID: deviceID,
		FenceID:  fenceID,
		State:    PresenceUnknown,
	}
}

func updateCandidates(state *presenceState, fence Fence, margin float64) {
	if margin >= fence.EnterMargin {
		state.InsideCandidate++
	} else {
		state.InsideCandidate = 0
	}

	if margin <= -fence.LeaveMargin {
		state.OutsideCandidate++
	} else {
		state.OutsideCandidate = 0
	}
}

func rebuildCandidates(state *presenceState, fence Fence) {
	state.InsideCandidate = 0
	state.OutsideCandidate = 0
	for _, point := range state.Window {
		updateCandidates(state, fence, point.Margin)
	}
}

func summarizeWindow(deviceID, fenceID string, points []Point, fence Fence) EvidenceWindow {
	window := EvidenceWindow{
		DeviceID: deviceID,
		FenceID:  fenceID,
		Points:   len(points),
	}
	if len(points) == 0 {
		return window
	}

	window.FirstAt = points[0].At
	window.LastAt = points[len(points)-1].At
	window.Margins = make([]float64, len(points))

	for index, point := range points {
		window.Margins[index] = point.Margin
		switch {
		case point.Margin >= fence.EnterMargin:
			window.InsidePoints++
		case point.Margin <= -fence.LeaveMargin:
			window.OutsidePoints++
		default:
			window.NeutralPoints++
		}
	}
	return window
}

func clonePoints(points []Point) []Point {
	if len(points) == 0 {
		return []Point{}
	}
	result := make([]Point, len(points))
	copy(result, points)
	return result
}

func validHysteresisParameters(enterMargin, leaveMargin float64, minPoints int) bool {
	return finitePositive(enterMargin) && finitePositive(leaveMargin) && minPoints >= 1
}

func finitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func validPresenceState(state string) bool {
	switch state {
	case PresenceUnknown, PresenceOutside, PresenceInside:
		return true
	default:
		return false
	}
}

func validatePoint(deviceID string, margin float64, at int64) error {
	if deviceID == "" {
		return ErrInvalidPoint
	}
	if at <= 0 {
		return ErrInvalidPoint
	}
	if math.IsNaN(margin) || math.IsInf(margin, 0) {
		return ErrInvalidPoint
	}
	return nil
}
