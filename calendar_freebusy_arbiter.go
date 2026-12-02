package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Visibility levels a viewer may hold on a calendar.
const (
	VisibilityBusyOnly = "busy_only"
	VisibilityDetail   = "detail"
)

// Occupancy states of an event.
const (
	EventTentative = "tentative"
	EventConfirmed = "confirmed"
	EventReleased  = "released"
)

// Field names returned by ListVisibleFields.
const (
	FieldStart     = "start"
	FieldEnd       = "end"
	FieldStatus    = "status"
	FieldTitle     = "title"
	FieldAttendees = "attendees"
)

// Errors returned by CalendarFreeBusyArbiter.
var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrInvalidRange      = errors.New("invalid time range")
	ErrUnknownVisibility = errors.New("unknown visibility level")
	ErrDuplicateEvent    = errors.New("duplicate event")
	ErrUnknownEvent      = errors.New("unknown event")
	ErrOverlap           = errors.New("overlapping busy interval")
	ErrNotTentative      = errors.New("event is not tentative")
	ErrNotBusy           = errors.New("event is not busy")
	ErrWatermarkStale    = errors.New("calendar watermark is behind, retry the query")
	ErrWatermarkAhead    = errors.New("calendar watermark is ahead of the calendar")
)

// Event is one calendar occupancy. Times are minutes since the epoch and the
// interval is half open: [Start, End).
type Event struct {
	ID        string
	Calendar  string
	Title     string
	Attendees []string
	Start     int64
	End       int64
	Status    string
}

// BusyBlock is one busy interval as returned to a viewer.
type BusyBlock struct {
	EventID   string
	Start     int64
	End       int64
	Status    string
	Title     string
	Attendees []string
}

// FreeBusyResult is the answer of one free/busy query.
type FreeBusyResult struct {
	CalendarID string
	Watermark  int64
	Blocks     []BusyBlock
	Fields     []string
}

type calendarState struct {
	watermark  int64
	events     map[string]*Event
	visibility map[string]string
}

type busySnapshot struct {
	Version   int     `json:"version"`
	Watermark int64   `json:"watermark"`
	Events    []Event `json:"events"`
}

// CalendarFreeBusyArbiter answers free/busy queries and enforces visibility and
// watermark rules.
type CalendarFreeBusyArbiter struct {
	mu        sync.Mutex
	calendars map[string]*calendarState
}

// NewCalendarFreeBusyArbiter creates an empty arbiter.
func NewCalendarFreeBusyArbiter() *CalendarFreeBusyArbiter {
	return &CalendarFreeBusyArbiter{
		calendars: make(map[string]*calendarState),
	}
}

func visibleFieldsForLevel(level string) []string {
	if level == VisibilityDetail {
		return []string{FieldStart, FieldEnd, FieldStatus, FieldTitle, FieldAttendees}
	}
	return []string{FieldStart, FieldEnd, FieldStatus}
}

func cloneStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneEvent(event *Event) Event {
	cloned := *event
	cloned.Attendees = cloneStringSlice(event.Attendees)
	return cloned
}

func validateHalfOpenRange(start, end int64) error {
	if start >= end {
		return ErrInvalidRange
	}
	return nil
}

// intervalsOverlap reports whether [start, end) intersects
// [otherStart, otherEnd). Touching endpoints do not overlap.
func intervalsOverlap(start, end, otherStart, otherEnd int64) bool {
	return start < otherEnd && otherStart < end
}

func isBusyStatus(status string) bool {
	return status == EventTentative || status == EventConfirmed
}

func sortBusyBlocks(blocks []BusyBlock) {
	sort.Slice(blocks, func(i, j int) bool {
		if blocks[i].Start != blocks[j].Start {
			return blocks[i].Start < blocks[j].Start
		}
		if blocks[i].End != blocks[j].End {
			return blocks[i].End < blocks[j].End
		}
		return blocks[i].EventID < blocks[j].EventID
	})
}

func sortEvents(events []Event) {
	sort.Slice(events, func(i, j int) bool {
		if events[i].Start != events[j].Start {
			return events[i].Start < events[j].Start
		}
		if events[i].End != events[j].End {
			return events[i].End < events[j].End
		}
		return events[i].ID < events[j].ID
	})
}

func (c *CalendarFreeBusyArbiter) calendarLocked(calendarID string) *calendarState {
	if c.calendars == nil {
		c.calendars = make(map[string]*calendarState)
	}
	calendar, ok := c.calendars[calendarID]
	if !ok {
		calendar = &calendarState{
			events:     make(map[string]*Event),
			visibility: make(map[string]string),
		}
		c.calendars[calendarID] = calendar
	}
	return calendar
}

func (calendar *calendarState) visibleFieldsLocked(viewer string) []string {
	level := VisibilityBusyOnly
	if calendar.visibility != nil {
		if configured, ok := calendar.visibility[viewer]; ok {
			level = configured
		}
	}
	return visibleFieldsForLevel(level)
}

