package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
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

const dispatchSnapshotVersion = 1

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

type roundState struct {
	record   RoundRecord
	deadline time.Time
}

type orderState struct {
	mu           sync.Mutex
	id           string
	config       OrderConfig
	state        string
	rounds       []*roundState
	current      *roundState
	assignment   *Assignment
	lateAccepts  []LateAccept
	manualTicket *ManualTicket
}

type dispatchSnapshot struct {
	Version int             `json:"version"`
	Name    string          `json:"name"`
	Orders  []orderSnapshot `json:"orders"`
}

type orderSnapshot struct {
	OrderID      string        `json:"order_id"`
	Config       OrderConfig   `json:"config"`
	State        string        `json:"state"`
	Rounds       []RoundRecord `json:"rounds"`
	Deadlines    []time.Time   `json:"deadlines"`
	CurrentRound int           `json:"current_round"`
	Assignment   *Assignment   `json:"assignment"`
	LateAccepts  []LateAccept  `json:"late_accepts"`
	ManualTicket *ManualTicket `json:"manual_ticket"`
}

// DispatchRound 按轮次管理订单改派与候选集冻结。
type DispatchRound struct {
	name      string
	boardMu   sync.RWMutex
	orderIDs  []string
	orders    map[string]*orderState
	manualIDs []string
	manualSet map[string]struct{}
}

// NewRoundBoard 创建一个派单轮次板。
func NewRoundBoard(name string) *DispatchRound {
	return &DispatchRound{
		name:      name,
		orders:    make(map[string]*orderState),
		manualSet: make(map[string]struct{}),
	}
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}

func cloneOrderConfig(config OrderConfig) OrderConfig {
	return OrderConfig{
		RoundTimeout:      config.RoundTimeout,
		CandidatesByRound: cloneStringRounds(config.CandidatesByRound),
	}
}

func cloneStringRounds(rounds [][]string) [][]string {
	if rounds == nil {
		return nil
	}
	cloned := make([][]string, len(rounds))
	for index, candidates := range rounds {
		cloned[index] = cloneStrings(candidates)
	}
	return cloned
}

func validateOrderConfig(config OrderConfig) error {
	if config.RoundTimeout <= 0 {
		return fmt.Errorf("%w: round timeout must be positive", ErrInvalidOrder)
	}
	if len(config.CandidatesByRound) == 0 {
		return fmt.Errorf("%w: at least one candidate round is required", ErrInvalidOrder)
	}
	for roundIndex, candidates := range config.CandidatesByRound {
		if len(candidates) == 0 {
			return fmt.Errorf("%w: round %d has no candidates", ErrInvalidOrder, roundIndex+1)
		}
		seen := make(map[string]struct{}, len(candidates))
		for _, driverID := range candidates {
			if driverID == "" {
				return fmt.Errorf("%w: round %d contains an empty driver ID", ErrInvalidOrder, roundIndex+1)
			}
			if _, duplicated := seen[driverID]; duplicated {
				return fmt.Errorf("%w: driver %q is duplicated in round %d", ErrInvalidOrder, driverID, roundIndex+1)
			}
			seen[driverID] = struct{}{}
		}
	}
	return nil
}

func containsDriver(candidates []string, driverID string) bool {
	for _, candidate := range candidates {
		if candidate == driverID {
			return true
		}
	}
	return false
}

func roundView(orderID string, round *roundState, state string) RoundView {
	return RoundView{
		OrderID:    orderID,
		Round:      round.record.Round,
		Candidates: cloneStrings(round.record.Candidates),
		Deadline:   round.deadline,
		State:      state,
		Generation: round.record.Round,
	}
}

func (d *DispatchRound) loadOrder(orderID string) (*orderState, error) {
	d.boardMu.RLock()
	order := d.orders[orderID]
	d.boardMu.RUnlock()
	if order == nil {
		return nil, fmt.Errorf("%w: order %q", ErrOrderNotFound, orderID)
	}
	return order, nil
}

func (d *DispatchRound) addManualOrder(orderID string) {
	d.boardMu.Lock()
	defer d.boardMu.Unlock()
	if _, exists := d.manualSet[orderID]; exists {
		return
	}
	d.manualSet[orderID] = struct{}{}
	d.manualIDs = append(d.manualIDs, orderID)
}

