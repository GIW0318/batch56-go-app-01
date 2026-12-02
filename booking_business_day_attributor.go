package task

import (
	"errors"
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

// BusinessDayAttributor 按场馆当地日历判定预约的营业日归属并切分逐日份额。
type BusinessDayAttributor struct {
}

// NewAttributor 创建一个营业日归属器。
func NewAttributor() *BusinessDayAttributor {
	return &BusinessDayAttributor{}
}

// LoadVenueCalendar 装载或升级场馆日历。
func (a *BusinessDayAttributor) LoadVenueCalendar(cal VenueCalendar) error {
	return ErrNotImplemented
}

// CalendarVersion 返回场馆当前装载的日历版本。
func (a *BusinessDayAttributor) CalendarVersion(venueID string) (int, error) {
	return 0, ErrNotImplemented
}

// LocalizeInstant 把场馆当地墙上时间解析成绝对时刻。
func (a *BusinessDayAttributor) LocalizeInstant(venueID string, local time.Time) (time.Time, error) {
	return time.Time{}, ErrNotImplemented
}

// CreateReservation 登记一笔草稿预约。
func (a *BusinessDayAttributor) CreateReservation(res Reservation) error {
	return ErrNotImplemented
}

// Attribute 判定预约的营业日归属。
func (a *BusinessDayAttributor) Attribute(res Reservation) (Attribution, error) {
	return Attribution{}, ErrNotImplemented
}

// SplitShares 按当地日界把预约切成逐日容量份额。
func (a *BusinessDayAttributor) SplitShares(res Reservation) ([]BusinessDayShare, error) {
	return nil, ErrNotImplemented
}

// SharesOf 返回预约当前的逐日份额。
func (a *BusinessDayAttributor) SharesOf(reservationID string) []BusinessDayShare {
	return nil
}

// ReleaseShares 释放指定营业日的份额。
func (a *BusinessDayAttributor) ReleaseShares(reservationID string, businessDays []string) (ReleaseResult, error) {
	return ReleaseResult{}, ErrNotImplemented
}

// RescheduleBooking 改期并重新生成归属与份额。
func (a *BusinessDayAttributor) RescheduleBooking(reservationID string, newLocalStart time.Time, newDuration time.Duration) (Attribution, error) {
	return Attribution{}, ErrNotImplemented
}

// ConfirmBooking 确认一笔草稿预约并固定归属。
func (a *BusinessDayAttributor) ConfirmBooking(reservationID string, at time.Time) (Attribution, error) {
	return Attribution{}, ErrNotImplemented
}

// WindowRemaining 按营业日计算取消窗口剩余。
func (a *BusinessDayAttributor) WindowRemaining(reservationID string, now time.Time) (WindowStatus, error) {
	return WindowStatus{}, ErrNotImplemented
}

// GetReservation 查询预约。
func (a *BusinessDayAttributor) GetReservation(reservationID string) (Reservation, bool) {
	return Reservation{}, false
}

// ReservationCount 返回已登记的预约数量。
func (a *BusinessDayAttributor) ReservationCount() int {
	return 0
}

// Snapshot 导出日历、预约、归属与份额。
func (a *BusinessDayAttributor) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore 从快照恢复。
func (a *BusinessDayAttributor) Restore(data []byte) error {
	return ErrNotImplemented
}
