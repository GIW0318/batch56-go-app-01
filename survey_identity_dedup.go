package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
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

type surveyState struct {
	spec       SurveySpec
	bindings   map[string]map[string]string
	keyPrimary map[string]string
	tokenUsed  map[string]string
}

// SurveyIdentityDedupIndex owns survey declarations, identity bindings and the
// pending merge area for duplicate submissions.
type SurveyIdentityDedupIndex struct {
	mu          sync.Mutex
	surveys     map[string]*surveyState
	submissions map[string]*Submission
	order       []string
	seq         int64
	revisions   map[string][]string
}

// NewSurveyIdentityDedupIndex builds an empty dedup index.
func NewSurveyIdentityDedupIndex() *SurveyIdentityDedupIndex {
	return &SurveyIdentityDedupIndex{
		surveys:     make(map[string]*surveyState),
		submissions: make(map[string]*Submission),
		revisions:   make(map[string][]string),
	}
}

// DeclareSurvey registers a survey and the identity fields of its identity key.
func (x *SurveyIdentityDedupIndex) DeclareSurvey(surveyID string, anonymous bool, identityFields []string) (SurveySpec, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	if surveyID == "" {
		return SurveySpec{}, ErrInvalidSurvey
	}
	if _, exists := x.surveys[surveyID]; exists {
		return SurveySpec{}, ErrSurveyExists
	}

	fields, err := validateIdentityFields(anonymous, identityFields)
	if err != nil {
		return SurveySpec{}, err
	}

	spec := SurveySpec{
		SurveyID:       surveyID,
		Anonymous:      anonymous,
		IdentityFields: fields,
	}
	x.surveys[surveyID] = &surveyState{
		spec:       spec,
		bindings:   make(map[string]map[string]string),
		keyPrimary: make(map[string]string),
		tokenUsed:  make(map[string]string),
	}
	return cloneSurveySpec(spec), nil
}

// Survey returns a declared survey.
func (x *SurveyIdentityDedupIndex) Survey(surveyID string) (SurveySpec, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()

	state, ok := x.surveys[surveyID]
	if !ok {
		return SurveySpec{}, false
	}
	return cloneSurveySpec(state.spec), true
}

// BindIdentity binds one account's identity values for a survey.
func (x *SurveyIdentityDedupIndex) BindIdentity(surveyID, accountID string, values map[string]string) (string, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	state, ok := x.surveys[surveyID]
	if !ok {
		return "", ErrSurveyNotFound
	}
	if state.spec.Anonymous {
		return "", ErrAnonymousIdentity
	}

	fields := make([]IdentityField, 0, len(state.spec.IdentityFields))
	bound := make(map[string]string, len(state.spec.IdentityFields))
	for _, name := range state.spec.IdentityFields {
		value, present := values[name]
		if !present || value == "" {
			return "", ErrIncompleteIdentity
		}
		fields = append(fields, IdentityField{Name: name, Value: value})
		bound[name] = value
	}

	key := buildIdentityKey(fields)
	state.bindings[accountID] = bound
	return key, nil
}

// Submit accepts one answer record and routes duplicates to the pending area.
func (x *SurveyIdentityDedupIndex) Submit(submissionID, surveyID, accountID, token string, answers map[string]string) (Submission, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	state, ok := x.surveys[surveyID]
	if !ok {
		return Submission{}, ErrSurveyNotFound
	}
	if _, exists := x.submissions[submissionID]; exists {
		return Submission{}, ErrSubmissionExists
	}

	submission := &Submission{
		SubmissionID: submissionID,
		SurveyID:     surveyID,
		AccountID:    accountID,
		Token:        token,
		Answers:      cloneStringMap(answers),
	}

	if state.spec.Anonymous {
		if token == "" {
			return Submission{}, ErrInvalidSubmission
		}
		if _, used := state.tokenUsed[token]; used {
			return Submission{}, ErrDuplicateToken
		}
		submission.Status = StatusValid
		state.tokenUsed[token] = submissionID
	} else {
		bound, ok := state.bindings[accountID]
		if !ok {
			return Submission{}, ErrIdentityNotBound
		}

		fields := make([]IdentityField, 0, len(state.spec.IdentityFields))
		for _, name := range state.spec.IdentityFields {
			fields = append(fields, IdentityField{Name: name, Value: bound[name]})
		}
		key := buildIdentityKey(fields)
		submission.IdentityKey = key
		submission.IdentityValues = fields

		if primaryID, isPrimary := state.keyPrimary[key]; isPrimary {
			submission.Status = StatusPending
			submission.OriginalID = primaryID
		} else {
			submission.Status = StatusValid
			state.keyPrimary[key] = submissionID
		}
	}

	x.seq++
	submission.Seq = x.seq
	x.submissions[submissionID] = submission
	x.order = append(x.order, submissionID)
	return cloneSubmission(submission), nil
}

