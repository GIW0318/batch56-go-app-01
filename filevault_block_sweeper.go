package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidBlock   = errors.New("invalid block")
	ErrBlockExists    = errors.New("block already exists")
	ErrUnknownBlock   = errors.New("unknown block")
	ErrInvalidFile    = errors.New("invalid file")
	ErrUnknownFile    = errors.New("unknown file")
	ErrUnknownSession = errors.New("unknown upload session")
	ErrSessionActive  = errors.New("upload session is already active")
	ErrRootsNotMarked = errors.New("roots are not marked")
	ErrSweepActive    = errors.New("sweep already in progress")
	ErrSweepNotActive = errors.New("no sweep in progress")
	ErrInvalidLimit   = errors.New("invalid sweep limit")
	ErrInvalidEpoch   = errors.New("invalid sweep epoch")
	ErrBlockSwept     = errors.New("block was swept in this epoch and must be retransmitted")
)

const (
	blockStateLive  = "live"
	blockStateSwept = "swept"
)

// Block is one stored content block.
type Block struct {
	ID         string
	Size       int64
	State      string
	SweptEpoch int
}

// MarkReport summarizes one root marking pass.
type MarkReport struct {
	MarkedBlocks int
	MarkedBytes  int64
	Roots        int
}

// SweepReport summarizes one sweep round.
type SweepReport struct {
	Epoch         int
	Released      []string
	ReleasedBytes int64
	Remaining     int
	AlreadySwept  bool
}

// Orphan is one unreferenced block.
type Orphan struct {
	ID   string
	Size int64
}

// BlockExplanation explains why a block was kept or swept.
type BlockExplanation struct {
	BlockID string
	State   string
	Reason  string
	Epoch   int
}

// SweepPolicy bounds one sweep round.
type SweepPolicy struct {
	MaxBlocksPerRound int
}

type blockRecord struct {
	ID         string
	Size       int64
	State      string
	SweptEpoch int
}

type sessionRecord struct {
	blocks []string
	active bool
}

// epochLedger is the candidate snapshot and release ledger of one sweep
// generation. The pending queue is consumed in identifier order, so repeating
// a round in the same epoch never releases a block twice.
type epochLedger struct {
	epoch         int
	candidates    []string
	pending       []string
	released      []string
	releasedBytes int64
	rounds        int
}

// FilevaultBlockSweeper owns blocks, reference roots and sweep generations.
type FilevaultBlockSweeper struct {
	mu     sync.Mutex
	policy SweepPolicy

	blocks   map[string]*blockRecord
	files    map[string][]string
	versions map[string][]string
	sessions map[string]*sessionRecord

	// marks maps a marked block ID to the first root reason that reached it.
	marks map[string]string

	rootsMarked bool
	epoch       int
	sweepActive bool

	current    *epochLedger
	epochBytes map[int]int64
}

// NewFilevaultBlockSweeper builds an empty sweeper with the given policy.
func NewFilevaultBlockSweeper(policy SweepPolicy) *FilevaultBlockSweeper {
	return &FilevaultBlockSweeper{
		policy:     policy,
		blocks:     make(map[string]*blockRecord),
		files:      make(map[string][]string),
		versions:   make(map[string][]string),
		sessions:   make(map[string]*sessionRecord),
		marks:      make(map[string]string),
		epochBytes: make(map[int]int64),
	}
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (s *FilevaultBlockSweeper) blockView(rec *blockRecord) Block {
	return Block{ID: rec.ID, Size: rec.Size, State: rec.State, SweptEpoch: rec.SweptEpoch}
}

// RegisterBlock registers one content block. Registration alone never makes a
// block a root; only the three root classes reach it during MarkRoots.
func (s *FilevaultBlockSweeper) RegisterBlock(blockID string, size int64) (Block, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if blockID == "" || size < 0 {
		return Block{}, ErrInvalidBlock
	}
	if _, exists := s.blocks[blockID]; exists {
		return Block{}, ErrBlockExists
	}
	rec := &blockRecord{ID: blockID, Size: size, State: blockStateLive}
	s.blocks[blockID] = rec
	return s.blockView(rec), nil
}

// PutFile replaces the block references of one file metadata record.
func (s *FilevaultBlockSweeper) PutFile(fileID string, blockIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if fileID == "" {
		return ErrInvalidFile
	}
	s.files[fileID] = cloneStrings(blockIDs)
	return nil
}

// MapVersion records the blocks reachable from one file version. A new version
// mapping can never point at a block that a sweep generation already released.
func (s *FilevaultBlockSweeper) MapVersion(versionID string, blockIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if versionID == "" {
		return ErrInvalidFile
	}
	for _, blockID := range blockIDs {
		rec, ok := s.blocks[blockID]
		if !ok {
			return ErrUnknownBlock
		}
		if rec.State == blockStateSwept {
			return ErrBlockSwept
		}
	}
	s.versions[versionID] = cloneStrings(blockIDs)
	return nil
}

// StartSession opens one in-progress upload session and pins its blocks until
// the session is finished.
func (s *FilevaultBlockSweeper) StartSession(sessionID string, blockIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sessionID == "" {
		return ErrInvalidFile
	}
	if existing := s.sessions[sessionID]; existing != nil && existing.active {
		return ErrSessionActive
	}
	s.sessions[sessionID] = &sessionRecord{blocks: cloneStrings(blockIDs), active: true}
	return nil
}

// FinishSession closes one upload session. Its blocks stay rooted afterwards
// only when file metadata or a version mapping still references them.
func (s *FilevaultBlockSweeper) FinishSession(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]
	if !ok {
		return ErrUnknownSession
	}
	session.active = false
	return nil
}

