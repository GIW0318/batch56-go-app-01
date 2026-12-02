package task

import (
	"errors"
	"sync"
)

var (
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
	mu       sync.Mutex
	stops    []*StopWindow
	departed int
	arrived  int
	state    string
	applied  []int
}

// NewRoute 建立一条多点配送路线。
func NewRoute(routeID string, startMinute, hopMinutes int) (*MultiStopRoute, error) {
	if routeID == "" || startMinute < 0 || hopMinutes <= 0 {
		return nil, ErrInvalidRoute
	}
	return &MultiStopRoute{
		DeliveryRoute: DeliveryRoute{
			RouteID:     routeID,
			StartMinute: startMinute,
			HopMinutes:  hopMinutes,
		},
		state: RoutePlanned,
	}, nil
}

// AddStop 在路线末尾追加站点。
func (r *MultiStopRoute) AddStop(stopID string, openMinute, closeMinute int) (StopWindow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.departed > 0 {
		return StopWindow{}, ErrRouteDeparted
	}
	if openMinute < 0 || closeMinute < 0 || openMinute > closeMinute {
		return StopWindow{}, ErrInvalidWindow
	}
	seq := len(r.stops) + 1
	stop := &StopWindow{
		Seq:           seq,
		StopID:        stopID,
		OpenMinute:    openMinute,
		CloseMinute:   closeMinute,
		PlannedMinute: r.StartMinute + r.HopMinutes*seq,
		ActualMinute:  -1,
		State:         StopPending,
	}
	r.stops = append(r.stops, stop)
	return *stop, nil
}

// LockDepartedSegment 锁定已出发段。
func (r *MultiStopRoute) LockDepartedSegment(upToSeq int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if upToSeq <= 0 || upToSeq > len(r.stops) {
		return ErrInvalidSegment
	}
	if upToSeq > r.departed {
		r.departed = upToSeq
	}
	r.refreshState()
	return nil
}

// ProposeReorder 提出未出发段的改道顺序。
func (r *MultiStopRoute) ProposeReorder(order []int) (ReorderPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validatePlanLocked(order); err != nil {
		return ReorderPlan{}, err
	}
	return ReorderPlan{Order: append([]int(nil), order...)}, nil
}

// ValidateRemaining 重新校验全部后续站点的时间窗。
func (r *MultiStopRoute) ValidateRemaining(plan ReorderPlan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validatePlanLocked(plan.Order); err != nil {
		return err
	}
	if _, err := r.simulateLocked(plan.Order); err != nil {
		return err
	}
	return nil
}

// ApplyReorder 整次应用改道或整次拒绝。
func (r *MultiStopRoute) ApplyReorder(plan ReorderPlan) (ReorderPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validatePlanLocked(plan.Order); err != nil {
		return ReorderPlan{}, err
	}
	planned, err := r.simulateLocked(plan.Order)
	if err != nil {
		return ReorderPlan{}, err
	}

	// 同一份方案重复提交：结果保持一致，不因调用次数再次改写路线。
	if intsEqual(plan.Order, r.applied) {
		return ReorderPlan{Order: append([]int(nil), plan.Order...)}, nil
	}

	// 校验已完整通过，此处才一次性改写未出发段；此前路线未发生任何变化。
	pendingCount := len(r.stops) - r.departed
	rebuilt := make([]*StopWindow, 0, len(r.stops))
	rebuilt = append(rebuilt, r.stops[:r.departed]...)
	for i := 0; i < pendingCount; i++ {
		stop := r.stops[plan.Order[i]-1]
		stop.Seq = r.departed + i + 1
		stop.PlannedMinute = planned[i]
		rebuilt = append(rebuilt, stop)
	}
	r.stops = rebuilt
	r.applied = append([]int(nil), plan.Order...)

	applied := make([]int, pendingCount)
	for i, stop := range r.stops[r.departed:] {
		applied[i] = stop.Seq
	}
	return ReorderPlan{Order: applied}, nil
}

