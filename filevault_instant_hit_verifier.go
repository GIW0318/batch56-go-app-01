package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidObject     = errors.New("invalid stored object")
	ErrObjectExists      = errors.New("stored object already exists")
	ErrObjectNotFound    = errors.New("stored object not found")
	ErrObjectQuarantined = errors.New("stored object is quarantined or unreadable")
	ErrInvalidRequest    = errors.New("invalid instant request")
	ErrRequestNotFound   = errors.New("instant request not found")
	ErrNoCandidate       = errors.New("instant request has no candidate object")
	ErrNotVerified       = errors.New("instant request has not passed strong verification")
	ErrCollisionFound    = errors.New("strong digests do not match the candidate object")
	ErrNoCollision       = errors.New("instant request has no recorded collision")
	ErrRequestState      = errors.New("instant request is in an incompatible state")
	ErrRateLimited       = errors.New("instant request rate limit reached for the account")
)

// Instant request states.
const (
	StateProbing   = "probing"
	StateCandidate = "candidate"
	StateVerified  = "verified"
	StateHit       = "hit"
	StateCollision = "collision"
	StateFallback  = "fallback"
	StateRejected  = "rejected"
)

// Upload session states.
const (
	StateUploading = "uploading"
)

// StoredObject is one existing object in the vault.
type StoredObject struct {
	ObjectID     string
	Size         int64
	WeakDigest   string
	StrongDigest string
	Quarantined  bool
	Unreadable   bool
	References   int
}

// InstantRequest is one instant-upload request.
type InstantRequest struct {
	RequestKey   string
	AccountID    string
	Size         int64
	WeakDigest   string
	StrongDigest string
	State        string
	CandidateID  string
	Reason       string
}

// Collision records a weak-digest match whose strong digest differs.
type Collision struct {
	RequestKey          string
	CandidateID         string
	RequestStrongDigest string
	ObjectStrongDigest  string
}

// LogicalReference is one new logical reference created by a confirmed hit.
type LogicalReference struct {
	RefID      string
	RequestKey string
	AccountID  string
	ObjectID   string
}

// UploadSession is the ordinary upload session a collision falls back to.
type UploadSession struct {
	SessionID  string
	RequestKey string
	AccountID  string
	State      string
}

// FilevaultInstantHitVerifier turns weak-digest probes into verified instant
// hits, records collisions and keeps logical references unique per request.
type FilevaultInstantHitVerifier struct {
}

// NewFilevaultInstantHitVerifier creates a verifier with a per-account
// request limit.
func NewFilevaultInstantHitVerifier(maxRequestsPerAccount int) *FilevaultInstantHitVerifier {
	return &FilevaultInstantHitVerifier{}
}

// RegisterObject registers one existing object that may serve instant hits.
func (f *FilevaultInstantHitVerifier) RegisterObject(objectID string, size int64, weakDigest, strongDigest string) error {
	return errNotImplemented
}

// ProbeInstant probes existing objects by size and weak digest.
func (f *FilevaultInstantHitVerifier) ProbeInstant(requestKey, accountID string, size int64, weakDigest, strongDigest string) (InstantRequest, error) {
	return InstantRequest{}, errNotImplemented
}

// VerifyStrong compares the request strong digest with its candidate object.
func (f *FilevaultInstantHitVerifier) VerifyStrong(requestKey string) (bool, error) {
	return false, errNotImplemented
}

// CommitHit creates the logical reference of a verified hit.
func (f *FilevaultInstantHitVerifier) CommitHit(requestKey string) (LogicalReference, error) {
	return LogicalReference{}, errNotImplemented
}

// RecordCollision records the weak-match strong-mismatch collision of a
// request.
func (f *FilevaultInstantHitVerifier) RecordCollision(requestKey string) (Collision, error) {
	return Collision{}, errNotImplemented
}

// FallbackUpload hands a collision or a candidate miss to ordinary upload.
func (f *FilevaultInstantHitVerifier) FallbackUpload(requestKey string) (UploadSession, error) {
	return UploadSession{}, errNotImplemented
}

// ListProbes lists all instant requests in creation order.
func (f *FilevaultInstantHitVerifier) ListProbes() []InstantRequest {
	return nil
}

// GetReference returns the logical reference created for a request key.
func (f *FilevaultInstantHitVerifier) GetReference(requestKey string) (LogicalReference, bool) {
	return LogicalReference{}, false
}

// RejectUnreadable marks one existing object as quarantined and unreadable.
func (f *FilevaultInstantHitVerifier) RejectUnreadable(objectID string) error {
	return errNotImplemented
}

// ReleaseQuarantine clears the quarantine flags of one existing object.
func (f *FilevaultInstantHitVerifier) ReleaseQuarantine(objectID string) error {
	return errNotImplemented
}

// ReferenceCount returns how many logical references point at one object.
func (f *FilevaultInstantHitVerifier) ReferenceCount(objectID string) (int, error) {
	return 0, errNotImplemented
}
