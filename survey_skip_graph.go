package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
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

type graphAnalysis struct {
	hasCycle bool
	path     []string
	missing  []string
}

type visibilityInfo struct {
	visible map[string]bool
	blocker map[string]string
	reason  map[string]string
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
	return &SurveySkipGraphValidator{
		versions:    make(map[string]*SurveyVersion),
		graphs:      make(map[string]*SkipGraph),
		submissions: make(map[string]*Submission),
		answers:     make(map[string]map[string]Answer),
	}
}

func (v *SurveySkipGraphValidator) ensureLocked() {
	if v.versions == nil {
		v.versions = make(map[string]*SurveyVersion)
	}
	if v.graphs == nil {
		v.graphs = make(map[string]*SkipGraph)
	}
	if v.submissions == nil {
		v.submissions = make(map[string]*Submission)
	}
	if v.answers == nil {
		v.answers = make(map[string]map[string]Answer)
	}
}

func cloneSkipGraph(graph *SkipGraph) *SkipGraph {
	if graph == nil {
		return &SkipGraph{}
	}
	clone := *graph
	clone.Questions = append([]Question(nil), graph.Questions...)
	return &clone
}

func indexQuestions(graph *SkipGraph) map[string]Question {
	byID := make(map[string]Question, len(graph.Questions))
	for _, question := range graph.Questions {
		byID[question.ID] = question
	}
	return byID
}

func latestAnswers(answers []Answer) map[string]Answer {
	latest := make(map[string]Answer, len(answers))
	for _, answer := range answers {
		latest[answer.QuestionID] = answer
	}
	return latest
}

func cloneAnswers(answers []Answer) []Answer {
	if answers == nil {
		return nil
	}
	return append([]Answer(nil), answers...)
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}

func analyzeGraph(graph *SkipGraph) graphAnalysis {
	analysis := graphAnalysis{}
	if graph == nil {
		return analysis
	}
	byID := indexQuestions(graph)
	missingSeen := make(map[string]struct{})
	addMissing := func(questionID string) {
		if questionID == "" {
			return
		}
		if _, exists := byID[questionID]; exists {
			return
		}
		if _, seen := missingSeen[questionID]; seen {
			return
		}
		missingSeen[questionID] = struct{}{}
		analysis.missing = append(analysis.missing, questionID)
	}

	if graph.Entry != "" {
		addMissing(graph.Entry)
	}
	for _, question := range graph.Questions {
		addMissing(question.DependsOn)
	}

	for _, start := range graph.Questions {
		if path := cyclePathFrom(graph, byID, start.ID); len(path) > 0 {
			analysis.hasCycle = true
			analysis.path = path
			break
		}
	}
	return analysis
}

func cyclePathFrom(graph *SkipGraph, byID map[string]Question, start string) []string {
	path := make([]string, 0)
	position := make(map[string]int)
	current := start
	for current != "" {
		if index, repeated := position[current]; repeated {
			cyclePath := make([]string, 0, len(path)-index+1)
			cyclePath = append(cyclePath, path[index:]...)
			cyclePath = append(cyclePath, current)
			return cyclePath
		}
		question, exists := byID[current]
		if !exists {
			return nil
		}
		position[current] = len(path)
		path = append(path, current)
		current = question.DependsOn
	}
	return nil
}

func validateKnownAnswerIDs(graph *SkipGraph, answers []Answer) error {
	byID := indexQuestions(graph)
	unknown := make([]string, 0)
	seen := make(map[string]struct{})
	for _, answer := range answers {
		if _, exists := byID[answer.QuestionID]; exists {
			continue
		}
		if _, already := seen[answer.QuestionID]; already {
			continue
		}
		seen[answer.QuestionID] = struct{}{}
		unknown = append(unknown, answer.QuestionID)
	}
	if len(unknown) == 0 {
		return nil
	}
	return fmt.Errorf("%w: undeclared question id(s): %s", ErrUnknownAnswer, strings.Join(unknown, ", "))
}

