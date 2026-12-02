package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSurvey      = errors.New("invalid survey declaration")
	ErrSurveyExists       = errors.New("survey already declared")
	ErrSurveyNotFound     = errors.New("survey not found")
	ErrIdentityNotBound   = errors.New("identity not bound for account")
	ErrIncompleteIdentity = errors.New("identity fields incomplete")
	ErrInvalidSubmission  = errors.New("invalid submission")
	ErrSubmissionExists   = errors.New("submission already exists")
	ErrSubmissionNotFound = errors.New("submission not found")
	ErrDuplicateToken     = errors.New("anonymous submission token already used")
	ErrPendingNotOpen     = errors.New("duplicate submission is not open")
	ErrNotDuplicate       = errors.New("submission is not a duplicate")
	ErrAnonymousIdentity  = errors.New("anonymous survey does not accept identity")
)

const (
	StatusValid     = "valid"
	StatusPending   = "pending"
	StatusAdopted   = "adopted"
	StatusDiscarded = "discarded"
)

// IdentityField is one declared identity field and its bound value.
type IdentityField struct {
	Name  string
	Value string
}

// SurveySpec is the declaration of one survey and its identity key shape.
type SurveySpec struct {
	SurveyID       string
	Anonymous      bool
	IdentityFields []string
}

// Submission is one answer record, either a primary submission, a pending
// duplicate, or an adopted revision.
type Submission struct {
	SubmissionID   string
	SurveyID       string
	AccountID      string
	Token          string
	IdentityKey    string
	IdentityValues []IdentityField
	Status         string
	Revision       int
	OriginalID     string
	Answers        map[string]string
	Seq            int64
}

// DuplicateRecord points a duplicate submission at its primary submission.
type DuplicateRecord struct {
	SubmissionID string
	SurveyID     string
	OriginalID   string
	IdentityKey  string
}

// FieldChange is one field level difference between an original and a pending
// submission.
type FieldChange struct {
	Field    string
	Original string
	Pending  string
}

// MergePreview lists the field changes a pending submission would introduce.
type MergePreview struct {
	PendingID  string
	OriginalID string
	Changes    []FieldChange
}

// IdentityExplanation describes how a submission identity was formed.
type IdentityExplanation struct {
	SubmissionID string
	AccountID    string
	Key          string
	Fields       []IdentityField
	Primary      bool
}

// SurveyIdentityDedupIndex owns survey declarations, identity bindings and the
// pending merge area for duplicate submissions.
type SurveyIdentityDedupIndex struct {
	mu sync.Mutex
}

// NewSurveyIdentityDedupIndex builds an empty dedup index.
func NewSurveyIdentityDedupIndex() *SurveyIdentityDedupIndex {
	return &SurveyIdentityDedupIndex{}
}

// DeclareSurvey registers a survey and the identity fields of its identity key.
func (x *SurveyIdentityDedupIndex) DeclareSurvey(surveyID string, anonymous bool, identityFields []string) (SurveySpec, error) {
	return SurveySpec{}, errNotImplemented
}

// Survey returns a declared survey.
func (x *SurveyIdentityDedupIndex) Survey(surveyID string) (SurveySpec, bool) {
	return SurveySpec{}, false
}

// BindIdentity binds one account's identity values for a survey.
func (x *SurveyIdentityDedupIndex) BindIdentity(surveyID, accountID string, values map[string]string) (string, error) {
	return "", errNotImplemented
}

// Submit accepts one answer record and routes duplicates to the pending area.
func (x *SurveyIdentityDedupIndex) Submit(submissionID, surveyID, accountID, token string, answers map[string]string) (Submission, error) {
	return Submission{}, errNotImplemented
}

// DetectDuplicate reports the primary submission of a duplicate.
func (x *SurveyIdentityDedupIndex) DetectDuplicate(submissionID string) (DuplicateRecord, error) {
	return DuplicateRecord{}, errNotImplemented
}

// MergePending previews the field changes a pending submission carries.
func (x *SurveyIdentityDedupIndex) MergePending(submissionID string) (MergePreview, error) {
	return MergePreview{}, errNotImplemented
}

// AdoptRevision turns a pending submission into a new revision of its original.
func (x *SurveyIdentityDedupIndex) AdoptRevision(submissionID string) (Submission, error) {
	return Submission{}, errNotImplemented
}

// DiscardPending closes a pending submission without adopting it.
func (x *SurveyIdentityDedupIndex) DiscardPending(submissionID string) (Submission, error) {
	return Submission{}, errNotImplemented
}

// ListDuplicates lists the open pending submissions of one survey.
func (x *SurveyIdentityDedupIndex) ListDuplicates(surveyID string) []Submission {
	return nil
}

// Revisions lists the adopted revisions of one primary submission.
func (x *SurveyIdentityDedupIndex) Revisions(submissionID string) []Submission {
	return nil
}

// ExplainIdentity explains the identity fields behind one submission.
func (x *SurveyIdentityDedupIndex) ExplainIdentity(submissionID string) (IdentityExplanation, error) {
	return IdentityExplanation{}, errNotImplemented
}

// CountUnique counts the primary submissions that enter statistics.
func (x *SurveyIdentityDedupIndex) CountUnique(surveyID string) int {
	return 0
}

// SubmissionAt returns one submission record.
func (x *SurveyIdentityDedupIndex) SubmissionAt(submissionID string) (Submission, bool) {
	return Submission{}, false
}
