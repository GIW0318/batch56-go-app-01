package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidAccount      = errors.New("invalid account id")
	ErrInvalidDevice       = errors.New("invalid device id")
	ErrInvalidFingerprint  = errors.New("invalid device fingerprint")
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

const snapshotVersion = 1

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

type accountState struct {
	limit        int
	devices      map[string]*Device
	sessions     map[string]*Session
	lastEviction *Eviction
}

// DeviceSlotEvictor keeps account devices, sessions and their slot limits.
type DeviceSlotEvictor struct {
	mu            sync.RWMutex
	accounts      map[string]*accountState
	nextSessionID uint64
}

// NewDeviceSlotEvictor creates an evictor with the default slot limit.
func NewDeviceSlotEvictor() *DeviceSlotEvictor {
	return &DeviceSlotEvictor{
		accounts: make(map[string]*accountState),
	}
}

// SetSlotLimit sets the normal slot limit of one account.
func (d *DeviceSlotEvictor) SetSlotLimit(accountID string, limit int) error {
	if accountID == "" {
		return ErrInvalidAccount
	}
	if limit <= 0 {
		return ErrInvalidLimit
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	account := d.ensureAccountLocked(accountID)
	account.limit = limit
	return nil
}

// RegisterDevice registers a device under an account and keeps its first seen
// time stable.
func (d *DeviceSlotEvictor) RegisterDevice(accountID, deviceID, fingerprint string, trusted bool, at int64) (Device, error) {
	switch {
	case accountID == "":
		return Device{}, ErrInvalidAccount
	case deviceID == "":
		return Device{}, ErrInvalidDevice
	case fingerprint == "":
		return Device{}, ErrInvalidFingerprint
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	account := d.ensureAccountLocked(accountID)
	if existing := account.devices[deviceID]; existing != nil {
		if existing.Fingerprint != fingerprint {
			return Device{}, ErrDeviceConflict
		}
		return *existing, nil
	}

	for _, existing := range account.devices {
		if existing.Fingerprint == fingerprint {
			return Device{}, ErrDeviceConflict
		}
	}

	device := &Device{
		AccountID:   accountID,
		DeviceID:    deviceID,
		Fingerprint: fingerprint,
		Trusted:     trusted,
		FirstSeenAt: at,
		LastLoginAt: at,
	}
	account.devices[deviceID] = device
	return *device, nil
}

// SetTrusted changes the trust flag of a registered device.
func (d *DeviceSlotEvictor) SetTrusted(accountID, deviceID string, trusted bool) error {
	switch {
	case accountID == "":
		return ErrInvalidAccount
	case deviceID == "":
		return ErrInvalidDevice
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	account := d.accounts[accountID]
	if account == nil || account.devices[deviceID] == nil {
		return ErrDeviceNotFound
	}
	account.devices[deviceID].Trusted = trusted
	return nil
}

// OccupySlot creates a session for a new login, evicting one session when the
// account is at its limit.
func (d *DeviceSlotEvictor) OccupySlot(accountID, deviceID string, at int64) (Session, error) {
	switch {
	case accountID == "":
		return Session{}, ErrInvalidAccount
	case deviceID == "":
		return Session{}, ErrInvalidDevice
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	account := d.accounts[accountID]
	if account == nil || account.devices[deviceID] == nil {
		return Session{}, ErrDeviceNotFound
	}

	if existing := activeSessionForDeviceLocked(account, deviceID); existing != nil {
		existing.LastActiveAt = at
		account.devices[deviceID].LastLoginAt = at
		return *existing, nil
	}

	for normalSessionCountLocked(account) >= account.limit {
		if _, err := d.evictLocked(account, at); err != nil {
			return Session{}, err
		}
	}

	session := d.newSessionLocked(accountID, deviceID, SessionActive, at)
	account.sessions[session.SessionID] = session
	account.devices[deviceID].LastLoginAt = at
	return *session, nil
}

// ReuseSlot refreshes the existing session of a device without taking another
// slot.
func (d *DeviceSlotEvictor) ReuseSlot(accountID, deviceID string, at int64) (Session, error) {
	switch {
	case accountID == "":
		return Session{}, ErrInvalidAccount
	case deviceID == "":
		return Session{}, ErrInvalidDevice
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	account := d.accounts[accountID]
	if account == nil || account.devices[deviceID] == nil {
		return Session{}, ErrDeviceNotFound
	}

	session := activeSessionForDeviceLocked(account, deviceID)
	if session == nil {
		return Session{}, ErrNoActiveSession
	}

	session.LastActiveAt = at
	account.devices[deviceID].LastLoginAt = at
	return *session, nil
}

// EvictByPolicy picks and revokes one session by the fixed eviction order.
func (d *DeviceSlotEvictor) EvictByPolicy(accountID string, at int64) (Eviction, error) {
	if accountID == "" {
		return Eviction{}, ErrInvalidAccount
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	account := d.accounts[accountID]
	if account == nil {
		return Eviction{}, ErrNoEvictionCandidate
	}
	return d.evictLocked(account, at)
}

// RenewSession refreshes the last active time of an active session.
func (d *DeviceSlotEvictor) RenewSession(sessionID string, at int64) (Session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	_, session := d.findSessionLocked(sessionID)
	if session == nil {
		return Session{}, ErrSessionNotFound
	}
	if session.State == SessionRevoked || session.State == SessionReleased {
		return Session{}, ErrSessionNotActive
	}

	session.LastActiveAt = at
	return *session, nil
}

// ReleaseSlot releases an active or reserved session.
func (d *DeviceSlotEvictor) ReleaseSlot(sessionID string, at int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	_, session := d.findSessionLocked(sessionID)
	if session == nil {
		return ErrSessionNotFound
	}
	if session.State != SessionActive && session.State != SessionReserved {
		return ErrSessionNotActive
	}

	session.State = SessionReleased
	session.LastActiveAt = at
	return nil
}

// ReserveSlot creates an administrator reserved slot that does not count
// against the normal limit.
func (d *DeviceSlotEvictor) ReserveSlot(accountID, deviceID string, at int64) (Session, error) {
	switch {
	case accountID == "":
		return Session{}, ErrInvalidAccount
	case deviceID == "":
		return Session{}, ErrInvalidDevice
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	account := d.accounts[accountID]
	if account == nil || account.devices[deviceID] == nil {
		return Session{}, ErrDeviceNotFound
	}

	for _, session := range account.sessions {
		if session.DeviceID == deviceID && session.State == SessionReserved {
			session.LastActiveAt = at
			return *session, nil
		}
	}

	session := d.newSessionLocked(accountID, deviceID, SessionReserved, at)
	account.sessions[session.SessionID] = session
	return *session, nil
}

// ExplainEviction returns the last eviction of an account.
func (d *DeviceSlotEvictor) ExplainEviction(accountID string) (Eviction, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	account := d.accounts[accountID]
	if account == nil || account.lastEviction == nil {
		return Eviction{}, false
	}
	return *account.lastEviction, true
}

// ListActive lists the sessions that still hold a slot, in creation order.
func (d *DeviceSlotEvictor) ListActive(accountID string) []Session {
	d.mu.RLock()
	defer d.mu.RUnlock()

	account := d.accounts[accountID]
	if account == nil {
		return []Session{}
	}
	return listOccupyingSessionsLocked(account)
}

// SlotState returns the slot accounting of one account.
func (d *DeviceSlotEvictor) SlotState(accountID string) (SlotView, error) {
	if accountID == "" {
		return SlotView{}, ErrInvalidAccount
	}

	d.mu.RLock()
	defer d.mu.RUnlock()

	account := d.accounts[accountID]
	if account == nil {
		return SlotView{
			AccountID: accountID,
			Limit:     DefaultSlotLimit,
			Sessions:  []Session{},
		}, nil
	}

	view := SlotView{
		AccountID: accountID,
		Limit:     account.limit,
		Sessions:  listOccupyingSessionsLocked(account),
	}
	for _, session := range account.sessions {
		switch session.State {
		case SessionActive:
			view.Occupied++
		case SessionReserved:
			view.Reserved++
		}
	}
	return view, nil
}

type snapshotData struct {
	Version       int                        `json:"version"`
	NextSessionID uint64                     `json:"next_session_id"`
	Accounts      map[string]snapshotAccount `json:"accounts"`
}

type snapshotAccount struct {
	Limit        int                `json:"limit"`
	Devices      map[string]Device  `json:"devices"`
	Sessions     map[string]Session `json:"sessions"`
	LastEviction *Eviction          `json:"last_eviction,omitempty"`
}

// Snapshot serializes devices, sessions, limits and eviction history.
func (d *DeviceSlotEvictor) Snapshot() ([]byte, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	snapshot := snapshotData{
		Version:       snapshotVersion,
		NextSessionID: d.nextSessionID,
		Accounts:      make(map[string]snapshotAccount, len(d.accounts)),
	}
	for accountID, account := range d.accounts {
		accountSnapshot := snapshotAccount{
			Limit:    account.limit,
			Devices:  make(map[string]Device, len(account.devices)),
			Sessions: make(map[string]Session, len(account.sessions)),
		}
		for deviceID, device := range account.devices {
			accountSnapshot.Devices[deviceID] = *device
		}
		for sessionID, session := range account.sessions {
			accountSnapshot.Sessions[sessionID] = *session
		}
		if account.lastEviction != nil {
			eviction := *account.lastEviction
			accountSnapshot.LastEviction = &eviction
		}
		snapshot.Accounts[accountID] = accountSnapshot
	}
	return json.Marshal(snapshot)
}

// Restore loads devices, sessions, limits and eviction history.
func (d *DeviceSlotEvictor) Restore(data []byte) error {
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return err
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("unsupported snapshot version %d", snapshot.Version)
	}

	accounts := make(map[string]*accountState, len(snapshot.Accounts))
	for accountID, accountSnapshot := range snapshot.Accounts {
		if accountID == "" || accountSnapshot.Limit <= 0 {
			return fmt.Errorf("invalid account state in snapshot")
		}
		account := &accountState{
			limit:    accountSnapshot.Limit,
			devices:  make(map[string]*Device, len(accountSnapshot.Devices)),
			sessions: make(map[string]*Session, len(accountSnapshot.Sessions)),
		}
		for deviceID, device := range accountSnapshot.Devices {
			copied := device
			account.devices[deviceID] = &copied
		}
		for sessionID, session := range accountSnapshot.Sessions {
			copied := session
			account.sessions[sessionID] = &copied
		}
		if accountSnapshot.LastEviction != nil {
			copied := *accountSnapshot.LastEviction
			account.lastEviction = &copied
		}
		accounts[accountID] = account
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.accounts = accounts
	d.nextSessionID = snapshot.NextSessionID
	return nil
}

func (d *DeviceSlotEvictor) ensureAccountLocked(accountID string) *accountState {
	if d.accounts == nil {
		d.accounts = make(map[string]*accountState)
	}
	if account := d.accounts[accountID]; account != nil {
		return account
	}
	account := &accountState{
		limit:    DefaultSlotLimit,
		devices:  make(map[string]*Device),
		sessions: make(map[string]*Session),
	}
	d.accounts[accountID] = account
	return account
}

func (d *DeviceSlotEvictor) newSessionLocked(accountID, deviceID, state string, at int64) *Session {
	for {
		d.nextSessionID++
		sessionID := fmt.Sprintf("session-%016d", d.nextSessionID)
		if _, existing := d.findSessionLocked(sessionID); existing == nil {
			return &Session{
				SessionID:    sessionID,
				AccountID:    accountID,
				DeviceID:     deviceID,
				State:        state,
				CreatedAt:    at,
				LastActiveAt: at,
			}
		}
	}
}

func (d *DeviceSlotEvictor) findSessionLocked(sessionID string) (*accountState, *Session) {
	for _, account := range d.accounts {
		if session := account.sessions[sessionID]; session != nil {
			return account, session
		}
	}
	return nil, nil
}

func activeSessionForDeviceLocked(account *accountState, deviceID string) *Session {
	for _, session := range account.sessions {
		if session.DeviceID == deviceID && session.State == SessionActive {
			return session
		}
	}
	return nil
}

func normalSessionCountLocked(account *accountState) int {
	count := 0
	for _, session := range account.sessions {
		if session.State == SessionActive {
			count++
		}
	}
	return count
}

func listOccupyingSessionsLocked(account *accountState) []Session {
	sessions := make([]Session, 0)
	for _, session := range account.sessions {
		if session.State == SessionActive || session.State == SessionReserved {
			sessions = append(sessions, *session)
		}
	}
	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].CreatedAt != sessions[j].CreatedAt {
			return sessions[i].CreatedAt < sessions[j].CreatedAt
		}
		return sessions[i].SessionID < sessions[j].SessionID
	})
	return sessions
}

func (d *DeviceSlotEvictor) evictLocked(account *accountState, at int64) (Eviction, error) {
	candidates := make([]*Session, 0)
	for _, session := range account.sessions {
		if session.State == SessionActive {
			candidates = append(candidates, session)
		}
	}
	if len(candidates) == 0 {
		return Eviction{}, ErrNoEvictionCandidate
	}

	trusted := func(session *Session) bool {
		device := account.devices[session.DeviceID]
		return device != nil && device.Trusted
	}
	sort.Slice(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if trusted(left) != trusted(right) {
			return !trusted(left)
		}
		if left.LastActiveAt != right.LastActiveAt {
			return left.LastActiveAt < right.LastActiveAt
		}
		if left.CreatedAt != right.CreatedAt {
			return left.CreatedAt < right.CreatedAt
		}
		return left.SessionID < right.SessionID
	})

	victim := candidates[0]
	victim.State = SessionRevoked
	victim.RevocationGen++

	reason := ReasonLeastActive
	if !trusted(victim) {
		reason = ReasonUntrusted
	}
	eviction := &Eviction{
		AccountID:     victim.AccountID,
		SessionID:     victim.SessionID,
		DeviceID:      victim.DeviceID,
		Reason:        reason,
		At:            at,
		RevocationGen: victim.RevocationGen,
	}
	account.lastEviction = eviction
	return *eviction, nil
}
