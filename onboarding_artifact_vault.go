package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
}

// OnboardingArtifactVault stores qualification artifacts and reveal grants.
type OnboardingArtifactVault struct {
}

// NewOnboardingArtifactVault builds an empty vault with the default policy.
func NewOnboardingArtifactVault() *OnboardingArtifactVault {
	return &OnboardingArtifactVault{}
}

// SetRetentionPolicy replaces the retention window of each conclusion.
func (v *OnboardingArtifactVault) SetRetentionPolicy(policy RetentionPolicy) error {
	return errNotImplemented
}

// Policy returns the current retention policy.
func (v *OnboardingArtifactVault) Policy() RetentionPolicy {
	return RetentionPolicy{}
}

// Ingest stores one artifact and keeps its raw value behind a handle.
func (v *OnboardingArtifactVault) Ingest(req IngestRequest) (Artifact, error) {
	return Artifact{}, errNotImplemented
}

// ArtifactMeta returns the metadata of one artifact without its raw value.
func (v *OnboardingArtifactVault) ArtifactMeta(artifactID string) (Artifact, error) {
	return Artifact{}, errNotImplemented
}

// MaskedView returns the masked value of one artifact.
func (v *OnboardingArtifactVault) MaskedView(artifactID string) (string, error) {
	return "", errNotImplemented
}

// Handle returns the vault handle of one artifact.
func (v *OnboardingArtifactVault) Handle(artifactID string) (string, error) {
	return "", errNotImplemented
}

// IssueRevealGrant issues one one-time reveal permission.
func (v *OnboardingArtifactVault) IssueRevealGrant(artifactID, purpose, applicant string, expiresAt int64) (RevealGrant, error) {
	return RevealGrant{}, errNotImplemented
}

// Grant returns one reveal grant by identifier.
func (v *OnboardingArtifactVault) Grant(grantID string) (RevealGrant, bool) {
	return RevealGrant{}, false
}

// Reveal returns the raw value when the grant is valid and unused.
func (v *OnboardingArtifactVault) Reveal(grantID, applicant string, at int64) (string, error) {
	return "", errNotImplemented
}

// RevokeGrant revokes one reveal grant.
func (v *OnboardingArtifactVault) RevokeGrant(grantID string) error {
	return errNotImplemented
}

// RetentionState returns the retention view of one artifact.
func (v *OnboardingArtifactVault) RetentionState(artifactID string) (RetentionState, error) {
	return RetentionState{}, errNotImplemented
}

// PurgeExpired destroys raw values whose retention window has passed.
func (v *OnboardingArtifactVault) PurgeExpired(now int64) int {
	return 0
}

// RevealLog lists reveal audit entries of one artifact.
func (v *OnboardingArtifactVault) RevealLog(artifactID string) []RevealRecord {
	return nil
}

// Snapshot returns a deep copy of the whole vault.
func (v *OnboardingArtifactVault) Snapshot() (VaultSnapshot, error) {
	return VaultSnapshot{}, errNotImplemented
}

// Restore replaces the vault with one snapshot.
func (v *OnboardingArtifactVault) Restore(snapshot VaultSnapshot) error {
	return errNotImplemented
}
