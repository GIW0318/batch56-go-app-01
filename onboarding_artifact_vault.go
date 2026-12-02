package task

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrInvalidArtifactID = errors.New("invalid artifact id")
	ErrInvalidApplicant  = errors.New("invalid applicant")
	ErrInvalidKind       = errors.New("invalid artifact kind")
	ErrInvalidLevel      = errors.New("invalid sensitivity level")
	ErrInvalidConclusion = errors.New("invalid review conclusion")
	ErrInvalidTime       = errors.New("invalid timestamp")
	ErrInvalidRaw        = errors.New("invalid raw value")
	ErrInvalidMask       = errors.New("invalid masked value")
	ErrInvalidPolicy     = errors.New("invalid retention policy")
	ErrInvalidPurpose    = errors.New("invalid reveal purpose")
	ErrInvalidGrant      = errors.New("invalid reveal grant")
	ErrArtifactExists    = errors.New("artifact already ingested")
	ErrArtifactNotFound  = errors.New("artifact not found")
	ErrGrantNotFound     = errors.New("reveal grant not found")
	ErrGrantUsed         = errors.New("reveal grant already used")
	ErrGrantRevoked      = errors.New("reveal grant revoked")
	ErrGrantExpired      = errors.New("reveal grant expired")
	ErrGrantApplicant    = errors.New("reveal grant belongs to another applicant")
	ErrRawDestroyed      = errors.New("raw value destroyed")
	ErrBadSnapshot       = errors.New("malformed vault snapshot")
)

// Review conclusions.
const (
	ConclusionApproved = "approved"
	ConclusionRejected = "rejected"
	ConclusionPending  = "pending"
)

// Sensitivity levels.
const (
	LevelLow    = 1
	LevelMedium = 2
	LevelHigh   = 3
)

// Default retention windows, expressed in the same time unit as IngestRequest.At.
const (
	DefaultApprovedRetention int64 = 90 * 86400
	DefaultRejectedRetention int64 = 30 * 86400
	DefaultPendingRetention  int64 = 15 * 86400
)

// RetentionPolicy holds the retention window of each conclusion.
type RetentionPolicy struct {
	Approved int64
	Rejected int64
	Pending  int64
}

// IngestRequest describes one artifact upload.
type IngestRequest struct {
	ArtifactID string
	Applicant  string
	Kind       string
	Level      int
	Conclusion string
	Raw        string
	Masked     string
	At         int64
}

// Artifact is the metadata of one stored qualification artifact.
type Artifact struct {
	ArtifactID  string
	Applicant   string
	Kind        string
	Level       int
	Conclusion  string
	Masked      string
	Digest      string
	Handle      string
	IngestedAt  int64
	RetainUntil int64
	Version     int
	RawPresent  bool
}

// RevealGrant is one one-time permission to reveal a raw value.
type RevealGrant struct {
	GrantID    string
	ArtifactID string
	Purpose    string
	Applicant  string
	ExpiresAt  int64
	Used       bool
	Revoked    bool
}

// RevealRecord is one appended reveal audit entry.
type RevealRecord struct {
	GrantID    string
	ArtifactID string
	Purpose    string
	Applicant  string
	At         int64
	Version    int
}

// RetentionState is the retention view of one artifact.
type RetentionState struct {
	ArtifactID  string
	Conclusion  string
	RetainUntil int64
	RawPresent  bool
	Masked      string
	Digest      string
}

// VaultSnapshot is the recoverable state of the vault.
type VaultSnapshot struct {
	Artifacts   []Artifact
	Grants      []RevealGrant
	Reveals     []RevealRecord
	Policy      RetentionPolicy
	NextGrantID int64

	// secrets is the sealed raw-value compartment keyed by opaque handle.
	// It travels with an in-process snapshot so Restore reconstructs the vault
	// exactly; it is never exposed through any read method.
	secrets map[string]string
}

// artifactRecord keeps the public metadata together with the retention
// window that was fixed when the artifact was ingested.
type artifactRecord struct {
	meta   Artifact
	window int64
}

