package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidDevice   = errors.New("invalid device")
	ErrDeviceExists    = errors.New("device already registered")
	ErrDeviceNotFound  = errors.New("device not found")
	ErrInvalidSession  = errors.New("invalid session")
	ErrSessionExists   = errors.New("session already registered on the device")
	ErrInvalidEvent    = errors.New("invalid logout event")
	ErrEventExists     = errors.New("logout event already exists with different content")
	ErrEventNotFound   = errors.New("logout event not found")
	ErrEventSealed     = errors.New("logout event is sealed")
	ErrInvalidScope    = errors.New("invalid revocation scope")
	ErrUnknownTarget   = errors.New("unknown revocation target")
	ErrInvalidEpoch    = errors.New("invalid revocation epoch")
	ErrEpochRegression = errors.New("revocation epoch cannot move backwards")
	ErrScopeNarrowing  = errors.New("scope would drop already revoked sessions")
)

// Revocation scope values.
const (
	ScopeSession = "session"
	ScopeDevice  = "device"
	ScopeAccount = "account"
)

// LogoutEvent is one broadcast logout carrying a resolved revocation set.
type LogoutEvent struct {
	EventID   string
	AccountID string
	Scope     string
	Target    string
	Sessions  []string
	Epoch     int64
	Seq       int64
	Sealed    bool
}

// RevocationSet is the set carried by one logout event.
type RevocationSet struct {
	EventID   string
	AccountID string
	Sessions  []string
	Epoch     int64
}

// DeviceState is one device view of its revocation set and epoch watermark.
type DeviceState struct {
	DeviceID  string
	AccountID string
	Revoked   []string
	Watermark int64
	Cleanups  int
}

type deviceRecord struct {
	deviceID      string
	accountID     string
	sessions      map[string]int64
	revoked       map[string]bool
	appliedEvents map[string]bool
	watermark     int64
	cleanups      int
}

// LogoutRevocationSets merges logout broadcasts into per-device revocation sets.
type LogoutRevocationSets struct {
	mu        sync.RWMutex
	devices   map[string]*deviceRecord
	deviceIDs []string
	events    map[string]*LogoutEvent
	eventIDs  []string
	eventSeq  int64
}

// NewLogoutRevocationSets builds an empty fanout registry.
func NewLogoutRevocationSets() *LogoutRevocationSets {
	return &LogoutRevocationSets{
		devices: make(map[string]*deviceRecord),
		events:  make(map[string]*LogoutEvent),
	}
}

