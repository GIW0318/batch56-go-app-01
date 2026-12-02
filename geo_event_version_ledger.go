package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidEvent     = errors.New("event draft is invalid")
	ErrInvalidDirection = errors.New("direction must be enter or exit")
	ErrVersionConflict  = errors.New("same state version with conflicting direction")
	ErrEventUnknown     = errors.New("event key not found")
	ErrStateUnknown     = errors.New("fence state not found")
	ErrAlreadyReversed  = errors.New("event already reversed")
	ErrInvalidAck       = errors.New("downstream identity is required")
	ErrInvalidReason    = errors.New("reverse reason is required")
)

const (
	DirectionEnter = "enter"
	DirectionExit  = "exit"

	EventEmitted  = "emitted"
	EventAcked    = "acked"
	EventReversed = "reversed"

	keySeparator  = "|"
	eventIDPrefix = "geo-evt-"
)

// EventDraft 是到达台账的一条围栏事件草稿。
type EventDraft struct {
	DeviceID     string
	FenceID      string
	Direction    string
	StateVersion int
	Evidence     string
}

// GeoEvent 是台账里的一条有效事件。
type GeoEvent struct {
	EventID      string
	DeviceID     string
	FenceID      string
	Direction    string
	StateVersion int
	Evidence     string
	State        string
	ReverseOf    string
	// Reason 仅用于反向事件，记录撤销原因。
	Reason string
}

// EmitResult 描述一次投递的结果：新建、重复或低版本补证据。
type EmitResult struct {
	Event     GeoEvent
	Created   bool
	Duplicate bool
	Stale     bool
}

// FenceState 是某设备在某围栏上的当前状态。
type FenceState struct {
	DeviceID     string
	FenceID      string
	Direction    string
	StateVersion int
	EventID      string
	Evidence     []string
}

// DuplicateRecord 记录同一幂等键的重复次数。
type DuplicateRecord struct {
	Key     string
	EventID string
	Count   int
}

// fenceRef 是设备与围栏的复合定位键。
type fenceRef struct {
	deviceID string
	fenceID  string
}

// fenceCurrent 保存某设备某围栏的版本前沿与挂在当前态上的晚到证据。
type fenceCurrent struct {
	direction    string
	stateVersion int
	eventID      string
	evidence     []string
}

// GeoEventVersionLedger 维护围栏事件的状态版本、幂等键与回执记账。
// 所有生成、重复登记、回执与撤销都在同一把 mu 临界区内完成。
type GeoEventVersionLedger struct {
	mu sync.Mutex

	// events 按 EventID 保存全部有效事件，含正向事件与反向事件，只追加不删除。
	events map[string]*GeoEvent
	// keyToEvent 把四段幂等键映射到首次产生它的正向事件标识。
	keyToEvent map[string]string
	// dupCount 累计每个幂等键在首次有效事件之后的重复到达次数。
	dupCount map[string]int
	// states 记录每个设备围栏当前的版本前沿。
	states map[fenceRef]*fenceCurrent
	// acks 按事件标识记录已回执的不同下游身份。
	acks map[string]map[string]struct{}
	// reversedBy 记录原事件标识到反向事件标识的撤销链接，同一原事件只允许撤销一次。
	reversedBy map[string]string
	// seq 生成台账内单调递增的事件标识序号。
	seq int64
}

// NewGeoEventVersionLedger 建立一个空的事件台账。
func NewGeoEventVersionLedger() *GeoEventVersionLedger {
	return &GeoEventVersionLedger{
		events:     make(map[string]*GeoEvent),
		keyToEvent: make(map[string]string),
		dupCount:   make(map[string]int),
		states:     make(map[fenceRef]*fenceCurrent),
		acks:       make(map[string]map[string]struct{}),
		reversedBy: make(map[string]string),
	}
}

// buildKey 按设备、围栏、方向与状态版本四段拼出统一口径的幂等键，并完成入参校验。
func buildKey(d EventDraft) (string, error) {
	if d.DeviceID == "" || d.FenceID == "" || d.Direction == "" || d.StateVersion < 1 {
		return "", fmt.Errorf("%w: deviceID, fenceID, direction and StateVersion >= 1 are required", ErrInvalidEvent)
	}
	if d.Direction != DirectionEnter && d.Direction != DirectionExit {
		return "", fmt.Errorf("%w: direction=%q", ErrInvalidDirection, d.Direction)
	}
	return fmt.Sprintf("%s%s%s%s%s%s%d",
		d.DeviceID, keySeparator,
		d.FenceID, keySeparator,
		d.Direction, keySeparator,
		d.StateVersion), nil
}

