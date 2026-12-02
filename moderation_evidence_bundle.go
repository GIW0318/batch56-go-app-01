package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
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
	ErrBundleAnomalous   = errors.New("evidence bundle case is in anomalous state")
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

// bundleChain is the append-only version chain of one bundle id.
// versions[0] is version 1 and every later entry is the next contiguous
// sealed version. building is the single in-progress version 0 and is
// consumed by SealBundle. anomalous is a case-level incident flag raised by
// a digest mismatch; it never rewrites sealed versions.
type bundleChain struct {
	caseID    string
	building  *EvidenceBundle
	versions  []EvidenceBundle
	gaps      []GapItem
	reviews   []ReviewResult
	anomalous bool
}

// ModerationEvidenceBundle owns sealed evidence bundles and their versions.
type ModerationEvidenceBundle struct {
	mu     sync.Mutex
	chains map[string]*bundleChain
}

// NewModerationEvidenceBundle builds an empty bundle store.
func NewModerationEvidenceBundle() *ModerationEvidenceBundle {
	return &ModerationEvidenceBundle{chains: make(map[string]*bundleChain)}
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func validKind(kind string) bool {
	switch kind {
	case KindReport, KindSnapshot, KindReviewRecord, KindAppeal:
		return true
	default:
		return false
	}
}

func cloneItems(items []EvidenceItem) []EvidenceItem {
	if items == nil {
		return nil
	}
	cloned := make([]EvidenceItem, len(items))
	copy(cloned, items)
	return cloned
}

func cloneBundle(bundle EvidenceBundle) EvidenceBundle {
	bundle.Items = cloneItems(bundle.Items)
	return bundle
}

func cloneGaps(gaps []GapItem) []GapItem {
	if gaps == nil {
		return nil
	}
	cloned := make([]GapItem, len(gaps))
	copy(cloned, gaps)
	return cloned
}

func cloneReview(review ReviewResult) ReviewResult {
	review.Gaps = cloneGaps(review.Gaps)
	return review
}

func cloneReviews(reviews []ReviewResult) []ReviewResult {
	if reviews == nil {
		return nil
	}
	cloned := make([]ReviewResult, len(reviews))
	for i, review := range reviews {
		cloned[i] = cloneReview(review)
	}
	return cloned
}

// digestPayload is the canonical, order-fixed content covered by a bundle
// digest. JSON encoding of this struct is deterministic.
type digestPayload struct {
	BundleID    string         `json:"bundle_id"`
	CaseID      string         `json:"case_id"`
	Version     int            `json:"version"`
	BaseVersion int            `json:"base_version"`
	Items       []EvidenceItem `json:"items"`
}

// computeDigest returns the whole-package digest sealed for one version.
// It is derived only from the immutable version content, so every sealed
// version keeps the digest it had at sealing time.
func computeDigest(bundle *EvidenceBundle) string {
	payload := digestPayload{
		BundleID:    bundle.BundleID,
		CaseID:      bundle.CaseID,
		Version:     bundle.Version,
		BaseVersion: bundle.BaseVersion,
		Items:       bundle.Items,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// validateItems checks every incoming entry and the uniqueness inside the
// batch. Cross-version uniqueness is checked by the caller under the lock.
func validateItems(items []EvidenceItem) error {
	if len(items) == 0 {
		return ErrInvalidItem
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if blank(item.ItemID) {
			return ErrInvalidItemID
		}
		if !validKind(item.Kind) {
			return ErrInvalidKind
		}
		if blank(item.Content) {
			return ErrInvalidItem
		}
		if _, duplicated := seen[item.ItemID]; duplicated {
			return ErrDuplicateItem
		}
		seen[item.ItemID] = struct{}{}
	}
	return nil
}

// currentSealed returns the newest sealed version of a chain. The caller
// must hold m.mu.
func currentSealed(chain *bundleChain) (EvidenceBundle, bool) {
	if len(chain.versions) == 0 {
		return EvidenceBundle{}, false
	}
	return chain.versions[len(chain.versions)-1], true
}

// BuildBundle starts one bundle in the building state.
func (m *ModerationEvidenceBundle) BuildBundle(caseID, bundleID string, items []EvidenceItem) (EvidenceBundle, error) {
	if blank(caseID) {
		return EvidenceBundle{}, ErrInvalidCaseID
	}
	if blank(bundleID) {
		return EvidenceBundle{}, ErrInvalidBundleID
	}
	if err := validateItems(items); err != nil {
		return EvidenceBundle{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.chains[bundleID]; exists {
		return EvidenceBundle{}, ErrBundleExists
	}
	building := &EvidenceBundle{
		BundleID:    bundleID,
		CaseID:      caseID,
		Version:     0,
		BaseVersion: 0,
		Items:       cloneItems(items),
		State:       BundleStateBuilding,
	}
	m.chains[bundleID] = &bundleChain{caseID: caseID, building: building}
	return cloneBundle(*building), nil
}

// SealBundle freezes one building bundle and records its digest as version 1.
func (m *ModerationEvidenceBundle) SealBundle(bundleID string) (EvidenceBundle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return EvidenceBundle{}, ErrBundleNotFound
	}
	if chain.building == nil {
		return EvidenceBundle{}, ErrBundleSealed
	}

	building := chain.building
	version := len(chain.versions) + 1
	baseVersion := 0
	if previous, ok := currentSealed(chain); ok {
		baseVersion = previous.Version
	}
	sealed := EvidenceBundle{
		BundleID:    building.BundleID,
		CaseID:      building.CaseID,
		Version:     version,
		BaseVersion: baseVersion,
		Items:       cloneItems(building.Items),
		State:       BundleStateSealed,
	}
	sealed.Digest = computeDigest(&sealed)

	chain.versions = append(chain.versions, sealed)
	chain.building = nil
	return cloneBundle(sealed), nil
}

// AppendEvidence adds new evidence as a new sealed version that references
// the version it is based on. All validation happens before the chain is
// touched, so a failed append leaves the chain unchanged.
func (m *ModerationEvidenceBundle) AppendEvidence(bundleID string, items []EvidenceItem) (EvidenceBundle, error) {
	if err := validateItems(items); err != nil {
		return EvidenceBundle{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return EvidenceBundle{}, ErrBundleNotFound
	}
	if chain.anomalous {
		return EvidenceBundle{}, ErrBundleAnomalous
	}
	base, ok := currentSealed(chain)
	if !ok || chain.building != nil {
		return EvidenceBundle{}, ErrBundleNotSealed
	}

	existingIDs := make(map[string]struct{})
	for _, version := range chain.versions {
		for _, item := range version.Items {
			existingIDs[item.ItemID] = struct{}{}
		}
	}
	for _, item := range items {
		if _, duplicated := existingIDs[item.ItemID]; duplicated {
			return EvidenceBundle{}, ErrDuplicateItem
		}
		existingIDs[item.ItemID] = struct{}{}
	}

	merged := make([]EvidenceItem, 0, len(base.Items)+len(items))
	merged = append(merged, cloneItems(base.Items)...)
	merged = append(merged, cloneItems(items)...)
	created := EvidenceBundle{
		BundleID:    bundleID,
		CaseID:      chain.caseID,
		Version:     base.Version + 1,
		BaseVersion: base.Version,
		Items:       merged,
		State:       BundleStateSealed,
	}
	created.Digest = computeDigest(&created)

	chain.versions = append(chain.versions, created)
	return cloneBundle(created), nil
}

// VerifyDigest compares the digest recorded in the newest bundle version
// with the index digest. A mismatch flags the case anomalous and never
// rebuilds or repairs the package body.
func (m *ModerationEvidenceBundle) VerifyDigest(bundleID, indexDigest string) (EvidenceBundle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return EvidenceBundle{}, ErrBundleNotFound
	}
	current, ok := currentSealed(chain)
	if !ok || chain.building != nil {
		return EvidenceBundle{}, ErrBundleNotSealed
	}
	if current.Digest != indexDigest {
		chain.anomalous = true
		return EvidenceBundle{}, ErrDigestMismatch
	}
	return cloneBundle(current), nil
}

// MarkGap records one explicitly missing evidence item against the current
// sealed version.
func (m *ModerationEvidenceBundle) MarkGap(bundleID, itemID, reason string) error {
	if blank(reason) {
		return ErrInvalidReason
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return ErrBundleNotFound
	}
	current, ok := currentSealed(chain)
	if !ok || chain.building != nil {
		return ErrBundleNotSealed
	}

	itemExists := false
	for _, item := range current.Items {
		if item.ItemID == itemID {
			itemExists = true
			break
		}
	}
	if !itemExists {
		return ErrItemNotFound
	}
	for _, gap := range chain.gaps {
		if gap.Version == current.Version && gap.ItemID == itemID {
			return ErrGapExists
		}
	}

	chain.gaps = append(chain.gaps, GapItem{
		BundleID: bundleID,
		Version:  current.Version,
		ItemID:   itemID,
		Reason:   reason,
	})
	return nil
}

// ReviewWithGaps reviews the newest sealed version. Without gaps the caller
// conclusion is kept with high confidence; with gaps the conclusion is
// fixed to inconclusive, confidence drops to low and the gap list is
// returned verbatim. Every review is appended to the immutable review log.
func (m *ModerationEvidenceBundle) ReviewWithGaps(bundleID, conclusion string) (ReviewResult, error) {
	if blank(conclusion) {
		return ReviewResult{}, ErrInvalidConclusion
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return ReviewResult{}, ErrBundleNotFound
	}
	if chain.anomalous {
		return ReviewResult{}, ErrBundleAnomalous
	}
	current, ok := currentSealed(chain)
	if !ok || chain.building != nil {
		return ReviewResult{}, ErrBundleNotSealed
	}

	var gaps []GapItem
	for _, gap := range chain.gaps {
		if gap.Version == current.Version {
			gaps = append(gaps, gap)
		}
	}

	result := ReviewResult{
		CaseID:   chain.caseID,
		BundleID: bundleID,
		Version:  current.Version,
	}
	if len(gaps) == 0 {
		result.Conclusion = conclusion
		result.Confidence = ConfidenceHigh
	} else {
		result.Conclusion = ConclusionInconclusive
		result.Confidence = ConfidenceLow
		result.Gaps = cloneGaps(gaps)
	}

	chain.reviews = append(chain.reviews, cloneReview(result))
	return cloneReview(result), nil
}

// BundleState returns the newest state of one bundle. An anomalous chain is
// projected as BundleStateAnomalous while its sealed version records stay
// untouched.
func (m *ModerationEvidenceBundle) BundleState(bundleID string) (EvidenceBundle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return EvidenceBundle{}, ErrBundleNotFound
	}
	if current, ok := currentSealed(chain); ok {
		view := cloneBundle(current)
		if chain.anomalous {
			view.State = BundleStateAnomalous
		}
		return view, nil
	}
	if chain.building != nil {
		return cloneBundle(*chain.building), nil
	}
	return EvidenceBundle{}, ErrBundleNotFound
}

// BundleAt returns one exact version of one bundle. Version 0 is the
// in-progress building bundle; versions >= 1 are sealed chain entries.
func (m *ModerationEvidenceBundle) BundleAt(bundleID string, version int) (EvidenceBundle, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return EvidenceBundle{}, false
	}
	if version == 0 && chain.building != nil {
		return cloneBundle(*chain.building), true
	}
	if version >= 1 && version <= len(chain.versions) {
		return cloneBundle(chain.versions[version-1]), true
	}
	return EvidenceBundle{}, false
}

// Bundles lists every sealed version owned by one case, ordered by version
// ascending (bundle id breaks ties across separate chains of one case).
// Building bundles are never listed.
func (m *ModerationEvidenceBundle) Bundles(caseID string) []EvidenceBundle {
	m.mu.Lock()
	defer m.mu.Unlock()

	var listed []EvidenceBundle
	for _, chain := range m.chains {
		if chain.caseID != caseID {
			continue
		}
		for _, version := range chain.versions {
			listed = append(listed, cloneBundle(version))
		}
	}
	sort.SliceStable(listed, func(i, j int) bool {
		if listed[i].Version != listed[j].Version {
			return listed[i].Version < listed[j].Version
		}
		return listed[i].BundleID < listed[j].BundleID
	})
	return listed
}

// Gaps lists gaps recorded against the newest version of one bundle.
func (m *ModerationEvidenceBundle) Gaps(bundleID string) []GapItem {
	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return nil
	}
	current, ok := currentSealed(chain)
	if !ok {
		return nil
	}
	var gaps []GapItem
	for _, gap := range chain.gaps {
		if gap.Version == current.Version {
			gaps = append(gaps, gap)
		}
	}
	return cloneGaps(gaps)
}

// Reviews lists every review result recorded for one bundle, across all
// versions, in append order.
func (m *ModerationEvidenceBundle) Reviews(bundleID string) []ReviewResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	chain, ok := m.chains[bundleID]
	if !ok {
		return nil
	}
	return cloneReviews(chain.reviews)
}