// RegisterDevice registers one device under an account.
func (r *LogoutRevocationSets) RegisterDevice(deviceID, accountID string) error {
	if blank(deviceID) || blank(accountID) {
		return ErrInvalidDevice
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	if _, exists := r.devices[deviceID]; exists {
		return ErrDeviceExists
	}
	r.devices[deviceID] = &deviceRecord{
		deviceID:      deviceID,
		accountID:     accountID,
		sessions:      make(map[string]int64),
		revoked:       make(map[string]bool),
		appliedEvents: make(map[string]bool),
	}
	r.deviceIDs = append(r.deviceIDs, deviceID)
	return nil
}

// RegisterSession registers one session created at an epoch on a device.
func (r *LogoutRevocationSets) RegisterSession(deviceID, sessionID string, createdEpoch int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	device := r.devices[deviceID]
	if device == nil {
		return ErrDeviceNotFound
	}
	if blank(sessionID) || createdEpoch < 0 {
		return ErrInvalidSession
	}
	if _, exists := device.sessions[sessionID]; exists {
		return ErrSessionExists
	}
	device.sessions[sessionID] = createdEpoch
	return nil
}

// AppendLogout records one logout event and resolves its revocation set.
func (r *LogoutRevocationSets) AppendLogout(eventID, accountID, scope, target string, epoch int64) (LogoutEvent, error) {
	if blank(eventID) || blank(accountID) {
		return LogoutEvent{}, ErrInvalidEvent
	}
	if !validScope(scope) {
		return LogoutEvent{}, ErrInvalidScope
	}
	if epoch < 0 {
		return LogoutEvent{}, ErrInvalidEpoch
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	if existing := r.events[eventID]; existing != nil {
		if sameEvent(existing, accountID, scope, target, epoch) {
			return copyEvent(existing), nil
		}
		if existing.Sealed {
			return LogoutEvent{}, ErrEventSealed
		}
		return LogoutEvent{}, ErrEventExists
	}

	sessions, err := r.resolveTargetLocked(accountID, scope, target)
	if err != nil {
		return LogoutEvent{}, err
	}

	r.eventSeq++
	event := &LogoutEvent{
		EventID:   eventID,
		AccountID: accountID,
		Scope:     scope,
		Target:    target,
		Sessions:  sessions,
		Epoch:     epoch,
		Seq:       r.eventSeq,
	}
	r.events[eventID] = event
	r.eventIDs = append(r.eventIDs, eventID)
	return copyEvent(event), nil
}

// BuildRevocationSet returns the set carried by one logout event.
func (r *LogoutRevocationSets) BuildRevocationSet(eventID string) (RevocationSet, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	event := r.events[eventID]
	if event == nil {
		return RevocationSet{}, ErrEventNotFound
	}
	return RevocationSet{
		EventID:   event.EventID,
		AccountID: event.AccountID,
		Sessions:  copyStrings(event.Sessions),
		Epoch:     event.Epoch,
	}, nil
}

// MergeIntoDevice unions one event's set into the device revocation set.
func (r *LogoutRevocationSets) MergeIntoDevice(deviceID, eventID string) (DeviceState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	device := r.devices[deviceID]
	if device == nil {
		return DeviceState{}, ErrDeviceNotFound
	}
	event := r.events[eventID]
	if event == nil {
		return DeviceState{}, ErrEventNotFound
	}

	if device.appliedEvents[eventID] {
		return deviceState(device), nil
	}
	device.appliedEvents[eventID] = true

	added := false
	for _, sessionID := range event.Sessions {
		if !device.revoked[sessionID] {
			device.revoked[sessionID] = true
			added = true
		}
	}
	if event.Epoch > device.watermark {
		device.watermark = event.Epoch
	}
	if added {
		device.cleanups++
	}
	return deviceState(device), nil
}

// ApplyScope checks that a proposed scope only widens the revocation set.
func (r *LogoutRevocationSets) ApplyScope(deviceID, scope string, sessions []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	device := r.devices[deviceID]
	if device == nil {
		return ErrDeviceNotFound
	}
	if !validScope(scope) {
		return ErrInvalidScope
	}
	if scope == ScopeSession && len(sessions) != 1 {
		return ErrInvalidScope
	}

	proposed := make(map[string]bool, len(sessions))
	for _, sessionID := range sessions {
		if blank(sessionID) {
			return ErrInvalidScope
		}
		proposed[sessionID] = true
	}
	for sessionID := range device.revoked {
		if !proposed[sessionID] {
			return ErrScopeNarrowing
		}
	}
	for sessionID := range proposed {
		device.revoked[sessionID] = true
	}
	return nil
}

// DetectMissing lists locally valid sessions below the watermark.
func (r *LogoutRevocationSets) DetectMissing(deviceID string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	device := r.devices[deviceID]
	if device == nil {
		return nil
	}
	missing := make([]string, 0)
	for sessionID, createdEpoch := range device.sessions {
		if createdEpoch < device.watermark && !device.revoked[sessionID] {
			missing = append(missing, sessionID)
		}
	}
	sort.Strings(missing)
	return missing
}

// QueryRevoked returns the sorted revocation set of one device.
func (r *LogoutRevocationSets) QueryRevoked(deviceID string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	device := r.devices[deviceID]
	if device == nil {
		return nil
	}
	return sortedSet(device.revoked)
}

// SealEvent freezes one event against further changes.
func (r *LogoutRevocationSets) SealEvent(eventID string) (LogoutEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	event := r.events[eventID]
	if event == nil {
		return LogoutEvent{}, ErrEventNotFound
	}
	if event.Sealed {
		return LogoutEvent{}, ErrEventSealed
	}
	event.Sealed = true
	return copyEvent(event), nil
}

// ReconcileWatermark advances the device watermark and fills missed sessions.
func (r *LogoutRevocationSets) ReconcileWatermark(deviceID string, epoch int64) (DeviceState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	device := r.devices[deviceID]
	if device == nil {
		return DeviceState{}, ErrDeviceNotFound
	}
	if epoch < device.watermark {
		return DeviceState{}, ErrEpochRegression
	}

	device.watermark = epoch
	for sessionID, createdEpoch := range device.sessions {
		if createdEpoch < epoch {
			device.revoked[sessionID] = true
		}
	}
	return deviceState(device), nil
}

// GetDevice returns one device state copy.
func (r *LogoutRevocationSets) GetDevice(deviceID string) (DeviceState, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	device := r.devices[deviceID]
	if device == nil {
		return DeviceState{}, ErrDeviceNotFound
	}
	return deviceState(device), nil
}

func (r *LogoutRevocationSets) initLocked() {
	if r.devices == nil {
		r.devices = make(map[string]*deviceRecord)
	}
	if r.events == nil {
		r.events = make(map[string]*LogoutEvent)
	}
}

func (r *LogoutRevocationSets) resolveTargetLocked(accountID, scope, target string) ([]string, error) {
	switch scope {
	case ScopeSession:
		if blank(target) {
			return nil, ErrUnknownTarget
		}
		for _, device := range r.devices {
			if device.accountID != accountID {
				continue
			}
			if _, exists := device.sessions[target]; exists {
				return []string{target}, nil
			}
		}
		return nil, ErrUnknownTarget

	case ScopeDevice:
		device := r.devices[target]
		if device == nil || device.accountID != accountID {
			return nil, ErrUnknownTarget
		}
		return sortedSessions(device.sessions), nil

	case ScopeAccount:
		if target != accountID || !r.accountExistsLocked(accountID) {
			return nil, ErrUnknownTarget
		}
		sessions := make(map[string]bool)
		for _, device := range r.devices {
			if device.accountID != accountID {
				continue
			}
			for sessionID := range device.sessions {
				sessions[sessionID] = true
			}
		}
		return sortedSet(sessions), nil

	default:
		return nil, ErrInvalidScope
	}
}

func (r *LogoutRevocationSets) accountExistsLocked(accountID string) bool {
	for _, device := range r.devices {
		if device.accountID == accountID {
			return true
		}
	}
	return false
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func validScope(scope string) bool {
	switch scope {
	case ScopeSession, ScopeDevice, ScopeAccount:
		return true
	default:
		return false
	}
}

func sameEvent(event *LogoutEvent, accountID, scope, target string, epoch int64) bool {
	return event.AccountID == accountID &&
		event.Scope == scope &&
		event.Target == target &&
		event.Epoch == epoch
}

func copyEvent(event *LogoutEvent) LogoutEvent {
	result := *event
	result.Sessions = copyStrings(event.Sessions)
	return result
}

func copyStrings(values []string) []string {
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func deviceState(device *deviceRecord) DeviceState {
	return DeviceState{
		DeviceID:  device.deviceID,
		AccountID: device.accountID,
		Revoked:   sortedSet(device.revoked),
		Watermark: device.watermark,
		Cleanups:  device.cleanups,
	}
}

func sortedSessions(sessions map[string]int64) []string {
	result := make([]string, 0, len(sessions))
	for sessionID := range sessions {
		result = append(result, sessionID)
	}
	sort.Strings(result)
	return result
}

func sortedSet(set map[string]bool) []string {
	result := make([]string, 0, len(set))
	for value, present := range set {
		if present {
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}
