package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidChannel   = errors.New("invalid channel id")
	ErrInvalidSKU       = errors.New("invalid sku id")
	ErrInvalidDelta     = errors.New("invalid delta entry")
	ErrInvalidCursor    = errors.New("invalid channel cursor")
	ErrSessionNotFound  = errors.New("sync session not found")
	ErrSyncInProgress   = errors.New("a sync session is already in progress for this channel")
	ErrSyncState        = errors.New("sync session is not in the required state")
	ErrCursorRegression = errors.New("channel cursor must not go backwards")
	ErrPendingNotFound  = errors.New("pending channel item not found")
	ErrDeltaQueueFull   = errors.New("delta queue is full")
)

const (
	deltaQueueCapacity = 1024

	SessionStarted   = "started"
	SessionBaseline  = "baseline_applied"
	SessionCompleted = "completed"
	SessionAcked     = "acked"
	SessionAborted   = "aborted"

	PendingPending = "pending"
	PendingKept    = "kept"
	PendingDeleted = "confirmed_delete"
)

// ChannelItem is one SKU of a channel full-sync result.
type ChannelItem struct {
	SKUID   string
	Price   int64
	Present bool
}

// SyncSession is one full-sync session of a channel.
type SyncSession struct {
	SessionID string
	ChannelID string
	PinnedGen int64
	State     string
	Cursor    int64
	Acked     bool
	Seq       int64
}

// DeltaEntry is one local change queued during a full sync.
type DeltaEntry struct {
	DeltaID   string
	ChannelID string
	SKUID     string
	Price     int64
	Gen       int64
	Seq       int64
	Applied   bool
}

// PendingItem is one channel-extra SKU awaiting confirmation.
type PendingItem struct {
	ChannelID string
	SKUID     string
	State     string
	Seq       int64
}

// FullResult is the staged baseline of one channel full sync.
type FullResult struct {
	SessionID string
	PinnedGen int64
	Applied   []ChannelItem
	Extras    []string
}

// ChannelFullSyncAligner pins the catalog generation at full-sync start,
// queues local changes and replays them after the baseline completes.
type ChannelFullSyncAligner struct {
	mu            sync.Mutex
	generation    int64
	sessionSeq    int64
	deltaSeq      int64
	pendingSeq    int64
	sessions      map[string]*SyncSession
	active        map[string]string
	last          map[string]string
	baselines     map[string][]ChannelItem
	extras        map[string][]string
	deltas        []*DeltaEntry
	local         map[string]int64
	channelPrices map[string]map[string]int64
	appliedSeq    map[string]int64
	pendings      map[string]map[string]*PendingItem
	cursors       map[string]int64
}

// NewChannelFullSyncAligner builds an empty channel full-sync aligner.
func NewChannelFullSyncAligner() *ChannelFullSyncAligner {
	return &ChannelFullSyncAligner{
		sessions:      make(map[string]*SyncSession),
		active:        make(map[string]string),
		last:          make(map[string]string),
		baselines:     make(map[string][]ChannelItem),
		extras:        make(map[string][]string),
		local:         make(map[string]int64),
		channelPrices: make(map[string]map[string]int64),
		appliedSeq:    make(map[string]int64),
		pendings:      make(map[string]map[string]*PendingItem),
		cursors:       make(map[string]int64),
	}
}

