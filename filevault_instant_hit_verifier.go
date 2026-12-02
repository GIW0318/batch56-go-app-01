package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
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
	mu sync.Mutex

	maxRequestsPerAccount int

	objects     map[string]*StoredObject
	objectOrder []string

	requests     map[string]*InstantRequest
	requestOrder []string
	accountCount map[string]int

	collisions map[string]Collision
	sessions   map[string]UploadSession
	references map[string]LogicalReference

	nextReferenceID int
	nextSessionID   int
}

// NewFilevaultInstantHitVerifier creates a verifier with a per-account
// request limit. A non-positive limit means no limit.
func NewFilevaultInstantHitVerifier(maxRequestsPerAccount int) *FilevaultInstantHitVerifier {
	return &FilevaultInstantHitVerifier{
		maxRequestsPerAccount: maxRequestsPerAccount,
		objects:               make(map[string]*StoredObject),
		requests:              make(map[string]*InstantRequest),
		accountCount:          make(map[string]int),
		collisions:            make(map[string]Collision),
		sessions:              make(map[string]UploadSession),
		references:            make(map[string]LogicalReference),
	}
}

// RegisterObject registers one existing object that may serve instant hits.
func (f *FilevaultInstantHitVerifier) RegisterObject(objectID string, size int64, weakDigest, strongDigest string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if objectID == "" || size <= 0 || weakDigest == "" || strongDigest == "" {
		return ErrInvalidObject
	}
	if _, exists := f.objects[objectID]; exists {
		return ErrObjectExists
	}

	f.objects[objectID] = &StoredObject{
		ObjectID:     objectID,
		Size:         size,
		WeakDigest:   weakDigest,
		StrongDigest: strongDigest,
	}
	f.objectOrder = append(f.objectOrder, objectID)
	return nil
}

// ProbeInstant probes existing objects by size and weak digest.
func (f *FilevaultInstantHitVerifier) ProbeInstant(requestKey, accountID string, size int64, weakDigest, strongDigest string) (InstantRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	// A request key identifies one request for its whole lifetime. Replays
	// return the original snapshot and never re-evaluate new parameters.
	if existing, ok := f.requests[requestKey]; ok {
		return *existing, nil
	}

	if requestKey == "" || accountID == "" || size <= 0 || weakDigest == "" || strongDigest == "" {
		return InstantRequest{}, ErrInvalidRequest
	}
	if f.maxRequestsPerAccount > 0 && f.accountCount[accountID] >= f.maxRequestsPerAccount {
		return InstantRequest{}, ErrRateLimited
	}

	var (
		candidateID string
		blockedID   string
	)
	for _, objectID := range f.objectOrder {
		object := f.objects[objectID]
		if object.Size != size || object.WeakDigest != weakDigest {
			continue
		}
		if object.Quarantined || object.Unreadable {
			if blockedID == "" {
				blockedID = objectID
			}
			continue
		}
		candidateID = objectID
		break
	}

	request := InstantRequest{
		RequestKey:   requestKey,
		AccountID:    accountID,
		Size:         size,
		WeakDigest:   weakDigest,
		StrongDigest: strongDigest,
	}
	if candidateID != "" {
		request.State = StateCandidate
		request.CandidateID = candidateID
	} else if blockedID != "" {
		// Quarantined/unreadable objects are not candidates. A probe that only
		// matches such an object is rejected instead of falling through to an
		// upload that could reuse inaccessible content.
		request.State = StateRejected
		request.Reason = "candidate object is quarantined or unreadable"
		return request, ErrObjectQuarantined
	} else {
		request.State = StateFallback
		request.Reason = "no candidate object"
	}

	f.requests[requestKey] = &request
	f.requestOrder = append(f.requestOrder, requestKey)
	f.accountCount[accountID]++
	return request, nil
}

// VerifyStrong compares the request strong digest with its candidate object.
func (f *FilevaultInstantHitVerifier) VerifyStrong(requestKey string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	request, ok := f.requests[requestKey]
	if !ok {
		return false, ErrRequestNotFound
	}

	if _, collided := f.collisions[requestKey]; collided {
		return false, nil
	}

	switch request.State {
	case StateCandidate:
		object, ok := f.objects[request.CandidateID]
		if !ok {
			return false, ErrObjectNotFound
		}
		if object.Quarantined || object.Unreadable {
			request.State = StateRejected
			request.Reason = "candidate object is quarantined or unreadable"
			return false, ErrObjectQuarantined
		}
		if request.StrongDigest == object.StrongDigest {
			request.State = StateVerified
			request.Reason = ""
			return true, nil
		}
		request.State = StateCollision
		request.Reason = "strong digest mismatch"
		f.collisions[requestKey] = Collision{
			RequestKey:          requestKey,
			CandidateID:         request.CandidateID,
			RequestStrongDigest: request.StrongDigest,
			ObjectStrongDigest:  object.StrongDigest,
		}
		return false, nil
	case StateVerified, StateHit:
		return true, nil
	case StateCollision:
		return false, nil
	case StateFallback:
		return false, ErrNoCandidate
	case StateRejected:
		return false, ErrObjectQuarantined
	default:
		return false, ErrRequestState
	}
}

