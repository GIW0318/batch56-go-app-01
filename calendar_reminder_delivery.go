package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidMaxAttempts = errors.New("max attempts must be positive")
	ErrInvalidEvent       = errors.New("event id must not be empty")
	ErrInvalidOccurrence  = errors.New("occurrence time must not be zero")
	ErrInvalidLead        = errors.New("lead time must not be negative")
	ErrNoRecipients       = errors.New("recipients must not be empty")
	ErrInvalidRecipient   = errors.New("recipient must not be empty")
	ErrEventNotFound      = errors.New("event not found")
	ErrReminderNotFound   = errors.New("reminder not found")
	ErrReminderVoided     = errors.New("reminder is voided")
	ErrNotDue             = errors.New("reminder is not due yet")
	ErrNotDelivering      = errors.New("reminder is not being delivered")
	ErrOutsideRetryWindow = errors.New("outside the retry window")

	// ErrInvalidSnapshot is returned when a snapshot payload is corrupt or from
	// an unsupported ledger version.
	ErrInvalidSnapshot = errors.New("invalid reminder ledger snapshot")
	// ErrReminderInFlight is returned when a trigger arrives while the previous
	// delivery attempt has not been acknowledged or failed yet.
	ErrReminderInFlight = errors.New("reminder delivery is already in progress")
)

const (
	ReminderPending    = "pending"
	ReminderDelivering = "delivering"
	ReminderDelivered  = "delivered"
	ReminderVoided     = "voided"
)

// keyScheme prefixes every canonical reminder key and marks the key codec
// version.
const keyScheme = "CR1"

// snapshotVersion is the only snapshot format understood by Restore.
const snapshotVersion = 1

// Reminder is one scheduled delivery for a single recipient.
type Reminder struct {
	Key        string
	EventID    string
	Occurrence time.Time
	Lead       time.Duration
	Recipient  string
	FireAt     time.Time
	State      string
	Attempts   int
	LastError  string
	Reason     string
	UpdatedAt  time.Time
}

// KeyParts is the decoded composition of a reminder key.
type KeyParts struct {
	EventID    string
	Occurrence time.Time
	Lead       time.Duration
	Recipient  string
}

// DeliveryOutcome reports the result of one delivery step.
type DeliveryOutcome struct {
	Key       string
	State     string
	Attempts  int
	Delivered bool
	Duplicate bool
	Reason    string
}

// eventPlan remembers the original lead and deduplicated recipients of an
// event so RescheduleReminders can replay the same schedule at a new time.
type eventPlan struct {
	EventID    string        `json:"event_id"`
	Lead       time.Duration `json:"lead"`
	Recipients []string      `json:"recipients"`
}

// ledgerSnapshot is the serialisable whole-ledger shape.
type ledgerSnapshot struct {
	Version     int                  `json:"version"`
	MaxAttempts int                  `json:"max_attempts"`
	Delivered   int                  `json:"delivered"`
	Order       []string             `json:"order"`
	Reminders   []Reminder           `json:"reminders"`
	Duplicates  map[string]int       `json:"duplicates"`
	Events      map[string]eventPlan `json:"events"`
}

// CalendarReminderDeliveryLedger keeps the delivery ledger of reminders keyed
// by event, occurrence, lead and recipient.
type CalendarReminderDeliveryLedger struct {
	mu          sync.Mutex
	maxAttempts int
	reminders   map[string]*Reminder
	order       []string
	events      map[string]eventPlan
	duplicates  map[string]int
	delivered   int
}

// NewCalendarReminderDeliveryLedger builds a ledger with a retry attempt cap.
func NewCalendarReminderDeliveryLedger(maxAttempts int) (*CalendarReminderDeliveryLedger, error) {
	if maxAttempts <= 0 {
		return nil, ErrInvalidMaxAttempts
	}
	return &CalendarReminderDeliveryLedger{
		maxAttempts: maxAttempts,
		reminders:   make(map[string]*Reminder),
		events:      make(map[string]eventPlan),
		duplicates:  make(map[string]int),
	}, nil
}

