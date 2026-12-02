package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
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
	mu            sync.Mutex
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
	if len(days) == 0 {
		return ErrInvalidBaseWeek
	}

	unique := make([]time.Weekday, 0, len(days))
	seen := make(map[time.Weekday]struct{}, len(days))
	for _, day := range days {
		if day < time.Sunday || day > time.Saturday {
			return ErrInvalidBaseWeek
		}
		if _, ok := seen[day]; ok {
			continue
		}
		seen[day] = struct{}{}
		unique = append(unique, day)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.draftBase = unique
	return nil
}

// ApplyHolidaySet adds regional holidays to the draft rule set.
func (c *CalendarWorkdayRuleStack) ApplyHolidaySet(region string, dates []time.Time) error {
	region = strings.TrimSpace(region)
	if region == "" {
		return ErrEmptyRegion
	}
	if len(dates) == 0 {
		return ErrNoDates
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.draftHolidays == nil {
		c.draftHolidays = make(map[string][]string)
	}
	c.draftHolidays[region] = mergeDates(c.draftHolidays[region], dates)
	return nil
}

// MakeupWorkday adds regional makeup workdays to the draft rule set.
func (c *CalendarWorkdayRuleStack) MakeupWorkday(region string, dates []time.Time) error {
	region = strings.TrimSpace(region)
	if region == "" {
		return ErrEmptyRegion
	}
	if len(dates) == 0 {
		return ErrNoDates
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.draftMakeups == nil {
		c.draftMakeups = make(map[string][]string)
	}
	c.draftMakeups[region] = mergeDates(c.draftMakeups[region], dates)
	return nil
}

// PublishRuleSet freezes the draft into a new published version.
func (c *CalendarWorkdayRuleStack) PublishRuleSet() (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.draftBase) == 0 {
		return 0, ErrNoBaseWeek
	}
	version := len(c.versions) + 1
	c.versions = append(c.versions, &ruleSet{
		version:  version,
		baseWeek: cloneWeekdays(c.draftBase),
		holidays: cloneDateMap(c.draftHolidays),
		makeups:  cloneDateMap(c.draftMakeups),
	})
	return version, nil
}

// ResolveWorkday evaluates one date under the latest published rule set.
func (c *CalendarWorkdayRuleStack) ResolveWorkday(region string, day time.Time) (bool, error) {
	region = strings.TrimSpace(region)
	if region == "" {
		return false, ErrEmptyRegion
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	rules, err := c.latestRulesLocked()
	if err != nil {
		return false, err
	}
	workday, _, _ := evaluate(rules, region, day)
	return workday, nil
}

// ExplainWorkday reports which layer decided one date.
func (c *CalendarWorkdayRuleStack) ExplainWorkday(region string, day time.Time) (WorkdayExplanation, error) {
	region = strings.TrimSpace(region)
	if region == "" {
		return WorkdayExplanation{}, ErrEmptyRegion
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	rules, err := c.latestRulesLocked()
	if err != nil {
		return WorkdayExplanation{}, err
	}
	workday, layer, reason := evaluate(rules, region, day)
	return WorkdayExplanation{
		Date:        day.Format(DateLayout),
		Region:      region,
		Workday:     workday,
		Layer:       layer,
		RuleVersion: rules.version,
		Reason:      reason,
	}, nil
}

// ShiftToWorkday moves a date forward until it lands on a workday.
func (c *CalendarWorkdayRuleStack) ShiftToWorkday(region string, day time.Time, maxDays int) (time.Time, error) {
	region = strings.TrimSpace(region)
	if region == "" {
		return time.Time{}, ErrEmptyRegion
	}
	if maxDays <= 0 {
		return time.Time{}, ErrInvalidShiftLimit
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	rules, err := c.latestRulesLocked()
	if err != nil {
		return time.Time{}, err
	}
	return shiftToWorkday(rules, region, day, maxDays)
}

// SnapshotRuleSet returns an immutable copy of the latest published rules.
func (c *CalendarWorkdayRuleStack) SnapshotRuleSet() (RuleSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rules, err := c.latestRulesLocked()
	if err != nil {
		return RuleSnapshot{}, err
	}
	return RuleSnapshot{
		Version:  rules.version,
		BaseWeek: cloneWeekdays(rules.baseWeek),
		Holidays: cloneDateMap(rules.holidays),
		Makeups:  cloneDateMap(rules.makeups),
	}, nil
}

// ReflowByRule re-evaluates scheduled items under one explicit rule version.
func (c *CalendarWorkdayRuleStack) ReflowByRule(items []ScheduledItem, version int) (ReflowResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	rules := c.findRulesLocked(version)
	if rules == nil {
		return ReflowResult{}, ErrRuleVersionNotFound
	}

	fromVersion := 0
	if len(items) > 0 {
		fromVersion = items[0].RuleVersion
	}
	previous := cloneItems(items)
	reflowed := make([]ScheduledItem, 0, len(items))
	for _, item := range items {
		region := strings.TrimSpace(item.Region)
		if region == "" {
			return ReflowResult{}, ErrEmptyRegion
		}
		date, err := shiftToWorkdayNoLimit(rules, region, item.Date)
		if err != nil {
			return ReflowResult{}, err
		}
		item.Date = date
		item.RuleVersion = rules.version
		reflowed = append(reflowed, item)
		if _, exists := c.items[item.ID]; exists {
			c.items[item.ID] = item
		}
	}
	return ReflowResult{
		Items:       reflowed,
		FromVersion: fromVersion,
		ToVersion:   rules.version,
		Previous:    previous,
	}, nil
}

// ListRuleVersions lists published rule versions in ascending order.
func (c *CalendarWorkdayRuleStack) ListRuleVersions() []int {
	c.mu.Lock()
	defer c.mu.Unlock()
	versions := make([]int, len(c.versions))
	for i, rules := range c.versions {
		versions[i] = rules.version
	}
	sort.Ints(versions)
	return versions
}

// ScheduleItem stores one dated item pinned to the latest published version.
func (c *CalendarWorkdayRuleStack) ScheduleItem(id, region string, day time.Time) (ScheduledItem, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return ScheduledItem{}, ErrEmptyItemID
	}
	region = strings.TrimSpace(region)
	if region == "" {
		return ScheduledItem{}, ErrEmptyRegion
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	rules, err := c.latestRulesLocked()
	if err != nil {
		return ScheduledItem{}, err
	}
	if _, exists := c.items[id]; exists {
		return ScheduledItem{}, ErrItemExists
	}
	item := ScheduledItem{
		ID:          id,
		Region:      region,
		Date:        day,
		RuleVersion: rules.version,
	}
	c.items[id] = item
	return item, nil
}

// Item returns one scheduled item.
func (c *CalendarWorkdayRuleStack) Item(id string) (ScheduledItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.items[id]
	return item, ok
}

func (c *CalendarWorkdayRuleStack) latestRulesLocked() (*ruleSet, error) {
	if len(c.versions) == 0 {
		return nil, ErrNoRuleSet
	}
	return c.versions[len(c.versions)-1], nil
}

func (c *CalendarWorkdayRuleStack) findRulesLocked(version int) *ruleSet {
	for _, rules := range c.versions {
		if rules.version == version {
			return rules
		}
	}
	return nil
}

func evaluate(rules *ruleSet, region string, day time.Time) (bool, string, string) {
	key := day.Format(DateLayout)
	if containsDate(rules.makeups[region], key) {
		return true, LayerMakeup, fmt.Sprintf("makeup workday for region %q overrides the base calendar and holidays", region)
	}
	if containsDate(rules.holidays[region], key) {
		return false, LayerHoliday, fmt.Sprintf("holiday for region %q overrides the base calendar", region)
	}

	for _, weekday := range rules.baseWeek {
		if day.Weekday() == weekday {
			return true, LayerBase, fmt.Sprintf("base weekly calendar marks %s as a workday", day.Weekday())
		}
	}
	return false, LayerBase, fmt.Sprintf("base weekly calendar marks %s as a rest day", day.Weekday())
}

func shiftToWorkday(rules *ruleSet, region string, day time.Time, maxDays int) (time.Time, error) {
	original := day
	for shifted := 0; ; shifted++ {
		workday, _, _ := evaluate(rules, region, day)
		if workday {
			return day, nil
		}
		if shifted == maxDays {
			return time.Time{}, fmt.Errorf(
				"%w: no workday found starting from %s (region %q) within %d forward day shift(s); last checked %s",
				ErrShiftLimit, original.Format(DateLayout), region, maxDays, day.Format(DateLayout),
			)
		}
		day = day.AddDate(0, 0, 1)
	}
}

func shiftToWorkdayNoLimit(rules *ruleSet, region string, day time.Time) (time.Time, error) {
	for {
		workday, _, _ := evaluate(rules, region, day)
		if workday {
			return day, nil
		}
		day = day.AddDate(0, 0, 1)
	}
}

func mergeDates(existing []string, dates []time.Time) []string {
	set := make(map[string]struct{}, len(existing)+len(dates))
	for _, value := range existing {
		set[value] = struct{}{}
	}
	for _, date := range dates {
		set[date.Format(DateLayout)] = struct{}{}
	}
	merged := make([]string, 0, len(set))
	for value := range set {
		merged = append(merged, value)
	}
	sort.Strings(merged)
	return merged
}

func containsDate(dates []string, key string) bool {
	for _, value := range dates {
		if value == key {
			return true
		}
	}
	return false
}

func cloneWeekdays(days []time.Weekday) []time.Weekday {
	if len(days) == 0 {
		return nil
	}
	clone := make([]time.Weekday, len(days))
	copy(clone, days)
	return clone
}

func cloneDateMap(source map[string][]string) map[string][]string {
	clone := make(map[string][]string, len(source))
	for region, dates := range source {
		if len(dates) == 0 {
			clone[region] = nil
			continue
		}
		values := make([]string, len(dates))
		copy(values, dates)
		clone[region] = values
	}
	return clone
}

func cloneItems(items []ScheduledItem) []ScheduledItem {
	if len(items) == 0 {
		return nil
	}
	clone := make([]ScheduledItem, len(items))
	copy(clone, items)
	return clone
}
