package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBoundary  = errors.New("day boundary hour must be between 0 and 23")
	ErrInvalidDate      = errors.New("date must use the 2006-01-02 layout")
	ErrInvalidRange     = errors.New("date range is inverted")
	ErrInvalidEvent     = errors.New("event id and calendar id must not be empty")
	ErrEventExists      = errors.New("event already exists")
	ErrEventNotFound    = errors.New("event not found")
	ErrInvalidTime      = errors.New("timed event must stay inside one day")
	ErrCapacityExceeded = errors.New("all-day coverage index reached its capacity")
)

// AllDayEvent is one event expressed with inclusive start and end dates.
type AllDayEvent struct {
	ID           string
	CalendarID   string
	StartDate    string
	EndDate      string
	State        string
	BoundaryHour int
}

// DayFragment is one calendar-day piece of an all-day event.
type DayFragment struct {
	EventID      string
	CalendarID   string
	Date         string
	BoundaryHour int
	Active       bool
}

// TimedEvent is one event with a start and end minute inside one date.
type TimedEvent struct {
	ID         string
	CalendarID string
	Date       string
	StartMin   int
	EndMin     int
}

// DayView is the ordered single-day view of one calendar.
type DayView struct {
	CalendarID  string
	Date        string
	DisplayTZ   string
	AllDay      []DayFragment
	Timed       []TimedEvent
	AllDayCount int
	Order       []string
}

// OwnershipNote explains how one fragment got its date ownership.
type OwnershipNote struct {
	EventID      string
	Date         string
	BoundaryHour int
	Active       bool
	Reason       string
}

// CalendarAllDayCoverageIndex owns all-day events, their day fragments and the
// calendar day boundary.
type CalendarAllDayCoverageIndex struct {
}

// NewCalendarAllDayCoverageIndex builds an index with the given day boundary
// hour.
func NewCalendarAllDayCoverageIndex(boundaryHour int) (*CalendarAllDayCoverageIndex, error) {
	return nil, errNotImplemented
}

// CreateAllDay registers one all-day event and cuts it into day fragments.
func (i *CalendarAllDayCoverageIndex) CreateAllDay(id, calendarID, startDate, endDate string) (AllDayEvent, error) {
	return AllDayEvent{}, errNotImplemented
}

// SplitAcrossDays returns the day fragments of one all-day event.
func (i *CalendarAllDayCoverageIndex) SplitAcrossDays(eventID string) ([]DayFragment, error) {
	return nil, errNotImplemented
}

// ListDayCoverage lists the active all-day fragments of one calendar day.
func (i *CalendarAllDayCoverageIndex) ListDayCoverage(calendarID, date string) []DayFragment {
	return nil
}

// QueryDay builds the single-day view with all-day fragments before timed
// events.
func (i *CalendarAllDayCoverageIndex) QueryDay(calendarID, date, displayTZ string) (DayView, error) {
	return DayView{}, errNotImplemented
}

// CountCoverage counts active fragment-days inside a date range.
func (i *CalendarAllDayCoverageIndex) CountCoverage(calendarID, fromDate, toDate string) (int, error) {
	return 0, errNotImplemented
}

// CancelAllDay cancels one all-day event and invalidates all of its fragments.
func (i *CalendarAllDayCoverageIndex) CancelAllDay(eventID string) (int, error) {
	return 0, errNotImplemented
}

// ChangeDayBoundary moves the calendar day boundary for later fragments.
func (i *CalendarAllDayCoverageIndex) ChangeDayBoundary(hour int) error {
	return errNotImplemented
}

// ExplainDateOwnership explains the date ownership of every fragment.
func (i *CalendarAllDayCoverageIndex) ExplainDateOwnership(eventID string) ([]OwnershipNote, error) {
	return nil, errNotImplemented
}

// CreateTimed registers one timed event inside a single date.
func (i *CalendarAllDayCoverageIndex) CreateTimed(id, calendarID, date string, startMin, endMin int) (TimedEvent, error) {
	return TimedEvent{}, errNotImplemented
}

// FragmentCount reports how many fragments an all-day event has.
func (i *CalendarAllDayCoverageIndex) FragmentCount(eventID string) int {
	return 0
}

// ActiveFragmentCount reports how many fragments of an all-day event are still
// active.
func (i *CalendarAllDayCoverageIndex) ActiveFragmentCount(eventID string) int {
	return 0
}

// EventState returns one all-day event.
func (i *CalendarAllDayCoverageIndex) EventState(eventID string) (AllDayEvent, error) {
	return AllDayEvent{}, errNotImplemented
}
