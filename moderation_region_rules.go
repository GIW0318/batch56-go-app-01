package task

import "errors"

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

// NewModerationRegionRules creates an empty rule registry.
func NewModerationRegionRules() *ModerationRegionRules {
	return &ModerationRegionRules{
		packs:    make(map[string][]*RulePack),
		contents: make(map[string]*contentRecord),
		reports:  make(map[string]*reportRecord),
	}
}

// RegisterRulePack registers one version of a regional rule pack.
func (m *ModerationRegionRules) RegisterRulePack(pack RulePack) error {
	return errNotImplemented
}

// RetireRulePack withdraws one rule pack version from future matches.
func (m *ModerationRegionRules) RetireRulePack(packID string, version int) error {
	return errNotImplemented
}

// RegisterContent registers one content item and its distribution regions.
func (m *ModerationRegionRules) RegisterContent(contentID string, regions []string) error {
	return errNotImplemented
}

// MatchRegions returns the latest live pack of every pack matching the regions.
func (m *ModerationRegionRules) MatchRegions(regions []string) []RulePack {
	return nil
}

// PinRules accepts one report and pins the rule pack versions used by it.
func (m *ModerationRegionRules) PinRules(reportID, contentID string) ([]PinnedRule, error) {
	return nil, errNotImplemented
}

// Arbitrate selects the strictest pack of a candidate set.
func (m *ModerationRegionRules) Arbitrate(packs []RulePack) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Decide adjudicates one report from its pinned rule packs.
func (m *ModerationRegionRules) Decide(reportID string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// ChangeRegions replaces the distribution regions of one content item.
func (m *ModerationRegionRules) ChangeRegions(contentID string, regions []string) error {
	return errNotImplemented
}

// CaseRules returns the pinned rule versions of one report.
func (m *ModerationRegionRules) CaseRules(reportID string) []PinnedRule {
	return nil
}

// Precedence compares two rule packs and returns the preferred one.
func (m *ModerationRegionRules) Precedence(a, b RulePack) int {
	return 0
}

// Snapshot serializes the whole registry.
func (m *ModerationRegionRules) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the registry from a snapshot.
func (m *ModerationRegionRules) Restore(data []byte) error {
	return errNotImplemented
}