// PlanReminders schedules one reminder per recipient for an event occurrence.
// The key is the four-tuple (eventID, occurrence, lead, recipient): identical
// tuples always map to the same key and repeated planning is idempotent.
func (l *CalendarReminderDeliveryLedger) PlanReminders(eventID string, occurrence time.Time, lead time.Duration, recipients []string) ([]Reminder, error) {
	if eventID == "" {
		return nil, ErrInvalidEvent
	}
	if occurrence.IsZero() {
		return nil, ErrInvalidOccurrence
	}
	if lead < 0 {
		return nil, ErrInvalidLead
	}
	if len(recipients) == 0 {
		return nil, ErrNoRecipients
	}

	uniqueRecipients := make([]string, 0, len(recipients))
	seen := make(map[string]struct{}, len(recipients))
	for _, recipient := range recipients {
		if recipient == "" {
			return nil, ErrInvalidRecipient
		}
		if _, ok := seen[recipient]; ok {
			continue
		}
		seen[recipient] = struct{}{}
		uniqueRecipients = append(uniqueRecipients, recipient)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	l.events[eventID] = eventPlan{
		EventID:    eventID,
		Lead:       lead,
		Recipients: append([]string(nil), uniqueRecipients...),
	}

	return l.planLocked(eventID, occurrence, lead, uniqueRecipients), nil
}

// RescheduleReminders voids the undelivered reminders of an event and plans the
// same recipients and lead at a new occurrence. Successfully delivered
// records are kept untouched; a reminder still in flight is treated as not yet
// delivered and is voided atomically, so a late Ack/Fail can never revive it.
func (l *CalendarReminderDeliveryLedger) RescheduleReminders(eventID string, newOccurrence time.Time) ([]Reminder, error) {
	if eventID == "" {
		return nil, ErrInvalidEvent
	}
	if newOccurrence.IsZero() {
		return nil, ErrInvalidOccurrence
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	plan, ok := l.events[eventID]
	if !ok || !l.eventExistsLocked(eventID) {
		return nil, ErrEventNotFound
	}

	for _, key := range l.order {
		reminder := l.reminders[key]
		if reminder.EventID != eventID {
			continue
		}
		if reminder.State == ReminderPending || reminder.State == ReminderDelivering {
			reminder.State = ReminderVoided
			reminder.Reason = "voided by reschedule"
		}
	}

	recipients := append([]string(nil), plan.Recipients...)
	return l.planLocked(eventID, newOccurrence, plan.Lead, recipients), nil
}

// FireReminder starts one delivery attempt for a reminder that is due and
// still pending. A replay of an already delivered key is counted as a
// duplicate without starting another delivery.
func (l *CalendarReminderDeliveryLedger) FireReminder(key string, now time.Time) (DeliveryOutcome, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	reminder, ok := l.reminders[key]
	if !ok {
		return DeliveryOutcome{}, ErrReminderNotFound
	}

	switch reminder.State {
	case ReminderDelivered:
		l.duplicates[key]++
		outcome := outcomeFromLocked(reminder)
		outcome.Duplicate = true
		return outcome, nil
	case ReminderVoided:
		return outcomeFromLocked(reminder), ErrReminderVoided
	case ReminderDelivering:
		return outcomeFromLocked(reminder), ErrReminderInFlight
	case ReminderPending:
		if now.Before(reminder.FireAt) {
			return outcomeFromLocked(reminder), ErrNotDue
		}
		reminder.State = ReminderDelivering
		reminder.Attempts++
		reminder.UpdatedAt = now
		return outcomeFromLocked(reminder), nil
	default:
		return outcomeFromLocked(reminder), ErrReminderNotFound
	}
}

// AckReminder records the successful delivery of an in-flight reminder. Every
// key can be acknowledged at most once; concurrent acknowledgements are
// serialised by the ledger mutex and only the first one succeeds.
func (l *CalendarReminderDeliveryLedger) AckReminder(key string, now time.Time) (DeliveryOutcome, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	reminder, ok := l.reminders[key]
	if !ok {
		return DeliveryOutcome{}, ErrReminderNotFound
	}
	if reminder.State != ReminderDelivering {
		return outcomeFromLocked(reminder), ErrNotDelivering
	}

	reminder.State = ReminderDelivered
	reminder.UpdatedAt = now
	l.delivered++

	outcome := outcomeFromLocked(reminder)
	outcome.Delivered = true
	return outcome, nil
}

// FailReminder records a failed attempt. While the attempt cap is not reached
// and the occurrence instant has not passed, the reminder returns to pending
// for another attempt. Reaching the cap or crossing the occurrence closes the
// retry window and voids the reminder terminally.
func (l *CalendarReminderDeliveryLedger) FailReminder(key, reason string, now time.Time) (DeliveryOutcome, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	reminder, ok := l.reminders[key]
	if !ok {
		return DeliveryOutcome{}, ErrReminderNotFound
	}
	if reminder.State != ReminderDelivering {
		if reminder.State == ReminderVoided {
			return outcomeFromLocked(reminder), ErrReminderVoided
		}
		return outcomeFromLocked(reminder), ErrNotDelivering
	}

	reminder.LastError = reason
	reminder.UpdatedAt = now

	capExhausted := reminder.Attempts >= l.maxAttempts
	windowClosed := now.After(reminder.Occurrence)
	if capExhausted || windowClosed {
		reminder.State = ReminderVoided
		reminder.Reason = buildVoidReason(reason, reminder.Attempts, l.maxAttempts, now, reminder.Occurrence, capExhausted, windowClosed)
		return outcomeFromLocked(reminder), nil
	}

	reminder.State = ReminderPending
	reminder.Reason = ""
	return outcomeFromLocked(reminder), nil
}

// CancelReminders voids every not-yet-successfully-delivered reminder of an
// event and returns the number of records transitioned to voided by this
// call. Delivered records are kept and a repeated cancellation reports zero.
func (l *CalendarReminderDeliveryLedger) CancelReminders(eventID string) (int, error) {
	if eventID == "" {
		return 0, ErrInvalidEvent
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	if !l.eventExistsLocked(eventID) {
		return 0, ErrEventNotFound
	}

	cancelled := 0
	for _, key := range l.order {
		reminder := l.reminders[key]
		if reminder.EventID != eventID {
			continue
		}
		if reminder.State == ReminderPending || reminder.State == ReminderDelivering {
			reminder.State = ReminderVoided
			reminder.Reason = "voided by event cancellation"
			cancelled++
		}
	}
	return cancelled, nil
}

// ListDue lists pending reminders whose fire time is not after now, ordered by
// fire time and then by key.
func (l *CalendarReminderDeliveryLedger) ListDue(now time.Time) []Reminder {
	l.mu.Lock()
	defer l.mu.Unlock()

	due := make([]Reminder, 0)
	for _, key := range l.order {
		reminder := l.reminders[key]
		if reminder.State == ReminderPending && !reminder.FireAt.After(now) {
			due = append(due, *reminder)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].FireAt.Equal(due[j].FireAt) {
			return due[i].Key < due[j].Key
		}
		return due[i].FireAt.Before(due[j].FireAt)
	})
	return due
}

// Reminders lists every reminder stored for an event in planning order.
func (l *CalendarReminderDeliveryLedger) Reminders(eventID string) []Reminder {
	l.mu.Lock()
	defer l.mu.Unlock()

	result := make([]Reminder, 0)
	for _, key := range l.order {
		reminder := l.reminders[key]
		if reminder.EventID == eventID {
			result = append(result, *reminder)
		}
	}
	return result
}

// ExplainKey returns the four composition parts of a reminder key. A key that
// the ledger has never seen and that cannot be decoded is reported as not
// found.
func (l *CalendarReminderDeliveryLedger) ExplainKey(key string) (KeyParts, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if reminder, ok := l.reminders[key]; ok {
		return KeyParts{
			EventID:    reminder.EventID,
			Occurrence: reminder.Occurrence,
			Lead:       reminder.Lead,
			Recipient:  reminder.Recipient,
		}, nil
	}

	parts, err := parseKey(key)
	if err != nil {
		return KeyParts{}, ErrReminderNotFound
	}
	return parts, nil
}

// GetDeliveryState reports the current state of a reminder key.
func (l *CalendarReminderDeliveryLedger) GetDeliveryState(key string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	reminder, ok := l.reminders[key]
	if !ok {
		return "", false
	}
	return reminder.State, true
}

// Duplicates reports how many replays of an already delivered key arrived.
func (l *CalendarReminderDeliveryLedger) Duplicates(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.duplicates[key]
}

// DeliveryCount reports the number of successful deliveries recorded so far.
func (l *CalendarReminderDeliveryLedger) DeliveryCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.delivered
}

// Reminder looks up one reminder by key and returns a value copy.
func (l *CalendarReminderDeliveryLedger) Reminder(key string) (Reminder, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	reminder, ok := l.reminders[key]
	if !ok {
		return Reminder{}, false
	}
	return *reminder, true
}

// Snapshot serialises the whole delivery ledger so a restarted process keeps
// every key's state, attempts, duplicate count and the successful delivery
// total.
func (l *CalendarReminderDeliveryLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snapshot := ledgerSnapshot{
		Version:     snapshotVersion,
		MaxAttempts: l.maxAttempts,
		Delivered:   l.delivered,
		Order:       append([]string(nil), l.order...),
		Reminders:   make([]Reminder, 0, len(l.reminders)),
		Duplicates:  make(map[string]int, len(l.duplicates)),
		Events:      make(map[string]eventPlan, len(l.events)),
	}
	for _, reminder := range l.reminders {
		snapshot.Reminders = append(snapshot.Reminders, *reminder)
	}
	for key, count := range l.duplicates {
		snapshot.Duplicates[key] = count
	}
	for eventID, plan := range l.events {
		plan.Recipients = append([]string(nil), plan.Recipients...)
		snapshot.Events[eventID] = plan
	}

	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal reminder ledger snapshot: %w", err)
	}
	return data, nil
}

