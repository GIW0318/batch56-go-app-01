package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidQuota     = errors.New("quota must be positive")
	ErrInvalidFileID    = errors.New("file id must not be empty")
	ErrInvalidVersionID = errors.New("version id must not be empty")
	ErrInvalidStageID   = errors.New("stage id must not be empty")
	ErrInvalidChunk     = errors.New("chunk must not be empty")
	ErrInvalidCommitSeq = errors.New("commit sequence must be positive")
	ErrFileExists       = errors.New("file already exists")
	ErrUnknownFile      = errors.New("unknown file")
	ErrStageExists      = errors.New("stage id already used")
	ErrUnknownStage     = errors.New("unknown stage")
	ErrStageState       = errors.New("stage is not in a writable state")
	ErrBaseAdvanced     = errors.New("base version has advanced")
	ErrStaleCommitSeq   = errors.New("commit sequence is not newer than the last commit")
	ErrStageQuotaExceed = errors.New("staging area quota exceeded")
)

const (
	StageStaged    = "staged"
	StageCommitted = "committed"
	StageDiscarded = "discarded"

	VersionVisible = "visible"
	VersionRetired = "retired"
)

// Stage is a pending upload held in the staging area.
type Stage struct {
	StageID     string
	FileID      string
	BaseVersion string
	Bytes       int64
	State       string
}

// Version is one visible (or retired) file version.
type Version struct {
	FileID    string
	VersionID string
	Bytes     int64
	CommitSeq int64
	State     string
}

// FilevaultStagingPublisher stages uploads and publishes them atomically.
type FilevaultStagingPublisher struct {
	quotaBytes int64
}

func NewFilevaultStagingPublisher(quotaBytes int64) (*FilevaultStagingPublisher, error) {
	return nil, errNotImplemented
}

func (p *FilevaultStagingPublisher) SeedFile(fileID, versionID string, content []byte) (Version, error) {
	return Version{}, errNotImplemented
}

func (p *FilevaultStagingPublisher) StageBegin(fileID, stageID, baseVersion string) (Stage, error) {
	return Stage{}, errNotImplemented
}

func (p *FilevaultStagingPublisher) StageChunk(stageID string, chunk []byte) (int64, error) {
	return 0, errNotImplemented
}

func (p *FilevaultStagingPublisher) CheckBase(fileID, baseVersion string) error {
	return errNotImplemented
}

func (p *FilevaultStagingPublisher) Commit(fileID, stageID string, commitSeq int64) (Version, error) {
	return Version{}, errNotImplemented
}

func (p *FilevaultStagingPublisher) GetStaged(stageID string) ([]byte, error) {
	return nil, errNotImplemented
}

func (p *FilevaultStagingPublisher) DiscardStage(stageID string) error {
	return errNotImplemented
}

func (p *FilevaultStagingPublisher) ListPending(fileID string) ([]Stage, error) {
	return nil, errNotImplemented
}

func (p *FilevaultStagingPublisher) PromoteStatus(fileID string) (Version, error) {
	return Version{}, errNotImplemented
}

func (p *FilevaultStagingPublisher) VisibleContent(fileID string) ([]byte, error) {
	return nil, errNotImplemented
}