func (calendar *calendarState) hasOverlapLocked(start, end int64) bool {
	for _, event := range calendar.events {
		if !isBusyStatus(event.Status) {
			continue
		}
		if intervalsOverlap(start, end, event.Start, event.End) {
			return true
		}
	}
	return false
}

func busyBlockFromEvent(event *Event, fields []string) BusyBlock {
	block := BusyBlock{
		EventID: event.ID,
		Start:   event.Start,
		End:     event.End,
		Status:  event.Status,
	}
	for _, field := range fields {
		switch field {
		case FieldTitle:
			block.Title = event.Title
		case FieldAttendees:
			block.Attendees = cloneStringSlice(event.Attendees)
		}
	}
	return block
}

// SetVisibility sets the visibility level a viewer holds on a calendar.
func (c *CalendarFreeBusyArbiter) SetVisibility(viewer, calendarID, level string) error {
	if viewer == "" || calendarID == "" {
		return ErrInvalidArgument
	}
	if level != VisibilityBusyOnly && level != VisibilityDetail {
		return ErrUnknownVisibility
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar := c.calendarLocked(calendarID)
	if calendar.visibility == nil {
		calendar.visibility = make(map[string]string)
	}
	calendar.visibility[viewer] = level
	return nil
}

// ReserveTentative adds a tentative busy event.
func (c *CalendarFreeBusyArbiter) ReserveTentative(calendarID, eventID, title string, start, end int64, attendees []string) error {
	if calendarID == "" || eventID == "" {
		return ErrInvalidArgument
	}
	if err := validateHalfOpenRange(start, end); err != nil {
		return err
	}

	attendeesCopy := cloneStringSlice(attendees)

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar := c.calendarLocked(calendarID)
	if _, exists := calendar.events[eventID]; exists {
		return ErrDuplicateEvent
	}
	if calendar.hasOverlapLocked(start, end) {
		return ErrOverlap
	}

	calendar.events[eventID] = &Event{
		ID:        eventID,
		Calendar:  calendarID,
		Title:     title,
		Attendees: attendeesCopy,
		Start:     start,
		End:       end,
		Status:    EventTentative,
	}
	calendar.watermark++
	return nil
}

// ConfirmEvent turns a tentative event into a confirmed one.
func (c *CalendarFreeBusyArbiter) ConfirmEvent(calendarID, eventID string) (Event, error) {
	if calendarID == "" || eventID == "" {
		return Event{}, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar, ok := c.calendars[calendarID]
	if !ok {
		return Event{}, ErrUnknownEvent
	}
	event, ok := calendar.events[eventID]
	if !ok {
		return Event{}, ErrUnknownEvent
	}
	if event.Status != EventTentative {
		return Event{}, ErrNotTentative
	}

	event.Status = EventConfirmed
	calendar.watermark++
	return cloneEvent(event), nil
}

// ReleaseEvent releases a busy event.
func (c *CalendarFreeBusyArbiter) ReleaseEvent(calendarID, eventID string) error {
	if calendarID == "" || eventID == "" {
		return ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar, ok := c.calendars[calendarID]
	if !ok {
		return ErrUnknownEvent
	}
	event, ok := calendar.events[eventID]
	if !ok {
		return ErrUnknownEvent
	}
	if event.Status == EventReleased || !isBusyStatus(event.Status) {
		return ErrNotBusy
	}

	event.Status = EventReleased
	calendar.watermark++
	return nil
}

// CheckConflict reports the busy events overlapping a half open interval.
func (c *CalendarFreeBusyArbiter) CheckConflict(calendarID string, start, end int64) ([]Event, error) {
	if calendarID == "" {
		return nil, ErrInvalidArgument
	}
	if err := validateHalfOpenRange(start, end); err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar, ok := c.calendars[calendarID]
	if !ok {
		return []Event{}, nil
	}

	conflicts := make([]Event, 0)
	for _, event := range calendar.events {
		if !isBusyStatus(event.Status) {
			continue
		}
		if intervalsOverlap(start, end, event.Start, event.End) {
			conflicts = append(conflicts, cloneEvent(event))
		}
	}
	sortEvents(conflicts)
	return conflicts, nil
}

// QueryFreeBusy answers the busy blocks of a range at a given calendar watermark.
func (c *CalendarFreeBusyArbiter) QueryFreeBusy(viewer, calendarID string, from, to int64, watermark int64) (FreeBusyResult, error) {
	if calendarID == "" {
		return FreeBusyResult{}, ErrInvalidArgument
	}
	if err := validateHalfOpenRange(from, to); err != nil {
		return FreeBusyResult{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	currentWatermark := int64(0)
	var calendar *calendarState
	if existing, ok := c.calendars[calendarID]; ok {
		calendar = existing
		currentWatermark = calendar.watermark
	}

	if watermark < currentWatermark {
		return FreeBusyResult{}, ErrWatermarkStale
	}
	if watermark > currentWatermark {
		return FreeBusyResult{}, ErrWatermarkAhead
	}

	fields := visibleFieldsForLevel(VisibilityBusyOnly)
	blocks := make([]BusyBlock, 0)
	if calendar != nil {
		fields = calendar.visibleFieldsLocked(viewer)
		for _, event := range calendar.events {
			if !isBusyStatus(event.Status) {
				continue
			}
			if !intervalsOverlap(from, to, event.Start, event.End) {
				continue
			}
			blocks = append(blocks, busyBlockFromEvent(event, fields))
		}
		sortBusyBlocks(blocks)
	}

	return FreeBusyResult{
		CalendarID: calendarID,
		Watermark:  currentWatermark,
		Blocks:     blocks,
		Fields:     append([]string(nil), fields...),
	}, nil
}

// AdvanceWatermark moves the calendar watermark forward and returns the new value.
func (c *CalendarFreeBusyArbiter) AdvanceWatermark(calendarID string) int64 {
	if calendarID == "" {
		return 0
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar := c.calendarLocked(calendarID)
	calendar.watermark++
	return calendar.watermark
}

// Watermark returns the current watermark of a calendar.
func (c *CalendarFreeBusyArbiter) Watermark(calendarID string) int64 {
	if calendarID == "" {
		return 0
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar, ok := c.calendars[calendarID]
	if !ok {
		return 0
	}
	return calendar.watermark
}

// ExplainBlock returns the full internal block of an event.
func (c *CalendarFreeBusyArbiter) ExplainBlock(calendarID, eventID string) (BusyBlock, error) {
	if calendarID == "" || eventID == "" {
		return BusyBlock{}, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar, ok := c.calendars[calendarID]
	if !ok {
		return BusyBlock{}, ErrUnknownEvent
	}
	event, ok := calendar.events[eventID]
	if !ok {
		return BusyBlock{}, ErrUnknownEvent
	}

	return BusyBlock{
		EventID:   event.ID,
		Start:     event.Start,
		End:       event.End,
		Status:    event.Status,
		Title:     event.Title,
		Attendees: cloneStringSlice(event.Attendees),
	}, nil
}

// SnapshotBusy serialises the events and the watermark of a calendar.
func (c *CalendarFreeBusyArbiter) SnapshotBusy(calendarID string) ([]byte, error) {
	if calendarID == "" {
		return nil, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar := c.calendarLocked(calendarID)
	events := make([]Event, 0, len(calendar.events))
	for _, event := range calendar.events {
		events = append(events, cloneEvent(event))
	}
	sortEvents(events)

	snapshot := busySnapshot{
		Version:   1,
		Watermark: calendar.watermark,
		Events:    events,
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("marshal calendar busy snapshot: %w", err)
	}
	return data, nil
}

// RestoreBusy rebuilds the events and the watermark of a calendar from a snapshot.
func (c *CalendarFreeBusyArbiter) RestoreBusy(calendarID string, data []byte) error {
	if calendarID == "" {
		return ErrInvalidArgument
	}

	var snapshot busySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: invalid busy snapshot: %v", ErrInvalidArgument, err)
	}
	if snapshot.Version != 1 || snapshot.Watermark < 0 {
		return fmt.Errorf("%w: unsupported busy snapshot", ErrInvalidArgument)
	}

	restoredEvents := make(map[string]*Event, len(snapshot.Events))
	for index := range snapshot.Events {
		event := snapshot.Events[index]
		validStatus := isBusyStatus(event.Status) || event.Status == EventReleased
		if event.ID == "" || event.Start >= event.End || !validStatus {
			return fmt.Errorf("%w: invalid event in busy snapshot", ErrInvalidArgument)
		}
		if _, duplicate := restoredEvents[event.ID]; duplicate {
			return fmt.Errorf("%w: duplicate event in busy snapshot", ErrDuplicateEvent)
		}

		event.Calendar = calendarID
		event.Attendees = cloneStringSlice(event.Attendees)
		restoredEvents[event.ID] = &event
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	calendar := c.calendarLocked(calendarID)
	calendar.events = restoredEvents
	calendar.watermark = snapshot.Watermark
	return nil
}

// ListVisibleFields returns the block fields a viewer may see on a calendar.
func (c *CalendarFreeBusyArbiter) ListVisibleFields(viewer, calendarID string) ([]string, error) {
	if calendarID == "" {
		return nil, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	level := VisibilityBusyOnly
	if calendar, ok := c.calendars[calendarID]; ok && calendar.visibility != nil {
		if configured, exists := calendar.visibility[viewer]; exists {
			level = configured
		}
	}
	return visibleFieldsForLevel(level), nil
}
