// 运力说明：区域运力、预占、跨区借额与到期归还口径
//
// 本文件是模块 gsb/batch56-go-app-dispatch-03 中 RegionCapacityLoan 的唯一
// 实现，修复“支援单从两边在途清单同时消失”和“上限下调后在途单被按新上限
// 重算而全部超载”两类问题。所有计数都从账本记录派生，任何状态转移都在同一把
// 互斥锁内完成，保证在途与预占共同计入区域上限、任何派单都不能穿透。
//
// 一、容量口径
//
//	区域已用运力 = 在途单量 + 预占单位数。
//	在途单量按订单“当前归属区域”统计，状态为 overflow 的超额订单仍挂在原区，
//	因此同时计入 InFlight 与 Overflow（Overflow 是 InFlight 的其中数）。
//	预占单位数 = ReserveCapacity 持有的预占 + 进行中借额在目标区尚未被派单
//	消耗的单位（Loan.Units - Loan.Used）。借额申请时按 units 一次性向目标区
//	真实预占；每派一单把一个已预占单位转为目标区在途，总占用不变、Loan.Used
//	加一。
//
// 二、登记与调整
//
//	AddRegion 只接受非空标识与正上限，重复登记报 ErrRegionExists；未登记区域
//	的一切操作报 ErrRegionNotFound。AdjustCapacity 只改后续预占/借额/回迁判定
//	使用的 Limit，不重算、不迁移已在途订单的归属与计数；下调到低于当前占用也
//	允许，但之后的新预占与新借额会因超限被拒。
//
// 三、借额与派单
//
//	CapLoan 按有序区域对 (fromRegion -> toRegion) 登记借额上限，借出方与借入
//	方不能相同、上限不能为负。RequestLoan 按 loanKey 幂等：同键且区域对、
//	单位数、期限完全相同返回原借额且不重复占用；同键条款不同报
//	ErrLoanKeyConflict。新键申请先受区域对上限约束（累计单位超过 cap 报
//	ErrLoanCapExceeded），再按目标区当前“在途+预占+本次单位”判定真实容量，
//	不足报 ErrCapacityExceeded。
//	DispatchCrossRegion 必须引用存在且区域对匹配的借额，借额关闭报
//	ErrLoanClosed，已用满报 ErrLoanExhausted，同一订单重复派单报
//	ErrOrderExists。派单成功后订单记入目标区并保留 HomeRegion=原区。
//
// 四、到期归还（ReturnLoan / ReturnDue 只触发尝试，不自动迁移）
//
//	ReturnDue(at) 只扫描 DueAt <= at 的未关闭借额并逐个执行归还尝试；订单
//	去向只由归还处理到该单那一刻原区（HomeRegion）的空位决定，与目标区是否
//	排满无关。ReturnLoan 逐个处理借额下的订单，并按派单顺序处理：
//
//	 1. 原区仍有空位（原区 InFlight+Reserved < Limit）：订单迁回原区，
//	    状态回到 dispatched；订单改挂原区后目标区对应在途自然释放，借额剩余
//	    未用预占单位随借额关闭一并释放；全部订单正常迁回时借额置
//	    LoanReturned（"returned"）。
//
//	 2. 原区已满：订单仍改记回原区并标为 OrderOverflow（Returned=false、
//	    Overflow=true），目标区对应在途同样释放；只要有一单超额，借额即转
//	    LoanOverflow（"overflow"）。LoanReturned 与 LoanOverflow 都是关闭
//	    态，重复 ReturnLoan 报 ErrLoanClosed，关闭借额也不能再派单。
//
// 五、归还失败后的三个业务问题
//
//	- 订单留在哪个区：留在原区 HomeRegion（即借额借出方 fromRegion），不再
//	  挂在借入目标区；它没有从任何一边的清单消失，OrdersIn(原区) 仍能查到。
//	- 借额转成什么状态：转成 LoanOverflow（"overflow"），表示该笔借额的归还
//	  已尝试但有订单因原区满额而超额留原；它与正常归还的 LoanReturned 一样
//	  关闭，不可重复归还、不可继续派单。
//	- 原区使用率怎样计入超额：超额订单同时计入 RegionUsage.InFlight 和
//	  RegionUsage.Overflow；原区容量占用按“在途（含超额订单）+ 预占”计算。
//	  因此超额订单继续顶住原区上限：原区新的 ReserveCapacity 会被
//	  ErrCapacityExceeded 拒绝，同一归还批次中后续订单的原区空位判定、以及
//	  以后借额订单回迁时的空位判定，都把超额订单计入占用，任何新派单/预占
//	  都不能穿透上限。超额订单可用 MarkOverflow 补记原因：未知订单报
//	  ErrOrderNotFound，对非 overflow 状态的订单补记报 ErrOrderNotOverflow。
//
// 六、快照与恢复
//
//	Snapshot 导出区域、持有中的预占、借额与订单的值拷贝（切片按登记/派单
//	顺序或标识排序，结果稳定）。Restore 先在临时结构上整体校验：区域标识非空
//	且 Limit>0、各类标识唯一、预占/借额/订单状态合法、引用的区域与借额完整、
//	借额 Used 不超过 Units；任一不合法返回 ErrBadSnapshot 且不覆盖当前账本，
//	全部通过后才在锁内整体替换。恢复后使用率、借额已用单位与订单原区归属均
//	与快照一致。