// RegisterLocalSKU registers one SKU in the local catalog.
func (a *ChannelFullSyncAligner) RegisterLocalSKU(skuID string, price int64) error {
	if skuID == "" {
		return ErrInvalidSKU
	}
	if price < 0 {
		return ErrInvalidDelta
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.local[skuID] = price
	return nil
}

// BeginFullSync pins the current catalog generation and opens a sync session.
func (a *ChannelFullSyncAligner) BeginFullSync(channelID string) (SyncSession, error) {
	if channelID == "" {
		return SyncSession{}, ErrInvalidChannel
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if sessionID, ok := a.active[channelID]; ok {
		if session := a.sessions[sessionID]; session != nil {
			switch session.State {
			case SessionStarted, SessionBaseline:
				return SyncSession{}, ErrSyncInProgress
			}
		}
	}
	if sessionID, ok := a.last[channelID]; ok {
		if session := a.sessions[sessionID]; session != nil {
			switch session.State {
			case SessionStarted, SessionBaseline:
				return SyncSession{}, ErrSyncInProgress
			case SessionCompleted:
				if a.cursors[channelID] < session.Cursor {
					return SyncSession{}, ErrSyncInProgress
				}
			}
		}
	}

	a.sessionSeq++
	session := &SyncSession{
		SessionID: fmt.Sprintf("%s-%d", channelID, a.sessionSeq),
		ChannelID: channelID,
		PinnedGen: a.generation,
		State:     SessionStarted,
		Seq:       a.sessionSeq,
	}
	a.sessions[session.SessionID] = session
	a.active[channelID] = session.SessionID
	a.last[channelID] = session.SessionID
	return *session, nil
}

// SnapshotGeneration returns the catalog generation pinned by one session.
func (a *ChannelFullSyncAligner) SnapshotGeneration(sessionID string) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return 0, ErrSessionNotFound
	}
	return session.PinnedGen, nil
}