// Cases lists case identifiers that own at least one bundle.
func (m *ModerationEvidenceBundle) Cases() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	seen := make(map[string]struct{})
	for _, chain := range m.chains {
		seen[chain.caseID] = struct{}{}
	}
	cases := make([]string, 0, len(seen))
	for caseID := range seen {
		cases = append(cases, caseID)
	}
	sort.Strings(cases)
	return cases
}

// Snapshot returns a deep copy of the whole store. The anomalous flag is
// projected onto the state of each anomalous chain's newest version so the
// snapshot stays self-describing through Restore.
func (m *ModerationEvidenceBundle) Snapshot() (BundleSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	snapshot := BundleSnapshot{
		Bundles: make([]EvidenceBundle, 0, len(m.chains)),
		Gaps:    make([]GapItem, 0),
		Reviews: make([]ReviewResult, 0),
	}
	bundleIDs := make([]string, 0, len(m.chains))
	for bundleID := range m.chains {
		bundleIDs = append(bundleIDs, bundleID)
	}
	sort.Strings(bundleIDs)

	for _, bundleID := range bundleIDs {
		chain := m.chains[bundleID]
		if chain.building != nil {
			snapshot.Bundles = append(snapshot.Bundles, cloneBundle(*chain.building))
		}
		for index := range chain.versions {
			version := cloneBundle(chain.versions[index])
			if chain.anomalous && index == len(chain.versions)-1 {
				version.State = BundleStateAnomalous
			}
			snapshot.Bundles = append(snapshot.Bundles, version)
		}
		snapshot.Gaps = append(snapshot.Gaps, cloneGaps(chain.gaps)...)
		snapshot.Reviews = append(snapshot.Reviews, cloneReviews(chain.reviews)...)
	}
	return snapshot, nil
}