package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidRegion       = errors.New("invalid region")
	ErrRegionExists        = errors.New("region already exists")
	ErrRegionNotFound      = errors.New("region not found")
	ErrInvalidReservation  = errors.New("invalid capacity reservation")
	ErrReservationExists   = errors.New("reservation already exists")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrCapacityExceeded    = errors.New("region capacity exceeded")
	ErrInvalidLoan         = errors.New("invalid support loan")
	ErrLoanCapExceeded     = errors.New("support loan cap exceeded")
	ErrLoanKeyConflict     = errors.New("loan key already used with different terms")
	ErrLoanNotFound        = errors.New("support loan not found")
	ErrLoanClosed          = errors.New("support loan already closed")
	ErrLoanExhausted       = errors.New("support loan units exhausted")
	ErrOrderExists         = errors.New("order already dispatched")
	ErrOrderNotFound       = errors.New("order not found")
	ErrOrderNotOverflow    = errors.New("order is not in overflow state")
	ErrBadSnapshot         = errors.New("malformed region capacity snapshot")
)

// Reservation state values.
const (
	ReservationStateHeld = "held"
)

// Support loan state values.
const (
	LoanPending   = "pending"
	LoanBorrowed  = "borrowed"
	LoanReturning = "returning"
	LoanReturned  = "returned"
	LoanOverflow  = "overflow"
)

// Support order state values.
const (
	OrderDispatched = "dispatched"
	OrderOverflow   = "overflow"
)

// RegionUsage is the capacity picture of one region.
type RegionUsage struct {
	RegionID string
	Limit    int
	InFlight int
	Reserved int
	Overflow int
}

// CapacityReservation is one held unit inside a region.
type CapacityReservation struct {
	ID       string
	RegionID string
	OrderID  string
	State    string
}

// SupportLoan is one cross-region capacity loan.
type SupportLoan struct {
	Key        string
	FromRegion string
	ToRegion   string
	Units      int
	Used       int
	DueAt      int64
	State      string
}

// DispatchResult is the outcome of one cross-region dispatch.
type DispatchResult struct {
	OrderID    string
	HomeRegion string
	Region     string
	LoanKey    string
	Overflow   bool
}

// ReturnResult is the outcome of returning one support order.
type ReturnResult struct {
	OrderID  string
	LoanKey  string
	Region   string
	Returned bool
	Overflow bool
	Reason   string
}

// OverflowRecord is one recorded overflow of a support order.
type OverflowRecord struct {
	OrderID string
	Region  string
	Reason  string
}

// RegionState is the exported form of one region.
type RegionState struct {
	ID    string
	Limit int
}

// OrderState is the exported form of one dispatched order.
type OrderState struct {
	ID         string
	HomeRegion string
	Region     string
	LoanKey    string
	State      string
	Reason     string
}

