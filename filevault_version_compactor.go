package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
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

// versionRecord is the mutable internal state behind one Version.
type versionRecord struct {
	id         string
	content    string
	seq        int64
	pinned     bool
	refs       map[string]struct{}
	compacted  bool
	baseline   bool
	baselineID string
	diff       DiffSummary
}

type planStatus int

const (
	planOpen planStatus = iota
	planExecuted
	planAborted
)

// planRecord keeps the frozen candidate snapshot and lifecycle state of a plan.
type planRecord struct {
	plan   CompactionPlan
	status planStatus
}

// FilevaultVersionCompactor collapses contiguous small versions into a baseline
// while keeping every old version number readable.
//
// All state is guarded by one RWMutex: writes (add/pin/reference/plan/compact/
// abort) take the write lock and commit as a single critical section, while
// reads take the read lock and therefore observe either the full pre-compaction
// table or the full post-compaction table.
type FilevaultVersionCompactor struct {
	mu sync.RWMutex

	maxVersionsPerPlan int

	versions map[string]*versionRecord
	order    []string
	plans    map[string]*planRecord

	nextSeq     int64
	nextPlanNum int64
}

// NewFilevaultVersionCompactor builds a compactor with a per-plan version cap.
func NewFilevaultVersionCompactor(maxVersionsPerPlan int) *FilevaultVersionCompactor {
	return &FilevaultVersionCompactor{
		maxVersionsPerPlan: maxVersionsPerPlan,
		versions:           make(map[string]*versionRecord),
		plans:              make(map[string]*planRecord),
	}
}