// Restore replaces the store with one snapshot. The snapshot is validated
// and fully copied first; a malformed snapshot returns ErrBadSnapshot and
// leaves the current store untouched.
func (m *ModerationEvidenceBundle) Restore(snapshot BundleSnapshot) error {
	chains, err := chainsFromSnapshot(snapshot)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.chains = chains
	return nil
}

// chainsFromSnapshot rebuilds the chain map from a flat snapshot and checks
// version contiguity, base links, digests and gap/review references.
func chainsFromSnapshot(snapshot BundleSnapshot) (map[string]*bundleChain, error) {
	chains := make(map[string]*bundleChain)
	order := make([]string, 0)

	for _, bundle := range snapshot.Bundles {
		if blank(bundle.BundleID) || blank(bundle.CaseID) {
			return nil, ErrBadSnapshot
		}
		chain, exists := chains[bundle.BundleID]
		if !exists {
			chain = &bundleChain{caseID: bundle.CaseID}
			chains[bundle.BundleID] = chain
			order = append(order, bundle.BundleID)
		} else if chain.caseID != bundle.CaseID {
			return nil, ErrBadSnapshot
		}
		copied := cloneBundle(bundle)
		switch {
		case copied.Version == 0:
			if copied.State != BundleStateBuilding || chain.building != nil {
				return nil, ErrBadSnapshot
			}
			chain.building = &copied
		case copied.Version > 0:
			chain.versions = append(chain.versions, copied)
		default:
			return nil, ErrBadSnapshot
		}
	}

	for _, bundleID := range order {
		chain := chains[bundleID]
		if chain.building != nil && len(chain.versions) > 0 {
			return nil, ErrBadSnapshot
		}
		for index, version := range chain.versions {
			wantVersion := index + 1
			if version.Version != wantVersion {
				return nil, ErrBadSnapshot
			}
			wantBase := 0
			if index > 0 {
				wantBase = chain.versions[index-1].Version
			}
			if version.BaseVersion != wantBase || version.Digest == "" {
				return nil, ErrBadSnapshot
			}
			switch version.State {
			case BundleStateSealed:
			case BundleStateAnomalous:
				chain.anomalous = true
				chain.versions[index].State = BundleStateSealed
			default:
				return nil, ErrBadSnapshot
			}
		}
	}

	for _, gap := range snapshot.Gaps {
		chain, exists := chains[gap.BundleID]
		if !exists || gap.Version < 1 || gap.Version > len(chain.versions) || blank(gap.Reason) {
			return nil, ErrBadSnapshot
		}
		version := chain.versions[gap.Version-1]
		itemExists := false
		for _, item := range version.Items {
			if item.ItemID == gap.ItemID {
				itemExists = true
				break
			}
		}
		if !itemExists {
			return nil, ErrBadSnapshot
		}
		chain.gaps = append(chain.gaps, GapItem{
			BundleID: gap.BundleID,
			Version:  gap.Version,
			ItemID:   gap.ItemID,
			Reason:   gap.Reason,
		})
	}

	for _, review := range snapshot.Reviews {
		chain, exists := chains[review.BundleID]
		if !exists || review.Version < 1 || review.Version > len(chain.versions) {
			return nil, ErrBadSnapshot
		}
		chain.reviews = append(chain.reviews, cloneReview(review))
	}

	return chains, nil
}