// RegionSnapshot is the recoverable picture of the whole region book.
type RegionSnapshot struct {
	Regions      []RegionState
	Reservations []CapacityReservation
	Loans        []SupportLoan
	Orders       []OrderState
}

// regionRecord is the internal mutable form of one registered region.
type regionRecord struct {
	id    string
	limit int
}

// loanPair identifies one ordered lender->borrower region pair.
type loanPair struct {
	from string
	to   string
}

// RegionCapacityLoan keeps region capacity, reservations and support loans.
//
// A single mutex serializes every mutation and snapshot; usage counts are
// derived from the records instead of being kept as independent counters, so
// capacity, loan used units and order attribution can never drift apart.
type RegionCapacityLoan struct {
	mu sync.Mutex

	regions     map[string]*regionRecord
	regionOrder []string

	// reservations holds active (held) reservations keyed by globally unique ID.
	reservations map[string]CapacityReservation

	// caps is the registered maximum borrowed units for one ordered pair.
	caps map[loanPair]int

	// loans is keyed by the idempotent loan key.
	loans     map[string]*SupportLoan
	loanOrder []string

	// orders is keyed by the globally unique order ID.
	orders   map[string]*OrderState
	orderIDs []string
}

// NewRegionBook starts an empty region book.
func NewRegionBook() *RegionCapacityLoan {
	return &RegionCapacityLoan{
		regions:      make(map[string]*regionRecord),
		reservations: make(map[string]CapacityReservation),
		caps:         make(map[loanPair]int),
		loans:        make(map[string]*SupportLoan),
		orders:       make(map[string]*OrderState),
	}
}

// loanStateOpen reports whether a loan still holds convertible/releasable units.
func loanStateOpen(state string) bool {
	switch state {
	case LoanPending, LoanBorrowed, LoanReturning:
		return true
	default:
		return false
	}
}

// regionLimitLocked returns the current limit of a region, or zero when absent.
// The caller must hold b.mu.
func (b *RegionCapacityLoan) regionLimitLocked(regionID string) int {
	if region := b.regions[regionID]; region != nil {
		return region.limit
	}
	return 0
}

// inFlightLocked counts orders currently attached to regionID. Overflow orders
// stay attached to their home region, so they count as in-flight as well.
// The caller must hold b.mu.
func (b *RegionCapacityLoan) inFlightLocked(regionID string) int {
	count := 0
	for _, order := range b.orders {
		if order.Region == regionID {
			count++
		}
	}
	return count
}

// overflowLocked counts orders currently attached to regionID that are marked
// overflow. The caller must hold b.mu.
func (b *RegionCapacityLoan) overflowLocked(regionID string) int {
	count := 0
	for _, order := range b.orders {
		if order.Region == regionID && order.State == OrderOverflow {
			count++
		}
	}
	return count
}

// reservedLocked counts held capacity in regionID: standalone reservations
// plus the unconsumed units of every open loan targeting the region. Each loan
// unit was reserved in the target at RequestLoan time and each dispatch converts
// one such held unit into an in-flight order. The caller must hold b.mu.
func (b *RegionCapacityLoan) reservedLocked(regionID string) int {
	count := 0
	for _, reservation := range b.reservations {
		if reservation.RegionID == regionID && reservation.State == ReservationStateHeld {
			count++
		}
	}
	for _, loan := range b.loans {
		if loan.ToRegion == regionID && loanStateOpen(loan.State) {
			count += loan.Units - loan.Used
		}
	}
	return count
}

// occupancyLocked returns in-flight plus reserved units of one region.
// The caller must hold b.mu.
func (b *RegionCapacityLoan) occupancyLocked(regionID string) int {
	return b.inFlightLocked(regionID) + b.reservedLocked(regionID)
}

// usageLocked builds the public usage picture for a registered region.
// The caller must hold b.mu.
func (b *RegionCapacityLoan) usageLocked(regionID string) RegionUsage {
	return RegionUsage{
		RegionID: regionID,
		Limit:    b.regionLimitLocked(regionID),
		InFlight: b.inFlightLocked(regionID),
		Reserved: b.reservedLocked(regionID),
		Overflow: b.overflowLocked(regionID),
	}
}