func buildVisibility(graph *SkipGraph, latest map[string]Answer) visibilityInfo {
	info := visibilityInfo{
		visible: make(map[string]bool),
		blocker: make(map[string]string),
		reason:  make(map[string]string),
	}
	byID := indexQuestions(graph)
	resolved := make(map[string]bool)
	visiting := make(map[string]bool)

	var resolve func(string) bool
	resolve = func(questionID string) bool {
		if resolved[questionID] {
			return info.visible[questionID]
		}
		if visiting[questionID] {
			info.visible[questionID] = false
			info.reason[questionID] = "dependency cycle prevents visibility evaluation"
			return false
		}

		question, exists := byID[questionID]
		if !exists {
			info.visible[questionID] = false
			info.reason[questionID] = "question is not declared in the graph"
			resolved[questionID] = true
			return false
		}

		visiting[questionID] = true
		defer delete(visiting, questionID)

		if questionID == graph.Entry {
			info.visible[questionID] = true
			info.reason[questionID] = "entry question is always visible"
			resolved[questionID] = true
			return true
		}

		parentID := question.DependsOn
		if parentID == "" {
			info.visible[questionID] = false
			info.reason[questionID] = "question has no dependency and is not the configured entry"
			resolved[questionID] = true
			return false
		}

		if !resolve(parentID) {
			info.visible[questionID] = false
			info.blocker[questionID] = parentID
			info.reason[questionID] = fmt.Sprintf("blocked because parent question %s is hidden", parentID)
			resolved[questionID] = true
			return false
		}

		parentAnswer, answered := latest[parentID]
		if !answered {
			info.visible[questionID] = false
			info.blocker[questionID] = parentID
			info.reason[questionID] = fmt.Sprintf("blocked because parent question %s has no answer; required value is %q", parentID, question.DependsValue)
			resolved[questionID] = true
			return false
		}

		if parentAnswer.Value != question.DependsValue {
			info.visible[questionID] = false
			info.blocker[questionID] = parentID
			info.reason[questionID] = fmt.Sprintf("blocked because parent answer %q does not equal required value %q", parentAnswer.Value, question.DependsValue)
			resolved[questionID] = true
			return false
		}

		info.visible[questionID] = true
		info.reason[questionID] = fmt.Sprintf("visible because parent question %s answered %q", parentID, parentAnswer.Value)
		resolved[questionID] = true
		return true
	}

	for _, question := range graph.Questions {
		resolve(question.ID)
	}
	if graph.Entry != "" {
		resolve(graph.Entry)
	}
	return info
}

func evaluateGraph(graph *SkipGraph, answers []Answer, strictUnknown bool) (ValidationReport, []Answer, map[string]Answer, error) {
	if strictUnknown {
		if err := validateKnownAnswerIDs(graph, answers); err != nil {
			return ValidationReport{}, nil, nil, err
		}
	}

	analysis := analyzeGraph(graph)
	if len(analysis.missing) > 0 {
		return ValidationReport{}, nil, nil, fmt.Errorf("%w: missing question id(s): %s", ErrDanglingQuestion, strings.Join(analysis.missing, ", "))
	}
	if analysis.hasCycle {
		return ValidationReport{}, nil, nil, fmt.Errorf("%w: closed path: %s", ErrGraphCycle, strings.Join(analysis.path, " -> "))
	}

	latest := latestAnswers(answers)
	visibility := buildVisibility(graph, latest)
	report := ValidationReport{
		Visible: make([]string, 0, len(graph.Questions)),
		Ignored: make([]string, 0),
		Missing: make([]string, 0),
	}
	scored := make([]Answer, 0)
	scoredByQuestion := make(map[string]Answer)

	for _, question := range graph.Questions {
		if visibility.visible[question.ID] {
			report.Visible = append(report.Visible, question.ID)
			answer, answered := latest[question.ID]
			if answered {
				scored = append(scored, Answer{QuestionID: question.ID, Value: answer.Value})
				scoredByQuestion[question.ID] = Answer{QuestionID: question.ID, Value: answer.Value}
			}
			if question.Required && strings.TrimSpace(answer.Value) == "" {
				report.Missing = append(report.Missing, question.ID)
			}
			continue
		}
		if _, answered := latest[question.ID]; answered {
			report.Ignored = append(report.Ignored, question.ID)
		}
	}

	report.Rejected = len(report.Missing) > 0
	if report.Rejected {
		report.Reason = "missing required visible answer(s): " + strings.Join(report.Missing, ", ")
	}
	return report, scored, scoredByQuestion, nil
}

func listVisibleForAnswers(graph *SkipGraph, answers []Answer) []string {
	byID := indexQuestions(graph)
	latest := make(map[string]Answer)
	for _, answer := range answers {
		if _, known := byID[answer.QuestionID]; known {
			latest[answer.QuestionID] = answer
		}
	}
	visibility := buildVisibility(graph, latest)
	visible := make([]string, 0, len(graph.Questions))
	for _, question := range graph.Questions {
		if visibility.visible[question.ID] {
			visible = append(visible, question.ID)
		}
	}
	return visible
}