// AddVersion appends one version with key=value line content.
func (c *FilevaultVersionCompactor) AddVersion(versionID, content string) (Version, error) {
	if versionID == "" {
		return Version{}, ErrInvalidVersion
	}
	if _, err := parseKeyValueContent(content); err != nil {
		return Version{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.versions[versionID]; exists {
		return Version{}, ErrVersionExists
	}

	c.nextSeq++
	record := &versionRecord{
		id:      versionID,
		content: content,
		seq:     c.nextSeq,
		refs:    make(map[string]struct{}),
	}
	c.versions[versionID] = record
	c.order = append(c.order, versionID)
	return record.snapshot(), nil
}

// AddReference records one external reference against a version.
func (c *FilevaultVersionCompactor) AddReference(versionID, referenceID string) error {
	if referenceID == "" {
		return ErrInvalidReference
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.versions[versionID]
	if !ok {
		return ErrVersionNotFound
	}
	record.refs[referenceID] = struct{}{}
	return nil
}

// PlanCompaction builds a candidate plan from a contiguous run of versions.
// Pinned versions and versions carrying external references are removed from
// the candidate set without error; the contiguity check covers the whole input
// segment, including those protected entries.
func (c *FilevaultVersionCompactor) PlanCompaction(versionIDs []string) (CompactionPlan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(versionIDs) == 0 {
		return CompactionPlan{}, ErrTooFewVersions
	}

	seqs := make([]int64, 0, len(versionIDs))
	seen := make(map[string]struct{}, len(versionIDs))
	for _, versionID := range versionIDs {
		if _, duplicated := seen[versionID]; duplicated {
			return CompactionPlan{}, ErrDuplicateVersion
		}
		seen[versionID] = struct{}{}

		record, ok := c.versions[versionID]
		if !ok {
			return CompactionPlan{}, ErrVersionNotFound
		}
		if record.compacted {
			return CompactionPlan{}, ErrVersionCompacted
		}
		seqs = append(seqs, record.seq)
	}

	minSeq, maxSeq := seqs[0], seqs[0]
	for _, seq := range seqs[1:] {
		if seq < minSeq {
			minSeq = seq
		}
		if seq > maxSeq {
			maxSeq = seq
		}
	}
	// Sequence numbers are dense and assigned in store order, so covering the
	// full [minSeq, maxSeq] interval means the input is one library segment.
	if maxSeq-minSeq+1 != int64(len(versionIDs)) {
		return CompactionPlan{}, ErrNotContiguous
	}

	candidates := make([]*versionRecord, 0, len(versionIDs))
	for _, versionID := range versionIDs {
		record := c.versions[versionID]
		if record.pinned || len(record.refs) > 0 {
			continue
		}
		candidates = append(candidates, record)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].seq < candidates[j].seq
	})

	if len(candidates) < 2 {
		return CompactionPlan{}, ErrTooFewVersions
	}
	if len(candidates) > c.maxVersionsPerPlan {
		return CompactionPlan{}, ErrTooManyVersions
	}

	c.nextPlanNum++
	planID := fmt.Sprintf("plan-%d", c.nextPlanNum)
	baselineID := fmt.Sprintf("baseline-%d", c.nextPlanNum)
	candidateIDs := make([]string, 0, len(candidates))
	for _, record := range candidates {
		candidateIDs = append(candidateIDs, record.id)
	}

	plan := CompactionPlan{
		ID:         planID,
		Versions:   candidateIDs,
		BaselineID: baselineID,
	}
	c.plans[planID] = &planRecord{plan: plan, status: planOpen}
	// Return a defensive copy so caller mutation of the handle cannot touch
	// the frozen candidate snapshot held by the registry.
	return CompactionPlan{
		ID:         plan.ID,
		Versions:   append([]string(nil), candidateIDs...),
		BaselineID: plan.BaselineID,
	}, nil
}

// PinVersion protects one version from compaction.
func (c *FilevaultVersionCompactor) PinVersion(versionID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.versions[versionID]
	if !ok {
		return ErrVersionNotFound
	}
	if record.compacted {
		return ErrVersionCompacted
	}
	record.pinned = true
	return nil
}

// Unpin releases one version from protection.
func (c *FilevaultVersionCompactor) Unpin(versionID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.versions[versionID]
	if !ok {
		return ErrVersionNotFound
	}
	if record.compacted {
		return ErrVersionCompacted
	}
	record.pinned = false
	return nil
}

// Compact executes a plan and produces the baseline and diff summaries.
// The candidate set is the frozen snapshot stored with the plan, so writes
// that arrive while (or after) planning get their own identity and are never
// swept into this run.
func (c *FilevaultVersionCompactor) Compact(plan CompactionPlan) (CompactionResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	planned, ok := c.plans[plan.ID]
	if !ok {
		return CompactionResult{}, ErrPlanNotFound
	}
	if planned.status != planOpen {
		return CompactionResult{}, ErrPlanClosed
	}

	// Validate the frozen candidates against current state before committing
	// anything; all mutations below happen in this same critical section.
	candidates := make([]*versionRecord, 0, len(planned.plan.Versions))
	var baselineSource *versionRecord
	for _, versionID := range planned.plan.Versions {
		record, exists := c.versions[versionID]
		if !exists {
			return CompactionResult{}, ErrVersionNotFound
		}
		if record.compacted {
			return CompactionResult{}, ErrVersionCompacted
		}
		candidates = append(candidates, record)
		if baselineSource == nil || record.seq > baselineSource.seq {
			baselineSource = record
		}
	}

	baselineContent := baselineSource.content

	c.nextSeq++
	baseline := &versionRecord{
		id:       planned.plan.BaselineID,
		content:  baselineContent,
		seq:      c.nextSeq,
		refs:     make(map[string]struct{}),
		baseline: true,
	}
	c.versions[baseline.id] = baseline
	c.order = append(c.order, baseline.id)

	compactedIDs := make([]string, 0, len(candidates))
	for _, record := range candidates {
		record.compacted = true
		record.baselineID = baseline.id
		record.diff = buildDiffSummary(record.id, baseline.id, record.content, baselineContent)
		compactedIDs = append(compactedIDs, record.id)
	}

	planned.status = planExecuted

	return CompactionResult{
		PlanID:     planned.plan.ID,
		BaselineID: baseline.id,
		Compacted:  compactedIDs,
		Total:      len(compactedIDs),
	}, nil
}

// ResolveOldVersion reads a version by its old number.
// Active versions return the original view and their stored content; compacted
// versions return the compacted view with the baseline identity and the exact
// content originally stored under that old number (never the latest baseline).
func (c *FilevaultVersionCompactor) ResolveOldVersion(versionID string) (ResolveResult, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	record, ok := c.versions[versionID]
	if !ok {
		return ResolveResult{}, ErrVersionNotFound
	}
	if !record.compacted {
		return ResolveResult{
			VersionID: versionID,
			Content:   record.content,
			View:      ViewOriginal,
		}, nil
	}
	return ResolveResult{
		VersionID:  versionID,
		Content:    record.content,
		View:       ViewCompacted,
		BaselineID: record.baselineID,
	}, nil
}

// ListCompacted lists every old version number mapped to a baseline, ordered
// by version sequence ascending.
func (c *FilevaultVersionCompactor) ListCompacted() []CompactedVersion {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make([]CompactedVersion, 0)
	for _, versionID := range c.order {
		record := c.versions[versionID]
		if !record.compacted {
			continue
		}
		result = append(result, CompactedVersion{
			OldVersionID: record.id,
			BaselineID:   record.baselineID,
			Seq:          record.seq,
		})
	}
	return result
}

// DiffSummary returns the stored diff of one compacted version. The key slices
// are returned as independent copies sorted lexicographically.
func (c *FilevaultVersionCompactor) DiffSummary(versionID string) (DiffSummary, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	record, ok := c.versions[versionID]
	if !ok {
		return DiffSummary{}, ErrVersionNotFound
	}
	if !record.compacted {
		return DiffSummary{}, ErrVersionNotCompacted
	}

	return DiffSummary{
		OldVersionID: record.diff.OldVersionID,
		BaselineID:   record.diff.BaselineID,
		ChangedKeys:  append([]string(nil), record.diff.ChangedKeys...),
		AddedKeys:    append([]string(nil), record.diff.AddedKeys...),
		RemovedKeys:  append([]string(nil), record.diff.RemovedKeys...),
	}, nil
}

// AbortCompaction closes a plan without executing it. Any later Compact of the
// same plan fails with ErrPlanClosed; no version state is touched.
func (c *FilevaultVersionCompactor) AbortCompaction(planID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	planned, ok := c.plans[planID]
	if !ok {
		return ErrPlanNotFound
	}
	if planned.status != planOpen {
		return ErrPlanClosed
	}
	planned.status = planAborted
	return nil
}

// Versions returns every stored version in sequence order, including generated
// baseline versions.
func (c *FilevaultVersionCompactor) Versions() []Version {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make([]Version, 0, len(c.order))
	for _, versionID := range c.order {
		result = append(result, c.versions[versionID].snapshot())
	}
	return result
}

func (r *versionRecord) snapshot() Version {
	return Version{
		ID:         r.id,
		Content:    r.content,
		Seq:        r.seq,
		Pinned:     r.pinned,
		References: len(r.refs),
		Compacted:  r.compacted,
		BaselineID: r.baselineID,
		Baseline:   r.baseline,
	}
}

// parseKeyValueContent validates key=value lines and returns the parsed pairs.
// Parsing feeds diff computation only; the raw content is always retained so
// an old number resolves to content equivalent to what was originally stored.
func parseKeyValueContent(content string) (map[string]string, error) {
	if strings.TrimSpace(content) == "" {
		return nil, ErrInvalidContent
	}
	pairs := make(map[string]string)
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || key == "" {
			return nil, ErrInvalidContent
		}
		pairs[key] = value
	}
	if len(pairs) == 0 {
		return nil, ErrInvalidContent
	}
	return pairs, nil
}

