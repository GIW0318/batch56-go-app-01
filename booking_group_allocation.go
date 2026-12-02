package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// GroupAllocation 负责团体名额派生、单退重算与整单先冻后逐放。
type GroupAllocation struct {
	Group GroupBooking
}

// NewGroupBooking 建立一个团体预约。
func NewGroupBooking(groupID, leaderID string, capacity int, unitPriceCents int64, discountBPS int) (*GroupAllocation, error) {
	return &GroupAllocation{}, nil
}

// Confirm 把团体从组建推进到已确认。
func (a *GroupAllocation) Confirm() error { return errNotImplemented }

// AddMember 为成员派生一个名额。
func (a *GroupAllocation) AddMember(memberID string) (MemberSeat, error) {
	return MemberSeat{}, errNotImplemented
}

// RemoveMember 在组建期移除成员。
func (a *GroupAllocation) RemoveMember(memberID string) (int, error) {
	return 0, errNotImplemented
}

// ReplaceMember 在截止前更换名额绑定人。
func (a *GroupAllocation) ReplaceMember(seq int, newHolder string) (MemberSeat, error) {
	return MemberSeat{}, errNotImplemented
}

// RecomputeGroupFee 按剩余有效名额重算团体费用。
func (a *GroupAllocation) RecomputeGroupFee() (int64, error) {
	return 0, errNotImplemented
}

// CancelMember 取消单个成员并只释放该成员的名额。
func (a *GroupAllocation) CancelMember(memberID string) (CancelResult, error) {
	return CancelResult{}, errNotImplemented
}

// CancelGroup 整单取消，先冻结全部名额再逐个释放。
func (a *GroupAllocation) CancelGroup(release func(seq int) error) (CancelGroupResult, error) {
	return CancelGroupResult{}, errNotImplemented
}

// SettleRemaining 结算剩余有效名额。
func (a *GroupAllocation) SettleRemaining() (Settlement, error) {
	return Settlement{}, errNotImplemented
}

// Seat 按名额序号返回名额。
func (a *GroupAllocation) Seat(seq int) (MemberSeat, error) {
	return MemberSeat{}, errNotImplemented
}

// Seats 按名额序号返回全部名额。
func (a *GroupAllocation) Seats() []MemberSeat { return nil }

// UsedCapacity 返回已被占用的团体容量。
func (a *GroupAllocation) UsedCapacity() int { return 0 }

// State 返回团体状态。
func (a *GroupAllocation) State() string { return "" }

// CloseReplacementWindow 关闭成员替换窗口。
func (a *GroupAllocation) CloseReplacementWindow() error { return errNotImplemented }

// HolderHistory 返回某个名额的历史持有人。
func (a *GroupAllocation) HolderHistory(seq int) []string { return nil }

// PendingAdjustment 返回下一期需要调整的金额。
func (a *GroupAllocation) PendingAdjustment() int64 { return 0 }
