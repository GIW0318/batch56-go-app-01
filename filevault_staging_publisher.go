package task

import (
	"bytes"
	"errors"
	"sort"
	"sync"
)

var (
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

type fileState struct {
	mu       sync.RWMutex
	visible  Version
	content  []byte
	lastSeq  int64
	versions map[string]Version
	pending  map[string]*stageState
}

type stageState struct {
	meta    Stage
	content []byte
	file    *fileState
}

// FilevaultStagingPublisher stages uploads and publishes them atomically.
type FilevaultStagingPublisher struct {
	quotaBytes int64

	filesMu sync.RWMutex
	files   map[string]*fileState

	stagesMu sync.RWMutex
	stages   map[string]*stageState

	quotaMu     sync.Mutex
	stagedBytes int64
}

func NewFilevaultStagingPublisher(quotaBytes int64) (*FilevaultStagingPublisher, error) {
	if quotaBytes <= 0 {
		return nil, ErrInvalidQuota
	}
	return &FilevaultStagingPublisher{
		quotaBytes: quotaBytes,
		files:      make(map[string]*fileState),
		stages:     make(map[string]*stageState),
	}, nil
}

func (p *FilevaultStagingPublisher) SeedFile(fileID, versionID string, content []byte) (Version, error) {
	if fileID == "" {
		return Version{}, ErrInvalidFileID
	}
	if versionID == "" {
		return Version{}, ErrInvalidVersionID
	}

	p.filesMu.Lock()
	defer p.filesMu.Unlock()
	if _, ok := p.files[fileID]; ok {
		return Version{}, ErrFileExists
	}

	version := Version{
		FileID:    fileID,
		VersionID: versionID,
		Bytes:     int64(len(content)),
		State:     VersionVisible,
	}
	file := &fileState{
		visible:  version,
		content:  bytes.Clone(content),
		versions: map[string]Version{versionID: version},
		pending:  make(map[string]*stageState),
	}
	p.files[fileID] = file
	return version, nil
}

func (p *FilevaultStagingPublisher) StageBegin(fileID, stageID, baseVersion string) (Stage, error) {
	file, ok := p.file(fileID)
	if !ok {
		return Stage{}, ErrUnknownFile
	}

	file.mu.Lock()
	defer file.mu.Unlock()

	if stageID == "" {
		return Stage{}, ErrInvalidStageID
	}

	p.stagesMu.Lock()
	defer p.stagesMu.Unlock()
	if _, exists := p.stages[stageID]; exists {
		return Stage{}, ErrStageExists
	}
	if baseVersion != file.visible.VersionID {
		return Stage{}, ErrBaseAdvanced
	}

	stage := &stageState{
		meta: Stage{
			StageID:     stageID,
			FileID:      fileID,
			BaseVersion: baseVersion,
			State:       StageStaged,
		},
		file: file,
	}
	p.stages[stageID] = stage
	file.pending[stageID] = stage
	return stage.meta, nil
}

func (p *FilevaultStagingPublisher) StageChunk(stageID string, chunk []byte) (int64, error) {
	stage, ok := p.stage(stageID)
	if !ok {
		return 0, ErrUnknownStage
	}

	file := stage.file
	file.mu.Lock()
	defer file.mu.Unlock()

	if stage.meta.State != StageStaged {
		return 0, ErrStageState
	}
	if len(chunk) == 0 {
		return 0, ErrInvalidChunk
	}

	p.quotaMu.Lock()
	defer p.quotaMu.Unlock()
	chunkBytes := int64(len(chunk))
	if chunkBytes > p.quotaBytes-p.stagedBytes {
		return 0, ErrStageQuotaExceed
	}

	stage.content = append(stage.content, chunk...)
	stage.meta.Bytes += chunkBytes
	p.stagedBytes += chunkBytes
	return stage.meta.Bytes, nil
}

func (p *FilevaultStagingPublisher) CheckBase(fileID, baseVersion string) error {
	file, ok := p.file(fileID)
	if !ok {
		return ErrUnknownFile
	}
	file.mu.RLock()
	defer file.mu.RUnlock()
	if baseVersion != file.visible.VersionID {
		return ErrBaseAdvanced
	}
	return nil
}

func (p *FilevaultStagingPublisher) Commit(fileID, stageID string, commitSeq int64) (Version, error) {
	if commitSeq <= 0 {
		return Version{}, ErrInvalidCommitSeq
	}

	file, ok := p.file(fileID)
	if !ok {
		return Version{}, ErrUnknownFile
	}
	stage, ok := p.stage(stageID)
	if !ok || stage.file != file {
		return Version{}, ErrUnknownStage
	}

	file.mu.Lock()
	defer file.mu.Unlock()

	if stage.meta.State != StageStaged {
		return Version{}, ErrStageState
	}
	if commitSeq <= file.lastSeq {
		return Version{}, ErrStaleCommitSeq
	}
	if stage.meta.BaseVersion != file.visible.VersionID {
		return Version{}, ErrBaseAdvanced
	}

	if old, exists := file.versions[file.visible.VersionID]; exists {
		old.State = VersionRetired
		file.versions[old.VersionID] = old
	}

	version := Version{
		FileID:    fileID,
		VersionID: stageID,
		Bytes:     stage.meta.Bytes,
		CommitSeq: commitSeq,
		State:     VersionVisible,
	}

	file.visible = version
	file.content = bytes.Clone(stage.content)
	file.lastSeq = commitSeq
	file.versions[stageID] = version

	stage.meta.State = StageCommitted
	stage.content = nil

	p.quotaMu.Lock()
	p.stagedBytes -= stage.meta.Bytes
	p.quotaMu.Unlock()

	return version, nil
}

func (p *FilevaultStagingPublisher) GetStaged(stageID string) ([]byte, error) {
	stage, ok := p.stage(stageID)
	if !ok {
		return nil, ErrUnknownStage
	}

	file := stage.file
	file.mu.RLock()
	defer file.mu.RUnlock()
	if stage.meta.State != StageStaged {
		return nil, ErrStageState
	}
	return bytes.Clone(stage.content), nil
}

func (p *FilevaultStagingPublisher) DiscardStage(stageID string) error {
	stage, ok := p.stage(stageID)
	if !ok {
		return ErrUnknownStage
	}

	file := stage.file
	file.mu.Lock()
	defer file.mu.Unlock()
	if stage.meta.State != StageStaged {
		return ErrStageState
	}

	p.quotaMu.Lock()
	p.stagedBytes -= stage.meta.Bytes
	p.quotaMu.Unlock()

	stage.meta.State = StageDiscarded
	stage.content = nil
	return nil
}

func (p *FilevaultStagingPublisher) ListPending(fileID string) ([]Stage, error) {
	file, ok := p.file(fileID)
	if !ok {
		return nil, ErrUnknownFile
	}

	file.mu.RLock()
	defer file.mu.RUnlock()
	pending := make([]Stage, 0, len(file.pending))
	for _, stage := range file.pending {
		if stage.meta.State == StageStaged {
			pending = append(pending, stage.meta)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].StageID < pending[j].StageID
	})
	return pending, nil
}

func (p *FilevaultStagingPublisher) PromoteStatus(fileID string) (Version, error) {
	file, ok := p.file(fileID)
	if !ok {
		return Version{}, ErrUnknownFile
	}
	file.mu.RLock()
	defer file.mu.RUnlock()
	return file.visible, nil
}

func (p *FilevaultStagingPublisher) VisibleContent(fileID string) ([]byte, error) {
	file, ok := p.file(fileID)
	if !ok {
		return nil, ErrUnknownFile
	}
	file.mu.RLock()
	defer file.mu.RUnlock()
	return bytes.Clone(file.content), nil
}

func (p *FilevaultStagingPublisher) file(fileID string) (*fileState, bool) {
	p.filesMu.RLock()
	defer p.filesMu.RUnlock()
	file, ok := p.files[fileID]
	return file, ok
}

func (p *FilevaultStagingPublisher) stage(stageID string) (*stageState, bool) {
	p.stagesMu.RLock()
	defer p.stagesMu.RUnlock()
	stage, ok := p.stages[stageID]
	return stage, ok
}