// Restore loads a snapshot produced by Snapshot and replaces the ledger
// contents atomically. Invalid payloads leave the current ledger untouched.
func (l *CalendarReminderDeliveryLedger) Restore(data []byte) error {
	var snapshot ledgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidSnapshot, snapshot.Version)
	}
	if snapshot.MaxAttempts <= 0 {
		return fmt.Errorf("%w: missing max attempts", ErrInvalidSnapshot)
	}

	reminders := make(map[string]*Reminder, len(snapshot.Reminders))
	for index := range snapshot.Reminders {
		reminder := snapshot.Reminders[index]
		if reminder.Key == "" {
			return fmt.Errorf("%w: reminder at index %d has empty key", ErrInvalidSnapshot, index)
		}
		if !validReminderState(reminder.State) {
			return fmt.Errorf("%w: key %q has unknown state %q", ErrInvalidSnapshot, reminder.Key, reminder.State)
		}
		if _, exists := reminders[reminder.Key]; exists {
			return fmt.Errorf("%w: duplicate key %q", ErrInvalidSnapshot, reminder.Key)
		}
		copied := reminder
		reminders[reminder.Key] = &copied
	}

	order := make([]string, 0, len(snapshot.Order)+len(reminders))
	ordered := make(map[string]struct{}, len(reminders))
	for _, key := range snapshot.Order {
		if _, ok := reminders[key]; !ok {
			return fmt.Errorf("%w: order references missing key %q", ErrInvalidSnapshot, key)
		}
		if _, seen := ordered[key]; seen {
			continue
		}
		ordered[key] = struct{}{}
		order = append(order, key)
	}
	for key := range reminders {
		if _, seen := ordered[key]; !seen {
			order = append(order, key)
		}
	}

	duplicates := snapshot.Duplicates
	if duplicates == nil {
		duplicates = make(map[string]int)
	}
	events := snapshot.Events
	if events == nil {
		events = make(map[string]eventPlan)
	}
	for eventID, plan := range events {
		plan.Recipients = append([]string(nil), plan.Recipients...)
		events[eventID] = plan
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.maxAttempts = snapshot.MaxAttempts
	l.reminders = reminders
	l.order = order
	l.duplicates = duplicates
	l.events = events
	l.delivered = snapshot.Delivered
	return nil
}

