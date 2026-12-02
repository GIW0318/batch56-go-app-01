package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInvalidKind        = errors.New("evidence kind is invalid")
	ErrInvalidEvidence    = errors.New("evidence version is invalid")
	ErrEvidenceImmutable  = errors.New("evidence version cannot be rewritten")
	ErrEvidenceUnknown    = errors.New("evidence version not found")
	ErrEvidenceRevoked    = errors.New("evidence already revoked")
	ErrInvalidListing     = errors.New("listing id and product id are required")
	ErrListingExists      = errors.New("listing id already exists")
	ErrUnknownListing     = errors.New("listing not found")
	ErrListingLocked      = errors.New("listing no longer accepts evidence changes")
	ErrNewListingRequired = errors.New("a new listing application is required")
)

const (
	EvidencePrice      = "price"
	EvidenceCompliance = "compliance"
	EvidenceChannel    = "channel"

	ListingPending   = "pending"
	ListingListed    = "listed"
	ListingSuspended = "suspended"
)

// evidenceKinds 是资格校验与阻塞说明的固定顺序，保证逐条原因稳定可复核。
var evidenceKinds = []string{EvidencePrice, EvidenceCompliance, EvidenceChannel}

// EvidenceBinding 是上架申请绑定的一份证据版本快照。
type EvidenceBinding struct {
	Kind       string
	EvidenceID string
	Version    int
	ValidUntil int64
}

// Listing 是一张上架申请。
type Listing struct {
	ListingID string
	ProductID string
	State     string
	Evidence  map[string]EvidenceBinding
}

// Eligibility 是上架资格校验结果。
type Eligibility struct {
	Eligible bool
	Missing  []string
	Blocked  []string
}

// evidenceKey 唯一标识登记表中的一份不可改写证据版本。
type evidenceKey struct {
	Kind       string
	EvidenceID string
	Version    int
}

// evidenceRecord 是证据版本台账记录；登记内容不可改写，revoked 是失效生命周期标记。
type evidenceRecord struct {
	binding EvidenceBinding
	revoked bool
}

// listingRecord 是一张上架申请的内部台账，Bindings 为该申请私有的绑定快照。
type listingRecord struct {
	ListingID     string
	ProductID     string
	State         string
	SuspendReason string
	Bindings      map[string]EvidenceBinding
}

// ListingEvidenceGate 维护证据版本与上架资格。
//
// 所有登记、绑定、资格校验、停售与失效动作都在同一把 mu 下完成，
// 因此并发校验永远不会看到半份绑定；每张申请只引用自己的绑定快照，
// 证据新版本的登记不会回写既有申请。
type ListingEvidenceGate struct {
	mu       sync.Mutex
	evidence map[evidenceKey]*evidenceRecord
	listings map[string]*listingRecord
	order    []string
}

// NewListingEvidenceGate 建立一个空的上架资格台账。
func NewListingEvidenceGate() *ListingEvidenceGate {
	return &ListingEvidenceGate{
		evidence: make(map[evidenceKey]*evidenceRecord),
		listings: make(map[string]*listingRecord),
	}
}

func isValidKind(kind string) bool {
	for _, candidate := range evidenceKinds {
		if kind == candidate {
			return true
		}
	}
	return false
}

// RegisterEvidence 登记一份不可改写的证据版本。
//
// 类别、标识、版本号与有效期任一不合法都返回错误且不留下记录；
// 同一 (kind, evidenceID, version) 同值重复登记幂等，有效期不同视为改写并报错；
// 新版本另起记录，旧版本继续保留可查。
func (g *ListingEvidenceGate) RegisterEvidence(kind, evidenceID string, version int, validUntil int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !isValidKind(kind) {
		return ErrInvalidKind
	}
	if evidenceID == "" {
		return ErrInvalidEvidence
	}
	if version < 1 || validUntil <= 0 {
		return ErrInvalidEvidence
	}

	key := evidenceKey{Kind: kind, EvidenceID: evidenceID, Version: version}
	if existing, ok := g.evidence[key]; ok {
		if existing.binding.ValidUntil != validUntil {
			return ErrEvidenceImmutable
		}
		return nil
	}

	g.evidence[key] = &evidenceRecord{
		binding: EvidenceBinding{
			Kind:       kind,
			EvidenceID: evidenceID,
			Version:    version,
			ValidUntil: validUntil,
		},
	}
	return nil
}