// OnboardingArtifactVault stores qualification artifacts and reveal grants.
//
// The raw value of every artifact lives only in secrets, keyed by the opaque
// handle carried by Artifact. All state is guarded by mu so that grant
// consumption is an atomic check-and-set and concurrent reveals of the same
// grant succeed at most once.
type OnboardingArtifactVault struct {
	mu            sync.Mutex
	policy        RetentionPolicy
	artifacts     map[string]*artifactRecord
	grants        map[string]*RevealGrant
	grantOrder    []string
	revealLog     map[string][]RevealRecord
	secrets       map[string]string
	nextGrantSeq  int64
	nextHandleSeq int64
}

// NewOnboardingArtifactVault builds an empty vault with the default policy.
func NewOnboardingArtifactVault() *OnboardingArtifactVault {
	return &OnboardingArtifactVault{
		policy: RetentionPolicy{
			Approved: DefaultApprovedRetention,
			Rejected: DefaultRejectedRetention,
			Pending:  DefaultPendingRetention,
		},
		artifacts: make(map[string]*artifactRecord),
		grants:    make(map[string]*RevealGrant),
		revealLog: make(map[string][]RevealRecord),
		secrets:   make(map[string]string),
	}
}

// Policy returns the current retention policy.
func (v *OnboardingArtifactVault) Policy() RetentionPolicy {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.policy
}

