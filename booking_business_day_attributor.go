package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// 营业日归属与份额相关的错误码。
var (
	ErrNotImplemented      = errors.New("not implemented")
	ErrVenueNotFound       = errors.New("venue not found")
	ErrInvalidCalendar     = errors.New("invalid venue calendar")
	ErrInvalidReservation  = errors.New("invalid reservation")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrReservationState    = errors.New("invalid reservation state")
	ErrShareNotFound       = errors.New("business day share not found")
	ErrShareReleased       = errors.New("business day share already released")
	ErrInvalidTransition   = errors.New("invalid reservation transition")
	ErrBadSnapshot         = errors.New("bad snapshot")
)

// 预约状态。
const (
	ReservationDraft      = "draft"
	ReservationConfirmed  = "confirmed"
	ReservationInProgress = "in_progress"
	ReservationCompleted  = "completed"
)

// 份额状态。
const (
	ShareActive   = "active"
	ShareReleased = "released"
)

const (
	maxOffsetSeconds = 24 * 60 * 60
	snapshotMagic    = "gsb/batch56-go-app-booking-02"
	snapshotFormat   = 1
)

// CalendarTransition 描述场馆当地日历的一次偏移切换。
// AtInstant 是新偏移生效的绝对时刻，NewOffsetSeconds 是新偏移（东经为正，单位秒）。
type CalendarTransition struct {
	AtInstant        time.Time
	NewOffsetSeconds int
}

// VenueCalendar 是场馆的当地营业日历。
// BusinessDayStartMinute 是营业日开始的当地分钟数，例如 240 表示当地 04:00。
type VenueCalendar struct {
	VenueID                string
	Version                int
	BaseOffsetSeconds      int
	BusinessDayStartMinute int
	Transitions            []CalendarTransition
}

// Reservation 是一笔预约。LocalStart 的字段表示场馆当地墙上时间。
type Reservation struct {
	ID                     string
	VenueID                string
	LocalStart             time.Time
	Duration               time.Duration
	State                  string
	CancellationWindowDays int
}

// Attribution 是预约的营业日归属结果。
type Attribution struct {
	ReservationID   string
	VenueID         string
	BusinessDay     string
	StartInstant    time.Time
	EndInstant      time.Time
	CalendarVersion int
}

// BusinessDayShare 是预约在某个营业日的容量份额。
type BusinessDayShare struct {
	ReservationID string
	BusinessDay   string
	StartInstant  time.Time
	EndInstant    time.Time
	Duration      time.Duration
	Placeholder   bool
	State         string
}

// ReleaseResult 描述一次份额释放的结果。
type ReleaseResult struct {
	ReservationID string
	Released      []string
	Remaining     []string
}

// WindowStatus 是取消窗口的剩余情况。
type WindowStatus struct {
	ReservationID string
	Deadline      time.Time
	Remaining     time.Duration
	Open          bool
}

type reservationRecord struct {
	reservation    Reservation
	attribution    Attribution
	hasAttribution bool
	shares         []BusinessDayShare
}

// BusinessDayAttributor 按场馆当地日历判定预约的营业日归属并切分逐日份额。
type BusinessDayAttributor struct {
	mu           sync.RWMutex
	calendars    map[string][]VenueCalendar
	reservations map[string]*reservationRecord
}

type snapshotReservation struct {
	Reservation    Reservation        `json:"reservation"`
	Attribution    Attribution        `json:"attribution"`
	HasAttribution bool               `json:"hasAttribution"`
	Shares         []BusinessDayShare `json:"shares"`
}

type attributorSnapshot struct {
	Magic          string                     `json:"magic"`
	Format         int                        `json:"format"`
	Calendars      map[string][]VenueCalendar `json:"calendars"`
	CurrentVersion map[string]int             `json:"currentVersion"`
	Reservations   []snapshotReservation      `json:"reservations"`
}

// NewAttributor 创建一个营业日归属器。
func NewAttributor() *BusinessDayAttributor {
	return &BusinessDayAttributor{
		calendars:    make(map[string][]VenueCalendar),
		reservations: make(map[string]*reservationRecord),
	}
}

