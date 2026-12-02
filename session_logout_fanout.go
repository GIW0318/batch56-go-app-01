package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	deviceID  string
	accountID string
	sessions  map[string]int64
	revoked   map[string]bool
	watermark int64
	cleanups  int
}

// LogoutRevocationSets merges logout broadcasts into per-device revocation sets.
type LogoutRevocationSets struct {
	mu        sync.Mutex
	devices   map[string]*deviceRecord
	deviceIDs []string
	events    map[string]*LogoutEvent
	eventIDs  []string
	eventSeq  int64
}

// NewLogoutRevocationSets builds an empty fanout registry.
func NewLogoutRevocationSets() *LogoutRevocationSets {
	return nil
}

// RegisterDevice registers one device under an account.
func (r *LogoutRevocationSets) RegisterDevice(deviceID, accountID string) error {
	return errNotImplemented
}

// RegisterSession registers one session created at an epoch on a device.
func (r *LogoutRevocationSets) RegisterSession(deviceID, sessionID string, createdEpoch int64) error {
	return errNotImplemented
}

// AppendLogout records one logout event and resolves its revocation set.
func (r *LogoutRevocationSets) AppendLogout(eventID, accountID, scope, target string, epoch int64) (LogoutEvent, error) {
	return LogoutEvent{}, errNotImplemented
}

// BuildRevocationSet returns the set carried by one logout event.
func (r *LogoutRevocationSets) BuildRevocationSet(eventID string) (RevocationSet, error) {
	return RevocationSet{}, errNotImplemented
}

// MergeIntoDevice unions one event's set into the device revocation set.
func (r *LogoutRevocationSets) MergeIntoDevice(deviceID, eventID string) (DeviceState, error) {
	return DeviceState{}, errNotImplemented
}

// ApplyScope checks that a proposed scope only widens the revocation set.
func (r *LogoutRevocationSets) ApplyScope(deviceID, scope string, sessions []string) error {
	return errNotImplemented
}

// DetectMissing lists locally valid sessions below the watermark.
func (r *LogoutRevocationSets) DetectMissing(deviceID string) []string {
	return nil
}

// QueryRevoked returns the sorted revocation set of one device.
func (r *LogoutRevocationSets) QueryRevoked(deviceID string) []string {
	return nil
}

// SealEvent freezes one event against further changes.
func (r *LogoutRevocationSets) SealEvent(eventID string) (LogoutEvent, error) {
	return LogoutEvent{}, errNotImplemented
}

// ReconcileWatermark advances the device watermark and fills missed sessions.
func (r *LogoutRevocationSets) ReconcileWatermark(deviceID string, epoch int64) (DeviceState, error) {
	return DeviceState{}, errNotImplemented
}

// GetDevice returns one device state copy.
func (r *LogoutRevocationSets) GetDevice(deviceID string) (DeviceState, error) {
	return DeviceState{}, errNotImplemented
}
