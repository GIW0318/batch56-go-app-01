package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSeries     = errors.New("invalid series parameters")
	ErrSeriesExists      = errors.New("series already exists")
	ErrSeriesUnknown     = errors.New("series not found")
	ErrSeriesTruncated   = errors.New("series already truncated")
	ErrTruncateBackwards = errors.New("truncate point moves backwards")
	ErrInvalidException  = errors.New("invalid occurrence exception")
	ErrOccurrenceUnknown = errors.New("occurrence not materialized")
	ErrOccurrenceDropped = errors.New("occurrence was dropped by truncation")
	ErrNoException       = errors.New("occurrence has no exception")
)

const (
	SeriesActive    = "active"
	SeriesTruncated = "truncated"

	OccurrenceMaterialized = "materialized"
	OccurrenceRescheduled  = "rescheduled"
	OccurrenceCancelled    = "cancelled"
	OccurrenceDropped      = "dropped"

	ExceptionReschedule = "reschedule"
	ExceptionCancel     = "cancel"
)

// Series 是一条重复日程的规则。
type Series struct {
	SeriesID     string
	StartAt      int64
	IntervalDays int
	EndAt        int64
	TruncatedAt  int64
	Status       string
}

// Occurrence 是由规则物化出来的单次发生点。
type Occurrence struct {
	SeriesID         string
	OriginalAt       int64
	CurrentAt        int64
	Status           string
	ExceptionVersion int
}

// ExceptionRecord 是挂在某个原始发生时刻上的单次例外。
type ExceptionRecord struct {
	SeriesID   string
	OriginalAt int64
	Kind       string
	NewAt      int64
	Version    int
	Reason     string
}

// CalendarSeriesExceptionRegistry 维护重复系列、发生点与单次例外。
type CalendarSeriesExceptionRegistry struct{}

// NewCalendarSeriesExceptionRegistry 建立空注册表。
func NewCalendarSeriesExceptionRegistry() *CalendarSeriesExceptionRegistry {
	return &CalendarSeriesExceptionRegistry{}
}

// CreateSeries 建立一条重复规则。
func (r *CalendarSeriesExceptionRegistry) CreateSeries(seriesID string, startAt int64, intervalDays int, endAt int64) (Series, error) {
	return Series{}, errNotImplemented
}

// MaterializeOccurrences 按规则物化发生点，直到指定时刻。
func (r *CalendarSeriesExceptionRegistry) MaterializeOccurrences(seriesID string, until int64) (int, error) {
	return 0, errNotImplemented
}

// AddException 为某个发生点挂一条例外，重复提交按版本替换。
func (r *CalendarSeriesExceptionRegistry) AddException(seriesID string, originalAt int64, kind string, newAt int64, reason string) (ExceptionRecord, error) {
	return ExceptionRecord{}, errNotImplemented
}

// CancelOccurrence 取消单个发生点。
func (r *CalendarSeriesExceptionRegistry) CancelOccurrence(seriesID string, originalAt int64, reason string) (ExceptionRecord, error) {
	return ExceptionRecord{}, errNotImplemented
}

// TruncateSeries 收尾系列，丢弃收尾点之后尚未带例外的发生点。
func (r *CalendarSeriesExceptionRegistry) TruncateSeries(seriesID string, truncateAt int64) error {
	return errNotImplemented
}

// ListOccurrences 返回系列当前可见的发生点，按原始时刻升序。
func (r *CalendarSeriesExceptionRegistry) ListOccurrences(seriesID string) []Occurrence {
	return nil
}

// ResolveOccurrence 返回单个发生点在例外之后的当前状态。
func (r *CalendarSeriesExceptionRegistry) ResolveOccurrence(seriesID string, originalAt int64) (Occurrence, error) {
	return Occurrence{}, errNotImplemented
}

// ExplainException 返回某条发生点最新的例外记录。
func (r *CalendarSeriesExceptionRegistry) ExplainException(seriesID string, originalAt int64) (ExceptionRecord, error) {
	return ExceptionRecord{}, errNotImplemented
}

// Series 返回一条重复规则。
func (r *CalendarSeriesExceptionRegistry) Series(seriesID string) (Series, error) {
	return Series{}, errNotImplemented
}

// SeriesCount 返回已建立的系列数。
func (r *CalendarSeriesExceptionRegistry) SeriesCount() int { return 0 }

// ExceptionCount 返回某个系列的例外记录条数。
func (r *CalendarSeriesExceptionRegistry) ExceptionCount(seriesID string) int { return 0 }

// OccurrenceAt 按原始时刻查找发生点。
func (r *CalendarSeriesExceptionRegistry) OccurrenceAt(seriesID string, originalAt int64) (Occurrence, bool) {
	return Occurrence{}, false
}
