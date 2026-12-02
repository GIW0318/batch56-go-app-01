package task

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
)

var (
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

// Salt states of one questionnaire salt generation.
const (
	SaltActive   = "active"
	SaltRotating = "rotating"
	SaltRetired  = "retired"
)

const (
	minBucketHexLen = 8
	maxBucketHexLen = 32

	// bucketDomain separates this ring's digest usage from other hash uses.
	bucketDomain = "gsb/batch56-go-app-survey-06:survey-anonymity-salt:v1"

	// saltMaterialBytes is the size of the random material of one salt generation.
	saltMaterialBytes = 32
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

// saltGeneration is one salt generation of a questionnaire version. The
// material is process-local secret state and is never serialized or exported.
type saltGeneration struct {
	number   int64
	material []byte
	state    string
}

// storedSubmission is the only record kept per accepted answer set. It
// contains no respondent reference; the bucket is the sole pseudonymous key.
type storedSubmission struct {
	id      string
	seq     int64
	version string
	bucket  string
	answers map[string]string
}

// versionRing holds all state of one published questionnaire version.
type versionRing struct {
	name         string
	currentGen   int64
	rotations    int64
	nextSeq      int64
	current      *saltGeneration
	submissions  []*storedSubmission
	bucketToSeq  map[string]int64
	collisions   []CollisionRecord
	collisionSeq int64
}

// SurveyAnonymitySaltRing stores anonymous submissions and the rotating salt
// generations used to derive their buckets. Every read-modify-write path is
// serialized by mu so check-then-insert deduplication and salt rotation are
// atomic: a submission is bound to exactly one active generation and can be
// accepted at most once.
type SurveyAnonymitySaltRing struct {
	mu       sync.Mutex
	opts     RingOptions
	versions map[string]*versionRing
	order    []string
}

// NewSaltRing builds an empty salt ring.
func NewSaltRing(opts RingOptions) (*SurveyAnonymitySaltRing, error) {
	if opts.BucketHexLen < minBucketHexLen || opts.BucketHexLen > maxBucketHexLen {
		return nil, ErrInvalidRingOptions
	}
	return &SurveyAnonymitySaltRing{
		opts:     opts,
		versions: make(map[string]*versionRing),
	}, nil
}

// PublishVersion opens a new questionnaire version with its first salt
// generation: generation 1, zero rotations, state active.
func (r *SurveyAnonymitySaltRing) PublishVersion(version string) (SaltVersion, error) {
	if version == "" {
		return SaltVersion{}, ErrEmptyVersion
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.versions[version]; exists {
		return SaltVersion{}, ErrVersionExists
	}

	material, err := newSaltMaterial()
	if err != nil {
		return SaltVersion{}, fmt.Errorf("generate initial salt for version %q: %w", version, err)
	}

	vr := &versionRing{
		name:        version,
		currentGen:  1,
		nextSeq:     1,
		current:     &saltGeneration{number: 1, material: material, state: SaltActive},
		bucketToSeq: make(map[string]int64),
	}
	r.versions[version] = vr
	r.order = append(r.order, version)

	return vr.snapshot(), nil
}

// RotateSalt advances one version to the next salt generation. The previous
// generation is marked retired and the new one active inside the same
// critical section, so the switch is atomic and no submission can observe a
// half-rotated salt. Already accepted records keep their buckets and export
// rows untouched.
func (r *SurveyAnonymitySaltRing) RotateSalt(version string) (SaltVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, ok := r.versions[version]
	if !ok {
		return SaltVersion{}, ErrUnknownVersion
	}

	material, err := newSaltMaterial()
	if err != nil {
		return SaltVersion{}, fmt.Errorf("generate rotated salt for version %q: %w", version, err)
	}

	if vr.current != nil {
		vr.current.state = SaltRetired
	}
	vr.rotations++
	vr.currentGen++
	vr.current = &saltGeneration{
		number:   vr.currentGen,
		material: material,
		state:    SaltActive,
	}

	return vr.snapshot(), nil
}

// SubmitAnonymous accepts one answer set and stores only its bucket, answers
// and acceptance sequence. The respondent reference is used solely on the
// call stack to derive the bucket and is never retained.
func (r *SurveyAnonymitySaltRing) SubmitAnonymous(version, respondent string, answers map[string]string) (Submission, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return Submission{}, err
	}
	if respondent == "" {
		return Submission{}, ErrEmptyRespondent
	}
	if len(answers) == 0 {
		return Submission{}, ErrEmptyAnswers
	}

	bucket := r.deriveBucketLocked(vr, respondent)
	if seq, exists := vr.bucketToSeq[bucket]; exists {
		original := vr.submissions[seq-1]
		return original.toSubmission(), fmt.Errorf("%w: bucket %s was already accepted as record %s",
			ErrDuplicateBucket, bucket, original.id)
	}

	record := &storedSubmission{
		id:      fmt.Sprintf("%s/sub-%06d", version, vr.nextSeq),
		seq:     vr.nextSeq,
		version: version,
		bucket:  bucket,
		answers: cloneAnswers(answers),
	}
	vr.nextSeq++
	vr.submissions = append(vr.submissions, record)
	vr.bucketToSeq[record.bucket] = record.seq

	return record.toSubmission(), nil
}

// DeriveBucket recomputes the salted bucket for a respondent using the
// version's currently active salt generation.
func (r *SurveyAnonymitySaltRing) DeriveBucket(version, respondent string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return "", err
	}
	if respondent == "" {
		return "", ErrEmptyRespondent
	}
	return r.deriveBucketLocked(vr, respondent), nil
}

// CheckDuplicate reports whether the bucket derived with the active salt
// generation already has an accepted submission in this version.
func (r *SurveyAnonymitySaltRing) CheckDuplicate(version, respondent string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return false, err
	}
	if respondent == "" {
		return false, ErrEmptyRespondent
	}

	bucket := r.deriveBucketLocked(vr, respondent)
	_, exists := vr.bucketToSeq[bucket]
	return exists, nil
}

