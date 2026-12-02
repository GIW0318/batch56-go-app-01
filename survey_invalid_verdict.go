package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRuleSet       = errors.New("invalid rule set")
	ErrInvalidThreshold     = errors.New("invalid threshold")
	ErrRulesNotConfigured   = errors.New("rules not configured")
	ErrInvalidAnswer        = errors.New("invalid answer")
	ErrAnswerNotFound       = errors.New("answer not found")
	ErrVerdictNotFound      = errors.New("verdict not found")
	ErrVerdictNotAppealable = errors.New("verdict is not appealable")
	ErrAppealExists         = errors.New("appeal already filed for this verdict version")
	ErrAppealNotFound       = errors.New("appeal not found")
	ErrAppealState          = errors.New("appeal state does not allow the operation")
	ErrVerdictNotOverturned = errors.New("verdict was not overturned")
	ErrAlreadyRestored      = errors.New("answer already restored to statistics")
	ErrRuleNotHit           = errors.New("rule was not hit by this verdict")
	ErrBadSnapshot          = errors.New("malformed snapshot")
	ErrQuotaNotFound        = errors.New("quota not found")
)

// Rule identifiers understood by the invalid-answer evaluator.
const (
	RuleShortDuration = "short_duration"
	RuleStraightLine  = "straight_line"
	RuleTrapWrong     = "trap_wrong"
	RuleOpenTooShort  = "open_too_short"
)

// Verdict states.
const (
	VerdictValid      = "valid"
	VerdictInvalid    = "invalid"
	VerdictAppealing  = "appealing"
	VerdictUpheld     = "upheld"
	VerdictOverturned = "overturned"
)

// History entry kinds.
const (
	HistoryVerdict    = "verdict"
	HistoryConclusion = "conclusion"
)

// InvalidRule is one scoring rule of the current rule version.
type InvalidRule struct {
	RuleID string
	Points int
}

// RuleSet is one immutable rule version used to explain a verdict.
type RuleSet struct {
	Version int
	Rules   []InvalidRule
}

// AnswerSnapshot is the answer payload captured when a verdict is evaluated.
type AnswerSnapshot struct {
	AnswerID      string
	Revision      int
	DurationSec   int
	StraightLine  bool
	TrapWrong     bool
	OpenAnswerLen int
	QuotaID       string
}

// RuleHit records one rule that contributed points to a verdict.
type RuleHit struct {
	RuleID string
	Points int
	Detail string
}

// Verdict is the current opinion on one answer chain.
type Verdict struct {
	VerdictID        string
	AnswerID         string
	RuleVersion      int
	SnapshotRevision int
	Score            int
	State            string
	Version          int
	Hits             []RuleHit
	Conclusion       string
}

// Appeal is one appeal filed against one verdict version.
type Appeal struct {
	AppealID       string
	VerdictID      string
	AnswerID       string
	VerdictVersion int
	Reason         string
	State          string
	Outcome        string
	Note           string
}

// HistoryEntry is one immutable entry of a verdict chain.
type HistoryEntry struct {
	Version     int
	Kind        string
	State       string
	Score       int
	RuleVersion int
	Note        string
}

// RestoreResult reports what happened when an overturned answer returns to statistics.
type RestoreResult struct {
	AnswerID        string
	Restored        bool
	StatsCount      int
	QuotaBackfilled bool
	Note            string
}

// SurveyInvalidVerdictCase evaluates invalid survey answers and tracks their appeals.
type SurveyInvalidVerdictCase struct {
}

// NewSurveyInvalidVerdictCase builds an empty verdict case.
func NewSurveyInvalidVerdictCase() *SurveyInvalidVerdictCase {
	return &SurveyInvalidVerdictCase{}
}

// SetRuleSet installs one rule version used by subsequent evaluations.
func (c *SurveyInvalidVerdictCase) SetRuleSet(version int, rules []InvalidRule) (RuleSet, error) {
	return RuleSet{}, errNotImplemented
}

// GetRuleSet returns the currently installed rule version.
func (c *SurveyInvalidVerdictCase) GetRuleSet() RuleSet {
	return RuleSet{}
}

// SetThreshold sets the score at which an answer is judged invalid.
func (c *SurveyInvalidVerdictCase) SetThreshold(threshold int) error {
	return errNotImplemented
}

// EvaluateInvalid scores one answer snapshot against the installed rule version.
func (c *SurveyInvalidVerdictCase) EvaluateInvalid(snapshot AnswerSnapshot) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// ReviseAnswer stores a new revision of an already captured answer.
func (c *SurveyInvalidVerdictCase) ReviseAnswer(answerID string, durationSec int, straightLine, trapWrong bool, openLen int) (AnswerSnapshot, error) {
	return AnswerSnapshot{}, errNotImplemented
}

// GetVerdict returns the current version of one verdict chain.
func (c *SurveyInvalidVerdictCase) GetVerdict(verdictID string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// FileAppeal files the single allowed appeal against one verdict version.
func (c *SurveyInvalidVerdictCase) FileAppeal(verdictID, reason string) (Appeal, error) {
	return Appeal{}, errNotImplemented
}

// ReviewAppeal upholds or overturns one appeal.
func (c *SurveyInvalidVerdictCase) ReviewAppeal(appealID string, overturn bool, note string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// RestoreToStats returns an overturned answer to the statistics ledger.
func (c *SurveyInvalidVerdictCase) RestoreToStats(verdictID string) (RestoreResult, error) {
	return RestoreResult{}, errNotImplemented
}

// ListVerdicts returns the current verdict of every chain belonging to one answer.
func (c *SurveyInvalidVerdictCase) ListVerdicts(answerID string) []Verdict {
	return nil
}

// ExplainRule returns the rule hit that contributed to one verdict.
func (c *SurveyInvalidVerdictCase) ExplainRule(verdictID, ruleID string) (RuleHit, error) {
	return RuleHit{}, errNotImplemented
}

// GetVerdictHistory returns every immutable entry of one verdict chain.
func (c *SurveyInvalidVerdictCase) GetVerdictHistory(verdictID string) []HistoryEntry {
	return nil
}

// StatsCount returns how many answers of one answer chain are counted in statistics.
func (c *SurveyInvalidVerdictCase) StatsCount(answerID string) int {
	return 0
}

// AppealOf returns the appeal filed against the current verdict version.
func (c *SurveyInvalidVerdictCase) AppealOf(verdictID string) (Appeal, bool) {
	return Appeal{}, false
}

// MarkQuotaFilled records that another answer has taken the freed quota slot.
func (c *SurveyInvalidVerdictCase) MarkQuotaFilled(quotaID string) error {
	return errNotImplemented
}

// Snapshot exports rules, answers, verdicts, appeals and statistics.
func (c *SurveyInvalidVerdictCase) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the case state with an exported snapshot.
func (c *SurveyInvalidVerdictCase) Restore(data []byte) error {
	return errNotImplemented
}