// MarkRoots marks every block reachable from file metadata, version mappings
// and active upload sessions. A block reached by several roots is marked and
// counted exactly once; the report totals unique blocks and bytes.
func (s *FilevaultBlockSweeper) MarkRoots() (MarkReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	marks := make(map[string]string)
	rootCount := 0

	mark := func(reason, blockID string) {
		if _, seen := marks[blockID]; !seen {
			marks[blockID] = reason
		}
	}

	// Deterministic root order: file metadata, then version mappings, then
	// active upload sessions. The first root reaching a block owns its reason.
	for _, fileID := range sortedKeys(s.files) {
		rootCount++
		reason := "file:" + fileID
		for _, blockID := range s.files[fileID] {
			mark(reason, blockID)
		}
	}
	for _, versionID := range sortedKeys(s.versions) {
		rootCount++
		reason := "version:" + versionID
		for _, blockID := range s.versions[versionID] {
			mark(reason, blockID)
		}
	}
	for _, sessionID := range sortedKeys(s.sessions) {
		session := s.sessions[sessionID]
		if session == nil || !session.active {
			continue
		}
		rootCount++
		reason := "session:" + sessionID
		for _, blockID := range session.blocks {
			mark(reason, blockID)
		}
	}

	s.marks = marks
	s.rootsMarked = true

	report := MarkReport{Roots: rootCount}
	for blockID := range marks {
		if rec, ok := s.blocks[blockID]; ok {
			report.MarkedBlocks++
			report.MarkedBytes += rec.Size
		}
	}
	return report, nil
}

// GetEpoch returns the current sweep generation. Generations only increase.
func (s *FilevaultBlockSweeper) GetEpoch() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epoch
}

// BeginSweep records and increments the generation and snapshots the sorted
// candidate list: live blocks that the latest marking pass did not reach.
// Blocks registered after this point never join this generation's candidates.
func (s *FilevaultBlockSweeper) BeginSweep() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.rootsMarked {
		return 0, ErrRootsNotMarked
	}

	s.epoch++
	epoch := s.epoch

	candidates := make([]string, 0)
	for blockID, rec := range s.blocks {
		if rec.State != blockStateLive {
			continue
		}
		if _, marked := s.marks[blockID]; marked {
			continue
		}
		candidates = append(candidates, blockID)
	}
	sort.Strings(candidates)

	s.current = &epochLedger{
		epoch:      epoch,
		candidates: cloneStrings(candidates),
		pending:    cloneStrings(candidates),
	}
	s.epochBytes[epoch] = 0
	s.sweepActive = true
	// The marking token is consumed: a new generation needs a fresh MarkRoots.
	s.rootsMarked = false
	return epoch, nil
}

