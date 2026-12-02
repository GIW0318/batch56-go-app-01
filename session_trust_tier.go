package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrDeviceExists         = errors.New("device already registered")
	ErrDeviceNotFound       = errors.New("device not found")
	ErrInvalidDevice        = errors.New("invalid device registration")
	ErrUserMismatch         = errors.New("device belongs to another user")
	ErrSecondFactorRequired = errors.New("second factor is required")
	ErrSessionNotFound      = errors.New("session not found")
	ErrSessionExists        = errors.New("session already issued")
	ErrInvalidSession       = errors.New("invalid session request")
)

// Trust tiers.
const (
	TierUntrusted  = 0
	TierRestricted = 1
	TierTrusted    = 2
	TierExpired    = 3
	MaxTrustTier   = 2
)

// Capability names.
const (
	CapReadSelf = "read_self"
	CapListOwn  = "list_own"
	CapWrite    = "write"
	CapShare    = "share"
	CapExport   = "export"
)

// DeviceTrust is the current trust of one device for one user.
type DeviceTrust struct {
	DeviceID     string
	UserID       string
	Tier         int
	TrustedUntil int64
	Verified     bool
	FactorMethod string
}

// Session is one issued session whose capabilities follow its device trust.
type Session struct {
	SessionID    string
	DeviceID     string
	UserID       string
	Token        string
	Tier         int
	Capabilities []string
	CreatedAt    int64
}

// SecondFactorRecord is the latest second-factor result of one device.
type SecondFactorRecord struct {
	DeviceID string
	UserID   string
	Method   string
	Strong   bool
	At       int64
}

// TrustTierGate maps device trust tiers to session capabilities.
type TrustTierGate struct {
}

// NewTrustTierGate builds an empty trust gate.
func NewTrustTierGate() *TrustTierGate {
	return &TrustTierGate{}
}

// RegisterDevice registers one new device as untrusted.
func (g *TrustTierGate) RegisterDevice(deviceID, userID string) (DeviceTrust, error) {
	return DeviceTrust{}, errNotImplemented
}

// IssueRestrictedSession issues one session with the restricted capability set.
func (g *TrustTierGate) IssueRestrictedSession(sessionID, deviceID, userID, token string, now int64) (Session, error) {
	return Session{}, errNotImplemented
}

// CompleteSecondFactor records one second-factor result without changing trust.
func (g *TrustTierGate) CompleteSecondFactor(deviceID, userID, method string, strong bool) (SecondFactorRecord, error) {
	return SecondFactorRecord{}, errNotImplemented
}

// ElevateTrust raises the device to the trusted tier for one validity period.
func (g *TrustTierGate) ElevateTrust(deviceID, userID string, now, ttl int64) (DeviceTrust, error) {
	return DeviceTrust{}, errNotImplemented
}

// ExpireTrust downgrades an expired device and its sessions.
func (g *TrustTierGate) ExpireTrust(deviceID string, now int64) (DeviceTrust, error) {
	return DeviceTrust{}, errNotImplemented
}

// DowngradeSession takes the high capabilities back from one session.
func (g *TrustTierGate) DowngradeSession(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// ListCapabilities returns the sorted capability set of one session.
func (g *TrustTierGate) ListCapabilities(sessionID string) []string {
	return nil
}

// RevokeTrust removes all trust from one device and its sessions.
func (g *TrustTierGate) RevokeTrust(deviceID string) (DeviceTrust, error) {
	return DeviceTrust{}, errNotImplemented
}

// GetTrust returns the current trust of one device.
func (g *TrustTierGate) GetTrust(deviceID string) (DeviceTrust, error) {
	return DeviceTrust{}, errNotImplemented
}

// SessionOf returns one issued session.
func (g *TrustTierGate) SessionOf(sessionID string) (Session, bool) {
	return Session{}, false
}

// CheckCapability reports whether one session currently holds a capability.
func (g *TrustTierGate) CheckCapability(sessionID, capability string) (bool, error) {
	return false, errNotImplemented
}
