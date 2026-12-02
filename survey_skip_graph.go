package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidQuestion   = errors.New("invalid question")
	ErrDuplicateQuestion = errors.New("duplicate question id")
	ErrVersionNotFound   = errors.New("survey version not found")
	ErrVersionPublished  = errors.New("survey version is already published")
	ErrGraphCycle        = errors.New("skip graph contains a cycle")
	ErrDanglingQuestion  = errors.New("skip graph references a missing question")
	ErrEntryNotSet       = errors.New("entry question is not set")
	ErrMissingRequired   = errors.New("required visible question is unanswered")
	ErrUnknownAnswer     = errors.New("answer references an unknown question")
	ErrInvalidResponse   = errors.New("invalid response id")
)

const (
	VersionDraft     = "draft"
	VersionPublished = "published"

	SubmissionAccepted = "accepted"
	SubmissionReturned = "returned"
)

// Question is one node of the skip graph. A question with an empty DependsOn
// is an entry candidate; otherwise it is reachable only when the parent
// question is visible and answered with DependsValue.
type Question struct {
	ID           string
	Text         string
	Required     bool
	DependsOn    string
	DependsValue string
}

// SkipGraph is the dependency graph carried by one survey version.
type SkipGraph struct {
	VersionID string
	Entry     string
	Questions []Question
}

// SurveyVersion is the publication state of one survey version.
type SurveyVersion struct {
	VersionID    string
	State        string
	PublishedSeq int64
}

// Answer is one answer supplied for a question in a submission.
type Answer struct {
	QuestionID string
	Value      string
}

// ValidationReport describes how one answer sheet evaluates against a version.
type ValidationReport struct {
	Visible  []string
	Ignored  []string
	Missing  []string
	Rejected bool
	Reason   string
}

// Submission is the accepted view of one response.
type Submission struct {
	SubmissionID string
	VersionID    string
	State        string
	Scored       []Answer
	Ignored      []string
}

// SkipExplanation explains why one question is visible or skipped.
type SkipExplanation struct {
	QuestionID string
	Visible    bool
	Reason     string
	Blocker    string
}

// CycleReport describes cycles and dangling references of one graph.
type CycleReport struct {
	HasCycle bool
	Path     []string
	Missing  []string
}

// SurveySkipGraphValidator publishes survey versions and evaluates answers
// against the version's skip graph.
type SurveySkipGraphValidator struct {
	mu          sync.Mutex
	nextSeq     int64
	versions    map[string]*SurveyVersion
	graphs      map[string]*SkipGraph
	submissions map[string]*Submission
	answers     map[string]map[string]Answer
}

// NewSurveySkipGraphValidator builds an empty validator.
func NewSurveySkipGraphValidator() *SurveySkipGraphValidator {
	return &SurveySkipGraphValidator{}
}

// AddQuestion appends one question to a draft version.
func (v *SurveySkipGraphValidator) AddQuestion(versionID string, q Question) error {
	return errNotImplemented
}

// SetEntry selects the entry question of a draft version.
func (v *SurveySkipGraphValidator) SetEntry(versionID, questionID string) error {
	return errNotImplemented
}

// PublishVersion freezes the draft graph and makes the version available for
// submissions.
func (v *SurveySkipGraphValidator) PublishVersion(versionID string) (SurveyVersion, error) {
	return SurveyVersion{}, errNotImplemented
}

// ValidateAnswers evaluates one answer sheet against a published version.
func (v *SurveySkipGraphValidator) ValidateAnswers(versionID string, answers []Answer) (ValidationReport, error) {
	return ValidationReport{}, errNotImplemented
}

// ResolveVisibility returns the questions visible for the supplied answers.
func (v *SurveySkipGraphValidator) ResolveVisibility(versionID string, answers []Answer) ([]string, error) {
	return nil, errNotImplemented
}

// SubmitAnswers records one response and returns its accepted view.
func (v *SurveySkipGraphValidator) SubmitAnswers(versionID, responseID string, answers []Answer) (Submission, error) {
	return Submission{}, errNotImplemented
}

// ExplainSkip explains whether one question is visible for the answers.
func (v *SurveySkipGraphValidator) ExplainSkip(versionID, questionID string, answers []Answer) (SkipExplanation, error) {
	return SkipExplanation{}, errNotImplemented
}

// DetectCycle reports cycles and dangling references of one version graph.
func (v *SurveySkipGraphValidator) DetectCycle(versionID string) (CycleReport, error) {
	return CycleReport{}, errNotImplemented
}

// ListVisible returns the visible questions for the answers without failing on
// unknown answers.
func (v *SurveySkipGraphValidator) ListVisible(versionID string, answers []Answer) []string {
	return nil
}

// GetVersionGraph returns a copy of the frozen graph of one version.
func (v *SurveySkipGraphValidator) GetVersionGraph(versionID string) (SkipGraph, error) {
	return SkipGraph{}, errNotImplemented
}

// AnswerOf returns the latest counted answer of one response.
func (v *SurveySkipGraphValidator) AnswerOf(responseID, questionID string) (Answer, bool) {
	return Answer{}, false
}

// ScoredAnswers returns the counted answers of one response in graph order.
func (v *SurveySkipGraphValidator) ScoredAnswers(responseID string) []Answer {
	return nil
}

// VersionState returns the publication state of one version.
func (v *SurveySkipGraphValidator) VersionState(versionID string) (string, error) {
	return "", errNotImplemented
}

// SubmissionCount returns how many accepted submissions one version holds.
func (v *SurveySkipGraphValidator) SubmissionCount(versionID string) int {
	return 0
}