func (a *BusinessDayAttributor) ensureInitializedLocked() {
	if a.calendars == nil {
		a.calendars = make(map[string][]VenueCalendar)
	}
	if a.reservations == nil {
		a.reservations = make(map[string]*reservationRecord)
	}
}

// LoadVenueCalendar 装载或升级场馆日历。
func (a *BusinessDayAttributor) LoadVenueCalendar(cal VenueCalendar) error {
	normalized, err := normalizeCalendar(cal)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	versions := a.calendars[normalized.VenueID]
	if len(versions) > 0 && normalized.Version <= versions[len(versions)-1].Version {
		return ErrInvalidCalendar
	}
	a.calendars[normalized.VenueID] = append(versions, normalized)
	return nil
}

// CalendarVersion 返回场馆当前装载的日历版本。
func (a *BusinessDayAttributor) CalendarVersion(venueID string) (int, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	cal, err := a.currentCalendarLocked(venueID)
	if err != nil {
		return 0, err
	}
	return cal.Version, nil
}

// LocalizeInstant 把场馆当地墙上时间解析成绝对时刻。
func (a *BusinessDayAttributor) LocalizeInstant(venueID string, local time.Time) (time.Time, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	cal, err := a.currentCalendarLocked(venueID)
	if err != nil {
		return time.Time{}, err
	}
	return localizeInCalendar(cal, local)
}