// AddRegion registers one region with a hard capacity limit.
func (b *RegionCapacityLoan) AddRegion(regionID string, limit int) error {
	if regionID == "" || limit <= 0 {
		return ErrInvalidRegion
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.regions[regionID]; exists {
		return ErrRegionExists
	}
	b.regions[regionID] = &regionRecord{id: regionID, limit: limit}
	b.regionOrder = append(b.regionOrder, regionID)
	return nil
}

// AdjustCapacity changes the limit used by new reservations and return placement
// decisions. Existing order attribution and counts are never recomputed or moved.
func (b *RegionCapacityLoan) AdjustCapacity(regionID string, newLimit int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	region := b.regions[regionID]
	if region == nil {
		return ErrRegionNotFound
	}
	if newLimit <= 0 {
		return ErrInvalidRegion
	}
	region.limit = newLimit
	return nil
}

// ReserveCapacity holds one unit of a region for an order. The reservation ID
// is globally unique across the whole book.
func (b *RegionCapacityLoan) ReserveCapacity(regionID, reservationID string) (CapacityReservation, error) {
	if reservationID == "" {
		return CapacityReservation{}, ErrInvalidReservation
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.regions[regionID]; !ok {
		return CapacityReservation{}, ErrRegionNotFound
	}
	if _, exists := b.reservations[reservationID]; exists {
		return CapacityReservation{}, ErrReservationExists
	}
	if b.occupancyLocked(regionID) >= b.regionLimitLocked(regionID) {
		return CapacityReservation{}, ErrCapacityExceeded
	}
	reservation := CapacityReservation{
		ID:       reservationID,
		RegionID: regionID,
		State:    ReservationStateHeld,
	}
	b.reservations[reservationID] = reservation
	return reservation, nil
}

// ReleaseReservation releases a held capacity unit; the reservation is removed
// so a second release reports ErrReservationNotFound.
func (b *RegionCapacityLoan) ReleaseReservation(reservationID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	reservation, ok := b.reservations[reservationID]
	if !ok || reservation.State != ReservationStateHeld {
		return ErrReservationNotFound
	}
	delete(b.reservations, reservationID)
	return nil
}

// CapLoan sets the maximum borrowed units for one ordered region pair. A second
// registration for the same ordered pair updates the cap; the reverse pair is a
// separate registration.
func (b *RegionCapacityLoan) CapLoan(fromRegion, toRegion string, cap int) error {
	if fromRegion == "" || toRegion == "" || fromRegion == toRegion || cap < 0 {
		return ErrInvalidLoan
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.regions[fromRegion]; !ok {
		return ErrRegionNotFound
	}
	if _, ok := b.regions[toRegion]; !ok {
		return ErrRegionNotFound
	}
	b.caps[loanPair{from: fromRegion, to: toRegion}] = cap
	return nil
}

// RequestLoan borrows units from the target region, reserving real target
// capacity for every unit. Repeating a loan key with identical terms returns the
// original loan without reserving again; different terms conflict.
func (b *RegionCapacityLoan) RequestLoan(fromRegion, toRegion, loanKey string, units int, dueAt int64) (SupportLoan, error) {
	if loanKey == "" || units <= 0 || dueAt <= 0 ||
		fromRegion == "" || toRegion == "" || fromRegion == toRegion {
		return SupportLoan{}, ErrInvalidLoan
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.regions[fromRegion]; !ok {
		return SupportLoan{}, ErrRegionNotFound
	}
	if _, ok := b.regions[toRegion]; !ok {
		return SupportLoan{}, ErrRegionNotFound
	}

	if existing := b.loans[loanKey]; existing != nil {
		if existing.FromRegion != fromRegion || existing.ToRegion != toRegion ||
			existing.Units != units || existing.DueAt != dueAt {
			return SupportLoan{}, ErrLoanKeyConflict
		}
		return *existing, nil
	}

	pair := loanPair{from: fromRegion, to: toRegion}
	capLimit, registered := b.caps[pair]
	if !registered {
		return SupportLoan{}, ErrInvalidLoan
	}
	pairUsed := 0
	for _, loan := range b.loans {
		if loan.FromRegion == fromRegion && loan.ToRegion == toRegion {
			pairUsed += loan.Units
		}
	}
	if pairUsed+units > capLimit {
		return SupportLoan{}, ErrLoanCapExceeded
	}

	targetLimit := b.regionLimitLocked(toRegion)
	if b.occupancyLocked(toRegion)+units > targetLimit {
		return SupportLoan{}, ErrCapacityExceeded
	}

	loan := &SupportLoan{
		Key:        loanKey,
		FromRegion: fromRegion,
		ToRegion:   toRegion,
		Units:      units,
		Used:       0,
		DueAt:      dueAt,
		State:      LoanBorrowed,
	}
	b.loans[loanKey] = loan
	b.loanOrder = append(b.loanOrder, loanKey)
	return *loan, nil
}

// DispatchCrossRegion dispatches one order from its home region into the
// borrowed target region using a matching open loan. One held loan unit becomes
// an in-flight order in the target while the home region is preserved.
func (b *RegionCapacityLoan) DispatchCrossRegion(orderID, fromRegion, toRegion, loanKey string) (DispatchResult, error) {
	if orderID == "" {
		return DispatchResult{}, ErrInvalidLoan
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	loan := b.loans[loanKey]
	if loan == nil || loan.FromRegion != fromRegion || loan.ToRegion != toRegion {
		return DispatchResult{}, ErrLoanNotFound
	}
	if !loanStateOpen(loan.State) {
		return DispatchResult{}, ErrLoanClosed
	}
	if _, exists := b.orders[orderID]; exists {
		return DispatchResult{}, ErrOrderExists
	}
	if loan.Used >= loan.Units {
		return DispatchResult{}, ErrLoanExhausted
	}

	// The dispatched unit was already held in the target by the loan; converting
	// it from reserved to in-flight leaves total occupancy unchanged, so the
	// hard capacity limit can never be crossed by a dispatch.
	loan.Used++
	order := &OrderState{
		ID:         orderID,
		HomeRegion: fromRegion,
		Region:     toRegion,
		LoanKey:    loanKey,
		State:      OrderDispatched,
	}
	b.orders[orderID] = order
	b.orderIDs = append(b.orderIDs, orderID)

	return DispatchResult{
		OrderID:    orderID,
		HomeRegion: fromRegion,
		Region:     toRegion,
		LoanKey:    loanKey,
		Overflow:   false,
	}, nil
}

// ReturnLoan attempts to return every order carried by one loan in dispatch
// order. Each order is placed back in its home region when the home has room;
// otherwise it is recorded in the home region as overflow. The loan closes as
// LoanReturned when every order came home, or LoanOverflow when at least one
// order overflowed.
func (b *RegionCapacityLoan) ReturnLoan(loanKey string) ([]ReturnResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	loan := b.loans[loanKey]
	if loan == nil {
		return nil, ErrLoanNotFound
	}
	if !loanStateOpen(loan.State) {
		return nil, ErrLoanClosed
	}
	return b.returnLoanLocked(loan), nil
}

// returnLoanLocked runs the per-order return adjudication. The caller must hold
// b.mu. Counts are read after each mutation so orders earlier in the same batch
// consume home capacity for later placement decisions.
func (b *RegionCapacityLoan) returnLoanLocked(loan *SupportLoan) []ReturnResult {
	loan.State = LoanReturning
	results := make([]ReturnResult, 0)
	anyOverflow := false

	for _, orderID := range b.orderIDs {
		order := b.orders[orderID]
		if order == nil || order.LoanKey != loan.Key {
			continue
		}

		homeUsage := b.usageLocked(order.HomeRegion)
		if homeUsage.InFlight+homeUsage.Reserved < homeUsage.Limit {
			order.Region = order.HomeRegion
			order.State = OrderDispatched
			order.Reason = ""
			results = append(results, ReturnResult{
				OrderID:  order.ID,
				LoanKey:  loan.Key,
				Region:   order.HomeRegion,
				Returned: true,
			})
			continue
		}

		// Home is full: the order is still booked back to its home region but
		// marked overflow, which keeps occupying home capacity afterwards.
		order.Region = order.HomeRegion
		order.State = OrderOverflow
		anyOverflow = true
		results = append(results, ReturnResult{
			OrderID:  order.ID,
			LoanKey:  loan.Key,
			Region:   order.HomeRegion,
			Overflow: true,
			Reason:   order.Reason,
		})
	}

	if anyOverflow {
		loan.State = LoanOverflow
	} else {
		loan.State = LoanReturned
	}
	return results
}

// ReturnDue attempts the return of every open loan whose due time is at or
// before at. Due expiry only triggers the attempt; order placement is decided
// solely by home-region vacancy at return time.
func (b *RegionCapacityLoan) ReturnDue(at int64) ([]ReturnResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	results := make([]ReturnResult, 0)
	for _, key := range b.loanOrder {
		loan := b.loans[key]
		if loan == nil || !loanStateOpen(loan.State) || loan.DueAt > at {
			continue
		}
		results = append(results, b.returnLoanLocked(loan)...)
	}
	return results, nil
}

// MarkOverflow records the reason why an overflow order stays in its home
// region. Only orders already in the overflow state can be annotated.
func (b *RegionCapacityLoan) MarkOverflow(orderID, reason string) (OverflowRecord, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	order := b.orders[orderID]
	if order == nil {
		return OverflowRecord{}, ErrOrderNotFound
	}
	if order.State != OrderOverflow {
		return OverflowRecord{}, ErrOrderNotOverflow
	}
	order.Reason = reason
	return OverflowRecord{OrderID: orderID, Region: order.Region, Reason: reason}, nil
}

// RegionUsage reports in-flight, reserved and overflow counts of a region.
func (b *RegionCapacityLoan) RegionUsage(regionID string) (RegionUsage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.regions[regionID]; !ok {
		return RegionUsage{}, ErrRegionNotFound
	}
	return b.usageLocked(regionID), nil
}

// OrdersIn returns the order IDs currently counted in a region, in dispatch
// order. Overflow orders are counted in their home region.
func (b *RegionCapacityLoan) OrdersIn(regionID string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	ids := make([]string, 0)
	for _, orderID := range b.orderIDs {
		if order := b.orders[orderID]; order != nil && order.Region == regionID {
			ids = append(ids, orderID)
		}
	}
	return ids
}

// LoansFor returns the loans registered for one ordered region pair, in request
// order.
func (b *RegionCapacityLoan) LoansFor(fromRegion, toRegion string) []SupportLoan {
	b.mu.Lock()
	defer b.mu.Unlock()
	loans := make([]SupportLoan, 0)
	for _, key := range b.loanOrder {
		loan := b.loans[key]
		if loan != nil && loan.FromRegion == fromRegion && loan.ToRegion == toRegion {
			loans = append(loans, *loan)
		}
	}
	return loans
}

// Snapshot exports the recoverable state of the region book as value copies.
func (b *RegionCapacityLoan) Snapshot() RegionSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()

	snapshot := RegionSnapshot{
		Regions:      make([]RegionState, 0, len(b.regionOrder)),
		Reservations: make([]CapacityReservation, 0, len(b.reservations)),
		Loans:        make([]SupportLoan, 0, len(b.loanOrder)),
		Orders:       make([]OrderState, 0, len(b.orderIDs)),
	}

	for _, id := range b.regionOrder {
		if region := b.regions[id]; region != nil {
			snapshot.Regions = append(snapshot.Regions, RegionState{ID: region.id, Limit: region.limit})
		}
	}

	reservationIDs := make([]string, 0, len(b.reservations))
	for id := range b.reservations {
		reservationIDs = append(reservationIDs, id)
	}
	sort.Strings(reservationIDs)
	for _, id := range reservationIDs {
		snapshot.Reservations = append(snapshot.Reservations, b.reservations[id])
	}

	for _, key := range b.loanOrder {
		if loan := b.loans[key]; loan != nil {
			snapshot.Loans = append(snapshot.Loans, *loan)
		}
	}

	for _, id := range b.orderIDs {
		if order := b.orders[id]; order != nil {
			snapshot.Orders = append(snapshot.Orders, *order)
		}
	}

	return snapshot
}

// Restore replaces the region book with a validated snapshot. Every check runs
// on temporary structures first; a malformed snapshot returns ErrBadSnapshot and
// leaves the current ledger untouched.
func (b *RegionCapacityLoan) Restore(snapshot RegionSnapshot) error {
	regions := make(map[string]*regionRecord, len(snapshot.Regions))
	regionOrder := make([]string, 0, len(snapshot.Regions))
	for _, region := range snapshot.Regions {
		if region.ID == "" || region.Limit <= 0 {
			return ErrBadSnapshot
		}
		if _, duplicate := regions[region.ID]; duplicate {
			return ErrBadSnapshot
		}
		regions[region.ID] = &regionRecord{id: region.ID, limit: region.Limit}
		regionOrder = append(regionOrder, region.ID)
	}

	reservations := make(map[string]CapacityReservation, len(snapshot.Reservations))
	for _, reservation := range snapshot.Reservations {
		if reservation.ID == "" || reservation.State != ReservationStateHeld {
			return ErrBadSnapshot
		}
		if _, ok := regions[reservation.RegionID]; !ok {
			return ErrBadSnapshot
		}
		if _, duplicate := reservations[reservation.ID]; duplicate {
			return ErrBadSnapshot
		}
		reservations[reservation.ID] = reservation
	}

	loans := make(map[string]*SupportLoan, len(snapshot.Loans))
	loanOrder := make([]string, 0, len(snapshot.Loans))
	for _, loan := range snapshot.Loans {
		if loan.Key == "" || !validLoanState(loan.State) {
			return ErrBadSnapshot
		}
		if loan.FromRegion == "" || loan.ToRegion == "" || loan.FromRegion == loan.ToRegion {
			return ErrBadSnapshot
		}
		if _, ok := regions[loan.FromRegion]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := regions[loan.ToRegion]; !ok {
			return ErrBadSnapshot
		}
		if loan.Units <= 0 || loan.Used < 0 || loan.Used > loan.Units {
			return ErrBadSnapshot
		}
		if _, duplicate := loans[loan.Key]; duplicate {
			return ErrBadSnapshot
		}
		loanCopy := loan
		loans[loan.Key] = &loanCopy
		loanOrder = append(loanOrder, loan.Key)
	}

	orders := make(map[string]*OrderState, len(snapshot.Orders))
	orderIDs := make([]string, 0, len(snapshot.Orders))
	for _, order := range snapshot.Orders {
		if order.ID == "" || !validOrderState(order.State) {
			return ErrBadSnapshot
		}
		if _, ok := regions[order.HomeRegion]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := regions[order.Region]; !ok {
			return ErrBadSnapshot
		}
		if order.LoanKey != "" {
			if _, ok := loans[order.LoanKey]; !ok {
				return ErrBadSnapshot
			}
		}
		if _, duplicate := orders[order.ID]; duplicate {
			return ErrBadSnapshot
		}
		orderCopy := order
		orders[order.ID] = &orderCopy
		orderIDs = append(orderIDs, order.ID)
	}

	b.mu.Lock()
	b.regions = regions
	b.regionOrder = regionOrder
	b.reservations = reservations
	b.loans = loans
	b.loanOrder = loanOrder
	b.orders = orders
	b.orderIDs = orderIDs
	// Pair caps are not part of the exported snapshot; the restored book starts
	// with an empty cap registry and re-registers pairs via CapLoan.
	b.caps = make(map[loanPair]int)
	b.mu.Unlock()
	return nil
}

func validLoanState(state string) bool {
	switch state {
	case LoanPending, LoanBorrowed, LoanReturning, LoanReturned, LoanOverflow:
		return true
	default:
		return false
	}
}

func validOrderState(state string) bool {
	return state == OrderDispatched || state == OrderOverflow
}