// RegisterOrder 登记订单及其轮次配置。
func (d *DispatchRound) RegisterOrder(orderID string, cfg OrderConfig) error {
	if orderID == "" {
		return fmt.Errorf("%w: empty order ID", ErrInvalidOrder)
	}
	if err := validateOrderConfig(cfg); err != nil {
		return err
	}
	config := cloneOrderConfig(cfg)

	d.boardMu.Lock()
	defer d.boardMu.Unlock()
	if _, exists := d.orders[orderID]; exists {
		return fmt.Errorf("%w: order %q is already registered", ErrInvalidOrder, orderID)
	}
	d.orders[orderID] = &orderState{
		id:     orderID,
		config: config,
		state:  OrderWaiting,
	}
	d.orderIDs = append(d.orderIDs, orderID)
	return nil
}

// OfferRound 发起当前轮次并冻结候选。
func (d *DispatchRound) OfferRound(orderID string, at time.Time) (RoundView, error) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return RoundView{}, err
	}

	order.mu.Lock()
	defer order.mu.Unlock()

	switch order.state {
	case OrderWaiting:
		if order.current != nil || len(order.rounds) != 0 {
			return RoundView{}, fmt.Errorf("%w: order %q already has a round", ErrRoundNotOpen, orderID)
		}
	case OrderOffered:
		openRound := 0
		if order.current != nil {
			openRound = order.current.record.Round
		}
		return RoundView{}, fmt.Errorf("%w: order %q already has open round %d", ErrRoundNotOpen, orderID, openRound)
	case OrderAssigned:
		return RoundView{}, fmt.Errorf("%w: order %q is already assigned", ErrOrderState, orderID)
	case OrderManual:
		return RoundView{}, fmt.Errorf("%w: order %q is in the manual pool", ErrOrderState, orderID)
	default:
		return RoundView{}, fmt.Errorf("%w: order %q has unknown state %q", ErrOrderState, orderID, order.state)
	}

	candidates := cloneStrings(order.config.CandidatesByRound[0])
	round := &roundState{
		record: RoundRecord{
			Round:      1,
			Candidates: candidates,
			StartedAt:  at,
		},
		deadline: at.Add(order.config.RoundTimeout),
	}
	order.rounds = append(order.rounds, round)
	order.current = round
	order.state = OrderOffered
	return roundView(orderID, round, OrderOffered), nil
}

// FreezeCandidates 返回指定轮次冻结的候选名单。
func (d *DispatchRound) FreezeCandidates(orderID string, round int) ([]string, error) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return nil, err
	}

	order.mu.Lock()
	defer order.mu.Unlock()

	if round < 1 {
		return nil, fmt.Errorf("%w: round %d", ErrCandidateNotFound, round)
	}
	for _, frozenRound := range order.rounds {
		if frozenRound.record.Round == round {
			return cloneStrings(frozenRound.record.Candidates), nil
		}
	}
	return nil, fmt.Errorf("%w: order %q round %d", ErrCandidateNotFound, orderID, round)
}

