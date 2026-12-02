package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidAccount      = errors.New("invalid account id")
	ErrInvalidDevice       = errors.New("invalid device id")
	ErrInvalidLimit        = errors.New("slot limit must be positive")
	ErrDeviceConflict      = errors.New("device identity conflicts with a registered fingerprint")
	ErrDeviceNotFound      = errors.New("device not registered")
	ErrSessionNotFound     = errors.New("session not found")
	ErrSessionNotActive    = errors.New("session is not active")
	ErrNoActiveSession     = errors.New("device has no active session")
	ErrNoEvictionCandidate = errors.New("no session can be evicted")
)

// Session states.
const (
	SessionActive   = "active"
	SessionReserved = "reserved"
	SessionReleased = "released"
	SessionRevoked  = "revoked"
)

// Eviction reasons.
const (
	ReasonUntrusted   = "untrusted"
	ReasonLeastActive = "least_active"
)

// DefaultSlotLimit is the number of normal slots of an account that never
// configured its own limit.
const DefaultSlotLimit = 3

// Device is one registered device of an account.
type Device struct {
	AccountID   string
	DeviceID    string
	Fingerprint string
	Trusted     bool
	FirstSeenAt int64
	LastLoginAt int64
}

// Session is one device session occupying a slot.
type Session struct {
	SessionID     string
	AccountID     string
	DeviceID      string
	State         string
	CreatedAt     int64
	LastActiveAt  int64
	RevocationGen int
}

// Eviction records one evicted session and the reason it was chosen.
type Eviction struct {
	AccountID     string
	SessionID     string
	DeviceID      string
	Reason        string
	At            int64
	RevocationGen int
}

// SlotView is the slot accounting of one account.
type SlotView struct {
	AccountID string
	Limit     int
	Occupied  int
	Reserved  int
	Sessions  []Session
}

// DeviceSlotEvictor keeps account devices, sessions and their slot limits.
type DeviceSlotEvictor struct {
}

// NewDeviceSlotEvictor creates an evictor with the default slot limit.
func NewDeviceSlotEvictor() *DeviceSlotEvictor {
	return &DeviceSlotEvictor{}
}

// SetSlotLimit sets the normal slot limit of one account.
func (d *DeviceSlotEvictor) SetSlotLimit(accountID string, limit int) error {
	return errNotImplemented
}

// RegisterDevice registers a device under an account and keeps its first seen
// time stable.
func (d *DeviceSlotEvictor) RegisterDevice(accountID, deviceID, fingerprint string, trusted bool, at int64) (Device, error) {
	return Device{}, errNotImplemented
}

// SetTrusted changes the trust flag of a registered device.
func (d *DeviceSlotEvictor) SetTrusted(accountID, deviceID string, trusted bool) error {
	return errNotImplemented
}

// OccupySlot creates a session for a new login, evicting one session when the
// account is at its limit.
func (d *DeviceSlotEvictor) OccupySlot(accountID, deviceID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// ReuseSlot refreshes the existing session of a device without taking another
// slot.
func (d *DeviceSlotEvictor) ReuseSlot(accountID, deviceID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// EvictByPolicy picks and revokes one session by the fixed eviction order.
func (d *DeviceSlotEvictor) EvictByPolicy(accountID string, at int64) (Eviction, error) {
	return Eviction{}, errNotImplemented
}

// RenewSession refreshes the last active time of an active session.
func (d *DeviceSlotEvictor) RenewSession(sessionID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// ReleaseSlot releases an active or reserved session.
func (d *DeviceSlotEvictor) ReleaseSlot(sessionID string, at int64) error {
	return errNotImplemented
}

// ReserveSlot creates an administrator reserved slot that does not count
// against the normal limit.
func (d *DeviceSlotEvictor) ReserveSlot(accountID, deviceID string, at int64) (Session, error) {
	return Session{}, errNotImplemented
}

// ExplainEviction returns the last eviction of an account.
func (d *DeviceSlotEvictor) ExplainEviction(accountID string) (Eviction, bool) {
	return Eviction{}, false
}

// ListActive lists the sessions that still hold a slot, in creation order.
func (d *DeviceSlotEvictor) ListActive(accountID string) []Session {
	return nil
}

// SlotState returns the slot accounting of one account.
func (d *DeviceSlotEvictor) SlotState(accountID string) (SlotView, error) {
	return SlotView{}, errNotImplemented
}

// Snapshot serializes devices, sessions, limits and eviction history.
func (d *DeviceSlotEvictor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads devices, sessions, limits and eviction history.
func (d *DeviceSlotEvictor) Restore(data []byte) error {
	return errNotImplemented
}
