package task

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrInvalidEvent     = errors.New("invalid event")
	ErrEventExists      = errors.New("event already exists")
	ErrEventNotFound    = errors.New("event not found")
	ErrEventCancelled   = errors.New("event is cancelled")
	ErrInvalidZone      = errors.New("invalid time zone")
	ErrInvalidAttendee  = errors.New("invalid attendee")
	ErrAttendeeExists   = errors.New("attendee already added")
	ErrAttendeeNotFound = errors.New("attendee not found")
	ErrInvalidRuleSet   = errors.New("invalid rule set version")
	ErrUnknownRuleSet   = errors.New("rule set version is not available")
	ErrInvalidWindow    = errors.New("invalid query window")
)

// Event states.
const (
	EventConfirmed = "confirmed"
	EventCancelled = "cancelled"
)

// Projection disambiguation codes.
const (
	DisambiguationNormal           = "normal"
	DisambiguationGapForward       = "gap_forward"
	DisambiguationAmbiguousEarlier = "ambiguous_earlier"
)

// Event is one calendar event pinned to the organizer zone ruleset version
// that was current when the event was created.
type Event struct {
	EventID        string
	StartUTC       time.Time
	OrganizerZone  string
	RuleSetVersion int
	State          string
}

// Attendee is one participant with an own display zone.
type Attendee struct {
	EventID    string
	AttendeeID string
	Zone       string
}

// Projection is one attendee-specific local view of an event.
type Projection struct {
	EventID        string
	AttendeeID     string
	Zone           string
	UTC            time.Time
	LocalTime      time.Time
	LocalText      string
	OffsetSeconds  int
	Disambiguation string
	RuleSetVersion int
	Version        int
	Valid          bool
}

// OffsetExplanation explains the offset and disambiguation of one projection.
type OffsetExplanation struct {
	EventID        string
	AttendeeID     string
	Zone           string
	OffsetSeconds  int
	Disambiguation string
	LocalText      string
}

// CalendarZoneProjectionLedger stores events with absolute start times and
// projects them into attendee zones using the ruleset version pinned at event
// creation.
type CalendarZoneProjectionLedger struct {
	mu       sync.RWMutex
	events   map[string]*eventRecord
	ruleSets map[string]int
}

type eventRecord struct {
	event         Event
	attendeeOrder []*attendeeRecord
	attendeeIndex map[string]*attendeeRecord
}

type attendeeRecord struct {
	attendee   Attendee
	version    int
	projection *Projection
}

// NewCalendarZoneProjectionLedger creates an empty projection ledger.
func NewCalendarZoneProjectionLedger() *CalendarZoneProjectionLedger {
	return &CalendarZoneProjectionLedger{
		events:   map[string]*eventRecord{},
		ruleSets: map[string]int{},
	}
}

func loadZone(zone string) (*time.Location, error) {
	if zone == "" {
		return nil, ErrInvalidZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, ErrInvalidZone
	}
	return loc, nil
}

func (l *CalendarZoneProjectionLedger) currentRuleSet(zone string) int {
	if v, ok := l.ruleSets[zone]; ok {
		return v
	}
	return 1
}