// AcceptInRound 处理轮内接受。
func (d *DispatchRound) AcceptInRound(orderID, driverID string, at time.Time) (AcceptResult, error) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return AcceptResult{OrderID: orderID}, err
	}

	order.mu.Lock()
	defer order.mu.Unlock()

	if driverID == "" {
		return AcceptResult{OrderID: orderID}, fmt.Errorf("%w: empty driver ID", ErrInvalidDriver)
	}

	if order.state == OrderManual {
		return AcceptResult{OrderID: orderID, DriverID: driverID},
			fmt.Errorf("%w: order %q is in the manual pool", ErrOrderState, orderID)
	}

	if order.state == OrderAssigned || order.assignment != nil {
		round := 0
		if order.assignment != nil {
			round = order.assignment.Round
		}
		return AcceptResult{
			OrderID:  orderID,
			DriverID: driverID,
			Accepted: false,
			Round:    round,
		}, fmt.Errorf("%w: order %q round %d is already decided", ErrRoundDecided, orderID, round)
	}

	if order.state != OrderOffered || order.current == nil {
		return AcceptResult{OrderID: orderID, DriverID: driverID},
			fmt.Errorf("%w: order %q has no open round", ErrRoundNotOpen, orderID)
	}

	currentRound := order.current
	result := AcceptResult{
		OrderID:  orderID,
		DriverID: driverID,
		Round:    currentRound.record.Round,
	}

	if !containsDriver(currentRound.record.Candidates, driverID) {
		return result, fmt.Errorf("%w: driver %q is not in round %d candidates", ErrCandidateNotFound, driverID, currentRound.record.Round)
	}

	if !at.Before(currentRound.deadline) {
		order.lateAccepts = append(order.lateAccepts, LateAccept{
			OrderID:  orderID,
			DriverID: driverID,
			Round:    currentRound.record.Round,
			At:       at,
			Deadline: currentRound.deadline,
		})
		result.Late = true
		return result, nil
	}

	assignment := Assignment{
		OrderID:  orderID,
		DriverID: driverID,
		Round:    currentRound.record.Round,
		At:       at,
	}
	order.assignment = &assignment
	order.state = OrderAssigned
	currentRound.record.Outcome = RoundOutcomeAccepted
	currentRound.record.EndedAt = at
	order.current = nil
	result.Accepted = true
	return result, nil
}

// AdvanceOnTimeout 在超时后推进到下一轮。
func (d *DispatchRound) AdvanceOnTimeout(orderID string, at time.Time) (RoundView, error) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return RoundView{}, err
	}

	order.mu.Lock()
	defer order.mu.Unlock()

	switch order.state {
	case OrderManual:
		return RoundView{}, fmt.Errorf("%w: order %q is already in the manual pool", ErrOrderState, orderID)
	case OrderAssigned:
		return RoundView{}, fmt.Errorf("%w: order %q is already assigned", ErrOrderState, orderID)
	case OrderWaiting:
		return RoundView{}, fmt.Errorf("%w: order %q has no offered round", ErrRoundNotOpen, orderID)
	case OrderOffered:
	default:
		return RoundView{}, fmt.Errorf("%w: order %q has unknown state %q", ErrOrderState, orderID, order.state)
	}

	currentRound := order.current
	if currentRound == nil {
		return RoundView{}, fmt.Errorf("%w: order %q has no open round", ErrRoundNotOpen, orderID)
	}

	currentRound.record.Outcome = RoundOutcomeTimeout
	currentRound.record.EndedAt = at
	nextRoundNumber := currentRound.record.Round + 1

	if nextRoundNumber <= len(order.config.CandidatesByRound) {
		nextRound := &roundState{
			record: RoundRecord{
				Round:      nextRoundNumber,
				Candidates: cloneStrings(order.config.CandidatesByRound[nextRoundNumber-1]),
				StartedAt:  at,
			},
			deadline: at.Add(order.config.RoundTimeout),
		}
		order.rounds = append(order.rounds, nextRound)
		order.current = nextRound
		return roundView(orderID, nextRound, OrderOffered), nil
	}

	ticket := ManualTicket{
		OrderID: orderID,
		Pool:    d.name,
		Reason:  "all candidate rounds exhausted",
		At:      at,
	}
	order.manualTicket = &ticket
	order.state = OrderManual
	order.current = nil
	d.addManualOrder(orderID)
	return roundView(orderID, currentRound, OrderManual), nil
}

// MarkLate 记录一次迟到接受。
func (d *DispatchRound) MarkLate(orderID, driverID string, at time.Time) error {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return err
	}

	order.mu.Lock()
	defer order.mu.Unlock()

	if driverID == "" {
		return fmt.Errorf("%w: empty driver ID", ErrInvalidDriver)
	}
	if len(order.rounds) == 0 {
		return fmt.Errorf("%w: order %q has no round for a late accept", ErrRoundNotOpen, orderID)
	}

	latestRound := order.rounds[len(order.rounds)-1]
	order.lateAccepts = append(order.lateAccepts, LateAccept{
		OrderID:  orderID,
		DriverID: driverID,
		Round:    latestRound.record.Round,
		At:       at,
		Deadline: latestRound.deadline,
	})
	return nil
}

