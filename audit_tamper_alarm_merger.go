package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCooldown     = errors.New("cooldown must be positive")
	ErrInvalidEscalateAt   = errors.New("escalation threshold must be positive")
	ErrInvalidAlarmKey     = errors.New("alarm key fields must not be empty")
	ErrFingerprintSilenced = errors.New("fingerprint is silenced")
	ErrAlarmNotFound       = errors.New("alarm not found")
	ErrAlarmLimitReached   = errors.New("window reached its alarm capacity")
)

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

// AuditTamperAlarmMerger merges tamper alarms by fingerprint inside a cooldown
// window and escalates on the count of independent fingerprints.
type AuditTamperAlarmMerger struct {
	mu         sync.Mutex
	cooldown   time.Duration
	escalateAt int
	alarms     map[string]*Alarm
	order      []string
	windows    map[string]*AlarmWindow
	silenced   map[string]bool
}

// NewAuditTamperAlarmMerger builds a merger with the given cooldown and
// independent fingerprint threshold.
func NewAuditTamperAlarmMerger(cooldown time.Duration, escalateAt int) (*AuditTamperAlarmMerger, error) {
	return nil, errNotImplemented
}

// Fingerprint derives the alarm fingerprint from tenant, object, range and
// check kind.
func (m *AuditTamperAlarmMerger) Fingerprint(tenant, object, alarmRange, checkKind string) string {
	return ""
}

// Raise submits one tamper alarm and merges it into the window alarm with the
// same fingerprint when one exists.
func (m *AuditTamperAlarmMerger) Raise(tenant, object, alarmRange, checkKind string, now time.Time) (Alarm, error) {
	return Alarm{}, errNotImplemented
}

// MergeInto adds one more trigger to an existing alarm.
func (m *AuditTamperAlarmMerger) MergeInto(alarmID string, now time.Time) (Alarm, bool, error) {
	return Alarm{}, false, errNotImplemented
}

// Ack acknowledges an alarm so later triggers of the same fingerprint are
// suppressed.
func (m *AuditTamperAlarmMerger) Ack(alarmID string, now time.Time) error {
	return errNotImplemented
}

// Escalate decides escalation for a tenant from the number of independent
// fingerprints in the current window.
func (m *AuditTamperAlarmMerger) Escalate(tenant string, now time.Time) (EscalationResult, error) {
	return EscalationResult{}, errNotImplemented
}

// ListActive lists the tenant alarms that still need attention.
func (m *AuditTamperAlarmMerger) ListActive(tenant string) []Alarm {
	return nil
}

// ActiveCount reports how many active alarms a tenant has.
func (m *AuditTamperAlarmMerger) ActiveCount(tenant string) int {
	return 0
}

// GetWindow returns the current cooldown window of a tenant.
func (m *AuditTamperAlarmMerger) GetWindow(tenant string) (AlarmWindow, bool) {
	return AlarmWindow{}, false
}

// Silence suppresses a fingerprint for later triggers.
func (m *AuditTamperAlarmMerger) Silence(tenant, object, alarmRange, checkKind string, now time.Time) error {
	return errNotImplemented
}

// Alarm looks up one alarm by id.
func (m *AuditTamperAlarmMerger) Alarm(alarmID string) (Alarm, bool) {
	return Alarm{}, false
}
