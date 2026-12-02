package task

import (
	"errors"
	"sync"
)

var (
	ErrInvalidBooking    = errors.New("invalid booking parameters")
	ErrGroupFull         = errors.New("group capacity exhausted")
	ErrDuplicateMember   = errors.New("member already in group")
	ErrMemberUnknown     = errors.New("member not found in group")
	ErrSeatUnknown       = errors.New("seat not found")
	ErrGroupState        = errors.New("group state does not allow this operation")
	ErrReplacementClosed = errors.New("replacement window is closed")
)

const (
	GroupDraft         = "draft"
	GroupConfirmed     = "confirmed"
	GroupPartial       = "partial_cancelled"
	GroupCancelling    = "cancelling"
	GroupPendingManual = "pending_manual"
	GroupClosed        = "closed"

	SeatActive        = "active"
	SeatCancelled     = "cancelled"
	SeatPendingManual = "pending_manual"
)

// GroupBooking 记录团体身份与团体层统一持有的容量。
type GroupBooking struct {
	GroupID        string
	LeaderID       string
	Capacity       int
	UnitPriceCents int64
	DiscountBPS    int
}

// MemberSeat 是团体下派生出的成员名额。
type MemberSeat struct {
	Seq      int
	MemberID string
	Holder   string
	Status   string
}

// CancelResult 是单个成员取消后的名额与费用结果。
type CancelResult struct {
	MemberID      string
	ReleasedSeq   int
	Remaining     int
	GroupFeeCents int64
}

// CancelGroupResult 是整单取消逐名额释放的结果。
type CancelGroupResult struct {
	ReleasedSeqs []int
	PendingSeqs  []int
	State        string
}

// Settlement 是剩余名额的结算结果。
type Settlement struct {
	ActiveSeats int
	AmountCents int64
}

// groupSeat 是内部名额记录，序号一经分配不再复用，持有人历史按名额保留。
type groupSeat struct {
	seq      int
	memberID string
	holder   string
	status   string
	holders  []string
}

// GroupAllocation 负责团体名额派生、单退重算与整单先冻后逐放。
//
// 容量只在 Group.Capacity 团体层持有：已用容量始终等于有效（active）名额数，
// 成员取消只把自己的名额置为已取消并释放该名额，绝不回写团体上限。
type GroupAllocation struct {
	Group GroupBooking

	mu            sync.Mutex
	state         string
	seats         map[int]*groupSeat
	seqOrder      []int
	memberSeat    map[string]int
	nextSeq       int
	windowOpen    bool
	feeCents      int64
	pendingAdjust int64
	pendingSeqs   []int
}

// NewGroupBooking 建立一个团体预约。
func NewGroupBooking(groupID, leaderID string, capacity int, unitPriceCents int64, discountBPS int) (*GroupAllocation, error) {
	if capacity <= 0 || unitPriceCents <= 0 || discountBPS < 0 || discountBPS > 10000 {
		return nil, ErrInvalidBooking
	}
	return &GroupAllocation{
		Group: GroupBooking{
			GroupID:        groupID,
			LeaderID:       leaderID,
			Capacity:       capacity,
			UnitPriceCents: unitPriceCents,
			DiscountBPS:    discountBPS,
		},
		state:      GroupDraft,
		seats:      make(map[int]*groupSeat),
		memberSeat: make(map[string]int),
		nextSeq:    1,
		windowOpen: true,
	}, nil
}

// Confirm 把团体从组建推进到已确认。
// 处于待人工状态时它是人工确认闸门：人工处理完毕的转人工名额落账为已取消，
// 若已无有效名额则团体关闭，否则回到已确认，由后续显式 CancelGroup 续放，
// 系统本身不会自动重试整单取消。
func (a *GroupAllocation) Confirm() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	switch a.state {
	case GroupDraft:
		a.state = GroupConfirmed
		a.feeCents = a.computeFeeLocked()
		return nil
	case GroupPendingManual:
		for _, seq := range a.pendingSeqs {
			if seat := a.seats[seq]; seat != nil && seat.status == SeatPendingManual {
				seat.status = SeatCancelled
			}
		}
		a.pendingSeqs = nil
		a.feeCents = a.computeFeeLocked()
		if a.countActiveLocked() == 0 {
			a.state = GroupClosed
		} else {
			a.state = GroupConfirmed
		}
		return nil
	default:
		return ErrGroupState
	}
}

// AddMember 按到达顺序分配名额序号，序号从 1 递增且不复用。
// 容量判定与名额写入在同一临界区完成，并发调用不会超卖。
func (a *GroupAllocation) AddMember(memberID string) (MemberSeat, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.rosterOpenLocked() {
		return MemberSeat{}, ErrGroupState
	}
	if _, exists := a.memberSeat[memberID]; exists {
		return MemberSeat{}, ErrDuplicateMember
	}
	if a.countActiveLocked() >= a.Group.Capacity {
		return MemberSeat{}, ErrGroupFull
	}

	seq := a.nextSeq
	a.nextSeq++
	seat := &groupSeat{
		seq:      seq,
		memberID: memberID,
		holder:   memberID,
		status:   SeatActive,
		holders:  []string{memberID},
	}
	a.seats[seq] = seat
	a.seqOrder = append(a.seqOrder, seq)
	a.memberSeat[memberID] = seq
	a.feeCents = a.computeFeeLocked()
	return a.viewLocked(seat), nil
}

