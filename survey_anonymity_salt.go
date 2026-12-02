package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRingOptions  = errors.New("invalid salt ring options")
	ErrEmptyVersion        = errors.New("survey version must not be empty")
	ErrVersionExists       = errors.New("survey version already published")
	ErrUnknownVersion      = errors.New("unknown survey version")
	ErrEmptyRespondent     = errors.New("respondent reference must not be empty")
	ErrEmptyAnswers        = errors.New("answers must not be empty")
	ErrDuplicateBucket     = errors.New("submission already accepted under this bucket")
	ErrEmptyIdentityBuffer = errors.New("identity buffer must not be empty")
	ErrInvalidCollision    = errors.New("invalid collision record")
)

// Salt states of one questionnaire version.
const (
	SaltActive   = "active"
	SaltRotating = "rotating"
	SaltRetired  = "retired"
)

// RingOptions configures the salt ring.
type RingOptions struct {
	// BucketHexLen is the number of hexadecimal characters kept from the
	// salted digest. Values below 8 and above 32 are rejected.
	BucketHexLen int
}

// SaltVersion is the externally visible state of one questionnaire salt.
// The salt material itself is never exposed.
type SaltVersion struct {
	Version    string
	Generation int64
	Rotations  int64
	State      string
}

// Submission is one accepted anonymous answer set. It deliberately carries
// no respondent identifier; only the salted bucket is retained.
type Submission struct {
	ID      string
	Version string
	Bucket  string
	Answers map[string]string
	Seq     int64
}

// AnonymizedRow is one line of the anonymized export.
type AnonymizedRow struct {
	Seq     int64
	Version string
	Bucket  string
	Answers map[string]string
}

// BucketExplanation reports how a bucket was derived without offering any
// path back to the respondent.
type BucketExplanation struct {
	Version    string
	Bucket     string
	Generation int64
	SaltState  string
}

// CollisionRecord registers a mistaken deduplication inside one version.
type CollisionRecord struct {
	ID      string
	Version string
	Bucket  string
	Note    string
	Seq     int64
}

// SurveyAnonymitySaltRing stores anonymous submissions and the rotating salt
// generations used to derive their buckets.
type SurveyAnonymitySaltRing struct {
	opts RingOptions
}

// NewSaltRing builds an empty salt ring.
func NewSaltRing(opts RingOptions) (*SurveyAnonymitySaltRing, error) {
	return nil, errNotImplemented
}

// PublishVersion opens a new questionnaire version with its first salt.
func (r *SurveyAnonymitySaltRing) PublishVersion(version string) (SaltVersion, error) {
	return SaltVersion{}, errNotImplemented
}

// RotateSalt replaces the salt of one version and retires the previous one.
func (r *SurveyAnonymitySaltRing) RotateSalt(version string) (SaltVersion, error) {
	return SaltVersion{}, errNotImplemented
}

// SubmitAnonymous accepts one answer set and stores only its bucket.
func (r *SurveyAnonymitySaltRing) SubmitAnonymous(version, respondent string, answers map[string]string) (Submission, error) {
	return Submission{}, errNotImplemented
}

// DeriveBucket recomputes the salted bucket for a respondent.
func (r *SurveyAnonymitySaltRing) DeriveBucket(version, respondent string) (string, error) {
	return "", errNotImplemented
}

// CheckDuplicate reports whether the respondent already submitted to a version.
func (r *SurveyAnonymitySaltRing) CheckDuplicate(version, respondent string) (bool, error) {
	return false, errNotImplemented
}

// ExplainBucket returns the bucket and salt generation for a respondent.
func (r *SurveyAnonymitySaltRing) ExplainBucket(version, respondent string) (BucketExplanation, error) {
	return BucketExplanation{}, errNotImplemented
}

// ExportAnonymized returns the answer rows of one version.
func (r *SurveyAnonymitySaltRing) ExportAnonymized(version string) ([]AnonymizedRow, error) {
	return nil, errNotImplemented
}

// PurgeIdentity overwrites the caller supplied identity buffer in place.
func (r *SurveyAnonymitySaltRing) PurgeIdentity(buf []byte) error {
	return errNotImplemented
}

// RegisterCollision records a deduplication mistake for one bucket.
func (r *SurveyAnonymitySaltRing) RegisterCollision(version, bucket, note string) (CollisionRecord, error) {
	return CollisionRecord{}, errNotImplemented
}

// Collisions lists the registered collisions of one version.
func (r *SurveyAnonymitySaltRing) Collisions(version string) ([]CollisionRecord, error) {
	return nil, errNotImplemented
}

// ListSaltVersions reports every known version in publish order.
func (r *SurveyAnonymitySaltRing) ListSaltVersions() []SaltVersion {
	return nil
}

// SubmissionCount returns the number of accepted submissions of one version.
func (r *SurveyAnonymitySaltRing) SubmissionCount(version string) (int, error) {
	return 0, errNotImplemented
}