// DetectDuplicate reports the primary submission of a duplicate.
func (x *SurveyIdentityDedupIndex) DetectDuplicate(submissionID string) (DuplicateRecord, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	submission, ok := x.submissions[submissionID]
	if !ok {
		return DuplicateRecord{}, ErrSubmissionNotFound
	}
	if submission.Status == StatusValid {
		return DuplicateRecord{}, ErrNotDuplicate
	}
	return DuplicateRecord{
		SubmissionID: submission.SubmissionID,
		SurveyID:     submission.SurveyID,
		OriginalID:   submission.OriginalID,
		IdentityKey:  submission.IdentityKey,
	}, nil
}

// MergePending previews the field changes a pending submission carries.
func (x *SurveyIdentityDedupIndex) MergePending(submissionID string) (MergePreview, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	pending, ok := x.submissions[submissionID]
	if !ok {
		return MergePreview{}, ErrSubmissionNotFound
	}
	if pending.Status != StatusPending {
		return MergePreview{}, ErrPendingNotOpen
	}
	original, ok := x.submissions[pending.OriginalID]
	if !ok {
		return MergePreview{}, ErrSubmissionNotFound
	}

	return MergePreview{
		PendingID:  pending.SubmissionID,
		OriginalID: original.SubmissionID,
		Changes:    diffAnswers(original.Answers, pending.Answers),
	}, nil
}

// AdoptRevision turns a pending submission into a new revision of its original.
func (x *SurveyIdentityDedupIndex) AdoptRevision(submissionID string) (Submission, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	pending, ok := x.submissions[submissionID]
	if !ok {
		return Submission{}, ErrSubmissionNotFound
	}
	if pending.Status != StatusPending {
		return Submission{}, ErrPendingNotOpen
	}
	if _, ok := x.submissions[pending.OriginalID]; !ok {
		return Submission{}, ErrSubmissionNotFound
	}

	primaryID := pending.OriginalID
	revision := len(x.revisions[primaryID]) + 1
	x.revisions[primaryID] = append(x.revisions[primaryID], pending.SubmissionID)

	pending.Status = StatusAdopted
	pending.Revision = revision
	return cloneSubmission(pending), nil
}

// DiscardPending closes a pending submission without adopting it.
func (x *SurveyIdentityDedupIndex) DiscardPending(submissionID string) (Submission, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	pending, ok := x.submissions[submissionID]
	if !ok {
		return Submission{}, ErrSubmissionNotFound
	}
	if pending.Status != StatusPending {
		return Submission{}, ErrPendingNotOpen
	}

	pending.Status = StatusDiscarded
	return cloneSubmission(pending), nil
}

// ListDuplicates lists the open pending submissions of one survey.
func (x *SurveyIdentityDedupIndex) ListDuplicates(surveyID string) []Submission {
	x.mu.Lock()
	defer x.mu.Unlock()

	result := make([]Submission, 0)
	for _, id := range x.order {
		submission := x.submissions[id]
		if submission.SurveyID == surveyID && submission.Status == StatusPending {
			result = append(result, cloneSubmission(submission))
		}
	}
	return result
}