// RemoveMember 在组建期整条移除名额，返回移除后的剩余名额数。
// 确认之后的成员退出必须走 CancelMember 流程。
func (a *GroupAllocation) RemoveMember(memberID string) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.state != GroupDraft {
		return 0, ErrGroupState
	}
	seq, exists := a.memberSeat[memberID]
	if !exists {
		return 0, ErrMemberUnknown
	}
	seat := a.seats[seq]
	if seat == nil || seat.status != SeatActive {
		return 0, ErrGroupState
	}

	delete(a.seats, seq)
	delete(a.memberSeat, memberID)
	for i, orderSeq := range a.seqOrder {
		if orderSeq == seq {
			a.seqOrder = append(a.seqOrder[:i], a.seqOrder[i+1:]...)
			break
		}
	}
	a.feeCents = a.computeFeeLocked()
	return len(a.seqOrder), nil
}

// ReplaceMember 在替换窗口内只更换名额绑定人：序号、团体身份与占用容量不变，
// 新持有人追加到该名额的历史持有人记录。
func (a *GroupAllocation) ReplaceMember(seq int, newHolder string) (MemberSeat, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.windowOpen {
		return MemberSeat{}, ErrReplacementClosed
	}
	if !a.rosterOpenLocked() {
		return MemberSeat{}, ErrGroupState
	}
	seat := a.seats[seq]
	if seat == nil {
		return MemberSeat{}, ErrSeatUnknown
	}
	if seat.status != SeatActive {
		return MemberSeat{}, ErrGroupState
	}

	seat.holder = newHolder
	seat.holders = append(seat.holders, newHolder)
	return a.viewLocked(seat), nil
}

// RecomputeGroupFee 按剩余有效名额重算团体费用：单价 × 有效名额，
// 再按团体折扣折让，结果以分为单位并作为列表展示与本期账单的唯一口径。
func (a *GroupAllocation) RecomputeGroupFee() (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.feeCents = a.computeFeeLocked()
	return a.feeCents, nil
}

// CancelMember 取消单个成员：仅将该成员的名额置为已取消并释放该名额，
// 团体容量原值与其他名额、序号均不动；费用按剩余有效名额重算，
// 本次取消产生的折扣差额累计到 PendingAdjustment，不向客户追回。
func (a *GroupAllocation) CancelMember(memberID string) (CancelResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.rosterOpenLocked() {
		return CancelResult{}, ErrGroupState
	}
	seq, exists := a.memberSeat[memberID]
	if !exists {
		return CancelResult{}, ErrMemberUnknown
	}
	seat := a.seats[seq]
	if seat == nil {
		return CancelResult{}, ErrMemberUnknown
	}
	if seat.status == SeatCancelled {
		return CancelResult{
			MemberID:      memberID,
			ReleasedSeq:   seq,
			Remaining:     a.countActiveLocked(),
			GroupFeeCents: a.feeCents,
		}, nil
	}
	if seat.status != SeatActive {
		return CancelResult{}, ErrGroupState
	}

	activeBefore := a.countActiveLocked()
	feeBefore := a.feeForActiveLocked(activeBefore)
	discountBefore := int64(activeBefore)*a.Group.UnitPriceCents - feeBefore

	seat.status = SeatCancelled
	if a.state == GroupConfirmed {
		a.state = GroupPartial
	}

	activeAfter := activeBefore - 1
	feeAfter := a.feeForActiveLocked(activeAfter)
	discountAfter := int64(activeAfter)*a.Group.UnitPriceCents - feeAfter
	if discountDelta := discountBefore - discountAfter; discountDelta > 0 {
		a.pendingAdjust += discountDelta
	}
	a.feeCents = feeAfter

	return CancelResult{
		MemberID:      memberID,
		ReleasedSeq:   seq,
		Remaining:     activeAfter,
		GroupFeeCents: feeAfter,
	}, nil
}