func (l *CalendarReminderDeliveryLedger) initLocked() {
	if l.reminders == nil {
		l.reminders = make(map[string]*Reminder)
	}
	if l.events == nil {
		l.events = make(map[string]eventPlan)
	}
	if l.duplicates == nil {
		l.duplicates = make(map[string]int)
	}
}

func (l *CalendarReminderDeliveryLedger) eventExistsLocked(eventID string) bool {
	if _, ok := l.events[eventID]; ok {
		return true
	}
	for _, reminder := range l.reminders {
		if reminder.EventID == eventID {
			return true
		}
	}
	return false
}

// planLocked inserts missing keys for one plan and returns value copies of
// every resulting reminder. Caller must hold l.mu.
func (l *CalendarReminderDeliveryLedger) planLocked(eventID string, occurrence time.Time, lead time.Duration, recipients []string) []Reminder {
	fireAt := occurrence.Add(-lead)
	result := make([]Reminder, 0, len(recipients))
	for _, recipient := range recipients {
		key := buildKey(eventID, occurrence, lead, recipient)
		if existing, ok := l.reminders[key]; ok {
			result = append(result, *existing)
			continue
		}
		reminder := &Reminder{
			Key:        key,
			EventID:    eventID,
			Occurrence: occurrence,
			Lead:       lead,
			Recipient:  recipient,
			FireAt:     fireAt,
			State:      ReminderPending,
		}
		l.reminders[key] = reminder
		l.order = append(l.order, key)
		result = append(result, *reminder)
	}
	return result
}

