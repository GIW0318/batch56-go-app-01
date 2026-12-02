package task

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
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

// restrictedCapabilities is the fixed set granted to new and downgraded sessions.
var restrictedCapabilities = []string{CapListOwn, CapReadSelf}

// trustedCapabilities is the fixed set granted while a device is trusted.
var trustedCapabilities = []string{CapExport, CapListOwn, CapReadSelf, CapShare, CapWrite}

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

// deviceEntry is the internal mutable record of one registered device.
type deviceEntry struct {
	trust        DeviceTrust
	factor       SecondFactorRecord
	hasFactor    bool
	registeredAt int64
}

// sessionEntry is the internal mutable record of one issued session.
type sessionEntry struct {
	session Session
}

// TrustTierGate maps device trust tiers to session capabilities.
type TrustTierGate struct {
	mu       sync.RWMutex
	devices  map[string]*deviceEntry
	sessions map[string]*sessionEntry
}

// NewTrustTierGate builds an empty trust gate.
func NewTrustTierGate() *TrustTierGate {
	return &TrustTierGate{
		devices:  make(map[string]*deviceEntry),
		sessions: make(map[string]*sessionEntry),
	}
}

// RegisterDevice registers one new device as untrusted.
func (g *TrustTierGate) RegisterDevice(deviceID, userID string) (DeviceTrust, error) {
	if deviceID == "" || userID == "" {
		return DeviceTrust{}, ErrInvalidDevice
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.devices[deviceID]; ok {
		return DeviceTrust{}, ErrDeviceExists
	}
	now := time.Now().Unix()
	entry := &deviceEntry{
		trust: DeviceTrust{
			DeviceID:     deviceID,
			UserID:       userID,
			Tier:         TierUntrusted,
			TrustedUntil: 0,
			Verified:     false,
		},
		registeredAt: now,
	}
	g.devices[deviceID] = entry
	return entry.trust, nil
}

// IssueRestrictedSession issues one session with the restricted capability set.
func (g *TrustTierGate) IssueRestrictedSession(sessionID, deviceID, userID, token string, now int64) (Session, error) {
	if sessionID == "" || token == "" {
		return Session{}, ErrInvalidSession
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.devices[deviceID]
	if !ok {
		return Session{}, ErrDeviceNotFound
	}
	if entry.trust.UserID != userID {
		return Session{}, ErrUserMismatch
	}
	if _, ok := g.sessions[sessionID]; ok {
		return Session{}, ErrSessionExists
	}
	if entry.trust.Tier == TierUntrusted {
		entry.trust.Tier = TierRestricted
	}
	session := Session{
		SessionID:    sessionID,
		DeviceID:     deviceID,
		UserID:       userID,
		Token:        token,
		Tier:         TierRestricted,
		Capabilities: copyCapabilities(restrictedCapabilities),
		CreatedAt:    now,
	}
	g.sessions[sessionID] = &sessionEntry{session: session}
	return session, nil
}

// CompleteSecondFactor records one second-factor result without changing trust.
func (g *TrustTierGate) CompleteSecondFactor(deviceID, userID, method string, strong bool) (SecondFactorRecord, error) {
	if method == "" {
		return SecondFactorRecord{}, ErrInvalidDevice
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.devices[deviceID]
	if !ok {
		return SecondFactorRecord{}, ErrDeviceNotFound
	}
	if entry.trust.UserID != userID {
		return SecondFactorRecord{}, ErrUserMismatch
	}
	record := SecondFactorRecord{
		DeviceID: deviceID,
		UserID:   userID,
		Method:   method,
		Strong:   strong,
		At:       time.Now().Unix(),
	}
	entry.factor = record
	entry.hasFactor = true
	entry.trust.Verified = true
	entry.trust.FactorMethod = method
	if !strong && entry.trust.Tier == TierTrusted {
		entry.trust.Tier = TierRestricted
		g.restrictDeviceSessionsLocked(deviceID)
	}
	return record, nil
}

// ElevateTrust raises the device to the trusted tier for one validity period.
func (g *TrustTierGate) ElevateTrust(deviceID, userID string, now, ttl int64) (DeviceTrust, error) {
	if ttl <= 0 {
		return DeviceTrust{}, ErrInvalidDevice
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.devices[deviceID]
	if !ok {
		return DeviceTrust{}, ErrDeviceNotFound
	}
	if entry.trust.UserID != userID {
		return DeviceTrust{}, ErrUserMismatch
	}
	if !entry.hasFactor || !entry.factor.Strong {
		return DeviceTrust{}, ErrSecondFactorRequired
	}
	entry.trust.Tier = TierTrusted
	newUntil := now + ttl
	if newUntil > entry.trust.TrustedUntil {
		entry.trust.TrustedUntil = newUntil
	}
	for _, session := range g.sessions {
		if session.session.DeviceID == deviceID {
			session.session.Tier = TierTrusted
			session.session.Capabilities = copyCapabilities(trustedCapabilities)
		}
	}
	return entry.trust, nil
}

// ExpireTrust downgrades an expired device and its sessions.
func (g *TrustTierGate) ExpireTrust(deviceID string, now int64) (DeviceTrust, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.devices[deviceID]
	if !ok {
		return DeviceTrust{}, ErrDeviceNotFound
	}
	if entry.trust.Tier == TierTrusted && now >= entry.trust.TrustedUntil {
		entry.trust.Tier = TierExpired
		g.restrictDeviceSessionsLocked(deviceID)
	}
	return entry.trust, nil
}

// DowngradeSession takes the high capabilities back from one session.
func (g *TrustTierGate) DowngradeSession(sessionID string) (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	entry.session.Tier = TierRestricted
	entry.session.Capabilities = copyCapabilities(restrictedCapabilities)
	return entry.session, nil
}

// ListCapabilities returns the sorted capability set of one session.
func (g *TrustTierGate) ListCapabilities(sessionID string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	entry, ok := g.sessions[sessionID]
	if !ok {
		return []string{}
	}
	return uniqueSorted(entry.session.Capabilities)
}

// RevokeTrust removes all trust from one device and its sessions.
func (g *TrustTierGate) RevokeTrust(deviceID string) (DeviceTrust, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.devices[deviceID]
	if !ok {
		return DeviceTrust{}, ErrDeviceNotFound
	}
	entry.trust.Tier = TierUntrusted
	entry.trust.TrustedUntil = 0
	entry.trust.Verified = false
	entry.trust.FactorMethod = ""
	entry.hasFactor = false
	entry.factor = SecondFactorRecord{}
	g.restrictDeviceSessionsLocked(deviceID)
	revoked := entry.trust
	delete(g.devices, deviceID)
	return revoked, nil
}

// GetTrust returns the current trust of one device.
func (g *TrustTierGate) GetTrust(deviceID string) (DeviceTrust, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	entry, ok := g.devices[deviceID]
	if !ok {
		return DeviceTrust{}, ErrDeviceNotFound
	}
	return entry.trust, nil
}

// SessionOf returns one issued session.
func (g *TrustTierGate) SessionOf(sessionID string) (Session, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	entry, ok := g.sessions[sessionID]
	if !ok {
		return Session{}, false
	}
	session := entry.session
	session.Capabilities = copyCapabilities(entry.session.Capabilities)
	return session, true
}

// CheckCapability reports whether one session currently holds a capability.
func (g *TrustTierGate) CheckCapability(sessionID, capability string) (bool, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	entry, ok := g.sessions[sessionID]
	if !ok {
		return false, ErrSessionNotFound
	}
	for _, held := range entry.session.Capabilities {
		if held == capability {
			return true, nil
		}
	}
	return false, nil
}

// restrictDeviceSessionsLocked resets every session of one device to the
// restricted set without logging the session out or rotating its token.
func (g *TrustTierGate) restrictDeviceSessionsLocked(deviceID string) {
	for _, session := range g.sessions {
		if session.session.DeviceID == deviceID {
			session.session.Tier = TierRestricted
			session.session.Capabilities = copyCapabilities(restrictedCapabilities)
		}
	}
}

func copyCapabilities(capabilities []string) []string {
	copied := make([]string, len(capabilities))
	copy(copied, capabilities)
	return copied
}

func uniqueSorted(capabilities []string) []string {
	seen := make(map[string]struct{}, len(capabilities))
	result := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		if _, ok := seen[capability]; ok {
			continue
		}
		seen[capability] = struct{}{}
		result = append(result, capability)
	}
	sort.Strings(result)
	return result
}