// SubmitListing 创建一张上架申请，提交后进入待审状态。
func (g *ListingEvidenceGate) SubmitListing(listingID, productID string) (Listing, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if listingID == "" || productID == "" {
		return Listing{}, ErrInvalidListing
	}
	if _, exists := g.listings[listingID]; exists {
		return Listing{}, ErrListingExists
	}

	record := &listingRecord{
		ListingID: listingID,
		ProductID: productID,
		State:     ListingPending,
		Bindings:  make(map[string]EvidenceBinding),
	}
	g.listings[listingID] = record
	g.order = append(g.order, listingID)
	return g.toListing(record), nil
}

// BindEvidence 把某类证据的指定已登记版本绑定到上架申请。
// 待审期间允许补绑或换绑；申请已上架或已停售后拒绝任何绑定变更。
func (g *ListingEvidenceGate) BindEvidence(listingID, kind, evidenceID string, version int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return ErrUnknownListing
	}
	if record.State == ListingListed || record.State == ListingSuspended {
		return ErrListingLocked
	}

	key := evidenceKey{Kind: kind, EvidenceID: evidenceID, Version: version}
	evidence, ok := g.evidence[key]
	if !ok {
		return ErrEvidenceUnknown
	}

	// 写入的是该版本的快照值；证据版本之后只增不改，这里也不会再被回写。
	record.Bindings[kind] = evidence.binding
	return nil
}

// EvaluateEligibility 只依据该申请自己的绑定快照校验三类证据在 now 时刻的有效性。
// 全部满足时待审申请转为已上架；任一缺失、过期或已撤销则停在待审并逐条返回原因。
// 已停售申请不会因校验或新版本登记自行恢复。
func (g *ListingEvidenceGate) EvaluateEligibility(listingID string, now int64) (Eligibility, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return Eligibility{}, ErrUnknownListing
	}

	missing, blocked := g.collectBlockReasons(record, now)
	if len(blocked) > 0 {
		return Eligibility{Eligible: false, Missing: missing, Blocked: blocked}, nil
	}

	if record.State == ListingPending {
		record.State = ListingListed
	}
	return Eligibility{Eligible: true, Missing: []string{}, Blocked: []string{}}, nil
}

// SuspendListing 手工停售一张申请，停售原因留存供运营复核；停售单向且不可自动恢复。
func (g *ListingEvidenceGate) SuspendListing(listingID, reason string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return ErrUnknownListing
	}
	record.State = ListingSuspended
	if reason != "" {
		record.SuspendReason = reason
	} else if record.SuspendReason == "" {
		record.SuspendReason = "manually suspended"
	}
	return nil
}

// ExpireEvidence 宣告一份证据版本失效（撤销），并立即停售所有绑定该确切版本的已上架申请。
// 停售在同一把锁内同步完成，不等待下一次校验；已停售申请保持停售，不自动恢复。
func (g *ListingEvidenceGate) ExpireEvidence(kind, evidenceID string, version int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := evidenceKey{Kind: kind, EvidenceID: evidenceID, Version: version}
	evidence, ok := g.evidence[key]
	if !ok {
		return ErrEvidenceUnknown
	}
	if evidence.revoked {
		return ErrEvidenceRevoked
	}
	evidence.revoked = true

	reason := fmt.Sprintf("evidence revoked: kind=%s evidenceID=%s version=%d", kind, evidenceID, version)
	for _, listingID := range g.order {
		record := g.listings[listingID]
		binding, bound := record.Bindings[kind]
		if !bound {
			continue
		}
		if binding.EvidenceID != evidenceID || binding.Version != version {
			continue
		}
		if record.State == ListingListed {
			record.State = ListingSuspended
			record.SuspendReason = reason
		}
	}
	return nil
}

// Relist 处理重新上架请求。重新上架必须另建申请并绑定当时有效的证据，
// 因此对已停售申请只返回 ErrNewListingRequired，绝不复用旧申请或旧绑定。
func (g *ListingEvidenceGate) Relist(listingID string) (Listing, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return Listing{}, ErrUnknownListing
	}
	if record.State == ListingSuspended {
		return Listing{}, ErrNewListingRequired
	}
	return g.toListing(record), nil
}

