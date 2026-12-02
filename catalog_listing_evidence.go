package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// ListingEvidenceGate 维护证据版本与上架资格。
type ListingEvidenceGate struct {
	mu sync.Mutex
}

// NewListingEvidenceGate 建立一个空的上架资格台账。
func NewListingEvidenceGate() *ListingEvidenceGate {
	return &ListingEvidenceGate{}
}

// RegisterEvidence 登记一份不可改写的证据版本。
func (g *ListingEvidenceGate) RegisterEvidence(kind, evidenceID string, version int, validUntil int64) error {
	return errNotImplemented
}

// SubmitListing 创建一张上架申请。
func (g *ListingEvidenceGate) SubmitListing(listingID, productID string) (Listing, error) {
	return Listing{}, errNotImplemented
}

// BindEvidence 把某类证据的指定版本绑定到上架申请。
func (g *ListingEvidenceGate) BindEvidence(listingID, kind, evidenceID string, version int) error {
	return errNotImplemented
}

// EvaluateEligibility 校验三类证据并决定是否允许上架。
func (g *ListingEvidenceGate) EvaluateEligibility(listingID string, now int64) (Eligibility, error) {
	return Eligibility{}, errNotImplemented
}

// SuspendListing 手工停售一张已上架申请。
func (g *ListingEvidenceGate) SuspendListing(listingID, reason string) error {
	return errNotImplemented
}

// ExpireEvidence 登记证据失效并立即停售绑定它的商品。
func (g *ListingEvidenceGate) ExpireEvidence(kind, evidenceID string, version int) error {
	return errNotImplemented
}

// Relist 申请重新上架，要求新建申请。
func (g *ListingEvidenceGate) Relist(listingID string) (Listing, error) {
	return Listing{}, errNotImplemented
}

// ExplainBlock 返回当前阻塞上架的证据原因。
func (g *ListingEvidenceGate) ExplainBlock(listingID string, now int64) []string {
	return nil
}

// ListBlocked 列出全部被停售的商品申请。
func (g *ListingEvidenceGate) ListBlocked() []string {
	return nil
}

// EvidenceSnapshot 返回某张申请绑定的证据快照。
func (g *ListingEvidenceGate) EvidenceSnapshot(listingID string) (map[string]EvidenceBinding, error) {
	return nil, errNotImplemented
}

// ListingState 返回上架申请当前状态。
func (g *ListingEvidenceGate) ListingState(listingID string) (string, error) {
	return "", errNotImplemented
}
