package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidBoundary  = errors.New("day boundary hour must be between 0 and 23")
	ErrInvalidDate      = errors.New("date must use the 2006-01-02 layout")
	ErrInvalidRange     = errors.New("date range is inverted")
	ErrInvalidEvent     = errors.New("event id and calendar id must not be empty")
	ErrEventExists      = errors.New("event already exists")
	ErrEventNotFound    = errors.New("event not found")
	ErrInvalidTime      = errors.New("timed event must stay inside one day")
	ErrCapacityExceeded = errors.New("all-day coverage index reached its capacity")
)

const (
	dateLayout         = "2006-01-02"
	maxAllDayEvents    = 512
	maxAllDayFragments = 2048
	minutesPerDay      = 24 * 60
	secondsPerDay      = 24 * 60 * 60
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
	mu            sync.RWMutex
	boundaryHour  int
	events        map[string]*AllDayEvent
	fragments     map[string][]*DayFragment
	fragmentCount int
	timed         []*TimedEvent
}

// NewCalendarAllDayCoverageIndex builds an index with the given day boundary
// hour.
func NewCalendarAllDayCoverageIndex(boundaryHour int) (*CalendarAllDayCoverageIndex, error) {
	if boundaryHour < 0 || boundaryHour > 23 {
		return nil, ErrInvalidBoundary
	}
	return &CalendarAllDayCoverageIndex{
		boundaryHour: boundaryHour,
		events:       make(map[string]*AllDayEvent),
		fragments:    make(map[string][]*DayFragment),
	}, nil
}

// CreateAllDay registers one all-day event and cuts it into day fragments.
func (i *CalendarAllDayCoverageIndex) CreateAllDay(id, calendarID, startDate, endDate string) (AllDayEvent, error) {
	if id == "" || calendarID == "" {
		return AllDayEvent{}, ErrInvalidEvent
	}

	start, err := parseDate(startDate)
	if err != nil {
		return AllDayEvent{}, err
	}
	end, err := parseDate(endDate)
	if err != nil {
		return AllDayEvent{}, err
	}
	if end.Before(start) {
		return AllDayEvent{}, ErrInvalidRange
	}

	fragmentDays := inclusiveDays(start, end)

	i.mu.Lock()
	defer i.mu.Unlock()

	if _, exists := i.events[id]; exists {
		return AllDayEvent{}, ErrEventExists
	}
	if len(i.events) >= maxAllDayEvents ||
		i.fragmentCount > maxAllDayFragments-fragmentDays {
		return AllDayEvent{}, ErrCapacityExceeded
	}

	event := &AllDayEvent{
		ID:           id,
		CalendarID:   calendarID,
		StartDate:    startDate,
		EndDate:      endDate,
		State:        "active",
		BoundaryHour: i.boundaryHour,
	}
	fragments := make([]*DayFragment, 0, fragmentDays)
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		fragments = append(fragments, &DayFragment{
			EventID:      id,
			CalendarID:   calendarID,
			Date:         day.Format(dateLayout),
			BoundaryHour: i.boundaryHour,
			Active:       true,
		})
	}

	i.events[id] = event
	i.fragments[id] = fragments
	i.fragmentCount += len(fragments)
	return *event, nil
}

// SplitAcrossDays returns the day fragments of one all-day event.
func (i *CalendarAllDayCoverageIndex) SplitAcrossDays(eventID string) ([]DayFragment, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	fragments, exists := i.fragments[eventID]
	if !exists {
		return nil, ErrEventNotFound
	}
	return copyFragments(fragments), nil
}

// ListDayCoverage lists the active all-day fragments of one calendar day.
func (i *CalendarAllDayCoverageIndex) ListDayCoverage(calendarID, date string) []DayFragment {
	if _, err := parseDate(date); err != nil {
		return []DayFragment{}
	}

	i.mu.RLock()
	defer i.mu.RUnlock()

	var result []DayFragment
	for _, fragments := range i.fragments {
		for _, fragment := range fragments {
			if fragment.Active && fragment.CalendarID == calendarID && fragment.Date == date {
				result = append(result, *fragment)
			}
		}
	}
	sortFragments(result)
	if result == nil {
		return []DayFragment{}
	}
	return result
}

// QueryDay builds the single-day view with all-day fragments before timed
// events.
func (i *CalendarAllDayCoverageIndex) QueryDay(calendarID, date, displayTZ string) (DayView, error) {
	if _, err := parseDate(date); err != nil {
		return DayView{}, err
	}

	i.mu.RLock()
	defer i.mu.RUnlock()

	view := DayView{
		CalendarID: calendarID,
		Date:       date,
		DisplayTZ:  displayTZ,
	}
	for _, fragments := range i.fragments {
		for _, fragment := range fragments {
			if fragment.Active && fragment.CalendarID == calendarID && fragment.Date == date {
				view.AllDay = append(view.AllDay, *fragment)
			}
		}
	}
	sortFragments(view.AllDay)
	view.AllDayCount = len(view.AllDay)

	for _, event := range i.timed {
		if event.CalendarID == calendarID && event.Date == date {
			view.Timed = append(view.Timed, *event)
		}
	}
	sort.SliceStable(view.Timed, func(a, b int) bool {
		if view.Timed[a].StartMin != view.Timed[b].StartMin {
			return view.Timed[a].StartMin < view.Timed[b].StartMin
		}
		return view.Timed[a].ID < view.Timed[b].ID
	})

	view.Order = make([]string, 0, len(view.AllDay)+len(view.Timed))
	for _, fragment := range view.AllDay {
		view.Order = append(view.Order, fragment.EventID)
	}
	for _, event := range view.Timed {
		view.Order = append(view.Order, event.ID)
	}
	return view, nil
}

