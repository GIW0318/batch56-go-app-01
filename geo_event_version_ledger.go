package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidEvent     = errors.New("event draft is invalid")
	ErrInvalidDirection = errors.New("direction must be enter or exit")
	ErrVersionConflict  = errors.New("same state version with conflicting direction")
	ErrEventUnknown     = errors.New("event key not found")
	ErrStateUnknown     = errors.New("fence state not found")
	ErrAlreadyReversed  = errors.New("event already reversed")
	ErrInvalidAck       = errors.New("downstream identity is required")
)

const (
	DirectionEnter = "enter"
	DirectionExit  = "exit"

	EventEmitted  = "emitted"
	EventAcked    = "acked"
	EventReversed = "reversed"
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

// GeoEventVersionLedger 维护围栏事件的状态版本、幂等键与回执记账。
type GeoEventVersionLedger struct {
	mu sync.Mutex
}

// NewGeoEventVersionLedger 建立一个空的事件台账。
func NewGeoEventVersionLedger() *GeoEventVersionLedger {
	return &GeoEventVersionLedger{}
}

// ExplainKey 返回设备、围栏、方向与状态版本组成的幂等键。
func (l *GeoEventVersionLedger) ExplainKey(d EventDraft) (string, error) {
	return "", errNotImplemented
}

// EmitEvent 投递一条事件，只有状态版本前进才生成有效事件。
func (l *GeoEventVersionLedger) EmitEvent(d EventDraft) (EmitResult, error) {
	return EmitResult{}, errNotImplemented
}

// DedupeEvent 判断某个幂等键是否已经存在，不产生新事件。
func (l *GeoEventVersionLedger) DedupeEvent(d EventDraft) (bool, error) {
	return false, errNotImplemented
}

// AckEvent 按事件键登记下游回执，重复回执不重复计数。
func (l *GeoEventVersionLedger) AckEvent(eventID, downstream string) (int, error) {
	return 0, errNotImplemented
}

// ReplayEvent 重放一条历史事件供审计核对，不改变当前状态。
func (l *GeoEventVersionLedger) ReplayEvent(eventID string) (GeoEvent, error) {
	return GeoEvent{}, errNotImplemented
}

// GetEventState 返回设备与围栏的当前状态版本。
func (l *GeoEventVersionLedger) GetEventState(deviceID, fenceID string) (FenceState, error) {
	return FenceState{}, errNotImplemented
}

// ListDuplicates 返回所有被登记过的重复幂等键。
func (l *GeoEventVersionLedger) ListDuplicates() []DuplicateRecord {
	return nil
}

// ReverseEvent 为误判事件追加反向事件并保留原事件。
func (l *GeoEventVersionLedger) ReverseEvent(eventID, reason string) (GeoEvent, error) {
	return GeoEvent{}, errNotImplemented
}

// ListEvents 返回某设备在某围栏上的全部事件记录。
func (l *GeoEventVersionLedger) ListEvents(deviceID, fenceID string) []GeoEvent {
	return nil
}

// AckCount 返回某条事件已登记的不同下游数量。
func (l *GeoEventVersionLedger) AckCount(eventID string) (int, error) {
	return 0, errNotImplemented
}

// EventCount 返回台账内的事件记录总数，含反向事件。
func (l *GeoEventVersionLedger) EventCount() int {
	return 0
}
