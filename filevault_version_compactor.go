package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidVersion      = errors.New("invalid version")
	ErrVersionExists       = errors.New("version already exists")
	ErrVersionNotFound     = errors.New("version not found")
	ErrInvalidContent      = errors.New("invalid version content")
	ErrInvalidReference    = errors.New("invalid reference")
	ErrDuplicateVersion    = errors.New("duplicate version in plan")
	ErrNotContiguous       = errors.New("versions are not contiguous")
	ErrTooFewVersions      = errors.New("not enough versions to compact")
	ErrTooManyVersions     = errors.New("too many versions in one compaction")
	ErrVersionCompacted    = errors.New("version already compacted")
	ErrVersionNotCompacted = errors.New("version is not compacted")
	ErrPlanNotFound        = errors.New("compaction plan not found")
	ErrPlanClosed          = errors.New("compaction plan already closed")
)

const (
	ViewOriginal  = "original"
	ViewCompacted = "compacted"
)

// Version is one stored revision of a file.
type Version struct {
	ID         string
	Content    string
	Seq        int64
	Pinned     bool
	References int
	Compacted  bool
	BaselineID string
	Baseline   bool
}

// CompactionPlan is the candidate set produced before a compaction runs.
type CompactionPlan struct {
	ID         string
	Versions   []string
	BaselineID string
}

// CompactionResult reports what one compaction produced.
type CompactionResult struct {
	PlanID     string
	BaselineID string
	Compacted  []string
	Total      int
}

// DiffSummary describes one compacted version against its baseline.
type DiffSummary struct {
	OldVersionID string
	BaselineID   string
	ChangedKeys  []string
	AddedKeys    []string
	RemovedKeys  []string
}

// ResolveResult is the content returned when a version number is read.
type ResolveResult struct {
	VersionID  string
	Content    string
	View       string
	BaselineID string
}

// CompactedVersion maps one old version number to its baseline.
type CompactedVersion struct {
	OldVersionID string
	BaselineID   string
	Seq          int64
}

// FilevaultVersionCompactor collapses contiguous small versions into a baseline
// while keeping every old version number readable.
type FilevaultVersionCompactor struct {
}

// NewFilevaultVersionCompactor builds a compactor with a per-plan version cap.
func NewFilevaultVersionCompactor(maxVersionsPerPlan int) *FilevaultVersionCompactor {
	return &FilevaultVersionCompactor{}
}

// AddVersion appends one version with key=value line content.
func (c *FilevaultVersionCompactor) AddVersion(versionID, content string) (Version, error) {
	return Version{}, errNotImplemented
}

// AddReference records one external reference against a version.
func (c *FilevaultVersionCompactor) AddReference(versionID, referenceID string) error {
	return errNotImplemented
}

// PlanCompaction builds a candidate plan from a contiguous run of versions.
func (c *FilevaultVersionCompactor) PlanCompaction(versionIDs []string) (CompactionPlan, error) {
	return CompactionPlan{}, errNotImplemented
}

// PinVersion protects one version from compaction.
func (c *FilevaultVersionCompactor) PinVersion(versionID string) error {
	return errNotImplemented
}

// Unpin releases one version from protection.
func (c *FilevaultVersionCompactor) Unpin(versionID string) error {
	return errNotImplemented
}

// Compact executes a plan and produces the baseline and diff summaries.
func (c *FilevaultVersionCompactor) Compact(plan CompactionPlan) (CompactionResult, error) {
	return CompactionResult{}, errNotImplemented
}

// ResolveOldVersion reads a version by its old number.
func (c *FilevaultVersionCompactor) ResolveOldVersion(versionID string) (ResolveResult, error) {
	return ResolveResult{}, errNotImplemented
}

// ListCompacted lists every old version number mapped to a baseline.
func (c *FilevaultVersionCompactor) ListCompacted() []CompactedVersion {
	return nil
}

// DiffSummary returns the stored diff of one compacted version.
func (c *FilevaultVersionCompactor) DiffSummary(versionID string) (DiffSummary, error) {
	return DiffSummary{}, errNotImplemented
}

// AbortCompaction closes a plan without executing it.
func (c *FilevaultVersionCompactor) AbortCompaction(planID string) error {
	return errNotImplemented
}

// Versions returns every stored version in sequence order.
func (c *FilevaultVersionCompactor) Versions() []Version {
	return nil
}
