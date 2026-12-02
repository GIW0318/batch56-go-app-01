package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRulePack  = errors.New("moderation rules: invalid rule pack")
	ErrRulePackExists   = errors.New("moderation rules: rule pack version already registered")
	ErrRulePackNotFound = errors.New("moderation rules: rule pack not found")
	ErrInvalidContent   = errors.New("moderation rules: invalid content")
	ErrContentExists    = errors.New("moderation rules: content already registered")
	ErrContentNotFound  = errors.New("moderation rules: content not found")
	ErrInvalidReport    = errors.New("moderation rules: invalid report")
	ErrReportExists     = errors.New("moderation rules: report already accepted")
	ErrReportNotFound   = errors.New("moderation rules: report not found")
	ErrReportDecided    = errors.New("moderation rules: report already decided")
	ErrNoRulePacks      = errors.New("moderation rules: no rule pack matched")
)

// Report states.
const (
	ReportOpen    = "open"
	ReportDecided = "decided"
)

// RulePack is one version of a regional moderation rule pack.
type RulePack struct {
	ID       string
	Regions  []string
	Severity int
	Priority int
	Version  int
	Retired  bool
}

// PinnedRule is the snapshot of one rule pack version taken at report intake.
type PinnedRule struct {
	PackID   string
	Version  int
	Severity int
	Priority int
}

// Verdict is the selected disposition of one report.
type Verdict struct {
	ReportID    string
	PackID      string
	PackVersion int
	Severity    int
}

// ModerationRegionRules keeps rule pack versions, contents and reports.
type ModerationRegionRules struct {
	mu       sync.Mutex
	packs    map[string][]*RulePack
	contents map[string]*contentRecord
	reports  map[string]*reportRecord
}

type contentRecord struct {
	ID      string
	Regions []string
}

type reportRecord struct {
	ID        string
	ContentID string
	Regions   []string
	Pinned    []PinnedRule
	State     string
	Verdict   *Verdict
}

const (
	snapshotFormat  = "gsb/batch56-go-app-moderation-06"
	snapshotVersion = 1
)

// snapshotDocument is the serialized form of the whole registry.
type snapshotDocument struct {
	Format   string                `json:"format"`
	Version  int                   `json:"version"`
	Packs    map[string][]RulePack `json:"packs"`
	Contents []contentSnapshotItem `json:"contents"`
	Reports  []reportSnapshotItem  `json:"reports"`
}

type contentSnapshotItem struct {
	ID      string   `json:"id"`
	Regions []string `json:"regions"`
}

type reportSnapshotItem struct {
	ID        string       `json:"id"`
	ContentID string       `json:"content_id"`
	Regions   []string     `json:"regions"`
	Pinned    []PinnedRule `json:"pinned"`
	State     string       `json:"state"`
	Verdict   *Verdict     `json:"verdict"`
}

// NewModerationRegionRules creates an empty rule registry.
func NewModerationRegionRules() *ModerationRegionRules {
	return &ModerationRegionRules{
		packs:    make(map[string][]*RulePack),
		contents: make(map[string]*contentRecord),
		reports:  make(map[string]*reportRecord),
	}
}

// cloneRegions returns an independent copy so callers can never mutate
// registry state through a slice they passed in or received.
func cloneRegions(regions []string) []string {
	if len(regions) == 0 {
		return nil
	}
	copied := make([]string, len(regions))
	copy(copied, regions)
	return copied
}

func cloneRulePack(pack RulePack) RulePack {
	pack.Regions = cloneRegions(pack.Regions)
	return pack
}

func clonePinnedRules(rules []PinnedRule) []PinnedRule {
	copied := make([]PinnedRule, len(rules))
	copy(copied, rules)
	return copied
}

func regionSet(regions []string) map[string]struct{} {
	set := make(map[string]struct{}, len(regions))
	for _, region := range regions {
		set[region] = struct{}{}
	}
	return set
}

func regionsOverlap(a, b map[string]struct{}) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for region := range a {
		if _, ok := b[region]; ok {
			return true
		}
	}
	return false
}

