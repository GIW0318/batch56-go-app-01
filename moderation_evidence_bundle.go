package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCaseID     = errors.New("invalid case id")
	ErrInvalidBundleID   = errors.New("invalid bundle id")
	ErrInvalidItem       = errors.New("invalid evidence item")
	ErrInvalidItemID     = errors.New("invalid evidence item id")
	ErrInvalidKind       = errors.New("invalid evidence kind")
	ErrInvalidReason     = errors.New("invalid gap reason")
	ErrInvalidConclusion = errors.New("invalid review conclusion")
	ErrDuplicateItem     = errors.New("duplicate evidence item")
	ErrBundleExists      = errors.New("evidence bundle already exists")
	ErrBundleNotFound    = errors.New("evidence bundle not found")
	ErrBundleNotSealed   = errors.New("evidence bundle is not sealed")
	ErrBundleSealed      = errors.New("evidence bundle is already sealed")
	ErrVersionNotFound   = errors.New("bundle version not found")
	ErrDigestMismatch    = errors.New("bundle digest does not match the index")
	ErrGapExists         = errors.New("gap already marked for this item")
	ErrItemNotFound      = errors.New("evidence item not found in bundle")
	ErrBadSnapshot       = errors.New("malformed bundle snapshot")
)

// Bundle states.
const (
	BundleStateBuilding  = "building"
	BundleStateSealed    = "sealed"
	BundleStateAnomalous = "anomalous"
)

// Evidence kinds.
const (
	KindReport       = "report"
	KindSnapshot     = "snapshot"
	KindReviewRecord = "review_record"
	KindAppeal       = "appeal"
)

// Review confidences.
const (
	ConfidenceHigh = "high"
	ConfidenceLow  = "low"
)

// ConclusionInconclusive is returned when a review has evidence gaps.
const ConclusionInconclusive = "inconclusive"

// EvidenceItem is one piece of evidence inside a bundle.
type EvidenceItem struct {
	ItemID  string
	Kind    string
	Content string
}

// EvidenceBundle is one sealed version of an evidence bundle.
type EvidenceBundle struct {
	BundleID    string
	CaseID      string
	Version     int
	BaseVersion int
	Items       []EvidenceItem
	Digest      string
	State       string
}

// GapItem is one explicitly marked evidence gap.
type GapItem struct {
	BundleID string
	Version  int
	ItemID   string
	Reason   string
}

// ReviewResult is one review conclusion over a bundle version.
type ReviewResult struct {
	CaseID     string
	BundleID   string
	Version    int
	Conclusion string
	Confidence string
	Gaps       []GapItem
}

// BundleSnapshot is the recoverable state of the bundle store.
type BundleSnapshot struct {
	Bundles []EvidenceBundle
	Gaps    []GapItem
	Reviews []ReviewResult
}

// ModerationEvidenceBundle owns sealed evidence bundles and their versions.
type ModerationEvidenceBundle struct {
}

// NewModerationEvidenceBundle builds an empty bundle store.
func NewModerationEvidenceBundle() *ModerationEvidenceBundle {
	return &ModerationEvidenceBundle{}
}

// BuildBundle starts one bundle in the building state.
func (m *ModerationEvidenceBundle) BuildBundle(caseID, bundleID string, items []EvidenceItem) (EvidenceBundle, error) {
	return EvidenceBundle{}, errNotImplemented
}

// SealBundle freezes one building bundle and records its digest.
func (m *ModerationEvidenceBundle) SealBundle(bundleID string) (EvidenceBundle, error) {
	return EvidenceBundle{}, errNotImplemented
}

// AppendEvidence adds new evidence as a new sealed bundle version.
func (m *ModerationEvidenceBundle) AppendEvidence(bundleID string, items []EvidenceItem) (EvidenceBundle, error) {
	return EvidenceBundle{}, errNotImplemented
}

// VerifyDigest compares the bundle digest with the index digest.
func (m *ModerationEvidenceBundle) VerifyDigest(bundleID, indexDigest string) (EvidenceBundle, error) {
	return EvidenceBundle{}, errNotImplemented
}

// MarkGap records one explicitly missing evidence item.
func (m *ModerationEvidenceBundle) MarkGap(bundleID, itemID, reason string) error {
	return errNotImplemented
}

// ReviewWithGaps reviews a sealed bundle and degrades confidence on gaps.
func (m *ModerationEvidenceBundle) ReviewWithGaps(bundleID, conclusion string) (ReviewResult, error) {
	return ReviewResult{}, errNotImplemented
}

// BundleState returns the newest version of one bundle.
func (m *ModerationEvidenceBundle) BundleState(bundleID string) (EvidenceBundle, error) {
	return EvidenceBundle{}, errNotImplemented
}

// BundleAt returns one version of one bundle.
func (m *ModerationEvidenceBundle) BundleAt(bundleID string, version int) (EvidenceBundle, bool) {
	return EvidenceBundle{}, false
}

// Bundles lists sealed versions of one case in ascending order.
func (m *ModerationEvidenceBundle) Bundles(caseID string) []EvidenceBundle {
	return nil
}

// Gaps lists gaps of the newest version of one bundle.
func (m *ModerationEvidenceBundle) Gaps(bundleID string) []GapItem {
	return nil
}

// Reviews lists review results of one bundle.
func (m *ModerationEvidenceBundle) Reviews(bundleID string) []ReviewResult {
	return nil
}

// Cases lists case identifiers that own at least one bundle.
func (m *ModerationEvidenceBundle) Cases() []string {
	return nil
}

// Snapshot returns a deep copy of the whole store.
func (m *ModerationEvidenceBundle) Snapshot() (BundleSnapshot, error) {
	return BundleSnapshot{}, errNotImplemented
}

// Restore replaces the store with one snapshot.
func (m *ModerationEvidenceBundle) Restore(snapshot BundleSnapshot) error {
	return errNotImplemented
}
