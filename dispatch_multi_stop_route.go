package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRoute    = errors.New("invalid route")
	ErrInvalidWindow   = errors.New("invalid stop window")
	ErrRouteDeparted   = errors.New("route has departed")
	ErrInvalidSegment  = errors.New("invalid segment")
	ErrSegmentLocked   = errors.New("stop belongs to a departed segment")
	ErrInvalidOrder    = errors.New("order must be a permutation of the pending stops")
	ErrWindowViolation = errors.New("proposed order violates a stop window")
	ErrStopUnknown     = errors.New("stop not found")
	ErrOutOfOrder      = errors.New("stop cannot be arrived out of visit order")
	ErrNotArrived      = errors.New("referenced stop has not arrived")
)

const (
	StopPending = "pending"
	StopArrived = "arrived"

	RoutePlanned  = "planned"
	RouteDeparted = "departed"
	RouteFinished = "completed"
)

// StopWindow 是配送站点的时间窗与到达记录。
type StopWindow struct {
	Seq           int
	StopID        string
	OpenMinute    int
	CloseMinute   int
	PlannedMinute int
	ActualMinute  int
	State         string
}

// ReorderPlan 是对未出发段站点提出的访问顺序。
type ReorderPlan struct {
	Order []int
}

// DeliveryRoute 是路线的身份与行进参数。
type DeliveryRoute struct {
	RouteID     string
	StartMinute int
	HopMinutes  int
}

// MultiStopRoute 负责多点配送的改道校验与到站顺延。
type MultiStopRoute struct {
	DeliveryRoute
}

// NewRoute 建立一条多点配送路线。
func NewRoute(routeID string, startMinute, hopMinutes int) (*MultiStopRoute, error) {
	return &MultiStopRoute{}, nil
}

// AddStop 在路线末尾追加站点。
func (r *MultiStopRoute) AddStop(stopID string, openMinute, closeMinute int) (StopWindow, error) {
	return StopWindow{}, errNotImplemented
}

// LockDepartedSegment 锁定已出发段。
func (r *MultiStopRoute) LockDepartedSegment(upToSeq int) error { return errNotImplemented }

// ProposeReorder 提出未出发段的改道顺序。
func (r *MultiStopRoute) ProposeReorder(order []int) (ReorderPlan, error) {
	return ReorderPlan{}, errNotImplemented
}

// ValidateRemaining 重新校验全部后续站点的时间窗。
func (r *MultiStopRoute) ValidateRemaining(plan ReorderPlan) error { return errNotImplemented }

// ApplyReorder 整次应用改道或整次拒绝。
func (r *MultiStopRoute) ApplyReorder(plan ReorderPlan) (ReorderPlan, error) {
	return ReorderPlan{}, errNotImplemented
}

// ArriveStop 记录某个站点的实际到达时刻。
func (r *MultiStopRoute) ArriveStop(seq, atMinute int) (StopWindow, error) {
	return StopWindow{}, errNotImplemented
}

// ShiftWindows 按实际到达顺延后续站点的时间窗。
func (r *MultiStopRoute) ShiftWindows(fromSeq int) ([]StopWindow, error) {
	return nil, errNotImplemented
}

// Stop 按序号返回站点。
func (r *MultiStopRoute) Stop(seq int) (StopWindow, error) { return StopWindow{}, errNotImplemented }

// Stops 按访问顺序返回全部站点。
func (r *MultiStopRoute) Stops() []StopWindow { return nil }

// Order 返回当前访问顺序上的站点标识。
func (r *MultiStopRoute) Order() []string { return nil }

// LockedPrefix 返回已出发段的最大序号。
func (r *MultiStopRoute) LockedPrefix() int { return 0 }

// State 返回路线状态。
func (r *MultiStopRoute) State() string { return "" }