func validateRulePack(pack RulePack) error {
	if pack.ID == "" {
		return fmt.Errorf("%w: pack id is empty", ErrInvalidRulePack)
	}
	if len(pack.Regions) == 0 {
		return fmt.Errorf("%w: regions must not be empty", ErrInvalidRulePack)
	}
	for _, region := range pack.Regions {
		if region == "" {
			return fmt.Errorf("%w: region entry must not be empty", ErrInvalidRulePack)
		}
	}
	if pack.Severity < 1 || pack.Severity > 5 {
		return fmt.Errorf("%w: severity %d must be in [1,5]", ErrInvalidRulePack, pack.Severity)
	}
	if pack.Priority < 0 {
		return fmt.Errorf("%w: priority %d must be non-negative", ErrInvalidRulePack, pack.Priority)
	}
	if pack.Version <= 0 {
		return fmt.Errorf("%w: version %d must be positive", ErrInvalidRulePack, pack.Version)
	}
	return nil
}

func validateContent(contentID string, regions []string) error {
	if contentID == "" {
		return fmt.Errorf("%w: content id is empty", ErrInvalidContent)
	}
	if len(regions) == 0 {
		return fmt.Errorf("%w: regions must not be empty", ErrInvalidContent)
	}
	for _, region := range regions {
		if region == "" {
			return fmt.Errorf("%w: region entry must not be empty", ErrInvalidContent)
		}
	}
	return nil
}

// comparePrecedence is the single ordering used by both Precedence and
// Arbitrate. It returns a positive value when a is preferred over b, a
// negative value when b is preferred, and zero only when the two packs are
// indistinguishable under every tie-break key.
//
// Order: severity descending (larger is stricter), priority ascending
// (smaller sequence number wins), version descending (newer wins), pack id
// lexicographic ascending (stable final tie-break).
func comparePrecedence(a, b RulePack) int {
	if a.Severity != b.Severity {
		if a.Severity > b.Severity {
			return 1
		}
		return -1
	}
	if a.Priority != b.Priority {
		if a.Priority < b.Priority {
			return 1
		}
		return -1
	}
	if a.Version != b.Version {
		if a.Version > b.Version {
			return 1
		}
		return -1
	}
	if a.ID != b.ID {
		if a.ID < b.ID {
			return 1
		}
		return -1
	}
	return 0
}

// selectVerdict picks the winning pack of a candidate set with the same
// precedence order as Precedence. Empty candidate sets are an error.
func selectVerdict(packs []RulePack) (Verdict, error) {
	if len(packs) == 0 {
		return Verdict{}, ErrNoRulePacks
	}
	best := packs[0]
	for _, pack := range packs[1:] {
		if comparePrecedence(pack, best) > 0 {
			best = pack
		}
	}
	return Verdict{
		PackID:      best.ID,
		PackVersion: best.Version,
		Severity:    best.Severity,
	}, nil
}

// matchRegionsLocked builds the candidate set for a region query. The caller
// must hold m.mu. For every pack id only the highest non-retired version is
// considered; the pack enters the candidate set once when that version shares
// at least one region with the query. The result is sorted by pack id so
// projection order never depends on registration order.
func (m *ModerationRegionRules) matchRegionsLocked(queryRegions []string) []RulePack {
	wanted := regionSet(queryRegions)
	candidates := make([]RulePack, 0, len(m.packs))
	for packID, versions := range m.packs {
		var latestLive *RulePack
		for _, pack := range versions {
			if pack.Retired {
				continue
			}
			if latestLive == nil || pack.Version > latestLive.Version {
				latestLive = pack
			}
		}
		if latestLive == nil {
			continue
		}
		if !regionsOverlap(regionSet(latestLive.Regions), wanted) {
			continue
		}
		candidates = append(candidates, cloneRulePack(*latestLive))
		_ = packID
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].ID < candidates[j].ID
	})
	return candidates
}

// RegisterRulePack registers one version of a regional rule pack. A pack is
// keyed by (ID, Version); re-registering the same pair returns
// ErrRulePackExists. Distinct versions coexist and matching always selects
// the highest non-retired one, so registering a lower version never replaces
// an already registered higher version.
func (m *ModerationRegionRules) RegisterRulePack(pack RulePack) error {
	if err := validateRulePack(pack); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, existing := range m.packs[pack.ID] {
		if existing.Version == pack.Version {
			return fmt.Errorf("%w: %s version %d", ErrRulePackExists, pack.ID, pack.Version)
		}
	}

	stored := cloneRulePack(pack)
	m.packs[pack.ID] = append(m.packs[pack.ID], &stored)
	return nil
}

