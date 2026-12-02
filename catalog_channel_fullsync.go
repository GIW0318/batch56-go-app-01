package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidChannel   = errors.New("invalid channel id")
	ErrInvalidSKU       = errors.New("invalid sku id")
	ErrInvalidDelta     = errors.New("invalid delta entry")
	ErrInvalidCursor    = errors.New("invalid channel cursor")
	ErrSessionNotFound  = errors.New("sync session not found")
	ErrSyncInProgress   = errors.New("a sync session is already in progress for this channel")
	ErrSyncState        = errors.New("sync session is not in the required state")
	ErrCursorRegression = errors.New("channel cursor must not go backwards")
	ErrPendingNotFound  = errors.New("pending channel item not found")
)

const (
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
	pendings      map[string]map[string]*PendingItem
	cursors       map[string]int64
}

// NewChannelFullSyncAligner builds an empty channel full-sync aligner.
func NewChannelFullSyncAligner() *ChannelFullSyncAligner {
	return &ChannelFullSyncAligner{}
}

// RegisterLocalSKU registers one SKU in the local catalog.
func (a *ChannelFullSyncAligner) RegisterLocalSKU(skuID string, price int64) error {
	return errNotImplemented
}

// BeginFullSync pins the current catalog generation and opens a sync session.
func (a *ChannelFullSyncAligner) BeginFullSync(channelID string) (SyncSession, error) {
	return SyncSession{}, errNotImplemented
}

// SnapshotGeneration returns the catalog generation pinned by one session.
func (a *ChannelFullSyncAligner) SnapshotGeneration(sessionID string) (int64, error) {
	return 0, errNotImplemented
}

// QueueDelta records one local change and queues it while a sync is active.
func (a *ChannelFullSyncAligner) QueueDelta(channelID, skuID string, price int64) (DeltaEntry, error) {
	return DeltaEntry{}, errNotImplemented
}

// ApplyFullResult stages the channel baseline of one session.
func (a *ChannelFullSyncAligner) ApplyFullResult(sessionID string, items []ChannelItem) (FullResult, error) {
	return FullResult{}, errNotImplemented
}

// CompleteSync commits the staged baseline and marks the session completed.
func (a *ChannelFullSyncAligner) CompleteSync(sessionID string) (SyncSession, error) {
	return SyncSession{}, errNotImplemented
}

// ApplyDeltaAfter replays queued deltas newer than the pinned generation.
func (a *ChannelFullSyncAligner) ApplyDeltaAfter(sessionID string) ([]DeltaEntry, error) {
	return nil, errNotImplemented
}

// MarkExtra records one channel-extra SKU as awaiting confirmation.
func (a *ChannelFullSyncAligner) MarkExtra(channelID, skuID string) (PendingItem, error) {
	return PendingItem{}, errNotImplemented
}

// ResolvePending confirms whether one channel-extra SKU is kept or deleted.
func (a *ChannelFullSyncAligner) ResolvePending(channelID, skuID string, keep bool) (PendingItem, error) {
	return PendingItem{}, errNotImplemented
}

// ListPending lists the channel-extra SKUs still awaiting confirmation.
func (a *ChannelFullSyncAligner) ListPending(channelID string) []PendingItem {
	return nil
}

// AckChannel advances the confirmed cursor of one channel.
func (a *ChannelFullSyncAligner) AckChannel(channelID string, cursor int64) error {
	return errNotImplemented
}

// AbortSync aborts one session and keeps the channel state unchanged.
func (a *ChannelFullSyncAligner) AbortSync(sessionID string) error {
	return errNotImplemented
}

// ChannelCursor returns the confirmed cursor of one channel.
func (a *ChannelFullSyncAligner) ChannelCursor(channelID string) (int64, error) {
	return 0, errNotImplemented
}

// ChannelPrice returns the price currently applied on the channel side.
func (a *ChannelFullSyncAligner) ChannelPrice(channelID, skuID string) (int64, bool) {
	return 0, false
}

// SessionState returns the state of one sync session.
func (a *ChannelFullSyncAligner) SessionState(sessionID string) (string, error) {
	return "", errNotImplemented
}