// CountCoverage counts active fragment-days inside a date range.
func (i *CalendarAllDayCoverageIndex) CountCoverage(calendarID, fromDate, toDate string) (int, error) {
	from, err := parseDate(fromDate)
	if err != nil {
		return 0, err
	}
	to, err := parseDate(toDate)
	if err != nil {
		return 0, err
	}
	if to.Before(from) {
		return 0, ErrInvalidRange
	}

	i.mu.RLock()
	defer i.mu.RUnlock()

	count := 0
	for _, fragments := range i.fragments {
		for _, fragment := range fragments {
			if !fragment.Active || fragment.CalendarID != calendarID {
				continue
			}
			date, err := parseDate(fragment.Date)
			if err != nil {
				continue
			}
			if !date.Before(from) && !date.After(to) {
				count++
			}
		}
	}
	return count, nil
}

// CancelAllDay cancels one all-day event and invalidates all of its fragments.
func (i *CalendarAllDayCoverageIndex) CancelAllDay(eventID string) (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	event, exists := i.events[eventID]
	if !exists {
		return 0, ErrEventNotFound
	}

	canceled := 0
	for _, fragment := range i.fragments[eventID] {
		if fragment.Active {
			fragment.Active = false
			canceled++
		}
	}
	event.State = "canceled"
	return canceled, nil
}

// ChangeDayBoundary moves the calendar day boundary for later fragments.
func (i *CalendarAllDayCoverageIndex) ChangeDayBoundary(hour int) error {
	if hour < 0 || hour > 23 {
		return ErrInvalidBoundary
	}
	i.mu.Lock()
	i.boundaryHour = hour
	i.mu.Unlock()
	return nil
}

// ExplainDateOwnership explains the date ownership of every fragment.
func (i *CalendarAllDayCoverageIndex) ExplainDateOwnership(eventID string) ([]OwnershipNote, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	fragments, exists := i.fragments[eventID]
	if !exists {
		return nil, ErrEventNotFound
	}

	notes := make([]OwnershipNote, 0, len(fragments))
	for _, fragment := range fragments {
		notes = append(notes, OwnershipNote{
			EventID:      fragment.EventID,
			Date:         fragment.Date,
			BoundaryHour: fragment.BoundaryHour,
			Active:       fragment.Active,
			Reason: fmt.Sprintf(
				"date ownership fixed when split at the %02d:00 day boundary",
				fragment.BoundaryHour,
			),
		})
	}
	sort.Slice(notes, func(a, b int) bool {
		return notes[a].Date < notes[b].Date
	})
	return notes, nil
}

// CreateTimed registers one timed event inside a single date.
func (i *CalendarAllDayCoverageIndex) CreateTimed(id, calendarID, date string, startMin, endMin int) (TimedEvent, error) {
	if id == "" || calendarID == "" {
		return TimedEvent{}, ErrInvalidEvent
	}
	if _, err := parseDate(date); err != nil {
		return TimedEvent{}, err
	}
	if startMin < 0 || endMin > minutesPerDay || startMin >= endMin {
		return TimedEvent{}, ErrInvalidTime
	}

	event := &TimedEvent{
		ID:         id,
		CalendarID: calendarID,
		Date:       date,
		StartMin:   startMin,
		EndMin:     endMin,
	}
	i.mu.Lock()
	i.timed = append(i.timed, event)
	i.mu.Unlock()
	return *event, nil
}

// FragmentCount reports how many fragments an all-day event has.
func (i *CalendarAllDayCoverageIndex) FragmentCount(eventID string) int {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return len(i.fragments[eventID])
}

// ActiveFragmentCount reports how many fragments of an all-day event are still
// active.
func (i *CalendarAllDayCoverageIndex) ActiveFragmentCount(eventID string) int {
	i.mu.RLock()
	defer i.mu.RUnlock()

	count := 0
	for _, fragment := range i.fragments[eventID] {
		if fragment.Active {
			count++
		}
	}
	return count
}

// EventState returns one all-day event.
func (i *CalendarAllDayCoverageIndex) EventState(eventID string) (AllDayEvent, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	event, exists := i.events[eventID]
	if !exists {
		return AllDayEvent{}, ErrEventNotFound
	}
	return *event, nil
}

func parseDate(value string) (time.Time, error) {
	date, err := time.Parse(dateLayout, value)
	if err != nil || date.Format(dateLayout) != value {
		return time.Time{}, ErrInvalidDate
	}
	return date, nil
}

func inclusiveDays(start, end time.Time) int {
	return int((end.Unix()-start.Unix())/secondsPerDay) + 1
}

func copyFragments(fragments []*DayFragment) []DayFragment {
	result := make([]DayFragment, len(fragments))
	for idx, fragment := range fragments {
		result[idx] = *fragment
	}
	sortFragments(result)
	return result
}

func sortFragments(fragments []DayFragment) {
	sort.Slice(fragments, func(a, b int) bool {
		if fragments[a].Date != fragments[b].Date {
			return fragments[a].Date < fragments[b].Date
		}
		if fragments[a].EventID != fragments[b].EventID {
			return fragments[a].EventID < fragments[b].EventID
		}
		return fragments[a].CalendarID < fragments[b].CalendarID
	})
}