// RetireRulePack withdraws one exact rule pack version from future matches.
// Reports already accepted keep their pinned versions and are unaffected.
func (m *ModerationRegionRules) RetireRulePack(packID string, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, pack := range m.packs[packID] {
		if pack.Version == version {
			pack.Retired = true
			return nil
		}
	}
	return fmt.Errorf("%w: %s version %d", ErrRulePackNotFound, packID, version)
}

// RegisterContent registers one content item and its distribution regions.
func (m *ModerationRegionRules) RegisterContent(contentID string, regions []string) error {
	if err := validateContent(contentID, regions); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.contents[contentID]; exists {
		return fmt.Errorf("%w: %s", ErrContentExists, contentID)
	}
	m.contents[contentID] = &contentRecord{
		ID:      contentID,
		Regions: cloneRegions(regions),
	}
	return nil
}

// MatchRegions returns the latest live pack of every pack matching the
// regions. Region hits are deduplicated and merged per pack; the returned
// slice is stable-sorted by pack id.
func (m *ModerationRegionRules) MatchRegions(regions []string) []RulePack {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.matchRegionsLocked(regions)
}

// PinRules accepts one report: it resolves the content regions, runs the
// region match and stores an immutable snapshot of every matched pack version
// in a single locked submit point. The returned slice is the pinned snapshot
// and stays valid when pack versions are upgraded or retired later.
func (m *ModerationRegionRules) PinRules(reportID, contentID string) ([]PinnedRule, error) {
	if reportID == "" {
		return nil, fmt.Errorf("%w: report id is empty", ErrInvalidReport)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.reports[reportID]; exists {
		return nil, fmt.Errorf("%w: %s", ErrReportExists, reportID)
	}
	content, ok := m.contents[contentID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrContentNotFound, contentID)
	}

	matched := m.matchRegionsLocked(content.Regions)
	pinned := make([]PinnedRule, 0, len(matched))
	for _, pack := range matched {
		pinned = append(pinned, PinnedRule{
			PackID:   pack.ID,
			Version:  pack.Version,
			Severity: pack.Severity,
			Priority: pack.Priority,
		})
	}

	// The report and its pin set are inserted together; no observer can see a
	// report without its snapshot or a half-built candidate list.
	m.reports[reportID] = &reportRecord{
		ID:        reportID,
		ContentID: contentID,
		Regions:   cloneRegions(content.Regions),
		Pinned:    pinned,
		State:     ReportOpen,
	}

	return clonePinnedRules(pinned), nil
}

// Arbitrate selects the strictest pack of a candidate set using the same
// precedence order as Precedence; traversal or registration order cannot
// change the conclusion.
func (m *ModerationRegionRules) Arbitrate(packs []RulePack) (Verdict, error) {
	return selectVerdict(packs)
}

// Decide adjudicates one report strictly from its pinned rule snapshots. The
// state check, arbitration and verdict write happen under one lock, so
// concurrent decisions for the same report succeed exactly once.
func (m *ModerationRegionRules) Decide(reportID string) (Verdict, error) {
	if reportID == "" {
		return Verdict{}, fmt.Errorf("%w: report id is empty", ErrReportNotFound)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	report, ok := m.reports[reportID]
	if !ok {
		return Verdict{}, fmt.Errorf("%w: %s", ErrReportNotFound, reportID)
	}
	if report.State == ReportDecided {
		if report.Verdict != nil {
			return *report.Verdict, fmt.Errorf("%w: %s", ErrReportDecided, reportID)
		}
		return Verdict{}, fmt.Errorf("%w: %s", ErrReportDecided, reportID)
	}
	if len(report.Pinned) == 0 {
		return Verdict{}, ErrNoRulePacks
	}

	packs := make([]RulePack, 0, len(report.Pinned))
	for _, pinned := range report.Pinned {
		packs = append(packs, RulePack{
			ID:       pinned.PackID,
			Version:  pinned.Version,
			Severity: pinned.Severity,
			Priority: pinned.Priority,
		})
	}

	verdict, err := selectVerdict(packs)
	if err != nil {
		return Verdict{}, err
	}
	verdict.ReportID = reportID

	report.Verdict = &verdict
	report.State = ReportDecided
	return verdict, nil
}

// ChangeRegions replaces the distribution regions of one content item. It
// only mutates the content record; accepted reports keep their own region
// snapshot and pinned rules, so new regions apply only to later intake.
func (m *ModerationRegionRules) ChangeRegions(contentID string, regions []string) error {
	if err := validateContent(contentID, regions); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	content, ok := m.contents[contentID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrContentNotFound, contentID)
	}
	content.Regions = cloneRegions(regions)
	return nil
}