// EscalateManual 把订单转入人工池。
func (d *DispatchRound) EscalateManual(orderID string, at time.Time) (ManualTicket, error) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return ManualTicket{}, err
	}

	order.mu.Lock()
	defer order.mu.Unlock()

	if order.manualTicket != nil {
		return *order.manualTicket, nil
	}
	if order.state == OrderAssigned || order.assignment != nil {
		return ManualTicket{}, fmt.Errorf("%w: order %q already has an assignment", ErrOrderState, orderID)
	}
	if order.state != OrderWaiting && order.state != OrderOffered {
		return ManualTicket{}, fmt.Errorf("%w: order %q cannot be escalated from state %q", ErrOrderState, orderID, order.state)
	}

	if order.state == OrderOffered && order.current != nil {
		currentRound := order.current
		currentRound.record.Outcome = RoundOutcomeEscalated
		currentRound.record.EndedAt = at
		order.current = nil
	}

	ticket := ManualTicket{
		OrderID: orderID,
		Pool:    d.name,
		Reason:  "manual escalation requested",
		At:      at,
	}
	order.manualTicket = &ticket
	order.state = OrderManual
	d.addManualOrder(orderID)
	return ticket, nil
}

// RoundHistory 返回轮次历史。
func (d *DispatchRound) RoundHistory(orderID string) []RoundRecord {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return nil
	}

	order.mu.Lock()
	defer order.mu.Unlock()

	history := make([]RoundRecord, 0, len(order.rounds))
	for _, frozenRound := range order.rounds {
		if frozenRound.record.Outcome == "" {
			continue
		}
		record := frozenRound.record
		record.Candidates = cloneStrings(frozenRound.record.Candidates)
		history = append(history, record)
	}
	sort.SliceStable(history, func(i, j int) bool {
		return history[i].Round < history[j].Round
	})
	return history
}

// CurrentRound 返回当前轮次视图。
func (d *DispatchRound) CurrentRound(orderID string) (RoundView, bool) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return RoundView{}, false
	}

	order.mu.Lock()
	defer order.mu.Unlock()
	if order.state != OrderOffered || order.current == nil {
		return RoundView{}, false
	}
	return roundView(orderID, order.current, OrderOffered), true
}

// Assignment 返回订单归属。
func (d *DispatchRound) Assignment(orderID string) (Assignment, bool) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return Assignment{}, false
	}

	order.mu.Lock()
	defer order.mu.Unlock()
	if order.assignment == nil {
		return Assignment{}, false
	}
	return *order.assignment, true
}

// LateAccepts 返回迟到接受记录。
func (d *DispatchRound) LateAccepts(orderID string) []LateAccept {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return nil
	}

	order.mu.Lock()
	defer order.mu.Unlock()
	return append([]LateAccept(nil), order.lateAccepts...)
}

// ManualPool 返回人工池中的订单。
func (d *DispatchRound) ManualPool() []string {
	d.boardMu.RLock()
	defer d.boardMu.RUnlock()
	return cloneStrings(d.manualIDs)
}

// OrderState 返回订单状态。
func (d *DispatchRound) OrderState(orderID string) (string, error) {
	order, err := d.loadOrder(orderID)
	if err != nil {
		return "", err
	}

	order.mu.Lock()
	defer order.mu.Unlock()
	return order.state, nil
}

