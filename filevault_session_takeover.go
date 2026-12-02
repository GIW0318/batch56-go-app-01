package task

import (
	"errors"
	"strconv"
	"sync"
)

var (
	ErrInvalidConfig         = errors.New("invalid takeover configuration")
	ErrInvalidSession        = errors.New("invalid upload session parameters")
	ErrSessionUnknown        = errors.New("upload session not found")
	ErrActiveSession         = errors.New("an active session already owns this file key")
	ErrNoActiveSession       = errors.New("no active session for this file key")
	ErrSessionTakenOver      = errors.New("session has been taken over")
	ErrSessionClosed         = errors.New("session is closed")
	ErrSessionAborted        = errors.New("session is aborted")
	ErrSessionState          = errors.New("session state does not allow this operation")
	ErrTakeoverLimit         = errors.New("takeover limit reached for this file key")
	ErrChunkRange            = errors.New("chunk index out of range")
	ErrInvalidChunk          = errors.New("invalid chunk digest")
	ErrChunkAlreadyConfirmed = errors.New("chunk already confirmed")
	ErrIncompleteUpload      = errors.New("upload still has pending chunks")
	ErrNothingToInherit      = errors.New("no predecessor session to inherit from")
)

const (
	SessionActive    = "active"
	SessionFrozen    = "frozen"
	SessionTakenOver = "taken_over"
	SessionClosed    = "closed"
	SessionAborted   = "aborted"

	ChunkPending   = "pending"
	ChunkConfirmed = "confirmed"
	ChunkInherited = "inherited"
)

// ChunkState 是一个块位图项。
type ChunkState struct {
	Index  int
	Digest string
	Status string
}

// UploadSession 是一次上传会话。
type UploadSession struct {
	SessionID  string
	FileKey    string
	Owner      string
	Generation int
	BlockCount int
	Status     string
}

// TakeoverResult 是一次接管的结果。
type TakeoverResult struct {
	Previous      UploadSession
	Current       UploadSession
	Candidates    int
	TakeoverCount int
}

// InheritResult 是一次块继承的结果。
type InheritResult struct {
	Inherited []int
	Rejected  []int
}

// FilevaultSessionTakeover 保证同一文件键只有一个活跃上传会话。
type FilevaultSessionTakeover struct {
	MaxTakeovers int

	mu   sync.Mutex
	keys map[string]*fileKeyState
}

// sessionRecord 是一个会话的内部记录，包含完整块位图。
type sessionRecord struct {
	session     UploadSession
	predecessor string
	chunks      []ChunkState
}

// fileKeyState 持有同一文件键的全部会话、活跃会话与接管计数。
type fileKeyState struct {
	sessions      []*sessionRecord
	activeID      string
	takeoverCount int
	sequence      int
}

// NewFilevaultSessionTakeover 建立上传会话管理器。
func NewFilevaultSessionTakeover(maxTakeovers int) (*FilevaultSessionTakeover, error) {
	if maxTakeovers <= 0 {
		return nil, ErrInvalidConfig
	}
	return &FilevaultSessionTakeover{
		MaxTakeovers: maxTakeovers,
		keys:         make(map[string]*fileKeyState),
	}, nil
}

func (v *FilevaultSessionTakeover) newSession(fileKey, owner string, blockCount, generation, seq int) *sessionRecord {
	chunks := make([]ChunkState, blockCount)
	for index := range chunks {
		chunks[index] = ChunkState{Index: index, Status: ChunkPending}
	}
	record := &sessionRecord{
		session: UploadSession{
			SessionID:  fileKey + "#gen" + strconv.Itoa(generation) + "#" + strconv.Itoa(seq),
			FileKey:    fileKey,
			Owner:      owner,
			Generation: generation,
			BlockCount: blockCount,
			Status:     SessionActive,
		},
		chunks: chunks,
	}
	return record
}

func (r *sessionRecord) snapshot() UploadSession { return r.session }

func (v *FilevaultSessionTakeover) stateLocked(fileKey string) (*fileKeyState, bool) {
	state, ok := v.keys[fileKey]
	return state, ok
}

func (v *FilevaultSessionTakeover) findLocked(sessionID string) (*fileKeyState, *sessionRecord) {
	for _, state := range v.keys {
		for _, record := range state.sessions {
			if record.session.SessionID == sessionID {
				return state, record
			}
		}
	}
	return nil, nil
}

