package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidNaturalKey  = errors.New("invalid natural key")
	ErrInvalidRequired    = errors.New("invalid required material set")
	ErrDossierNotFound    = errors.New("dossier not found")
	ErrInvalidMaterial    = errors.New("invalid material")
	ErrDossierNotReady    = errors.New("dossier is not ready for review")
	ErrConflictNotFound   = errors.New("material conflict not found")
	ErrConflictResolved   = errors.New("material conflict already resolved")
	ErrConflictUnresolved = errors.New("dossier still has unresolved material conflicts")
	ErrDossierState       = errors.New("dossier state does not allow the operation")
	ErrBadSnapshot        = errors.New("malformed dossier snapshot")
)

// Dossier states.
const (
	DossierCollecting = "collecting"
	DossierReady      = "ready"
	DossierInReview   = "in_review"
	DossierApproved   = "approved"
	DossierRejected   = "rejected"
)

// Conflict states.
const (
	ConflictPending  = "pending"
	ConflictResolved = "resolved"
)

// Material is one material item identified by material type plus content digest.
type Material struct {
	MaterialID  string
	Type        string
	Digest      string
	Sources     []string
	Selected    bool
	ConflictRef string
}

// Conflict keeps the competing digests of one material type until the applicant decides.
type Conflict struct {
	ConflictID     string
	Type           string
	Digests        []string
	State          string
	SelectedDigest string
}

// Dossier is one onboarding file for a natural key.
type Dossier struct {
	DossierID     string
	NaturalKey    string
	State         string
	Version       int
	Required      []string
	ConflictCount int
}

// OnboardingIntakeAssembler merges multi-channel material submissions into one dossier.
type OnboardingIntakeAssembler struct {
}

// NewOnboardingIntakeAssembler builds an empty intake assembler.
func NewOnboardingIntakeAssembler() *OnboardingIntakeAssembler {
	return &OnboardingIntakeAssembler{}
}

// OpenDossier opens or returns the single dossier of one natural key.
func (a *OnboardingIntakeAssembler) OpenDossier(naturalKey string, required []string) (Dossier, error) {
	return Dossier{}, errNotImplemented
}

// SubmitMaterial records one material item from one channel.
func (a *OnboardingIntakeAssembler) SubmitMaterial(dossierID, materialType, digest, source string) (Material, error) {
	return Material{}, errNotImplemented
}

// ResolveConflict selects the digest kept for one material type.
func (a *OnboardingIntakeAssembler) ResolveConflict(dossierID, materialType, selectedDigest string) (Conflict, error) {
	return Conflict{}, errNotImplemented
}

// SealDossier marks a complete dossier as ready for review.
func (a *OnboardingIntakeAssembler) SealDossier(dossierID string) (Dossier, error) {
	return Dossier{}, errNotImplemented
}

// SubmitForReview freezes the current version and moves the dossier into review.
func (a *OnboardingIntakeAssembler) SubmitForReview(dossierID string) (Dossier, error) {
	return Dossier{}, errNotImplemented
}

// AddSupplement parks a new material into the supplement package of a dossier in review.
func (a *OnboardingIntakeAssembler) AddSupplement(dossierID, materialType, digest, source string) (Material, error) {
	return Material{}, errNotImplemented
}

// DossierState returns a copy of one dossier.
func (a *OnboardingIntakeAssembler) DossierState(dossierID string) (Dossier, error) {
	return Dossier{}, errNotImplemented
}

// Materials returns the material set of the current dossier version.
func (a *OnboardingIntakeAssembler) Materials(dossierID string) []Material {
	return nil
}

// Conflicts lists the material conflicts of one dossier.
func (a *OnboardingIntakeAssembler) Conflicts(dossierID string) []Conflict {
	return nil
}

// Snapshot exports all dossiers, materials, conflicts and supplements.
func (a *OnboardingIntakeAssembler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the assembler state with an exported snapshot.
func (a *OnboardingIntakeAssembler) Restore(data []byte) error {
	return errNotImplemented
}