// Sweep releases at most limit candidates in identifier order inside the
// current generation. Limits must be positive and within the policy hard cap.
// Repeating a round in the same epoch returns the idempotent empty report.
func (s *FilevaultBlockSweeper) Sweep(limit int) (SweepReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.sweepActive || s.current == nil || s.current.epoch != s.epoch {
		return SweepReport{}, ErrSweepNotActive
	}
	if limit <= 0 || limit > s.policy.MaxBlocksPerRound {
		return SweepReport{}, ErrInvalidLimit
	}

	ledger := s.current
	ledger.rounds++
	report := SweepReport{Epoch: s.epoch}

	if len(ledger.pending) == 0 {
		report.AlreadySwept = ledger.rounds > 1
		return report, nil
	}

	take := limit
	if take > len(ledger.pending) {
		take = len(ledger.pending)
	}
	selected := ledger.pending[:take]
	ledger.pending = cloneStrings(ledger.pending[take:])

	report.Released = make([]string, 0, take)
	for _, blockID := range selected {
		rec := s.blocks[blockID]
		if rec == nil || rec.State != blockStateLive {
			continue
		}
		rec.State = blockStateSwept
		rec.SweptEpoch = s.epoch
		ledger.released = append(ledger.released, blockID)
		ledger.releasedBytes += rec.Size
		report.Released = append(report.Released, blockID)
		report.ReleasedBytes += rec.Size
	}

	s.epochBytes[s.epoch] = ledger.releasedBytes
	report.Remaining = len(ledger.pending)
	return report, nil
}

// SubmitDuringSweep adjudicates a block commit against the submitted
// generation. The epoch is a fencing token: it must name the current
// generation, so old-generation commits can never resurrect released blocks.
// A block already released in the current generation must be retransmitted
// instead of being written into freed space.
func (s *FilevaultBlockSweeper) SubmitDuringSweep(blockID string, epoch int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.blocks[blockID]
	if !ok {
		return false, ErrUnknownBlock
	}
	if epoch != s.epoch {
		return false, ErrInvalidEpoch
	}
	if rec.State == blockStateSwept {
		return false, ErrBlockSwept
	}
	return true, nil
}

// RetransmitBlock re-uploads a swept block and returns it to live state with
// its new size. The epoch release ledger keeps the original release record so
// the same generation never counts or releases the block a second time.
func (s *FilevaultBlockSweeper) RetransmitBlock(blockID string, size int64) (Block, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if blockID == "" || size < 0 {
		return Block{}, ErrInvalidBlock
	}
	rec, ok := s.blocks[blockID]
	if !ok {
		return Block{}, ErrUnknownBlock
	}
	rec.Size = size
	rec.State = blockStateLive
	rec.SweptEpoch = 0
	return s.blockView(rec), nil
}

// ListOrphans lists live blocks that the latest marking pass did not reach,
// sorted by block identifier.
func (s *FilevaultBlockSweeper) ListOrphans() []Orphan {
	s.mu.Lock()
	defer s.mu.Unlock()

	orphans := make([]Orphan, 0)
	for blockID, rec := range s.blocks {
		if rec.State != blockStateLive {
			continue
		}
		if _, marked := s.marks[blockID]; marked {
			continue
		}
		orphans = append(orphans, Orphan{ID: rec.ID, Size: rec.Size})
	}
	sort.Slice(orphans, func(i, j int) bool { return orphans[i].ID < orphans[j].ID })
	return orphans
}

// VerifyRefs returns the file references that no longer resolve: blocks that
// were never registered or that a sweep generation released.
func (s *FilevaultBlockSweeper) VerifyRefs(fileID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	blockIDs, ok := s.files[fileID]
	if !ok {
		return nil, ErrUnknownFile
	}
	missing := make([]string, 0)
	for _, blockID := range blockIDs {
		rec, exists := s.blocks[blockID]
		if !exists || rec.State == blockStateSwept {
			missing = append(missing, blockID)
		}
	}
	return missing, nil
}

// AbortSweep ends the active generation without releasing candidates that were
// judged but not yet processed. A later Sweep call reports ErrSweepNotActive;
// restarting requires a fresh MarkRoots and a new generation.
func (s *FilevaultBlockSweeper) AbortSweep() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.sweepActive {
		return ErrSweepNotActive
	}
	s.sweepActive = false
	return nil
}

// ExplainBlock explains why one block is kept or was swept.
func (s *FilevaultBlockSweeper) ExplainBlock(blockID string) (BlockExplanation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.blocks[blockID]
	if !ok {
		return BlockExplanation{}, ErrUnknownBlock
	}
	explanation := BlockExplanation{
		BlockID: blockID,
		State:   rec.State,
		Epoch:   rec.SweptEpoch,
		Reason:  "unreferenced",
	}
	if rec.State == blockStateLive {
		if reason, ok := s.marks[blockID]; ok {
			explanation.Reason = reason
		}
	}
	return explanation, nil
}
