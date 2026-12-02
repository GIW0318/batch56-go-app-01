package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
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

const (
	batchCreated = "created"
	batchFrozen  = "frozen"
	batchRunning = "running"
	batchAborted = "aborted"

	wavePending    = "pending"
	waveExecuted   = "executed"
	waveRolledback = "rolledback"

	highRiskWave = 3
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
	mu sync.Mutex

	batchID     string
	state       string
	frozenAt    int64
	members     map[string]Item
	order       []string
	waves       []int
	waveState   map[int]string
	confirmed   map[int]bool
	confirmedAt map[int]int64
	results     []WaveResult
	resultIndex map[string]int
	next        []Item
	nextIndex   map[string]int
	abortReason string
}

// NewModerationWaveBatch 创建一个空的批量处置控制器。
func NewModerationWaveBatch() *ModerationWaveBatch {
	return &ModerationWaveBatch{
		state:       batchCreated,
		members:     make(map[string]Item),
		waveState:   make(map[int]string),
		confirmed:   make(map[int]bool),
		confirmedAt: make(map[int]int64),
		resultIndex: make(map[string]int),
		nextIndex:   make(map[string]int),
	}
}

// CreateBatch 按对象清单建立批次。
func (b *ModerationWaveBatch) CreateBatch(batchID string, items []Item) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if strings.TrimSpace(batchID) == "" || len(items) == 0 {
		return ErrInvalidBatch
	}
	if b.batchID != "" || len(b.members) != 0 || len(b.next) != 0 {
		return ErrInvalidBatch
	}

	members := make(map[string]Item, len(items))
	order := make([]string, 0, len(items))
	for _, item := range items {
		if !validItem(item) {
			return ErrInvalidBatch
		}
		if _, exists := members[item.Key]; exists {
			return ErrInvalidBatch
		}
		members[item.Key] = item
		order = append(order, item.Key)
	}

	b.batchID = batchID
	b.state = batchCreated
	b.frozenAt = 0
	b.members = members
	b.order = order
	b.waveState = make(map[int]string)
	b.confirmed = make(map[int]bool)
	b.confirmedAt = make(map[int]int64)
	b.results = nil
	b.resultIndex = make(map[string]int)
	b.next = nil
	b.nextIndex = make(map[string]int)
	b.abortReason = ""
	b.rebuildWavesLocked()
	return nil
}

// FreezeMembers 冻结批次成员，之后新对象进入下一批。
func (b *ModerationWaveBatch) FreezeMembers(at int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == batchAborted {
		return ErrBatchAborted
	}
	if b.batchID == "" || len(b.members) == 0 {
		return ErrInvalidBatch
	}
	if b.state == batchFrozen || b.state == batchRunning {
		return nil
	}
	if b.state != batchCreated {
		return ErrNotFrozen
	}

	b.frozenAt = at
	b.state = batchFrozen
	b.rebuildWavesLocked()
	return nil
}

// OfferItem 接收一个新对象，冻结后只登记到下一批清单。
func (b *ModerationWaveBatch) OfferItem(key string, risk int, action string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.batchID == "" || !validItem(Item{Key: key, Risk: risk, Action: action}) {
		return ErrInvalidBatch
	}

	if b.state == batchCreated {
		if _, exists := b.members[key]; exists {
			return ErrInvalidBatch
		}
		b.members[key] = Item{Key: key, Risk: risk, Action: action}
		b.order = append(b.order, key)
		b.rebuildWavesLocked()
		return nil
	}

	if _, exists := b.nextIndex[key]; exists {
		return nil
	}
	b.nextIndex[key] = len(b.next)
	b.next = append(b.next, Item{Key: key, Risk: risk, Action: action})
	return nil
}

// RunWave 执行一个风险波次。
func (b *ModerationWaveBatch) RunWave(wave int) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == batchAborted {
		return ErrBatchAborted
	}
	if b.state == batchCreated {
		return ErrNotFrozen
	}
	if !b.hasWaveLocked(wave) {
		return ErrWaveOrder
	}

	state := b.waveState[wave]
	if state == waveExecuted {
		return nil
	}
	if !b.waveOrderAllowsLocked(wave) {
		return ErrWaveOrder
	}
	if wave == highRiskWave && !b.confirmed[wave] {
		return ErrWaveNotConfirmed
	}

	for _, key := range b.order {
		item := b.members[key]
		if item.Risk == wave {
			b.upsertResultLocked(item.Key, wave, item.Action)
		}
	}
	b.waveState[wave] = waveExecuted
	b.state = batchRunning
	return nil
}