// Revisions lists the adopted revisions of one primary submission.
func (x *SurveyIdentityDedupIndex) Revisions(submissionID string) []Submission {
	x.mu.Lock()
	defer x.mu.Unlock()

	result := make([]Submission, 0)
	for _, revisionID := range x.revisions[submissionID] {
		if revision, ok := x.submissions[revisionID]; ok {
			result = append(result, cloneSubmission(revision))
		}
	}
	return result
}

// ExplainIdentity explains the identity fields behind one submission.
func (x *SurveyIdentityDedupIndex) ExplainIdentity(submissionID string) (IdentityExplanation, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	submission, ok := x.submissions[submissionID]
	if !ok {
		return IdentityExplanation{}, ErrSubmissionNotFound
	}

	return IdentityExplanation{
		SubmissionID: submission.SubmissionID,
		AccountID:    submission.AccountID,
		Key:          submission.IdentityKey,
		Fields:       append([]IdentityField(nil), submission.IdentityValues...),
		Primary:      submission.Status == StatusValid,
	}, nil
}

// CountUnique counts the primary submissions that enter statistics.
func (x *SurveyIdentityDedupIndex) CountUnique(surveyID string) int {
	x.mu.Lock()
	defer x.mu.Unlock()

	count := 0
	for _, id := range x.order {
		submission := x.submissions[id]
		if submission.SurveyID == surveyID && submission.Status == StatusValid {
			count++
		}
	}
	return count
}

// SubmissionAt returns one submission record.
func (x *SurveyIdentityDedupIndex) SubmissionAt(submissionID string) (Submission, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()

	submission, ok := x.submissions[submissionID]
	if !ok {
		return Submission{}, false
	}
	return cloneSubmission(submission), true
}

func validateIdentityFields(anonymous bool, fields []string) ([]string, error) {
	if anonymous {
		if len(fields) != 0 {
			return nil, ErrInvalidSurvey
		}
		return []string{}, nil
	}
	if len(fields) == 0 {
		return nil, ErrInvalidSurvey
	}

	seen := make(map[string]struct{}, len(fields))
	normalized := make([]string, 0, len(fields))
	for _, name := range fields {
		if name == "" {
			return nil, ErrInvalidSurvey
		}
		if _, duplicated := seen[name]; duplicated {
			return nil, ErrInvalidSurvey
		}
		seen[name] = struct{}{}
		normalized = append(normalized, name)
	}
	return normalized, nil
}

func buildIdentityKey(fields []IdentityField) string {
	var builder strings.Builder
	for index, field := range fields {
		if index > 0 {
			builder.WriteByte('|')
		}
		builder.WriteString(field.Name)
		builder.WriteByte('=')
		builder.WriteString(field.Value)
	}
	return builder.String()
}

func diffAnswers(original, pending map[string]string) []FieldChange {
	fieldSet := make(map[string]struct{})
	for field := range original {
		fieldSet[field] = struct{}{}
	}
	for field := range pending {
		fieldSet[field] = struct{}{}
	}

	fields := make([]string, 0, len(fieldSet))
	for field := range fieldSet {
		fields = append(fields, field)
	}
	sort.Strings(fields)

	changes := make([]FieldChange, 0)
	for _, field := range fields {
		originalValue := original[field]
		pendingValue := pending[field]
		if originalValue != pendingValue {
			changes = append(changes, FieldChange{
				Field:    field,
				Original: originalValue,
				Pending:  pendingValue,
			})
		}
	}
	return changes
}

func cloneSurveySpec(spec SurveySpec) SurveySpec {
	cloned := spec
	if spec.IdentityFields != nil {
		cloned.IdentityFields = append([]string(nil), spec.IdentityFields...)
	}
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneSubmission(submission *Submission) Submission {
	cloned := *submission
	cloned.Answers = cloneStringMap(submission.Answers)
	if submission.IdentityValues != nil {
		cloned.IdentityValues = append([]IdentityField(nil), submission.IdentityValues...)
	}
	return cloned
}