// AddQuestion appends one question to a draft version.
func (v *SurveySkipGraphValidator) AddQuestion(versionID string, q Question) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ensureLocked()

	if version := v.versions[versionID]; version != nil && version.State == VersionPublished {
		return fmt.Errorf("%w: version %q", ErrVersionPublished, versionID)
	}
	if strings.TrimSpace(q.ID) == "" {
		return fmt.Errorf("%w: question id must not be empty", ErrInvalidQuestion)
	}

	version := v.versions[versionID]
	if version == nil {
		version = &SurveyVersion{VersionID: versionID, State: VersionDraft}
		v.versions[versionID] = version
		v.graphs[versionID] = &SkipGraph{VersionID: versionID}
	}
	graph := v.graphs[versionID]
	if graph == nil {
		graph = &SkipGraph{VersionID: versionID}
		v.graphs[versionID] = graph
	}
	for _, existing := range graph.Questions {
		if existing.ID == q.ID {
			return fmt.Errorf("%w: question %q", ErrDuplicateQuestion, q.ID)
		}
	}
	graph.Questions = append(graph.Questions, q)
	return nil
}

// SetEntry selects the entry question of a draft version.
func (v *SurveySkipGraphValidator) SetEntry(versionID, questionID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	version, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return err
	}
	if version.State == VersionPublished {
		return fmt.Errorf("%w: version %q", ErrVersionPublished, versionID)
	}
	graph.Entry = questionID
	return nil
}

// PublishVersion freezes the draft graph and makes the version available for
// submissions.
func (v *SurveySkipGraphValidator) PublishVersion(versionID string) (SurveyVersion, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	version, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return SurveyVersion{}, err
	}
	if version.State == VersionPublished {
		return SurveyVersion{
			VersionID:    versionID,
			State:        VersionPublished,
			PublishedSeq: version.PublishedSeq,
		}, fmt.Errorf("%w: version %q", ErrVersionPublished, versionID)
	}
	if graph.Entry == "" {
		return SurveyVersion{}, fmt.Errorf("%w: version %q has no entry question", ErrEntryNotSet, versionID)
	}

	analysis := analyzeGraph(graph)
	if len(analysis.missing) > 0 {
		return SurveyVersion{}, fmt.Errorf(
			"%w: version %q references missing question id(s): %s",
			ErrDanglingQuestion,
			versionID,
			strings.Join(analysis.missing, ", "),
		)
	}
	if analysis.hasCycle {
		return SurveyVersion{}, fmt.Errorf(
			"%w: version %q closed path: %s",
			ErrGraphCycle,
			versionID,
			strings.Join(analysis.path, " -> "),
		)
	}

	frozenGraph := cloneSkipGraph(graph)
	v.graphs[versionID] = frozenGraph
	version.State = VersionPublished
	v.nextSeq++
	version.PublishedSeq = v.nextSeq
	return SurveyVersion{
		VersionID:    versionID,
		State:        VersionPublished,
		PublishedSeq: version.PublishedSeq,
	}, nil
}

// ValidateAnswers evaluates one answer sheet against a published version.
func (v *SurveySkipGraphValidator) ValidateAnswers(versionID string, answers []Answer) (ValidationReport, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return ValidationReport{}, err
	}
	report, _, _, err := evaluateGraph(graph, answers, true)
	return report, err
}

// ResolveVisibility returns the questions visible for the supplied answers.
func (v *SurveySkipGraphValidator) ResolveVisibility(versionID string, answers []Answer) ([]string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return nil, err
	}
	report, _, _, err := evaluateGraph(graph, answers, true)
	if err != nil {
		return nil, err
	}
	return cloneStrings(report.Visible), nil
}

// SubmitAnswers records one response and returns its accepted view.
func (v *SurveySkipGraphValidator) SubmitAnswers(versionID, responseID string, answers []Answer) (Submission, error) {
	if strings.TrimSpace(responseID) == "" {
		return Submission{}, fmt.Errorf("%w: response id must not be empty", ErrInvalidResponse)
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	version, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return Submission{}, err
	}
	report, scored, scoredByQuestion, err := evaluateGraph(graph, answers, true)
	if err != nil {
		return Submission{}, err
	}

	if report.Rejected {
		return Submission{
			SubmissionID: responseID,
			VersionID:    version.VersionID,
			State:        SubmissionReturned,
			Ignored:      cloneStrings(report.Ignored),
		}, fmt.Errorf("%w: visible required question(s) missing: %s", ErrMissingRequired, strings.Join(report.Missing, ", "))
	}

	scoredCopy := cloneAnswers(scored)
	ignoredCopy := cloneStrings(report.Ignored)
	submission := &Submission{
		SubmissionID: responseID,
		VersionID:    version.VersionID,
		State:        SubmissionAccepted,
		Scored:       scoredCopy,
		Ignored:      ignoredCopy,
	}
	v.submissions[responseID] = submission
	v.answers[responseID] = scoredByQuestion

	return Submission{
		SubmissionID: submission.SubmissionID,
		VersionID:    submission.VersionID,
		State:        submission.State,
		Scored:       cloneAnswers(submission.Scored),
		Ignored:      cloneStrings(submission.Ignored),
	}, nil
}

