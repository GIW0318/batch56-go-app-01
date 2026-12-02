package task

import "errors"

var (
	// errNotImplemented 标记尚未补齐的入口。
	errNotImplemented = errors.New("not implemented")

	// ErrUnknownReservation 表示预约标识不存在。
	ErrUnknownReservation = errors.New("unknown reservation")
	// ErrAlreadyDecided 表示预约已确认或已释放，不能再变更状态。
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
	windowSeconds int64
	nextSeq       int64
	fence         uint64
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
	return &ConfirmationDeadline{}
}

// CreatePending 创建一条待确认预约，返回确认截止时刻。
func (b *ConfirmationDeadline) CreatePending(id string, createdAt int64, closures []ClosureSpan) (int64, error) {
	return 0, errNotImplemented
}

// ExtendByClosure 把一段闭馆时间并入预约，返回顺延后的截止时刻。
func (b *ConfirmationDeadline) ExtendByClosure(id string, closure ClosureSpan) (int64, error) {
	return 0, errNotImplemented
}

// Confirm 在截止时刻前确认预约。
func (b *ConfirmationDeadline) Confirm(id string, at int64) error {
	return errNotImplemented
}

// SweepExpired 扫描并释放已经到期的待确认预约，返回本次释放的预约标识。
func (b *ConfirmationDeadline) SweepExpired(now int64) []string {
	return nil
}

// RejectLateConfirm 处理已释放预约的迟到确认。
func (b *ConfirmationDeadline) RejectLateConfirm(id string, at int64) error {
	return errNotImplemented
}

// RefundOnce 为已释放预约生成退款单，重复调用只生成一笔。
func (b *ConfirmationDeadline) RefundOnce(id string) (bool, error) {
	return false, errNotImplemented
}

// FenceVersion 返回当前释放栅栏版本。
func (b *ConfirmationDeadline) FenceVersion() uint64 {
	return 0
}

// Status 返回预约当前状态。
func (b *ConfirmationDeadline) Status(id string) string {
	return ""
}

// DeadlineOf 返回预约的确认截止时刻。
func (b *ConfirmationDeadline) DeadlineOf(id string) (int64, bool) {
	return 0, false
}

// SeqOf 返回预约占用的序号。
func (b *ConfirmationDeadline) SeqOf(id string) (int64, bool) {
	return 0, false
}

// PendingCount 返回仍处于待确认状态的预约数。
func (b *ConfirmationDeadline) PendingCount() int {
	return 0
}

// RefundCount 返回已生成的退款单总数。
func (b *ConfirmationDeadline) RefundCount() int {
	return 0
}
