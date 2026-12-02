package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrUnknownReservation 表示预约标识不存在。
	ErrUnknownReservation = errors.New("unknown reservation")
	// ErrAlreadyDecided 表示预约已有终态，不能再次确认或顺延。
	ErrAlreadyDecided = errors.New("reservation already decided")
	// ErrDeadlinePassed 表示已经超过确认截止时刻。
	ErrDeadlinePassed = errors.New("confirmation deadline passed")
	// ErrNotReleased 表示预约不处于已释放状态。
	ErrNotReleased = errors.New("reservation not released")
)

// ClosureSpan 表示一段闭馆时间，左闭右开，单位为秒。
type ClosureSpan struct {
	Start int64
	End   int64
}

// ConfirmationDeadline 维护待确认预约的确认窗口、闭馆扣除与释放栅栏。
type ConfirmationDeadline struct {
	mu            sync.Mutex
	windowSeconds int64
	nextSeq       int64
	fence         uint64
	refundCount   int
	reservations  map[string]*pendingReservation
}

type pendingReservation struct {
	id      string
	seq     int64
	created int64
	expire  int64
	spans   []ClosureSpan
	state   string
	refunds int
}

// NewDeadlineBoard 用确认窗口分钟数创建预约看板。
func NewDeadlineBoard(confirmWindowMinutes int) *ConfirmationDeadline {
	windowSeconds := int64(confirmWindowMinutes) * 60
	if windowSeconds < 0 {
		windowSeconds = 0
	}
	return &ConfirmationDeadline{
		windowSeconds: windowSeconds,
		reservations:  make(map[string]*pendingReservation),
	}
}

// CreatePending 创建一条待确认预约，返回确认截止时刻。
func (b *ConfirmationDeadline) CreatePending(id string, createdAt int64, closures []ClosureSpan) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if id == "" {
		return 0, ErrUnknownReservation
	}
	if _, exists := b.reservations[id]; exists {
		return 0, ErrAlreadyDecided
	}
	spans, ok := normalizeClosures(createdAt, closures)
	if !ok {
		return 0, ErrDeadlinePassed
	}

	b.nextSeq++
	expire := deadlineAfterClosures(createdAt, b.windowSeconds, spans)
	b.reservations[id] = &pendingReservation{
		id:      id,
		seq:     b.nextSeq,
		created: createdAt,
		expire:  expire,
		spans:   spans,
		state:   "pending",
	}
	return expire, nil
}

// ExtendByClosure 把一段闭馆时间并入预约，返回顺延后的截止时刻。
func (b *ConfirmationDeadline) ExtendByClosure(id string, closure ClosureSpan) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	reservation, ok := b.reservations[id]
	if !ok {
		return 0, ErrUnknownReservation
	}
	if reservation.state != "pending" {
		return 0, ErrAlreadyDecided
	}

	combined, ok := normalizeClosures(reservation.created, append(reservation.spans, closure))
	if !ok {
		return 0, ErrDeadlinePassed
	}
	reservation.spans = combined
	reservation.expire = deadlineAfterClosures(reservation.created, b.windowSeconds, combined)
	return reservation.expire, nil
}

// Confirm 在截止时刻前确认预约。
func (b *ConfirmationDeadline) Confirm(id string, at int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	reservation, ok := b.reservations[id]
	if !ok {
		return ErrUnknownReservation
	}
	if reservation.state != "pending" {
		return ErrAlreadyDecided
	}
	if at < reservation.created {
		return ErrDeadlinePassed
	}
	if at > reservation.expire {
		return ErrDeadlinePassed
	}

	reservation.state = "confirmed"
	b.fence++
	return nil
}

// SweepExpired 扫描并释放已经到期的待确认预约，返回本次释放的预约标识。
func (b *ConfirmationDeadline) SweepExpired(now int64) []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	released := make([]*pendingReservation, 0)
	for _, reservation := range b.reservations {
		if reservation.state == "pending" && reservation.expire <= now {
			released = append(released, reservation)
		}
	}
	if len(released) == 0 {
		return []string{}
	}

	sort.Slice(released, func(i, j int) bool {
		return released[i].seq < released[j].seq
	})

	ids := make([]string, 0, len(released))
	for _, reservation := range released {
		reservation.state = "released"
		ids = append(ids, reservation.id)
	}
	b.fence++
	return ids
}