// ConfirmWave 对高风险波次做二次确认。
func (b *ModerationWaveBatch) ConfirmWave(wave int) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == batchAborted {
		return ErrBatchAborted
	}
	if wave != highRiskWave || !b.hasWaveLocked(wave) {
		return ErrInvalidBatch
	}
	if b.state == batchCreated {
		return ErrNotFrozen
	}
	if b.confirmed[wave] {
		return nil
	}

	b.confirmed[wave] = true
	b.confirmedAt[wave] = time.Now().UnixNano()
	return nil
}

// AbortBatch 中止批次，已执行波次保留。
func (b *ModerationWaveBatch) AbortBatch(reason string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == batchAborted {
		return nil
	}
	if b.batchID == "" || len(b.members) == 0 {
		return ErrInvalidBatch
	}
	if b.state == batchCreated {
		return ErrNotFrozen
	}

	pendingWaves := make(map[int]bool)
	for wave, state := range b.waveState {
		if state == wavePending {
			pendingWaves[wave] = true
		}
	}
	for _, key := range b.order {
		item := b.members[key]
		if !pendingWaves[item.Risk] {
			continue
		}
		if _, exists := b.nextIndex[key]; !exists {
			b.nextIndex[key] = len(b.next)
			b.next = append(b.next, item)
		}
	}
	b.state = batchAborted
	b.abortReason = reason
	return nil
}

// RollbackWave 单独回退一个低风险波次。
func (b *ModerationWaveBatch) RollbackWave(wave int) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == batchAborted {
		return ErrBatchAborted
	}
	if b.state == batchCreated {
		return ErrNotFrozen
	}
	if wave == highRiskWave || !b.hasWaveLocked(wave) {
		return ErrWaveOrder
	}
	if b.waveState[wave] == waveRolledback {
		return nil
	}
	if b.waveState[wave] != waveExecuted {
		return ErrWaveOrder
	}

	b.removeResultsForWaveLocked(wave)
	b.waveState[wave] = waveRolledback
	return nil
}

// ApplyItem 按对象键提交一条处置结果，重复提交只更新动作。
func (b *ModerationWaveBatch) ApplyItem(key, action string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == batchAborted {
		return ErrBatchAborted
	}
	if b.state == batchCreated {
		return ErrNotFrozen
	}

	item, exists := b.members[key]
	if !exists {
		return ErrItemUnknown
	}
	b.upsertResultLocked(item.Key, item.Risk, action)
	return nil
}

// BatchState 返回批次状态。
func (b *ModerationWaveBatch) BatchState() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// Waves 返回本批存在的风险波次，按升序排列。
func (b *ModerationWaveBatch) Waves() []int {
	b.mu.Lock()
	defer b.mu.Unlock()

	waves := make([]int, len(b.waves))
	copy(waves, b.waves)
	return waves
}

// Results 返回全部处置结果。
func (b *ModerationWaveBatch) Results() []WaveResult {
	b.mu.Lock()
	defer b.mu.Unlock()

	results := make([]WaveResult, len(b.results))
	copy(results, b.results)
	return results
}

// NextBatchKeys 返回冻结之后新到的对象键。
func (b *ModerationWaveBatch) NextBatchKeys() []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	keys := make([]string, 0, len(b.next))
	for _, item := range b.next {
		keys = append(keys, item.Key)
	}
	return keys
}

// MemberCount 返回当前批成员数。
func (b *ModerationWaveBatch) MemberCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.members)
}

// WaveState 返回某个波次的状态。
func (b *ModerationWaveBatch) WaveState(wave int) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.waveState[wave]
}

type snapshotItem struct {
	Key    string `json:"key"`
	Risk   int    `json:"risk"`
	Action string `json:"action"`
}

type snapshotResult struct {
	Key    string `json:"key"`
	Wave   int    `json:"wave"`
	Action string `json:"action"`
}