// CaseRules returns the pinned rule versions of one report. The returned
// slice is a copy of the immutable intake snapshot.
func (m *ModerationRegionRules) CaseRules(reportID string) []PinnedRule {
	m.mu.Lock()
	defer m.mu.Unlock()

	report, ok := m.reports[reportID]
	if !ok {
		return nil
	}
	return clonePinnedRules(report.Pinned)
}

// Precedence compares two rule packs with the contract ordering and returns a
// positive value when a is preferred, a negative value when b is preferred,
// and zero when the two are fully tied.
func (m *ModerationRegionRules) Precedence(a, b RulePack) int {
	return comparePrecedence(a, b)
}

// Snapshot serializes the whole registry: rule pack versions including
// retired state, contents, and reports with their pinned snapshots and
// verdicts.
func (m *ModerationRegionRules) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	doc := snapshotDocument{
		Format:  snapshotFormat,
		Version: snapshotVersion,
		Packs:   make(map[string][]RulePack, len(m.packs)),
	}
	for packID, versions := range m.packs {
		packs := make([]RulePack, 0, len(versions))
		for _, pack := range versions {
			packs = append(packs, cloneRulePack(*pack))
		}
		sort.SliceStable(packs, func(i, j int) bool {
			return packs[i].Version < packs[j].Version
		})
		doc.Packs[packID] = packs
	}

	contentIDs := make([]string, 0, len(m.contents))
	for contentID := range m.contents {
		contentIDs = append(contentIDs, contentID)
	}
	sort.Strings(contentIDs)
	for _, contentID := range contentIDs {
		content := m.contents[contentID]
		doc.Contents = append(doc.Contents, contentSnapshotItem{
			ID:      content.ID,
			Regions: cloneRegions(content.Regions),
		})
	}

	reportIDs := make([]string, 0, len(m.reports))
	for reportID := range m.reports {
		reportIDs = append(reportIDs, reportID)
	}
	sort.Strings(reportIDs)
	for _, reportID := range reportIDs {
		report := m.reports[reportID]
		item := reportSnapshotItem{
			ID:        report.ID,
			ContentID: report.ContentID,
			Regions:   cloneRegions(report.Regions),
			Pinned:    clonePinnedRules(report.Pinned),
			State:     report.State,
		}
		if report.Verdict != nil {
			verdict := *report.Verdict
			item.Verdict = &verdict
		}
		doc.Reports = append(doc.Reports, item)
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the registry from a snapshot produced by Snapshot. After
// restore, reports, their pinned versions and their verdicts stay consistent
// with the point in time the snapshot was taken.
func (m *ModerationRegionRules) Restore(data []byte) error {
	var doc snapshotDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("restore: invalid snapshot payload: %w", err)
	}
	if doc.Format != snapshotFormat || doc.Version != snapshotVersion {
		return fmt.Errorf("restore: unsupported snapshot format %q version %d", doc.Format, doc.Version)
	}

	packs := make(map[string][]*RulePack, len(doc.Packs))
	for packID, versions := range doc.Packs {
		stored := make([]*RulePack, 0, len(versions))
		for i := range versions {
			pack := cloneRulePack(versions[i])
			stored = append(stored, &pack)
		}
		packs[packID] = stored
	}

	contents := make(map[string]*contentRecord, len(doc.Contents))
	for _, item := range doc.Contents {
		contents[item.ID] = &contentRecord{
			ID:      item.ID,
			Regions: cloneRegions(item.Regions),
		}
	}

	reports := make(map[string]*reportRecord, len(doc.Reports))
	for _, item := range doc.Reports {
		record := &reportRecord{
			ID:        item.ID,
			ContentID: item.ContentID,
			Regions:   cloneRegions(item.Regions),
			Pinned:    clonePinnedRules(item.Pinned),
			State:     item.State,
		}
		if record.State == "" {
			record.State = ReportOpen
		}
		if item.Verdict != nil {
			verdict := *item.Verdict
			record.Verdict = &verdict
			record.State = ReportDecided
		}
		reports[item.ID] = record
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.packs = packs
	m.contents = contents
	m.reports = reports
	return nil
}
