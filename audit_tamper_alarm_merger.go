package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidCooldown     = errors.New("cooldown must be positive")
	ErrInvalidEscalateAt   = errors.New("escalation threshold must be positive")
	ErrInvalidAlarmKey     = errors.New("alarm key fields must not be empty")
	ErrFingerprintSilenced = errors.New("fingerprint is silenced")
	ErrAlarmNotFound       = errors.New("alarm not found")
	ErrAlarmLimitReached   = errors.New("window reached its alarm capacity")
)

// maxAlarmsPerWindow is the hard per-tenant, per-window capacity of
// independent alarms. Full windows reject new fingerprints instead of
// evicting existing alarms.
const maxAlarmsPerWindow = 64

const (
	AlarmActive    = "active"
	AlarmAcked     = "acked"
	AlarmEscalated = "escalated"
)

// Alarm is one merged tamper alarm kept inside a cooldown window.
type Alarm struct {
	ID          string
	Tenant      string
	Fingerprint string
	Object      string
	Range       string
	CheckKind   string
	Count       int
	WindowID    string
	Acked       bool
	Silenced    bool
	Escalated   bool
	FirstSeen   time.Time
	LastSeen    time.Time
}

// AlarmWindow is the current cooldown window of one tenant.
type AlarmWindow struct {
	ID           string
	Tenant       string
	Start        time.Time
	End          time.Time
	Distinct     int
	TriggerCount int
}

// EscalationResult reports whether the distinct fingerprint count of the
// current window crossed the escalation threshold.
type EscalationResult struct {
	Tenant    string
	WindowID  string
	Distinct  int
	Escalated bool
	Already   bool
	Reason    string
}

// windowState is the per-tenant cooldown window bookkeeping. All counters
// and indexes are only mutated while the merger mutex is held.
type windowState struct {
	id        string
	tenant    string
	start     time.Time
	end       time.Time
	order     []string
	byFinger  map[string]string
	distinct  int
	triggers  int
	escalated bool
}

// AuditTamperAlarmMerger merges tamper alarms by fingerprint inside a cooldown
// window and escalates on the count of independent fingerprints.
type AuditTamperAlarmMerger struct {
	mu             sync.Mutex
	cooldown       time.Duration
	escalateAt     int
	limit          int
	alarms         map[string]*Alarm
	windowByTenant map[string]*windowState
	silenced       map[string]bool
	nextSeq        int
}

// NewAuditTamperAlarmMerger builds a merger with the given cooldown and
// independent fingerprint threshold.
func NewAuditTamperAlarmMerger(cooldown time.Duration, escalateAt int) (*AuditTamperAlarmMerger, error) {
	if cooldown <= 0 {
		return nil, ErrInvalidCooldown
	}
	if escalateAt <= 0 {
		return nil, ErrInvalidEscalateAt
	}
	return &AuditTamperAlarmMerger{
		cooldown:       cooldown,
		escalateAt:     escalateAt,
		limit:          maxAlarmsPerWindow,
		alarms:         make(map[string]*Alarm),
		windowByTenant: make(map[string]*windowState),
		silenced:       make(map[string]bool),
	}, nil
}

// Fingerprint derives the alarm fingerprint from tenant, object, range and
// check kind.
func (m *AuditTamperAlarmMerger) Fingerprint(tenant, object, alarmRange, checkKind string) string {
	var builder strings.Builder
	for _, part := range [4]string{tenant, object, alarmRange, checkKind} {
		builder.WriteString(strconv.Itoa(len(part)))
		builder.WriteByte(':')
		builder.WriteString(part)
		builder.WriteByte('|')
	}
	sum := sha256.Sum256([]byte(builder.String()))
	return "fp-" + hex.EncodeToString(sum[:])
}