func (v *FilevaultSessionTakeover) activeRecordLocked(state *fileKeyState) *sessionRecord {
	if state.activeID == "" {
		return nil
	}
	for _, record := range state.sessions {
		if record.session.SessionID == state.activeID {
			return record
		}
	}
	return nil
}

func countDone(chunks []ChunkState) int {
	done := 0
	for _, chunk := range chunks {
		if chunk.Status != ChunkPending {
			done++
		}
	}
	return done
}

// OpenSession 为文件键开一个上传会话。
func (v *FilevaultSessionTakeover) OpenSession(fileKey, owner string, blockCount int) (UploadSession, error) {
	if fileKey == "" || owner == "" || blockCount <= 0 {
		return UploadSession{}, ErrInvalidSession
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	state := v.keys[fileKey]
	if state == nil {
		state = &fileKeyState{}
		v.keys[fileKey] = state
	}
	if state.activeID != "" {
		return UploadSession{}, ErrActiveSession
	}

	state.sequence++
	generation := len(state.sessions) + 1
	record := v.newSession(fileKey, owner, blockCount, generation, state.sequence)
	state.sessions = append(state.sessions, record)
	state.activeID = record.session.SessionID
	return record.snapshot(), nil
}

// TakeOver 冻结当前活跃会话并开一个新会话接管块位图。
func (v *FilevaultSessionTakeover) TakeOver(fileKey, owner string) (TakeoverResult, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.stateLocked(fileKey)
	if !ok || state.activeID == "" {
		return TakeoverResult{}, ErrNoActiveSession
	}
	if state.takeoverCount >= v.MaxTakeovers {
		return TakeoverResult{}, ErrTakeoverLimit
	}

	previous := v.activeRecordLocked(state)
	candidates := countDone(previous.chunks)

	previous.session.Status = SessionTakenOver

	state.sequence++
	generation := len(state.sessions) + 1
	current := v.newSession(fileKey, owner, previous.session.BlockCount, generation, state.sequence)
	current.predecessor = previous.session.SessionID
	state.sessions = append(state.sessions, current)
	state.activeID = current.session.SessionID
	state.takeoverCount++

	return TakeoverResult{
		Previous:      previous.snapshot(),
		Current:       current.snapshot(),
		Candidates:    candidates,
		TakeoverCount: state.takeoverCount,
	}, nil
}

// InheritBlocks 逐块校验并继承前一会话已确认的块。
func (v *FilevaultSessionTakeover) InheritBlocks(sessionID string, verify func(index int, digest string) bool) (InheritResult, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, record := v.findLocked(sessionID)
	if record == nil {
		return InheritResult{}, ErrSessionUnknown
	}
	if record.session.Status != SessionActive {
		return InheritResult{}, ErrSessionState
	}

	predecessorIndex := record.session.Generation - 2
	if predecessorIndex < 0 || predecessorIndex >= len(state.sessions) {
		return InheritResult{}, ErrNothingToInherit
	}
	predecessor := state.sessions[predecessorIndex]
	if predecessor.session.SessionID != record.predecessor {
		return InheritResult{}, ErrNothingToInherit
	}

	result := InheritResult{}
	for index, chunk := range predecessor.chunks {
		if chunk.Status == ChunkPending {
			continue
		}
		if verify(index, chunk.Digest) {
			record.chunks[index] = ChunkState{
				Index:  index,
				Digest: chunk.Digest,
				Status: ChunkInherited,
			}
			result.Inherited = append(result.Inherited, index)
		} else {
			result.Rejected = append(result.Rejected, index)
		}
	}
	return result, nil
}

// SubmitChunk 提交一个块。
func (v *FilevaultSessionTakeover) SubmitChunk(sessionID string, index int, digest string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, record := v.findLocked(sessionID)
	if record == nil {
		return ErrSessionUnknown
	}
	switch record.session.Status {
	case SessionTakenOver, SessionFrozen:
		return ErrSessionTakenOver
	case SessionClosed:
		return ErrSessionClosed
	case SessionAborted:
		return ErrSessionAborted
	case SessionActive:
	default:
		return ErrSessionState
	}

	if index < 0 || index >= record.session.BlockCount {
		return ErrChunkRange
	}
	if digest == "" {
		return ErrInvalidChunk
	}
	if record.chunks[index].Status != ChunkPending {
		return ErrChunkAlreadyConfirmed
	}

	record.chunks[index] = ChunkState{
		Index:  index,
		Digest: digest,
		Status: ChunkConfirmed,
	}
	return nil
}

// VerifyChunk 校验某个块的摘要是否与已确认内容一致。
func (v *FilevaultSessionTakeover) VerifyChunk(fileKey string, index int, digest string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.stateLocked(fileKey)
	if !ok {
		return false
	}
	record := v.activeRecordLocked(state)
	if record == nil || index < 0 || index >= record.session.BlockCount {
		return false
	}
	chunk := record.chunks[index]
	if chunk.Status == ChunkPending || chunk.Digest == "" {
		return false
	}
	return chunk.Digest == digest
}

// CloseSession 收尾并落盘一个上传会话。
func (v *FilevaultSessionTakeover) CloseSession(sessionID string) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, record := v.findLocked(sessionID)
	if record == nil {
		return 0, ErrSessionUnknown
	}
	switch record.session.Status {
	case SessionClosed:
		return 0, ErrSessionClosed
	case SessionAborted:
		return 0, ErrSessionAborted
	case SessionTakenOver, SessionFrozen:
		return 0, ErrSessionTakenOver
	}

	done := countDone(record.chunks)
	if done != record.session.BlockCount {
		return 0, ErrIncompleteUpload
	}

	record.session.Status = SessionClosed
	if state.activeID == record.session.SessionID {
		state.activeID = ""
	}
	return done, nil
}