// ExplainBlock 逐条返回当前时刻阻塞上架的原因，不改变任何状态。
func (g *ListingEvidenceGate) ExplainBlock(listingID string, now int64) []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return nil
	}
	_, reasons := g.collectBlockReasons(record, now)
	if len(reasons) == 0 {
		return []string{}
	}
	return append([]string(nil), reasons...)
}

// ListBlocked 按申请提交顺序返回全部处于停售状态的申请单号。
func (g *ListingEvidenceGate) ListBlocked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	blocked := make([]string, 0)
	for _, listingID := range g.order {
		if g.listings[listingID].State == ListingSuspended {
			blocked = append(blocked, listingID)
		}
	}
	return blocked
}

// EvidenceSnapshot 返回某张申请私有绑定快照的副本；后续登记新版本不影响该快照。
func (g *ListingEvidenceGate) EvidenceSnapshot(listingID string) (map[string]EvidenceBinding, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return nil, ErrUnknownListing
	}
	snapshot := make(map[string]EvidenceBinding, len(record.Bindings))
	for kind, binding := range record.Bindings {
		snapshot[kind] = binding
	}
	return snapshot, nil
}

// ListingState 返回上架申请当前状态。
func (g *ListingEvidenceGate) ListingState(listingID string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return "", ErrUnknownListing
	}
	return record.State, nil
}

// SuspensionReason 返回申请停售原因，供运营复核失效下架证据链。
func (g *ListingEvidenceGate) SuspensionReason(listingID string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.listings[listingID]
	if !ok {
		return "", ErrUnknownListing
	}
	return record.SuspendReason, nil
}

// collectBlockReasons 依据申请自己的绑定快照逐类检查。
// 这里只用快照里钉住的 (kind, evidenceID, version) 回查该确切版本的撤销标记，
// 绝不解析登记表中的最新版本；调用方必须持有 g.mu。
func (g *ListingEvidenceGate) collectBlockReasons(record *listingRecord, now int64) (missing []string, reasons []string) {
	for _, kind := range evidenceKinds {
		binding, bound := record.Bindings[kind]
		if !bound {
			missing = append(missing, kind)
			reasons = append(reasons, fmt.Sprintf(
				"kind=%s missing: listing %s has no bound %s evidence version",
				kind, record.ListingID, kind))
			continue
		}

		evidence, ok := g.evidence[evidenceKey{
			Kind:       binding.Kind,
			EvidenceID: binding.EvidenceID,
			Version:    binding.Version,
		}]
		if !ok {
			reasons = append(reasons, fmt.Sprintf(
				"kind=%s blocked: bound evidence %s version=%d is not registered",
				kind, binding.EvidenceID, binding.Version))
			continue
		}
		if evidence.revoked {
			reasons = append(reasons, fmt.Sprintf(
				"kind=%s blocked: evidence %s version=%d is revoked (bound by listing %s)",
				kind, binding.EvidenceID, binding.Version, record.ListingID))
			continue
		}
		if now > binding.ValidUntil {
			reasons = append(reasons, fmt.Sprintf(
				"kind=%s blocked: evidence %s version=%d expired at now=%d (validUntil=%d)",
				kind, binding.EvidenceID, binding.Version, now, binding.ValidUntil))
		}
	}

	if record.State == ListingSuspended {
		reason := record.SuspendReason
		if reason == "" {
			reason = "listing suspended"
		}
		reasons = append(reasons, fmt.Sprintf(
			"listing=%s state=suspended: %s", record.ListingID, reason))
	}
	return missing, reasons
}

// toListing 在持锁状态下导出申请值，并复制绑定 map 以免调用方改写台账。
func (g *ListingEvidenceGate) toListing(record *listingRecord) Listing {
	bindings := make(map[string]EvidenceBinding, len(record.Bindings))
	for kind, binding := range record.Bindings {
		bindings[kind] = binding
	}
	return Listing{
		ListingID: record.ListingID,
		ProductID: record.ProductID,
		State:     record.State,
		Evidence:  bindings,
	}
}