// CreateReservation 登记一笔草稿预约。
func (a *BusinessDayAttributor) CreateReservation(res Reservation) error {
	if strings.TrimSpace(res.ID) == "" ||
		strings.TrimSpace(res.VenueID) == "" ||
		res.Duration <= 0 {
		return ErrInvalidReservation
	}
	if res.State == "" {
		res.State = ReservationDraft
	}
	if !validReservationState(res.State) {
		return ErrInvalidReservation
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	if _, exists := a.reservations[res.ID]; exists {
		return ErrInvalidReservation
	}
	cal, err := a.currentCalendarLocked(res.VenueID)
	if err != nil {
		return err
	}
	attribution, err := attributeWithCalendar(cal, res)
	if err != nil {
		return err
	}
	shares, err := splitWithCalendar(cal, res, attribution)
	if err != nil {
		return err
	}

	a.reservations[res.ID] = &reservationRecord{
		reservation:    res,
		attribution:    attribution,
		hasAttribution: true,
		shares:         shares,
	}
	return nil
}

// Attribute 判定预约的营业日归属。
func (a *BusinessDayAttributor) Attribute(res Reservation) (Attribution, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	record, ok := a.reservations[res.ID]
	if !ok {
		return Attribution{}, ErrReservationNotFound
	}
	if res.VenueID != "" && res.VenueID != record.reservation.VenueID {
		return Attribution{}, ErrInvalidReservation
	}
	if record.hasAttribution {
		return record.attribution, nil
	}

	cal, err := a.currentCalendarLocked(record.reservation.VenueID)
	if err != nil {
		return Attribution{}, err
	}
	return attributeWithCalendar(cal, record.reservation)
}

// SplitShares 按当地日界把预约切成逐日容量份额。
func (a *BusinessDayAttributor) SplitShares(res Reservation) ([]BusinessDayShare, error) {
	if strings.TrimSpace(res.ID) == "" {
		return nil, ErrInvalidReservation
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.reservations[res.ID]
	if !ok {
		return nil, ErrReservationNotFound
	}
	if res.VenueID != "" && res.VenueID != record.reservation.VenueID {
		return nil, ErrInvalidReservation
	}
	if len(record.shares) > 0 {
		return cloneShares(record.shares), nil
	}

	attribution := record.attribution
	if !record.hasAttribution {
		cal, err := a.currentCalendarLocked(record.reservation.VenueID)
		if err != nil {
			return nil, err
		}
		attribution, err = attributeWithCalendar(cal, record.reservation)
		if err != nil {
			return nil, err
		}
		record.attribution = attribution
		record.hasAttribution = true
	}
	cal, err := a.calendarForAttributionLocked(attribution)
	if err != nil {
		return nil, err
	}
	shares, err := splitWithCalendar(cal, record.reservation, attribution)
	if err != nil {
		return nil, err
	}
	record.shares = shares
	return cloneShares(shares), nil
}

// SharesOf 返回预约当前的逐日份额。
func (a *BusinessDayAttributor) SharesOf(reservationID string) []BusinessDayShare {
	a.mu.RLock()
	defer a.mu.RUnlock()

	record, ok := a.reservations[reservationID]
	if !ok {
		return nil
	}
	return cloneShares(record.shares)
}

// ReleaseShares 释放指定营业日的份额。
func (a *BusinessDayAttributor) ReleaseShares(reservationID string, businessDays []string) (ReleaseResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.reservations[reservationID]
	if !ok {
		return ReleaseResult{}, ErrReservationNotFound
	}

	indexes := make([]int, 0, len(businessDays))
	seen := make(map[string]struct{}, len(businessDays))
	for _, businessDay := range businessDays {
		if _, duplicate := seen[businessDay]; duplicate {
			return ReleaseResult{}, ErrShareReleased
		}
		seen[businessDay] = struct{}{}

		index := findShareIndex(record.shares, businessDay)
		if index < 0 {
			return ReleaseResult{}, ErrShareNotFound
		}
		if record.shares[index].State == ShareReleased {
			return ReleaseResult{}, ErrShareReleased
		}
		indexes = append(indexes, index)
	}

	for _, index := range indexes {
		record.shares[index].State = ShareReleased
	}

	result := ReleaseResult{
		ReservationID: reservationID,
		Released:      append([]string(nil), businessDays...),
	}
	for _, share := range record.shares {
		if share.State == ShareActive {
			result.Remaining = append(result.Remaining, share.BusinessDay)
		}
	}
	return result, nil
}

// RescheduleBooking 改期并重新生成归属与份额。
func (a *BusinessDayAttributor) RescheduleBooking(reservationID string, newLocalStart time.Time, newDuration time.Duration) (Attribution, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.reservations[reservationID]
	if !ok {
		return Attribution{}, ErrReservationNotFound
	}
	if record.reservation.State != ReservationDraft &&
		record.reservation.State != ReservationConfirmed {
		return Attribution{}, ErrReservationState
	}
	if newDuration <= 0 {
		return Attribution{}, ErrInvalidReservation
	}

	cal, err := a.currentCalendarLocked(record.reservation.VenueID)
	if err != nil {
		return Attribution{}, err
	}
	updated := record.reservation
	updated.LocalStart = newLocalStart
	updated.Duration = newDuration

	attribution, err := attributeWithCalendar(cal, updated)
	if err != nil {
		return Attribution{}, err
	}
	shares, err := splitWithCalendar(cal, updated, attribution)
	if err != nil {
		return Attribution{}, err
	}

	record.reservation = updated
	record.attribution = attribution
	record.hasAttribution = true
	record.shares = shares
	return attribution, nil
}

// ConfirmBooking 确认一笔草稿预约并固定归属。
func (a *BusinessDayAttributor) ConfirmBooking(reservationID string, at time.Time) (Attribution, error) {
	_ = at

	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.reservations[reservationID]
	if !ok {
		return Attribution{}, ErrReservationNotFound
	}
	if record.reservation.State != ReservationDraft {
		return Attribution{}, ErrInvalidTransition
	}

	cal, err := a.currentCalendarLocked(record.reservation.VenueID)
	if err != nil {
		return Attribution{}, err
	}
	attribution := record.attribution
	shares := record.shares
	if !record.hasAttribution ||
		record.attribution.CalendarVersion != cal.Version ||
		len(record.shares) == 0 {
		attribution, err = attributeWithCalendar(cal, record.reservation)
		if err != nil {
			return Attribution{}, err
		}
		shares, err = splitWithCalendar(cal, record.reservation, attribution)
		if err != nil {
			return Attribution{}, err
		}
		carryReleaseStates(record.shares, shares)
	}

	record.reservation.State = ReservationConfirmed
	record.attribution = attribution
	record.hasAttribution = true
	record.shares = cloneShares(shares)
	return attribution, nil
}

// WindowRemaining 按营业日计算取消窗口剩余。
// now 与 LocalStart 一样，使用场馆当地墙上时间字段。
func (a *BusinessDayAttributor) WindowRemaining(reservationID string, now time.Time) (WindowStatus, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	record, ok := a.reservations[reservationID]
	if !ok {
		return WindowStatus{}, ErrReservationNotFound
	}

	attribution := record.attribution
	if !record.hasAttribution {
		cal, err := a.currentCalendarLocked(record.reservation.VenueID)
		if err != nil {
			return WindowStatus{}, err
		}
		attribution, err = attributeWithCalendar(cal, record.reservation)
		if err != nil {
			return WindowStatus{}, err
		}
	}

	cal, err := a.calendarForAttributionLocked(attribution)
	if err != nil {
		return WindowStatus{}, err
	}
	businessDay, err := parseBusinessDay(attribution.BusinessDay)
	if err != nil {
		return WindowStatus{}, ErrInvalidCalendar
	}
	deadlineDay := businessDay.AddDate(0, 0, record.reservation.CancellationWindowDays)
	deadlineWall := businessDayStartWall(deadlineDay, cal.BusinessDayStartMinute)
	deadline, err := localizeInCalendar(cal, deadlineWall)
	if err != nil {
		return WindowStatus{}, err
	}
	nowInstant, err := localizeInCalendar(cal, now)
	if err != nil {
		return WindowStatus{}, err
	}

	return WindowStatus{
		ReservationID: reservationID,
		Deadline:      deadline,
		Remaining:     deadline.Sub(nowInstant),
		Open:          nowInstant.Before(deadline),
	}, nil
}

// GetReservation 查询预约。
func (a *BusinessDayAttributor) GetReservation(reservationID string) (Reservation, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	record, ok := a.reservations[reservationID]
	if !ok {
		return Reservation{}, false
	}
	return record.reservation, true
}

// ReservationCount 返回已登记的预约数量。
func (a *BusinessDayAttributor) ReservationCount() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return len(a.reservations)
}

// Snapshot 导出日历、预约、归属与份额。
func (a *BusinessDayAttributor) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	snapshot := attributorSnapshot{
		Magic:          snapshotMagic,
		Format:         snapshotFormat,
		Calendars:      make(map[string][]VenueCalendar, len(a.calendars)),
		CurrentVersion: make(map[string]int, len(a.calendars)),
		Reservations:   make([]snapshotReservation, 0, len(a.reservations)),
	}
	for venueID, calendars := range a.calendars {
		copied := make([]VenueCalendar, len(calendars))
		for i := range calendars {
			copied[i] = cloneCalendar(calendars[i])
		}
		snapshot.Calendars[venueID] = copied
		if len(calendars) > 0 {
			snapshot.CurrentVersion[venueID] = calendars[len(calendars)-1].Version
		}
	}

	ids := make([]string, 0, len(a.reservations))
	for reservationID := range a.reservations {
		ids = append(ids, reservationID)
	}
	sort.Strings(ids)
	for _, reservationID := range ids {
		record := a.reservations[reservationID]
		snapshot.Reservations = append(snapshot.Reservations, snapshotReservation{
			Reservation:    record.reservation,
			Attribution:    record.attribution,
			HasAttribution: record.hasAttribution,
			Shares:         cloneShares(record.shares),
		})
	}
	return json.Marshal(snapshot)
}

