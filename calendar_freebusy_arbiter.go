package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// CalendarFreeBusyArbiter answers free/busy queries and enforces visibility and
// watermark rules.
type CalendarFreeBusyArbiter struct {
	mu sync.Mutex
}

// NewCalendarFreeBusyArbiter creates an empty arbiter.
func NewCalendarFreeBusyArbiter() *CalendarFreeBusyArbiter {
	return &CalendarFreeBusyArbiter{}
}

// SetVisibility sets the visibility level a viewer holds on a calendar.
func (c *CalendarFreeBusyArbiter) SetVisibility(viewer, calendarID, level string) error {
	return errNotImplemented
}

// ReserveTentative adds a tentative busy event.
func (c *CalendarFreeBusyArbiter) ReserveTentative(calendarID, eventID, title string, start, end int64, attendees []string) error {
	return errNotImplemented
}

// ConfirmEvent turns a tentative event into a confirmed one.
func (c *CalendarFreeBusyArbiter) ConfirmEvent(calendarID, eventID string) (Event, error) {
	return Event{}, errNotImplemented
}

// ReleaseEvent releases a busy event.
func (c *CalendarFreeBusyArbiter) ReleaseEvent(calendarID, eventID string) error {
	return errNotImplemented
}

// CheckConflict reports the busy events overlapping a half open interval.
func (c *CalendarFreeBusyArbiter) CheckConflict(calendarID string, start, end int64) ([]Event, error) {
	return nil, errNotImplemented
}

// QueryFreeBusy answers the busy blocks of a range at a given calendar watermark.
func (c *CalendarFreeBusyArbiter) QueryFreeBusy(viewer, calendarID string, from, to int64, watermark int64) (FreeBusyResult, error) {
	return FreeBusyResult{}, errNotImplemented
}

// AdvanceWatermark moves the calendar watermark forward and returns the new value.
func (c *CalendarFreeBusyArbiter) AdvanceWatermark(calendarID string) int64 {
	return 0
}

// Watermark returns the current watermark of a calendar.
func (c *CalendarFreeBusyArbiter) Watermark(calendarID string) int64 {
	return 0
}

// ExplainBlock returns the full internal block of an event.
func (c *CalendarFreeBusyArbiter) ExplainBlock(calendarID, eventID string) (BusyBlock, error) {
	return BusyBlock{}, errNotImplemented
}

// SnapshotBusy serialises the events and the watermark of a calendar.
func (c *CalendarFreeBusyArbiter) SnapshotBusy(calendarID string) ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreBusy rebuilds the events and the watermark of a calendar from a snapshot.
func (c *CalendarFreeBusyArbiter) RestoreBusy(calendarID string, data []byte) error {
	return errNotImplemented
}

// ListVisibleFields returns the block fields a viewer may see on a calendar.
func (c *CalendarFreeBusyArbiter) ListVisibleFields(viewer, calendarID string) ([]string, error) {
	return nil, errNotImplemented
}
