package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBaseWeek     = errors.New("workday: base week is empty")
	ErrEmptyRegion         = errors.New("workday: empty region")
	ErrNoDates             = errors.New("workday: no dates supplied")
	ErrNoBaseWeek          = errors.New("workday: base week not configured")
	ErrNoRuleSet           = errors.New("workday: no published rule set")
	ErrRuleVersionNotFound = errors.New("workday: rule version not found")
	ErrInvalidShiftLimit   = errors.New("workday: shift limit must be positive")
	ErrShiftLimit          = errors.New("workday: shift limit reached")
	ErrEmptyItemID         = errors.New("workday: empty scheduled item id")
	ErrItemExists          = errors.New("workday: scheduled item already exists")
)

// Layers of the stacked workday rule set.
const (
	LayerBase    = "base"
	LayerHoliday = "holiday"
	LayerMakeup  = "makeup"
)

// DateLayout is the canonical date format used by snapshots and explanations.
const DateLayout = "2006-01-02"

// WorkdayExplanation says which layer decided one date.
type WorkdayExplanation struct {
	Date        string
	Region      string
	Workday     bool
	Layer       string
	RuleVersion int
	Reason      string
}

// RuleSnapshot is an immutable copy of one published rule set.
type RuleSnapshot struct {
	Version  int
	BaseWeek []time.Weekday
	Holidays map[string][]string
	Makeups  map[string][]string
}

// ScheduledItem is one dated item pinned to the rule version used to schedule it.
type ScheduledItem struct {
	ID          string
	Region      string
	Date        time.Time
	RuleVersion int
}

// ReflowResult carries the reflowed items and the pre-reflow copy.
type ReflowResult struct {
	Items       []ScheduledItem
	FromVersion int
	ToVersion   int
	Previous    []ScheduledItem
}

type ruleSet struct {
	version  int
	baseWeek []time.Weekday
	holidays map[string][]string
	makeups  map[string][]string
}

// CalendarWorkdayRuleStack evaluates workdays by stacking the weekly
// calendar, regional holidays and makeup workdays.
type CalendarWorkdayRuleStack struct {
	draftBase     []time.Weekday
	draftHolidays map[string][]string
	draftMakeups  map[string][]string
	versions      []*ruleSet
	items         map[string]ScheduledItem
}

// NewCalendarWorkdayRuleStack creates an empty rule stack.
func NewCalendarWorkdayRuleStack() *CalendarWorkdayRuleStack {
	return &CalendarWorkdayRuleStack{
		draftHolidays: make(map[string][]string),
		draftMakeups:  make(map[string][]string),
		items:         make(map[string]ScheduledItem),
	}
}

// SetBaseWeek configures the weekly calendar in the draft rule set.
func (c *CalendarWorkdayRuleStack) SetBaseWeek(days []time.Weekday) error {
	return errNotImplemented
}

// ApplyHolidaySet adds regional holidays to the draft rule set.
func (c *CalendarWorkdayRuleStack) ApplyHolidaySet(region string, dates []time.Time) error {
	return errNotImplemented
}

// MakeupWorkday adds regional makeup workdays to the draft rule set.
func (c *CalendarWorkdayRuleStack) MakeupWorkday(region string, dates []time.Time) error {
	return errNotImplemented
}

// PublishRuleSet freezes the draft into a new published version.
func (c *CalendarWorkdayRuleStack) PublishRuleSet() (int, error) {
	return 0, errNotImplemented
}

// ResolveWorkday evaluates one date under the latest published rule set.
func (c *CalendarWorkdayRuleStack) ResolveWorkday(region string, day time.Time) (bool, error) {
	return false, errNotImplemented
}

// ExplainWorkday reports which layer decided one date.
func (c *CalendarWorkdayRuleStack) ExplainWorkday(region string, day time.Time) (WorkdayExplanation, error) {
	return WorkdayExplanation{}, errNotImplemented
}

// ShiftToWorkday moves a date forward until it lands on a workday.
func (c *CalendarWorkdayRuleStack) ShiftToWorkday(region string, day time.Time, maxDays int) (time.Time, error) {
	return time.Time{}, errNotImplemented
}

// SnapshotRuleSet returns an immutable copy of the latest published rules.
func (c *CalendarWorkdayRuleStack) SnapshotRuleSet() (RuleSnapshot, error) {
	return RuleSnapshot{}, errNotImplemented
}

// ReflowByRule re-evaluates scheduled items under one explicit rule version.
func (c *CalendarWorkdayRuleStack) ReflowByRule(items []ScheduledItem, version int) (ReflowResult, error) {
	return ReflowResult{}, errNotImplemented
}

// ListRuleVersions lists published rule versions in ascending order.
func (c *CalendarWorkdayRuleStack) ListRuleVersions() []int {
	return nil
}

// ScheduleItem stores one dated item pinned to the latest published version.
func (c *CalendarWorkdayRuleStack) ScheduleItem(id, region string, day time.Time) (ScheduledItem, error) {
	return ScheduledItem{}, errNotImplemented
}

// Item returns one scheduled item.
func (c *CalendarWorkdayRuleStack) Item(id string) (ScheduledItem, bool) {
	return ScheduledItem{}, false
}