// CommitHit creates the logical reference of a verified hit.
func (f *FilevaultInstantHitVerifier) CommitHit(requestKey string) (LogicalReference, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	request, ok := f.requests[requestKey]
	if !ok {
		return LogicalReference{}, ErrRequestNotFound
	}

	// Committing is idempotent per request key: the first commit creates one
	// reference and all later commits return that same reference.
	if reference, committed := f.references[requestKey]; committed {
		return reference, nil
	}

	if request.CandidateID != "" {
		object, ok := f.objects[request.CandidateID]
		if !ok {
			return LogicalReference{}, ErrObjectNotFound
		}
		if object.Quarantined || object.Unreadable {
			return LogicalReference{}, ErrObjectQuarantined
		}
	}
	if request.State != StateVerified {
		return LogicalReference{}, ErrNotVerified
	}

	object := f.objects[request.CandidateID]
	f.nextReferenceID++
	reference := LogicalReference{
		RefID:      fmt.Sprintf("ref-%d", f.nextReferenceID),
		RequestKey: requestKey,
		AccountID:  request.AccountID,
		ObjectID:   request.CandidateID,
	}
	request.State = StateHit
	request.Reason = ""
	object.References++
	f.references[requestKey] = reference
	return reference, nil
}

// RecordCollision records the weak-match strong-mismatch collision of a
// request.
func (f *FilevaultInstantHitVerifier) RecordCollision(requestKey string) (Collision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.requests[requestKey]; !ok {
		return Collision{}, ErrRequestNotFound
	}
	collision, ok := f.collisions[requestKey]
	if !ok {
		return Collision{}, ErrNoCollision
	}
	return collision, nil
}

// FallbackUpload hands a collision or a candidate miss to ordinary upload.
func (f *FilevaultInstantHitVerifier) FallbackUpload(requestKey string) (UploadSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	request, ok := f.requests[requestKey]
	if !ok {
		return UploadSession{}, ErrRequestNotFound
	}
	if session, exists := f.sessions[requestKey]; exists {
		return session, nil
	}

	switch request.State {
	case StateFallback:
		// A candidate miss already selected the ordinary-upload path.
	case StateCollision:
		// A strong-digest mismatch may only fall back after verification; the
		// collision record remains available for auditing.
		request.State = StateFallback
		request.Reason = "strong digest collision"
	case StateCandidate:
		return UploadSession{}, ErrNotVerified
	case StateVerified, StateHit:
		return UploadSession{}, ErrRequestState
	case StateRejected:
		return UploadSession{}, ErrObjectQuarantined
	default:
		return UploadSession{}, ErrRequestState
	}

	f.nextSessionID++
	session := UploadSession{
		SessionID:  fmt.Sprintf("upload-%d", f.nextSessionID),
		RequestKey: requestKey,
		AccountID:  request.AccountID,
		State:      StateUploading,
	}
	f.sessions[requestKey] = session
	return session, nil
}

// ListProbes lists all instant requests in creation order.
func (f *FilevaultInstantHitVerifier) ListProbes() []InstantRequest {
	f.mu.Lock()
	defer f.mu.Unlock()

	requests := make([]InstantRequest, 0, len(f.requestOrder))
	for _, requestKey := range f.requestOrder {
		requests = append(requests, *f.requests[requestKey])
	}
	return requests
}

// GetReference returns the logical reference created for a request key.
func (f *FilevaultInstantHitVerifier) GetReference(requestKey string) (LogicalReference, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	reference, ok := f.references[requestKey]
	return reference, ok
}

// RejectUnreadable marks one existing object as quarantined and unreadable.
func (f *FilevaultInstantHitVerifier) RejectUnreadable(objectID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	object, ok := f.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	object.Quarantined = true
	object.Unreadable = true
	return nil
}

// ReleaseQuarantine clears the quarantine flags of one existing object.
func (f *FilevaultInstantHitVerifier) ReleaseQuarantine(objectID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	object, ok := f.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	object.Quarantined = false
	object.Unreadable = false
	return nil
}

// ReferenceCount returns how many logical references point at one object.
func (f *FilevaultInstantHitVerifier) ReferenceCount(objectID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	object, ok := f.objects[objectID]
	if !ok {
		return 0, ErrObjectNotFound
	}
	return object.References, nil
}
