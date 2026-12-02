package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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
type CalendarSeriesExceptionRegistry struct {
	mu     sync.Mutex
	series map[string]*seriesState
}

type seriesState struct {
	series      Series
	occurrences map[int64]*Occurrence
	exceptions  map[int64]*ExceptionRecord
}

// NewCalendarSeriesExceptionRegistry 建立空注册表。
func NewCalendarSeriesExceptionRegistry() *CalendarSeriesExceptionRegistry {
	return &CalendarSeriesExceptionRegistry{series: make(map[string]*seriesState)}
}

// CreateSeries 建立一条重复规则。
func (r *CalendarSeriesExceptionRegistry) CreateSeries(seriesID string, startAt int64, intervalDays int, endAt int64) (Series, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if seriesID == "" || startAt <= 0 || intervalDays < 1 || (endAt != 0 && endAt < startAt) {
		return Series{}, ErrInvalidSeries
	}
	if _, ok := r.series[seriesID]; ok {
		return Series{}, ErrSeriesExists
	}
	s := Series{
		SeriesID:     seriesID,
		StartAt:      startAt,
		IntervalDays: intervalDays,
		EndAt:        endAt,
		Status:       SeriesActive,
	}
	r.series[seriesID] = &seriesState{
		series:      s,
		occurrences: make(map[int64]*Occurrence),
		exceptions:  make(map[int64]*ExceptionRecord),
	}
	return s, nil
}

// MaterializeOccurrences 按规则物化发生点，直到指定时刻。
func (r *CalendarSeriesExceptionRegistry) MaterializeOccurrences(seriesID string, until int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return 0, ErrSeriesUnknown
	}
	limit := until
	if st.series.EndAt != 0 && st.series.EndAt < limit {
		limit = st.series.EndAt
	}
	if st.series.Status == SeriesTruncated && st.series.TruncatedAt < limit {
		limit = st.series.TruncatedAt
	}
	step := int64(st.series.IntervalDays) * 86400
	created := 0
	for t := st.series.StartAt; t <= limit; t += step {
		if _, exists := st.occurrences[t]; exists {
			continue
		}
		st.occurrences[t] = &Occurrence{
			SeriesID:   seriesID,
			OriginalAt: t,
			CurrentAt:  t,
			Status:     OccurrenceMaterialized,
		}
		created++
	}
	return created, nil
}

// AddException 为某个发生点挂一条例外，重复提交按版本替换。
func (r *CalendarSeriesExceptionRegistry) AddException(seriesID string, originalAt int64, kind string, newAt int64, reason string) (ExceptionRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return ExceptionRecord{}, ErrSeriesUnknown
	}
	if reason == "" {
		return ExceptionRecord{}, ErrInvalidException
	}
	switch kind {
	case ExceptionReschedule:
		if newAt <= 0 {
			return ExceptionRecord{}, ErrInvalidException
		}
	case ExceptionCancel:
		if newAt != 0 {
			return ExceptionRecord{}, ErrInvalidException
		}
	default:
		return ExceptionRecord{}, ErrInvalidException
	}
	occ, ok := st.occurrences[originalAt]
	if !ok || occ.Status == OccurrenceDropped {
		return ExceptionRecord{}, ErrOccurrenceUnknown
	}
	version := 1
	if prev, ok := st.exceptions[originalAt]; ok {
		version = prev.Version + 1
	}
	rec := ExceptionRecord{
		SeriesID:   seriesID,
		OriginalAt: originalAt,
		Kind:       kind,
		NewAt:      newAt,
		Version:    version,
		Reason:     reason,
	}
	st.exceptions[originalAt] = &rec
	occ.ExceptionVersion = version
	if kind == ExceptionReschedule {
		occ.Status = OccurrenceRescheduled
		occ.CurrentAt = newAt
	} else {
		occ.Status = OccurrenceCancelled
		occ.CurrentAt = occ.OriginalAt
	}
	return rec, nil
}

// CancelOccurrence 取消单个发生点。
func (r *CalendarSeriesExceptionRegistry) CancelOccurrence(seriesID string, originalAt int64, reason string) (ExceptionRecord, error) {
	return r.AddException(seriesID, originalAt, ExceptionCancel, 0, reason)
}

// TruncateSeries 收尾系列，丢弃收尾点之后尚未带例外的发生点。
func (r *CalendarSeriesExceptionRegistry) TruncateSeries(seriesID string, truncateAt int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return ErrSeriesUnknown
	}
	if truncateAt < st.series.StartAt {
		return ErrInvalidSeries
	}
	if st.series.Status == SeriesTruncated {
		if truncateAt < st.series.TruncatedAt {
			return ErrTruncateBackwards
		}
		return ErrSeriesTruncated
	}
	st.series.Status = SeriesTruncated
	st.series.TruncatedAt = truncateAt
	for _, occ := range st.occurrences {
		if occ.OriginalAt > truncateAt && occ.Status == OccurrenceMaterialized {
			occ.Status = OccurrenceDropped
		}
	}
	return nil
}

// ListOccurrences 返回系列当前可见的发生点，按原始时刻升序。
func (r *CalendarSeriesExceptionRegistry) ListOccurrences(seriesID string) []Occurrence {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return nil
	}
	out := make([]Occurrence, 0, len(st.occurrences))
	for _, occ := range st.occurrences {
		if occ.Status == OccurrenceDropped {
			continue
		}
		out = append(out, *occ)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].OriginalAt < out[j].OriginalAt })
	return out
}

// ResolveOccurrence 返回单个发生点在例外之后的当前状态。
func (r *CalendarSeriesExceptionRegistry) ResolveOccurrence(seriesID string, originalAt int64) (Occurrence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return Occurrence{}, ErrSeriesUnknown
	}
	occ, ok := st.occurrences[originalAt]
	if !ok {
		return Occurrence{}, ErrOccurrenceUnknown
	}
	if occ.Status == OccurrenceDropped {
		return Occurrence{}, ErrOccurrenceDropped
	}
	return *occ, nil
}

// ExplainException 返回某条发生点最新的例外记录。
func (r *CalendarSeriesExceptionRegistry) ExplainException(seriesID string, originalAt int64) (ExceptionRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return ExceptionRecord{}, ErrSeriesUnknown
	}
	rec, ok := st.exceptions[originalAt]
	if !ok {
		return ExceptionRecord{}, ErrNoException
	}
	return *rec, nil
}

// Series 返回一条重复规则。
func (r *CalendarSeriesExceptionRegistry) Series(seriesID string) (Series, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return Series{}, ErrSeriesUnknown
	}
	return st.series, nil
}

// SeriesCount 返回已建立的系列数。
func (r *CalendarSeriesExceptionRegistry) SeriesCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.series)
}

// ExceptionCount 返回某个系列的例外记录条数。
func (r *CalendarSeriesExceptionRegistry) ExceptionCount(seriesID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return 0
	}
	return len(st.exceptions)
}

// OccurrenceAt 按原始时刻查找发生点。
func (r *CalendarSeriesExceptionRegistry) OccurrenceAt(seriesID string, originalAt int64) (Occurrence, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.series[seriesID]
	if !ok {
		return Occurrence{}, false
	}
	occ, ok := st.occurrences[originalAt]
	if !ok || occ.Status == OccurrenceDropped {
		return Occurrence{}, false
	}
	return *occ, true
}