// ExplainSkip explains whether one question is visible for the answers.
func (v *SurveySkipGraphValidator) ExplainSkip(versionID, questionID string, answers []Answer) (SkipExplanation, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return SkipExplanation{}, err
	}
	if err := validateKnownAnswerIDs(graph, answers); err != nil {
		return SkipExplanation{}, err
	}
	analysis := analyzeGraph(graph)
	if len(analysis.missing) > 0 {
		return SkipExplanation{}, fmt.Errorf("%w: missing question id(s): %s", ErrDanglingQuestion, strings.Join(analysis.missing, ", "))
	}
	if analysis.hasCycle {
		return SkipExplanation{}, fmt.Errorf("%w: closed path: %s", ErrGraphCycle, strings.Join(analysis.path, " -> "))
	}

	byID := indexQuestions(graph)
	if _, exists := byID[questionID]; !exists {
		return SkipExplanation{}, fmt.Errorf("%w: question %q", ErrInvalidQuestion, questionID)
	}
	visibility := buildVisibility(graph, latestAnswers(answers))
	return SkipExplanation{
		QuestionID: questionID,
		Visible:    visibility.visible[questionID],
		Reason:     visibility.reason[questionID],
		Blocker:    visibility.blocker[questionID],
	}, nil
}

// DetectCycle reports cycles and dangling references of one version graph.
func (v *SurveySkipGraphValidator) DetectCycle(versionID string) (CycleReport, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return CycleReport{}, err
	}
	analysis := analyzeGraph(graph)
	return CycleReport{
		HasCycle: analysis.hasCycle,
		Path:     cloneStrings(analysis.path),
		Missing:  cloneStrings(analysis.missing),
	}, nil
}

// ListVisible returns the visible questions for the answers without failing on
// unknown answers.
func (v *SurveySkipGraphValidator) ListVisible(versionID string, answers []Answer) []string {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return nil
	}
	return listVisibleForAnswers(graph, answers)
}

// GetVersionGraph returns a copy of the frozen graph of one version.
func (v *SurveySkipGraphValidator) GetVersionGraph(versionID string) (SkipGraph, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, graph, err := v.versionGraphLocked(versionID)
	if err != nil {
		return SkipGraph{}, err
	}
	return *cloneSkipGraph(graph), nil
}

// AnswerOf returns the latest counted answer of one response.
func (v *SurveySkipGraphValidator) AnswerOf(responseID, questionID string) (Answer, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	answers, exists := v.answers[responseID]
	if !exists {
		return Answer{}, false
	}
	answer, exists := answers[questionID]
	return answer, exists
}

// ScoredAnswers returns the counted answers of one response in graph order.
func (v *SurveySkipGraphValidator) ScoredAnswers(responseID string) []Answer {
	v.mu.Lock()
	defer v.mu.Unlock()

	submission := v.submissions[responseID]
	if submission == nil || submission.State != SubmissionAccepted {
		return nil
	}
	return cloneAnswers(submission.Scored)
}

// VersionState returns the publication state of one version.
func (v *SurveySkipGraphValidator) VersionState(versionID string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	version, _, err := v.versionGraphLocked(versionID)
	if err != nil {
		return "", err
	}
	return version.State, nil
}

// SubmissionCount returns how many accepted submissions one version holds.
func (v *SurveySkipGraphValidator) SubmissionCount(versionID string) int {
	v.mu.Lock()
	defer v.mu.Unlock()

	count := 0
	for _, submission := range v.submissions {
		if submission != nil && submission.VersionID == versionID && submission.State == SubmissionAccepted {
			count++
		}
	}
	return count
}

func (v *SurveySkipGraphValidator) versionGraphLocked(versionID string) (*SurveyVersion, *SkipGraph, error) {
	v.ensureLocked()
	version := v.versions[versionID]
	if version == nil {
		return nil, nil, fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	graph := v.graphs[versionID]
	if graph == nil {
		graph = &SkipGraph{VersionID: versionID}
		v.graphs[versionID] = graph
	}
	return version, graph, nil
}