func outcomeFromLocked(reminder *Reminder) DeliveryOutcome {
	return DeliveryOutcome{
		Key:      reminder.Key,
		State:    reminder.State,
		Attempts: reminder.Attempts,
		Reason:   reminder.Reason,
	}
}

func validReminderState(state string) bool {
	switch state {
	case ReminderPending, ReminderDelivering, ReminderDelivered, ReminderVoided:
		return true
	default:
		return false
	}
}

func buildVoidReason(reason string, attempts, maxAttempts int, now, occurrence time.Time, capExhausted, windowClosed bool) string {
	var boundary string
	switch {
	case capExhausted && windowClosed:
		boundary = fmt.Sprintf("attempt limit reached (%d/%d) and retry window closed at %s after occurrence %s",
			attempts, maxAttempts, now.UTC().Format(time.RFC3339), occurrence.UTC().Format(time.RFC3339))
	case capExhausted:
		boundary = fmt.Sprintf("attempt limit reached (%d/%d)", attempts, maxAttempts)
	default:
		boundary = fmt.Sprintf("retry window closed: failure at %s is after occurrence %s",
			now.UTC().Format(time.RFC3339), occurrence.UTC().Format(time.RFC3339))
	}
	return strings.TrimSpace(reason) + " | voided: " + boundary
}

// buildKey encodes the four identity parts into one deterministic string.
// User-controlled fields are escaped so the '|' separator can never be forged
// inside an event id or recipient.
func buildKey(eventID string, occurrence time.Time, lead time.Duration, recipient string) string {
	return keyScheme + "|" +
		escapeKeyField(eventID) + "|" +
		occurrence.UTC().Format(time.RFC3339Nano) + "|" +
		lead.String() + "|" +
		escapeKeyField(recipient)
}

func parseKey(key string) (KeyParts, error) {
	rest, ok := strings.CutPrefix(key, keyScheme+"|")
	if !ok {
		return KeyParts{}, ErrReminderNotFound
	}
	fields := strings.Split(rest, "|")
	if len(fields) != 4 {
		return KeyParts{}, ErrReminderNotFound
	}
	occurrence, err := time.Parse(time.RFC3339Nano, fields[1])
	if err != nil {
		return KeyParts{}, ErrReminderNotFound
	}
	lead, err := time.ParseDuration(fields[2])
	if err != nil {
		return KeyParts{}, ErrReminderNotFound
	}
	return KeyParts{
		EventID:    unescapeKeyField(fields[0]),
		Occurrence: occurrence,
		Lead:       lead,
		Recipient:  unescapeKeyField(fields[3]),
	}, nil
}

func escapeKeyField(value string) string {
	value = strings.ReplaceAll(value, "%", "%25")
	value = strings.ReplaceAll(value, "|", "%7C")
	return value
}

func unescapeKeyField(value string) string {
	value = strings.ReplaceAll(value, "%7C", "|")
	value = strings.ReplaceAll(value, "%25", "%")
	return value
}