// Raise submits one tamper alarm and merges it into the window alarm with the
// same fingerprint when one exists.
func (m *AuditTamperAlarmMerger) Raise(tenant, object, alarmRange, checkKind string, now time.Time) (Alarm, error) {
	if tenant == "" || object == "" || alarmRange == "" || checkKind == "" {
		return Alarm{}, ErrInvalidAlarmKey
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	fingerprint := m.Fingerprint(tenant, object, alarmRange, checkKind)
	if m.silenced[fingerprint] {
		return Alarm{}, ErrFingerprintSilenced
	}

	window := m.ensureWindow(tenant, now)

	if alarmID, ok := window.byFinger[fingerprint]; ok {
		existing := m.alarms[alarmID]
		if !existing.Acked {
			existing.Count++
			existing.LastSeen = now
			window.triggers++
			return *existing, nil
		}
		return m.openReplacement(window, existing, fingerprint, object, alarmRange, checkKind, now), nil
	}

	if window.distinct >= m.limit {
		return Alarm{}, ErrAlarmLimitReached
	}

	alarm := m.newAlarm(window, tenant, fingerprint, object, alarmRange, checkKind, now)
	window.byFinger[fingerprint] = alarm.ID
	window.order = append(window.order, alarm.ID)
	window.distinct++
	window.triggers++
	return alarm, nil
}

// MergeInto adds one more trigger to an existing alarm.
func (m *AuditTamperAlarmMerger) MergeInto(alarmID string, now time.Time) (Alarm, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	alarm, ok := m.alarms[alarmID]
	if !ok {
		return Alarm{}, false, ErrAlarmNotFound
	}
	if alarm.Acked {
		return *alarm, false, nil
	}

	alarm.Count++
	alarm.LastSeen = now
	if window := m.windowByTenant[alarm.Tenant]; window != nil && window.id == alarm.WindowID {
		window.triggers++
	}
	return *alarm, true, nil
}

// Ack acknowledges an alarm so later triggers of the same fingerprint are
// suppressed.
func (m *AuditTamperAlarmMerger) Ack(alarmID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	alarm, ok := m.alarms[alarmID]
	if !ok {
		return ErrAlarmNotFound
	}
	alarm.Acked = true
	return nil
}

// Escalate decides escalation for a tenant from the number of independent
// fingerprints in the current window.
func (m *AuditTamperAlarmMerger) Escalate(tenant string, now time.Time) (EscalationResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	window, ok := m.windowByTenant[tenant]
	if !ok {
		return EscalationResult{
			Tenant:   tenant,
			Distinct: 0,
			Reason:   "no active window",
		}, nil
	}

	result := EscalationResult{
		Tenant:   tenant,
		WindowID: window.id,
		Distinct: window.distinct,
	}
	if window.escalated {
		result.Escalated = true
		result.Already = true
		result.Reason = "window already escalated"
		return result, nil
	}

	if window.distinct >= m.escalateAt {
		window.escalated = true
		for _, alarmID := range window.order {
			if alarm, ok := m.alarms[alarmID]; ok {
				alarm.Escalated = true
			}
		}
		result.Escalated = true
		result.Reason = fmt.Sprintf("distinct fingerprint count %d reached threshold %d", window.distinct, m.escalateAt)
		return result, nil
	}

	result.Reason = fmt.Sprintf("distinct fingerprint count %d below threshold %d", window.distinct, m.escalateAt)
	return result, nil
}

// ListActive lists the tenant alarms that still need attention.
func (m *AuditTamperAlarmMerger) ListActive(tenant string) []Alarm {
	m.mu.Lock()
	defer m.mu.Unlock()

	active := make([]Alarm, 0)
	window, ok := m.windowByTenant[tenant]
	if !ok {
		return active
	}
	for _, alarmID := range window.order {
		alarm := m.alarms[alarmID]
		if !alarm.Acked {
			active = append(active, *alarm)
		}
	}
	return active
}

// ActiveCount reports how many active alarms a tenant has.
func (m *AuditTamperAlarmMerger) ActiveCount(tenant string) int {
	return len(m.ListActive(tenant))
}

// GetWindow returns the current cooldown window of a tenant.
func (m *AuditTamperAlarmMerger) GetWindow(tenant string) (AlarmWindow, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	window, ok := m.windowByTenant[tenant]
	if !ok {
		return AlarmWindow{}, false
	}
	return AlarmWindow{
		ID:           window.id,
		Tenant:       window.tenant,
		Start:        window.start,
		End:          window.end,
		Distinct:     window.distinct,
		TriggerCount: window.triggers,
	}, true
}

// Silence suppresses a fingerprint for later triggers.
func (m *AuditTamperAlarmMerger) Silence(tenant, object, alarmRange, checkKind string, now time.Time) error {
	if tenant == "" || object == "" || alarmRange == "" || checkKind == "" {
		return ErrInvalidAlarmKey
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.silenced[m.Fingerprint(tenant, object, alarmRange, checkKind)] = true
	return nil
}

// Alarm looks up one alarm by id.
func (m *AuditTamperAlarmMerger) Alarm(alarmID string) (Alarm, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	alarm, ok := m.alarms[alarmID]
	if !ok {
		return Alarm{}, false
	}
	return *alarm, true
}

// ensureWindow returns the tenant's live window, opening a new one when the
// tenant has no window or the previous cooldown window has ended. Alarms of a
// closed window are retained untouched.
func (m *AuditTamperAlarmMerger) ensureWindow(tenant string, now time.Time) *windowState {
	window, ok := m.windowByTenant[tenant]
	if ok && now.Before(window.end) {
		return window
	}

	m.nextSeq++
	window = &windowState{
		id:       fmt.Sprintf("win-%s-%d", tenant, m.nextSeq),
		tenant:   tenant,
		start:    now,
		end:      now.Add(m.cooldown),
		byFinger: make(map[string]string),
	}
	m.windowByTenant[tenant] = window
	return window
}

func (m *AuditTamperAlarmMerger) newAlarm(window *windowState, tenant, fingerprint, object, alarmRange, checkKind string, now time.Time) Alarm {
	m.nextSeq++
	alarm := Alarm{
		ID:          fmt.Sprintf("alarm-%d", m.nextSeq),
		Tenant:      tenant,
		Fingerprint: fingerprint,
		Object:      object,
		Range:       alarmRange,
		CheckKind:   checkKind,
		Count:       1,
		WindowID:    window.id,
		FirstSeen:   now,
		LastSeen:    now,
	}
	m.alarms[alarm.ID] = &alarm
	return alarm
}

// openReplacement starts a fresh alarm for a fingerprint whose previous
// window alarm was acknowledged. The acknowledged record keeps its original
// counts and content, and the fingerprint does not consume a new distinct
// slot.
func (m *AuditTamperAlarmMerger) openReplacement(window *windowState, previous *Alarm, fingerprint, object, alarmRange, checkKind string, now time.Time) Alarm {
	alarm := m.newAlarm(window, previous.Tenant, fingerprint, object, alarmRange, checkKind, now)
	window.byFinger[fingerprint] = alarm.ID
	window.order = append(window.order, alarm.ID)
	window.triggers++
	return alarm
}