// SetRetentionPolicy replaces the retention window of each conclusion.
//
// A policy is accepted only when every window is positive and the rejected
// window is strictly shorter than the approved one. The validated policy only
// applies to artifacts ingested afterwards; existing RetainUntil values are
// fixed at ingestion.
func (v *OnboardingArtifactVault) SetRetentionPolicy(policy RetentionPolicy) error {
	if !validPolicy(policy) {
		return ErrInvalidPolicy
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.policy = policy
	return nil
}

func validPolicy(policy RetentionPolicy) bool {
	return policy.Approved > 0 &&
		policy.Rejected > 0 &&
		policy.Pending > 0 &&
		policy.Rejected < policy.Approved
}

func validConclusion(conclusion string) bool {
	switch conclusion {
	case ConclusionApproved, ConclusionRejected, ConclusionPending:
		return true
	default:
		return false
	}
}

// digestValue returns the deterministic integrity digest of a raw value.
func digestValue(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// newHandle mints an opaque, non-guessable vault handle. The handle never
// equals the raw value and is the only key used to reach the secret store.
func (v *OnboardingArtifactVault) newHandle() string {
	for {
		v.nextHandleSeq++
		var suffix string
		var buf [16]byte
		if _, err := rand.Read(buf[:]); err == nil {
			suffix = hex.EncodeToString(buf[:])
		} else {
			sum := sha256.Sum256([]byte(fmt.Sprintf("onboarding-handle-%d", v.nextHandleSeq)))
			suffix = hex.EncodeToString(sum[:])
		}
		handle := fmt.Sprintf("hnd-%08d-%s", v.nextHandleSeq, suffix)
		if _, exists := v.secrets[handle]; !exists {
			return handle
		}
	}
}

// Ingest stores one artifact and keeps its raw value behind a handle.
func (v *OnboardingArtifactVault) Ingest(req IngestRequest) (Artifact, error) {
	if strings.TrimSpace(req.ArtifactID) == "" {
		return Artifact{}, ErrInvalidArtifactID
	}
	if strings.TrimSpace(req.Applicant) == "" {
		return Artifact{}, ErrInvalidApplicant
	}
	if strings.TrimSpace(req.Kind) == "" {
		return Artifact{}, ErrInvalidKind
	}
	if req.Level < LevelLow || req.Level > LevelHigh {
		return Artifact{}, ErrInvalidLevel
	}
	if !validConclusion(req.Conclusion) {
		return Artifact{}, ErrInvalidConclusion
	}
	if strings.TrimSpace(req.Raw) == "" {
		return Artifact{}, ErrInvalidRaw
	}
	if strings.TrimSpace(req.Masked) == "" {
		return Artifact{}, ErrInvalidMask
	}
	if req.At <= 0 {
		return Artifact{}, ErrInvalidTime
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if _, exists := v.artifacts[req.ArtifactID]; exists {
		return Artifact{}, ErrArtifactExists
	}

	window := retentionWindow(v.policy, req.Conclusion)
	handle := v.newHandle()
	meta := Artifact{
		ArtifactID:  req.ArtifactID,
		Applicant:   req.Applicant,
		Kind:        req.Kind,
		Level:       req.Level,
		Conclusion:  req.Conclusion,
		Masked:      req.Masked,
		Digest:      digestValue(req.Raw),
		Handle:      handle,
		IngestedAt:  req.At,
		RetainUntil: req.At + window,
		Version:     1,
		RawPresent:  true,
	}

	v.artifacts[meta.ArtifactID] = &artifactRecord{meta: meta, window: window}
	v.secrets[handle] = req.Raw
	return meta, nil
}

func retentionWindow(policy RetentionPolicy, conclusion string) int64 {
	switch conclusion {
	case ConclusionApproved:
		return policy.Approved
	case ConclusionRejected:
		return policy.Rejected
	case ConclusionPending:
		return policy.Pending
	default:
		return 0
	}
}

// ArtifactMeta returns the metadata of one artifact without its raw value.
func (v *OnboardingArtifactVault) ArtifactMeta(artifactID string) (Artifact, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	record, ok := v.artifacts[artifactID]
	if !ok {
		return Artifact{}, ErrArtifactNotFound
	}
	return record.meta, nil
}

// MaskedView returns the masked value of one artifact.
func (v *OnboardingArtifactVault) MaskedView(artifactID string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	record, ok := v.artifacts[artifactID]
	if !ok {
		return "", ErrArtifactNotFound
	}
	return record.meta.Masked, nil
}

// Handle returns the vault handle of one artifact.
func (v *OnboardingArtifactVault) Handle(artifactID string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	record, ok := v.artifacts[artifactID]
	if !ok {
		return "", ErrArtifactNotFound
	}
	return record.meta.Handle, nil
}

// IssueRevealGrant issues one one-time reveal permission.
//
// The grant is bound to the artifact, purpose, applicant and an absolute
// expiry moment. Grant identifiers are assigned in issuance order.
func (v *OnboardingArtifactVault) IssueRevealGrant(artifactID, purpose, applicant string, expiresAt int64) (RevealGrant, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, ok := v.artifacts[artifactID]
	if !ok {
		return RevealGrant{}, ErrArtifactNotFound
	}
	if strings.TrimSpace(purpose) == "" {
		return RevealGrant{}, ErrInvalidPurpose
	}
	if strings.TrimSpace(applicant) == "" {
		return RevealGrant{}, ErrInvalidApplicant
	}
	if expiresAt <= 0 {
		return RevealGrant{}, ErrInvalidGrant
	}

	grantID := v.nextGrantID()
	grant := RevealGrant{
		GrantID:    grantID,
		ArtifactID: artifactID,
		Purpose:    purpose,
		Applicant:  applicant,
		ExpiresAt:  expiresAt,
	}
	v.grants[grantID] = &grant
	v.grantOrder = append(v.grantOrder, grantID)
	return grant, nil
}

// nextGrantID assigns the next ordered grant identifier, skipping any
// identifier that already exists after a restore with an ahead sequence.
func (v *OnboardingArtifactVault) nextGrantID() string {
	for {
		v.nextGrantSeq++
		grantID := fmt.Sprintf("grant-%d", v.nextGrantSeq)
		if _, exists := v.grants[grantID]; !exists {
			return grantID
		}
	}
}

// Grant returns one reveal grant by identifier.
func (v *OnboardingArtifactVault) Grant(grantID string) (RevealGrant, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	grant, ok := v.grants[grantID]
	if !ok {
		return RevealGrant{}, false
	}
	return *grant, true
}

// Reveal returns the raw value when the grant is valid and unused.
//
// All checks and the one-time consumption happen under the same lock, so a
// grant can be consumed by exactly one concurrent caller. Every rejection
// leaves the grant state untouched. A successful reveal marks the grant used
// and appends one independent reveal record without changing the artifact
// version.
func (v *OnboardingArtifactVault) Reveal(grantID, applicant string, at int64) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	grant, ok := v.grants[grantID]
	if !ok {
		return "", ErrGrantNotFound
	}
	if grant.Used {
		return "", ErrGrantUsed
	}
	if grant.Revoked {
		return "", ErrGrantRevoked
	}
	if applicant != grant.Applicant {
		return "", ErrGrantApplicant
	}
	if at >= grant.ExpiresAt {
		return "", ErrGrantExpired
	}

	record, ok := v.artifacts[grant.ArtifactID]
	if !ok {
		return "", ErrArtifactNotFound
	}
	if !record.meta.RawPresent {
		return "", ErrRawDestroyed
	}
	raw, ok := v.secrets[record.meta.Handle]
	if !ok {
		return "", ErrRawDestroyed
	}

	grant.Used = true
	v.revealLog[grant.ArtifactID] = append(v.revealLog[grant.ArtifactID], RevealRecord{
		GrantID:    grant.GrantID,
		ArtifactID: grant.ArtifactID,
		Purpose:    grant.Purpose,
		Applicant:  grant.Applicant,
		At:         at,
		Version:    record.meta.Version,
	})
	return raw, nil
}

// RevokeGrant revokes one reveal grant. Repeating the call for an existing
// grant is idempotent; an unknown identifier returns ErrGrantNotFound.
func (v *OnboardingArtifactVault) RevokeGrant(grantID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	grant, ok := v.grants[grantID]
	if !ok {
		return ErrGrantNotFound
	}
	grant.Revoked = true
	return nil
}

// RetentionState returns the retention view of one artifact.
func (v *OnboardingArtifactVault) RetentionState(artifactID string) (RetentionState, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	record, ok := v.artifacts[artifactID]
	if !ok {
		return RetentionState{}, ErrArtifactNotFound
	}
	meta := record.meta
	return RetentionState{
		ArtifactID:  meta.ArtifactID,
		Conclusion:  meta.Conclusion,
		RetainUntil: meta.RetainUntil,
		RawPresent:  meta.RawPresent,
		Masked:      meta.Masked,
		Digest:      meta.Digest,
	}, nil
}

// PurgeExpired destroys raw values whose fixed retention threshold has been
// reached by the sweep time now.
//
// Each artifact carries the retention window chosen at ingestion; the sweep
// compares now against that fixed window, so a later SetRetentionPolicy call
// never changes the fate of already ingested materials. Only the sealed raw
// compartment is removed: mask, digest, handle and the reveal log remain
// queryable. A raw already destroyed is skipped, which makes repeated sweeps at
// the same moment report zero. The returned count is the number of raw
// compartments destroyed by this call.
func (v *OnboardingArtifactVault) PurgeExpired(now int64) int {
	v.mu.Lock()
	defer v.mu.Unlock()

	purged := 0
	for _, record := range v.artifacts {
		if !record.meta.RawPresent {
			continue
		}
		if now < record.window {
			continue
		}
		delete(v.secrets, record.meta.Handle)
		record.meta.RawPresent = false
		purged++
	}
	return purged
}

// RevealLog lists reveal audit entries of one artifact, oldest first.
func (v *OnboardingArtifactVault) RevealLog(artifactID string) []RevealRecord {
	v.mu.Lock()
	defer v.mu.Unlock()
	logs := v.revealLog[artifactID]
	out := make([]RevealRecord, len(logs))
	copy(out, logs)
	return out
}

// Snapshot returns a deep copy of the whole vault.
func (v *OnboardingArtifactVault) Snapshot() (VaultSnapshot, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	snapshot := VaultSnapshot{
		Policy:      v.policy,
		NextGrantID: v.nextGrantSeq,
		Artifacts:   make([]Artifact, 0, len(v.artifacts)),
		Grants:      make([]RevealGrant, 0, len(v.grants)),
		Reveals:     make([]RevealRecord, 0),
		secrets:     make(map[string]string, len(v.secrets)),
	}

	for _, record := range v.artifacts {
		snapshot.Artifacts = append(snapshot.Artifacts, record.meta)
	}
	for _, grantID := range v.grantOrder {
		grant := v.grants[grantID]
		snapshot.Grants = append(snapshot.Grants, *grant)
	}
	for _, logs := range v.revealLog {
		snapshot.Reveals = append(snapshot.Reveals, logs...)
	}
	for handle, raw := range v.secrets {
		snapshot.secrets[handle] = raw
	}
	return snapshot, nil
}

// Restore replaces the vault with one snapshot.
//
// The snapshot is fully validated and copied before the live state is swapped,
// so a malformed snapshot leaves the current vault untouched (all-or-nothing).
func (v *OnboardingArtifactVault) Restore(snapshot VaultSnapshot) error {
	if err := validateSnapshot(snapshot); err != nil {
		return err
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	artifacts := make(map[string]*artifactRecord, len(snapshot.Artifacts))
	for i := range snapshot.Artifacts {
		meta := snapshot.Artifacts[i]
		window := meta.RetainUntil - meta.IngestedAt
		artifacts[meta.ArtifactID] = &artifactRecord{meta: meta, window: window}
	}

	grants := make(map[string]*RevealGrant, len(snapshot.Grants))
	order := make([]string, 0, len(snapshot.Grants))
	for i := range snapshot.Grants {
		grant := snapshot.Grants[i]
		copied := grant
		grants[grant.GrantID] = &copied
		order = append(order, grant.GrantID)
	}

	revealLog := make(map[string][]RevealRecord)
	for _, record := range snapshot.Reveals {
		revealLog[record.ArtifactID] = append(revealLog[record.ArtifactID], record)
	}

	secrets := make(map[string]string, len(snapshot.secrets))
	for handle, raw := range snapshot.secrets {
		secrets[handle] = raw
	}

	v.artifacts = artifacts
	v.grants = grants
	v.grantOrder = order
	v.revealLog = revealLog
	v.secrets = secrets
	v.policy = snapshot.Policy
	v.nextGrantSeq = snapshot.NextGrantID
	return nil
}

// validateSnapshot checks the internal consistency of a snapshot without
// touching the receiver.
func validateSnapshot(snapshot VaultSnapshot) error {
	if !validPolicy(snapshot.Policy) {
		return ErrBadSnapshot
	}

	artifactIDs := make(map[string]struct{}, len(snapshot.Artifacts))
	for i := range snapshot.Artifacts {
		meta := snapshot.Artifacts[i]
		if strings.TrimSpace(meta.ArtifactID) == "" {
			return ErrBadSnapshot
		}
		if _, dup := artifactIDs[meta.ArtifactID]; dup {
			return ErrBadSnapshot
		}
		artifactIDs[meta.ArtifactID] = struct{}{}
		if meta.Level < LevelLow || meta.Level > LevelHigh || !validConclusion(meta.Conclusion) {
			return ErrBadSnapshot
		}
		if meta.IngestedAt <= 0 || meta.RetainUntil < meta.IngestedAt {
			return ErrBadSnapshot
		}
		if meta.Version < 1 || meta.Handle == "" || meta.Digest == "" || meta.Masked == "" {
			return ErrBadSnapshot
		}
	}

	grantIDs := make(map[string]struct{}, len(snapshot.Grants))
	for i := range snapshot.Grants {
		grant := snapshot.Grants[i]
		if strings.TrimSpace(grant.GrantID) == "" {
			return ErrBadSnapshot
		}
		if _, dup := grantIDs[grant.GrantID]; dup {
			return ErrBadSnapshot
		}
		grantIDs[grant.GrantID] = struct{}{}
		if _, ok := artifactIDs[grant.ArtifactID]; !ok {
			return ErrBadSnapshot
		}
		if strings.TrimSpace(grant.Purpose) == "" || strings.TrimSpace(grant.Applicant) == "" {
			return ErrBadSnapshot
		}
		if grant.ExpiresAt <= 0 {
			return ErrBadSnapshot
		}
	}

	for _, record := range snapshot.Reveals {
		if _, ok := artifactIDs[record.ArtifactID]; !ok {
			return ErrBadSnapshot
		}
		if record.Version < 1 || record.At <= 0 {
			return ErrBadSnapshot
		}
	}

	for handle := range snapshot.secrets {
		if strings.TrimSpace(handle) == "" {
			return ErrBadSnapshot
		}
	}
	return nil
}