// RejectLateConfirm 处理已释放预约的迟到确认。
func (b *ConfirmationDeadline) RejectLateConfirm(id string, at int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	reservation, ok := b.reservations[id]
	if !ok {
		return ErrUnknownReservation
	}
	if reservation.state != "released" {
		return ErrNotReleased
	}

	reservation.state = "rejected"
	if reservation.refunds == 0 {
		reservation.refunds = 1
		b.refundCount++
	}
	b.fence++
	return nil
}

// RefundOnce 为已释放预约生成退款单，重复调用只生成一笔。
func (b *ConfirmationDeadline) RefundOnce(id string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	reservation, ok := b.reservations[id]
	if !ok {
		return false, ErrUnknownReservation
	}
	if reservation.refunds > 0 {
		return false, nil
	}
	if reservation.state != "released" {
		return false, ErrNotReleased
	}

	reservation.refunds = 1
	b.refundCount++
	return true, nil
}

// FenceVersion 返回当前释放栅栏版本。
func (b *ConfirmationDeadline) FenceVersion() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.fence
}

// Status 返回预约当前状态。
func (b *ConfirmationDeadline) Status(id string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if reservation, ok := b.reservations[id]; ok {
		return reservation.state
	}
	return ""
}

// DeadlineOf 返回预约的确认截止时刻。
func (b *ConfirmationDeadline) DeadlineOf(id string) (int64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if reservation, ok := b.reservations[id]; ok {
		return reservation.expire, true
	}
	return 0, false
}

// SeqOf 返回预约占用的序号。
func (b *ConfirmationDeadline) SeqOf(id string) (int64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if reservation, ok := b.reservations[id]; ok {
		return reservation.seq, true
	}
	return 0, false
}

// PendingCount 返回仍处于待确认状态的预约数。
func (b *ConfirmationDeadline) PendingCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	count := 0
	for _, reservation := range b.reservations {
		if reservation.state == "pending" {
			count++
		}
	}
	return count
}

// RefundCount 返回已生成的退款单总数。
func (b *ConfirmationDeadline) RefundCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.refundCount
}

func normalizeClosures(createdAt int64, closures []ClosureSpan) ([]ClosureSpan, bool) {
	normalized := make([]ClosureSpan, 0, len(closures))
	for _, closure := range closures {
		if closure.End < closure.Start {
			return nil, false
		}
		if closure.End == closure.Start || closure.End <= createdAt {
			continue
		}
		start := closure.Start
		if start < createdAt {
			start = createdAt
		}
		normalized = append(normalized, ClosureSpan{Start: start, End: closure.End})
	}
	if len(normalized) == 0 {
		return nil, true
	}

	sort.Slice(normalized, func(i, j int) bool {
		if normalized[i].Start == normalized[j].Start {
			return normalized[i].End < normalized[j].End
		}
		return normalized[i].Start < normalized[j].Start
	})

	merged := make([]ClosureSpan, 0, len(normalized))
	for _, closure := range normalized {
		last := len(merged) - 1
		if last >= 0 && closure.Start <= merged[last].End {
			if closure.End > merged[last].End {
				merged[last].End = closure.End
			}
			continue
		}
		merged = append(merged, closure)
	}
	return merged, true
}

func deadlineAfterClosures(createdAt, windowSeconds int64, closures []ClosureSpan) int64 {
	cursor := createdAt
	remaining := windowSeconds
	for _, closure := range closures {
		if closure.End <= cursor {
			continue
		}
		deadline := cursor + remaining
		if closure.Start >= deadline {
			break
		}
		if closure.Start > cursor {
			remaining -= closure.Start - cursor
		}
		cursor = closure.End
	}
	return cursor + remaining
}
