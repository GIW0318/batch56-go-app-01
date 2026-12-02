package task

import "errors"

var (
	// errNotImplemented 标记尚未补齐的入口。
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidBatch 表示批次标识、成员清单或风险等级非法。
	ErrInvalidBatch = errors.New("invalid batch")
	// ErrNotFrozen 表示批次成员尚未冻结，当前状态不允许该操作。
	ErrNotFrozen = errors.New("batch members are not frozen")
	// ErrWaveOrder 表示波次顺序不允许该操作。
	ErrWaveOrder = errors.New("wave order does not allow this operation")
	// ErrWaveNotConfirmed 表示高风险波次尚未二次确认。
	ErrWaveNotConfirmed = errors.New("high risk wave needs confirmation")
	// ErrBatchAborted 表示批次已经中止。
	ErrBatchAborted = errors.New("batch already aborted")
	// ErrItemUnknown 表示对象不在本批成员清单中。
	ErrItemUnknown = errors.New("batch item unknown")
)

// Item 是一个待处置对象，风险等级取 1 到 3。
type Item struct {
	Key    string
	Risk   int
	Action string
}

// WaveResult 是一个对象的一条处置结果。
type WaveResult struct {
	Key    string
	Wave   int
	Action string
}

// ModerationWaveBatch 管理按风险分波推进的批量处置与中止。
type ModerationWaveBatch struct {
	batchID   string
	state     string
	members   map[string]Item
	order     []string
	waveState map[int]string
	confirmed map[int]bool
	results   []WaveResult
	next      []string
}

// NewModerationWaveBatch 创建一个空的批量处置控制器。
func NewModerationWaveBatch() *ModerationWaveBatch {
	return &ModerationWaveBatch{}
}

// CreateBatch 按对象清单建立批次。
func (b *ModerationWaveBatch) CreateBatch(batchID string, items []Item) error {
	return errNotImplemented
}

// FreezeMembers 冻结批次成员，之后新对象进入下一批。
func (b *ModerationWaveBatch) FreezeMembers(at int64) error {
	return errNotImplemented
}

// OfferItem 接收一个新对象，冻结后只登记到下一批清单。
func (b *ModerationWaveBatch) OfferItem(key string, risk int, action string) error {
	return errNotImplemented
}

// RunWave 执行一个风险波次。
func (b *ModerationWaveBatch) RunWave(wave int) error {
	return errNotImplemented
}

// ConfirmWave 对高风险波次做二次确认。
func (b *ModerationWaveBatch) ConfirmWave(wave int) error {
	return errNotImplemented
}

// AbortBatch 中止批次，已执行波次保留。
func (b *ModerationWaveBatch) AbortBatch(reason string) error {
	return errNotImplemented
}

// RollbackWave 单独回退一个低风险波次。
func (b *ModerationWaveBatch) RollbackWave(wave int) error {
	return errNotImplemented
}

// ApplyItem 按对象键提交一条处置结果，重复提交只更新动作。
func (b *ModerationWaveBatch) ApplyItem(key, action string) error {
	return errNotImplemented
}

// BatchState 返回批次状态。
func (b *ModerationWaveBatch) BatchState() string {
	return ""
}

// Waves 返回本批存在的风险波次，按升序排列。
func (b *ModerationWaveBatch) Waves() []int {
	return nil
}

// Results 返回全部处置结果。
func (b *ModerationWaveBatch) Results() []WaveResult {
	return nil
}

// NextBatchKeys 返回冻结之后新到的对象键。
func (b *ModerationWaveBatch) NextBatchKeys() []string {
	return nil
}

// MemberCount 返回当前批成员数。
func (b *ModerationWaveBatch) MemberCount() int {
	return 0
}

// WaveState 返回某个波次的状态。
func (b *ModerationWaveBatch) WaveState(wave int) string {
	return ""
}

// Snapshot 导出批次成员、波次状态与结果。
func (b *ModerationWaveBatch) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 从快照恢复批次成员、波次状态与结果。
func (b *ModerationWaveBatch) Restore(data []byte) error {
	return errNotImplemented
}
