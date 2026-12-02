package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrInvalidBoard      = errors.New("invalid board capacity")
	ErrInvalidRatio      = errors.New("invalid reserved ratio")
	ErrRatioConflict     = errors.New("reserved ratio squeezes occupied normal slots")
	ErrInvalidOrder      = errors.New("invalid order id")
	ErrOrderExists       = errors.New("order already queued")
	ErrOrderNotFound     = errors.New("order not found")
	ErrInvalidPriority   = errors.New("invalid insert priority")
	ErrPriorityQuotaFull = errors.New("priority quota is full")
	ErrReservedFull      = errors.New("reserved capacity is full")
	ErrAlreadyOccupied   = errors.New("insert slot already occupied")
	ErrInsertReleased    = errors.New("insert slot already released")
	ErrBadSnapshot       = errors.New("malformed dispatch board snapshot")
)

// Insert states.
const (
	InsertAdmitted = "admitted"
	InsertOccupied = "occupied"
	InsertReleased = "released"
)

// Insert priorities.
const (
	MinInsertPriority = 1
	MaxInsertPriority = 3
)

const defaultReservedRatio = 30

// Insert is one priority insert request.
type Insert struct {
	ID       string
	OrderID  string
	Key      string
	Priority int
	State    string
}

// BoardState is a read-only view of the priority board.
type BoardState struct {
	Total          int
	RatioPercent   int
	Reserved       int
	NormalCapacity int
	NormalUsed     int
	ReservedUsed   int
	Queue          []string
	Accepted       []string
}

// PriorityInsert owns the normal queue, reserved slots and insert requests.
type PriorityInsert struct {
	mu sync.Mutex

	total        int
	ratioPercent int
	nextSeq      int

	queued      []string
	queuedSet   map[string]bool
	accepted    []string
	acceptedSet map[string]bool

	inserts       map[string]*Insert
	nextInsertSeq int
}

// NewPriorityBoard builds a board with one total capacity and the default ratio.
func NewPriorityBoard(total int) (*PriorityInsert, error) {
	if total <= 0 {
		return nil, ErrInvalidBoard
	}
	board := &PriorityInsert{
		total:        total,
		ratioPercent: defaultReservedRatio,
		queuedSet:    make(map[string]bool),
		acceptedSet:  make(map[string]bool),
		inserts:      make(map[string]*Insert),
	}
	return board, nil
}

// SetReservedRatio changes the reserved share of the total capacity.
func (p *PriorityInsert) SetReservedRatio(percent int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if percent < 0 || percent > 100 {
		return ErrInvalidRatio
	}
	newReserved := p.total * percent / 100
	newNormal := p.total - newReserved
	if newNormal < len(p.accepted) {
		return ErrRatioConflict
	}
	if newReserved < p.reservedUsedLocked() {
		return ErrRatioConflict
	}
	p.ratioPercent = percent
	return nil
}

// EnqueueNormal appends one normal order and returns its queue sequence.
func (p *PriorityInsert) EnqueueNormal(orderID string) (int, error) {
	if strings.TrimSpace(orderID) == "" {
		return 0, ErrInvalidOrder
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.queuedSet[orderID] || p.acceptedSet[orderID] {
		return 0, ErrOrderExists
	}
	p.nextSeq++
	p.queued = append(p.queued, orderID)
	p.queuedSet[orderID] = true
	return p.nextSeq, nil
}

// NormalQueue lists normal orders in queue sequence.
func (p *PriorityInsert) NormalQueue() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.queued...)
}

// DispatchNormal takes the normal queue head when a normal slot is free.
func (p *PriorityInsert) DispatchNormal() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.queued) == 0 || len(p.accepted) >= p.normalCapacityLocked() {
		return "", false
	}
	orderID := p.queued[0]
	p.queued = p.queued[1:]
	delete(p.queuedSet, orderID)
	p.accepted = append(p.accepted, orderID)
	p.acceptedSet[orderID] = true
	return orderID, true
}

// AcceptedOrders lists normal orders already taken by drivers.
func (p *PriorityInsert) AcceptedOrders() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.accepted...)
}

// RequestInsert admits one priority insert request.
func (p *PriorityInsert) RequestInsert(orderID string, priority int) (Insert, error) {
	if strings.TrimSpace(orderID) == "" {
		return Insert{}, ErrInvalidOrder
	}
	if priority < MinInsertPriority || priority > MaxInsertPriority {
		return Insert{}, ErrInvalidPriority
	}
	key := p.InsertKey(orderID)
	p.mu.Lock()
	defer p.mu.Unlock()
	if existing, ok := p.inserts[key]; ok {
		return *existing, nil
	}
	reserved := p.reservedCapacityLocked()
	if p.reservedUsedLocked() >= reserved {
		return Insert{}, ErrReservedFull
	}
	if p.priorityUsedLocked(priority) >= reserved/2 {
		return Insert{}, ErrPriorityQuotaFull
	}
	p.nextInsertSeq++
	insert := &Insert{
		ID:       fmt.Sprintf("insert-%d", p.nextInsertSeq),
		OrderID:  orderID,
		Key:      key,
		Priority: priority,
		State:    InsertAdmitted,
	}
	p.inserts[key] = insert
	return *insert, nil
}

// CheckPreemptable reports whether one normal order can be preempted.
func (p *PriorityInsert) CheckPreemptable(orderID string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.acceptedSet[orderID] {
		return false, nil
	}
	if p.queuedSet[orderID] {
		return true, nil
	}
	return false, ErrOrderNotFound
}