func (l *GeoEventVersionLedger) newEventIDLocked() string {
	l.seq++
	return fmt.Sprintf("%s%06d", eventIDPrefix, l.seq)
}

// ExplainKey 返回设备、围栏、方向与状态版本组成的幂等键。
func (l *GeoEventVersionLedger) ExplainKey(d EventDraft) (string, error) {
	return buildKey(d)
}

// EmitEvent 投递一条事件，只有状态版本前进才生成有效事件。
// 同键同方向重复到达只登记重复并返回原事件；同版本异方向整条冲突拒绝；
// 低于当前版本的晚到只把证据挂到当前状态，不新增事件、不回退前沿。
func (l *GeoEventVersionLedger) EmitEvent(d EventDraft) (EmitResult, error) {
	key, err := buildKey(d)
	if err != nil {
		return EmitResult{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// 幂等键已存在：并发或重放的同一投递只登记重复，返回首次的有效事件。
	if eventID, exists := l.keyToEvent[key]; exists {
		l.dupCount[key]++
		original := l.events[eventID]
		return EmitResult{Event: *original, Duplicate: true}, nil
	}

	ref := fenceRef{deviceID: d.DeviceID, fenceID: d.FenceID}
	current := l.states[ref]

	// 与当前前沿同版本但方向不同：冲突，整条拒绝且不改当前态。
	if current != nil && d.StateVersion == current.stateVersion && d.Direction != current.direction {
		return EmitResult{}, fmt.Errorf("%w: device=%s fence=%s version=%d current=%q draft=%q",
			ErrVersionConflict, d.DeviceID, d.FenceID, d.StateVersion, current.direction, d.Direction)
	}

	// 低于当前版本的晚到（离线补报、缓存重放）：只补证据，不动版本与方向。
	if current != nil && d.StateVersion < current.stateVersion {
		current.evidence = append(current.evidence, d.Evidence)
		frontier := l.events[current.eventID]
		return EmitResult{Event: *frontier, Stale: true}, nil
	}

	// 首条事件，或状态版本严格前进（含版本跳跃）：追加一条有效事件并推进前沿。
	event := &GeoEvent{
		EventID:      l.newEventIDLocked(),
		DeviceID:     d.DeviceID,
		FenceID:      d.FenceID,
		Direction:    d.Direction,
		StateVersion: d.StateVersion,
		Evidence:     d.Evidence,
		State:        EventEmitted,
	}
	l.events[event.EventID] = event
	l.keyToEvent[key] = event.EventID
	l.states[ref] = &fenceCurrent{
		direction:    d.Direction,
		stateVersion: d.StateVersion,
		eventID:      event.EventID,
	}

	return EmitResult{Event: *event, Created: true}, nil
}

// DedupeEvent 判断某个幂等键是否已经存在，不产生新事件、不推进版本、不登记重复次数。
func (l *GeoEventVersionLedger) DedupeEvent(d EventDraft) (bool, error) {
	key, err := buildKey(d)
	if err != nil {
		return false, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	_, exists := l.keyToEvent[key]
	return exists, nil
}

// AckEvent 按事件登记下游回执，同一下游重复回执不重复计数，返回当前不同下游数量。
func (l *GeoEventVersionLedger) AckEvent(eventID, downstream string) (int, error) {
	if strings.TrimSpace(downstream) == "" {
		return 0, fmt.Errorf("%w", ErrInvalidAck)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	event, exists := l.events[eventID]
	if !exists {
		return 0, fmt.Errorf("%w: eventID=%s", ErrEventUnknown, eventID)
	}

	downstreams, exists := l.acks[eventID]
	if !exists {
		downstreams = make(map[string]struct{})
		l.acks[eventID] = downstreams
	}
	downstreams[downstream] = struct{}{}

	// 已撤销标记优先，回执只改变未撤销事件的生命周期投影。
	if event.State != EventReversed {
		event.State = EventAcked
	}

	return len(downstreams), nil
}

// ReplayEvent 只读重放一条历史事件供审计核对，不改变当前态、不增加回执。
// 已撤销事件与反向事件同样可重放。
func (l *GeoEventVersionLedger) ReplayEvent(eventID string) (GeoEvent, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	event, exists := l.events[eventID]
	if !exists {
		return GeoEvent{}, fmt.Errorf("%w: eventID=%s", ErrEventUnknown, eventID)
	}
	return *event, nil
}

// GetEventState 返回设备与围栏的当前方向、版本前沿以及挂在当前态上的晚到证据。
func (l *GeoEventVersionLedger) GetEventState(deviceID, fenceID string) (FenceState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	current, exists := l.states[fenceRef{deviceID: deviceID, fenceID: fenceID}]
	if !exists {
		return FenceState{}, fmt.Errorf("%w: device=%s fence=%s", ErrStateUnknown, deviceID, fenceID)
	}

	return FenceState{
		DeviceID:     deviceID,
		FenceID:      fenceID,
		Direction:    current.direction,
		StateVersion: current.stateVersion,
		EventID:      current.eventID,
		Evidence:     append([]string(nil), current.evidence...),
	}, nil
}

// ListDuplicates 返回所有被登记过的重复幂等键，按键稳定排序，键与事件标识一一对应。
func (l *GeoEventVersionLedger) ListDuplicates() []DuplicateRecord {
	l.mu.Lock()
	defer l.mu.Unlock()

	records := make([]DuplicateRecord, 0, len(l.dupCount))
	for key, count := range l.dupCount {
		records = append(records, DuplicateRecord{
			Key:     key,
			EventID: l.keyToEvent[key],
			Count:   count,
		})
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Key < records[j].Key
	})
	return records
}

// ReverseEvent 为误判事件追加一条方向相反的反向事件：原事件保留并标记已撤销，
// 反向事件通过 ReverseOf 链接原事件并记录撤销原因。撤销只追加、不删除、不回滚，
// 不清理原事件证据，也不删除既有回执；同一事件重复撤销返回 ErrAlreadyReversed。
func (l *GeoEventVersionLedger) ReverseEvent(eventID, reason string) (GeoEvent, error) {
	if strings.TrimSpace(reason) == "" {
		return GeoEvent{}, fmt.Errorf("%w", ErrInvalidReason)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	original, exists := l.events[eventID]
	if !exists {
		return GeoEvent{}, fmt.Errorf("%w: eventID=%s", ErrEventUnknown, eventID)
	}
	if reverseID, alreadyReversed := l.reversedBy[eventID]; alreadyReversed {
		return GeoEvent{}, fmt.Errorf("%w: original=%s reversedBy=%s", ErrAlreadyReversed, eventID, reverseID)
	}

	reverseDirection := DirectionExit
	if original.Direction == DirectionExit {
		reverseDirection = DirectionEnter
	}

	reverse := &GeoEvent{
		EventID:      l.newEventIDLocked(),
		DeviceID:     original.DeviceID,
		FenceID:      original.FenceID,
		Direction:    reverseDirection,
		StateVersion: original.StateVersion,
		Evidence:     original.Evidence,
		State:        EventEmitted,
		ReverseOf:    original.EventID,
		Reason:       reason,
	}

	l.events[reverse.EventID] = reverse
	l.reversedBy[original.EventID] = reverse.EventID
	original.State = EventReversed

	return *reverse, nil
}

// ListEvents 返回某设备在某围栏上的全部有效事件（含反向事件），
// 按状态版本升序、同版本按事件标识升序稳定排列。
func (l *GeoEventVersionLedger) ListEvents(deviceID, fenceID string) []GeoEvent {
	l.mu.Lock()
	defer l.mu.Unlock()

	events := make([]GeoEvent, 0)
	for _, event := range l.events {
		if event.DeviceID == deviceID && event.FenceID == fenceID {
			events = append(events, *event)
		}
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].StateVersion != events[j].StateVersion {
			return events[i].StateVersion < events[j].StateVersion
		}
		return events[i].EventID < events[j].EventID
	})
	return events
}

// AckCount 返回某条事件已登记的不同下游数量；未知事件报错。
func (l *GeoEventVersionLedger) AckCount(eventID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.events[eventID]; !exists {
		return 0, fmt.Errorf("%w: eventID=%s", ErrEventUnknown, eventID)
	}
	return len(l.acks[eventID]), nil
}

// EventCount 返回台账内全部有效事件数，含反向事件，不含仅补证据的晚到记录。
func (l *GeoEventVersionLedger) EventCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events)
}