// QueueDelta records one local change and queues it while a sync is active.
func (a *ChannelFullSyncAligner) QueueDelta(channelID, skuID string, price int64) (DeltaEntry, error) {
	if channelID == "" {
		return DeltaEntry{}, ErrInvalidChannel
	}
	if skuID == "" {
		return DeltaEntry{}, ErrInvalidSKU
	}
	if price < 0 {
		return DeltaEntry{}, ErrInvalidDelta
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	var active *SyncSession
	if sessionID, ok := a.active[channelID]; ok {
		active = a.sessions[sessionID]
		if active != nil && active.State != SessionStarted && active.State != SessionBaseline {
			active = nil
		}
	}
	if active != nil && a.queuedDeltaCount(channelID, active.PinnedGen) >= deltaQueueCapacity {
		return DeltaEntry{}, errors.Join(ErrDeltaQueueFull, ErrSyncState)
	}

	a.generation++
	a.deltaSeq++
	entry := &DeltaEntry{
		DeltaID:   fmt.Sprintf("delta-%d", a.deltaSeq),
		ChannelID: channelID,
		SKUID:     skuID,
		Price:     price,
		Gen:       a.generation,
		Seq:       a.deltaSeq,
	}
	a.local[skuID] = price
	if active == nil {
		entry.Applied = true
		a.applyChannelPrice(channelID, skuID, price, entry.Seq)
	}
	a.deltas = append(a.deltas, entry)
	return *entry, nil
}

// ApplyFullResult stages the channel baseline of one session.
func (a *ChannelFullSyncAligner) ApplyFullResult(sessionID string, items []ChannelItem) (FullResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	session, ok := a.sessions[sessionID]
	if !ok {
		return FullResult{}, ErrSessionNotFound
	}
	if session.State != SessionStarted && session.State != SessionBaseline {
		return FullResult{}, ErrSyncState
	}

	applied := make([]ChannelItem, 0, len(items))
	extras := make([]string, 0)
	seenExtras := make(map[string]bool)
	for _, item := range items {
		if !item.Present {
			continue
		}
		applied = append(applied, item)
		if _, known := a.local[item.SKUID]; !known && !seenExtras[item.SKUID] {
			seenExtras[item.SKUID] = true
			extras = append(extras, item.SKUID)
		}
	}

	a.baselines[sessionID] = applied
	a.extras[sessionID] = extras
	session.State = SessionBaseline
	return FullResult{
		SessionID: sessionID,
		PinnedGen: session.PinnedGen,
		Applied:   append([]ChannelItem(nil), applied...),
		Extras:    append([]string(nil), extras...),
	}, nil
}

// CompleteSync commits the staged baseline and marks the session completed.
func (a *ChannelFullSyncAligner) CompleteSync(sessionID string) (SyncSession, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	session, ok := a.sessions[sessionID]
	if !ok {
		return SyncSession{}, ErrSessionNotFound
	}
	if session.State != SessionBaseline {
		return SyncSession{}, ErrSyncState
	}
	baseline, ok := a.baselines[sessionID]
	if !ok {
		return SyncSession{}, ErrSyncState
	}

	prices := make(map[string]int64, len(baseline))
	present := make(map[string]bool, len(baseline))
	for _, item := range baseline {
		prices[item.SKUID] = item.Price
		present[item.SKUID] = true
	}
	a.channelPrices[session.ChannelID] = prices
	a.reconcilePending(session.ChannelID, present, a.extras[sessionID])

	session.Cursor = session.Seq
	session.State = SessionCompleted
	delete(a.active, session.ChannelID)
	delete(a.baselines, sessionID)
	delete(a.extras, sessionID)
	return *session, nil
}

// ApplyDeltaAfter replays queued deltas newer than the pinned generation.
func (a *ChannelFullSyncAligner) ApplyDeltaAfter(sessionID string) ([]DeltaEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	session, ok := a.sessions[sessionID]
	if !ok {
		return nil, ErrSessionNotFound
	}
	if session.State != SessionCompleted && session.State != SessionAcked {
		return nil, ErrSyncState
	}

	replay := make([]*DeltaEntry, 0)
	for _, entry := range a.deltas {
		if entry.ChannelID != session.ChannelID || entry.Applied || entry.Gen <= session.PinnedGen {
			continue
		}
		replay = append(replay, entry)
	}
	sort.Slice(replay, func(i, j int) bool {
		return replay[i].Seq < replay[j].Seq
	})

	applied := make([]DeltaEntry, 0, len(replay))
	for _, entry := range replay {
		entry.Applied = true
		a.applyChannelPrice(entry.ChannelID, entry.SKUID, entry.Price, entry.Seq)
		applied = append(applied, *entry)
	}
	return applied, nil
}

// MarkExtra records one channel-extra SKU as awaiting confirmation.
func (a *ChannelFullSyncAligner) MarkExtra(channelID, skuID string) (PendingItem, error) {
	if channelID == "" {
		return PendingItem{}, ErrInvalidChannel
	}
	if skuID == "" {
		return PendingItem{}, ErrInvalidSKU
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if pending := a.pendingOf(channelID, skuID); pending != nil {
		return *pending, nil
	}
	a.pendingSeq++
	pending := &PendingItem{
		ChannelID: channelID,
		SKUID:     skuID,
		State:     PendingPending,
		Seq:       a.pendingSeq,
	}
	if a.pendings[channelID] == nil {
		a.pendings[channelID] = make(map[string]*PendingItem)
	}
	a.pendings[channelID][skuID] = pending
	return *pending, nil
}

// ResolvePending confirms whether one channel-extra SKU is kept or deleted.
func (a *ChannelFullSyncAligner) ResolvePending(channelID, skuID string, keep bool) (PendingItem, error) {
	if channelID == "" {
		return PendingItem{}, ErrInvalidChannel
	}
	if skuID == "" {
		return PendingItem{}, ErrInvalidSKU
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	pending := a.pendingOf(channelID, skuID)
	if pending == nil || pending.State != PendingPending {
		return PendingItem{}, ErrPendingNotFound
	}
	if keep {
		pending.State = PendingKept
	} else {
		pending.State = PendingDeleted
		if prices := a.channelPrices[channelID]; prices != nil {
			delete(prices, skuID)
		}
	}
	return *pending, nil
}

// ListPending lists the channel-extra SKUs still awaiting confirmation.
func (a *ChannelFullSyncAligner) ListPending(channelID string) []PendingItem {
	a.mu.Lock()
	defer a.mu.Unlock()

	pendingMap := a.pendings[channelID]
	if len(pendingMap) == 0 {
		return nil
	}
	pending := make([]PendingItem, 0, len(pendingMap))
	for _, item := range pendingMap {
		if item.State == PendingPending {
			pending = append(pending, *item)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].Seq < pending[j].Seq
	})
	return pending
}

// AckChannel advances the confirmed cursor of one channel.
func (a *ChannelFullSyncAligner) AckChannel(channelID string, cursor int64) error {
	if channelID == "" {
		return ErrInvalidChannel
	}
	if cursor < 0 {
		return ErrInvalidCursor
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if cursor < a.cursors[channelID] {
		return ErrCursorRegression
	}
	a.cursors[channelID] = cursor
	for _, session := range a.sessions {
		if session.ChannelID != channelID || session.State != SessionCompleted {
			continue
		}
		if session.Cursor <= cursor {
			session.State = SessionAcked
			session.Acked = true
		}
	}
	return nil
}

// AbortSync aborts one session and keeps the channel state unchanged.
func (a *ChannelFullSyncAligner) AbortSync(sessionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	session, ok := a.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if session.State != SessionStarted && session.State != SessionBaseline {
		return ErrSyncState
	}
	session.State = SessionAborted
	if a.active[session.ChannelID] == sessionID {
		delete(a.active, session.ChannelID)
	}
	delete(a.baselines, sessionID)
	delete(a.extras, sessionID)
	return nil
}

// ChannelCursor returns the confirmed cursor of one channel.
func (a *ChannelFullSyncAligner) ChannelCursor(channelID string) (int64, error) {
	if channelID == "" {
		return 0, ErrInvalidChannel
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cursors[channelID], nil
}

// ChannelPrice returns the price currently applied on the channel side.
func (a *ChannelFullSyncAligner) ChannelPrice(channelID, skuID string) (int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	prices := a.channelPrices[channelID]
	if prices == nil {
		return 0, false
	}
	price, ok := prices[skuID]
	return price, ok
}

// SessionState returns the state of one sync session.
func (a *ChannelFullSyncAligner) SessionState(sessionID string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return "", ErrSessionNotFound
	}
	return session.State, nil
}

func (a *ChannelFullSyncAligner) queuedDeltaCount(channelID string, pinnedGen int64) int {
	count := 0
	for _, entry := range a.deltas {
		if entry.ChannelID == channelID && !entry.Applied && entry.Gen > pinnedGen {
			count++
		}
	}
	return count
}

func (a *ChannelFullSyncAligner) applyChannelPrice(channelID, skuID string, price, seq int64) {
	if a.channelPrices[channelID] == nil {
		a.channelPrices[channelID] = make(map[string]int64)
	}
	key := channelID + "\x00" + skuID
	if applied, ok := a.appliedSeq[key]; ok && seq <= applied {
		return
	}
	a.channelPrices[channelID][skuID] = price
	a.appliedSeq[key] = seq
}

func (a *ChannelFullSyncAligner) pendingOf(channelID, skuID string) *PendingItem {
	pendingMap := a.pendings[channelID]
	if pendingMap == nil {
		return nil
	}
	return pendingMap[skuID]
}

func (a *ChannelFullSyncAligner) reconcilePending(channelID string, present map[string]bool, extras []string) {
	pendingMap := a.pendings[channelID]
	if pendingMap == nil {
		pendingMap = make(map[string]*PendingItem)
		a.pendings[channelID] = pendingMap
	}
	currentExtras := make(map[string]bool, len(extras))
	for _, skuID := range extras {
		currentExtras[skuID] = true
	}
	for skuID, pending := range pendingMap {
		if pending.State != PendingPending {
			continue
		}
		switch {
		case currentExtras[skuID]:
			continue
		case present[skuID]:
			pending.State = PendingKept
		default:
			pending.State = PendingDeleted
		}
	}
	for _, skuID := range extras {
		pending := pendingMap[skuID]
		switch {
		case pending == nil:
			a.pendingSeq++
			pendingMap[skuID] = &PendingItem{
				ChannelID: channelID,
				SKUID:     skuID,
				State:     PendingPending,
				Seq:       a.pendingSeq,
			}
		case pending.State == PendingDeleted:
			a.pendingSeq++
			pending.State = PendingPending
			pending.Seq = a.pendingSeq
		}
	}
}