// OccupySlot moves one admitted insert into an occupied reserved slot.
func (p *PriorityInsert) OccupySlot(orderID string) error {
	key := p.InsertKey(orderID)
	p.mu.Lock()
	defer p.mu.Unlock()
	insert, ok := p.inserts[key]
	if !ok {
		return ErrOrderNotFound
	}
	if insert.State == InsertOccupied {
		return ErrAlreadyOccupied
	}
	if insert.State == InsertReleased {
		return ErrInsertReleased
	}
	reserved := p.reservedCapacityLocked()
	if p.reservedUsedLocked() >= reserved {
		return ErrReservedFull
	}
	if p.priorityUsedLocked(insert.Priority) >= reserved/2 {
		return ErrPriorityQuotaFull
	}
	insert.State = InsertOccupied
	return nil
}

// ReleaseSlot frees the reserved slot of one insert.
func (p *PriorityInsert) ReleaseSlot(orderID string) error {
	key := p.InsertKey(orderID)
	p.mu.Lock()
	defer p.mu.Unlock()
	insert, ok := p.inserts[key]
	if !ok {
		return ErrOrderNotFound
	}
	insert.State = InsertReleased
	return nil
}

// ResumeNormalQueue returns the normal queue in its original sequence.
func (p *PriorityInsert) ResumeNormalQueue() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.queued...)
}

// InsertKey normalizes one insert key.
func (p *PriorityInsert) InsertKey(orderID string) string {
	return strings.ToLower(strings.TrimSpace(orderID))
}

// CancelAccepted cancels one accepted normal order and frees its normal slot.
func (p *PriorityInsert) CancelAccepted(orderID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.acceptedSet[orderID] {
		return ErrOrderNotFound
	}
	delete(p.acceptedSet, orderID)
	for i, queuedID := range p.accepted {
		if queuedID == orderID {
			p.accepted = append(p.accepted[:i], p.accepted[i+1:]...)
			break
		}
	}
	return nil
}

// InsertOf returns one insert request by order id.
func (p *PriorityInsert) InsertOf(orderID string) (Insert, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	insert, ok := p.inserts[p.InsertKey(orderID)]
	if !ok {
		return Insert{}, false
	}
	return *insert, true
}

// State returns a read-only copy of the board state.
func (p *PriorityInsert) State() BoardState {
	p.mu.Lock()
	defer p.mu.Unlock()
	reserved := p.reservedCapacityLocked()
	return BoardState{
		Total:          p.total,
		RatioPercent:   p.ratioPercent,
		Reserved:       reserved,
		NormalCapacity: p.total - reserved,
		NormalUsed:     len(p.accepted),
		ReservedUsed:   p.reservedUsedLocked(),
		Queue:          append([]string(nil), p.queued...),
		Accepted:       append([]string(nil), p.accepted...),
	}
}

func (p *PriorityInsert) reservedCapacityLocked() int {
	return p.total * p.ratioPercent / 100
}

func (p *PriorityInsert) normalCapacityLocked() int {
	return p.total - p.reservedCapacityLocked()
}

func (p *PriorityInsert) reservedUsedLocked() int {
	used := 0
	for _, insert := range p.inserts {
		if insert.State == InsertOccupied {
			used++
		}
	}
	return used
}

func (p *PriorityInsert) priorityUsedLocked(priority int) int {
	used := 0
	for _, insert := range p.inserts {
		if insert.Priority == priority && insert.State == InsertOccupied {
			used++
		}
	}
	return used
}

type boardSnapshot struct {
	Total         int               `json:"total"`
	RatioPercent  int               `json:"ratio_percent"`
	NextSeq       int               `json:"next_seq"`
	Queue         []string          `json:"queue"`
	Accepted      []string          `json:"accepted"`
	Inserts       map[string]Insert `json:"inserts"`
	NextInsertSeq int               `json:"next_insert_seq"`
}

// Snapshot exports the whole board.
func (p *PriorityInsert) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	inserts := make(map[string]Insert, len(p.inserts))
	for key, insert := range p.inserts {
		inserts[key] = *insert
	}
	snap := boardSnapshot{
		Total:         p.total,
		RatioPercent:  p.ratioPercent,
		NextSeq:       p.nextSeq,
		Queue:         append([]string(nil), p.queued...),
		Accepted:      append([]string(nil), p.accepted...),
		Inserts:       inserts,
		NextInsertSeq: p.nextInsertSeq,
	}
	return json.Marshal(snap)
}

// Restore replaces the board with an exported snapshot.
func (p *PriorityInsert) Restore(data []byte) error {
	var snap boardSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Total <= 0 || snap.RatioPercent < 0 || snap.RatioPercent > 100 {
		return ErrBadSnapshot
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.total = snap.Total
	p.ratioPercent = snap.RatioPercent
	p.nextSeq = snap.NextSeq
	p.queued = append([]string(nil), snap.Queue...)
	p.accepted = append([]string(nil), snap.Accepted...)
	p.queuedSet = make(map[string]bool)
	for _, orderID := range p.queued {
		p.queuedSet[orderID] = true
	}
	p.acceptedSet = make(map[string]bool)
	for _, orderID := range p.accepted {
		p.acceptedSet[orderID] = true
	}
	p.inserts = make(map[string]*Insert)
	for key, insert := range snap.Inserts {
		insertCopy := insert
		p.inserts[key] = &insertCopy
	}
	p.nextInsertSeq = snap.NextInsertSeq
	return nil
}
