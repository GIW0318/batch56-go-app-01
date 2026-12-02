package task

import (
	"errors"
	"sync"
)

var (
	// ErrUnknownLine 表示批次行不存在。
	ErrUnknownLine = errors.New("unknown batch line")
	// ErrInvalidLine 表示批次行标识重复或字段非法。
	ErrInvalidLine = errors.New("invalid batch line")
	// ErrNoCapacity 表示司机可用容量不足，预占失败。
	ErrNoCapacity = errors.New("no driver capacity")
	// ErrLineState 表示当前行状态不允许该操作。
	ErrLineState = errors.New("line state does not allow this operation")
	// ErrBatchFinished 表示批次已经收口或转人工。
	ErrBatchFinished = errors.New("batch already finished")
)

// 行状态取值。
const (
	LinePending    = "pending"
	LineReserved   = "reserved"
	LineDispatched = "dispatched"
	LineFailed     = "failed"
	LineManual     = "manual"
)

// 批次状态取值。
const (
	BatchRunning  = "running"
	BatchRetrying = "retrying"
	BatchClosed   = "closed"
	BatchPartial  = "partial"
	BatchManual   = "manual"
)

// DispatchBatch 管理一批派单行的逐单预占、失败重试与超时转人工。
// 所有状态读写都在 mu 临界区内完成，保证批次状态与行状态的变更原子，
// 并发预占与截止扫描不会重复占用同一司机容量。
type DispatchBatch struct {
	mu       sync.Mutex
	batchID  string
	created  int64
	deadline int64
	state    string
	lines    map[string]*batchLine
	order    []string
	reserved map[string]int
	success  []string
	failed   []string
	manual   []string
	closed   bool
}

type batchLine struct {
	key     string
	driver  string
	state   string
	retries int
}

// NewBatch 以创建时刻与总截止秒数创建派单批次。
// 唯一截止时刻 = createdAt + deadlineSeconds，后续重试、收口都不会延长它。
func NewBatch(batchID string, createdAt, deadlineSeconds int64) *DispatchBatch {
	return &DispatchBatch{
		batchID:  batchID,
		created:  createdAt,
		deadline: createdAt + deadlineSeconds,
		state:    BatchRunning,
		lines:    make(map[string]*batchLine),
		reserved: make(map[string]int),
	}
}

// AddLine 向批次加入一行派单。行键按加入顺序去重；行键或司机为空、
// 行键已存在时返回 ErrInvalidLine。新行初始为 pending。
func (b *DispatchBatch) AddLine(key, driver string) error {
	if key == "" || driver == "" {
		return ErrInvalidLine
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.lines[key]; exists {
		return ErrInvalidLine
	}
	b.lines[key] = &batchLine{key: key, driver: driver, state: LinePending}
	b.order = append(b.order, key)
	return nil
}

// ReservePerLine 为单行预占一个司机容量。
// 容量判断只使用调用方给出的 freeCapacity：大于零即预占成功，行转 reserved
// 并给对应司机计一个占用；否则行转 failed 并返回 ErrNoCapacity，不占用任何
// 司机容量，也不影响其他行。同一行重复预占幂等，不重复记账。
func (b *DispatchBatch) ReservePerLine(key string, freeCapacity int) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	line, ok := b.lines[key]
	if !ok {
		return ErrUnknownLine
	}

	switch line.state {
	case LinePending:
		if freeCapacity <= 0 {
			line.state = LineFailed
			return ErrNoCapacity
		}
		line.state = LineReserved
		b.reserved[line.driver]++
		return nil
	case LineReserved:
		// 首次预占已经记账，重复预占不重复占用。
		return nil
	default:
		return ErrLineState
	}
}

// DispatchLine 把已预占（reserved）的行派给司机，成功后行转 dispatched。
// 其他行状态一律返回 ErrLineState。
func (b *DispatchBatch) DispatchLine(key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	line, ok := b.lines[key]
	if !ok {
		return ErrUnknownLine
	}
	if line.state != LineReserved {
		return ErrLineState
	}
	line.state = LineDispatched
	return nil
}

// RollbackLine 回滚一行的预占：仅接受 reserved 行，释放该司机占用并把行转
// failed。对已派单或其他状态的行回滚返回 ErrLineState，占用保持不变。
func (b *DispatchBatch) RollbackLine(key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	line, ok := b.lines[key]
	if !ok {
		return ErrUnknownLine
	}
	if line.state != LineReserved {
		return ErrLineState
	}
	b.releaseReservedLocked(line.driver)
	line.state = LineFailed
	return nil
}