// CancelGroup 整单取消：先在临界区内冻结全部有效名额并固定升序释放计划，
// 再按名额序号升序逐个调用释放函数。全部成功则团体关闭、占用容量归零；
// 某个名额失败时该名额转待人工、团体进入待人工状态，已释放名额不回滚，
// 也不退回已确认，等待人工经 Confirm 确认后再显式续放。
func (a *GroupAllocation) CancelGroup(release func(seq int) error) (CancelGroupResult, error) {
	if release == nil {
		return CancelGroupResult{}, ErrInvalidBooking
	}

	a.mu.Lock()
	if !a.rosterOpenLocked() {
		state := a.state
		a.mu.Unlock()
		return CancelGroupResult{State: state}, ErrGroupState
	}
	plan := make([]int, 0, len(a.seqOrder))
	for _, seq := range a.seqOrder {
		if seat := a.seats[seq]; seat != nil && seat.status == SeatActive {
			plan = append(plan, seq)
		}
	}
	a.state = GroupCancelling
	released := make([]int, 0, len(plan))
	a.mu.Unlock()

	for _, seq := range plan {
		if err := release(seq); err != nil {
			a.mu.Lock()
			if seat := a.seats[seq]; seat != nil && seat.status == SeatActive {
				seat.status = SeatPendingManual
			}
			a.pendingSeqs = append(a.pendingSeqs, seq)
			a.state = GroupPendingManual
			a.feeCents = a.computeFeeLocked()
			result := CancelGroupResult{
				ReleasedSeqs: append([]int(nil), released...),
				PendingSeqs:  []int{seq},
				State:        GroupPendingManual,
			}
			a.mu.Unlock()
			return result, nil
		}

		a.mu.Lock()
		if seat := a.seats[seq]; seat != nil {
			seat.status = SeatCancelled
		}
		released = append(released, seq)
		a.feeCents = a.computeFeeLocked()
		a.mu.Unlock()
	}

	a.mu.Lock()
	a.state = GroupClosed
	a.pendingSeqs = nil
	a.feeCents = a.computeFeeLocked()
	result := CancelGroupResult{
		ReleasedSeqs: append([]int(nil), released...),
		PendingSeqs:  []int{},
		State:        GroupClosed,
	}
	a.mu.Unlock()
	return result, nil
}

// SettleRemaining 汇总剩余有效名额数与应结金额；已取消名额不参与，
// 结算本身不改变团体状态，也不释放名额。
func (a *GroupAllocation) SettleRemaining() (Settlement, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	active := a.countActiveLocked()
	a.feeCents = a.feeForActiveLocked(active)
	return Settlement{ActiveSeats: active, AmountCents: a.feeCents}, nil
}

// Seat 按名额序号返回名额快照。
func (a *GroupAllocation) Seat(seq int) (MemberSeat, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	seat := a.seats[seq]
	if seat == nil {
		return MemberSeat{}, ErrSeatUnknown
	}
	return a.viewLocked(seat), nil
}

// Seats 按名额序号升序返回全部名额快照。
func (a *GroupAllocation) Seats() []MemberSeat {
	a.mu.Lock()
	defer a.mu.Unlock()
	seats := make([]MemberSeat, 0, len(a.seqOrder))
	for _, seq := range a.seqOrder {
		if seat := a.seats[seq]; seat != nil {
			seats = append(seats, a.viewLocked(seat))
		}
	}
	return seats
}

// UsedCapacity 返回当前被有效名额占用的团体容量。
func (a *GroupAllocation) UsedCapacity() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.countActiveLocked()
}

// State 返回团体当前状态。
func (a *GroupAllocation) State() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

// CloseReplacementWindow 显式关闭替换窗口；关闭后替换被拒绝，历史持有人仍可查看。
func (a *GroupAllocation) CloseReplacementWindow() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.windowOpen = false
	return nil
}

// HolderHistory 返回某个名额按时间保留的全部历史持有人（首个为入组绑定人）。
func (a *GroupAllocation) HolderHistory(seq int) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	seat := a.seats[seq]
	if seat == nil {
		return nil
	}
	return append([]string(nil), seat.holders...)
}

// PendingAdjustment 返回成员取消产生、留待下一期调整的折扣差额（分）。
func (a *GroupAllocation) PendingAdjustment() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pendingAdjust
}

// rosterOpenLocked 报告团体是否仍接受名额写入类操作（加成员/单取消/替换）。
// 整单取消冻结、待人工与已关闭状态一律拒绝。
func (a *GroupAllocation) rosterOpenLocked() bool {
	switch a.state {
	case GroupDraft, GroupConfirmed, GroupPartial:
		return true
	default:
		return false
	}
}

func (a *GroupAllocation) countActiveLocked() int {
	active := 0
	for _, seq := range a.seqOrder {
		if seat := a.seats[seq]; seat != nil && seat.status == SeatActive {
			active++
		}
	}
	return active
}

// feeForActiveLocked 计算指定有效名额数下的折后团体费用（分，向下取整）。
func (a *GroupAllocation) feeForActiveLocked(active int) int64 {
	gross := int64(active) * a.Group.UnitPriceCents
	return gross * int64(10000-a.Group.DiscountBPS) / 10000
}

func (a *GroupAllocation) computeFeeLocked() int64 {
	return a.feeForActiveLocked(a.countActiveLocked())
}

func (a *GroupAllocation) viewLocked(seat *groupSeat) MemberSeat {
	return MemberSeat{
		Seq:      seat.seq,
		MemberID: seat.memberID,
		Holder:   seat.holder,
		Status:   seat.status,
	}
}