// Snapshot 导出轮次、归属与迟到记录。
func (d *DispatchRound) Snapshot() ([]byte, error) {
	d.boardMu.RLock()
	name := d.name
	orderIDs := cloneStrings(d.orderIDs)
	orders := make([]*orderState, 0, len(orderIDs))
	for _, orderID := range orderIDs {
		if order := d.orders[orderID]; order != nil {
			orders = append(orders, order)
		}
	}
	d.boardMu.RUnlock()

	snapshot := dispatchSnapshot{Version: dispatchSnapshotVersion, Name: name, Orders: make([]orderSnapshot, 0, len(orders))}
	for _, order := range orders {
		order.mu.Lock()
		item := orderSnapshot{
			OrderID:     order.id,
			Config:      cloneOrderConfig(order.config),
			State:       order.state,
			Rounds:      make([]RoundRecord, 0, len(order.rounds)),
			Deadlines:   make([]time.Time, 0, len(order.rounds)),
			LateAccepts: append([]LateAccept(nil), order.lateAccepts...),
		}
		if order.current != nil {
			item.CurrentRound = order.current.record.Round
		}
		for _, frozenRound := range order.rounds {
			record := frozenRound.record
			record.Candidates = cloneStrings(frozenRound.record.Candidates)
			item.Rounds = append(item.Rounds, record)
			item.Deadlines = append(item.Deadlines, frozenRound.deadline)
		}
		if order.assignment != nil {
			assignment := *order.assignment
			item.Assignment = &assignment
		}
		if order.manualTicket != nil {
			ticket := *order.manualTicket
			item.ManualTicket = &ticket
		}
		order.mu.Unlock()
		snapshot.Orders = append(snapshot.Orders, item)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore 从快照恢复。
func (d *DispatchRound) Restore(data []byte) error {
	var snapshot dispatchSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Version != dispatchSnapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrBadSnapshot, snapshot.Version)
	}

	restoredOrders := make([]*orderState, 0, len(snapshot.Orders))
	restoredManualIDs := make([]string, 0)
	restoredManualSet := make(map[string]struct{})
	for _, item := range snapshot.Orders {
		if item.OrderID == "" {
			return fmt.Errorf("%w: order ID is empty", ErrBadSnapshot)
		}
		if err := validateOrderConfig(item.Config); err != nil {
			return fmt.Errorf("%w: order %q config: %v", ErrBadSnapshot, item.OrderID, err)
		}
		if len(item.Rounds) != len(item.Deadlines) {
			return fmt.Errorf("%w: order %q round/deadline counts differ", ErrBadSnapshot, item.OrderID)
		}

		restored := &orderState{
			id:          item.OrderID,
			config:      cloneOrderConfig(item.Config),
			state:       item.State,
			rounds:      make([]*roundState, 0, len(item.Rounds)),
			lateAccepts: append([]LateAccept(nil), item.LateAccepts...),
		}
		if restored.state == "" {
			restored.state = OrderWaiting
		}
		if item.Assignment != nil {
			assignment := *item.Assignment
			restored.assignment = &assignment
		}
		if item.ManualTicket != nil {
			ticket := *item.ManualTicket
			restored.manualTicket = &ticket
		}

		for index, record := range item.Rounds {
			if record.Round < 1 || len(record.Candidates) == 0 {
				return fmt.Errorf("%w: order %q has invalid round %d", ErrBadSnapshot, item.OrderID, record.Round)
			}
			deadline := item.Deadlines[index]
			if deadline.IsZero() {
				deadline = record.StartedAt.Add(item.Config.RoundTimeout)
			}
			record.Candidates = cloneStrings(record.Candidates)
			restored.rounds = append(restored.rounds, &roundState{record: record, deadline: deadline})
		}
		sort.SliceStable(restored.rounds, func(i, j int) bool {
			return restored.rounds[i].record.Round < restored.rounds[j].record.Round
		})

		if item.CurrentRound > 0 {
			for _, round := range restored.rounds {
				if round.record.Round == item.CurrentRound && round.record.Outcome == "" {
					restored.current = round
					break
				}
			}
		} else if restored.state == OrderOffered {
			for index := len(restored.rounds) - 1; index >= 0; index-- {
				if restored.rounds[index].record.Outcome == "" {
					restored.current = restored.rounds[index]
					break
				}
			}
		}

		if restored.state == OrderManual {
			restoredManualIDs = append(restoredManualIDs, item.OrderID)
			restoredManualSet[item.OrderID] = struct{}{}
		}
		restoredOrders = append(restoredOrders, restored)
	}

	d.boardMu.Lock()
	defer d.boardMu.Unlock()
	d.name = snapshot.Name
	d.orderIDs = make([]string, 0, len(restoredOrders))
	d.orders = make(map[string]*orderState, len(restoredOrders))
	d.manualIDs = restoredManualIDs
	d.manualSet = restoredManualSet
	for _, order := range restoredOrders {
		d.orderIDs = append(d.orderIDs, order.id)
		d.orders[order.id] = order
	}
	return nil
}
