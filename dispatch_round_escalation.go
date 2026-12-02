package task

import (
	"errors"
	"time"
)

// 派单轮次相关的错误码。
var (
	ErrNotImplemented    = errors.New("not implemented")
	ErrInvalidOrder      = errors.New("invalid dispatch order")
	ErrOrderNotFound     = errors.New("dispatch order not found")
	ErrOrderState        = errors.New("invalid dispatch order state")
	ErrInvalidDriver     = errors.New("invalid driver")
	ErrRoundNotOpen      = errors.New("dispatch round not open")
	ErrRoundDecided      = errors.New("dispatch round already decided")
	ErrCandidateNotFound = errors.New("candidate not found in round")
	ErrBadSnapshot       = errors.New("bad snapshot")
)

// 订单状态。
const (
	OrderWaiting  = "waiting"
	OrderOffered  = "offered"
	OrderAssigned = "assigned"
	OrderManual   = "manual"
)

// 轮次结果。
const (
	RoundOutcomeTimeout   = "timeout"
	RoundOutcomeAccepted  = "accepted"
	RoundOutcomeEscalated = "escalated"
)

// OrderConfig 是一张订单的轮次配置，每一轮候选顺序固定。
type OrderConfig struct {
	RoundTimeout      time.Duration
	CandidatesByRound [][]string
}

// RoundView 是当前轮次的只读视图。
type RoundView struct {
	OrderID    string
	Round      int
	Candidates []string
	Deadline   time.Time
	State      string
	Generation int
}

// RoundRecord 是一轮派单的历史记录。
type RoundRecord struct {
	Round      int
	Candidates []string
	Outcome    string
	StartedAt  time.Time
	EndedAt    time.Time
}

// AcceptResult 是轮内接受的结果。
type AcceptResult struct {
	OrderID  string
	DriverID string
	Accepted bool
	Late     bool
	Round    int
}

// Assignment 是订单的唯一归属。
type Assignment struct {
	OrderID  string
	DriverID string
	Round    int
	At       time.Time
}

// LateAccept 是超时后到达的接受记录。
type LateAccept struct {
	OrderID  string
	DriverID string
	Round    int
	At       time.Time
	Deadline time.Time
}

// ManualTicket 是转人工池的凭据。
type ManualTicket struct {
	OrderID string
	Pool    string
	Reason  string
	At      time.Time
}

// DispatchRound 按轮次管理订单改派与候选集冻结。
type DispatchRound struct {
	name string
}

// NewRoundBoard 创建一个派单轮次板。
func NewRoundBoard(name string) *DispatchRound {
	return &DispatchRound{name: name}
}

// RegisterOrder 登记订单及其轮次配置。
func (d *DispatchRound) RegisterOrder(orderID string, cfg OrderConfig) error {
	return ErrNotImplemented
}

// OfferRound 发起当前轮次并冻结候选。
func (d *DispatchRound) OfferRound(orderID string, at time.Time) (RoundView, error) {
	return RoundView{}, ErrNotImplemented
}

// FreezeCandidates 返回指定轮次冻结的候选名单。
func (d *DispatchRound) FreezeCandidates(orderID string, round int) ([]string, error) {
	return nil, ErrNotImplemented
}

// AcceptInRound 处理轮内接受。
func (d *DispatchRound) AcceptInRound(orderID, driverID string, at time.Time) (AcceptResult, error) {
	return AcceptResult{}, ErrNotImplemented
}

// AdvanceOnTimeout 在超时后推进到下一轮。
func (d *DispatchRound) AdvanceOnTimeout(orderID string, at time.Time) (RoundView, error) {
	return RoundView{}, ErrNotImplemented
}

// MarkLate 记录一次迟到接受。
func (d *DispatchRound) MarkLate(orderID, driverID string, at time.Time) error {
	return ErrNotImplemented
}

// EscalateManual 把订单转入人工池。
func (d *DispatchRound) EscalateManual(orderID string, at time.Time) (ManualTicket, error) {
	return ManualTicket{}, ErrNotImplemented
}

// RoundHistory 返回轮次历史。
func (d *DispatchRound) RoundHistory(orderID string) []RoundRecord {
	return nil
}

// CurrentRound 返回当前轮次视图。
func (d *DispatchRound) CurrentRound(orderID string) (RoundView, bool) {
	return RoundView{}, false
}

// Assignment 返回订单归属。
func (d *DispatchRound) Assignment(orderID string) (Assignment, bool) {
	return Assignment{}, false
}

// LateAccepts 返回迟到接受记录。
func (d *DispatchRound) LateAccepts(orderID string) []LateAccept {
	return nil
}

// ManualPool 返回人工池中的订单。
func (d *DispatchRound) ManualPool() []string {
	return nil
}

// OrderState 返回订单状态。
func (d *DispatchRound) OrderState(orderID string) (string, error) {
	return "", ErrNotImplemented
}

// Snapshot 导出轮次、归属与迟到记录。
func (d *DispatchRound) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore 从快照恢复。
func (d *DispatchRound) Restore(data []byte) error {
	return ErrNotImplemented
}