type batchSnapshot struct {
	Version     int              `json:"version"`
	BatchID     string           `json:"batch_id"`
	State       string           `json:"state"`
	FrozenAt    int64            `json:"frozen_at"`
	Members     []snapshotItem   `json:"members"`
	WaveState   map[int]string   `json:"wave_state"`
	Confirmed   map[int]bool     `json:"confirmed"`
	ConfirmedAt map[int]int64    `json:"confirmed_at"`
	Results     []snapshotResult `json:"results"`
	Next        []snapshotItem   `json:"next"`
	AbortReason string           `json:"abort_reason,omitempty"`
}

// Snapshot 导出批次成员、波次状态与结果。
func (b *ModerationWaveBatch) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snapshot := batchSnapshot{
		Version:     1,
		BatchID:     b.batchID,
		State:       b.state,
		FrozenAt:    b.frozenAt,
		Members:     make([]snapshotItem, 0, len(b.order)),
		WaveState:   make(map[int]string, len(b.waveState)),
		Confirmed:   make(map[int]bool, len(b.confirmed)),
		ConfirmedAt: make(map[int]int64, len(b.confirmedAt)),
		Results:     make([]snapshotResult, 0, len(b.results)),
		Next:        make([]snapshotItem, 0, len(b.next)),
		AbortReason: b.abortReason,
	}
	for _, key := range b.order {
		item := b.members[key]
		snapshot.Members = append(snapshot.Members, snapshotItem{
			Key: item.Key, Risk: item.Risk, Action: item.Action,
		})
	}
	for wave, state := range b.waveState {
		snapshot.WaveState[wave] = state
	}
	for wave, confirmed := range b.confirmed {
		snapshot.Confirmed[wave] = confirmed
	}
	for wave, at := range b.confirmedAt {
		snapshot.ConfirmedAt[wave] = at
	}
	for _, result := range b.results {
		snapshot.Results = append(snapshot.Results, snapshotResult{
			Key: result.Key, Wave: result.Wave, Action: result.Action,
		})
	}
	for _, item := range b.next {
		snapshot.Next = append(snapshot.Next, snapshotItem{
			Key: item.Key, Risk: item.Risk, Action: item.Action,
		})
	}
	return json.Marshal(snapshot)
}

// Restore 从快照恢复批次成员、波次状态与结果。
func (b *ModerationWaveBatch) Restore(data []byte) error {
	var snapshot batchSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrInvalidBatch
	}
	if snapshot.Version != 1 || !validBatchState(snapshot.State) {
		return ErrInvalidBatch
	}

	members := make(map[string]Item, len(snapshot.Members))
	order := make([]string, 0, len(snapshot.Members))
	for _, item := range snapshot.Members {
		member := Item{Key: item.Key, Risk: item.Risk, Action: item.Action}
		if !validItem(member) {
			return ErrInvalidBatch
		}
		if _, exists := members[item.Key]; exists {
			return ErrInvalidBatch
		}
		members[item.Key] = member
		order = append(order, item.Key)
	}
	if len(members) == 0 {
		if snapshot.BatchID != "" || len(snapshot.Next) != 0 || len(snapshot.Results) != 0 {
			return ErrInvalidBatch
		}
	} else if strings.TrimSpace(snapshot.BatchID) == "" {
		return ErrInvalidBatch
	}

	waveState := make(map[int]string, len(snapshot.WaveState))
	for wave, state := range snapshot.WaveState {
		if !validWaveState(state) {
			return ErrInvalidBatch
		}
		waveState[wave] = state
	}
	waves := wavesForMembers(order, members)
	for _, wave := range waves {
		if _, exists := waveState[wave]; !exists {
			return ErrInvalidBatch
		}
	}
	if len(waveState) != len(waves) {
		return ErrInvalidBatch
	}

	confirmed := make(map[int]bool, len(snapshot.Confirmed))
	confirmedAt := make(map[int]int64, len(snapshot.ConfirmedAt))
	for wave, value := range snapshot.Confirmed {
		if wave != highRiskWave || !containsWave(waves, wave) {
			return ErrInvalidBatch
		}
		confirmed[wave] = value
	}
	for wave, at := range snapshot.ConfirmedAt {
		if wave != highRiskWave || !containsWave(waves, wave) || at < 0 {
			return ErrInvalidBatch
		}
		confirmedAt[wave] = at
	}
	if len(confirmedAt) > 0 && !confirmed[highRiskWave] {
		return ErrInvalidBatch
	}

	results := make([]WaveResult, 0, len(snapshot.Results))
	resultIndex := make(map[string]int, len(snapshot.Results))
	for _, result := range snapshot.Results {
		if _, exists := members[result.Key]; !exists {
			return ErrInvalidBatch
		}
		if _, exists := resultIndex[result.Key]; exists {
			return ErrInvalidBatch
		}
		if result.Wave != members[result.Key].Risk {
			return ErrInvalidBatch
		}
		resultIndex[result.Key] = len(results)
		results = append(results, WaveResult{
			Key: result.Key, Wave: result.Wave, Action: result.Action,
		})
	}

	next := make([]Item, 0, len(snapshot.Next))
	nextIndex := make(map[string]int, len(snapshot.Next))
	for _, item := range snapshot.Next {
		nextItem := Item{Key: item.Key, Risk: item.Risk, Action: item.Action}
		if !validItem(nextItem) {
			return ErrInvalidBatch
		}
		if _, exists := nextIndex[nextItem.Key]; exists {
			return ErrInvalidBatch
		}
		nextIndex[nextItem.Key] = len(next)
		next = append(next, nextItem)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.batchID = snapshot.BatchID
	b.state = snapshot.State
	b.frozenAt = snapshot.FrozenAt
	b.members = members
	b.order = order
	b.waves = waves
	b.waveState = waveState
	b.confirmed = confirmed
	b.confirmedAt = confirmedAt
	b.results = results
	b.resultIndex = resultIndex
	b.next = next
	b.nextIndex = nextIndex
	b.abortReason = snapshot.AbortReason
	return nil
}