// RetryFailed 只重试当前处于 failed 的行，按加入顺序逐行处理；dispatched 等
// 成功行不会进入重试，因此不会被第二次派出。重试容量以本轮 freeCapacity
// 快照为准：司机可用容量大于零才真正重派，行转 dispatched、重试次数加一，
// 并按“重派即重新预占并派出”补记一个司机占用；容量已被占用的行保持 failed，
// 不排队等待，也不阻塞其他行。返回本轮真正重派成功的行键。
// 至少一行重派成功时批次状态转为 retrying；没有成功行时状态不变。
func (b *DispatchBatch) RetryFailed(freeCapacity map[string]int) []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	retried := make([]string, 0)
	for _, key := range b.order {
		line := b.lines[key]
		if line.state != LineFailed {
			continue
		}
		if freeCapacity[line.driver] <= 0 {
			continue
		}
		line.state = LineDispatched
		line.retries++
		b.reserved[line.driver]++
		retried = append(retried, key)
	}

	if len(retried) > 0 {
		b.state = BatchRetrying
	}
	return retried
}

// CloseBatch 收口批次，按加入顺序返回成功清单（dispatched）与失败清单
// （failed）。全部成功时批次为 closed，存在失败行时为 partial；清单与行的
// 实际状态一致。首次收口固化两份清单，重复收口返回同样的清单副本。
func (b *DispatchBatch) CloseBatch() ([]string, []string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return cloneStringList(b.success), cloneStringList(b.failed)
	}

	success := make([]string, 0)
	failed := make([]string, 0)
	for _, key := range b.order {
		switch b.lines[key].state {
		case LineDispatched:
			success = append(success, key)
		case LineFailed:
			failed = append(failed, key)
		}
	}

	b.success = success
	b.failed = failed
	b.closed = true
	if len(failed) == 0 {
		b.state = BatchClosed
	} else {
		b.state = BatchPartial
	}
	return cloneStringList(success), cloneStringList(failed)
}

// DeadlineSweep 在 now 到达唯一总截止时刻（now >= deadline）后执行收口扫描：
// 所有未派单（非 dispatched、非 manual）的行释放本批预占并转 manual，批次
// 转 manual，返回本次新转人工的行键清单（按加入顺序）。截止时刻之前扫描不做
// 任何变更，也不推进批次状态；扫描可重复执行，已转人工的行不会再次进入清单，
// 同一截止时刻只发生一次转人工。
func (b *DispatchBatch) DeadlineSweep(now int64) []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	if now < b.deadline {
		return nil
	}

	escalated := make([]string, 0)
	for _, key := range b.order {
		line := b.lines[key]
		if line.state == LineDispatched || line.state == LineManual {
			continue
		}
		if line.state == LineReserved {
			b.releaseReservedLocked(line.driver)
		}
		line.state = LineManual
		b.manual = append(b.manual, key)
		escalated = append(escalated, key)
	}

	if len(escalated) > 0 {
		b.state = BatchManual
	}
	return escalated
}

// AssignManual 为已转人工（manual）的行单独指派司机，记录人工渠道的指派结果。
// 该操作只接受 manual 行，且不改变行的人工状态与占用台账，也不重新打开批次
// 状态；因此收口/扫描之后仍可逐行指派，批次状态保持原样。
func (b *DispatchBatch) AssignManual(key, driver string) error {
	if key == "" || driver == "" {
		return ErrInvalidLine
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	line, ok := b.lines[key]
	if !ok {
		return ErrUnknownLine
	}
	if line.state != LineManual {
		return ErrLineState
	}
	line.driver = driver
	return nil
}

// LineState 返回单行状态；行不存在时返回空字符串。
func (b *DispatchBatch) LineState(key string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if line, ok := b.lines[key]; ok {
		return line.state
	}
	return ""
}

// BatchState 返回批次状态。
func (b *DispatchBatch) BatchState() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// ReservedCount 返回某个司机当前被本批预占/在途占用的容量数，
// 即状态为 reserved 或由预占进入 dispatched 的行计数，回滚与超时释放后扣减。
func (b *DispatchBatch) ReservedCount(driver string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reserved[driver]
}

// RetryCount 返回单行真正重派成功的次数；未发生过重派为 0。
func (b *DispatchBatch) RetryCount(key string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if line, ok := b.lines[key]; ok {
		return line.retries
	}
	return 0
}

// SuccessList 返回最近一次收口固化的成功清单副本。
func (b *DispatchBatch) SuccessList() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneStringList(b.success)
}

// FailedList 返回最近一次收口固化的失败清单副本。
func (b *DispatchBatch) FailedList() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneStringList(b.failed)
}

// ManualList 返回截止扫描累计转人工的行键清单副本（按加入顺序）。
func (b *DispatchBatch) ManualList() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneStringList(b.manual)
}

// releaseReservedLocked 释放一个司机占用并在归零后删除台账键；
// 调用方必须持有 b.mu。
func (b *DispatchBatch) releaseReservedLocked(driver string) {
	if b.reserved[driver] > 0 {
		b.reserved[driver]--
	}
	if b.reserved[driver] <= 0 {
		delete(b.reserved, driver)
	}
}

// cloneStringList 返回清单的防御性副本，避免调用方改写内部台账。
func cloneStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}