// AbortSession 放弃一个上传会话。
func (v *FilevaultSessionTakeover) AbortSession(sessionID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, record := v.findLocked(sessionID)
	if record == nil {
		return ErrSessionUnknown
	}
	switch record.session.Status {
	case SessionClosed:
		return ErrSessionClosed
	case SessionAborted:
		return ErrSessionAborted
	case SessionTakenOver, SessionFrozen:
		return ErrSessionTakenOver
	}

	record.session.Status = SessionAborted
	for index := range record.chunks {
		record.chunks[index] = ChunkState{Index: index, Status: ChunkPending}
	}
	if state.activeID == record.session.SessionID {
		state.activeID = ""
	}
	return nil
}

// ListSessions 按代际返回某个文件键的会话。
func (v *FilevaultSessionTakeover) ListSessions(fileKey string) []UploadSession {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.stateLocked(fileKey)
	if !ok {
		return []UploadSession{}
	}
	sessions := make([]UploadSession, 0, len(state.sessions))
	for _, record := range state.sessions {
		sessions = append(sessions, record.snapshot())
	}
	return sessions
}

// Bitmap 返回活跃会话已确认的块序号。
func (v *FilevaultSessionTakeover) Bitmap(fileKey string) []int {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.stateLocked(fileKey)
	if !ok {
		return []int{}
	}
	record := v.activeRecordLocked(state)
	if record == nil {
		return []int{}
	}
	bitmap := make([]int, 0, len(record.chunks))
	for index, chunk := range record.chunks {
		if chunk.Status != ChunkPending {
			bitmap = append(bitmap, index)
		}
	}
	return bitmap
}

// ChunkStatus 返回活跃会话某个块的状态。
func (v *FilevaultSessionTakeover) ChunkStatus(fileKey string, index int) string {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.stateLocked(fileKey)
	if !ok {
		return ""
	}
	record := v.activeRecordLocked(state)
	if record == nil || index < 0 || index >= record.session.BlockCount {
		return ""
	}
	return record.chunks[index].Status
}

// TakeoverCount 返回某个文件键已经发生的接管次数。
func (v *FilevaultSessionTakeover) TakeoverCount(fileKey string) int {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.stateLocked(fileKey)
	if !ok {
		return 0
	}
	return state.takeoverCount
}

// ActiveSession 返回某个文件键当前活跃的会话。
func (v *FilevaultSessionTakeover) ActiveSession(fileKey string) (UploadSession, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	state, ok := v.stateLocked(fileKey)
	if !ok {
		return UploadSession{}, false
	}
	record := v.activeRecordLocked(state)
	if record == nil {
		return UploadSession{}, false
	}
	return record.snapshot(), true
}