func validItem(item Item) bool {
	return strings.TrimSpace(item.Key) != "" && item.Risk >= 1 && item.Risk <= 3
}

func validBatchState(state string) bool {
	switch state {
	case batchCreated, batchFrozen, batchRunning, batchAborted:
		return true
	default:
		return false
	}
}

func validWaveState(state string) bool {
	switch state {
	case wavePending, waveExecuted, waveRolledback:
		return true
	default:
		return false
	}
}

func (b *ModerationWaveBatch) rebuildWavesLocked() {
	b.waves = wavesForMembers(b.order, b.members)
	for _, wave := range b.waves {
		if _, exists := b.waveState[wave]; !exists {
			b.waveState[wave] = wavePending
		}
	}
}

func wavesForMembers(order []string, members map[string]Item) []int {
	waveSet := make(map[int]bool)
	for _, key := range order {
		waveSet[members[key].Risk] = true
	}
	waves := make([]int, 0, len(waveSet))
	for wave := range waveSet {
		waves = append(waves, wave)
	}
	sort.Ints(waves)
	return waves
}

func containsWave(waves []int, wave int) bool {
	for _, existing := range waves {
		if existing == wave {
			return true
		}
	}
	return false
}

func (b *ModerationWaveBatch) hasWaveLocked(wave int) bool {
	return containsWave(b.waves, wave)
}

func (b *ModerationWaveBatch) waveOrderAllowsLocked(wave int) bool {
	for _, candidate := range b.waves {
		if candidate >= wave {
			break
		}
		if b.waveState[candidate] == wavePending {
			return false
		}
	}
	return true
}

func (b *ModerationWaveBatch) upsertResultLocked(key string, wave int, action string) {
	if index, exists := b.resultIndex[key]; exists {
		b.results[index].Wave = wave
		b.results[index].Action = action
		return
	}
	b.resultIndex[key] = len(b.results)
	b.results = append(b.results, WaveResult{Key: key, Wave: wave, Action: action})
}

func (b *ModerationWaveBatch) removeResultsForWaveLocked(wave int) {
	b.removeResultsForWavesLocked(map[int]bool{wave: true})
}

func (b *ModerationWaveBatch) removeResultsForWavesLocked(waves map[int]bool) {
	results := make([]WaveResult, 0, len(b.results))
	resultIndex := make(map[string]int, len(b.results))
	for _, result := range b.results {
		if waves[result.Wave] {
			continue
		}
		resultIndex[result.Key] = len(results)
		results = append(results, result)
	}
	b.results = results
	b.resultIndex = resultIndex
}