// buildDiffSummary compares one old version against its compaction baseline.
// Orientation is old-version -> baseline: Changed are common keys with different
// values; Added are keys present in the baseline but absent from the old version;
// Removed are keys present in the old version but absent from the baseline.
func buildDiffSummary(oldID, baselineID, oldContent, baselineContent string) DiffSummary {
	oldPairs, _ := parseKeyValueContent(oldContent)
	baselinePairs, _ := parseKeyValueContent(baselineContent)

	summary := DiffSummary{
		OldVersionID: oldID,
		BaselineID:   baselineID,
		ChangedKeys:  []string{},
		AddedKeys:    []string{},
		RemovedKeys:  []string{},
	}
	for key, oldValue := range oldPairs {
		baselineValue, inBaseline := baselinePairs[key]
		switch {
		case !inBaseline:
			summary.RemovedKeys = append(summary.RemovedKeys, key)
		case baselineValue != oldValue:
			summary.ChangedKeys = append(summary.ChangedKeys, key)
		}
	}
	for key := range baselinePairs {
		if _, inOld := oldPairs[key]; !inOld {
			summary.AddedKeys = append(summary.AddedKeys, key)
		}
	}
	sort.Strings(summary.ChangedKeys)
	sort.Strings(summary.AddedKeys)
	sort.Strings(summary.RemovedKeys)
	return summary
}