// CreateEvent creates one event and pins the current ruleset version of its
// organizer zone.
func (l *CalendarZoneProjectionLedger) CreateEvent(eventID string, startUTC time.Time, organizerZone string) (Event, error) {
	if eventID == "" || startUTC.IsZero() {
		return Event{}, ErrInvalidEvent
	}
	if _, err := loadZone(organizerZone); err != nil {
		return Event{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.events[eventID]; ok {
		return Event{}, ErrEventExists
	}
	event := Event{
		EventID:        eventID,
		StartUTC:       startUTC.UTC(),
		OrganizerZone:  organizerZone,
		RuleSetVersion: l.currentRuleSet(organizerZone),
		State:          EventConfirmed,
	}
	l.events[eventID] = &eventRecord{
		event:         event,
		attendeeIndex: map[string]*attendeeRecord{},
	}
	return event, nil
}

// AddAttendee adds one attendee with a display zone to an event.
func (l *CalendarZoneProjectionLedger) AddAttendee(eventID, attendeeID, zone string) (Attendee, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.events[eventID]
	if !ok {
		return Attendee{}, ErrEventNotFound
	}
	if rec.event.State == EventCancelled {
		return Attendee{}, ErrEventCancelled
	}
	if attendeeID == "" {
		return Attendee{}, ErrInvalidAttendee
	}
	if _, err := loadZone(zone); err != nil {
		return Attendee{}, err
	}
	if _, ok := rec.attendeeIndex[attendeeID]; ok {
		return Attendee{}, ErrAttendeeExists
	}
	attendee := Attendee{EventID: eventID, AttendeeID: attendeeID, Zone: zone}
	atRec := &attendeeRecord{attendee: attendee}
	rec.attendeeOrder = append(rec.attendeeOrder, atRec)
	rec.attendeeIndex[attendeeID] = atRec
	return attendee, nil
}

// ChangeAttendeeZone changes the display zone of one attendee.
func (l *CalendarZoneProjectionLedger) ChangeAttendeeZone(eventID, attendeeID, zone string) (Attendee, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.events[eventID]
	if !ok {
		return Attendee{}, ErrEventNotFound
	}
	if rec.event.State == EventCancelled {
		return Attendee{}, ErrEventCancelled
	}
	atRec, ok := rec.attendeeIndex[attendeeID]
	if !ok {
		return Attendee{}, ErrAttendeeNotFound
	}
	if _, err := loadZone(zone); err != nil {
		return Attendee{}, err
	}
	atRec.attendee.Zone = zone
	return atRec.attendee, nil
}

// PinRuleSet advances the current ruleset version of one zone.
func (l *CalendarZoneProjectionLedger) PinRuleSet(zone string, version int) error {
	if _, err := loadZone(zone); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if version <= l.currentRuleSet(zone) {
		return ErrInvalidRuleSet
	}
	l.ruleSets[zone] = version
	return nil
}

func offsetAt(t time.Time, loc *time.Location) int {
	_, off := t.In(loc).Zone()
	return off
}

// findTransition locates the instant in (lo, hi] at which the zone offset
// changes, assuming offsetAt(lo) != offsetAt(hi).
func findTransition(lo, hi time.Time, loc *time.Location) time.Time {
	target := offsetAt(lo, loc)
	for hi.Sub(lo) > time.Second {
		mid := lo.Add(hi.Sub(lo) / 2)
		if offsetAt(mid, loc) == target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}

// classifyLocal converts an absolute UTC instant into the local wall clock of
// loc, resolving DST gaps (shifted forward by the gap) and ambiguous wall
// clocks (earlier offset wins).
func classifyLocal(t time.Time, loc *time.Location) (time.Time, int, string) {
	local := t.In(loc)
	off := offsetAt(t, loc)

	// Spring-forward gap: a transition within the last 3 hours that increased
	// the offset, with t still inside the skipped interval.
	if before := offsetAt(t.Add(-3*time.Hour), loc); before != off {
		tau := findTransition(t.Add(-3*time.Hour), t, loc)
		prevOff := offsetAt(tau.Add(-time.Second), loc)
		nextOff := offsetAt(tau, loc)
		if nextOff > prevOff && t.Before(tau.Add(time.Duration(nextOff-prevOff)*time.Second)) {
			return local, nextOff, DisambiguationGapForward
		}
	}

	// Fall-back ambiguity: a transition within +/-3 hours that decreased the
	// offset, with the wall clock of t occurring twice.
	if offsetAt(t.Add(-3*time.Hour), loc) != offsetAt(t.Add(3*time.Hour), loc) {
		lo, hi := t.Add(-3*time.Hour), t.Add(3*time.Hour)
		if offsetAt(lo, loc) == offsetAt(t, loc) {
			lo = t
		} else {
			hi = t
		}
		tau := findTransition(lo, hi, loc)
		prevOff := offsetAt(tau.Add(-time.Second), loc)
		nextOff := offsetAt(tau, loc)
		if nextOff < prevOff {
			wallAsUTC := t.Add(time.Duration(off) * time.Second)
			if !wallAsUTC.Before(tau.Add(time.Duration(nextOff)*time.Second)) &&
				wallAsUTC.Before(tau.Add(time.Duration(prevOff)*time.Second)) {
				earlier := wallAsUTC.Add(-time.Duration(prevOff) * time.Second).In(loc)
				return earlier, prevOff, DisambiguationAmbiguousEarlier
			}
		}
	}

	return local, off, DisambiguationNormal
}

func buildProjection(rec *eventRecord, atRec *attendeeRecord, version int) Projection {
	loc, _ := loadZone(atRec.attendee.Zone)
	local, off, code := classifyLocal(rec.event.StartUTC, loc)
	return Projection{
		EventID:        rec.event.EventID,
		AttendeeID:     atRec.attendee.AttendeeID,
		Zone:           atRec.attendee.Zone,
		UTC:            rec.event.StartUTC,
		LocalTime:      local,
		LocalText:      local.Format(time.RFC3339),
		OffsetSeconds:  off,
		Disambiguation: code,
		RuleSetVersion: rec.event.RuleSetVersion,
		Version:        version,
		Valid:          true,
	}
}

// projectionFor returns the cached projection when it still matches the
// attendee zone and the event's pinned ruleset version, otherwise it builds
// and stores a fresh one. Callers must hold l.mu.
func projectionFor(rec *eventRecord, atRec *attendeeRecord) Projection {
	if p := atRec.projection; p != nil &&
		p.Valid &&
		p.Zone == atRec.attendee.Zone &&
		p.RuleSetVersion == rec.event.RuleSetVersion {
		return *p
	}
	atRec.version++
	if atRec.version == 0 {
		atRec.version = 1
	}
	p := buildProjection(rec, atRec, atRec.version)
	atRec.projection = &p
	return p
}

// ProjectLocal returns the idempotent local projection of one attendee.
func (l *CalendarZoneProjectionLedger) ProjectLocal(eventID, attendeeID string) (Projection, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.events[eventID]
	if !ok {
		return Projection{}, ErrEventNotFound
	}
	if rec.event.State == EventCancelled {
		return Projection{}, ErrEventCancelled
	}
	atRec, ok := rec.attendeeIndex[attendeeID]
	if !ok {
		return Projection{}, ErrAttendeeNotFound
	}
	return projectionFor(rec, atRec), nil
}

// RepinRuleSet explicitly rebuilds all projections of an event on a newer
// ruleset version.
func (l *CalendarZoneProjectionLedger) RepinRuleSet(eventID string, version int) ([]Projection, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.events[eventID]
	if !ok {
		return nil, ErrEventNotFound
	}
	if rec.event.State == EventCancelled {
		return nil, ErrEventCancelled
	}
	if version > l.currentRuleSet(rec.event.OrganizerZone) {
		return nil, ErrUnknownRuleSet
	}
	if version <= rec.event.RuleSetVersion {
		return nil, ErrInvalidRuleSet
	}
	rec.event.RuleSetVersion = version
	projections := make([]Projection, 0, len(rec.attendeeOrder))
	for _, atRec := range rec.attendeeOrder {
		if atRec.projection != nil {
			atRec.projection.Valid = false
		}
		atRec.version++
		p := buildProjection(rec, atRec, atRec.version)
		atRec.projection = &p
		projections = append(projections, p)
	}
	return projections, nil
}

// ExplainOffset explains the offset and disambiguation code of one
// projection.
func (l *CalendarZoneProjectionLedger) ExplainOffset(eventID, attendeeID string) (OffsetExplanation, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.events[eventID]
	if !ok {
		return OffsetExplanation{}, ErrEventNotFound
	}
	atRec, ok := rec.attendeeIndex[attendeeID]
	if !ok {
		return OffsetExplanation{}, ErrAttendeeNotFound
	}
	var p Projection
	if atRec.projection != nil && atRec.projection.Valid &&
		atRec.projection.Zone == atRec.attendee.Zone &&
		atRec.projection.RuleSetVersion == rec.event.RuleSetVersion {
		p = *atRec.projection
	} else {
		version := atRec.version
		if version == 0 {
			version = 1
		}
		p = buildProjection(rec, atRec, version)
	}
	return OffsetExplanation{
		EventID:        eventID,
		AttendeeID:     attendeeID,
		Zone:           p.Zone,
		OffsetSeconds:  p.OffsetSeconds,
		Disambiguation: p.Disambiguation,
		LocalText:      p.LocalText,
	}, nil
}

// QueryDayWindow returns the projections of an event whose start falls inside
// the given UTC window.
func (l *CalendarZoneProjectionLedger) QueryDayWindow(eventID string, fromUTC, toUTC time.Time) ([]Projection, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.events[eventID]
	if !ok {
		return nil, ErrEventNotFound
	}
	if fromUTC.After(toUTC) {
		return nil, ErrInvalidWindow
	}
	if rec.event.StartUTC.Before(fromUTC) || rec.event.StartUTC.After(toUTC) {
		return nil, nil
	}
	projections := make([]Projection, 0, len(rec.attendeeOrder))
	for _, atRec := range rec.attendeeOrder {
		if rec.event.State == EventCancelled {
			if atRec.projection != nil && atRec.projection.Valid {
				projections = append(projections, *atRec.projection)
			}
			continue
		}
		projections = append(projections, projectionFor(rec, atRec))
	}
	return projections, nil
}

// ListProjections lists the current valid projections of an event.
func (l *CalendarZoneProjectionLedger) ListProjections(eventID string) []Projection {
	l.mu.RLock()
	defer l.mu.RUnlock()
	rec, ok := l.events[eventID]
	if !ok {
		return nil
	}
	var projections []Projection
	for _, atRec := range rec.attendeeOrder {
		if atRec.projection != nil && atRec.projection.Valid {
			projections = append(projections, *atRec.projection)
		}
	}
	return projections
}

// CancelEvent cancels one event and blocks any later projection work.
func (l *CalendarZoneProjectionLedger) CancelEvent(eventID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.events[eventID]
	if !ok {
		return ErrEventNotFound
	}
	if rec.event.State == EventCancelled {
		return ErrEventCancelled
	}
	rec.event.State = EventCancelled
	return nil
}
