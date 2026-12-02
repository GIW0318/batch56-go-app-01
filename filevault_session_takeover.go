package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewFilevaultSessionTakeover 建立上传会话管理器。
func NewFilevaultSessionTakeover(maxTakeovers int) (*FilevaultSessionTakeover, error) {
	return &FilevaultSessionTakeover{}, nil
}

// OpenSession 为文件键开一个上传会话。
func (v *FilevaultSessionTakeover) OpenSession(fileKey, owner string, blockCount int) (UploadSession, error) {
	return UploadSession{}, errNotImplemented
}

// TakeOver 冻结当前活跃会话并开一个新会话接管块位图。
func (v *FilevaultSessionTakeover) TakeOver(fileKey, owner string) (TakeoverResult, error) {
	return TakeoverResult{}, errNotImplemented
}

// InheritBlocks 逐块校验并继承前一会话已确认的块。
func (v *FilevaultSessionTakeover) InheritBlocks(sessionID string, verify func(index int, digest string) bool) (InheritResult, error) {
	return InheritResult{}, errNotImplemented
}

// SubmitChunk 提交一个块。
func (v *FilevaultSessionTakeover) SubmitChunk(sessionID string, index int, digest string) error {
	return errNotImplemented
}

// VerifyChunk 校验某个块的摘要是否与已确认内容一致。
func (v *FilevaultSessionTakeover) VerifyChunk(fileKey string, index int, digest string) bool {
	return false
}

// CloseSession 收尾并落盘一个上传会话。
func (v *FilevaultSessionTakeover) CloseSession(sessionID string) (int, error) {
	return 0, errNotImplemented
}

// AbortSession 放弃一个上传会话。
func (v *FilevaultSessionTakeover) AbortSession(sessionID string) error { return errNotImplemented }

// ListSessions 按代际返回某个文件键的会话。
func (v *FilevaultSessionTakeover) ListSessions(fileKey string) []UploadSession { return nil }

// Bitmap 返回活跃会话已确认的块序号。
func (v *FilevaultSessionTakeover) Bitmap(fileKey string) []int { return nil }

// ChunkStatus 返回活跃会话某个块的状态。
func (v *FilevaultSessionTakeover) ChunkStatus(fileKey string, index int) string { return "" }

// TakeoverCount 返回某个文件键已经发生的接管次数。
func (v *FilevaultSessionTakeover) TakeoverCount(fileKey string) int { return 0 }

// ActiveSession 返回某个文件键当前活跃的会话。
func (v *FilevaultSessionTakeover) ActiveSession(fileKey string) (UploadSession, bool) {
	return UploadSession{}, false
}