// Restore 从快照恢复。
func (a *BusinessDayAttributor) Restore(data []byte) error {
	var snapshot attributorSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Format != snapshotFormat {
		return ErrBadSnapshot
	}

	calendars := make(map[string][]VenueCalendar, len(snapshot.Calendars))
	currentVersions := make(map[string]int, len(snapshot.CurrentVersion))
	for venueID, rawCalendars := range snapshot.Calendars {
		if strings.TrimSpace(venueID) == "" || len(rawCalendars) == 0 {
			return ErrBadSnapshot
		}
		normalized := make([]VenueCalendar, 0, len(rawCalendars))
		seenVersions := make(map[int]struct{}, len(rawCalendars))
		for _, raw := range rawCalendars {
			cal, err := normalizeCalendar(raw)
			if err != nil || cal.VenueID != venueID {
				return ErrBadSnapshot
			}
			if _, duplicate := seenVersions[cal.Version]; duplicate {
				return ErrBadSnapshot
			}
			seenVersions[cal.Version] = struct{}{}
			normalized = append(normalized, cal)
		}
		sort.Slice(normalized, func(i, j int) bool {
			return normalized[i].Version < normalized[j].Version
		})
		currentVersion, ok := snapshot.CurrentVersion[venueID]
		if !ok || currentVersion != normalized[len(normalized)-1].Version {
			return ErrBadSnapshot
		}
		calendars[venueID] = normalized
		currentVersions[venueID] = currentVersion
	}
	if len(currentVersions) != len(snapshot.CurrentVersion) {
		return ErrBadSnapshot
	}

	reservations := make(map[string]*reservationRecord, len(snapshot.Reservations))
	for _, stored := range snapshot.Reservations {
		record, err := restoreReservation(stored, calendars)
		if err != nil {
			return ErrBadSnapshot
		}
		if _, duplicate := reservations[record.reservation.ID]; duplicate {
			return ErrBadSnapshot
		}
		reservations[record.reservation.ID] = record
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.calendars = calendars
	a.reservations = reservations
	return nil
}

func normalizeCalendar(cal VenueCalendar) (VenueCalendar, error) {
	if strings.TrimSpace(cal.VenueID) == "" ||
		cal.Version <= 0 ||
		!validOffsetSeconds(cal.BaseOffsetSeconds) ||
		cal.BusinessDayStartMinute < 0 ||
		cal.BusinessDayStartMinute >= 24*60 {
		return VenueCalendar{}, ErrInvalidCalendar
	}

	transitions := make([]CalendarTransition, len(cal.Transitions))
	for i, transition := range cal.Transitions {
		if !validOffsetSeconds(transition.NewOffsetSeconds) {
			return VenueCalendar{}, ErrInvalidCalendar
		}
		transitions[i] = CalendarTransition{
			AtInstant:        transition.AtInstant.UTC(),
			NewOffsetSeconds: transition.NewOffsetSeconds,
		}
	}
	sort.SliceStable(transitions, func(i, j int) bool {
		return transitions[i].AtInstant.Before(transitions[j].AtInstant)
	})
	cal.Transitions = transitions
	return cal, nil
}

func validOffsetSeconds(offset int) bool {
	return offset >= -maxOffsetSeconds && offset <= maxOffsetSeconds
}

func validReservationState(state string) bool {
	switch state {
	case ReservationDraft, ReservationConfirmed, ReservationInProgress, ReservationCompleted:
		return true
	default:
		return false
	}
}

func (a *BusinessDayAttributor) currentCalendarLocked(venueID string) (VenueCalendar, error) {
	versions := a.calendars[venueID]
	if len(versions) == 0 {
		return VenueCalendar{}, ErrVenueNotFound
	}
	return versions[len(versions)-1], nil
}

func (a *BusinessDayAttributor) calendarForAttributionLocked(attribution Attribution) (VenueCalendar, error) {
	versions := a.calendars[attribution.VenueID]
	for i := len(versions) - 1; i >= 0; i-- {
		if versions[i].Version == attribution.CalendarVersion {
			return versions[i], nil
		}
	}
	return VenueCalendar{}, ErrInvalidCalendar
}

func attributeWithCalendar(cal VenueCalendar, res Reservation) (Attribution, error) {
	startInstant, err := localizeInCalendar(cal, res.LocalStart)
	if err != nil {
		return Attribution{}, err
	}
	if res.Duration <= 0 {
		return Attribution{}, ErrInvalidReservation
	}

	return Attribution{
		ReservationID:   res.ID,
		VenueID:         res.VenueID,
		BusinessDay:     businessDayOfInstant(cal, startInstant),
		StartInstant:    startInstant,
		EndInstant:      startInstant.Add(res.Duration),
		CalendarVersion: cal.Version,
	}, nil
}

func localizeInCalendar(cal VenueCalendar, local time.Time) (time.Time, error) {
	year, month, day := local.Date()
	hour, minute, second := local.Clock()
	wall := time.Date(year, month, day, hour, minute, second, local.Nanosecond(), time.UTC)

	offsets := make([]int, 0, len(cal.Transitions)+1)
	offsets = append(offsets, cal.BaseOffsetSeconds)
	for _, transition := range cal.Transitions {
		offsets = append(offsets, transition.NewOffsetSeconds)
	}

	var (
		found      bool
		best       time.Time
		bestOffset int
	)
	seenOffsets := make(map[int]struct{}, len(offsets))
	for _, offset := range offsets {
		if _, seen := seenOffsets[offset]; seen {
			continue
		}
		seenOffsets[offset] = struct{}{}

		candidate := wall.Add(-time.Duration(offset) * time.Second)
		if offsetAt(cal, candidate) != offset {
			continue
		}
		if !found || offset < bestOffset || (offset == bestOffset && candidate.Before(best)) {
			found = true
			best = candidate
			bestOffset = offset
		}
	}
	if found {
		return best, nil
	}

	previousOffset := cal.BaseOffsetSeconds
	for _, transition := range cal.Transitions {
		nextOffset := transition.NewOffsetSeconds
		if nextOffset > previousOffset {
			gapStart := transition.AtInstant.Add(time.Duration(previousOffset) * time.Second)
			gapEnd := transition.AtInstant.Add(time.Duration(nextOffset) * time.Second)
			if !wall.Before(gapStart) && wall.Before(gapEnd) {
				return transition.AtInstant, nil
			}
		}
		previousOffset = nextOffset
	}
	return time.Time{}, ErrInvalidCalendar
}

func offsetAt(cal VenueCalendar, instant time.Time) int {
	index := sort.Search(len(cal.Transitions), func(i int) bool {
		return cal.Transitions[i].AtInstant.After(instant)
	})
	if index == 0 {
		return cal.BaseOffsetSeconds
	}
	return cal.Transitions[index-1].NewOffsetSeconds
}

func businessDayOfInstant(cal VenueCalendar, instant time.Time) string {
	local := instant.UTC().Add(time.Duration(offsetAt(cal, instant)) * time.Second)
	hour, minute, _ := local.Clock()
	if hour*60+minute < cal.BusinessDayStartMinute {
		local = local.AddDate(0, 0, -1)
	}
	return local.Format("2006-01-02")
}

func parseBusinessDay(businessDay string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", businessDay, time.UTC)
}

func businessDayStartWall(day time.Time, startMinute int) time.Time {
	return time.Date(
		day.Year(),
		day.Month(),
		day.Day(),
		startMinute/60,
		startMinute%60,
		0,
		0,
		time.UTC,
	)
}

func splitWithCalendar(cal VenueCalendar, res Reservation, attribution Attribution) ([]BusinessDayShare, error) {
	if res.Duration <= 0 || !attribution.EndInstant.After(attribution.StartInstant) {
		return nil, ErrInvalidReservation
	}
	currentDay, err := parseBusinessDay(attribution.BusinessDay)
	if err != nil {
		return nil, ErrInvalidCalendar
	}

	currentStart := attribution.StartInstant
	shares := make([]BusinessDayShare, 0, 2)
	for dayCount := 0; dayCount < 1_000_000; dayCount++ {
		nextDay := currentDay.AddDate(0, 0, 1)
		nextBoundaryWall := businessDayStartWall(nextDay, cal.BusinessDayStartMinute)
		nextBoundary, err := localizeInCalendar(cal, nextBoundaryWall)
		if err != nil {
			return nil, err
		}

		if !nextBoundary.After(currentStart) {
			currentDay = nextDay
			continue
		}

		segmentEnd := attribution.EndInstant
		if !nextBoundary.After(attribution.EndInstant) {
			segmentEnd = nextBoundary
		}
		if segmentEnd.Before(currentStart) {
			return nil, ErrInvalidCalendar
		}

		shares = append(shares, BusinessDayShare{
			ReservationID: res.ID,
			BusinessDay:   currentDay.Format("2006-01-02"),
			StartInstant:  currentStart,
			EndInstant:    segmentEnd,
			Duration:      segmentEnd.Sub(currentStart),
			State:         ShareActive,
		})

		if segmentEnd.Equal(attribution.EndInstant) {
			if nextBoundary.Equal(attribution.EndInstant) {
				shares = append(shares, BusinessDayShare{
					ReservationID: res.ID,
					BusinessDay:   nextDay.Format("2006-01-02"),
					StartInstant:  attribution.EndInstant,
					EndInstant:    attribution.EndInstant,
					Duration:      0,
					Placeholder:   true,
					State:         ShareActive,
				})
			}
			return shares, nil
		}

		currentStart = segmentEnd
		currentDay = nextDay
	}
	return nil, ErrInvalidCalendar
}

func findShareIndex(shares []BusinessDayShare, businessDay string) int {
	for i := range shares {
		if shares[i].BusinessDay == businessDay {
			return i
		}
	}
	return -1
}

func cloneCalendar(cal VenueCalendar) VenueCalendar {
	if cal.Transitions != nil {
		cal.Transitions = append([]CalendarTransition(nil), cal.Transitions...)
	}
	return cal
}

func cloneShares(shares []BusinessDayShare) []BusinessDayShare {
	if shares == nil {
		return nil
	}
	return append([]BusinessDayShare(nil), shares...)
}

func carryReleaseStates(previous, next []BusinessDayShare) {
	released := make(map[string]struct{}, len(previous))
	for _, share := range previous {
		if share.State == ShareReleased {
			released[share.BusinessDay] = struct{}{}
		}
	}
	for i := range next {
		if _, ok := released[next[i].BusinessDay]; ok {
			next[i].State = ShareReleased
		}
	}
}

func restoreReservation(stored snapshotReservation, calendars map[string][]VenueCalendar) (*reservationRecord, error) {
	res := stored.Reservation
	if strings.TrimSpace(res.ID) == "" ||
		strings.TrimSpace(res.VenueID) == "" ||
		res.Duration <= 0 ||
		!validReservationState(res.State) {
		return nil, ErrBadSnapshot
	}
	if len(calendars[res.VenueID]) == 0 {
		return nil, ErrBadSnapshot
	}
	if !stored.HasAttribution {
		return nil, ErrBadSnapshot
	}

	attribution := stored.Attribution
	if attribution.ReservationID != res.ID ||
		attribution.VenueID != res.VenueID ||
		attribution.CalendarVersion <= 0 ||
		!attribution.EndInstant.After(attribution.StartInstant) ||
		attribution.EndInstant.Sub(attribution.StartInstant) != res.Duration {
		return nil, ErrBadSnapshot
	}
	if _, err := parseBusinessDay(attribution.BusinessDay); err != nil {
		return nil, ErrBadSnapshot
	}
	calendarFound := false
	for _, cal := range calendars[res.VenueID] {
		if cal.Version == attribution.CalendarVersion {
			calendarFound = true
			break
		}
	}
	if !calendarFound {
		return nil, ErrBadSnapshot
	}
	if len(stored.Shares) == 0 {
		return nil, ErrBadSnapshot
	}

	var (
		total               time.Duration
		previousBusinessDay time.Time
	)
	for i, share := range stored.Shares {
		if share.ReservationID != res.ID ||
			(share.State != ShareActive && share.State != ShareReleased) ||
			share.Duration < 0 ||
			share.EndInstant.Before(share.StartInstant) ||
			share.EndInstant.Sub(share.StartInstant) != share.Duration {
			return nil, ErrBadSnapshot
		}
		if share.Placeholder != (share.Duration == 0) {
			return nil, ErrBadSnapshot
		}
		if share.Placeholder && i != len(stored.Shares)-1 {
			return nil, ErrBadSnapshot
		}
		businessDay, err := parseBusinessDay(share.BusinessDay)
		if err != nil {
			return nil, ErrBadSnapshot
		}
		if i == 0 && share.BusinessDay != attribution.BusinessDay {
			return nil, ErrBadSnapshot
		}
		if i > 0 {
			expectedDay := previousBusinessDay.AddDate(0, 0, 1).Format("2006-01-02")
			if share.BusinessDay != expectedDay ||
				!share.StartInstant.Equal(stored.Shares[i-1].EndInstant) {
				return nil, ErrBadSnapshot
			}
		}
		if share.Duration > res.Duration-total {
			return nil, ErrBadSnapshot
		}
		total += share.Duration
		previousBusinessDay = businessDay
	}
	if total != res.Duration ||
		!stored.Shares[0].StartInstant.Equal(attribution.StartInstant) ||
		!stored.Shares[len(stored.Shares)-1].EndInstant.Equal(attribution.EndInstant) {
		return nil, ErrBadSnapshot
	}

	return &reservationRecord{
		reservation:    res,
		attribution:    attribution,
		hasAttribution: true,
		shares:         cloneShares(stored.Shares),
	}, nil
}