// ArriveStop 记录某个站点的实际到达时刻。
func (r *MultiStopRoute) ArriveStop(seq, atMinute int) (StopWindow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if seq <= 0 || seq > len(r.stops) {
		return StopWindow{}, ErrStopUnknown
	}
	if seq <= r.arrived {
		// 重复上报：只更新实际到达时刻，不新增记录、不重复推进已出发段。
		stop := r.stops[seq-1]
		stop.ActualMinute = atMinute
		return *stop, nil
	}
	if seq != r.arrived+1 {
		return StopWindow{}, ErrOutOfOrder
	}
	stop := r.stops[seq-1]
	stop.ActualMinute = atMinute
	stop.State = StopArrived
	r.arrived++
	if r.departed < r.arrived {
		r.departed = r.arrived
	}
	r.refreshState()
	return *stop, nil
}

// ShiftWindows 按实际到达顺延后续站点的时间窗。
func (r *MultiStopRoute) ShiftWindows(fromSeq int) ([]StopWindow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if fromSeq <= 0 || fromSeq > len(r.stops) {
		return nil, ErrStopUnknown
	}
	stop := r.stops[fromSeq-1]
	if stop.ActualMinute < 0 || stop.State != StopArrived {
		return nil, ErrNotArrived
	}

	offset := stop.ActualMinute - stop.PlannedMinute
	shifted := make([]StopWindow, 0, len(r.stops)-fromSeq)
	for _, later := range r.stops[fromSeq:] {
		// 窗口整体平移：两个边界与计划时刻使用同一偏移，顺序不变。
		later.OpenMinute += offset
		later.CloseMinute += offset
		later.PlannedMinute += offset
		shifted = append(shifted, *later)
	}
	return shifted, nil
}

// Stop 按序号返回站点。
func (r *MultiStopRoute) Stop(seq int) (StopWindow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if seq <= 0 || seq > len(r.stops) {
		return StopWindow{}, ErrStopUnknown
	}
	return *r.stops[seq-1], nil
}

// Stops 按访问顺序返回全部站点。
func (r *MultiStopRoute) Stops() []StopWindow {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]StopWindow, len(r.stops))
	for i, stop := range r.stops {
		out[i] = *stop
	}
	return out
}

// Order 返回当前访问顺序上的站点标识。
func (r *MultiStopRoute) Order() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.stops))
	for i, stop := range r.stops {
		out[i] = stop.StopID
	}
	return out
}

// LockedPrefix 返回已出发段的最大序号。
func (r *MultiStopRoute) LockedPrefix() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.departed
}

// State 返回路线状态。
func (r *MultiStopRoute) State() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// validatePlanLocked 校验方案恰好是未出发段序号的一个排列。
func (r *MultiStopRoute) validatePlanLocked(order []int) error {
	pendingCount := len(r.stops) - r.departed
	for _, seq := range order {
		if seq <= r.departed || seq > len(r.stops) {
			if seq >= 1 && seq <= r.departed {
				return ErrSegmentLocked
			}
			return ErrInvalidOrder
		}
	}
	if len(order) != pendingCount {
		return ErrInvalidOrder
	}
	seen := make(map[int]bool, pendingCount)
	for _, seq := range order {
		if seen[seq] {
			return ErrInvalidOrder
		}
		seen[seq] = true
	}
	return nil
}

// simulateLocked 从最后一个已出发站点的计划时刻起，按方案顺序“先等窗再行进”逐站推算。
// 任一站点推算到达晚于关闭时刻即停止并返回 ErrWindowViolation。
func (r *MultiStopRoute) simulateLocked(order []int) ([]int, error) {
	clock := r.StartMinute
	if r.departed > 0 {
		clock = r.stops[r.departed-1].PlannedMinute
	}
	planned := make([]int, len(order))
	for i, seq := range order {
		clock += r.HopMinutes
		stop := r.stops[seq-1]
		if clock < stop.OpenMinute {
			clock = stop.OpenMinute
		}
		if clock > stop.CloseMinute {
			return nil, ErrWindowViolation
		}
		planned[i] = clock
	}
	return planned, nil
}

// refreshState 在锁内根据推进情况刷新路线状态。
func (r *MultiStopRoute) refreshState() {
	switch {
	case r.arrived >= len(r.stops) && len(r.stops) > 0:
		r.state = RouteFinished
	case r.departed > 0:
		r.state = RouteDeparted
	default:
		r.state = RoutePlanned
	}
}

func intsEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