// ExplainBucket returns the bucket and active salt generation for a
// respondent without exposing salt material or any respondent mapping.
func (r *SurveyAnonymitySaltRing) ExplainBucket(version, respondent string) (BucketExplanation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return BucketExplanation{}, err
	}
	if respondent == "" {
		return BucketExplanation{}, ErrEmptyRespondent
	}

	return BucketExplanation{
		Version:    version,
		Bucket:     r.deriveBucketLocked(vr, respondent),
		Generation: vr.currentGen,
		SaltState:  vr.current.state,
	}, nil
}

// ExportAnonymized returns all answer rows of one version in acceptance
// sequence order. Each row and its answer map are independent copies.
func (r *SurveyAnonymitySaltRing) ExportAnonymized(version string) ([]AnonymizedRow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return nil, err
	}

	rows := make([]AnonymizedRow, 0, len(vr.submissions))
	for _, record := range vr.submissions {
		rows = append(rows, AnonymizedRow{
			Seq:     record.seq,
			Version: record.version,
			Bucket:  record.bucket,
			Answers: cloneAnswers(record.answers),
		})
	}
	return rows, nil
}

// PurgeIdentity overwrites the caller supplied identity buffer in place.
// A nil or empty buffer is rejected with ErrEmptyIdentityBuffer.
func (r *SurveyAnonymitySaltRing) PurgeIdentity(buf []byte) error {
	if len(buf) == 0 {
		return ErrEmptyIdentityBuffer
	}
	for i := range buf {
		buf[i] = 0
	}
	return nil
}

// RegisterCollision records a false deduplication for one version and bucket.
// Only the explanatory note is stored; no respondent reference is accepted
// or retained.
func (r *SurveyAnonymitySaltRing) RegisterCollision(version, bucket, note string) (CollisionRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return CollisionRecord{}, err
	}
	if bucket == "" || note == "" {
		return CollisionRecord{}, ErrInvalidCollision
	}

	vr.collisionSeq++
	record := CollisionRecord{
		ID:      fmt.Sprintf("%s/col-%06d", version, vr.collisionSeq),
		Version: version,
		Bucket:  bucket,
		Note:    note,
		Seq:     vr.collisionSeq,
	}
	vr.collisions = append(vr.collisions, record)
	return record, nil
}

// Collisions lists the registered collisions of one version in registration
// order.
func (r *SurveyAnonymitySaltRing) Collisions(version string) ([]CollisionRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return nil, err
	}

	records := make([]CollisionRecord, len(vr.collisions))
	copy(records, vr.collisions)
	return records, nil
}

// ListSaltVersions reports every known version in publish order.
func (r *SurveyAnonymitySaltRing) ListSaltVersions() []SaltVersion {
	r.mu.Lock()
	defer r.mu.Unlock()

	versions := make([]SaltVersion, 0, len(r.order))
	for _, name := range r.order {
		versions = append(versions, r.versions[name].snapshot())
	}
	return versions
}

// SubmissionCount returns the number of accepted submissions of one version.
func (r *SurveyAnonymitySaltRing) SubmissionCount(version string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	vr, err := r.versionLocked(version)
	if err != nil {
		return 0, err
	}
	return len(vr.submissions), nil
}

// versionLocked resolves a published version. The caller must hold r.mu.
func (r *SurveyAnonymitySaltRing) versionLocked(version string) (*versionRing, error) {
	vr, ok := r.versions[version]
	if !ok {
		return nil, ErrUnknownVersion
	}
	return vr, nil
}

// deriveBucketLocked computes version + "/" + the configured number of
// hexadecimal characters of the domain-separated, generation-salted digest
// of the respondent reference. The caller must hold r.mu. The respondent
// string is only read here and is never stored.
func (r *SurveyAnonymitySaltRing) deriveBucketLocked(vr *versionRing, respondent string) string {
	digest := sha256.New()
	digest.Write([]byte(bucketDomain))
	digest.Write([]byte{0})
	digest.Write([]byte(vr.name))
	digest.Write([]byte{0})
	digest.Write(vr.current.material)
	digest.Write([]byte{0})
	digest.Write([]byte(respondent))

	encoded := hex.EncodeToString(digest.Sum(nil))
	return vr.name + "/" + encoded[:r.opts.BucketHexLen]
}

func newSaltMaterial() ([]byte, error) {
	material := make([]byte, saltMaterialBytes)
	if _, err := rand.Read(material); err != nil {
		return nil, err
	}
	return material, nil
}

func (vr *versionRing) snapshot() SaltVersion {
	state := SaltActive
	if vr.current != nil {
		state = vr.current.state
	}
	return SaltVersion{
		Version:    vr.name,
		Generation: vr.currentGen,
		Rotations:  vr.rotations,
		State:      state,
	}
}

func (record *storedSubmission) toSubmission() Submission {
	return Submission{
		ID:      record.id,
		Version: record.version,
		Bucket:  record.bucket,
		Seq:     record.seq,
		Answers: cloneAnswers(record.answers),
	}
}

func cloneAnswers(answers map[string]string) map[string]string {
	cloned := make(map[string]string, len(answers))
	for key, value := range answers {
		cloned[key] = value
	}
	return cloned
}
