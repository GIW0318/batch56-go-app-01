package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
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

const (
	appealStateFiled    = "filed"
	appealStateDecided  = "decided"
	appealOutcomeUpheld = "upheld"
	appealOutcomeOver   = "overturned"
)

const snapshotFormat = "survey-invalid-verdict/v1"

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

type verdictChain struct {
	id        string
	answerID  string
	versions  []Verdict
	current   Verdict
	history   []HistoryEntry
	appealIDs []string
}

// SurveyInvalidVerdictCase evaluates invalid survey answers and tracks their appeals.
type SurveyInvalidVerdictCase struct {
	mu sync.RWMutex

	ruleSet             RuleSet
	ruleSetConfigured   bool
	threshold           int
	thresholdConfigured bool

	answers map[string]AnswerSnapshot
	chains  map[string]*verdictChain

	chainOrder  []string
	appeals     map[string]Appeal
	appealKeys  map[string]string
	stats       map[string]int
	restored    map[string]bool
	quotaKnown  map[string]bool
	quotaFilled map[string]bool

	nextVerdict int
	nextAppeal  int
}

// NewSurveyInvalidVerdictCase builds an empty verdict case.
func NewSurveyInvalidVerdictCase() *SurveyInvalidVerdictCase {
	c := &SurveyInvalidVerdictCase{}
	c.initLocked()
	return c
}

func (c *SurveyInvalidVerdictCase) initLocked() {
	if c.answers == nil {
		c.answers = make(map[string]AnswerSnapshot)
	}
	if c.chains == nil {
		c.chains = make(map[string]*verdictChain)
	}
	if c.appeals == nil {
		c.appeals = make(map[string]Appeal)
	}
	if c.appealKeys == nil {
		c.appealKeys = make(map[string]string)
	}
	if c.stats == nil {
		c.stats = make(map[string]int)
	}
	if c.restored == nil {
		c.restored = make(map[string]bool)
	}
	if c.quotaKnown == nil {
		c.quotaKnown = make(map[string]bool)
	}
	if c.quotaFilled == nil {
		c.quotaFilled = make(map[string]bool)
	}
}

// SetRuleSet installs one rule version used by subsequent evaluations.
func (c *SurveyInvalidVerdictCase) SetRuleSet(version int, rules []InvalidRule) (RuleSet, error) {
	ruleSet, err := validateRuleSet(version, rules)
	if err != nil {
		return RuleSet{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()
	c.ruleSet = cloneRuleSet(ruleSet)
	c.ruleSetConfigured = true
	return cloneRuleSet(c.ruleSet), nil
}

// GetRuleSet returns the currently installed rule version.
func (c *SurveyInvalidVerdictCase) GetRuleSet() RuleSet {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return cloneRuleSet(c.ruleSet)
}

// SetThreshold sets the score at which an answer is judged invalid.
func (c *SurveyInvalidVerdictCase) SetThreshold(threshold int) error {
	if threshold <= 0 {
		return ErrInvalidThreshold
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()
	c.threshold = threshold
	c.thresholdConfigured = true
	return nil
}

// EvaluateInvalid scores one answer snapshot against the installed rule version.
func (c *SurveyInvalidVerdictCase) EvaluateInvalid(snapshot AnswerSnapshot) (Verdict, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	if !c.ruleSetConfigured || !c.thresholdConfigured {
		return Verdict{}, ErrRulesNotConfigured
	}
	answerID := strings.TrimSpace(snapshot.AnswerID)
	if answerID == "" {
		return Verdict{}, ErrInvalidAnswer
	}

	score := 0
	hits := make([]RuleHit, 0, len(c.ruleSet.Rules))
	for _, rule := range c.ruleSet.Rules {
		var detail string
		hit := false
		switch rule.RuleID {
		case RuleShortDuration:
			if snapshot.DurationSec < 60 {
				hit = true
				detail = fmt.Sprintf("duration %ds is below 60s", snapshot.DurationSec)
			}
		case RuleStraightLine:
			if snapshot.StraightLine {
				hit = true
				detail = "straight-line response pattern detected"
			}
		case RuleTrapWrong:
			if snapshot.TrapWrong {
				hit = true
				detail = "trap question answered incorrectly"
			}
		case RuleOpenTooShort:
			if snapshot.OpenAnswerLen < 20 {
				hit = true
				detail = fmt.Sprintf("open answer length %d is below 20", snapshot.OpenAnswerLen)
			}
		}
		if hit {
			score += rule.Points
			hits = append(hits, RuleHit{
				RuleID: rule.RuleID,
				Points: rule.Points,
				Detail: detail,
			})
		}
	}

	state := VerdictValid
	if score >= c.threshold {
		state = VerdictInvalid
	}

	captured := cloneAnswer(snapshot)
	captured.AnswerID = answerID
	if existing, ok := c.answers[answerID]; !ok || captured.Revision >= existing.Revision {
		c.answers[answerID] = captured
	}
	if captured.QuotaID != "" {
		c.quotaKnown[captured.QuotaID] = true
	}

	verdictID := c.nextVerdictIDLocked()
	verdict := Verdict{
		VerdictID:        verdictID,
		AnswerID:         answerID,
		RuleVersion:      c.ruleSet.Version,
		SnapshotRevision: snapshot.Revision,
		Score:            score,
		State:            state,
		Version:          1,
		Hits:             hits,
	}
	chain := &verdictChain{
		id:        verdictID,
		answerID:  answerID,
		versions:  []Verdict{cloneVerdict(verdict)},
		current:   cloneVerdict(verdict),
		history:   []HistoryEntry{historyEntryFromVerdict(verdict, "")},
		appealIDs: nil,
	}
	c.chains[verdictID] = chain
	c.chainOrder = append(c.chainOrder, verdictID)
	return cloneVerdict(verdict), nil
}

// ReviseAnswer stores a new revision of an already captured answer.
func (c *SurveyInvalidVerdictCase) ReviseAnswer(answerID string, durationSec int, straightLine, trapWrong bool, openLen int) (AnswerSnapshot, error) {
	answerID = strings.TrimSpace(answerID)
	if answerID == "" {
		return AnswerSnapshot{}, ErrInvalidAnswer
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	previous, ok := c.answers[answerID]
	if !ok {
		return AnswerSnapshot{}, ErrAnswerNotFound
	}
	revised := AnswerSnapshot{
		AnswerID:      answerID,
		Revision:      previous.Revision + 1,
		DurationSec:   durationSec,
		StraightLine:  straightLine,
		TrapWrong:     trapWrong,
		OpenAnswerLen: openLen,
		QuotaID:       previous.QuotaID,
	}
	c.answers[answerID] = revised
	if revised.QuotaID != "" {
		c.quotaKnown[revised.QuotaID] = true
	}
	return revised, nil
}

// GetVerdict returns the current version of one verdict chain.
func (c *SurveyInvalidVerdictCase) GetVerdict(verdictID string) (Verdict, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	chain, ok := c.chains[verdictID]
	if !ok {
		return Verdict{}, ErrVerdictNotFound
	}
	return cloneVerdict(chain.current), nil
}

// FileAppeal files the single allowed appeal against one verdict version.
func (c *SurveyInvalidVerdictCase) FileAppeal(verdictID, reason string) (Appeal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	chain, ok := c.chains[verdictID]
	if !ok {
		return Appeal{}, ErrVerdictNotFound
	}
	if chain.current.State != VerdictInvalid {
		if chain.current.State == VerdictAppealing {
			return Appeal{}, ErrAppealExists
		}
		return Appeal{}, ErrVerdictNotAppealable
	}
	key := appealVersionKey(verdictID, chain.current.Version)
	if _, exists := c.appealKeys[key]; exists {
		return Appeal{}, ErrAppealExists
	}

	appealID := c.nextAppealIDLocked()
	appeal := Appeal{
		AppealID:       appealID,
		VerdictID:      verdictID,
		AnswerID:       chain.answerID,
		VerdictVersion: chain.current.Version,
		Reason:         reason,
		State:          appealStateFiled,
	}
	c.appeals[appealID] = appeal
	c.appealKeys[key] = appealID
	chain.appealIDs = append(chain.appealIDs, appealID)
	chain.current.State = VerdictAppealing
	return cloneAppeal(appeal), nil
}

// ReviewAppeal upholds or overturns one appeal.
func (c *SurveyInvalidVerdictCase) ReviewAppeal(appealID string, overturn bool, note string) (Verdict, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	appeal, ok := c.appeals[appealID]
	if !ok {
		return Verdict{}, ErrAppealNotFound
	}
	if appeal.State != appealStateFiled {
		return Verdict{}, ErrAppealState
	}
	chain, ok := c.chains[appeal.VerdictID]
	if !ok {
		return Verdict{}, ErrVerdictNotFound
	}
	if chain.current.Version != appeal.VerdictVersion {
		return Verdict{}, ErrAppealState
	}

	appeal.State = appealStateDecided
	appeal.Note = note

	if !overturn {
		appeal.Outcome = appealOutcomeUpheld
		c.appeals[appealID] = appeal

		chain.current.State = VerdictUpheld
		chain.current.Conclusion = note
		chain.history = append(chain.history, HistoryEntry{
			Version:     chain.current.Version,
			Kind:        HistoryConclusion,
			State:       VerdictUpheld,
			Score:       chain.current.Score,
			RuleVersion: chain.current.RuleVersion,
			Note:        note,
		})
		return cloneVerdict(chain.current), nil
	}

	appeal.Outcome = appealOutcomeOver
	c.appeals[appealID] = appeal

	nextVersion := chain.current.Version + 1
	overturned := Verdict{
		VerdictID:        chain.id,
		AnswerID:         chain.answerID,
		RuleVersion:      chain.current.RuleVersion,
		SnapshotRevision: chain.current.SnapshotRevision,
		Score:            0,
		State:            VerdictOverturned,
		Version:          nextVersion,
		Hits:             nil,
		Conclusion:       note,
	}
	chain.versions = append(chain.versions, cloneVerdict(overturned))
	chain.current = cloneVerdict(overturned)
	chain.history = append(chain.history, historyEntryFromVerdict(overturned, note))
	return cloneVerdict(chain.current), nil
}

// RestoreToStats returns an overturned answer to the statistics ledger.
func (c *SurveyInvalidVerdictCase) RestoreToStats(verdictID string) (RestoreResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	chain, ok := c.chains[verdictID]
	if !ok {
		return RestoreResult{}, ErrVerdictNotFound
	}
	if c.restored[chain.answerID] {
		return RestoreResult{}, ErrAlreadyRestored
	}
	if chain.current.State != VerdictOverturned {
		return RestoreResult{}, ErrVerdictNotOverturned
	}

	c.stats[chain.answerID]++
	c.restored[chain.answerID] = true

	result := RestoreResult{
		AnswerID:   chain.answerID,
		Restored:   true,
		StatsCount: c.stats[chain.answerID],
	}
	answer := c.answers[chain.answerID]
	if answer.QuotaID == "" {
		result.QuotaBackfilled = true
		return result, nil
	}

	if c.quotaFilled[answer.QuotaID] {
		result.QuotaBackfilled = false
		result.Note = fmt.Sprintf("quota conflict: quota %s has already been filled by another answer", answer.QuotaID)
		return result, nil
	}

	c.quotaKnown[answer.QuotaID] = true
	c.quotaFilled[answer.QuotaID] = true
	result.QuotaBackfilled = true
	result.Note = fmt.Sprintf("quota %s backfilled", answer.QuotaID)
	return result, nil
}

// ListVerdicts returns the current verdict of every chain belonging to one answer.
func (c *SurveyInvalidVerdictCase) ListVerdicts(answerID string) []Verdict {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make([]Verdict, 0)
	for _, id := range c.chainOrder {
		chain, ok := c.chains[id]
		if !ok || chain.answerID != answerID {
			continue
		}
		result = append(result, cloneVerdict(chain.current))
	}
	return result
}

// ExplainRule returns the rule hit that contributed to one verdict.
func (c *SurveyInvalidVerdictCase) ExplainRule(verdictID, ruleID string) (RuleHit, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	chain, ok := c.chains[verdictID]
	if !ok {
		return RuleHit{}, ErrVerdictNotFound
	}
	for _, hit := range chain.current.Hits {
		if hit.RuleID == ruleID {
			return hit, nil
		}
	}
	return RuleHit{}, ErrRuleNotHit
}

// GetVerdictHistory returns every immutable entry of one verdict chain.
func (c *SurveyInvalidVerdictCase) GetVerdictHistory(verdictID string) []HistoryEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()

	chain, ok := c.chains[verdictID]
	if !ok {
		return nil
	}
	history := make([]HistoryEntry, len(chain.history))
	copy(history, chain.history)
	sort.SliceStable(history, func(i, j int) bool {
		return history[i].Version < history[j].Version
	})
	return history
}

// StatsCount returns how many answers of one answer chain are counted in statistics.
func (c *SurveyInvalidVerdictCase) StatsCount(answerID string) int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.stats[answerID]
}

// AppealOf returns the appeal filed against the current verdict version.
func (c *SurveyInvalidVerdictCase) AppealOf(verdictID string) (Appeal, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	chain, ok := c.chains[verdictID]
	if !ok || len(chain.appealIDs) == 0 {
		return Appeal{}, false
	}
	appealID := chain.appealIDs[len(chain.appealIDs)-1]
	appeal, ok := c.appeals[appealID]
	if !ok {
		return Appeal{}, false
	}
	return cloneAppeal(appeal), true
}

// MarkQuotaFilled records that another answer has taken the freed quota slot.
func (c *SurveyInvalidVerdictCase) MarkQuotaFilled(quotaID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	quotaID = strings.TrimSpace(quotaID)
	if quotaID == "" || !c.quotaKnown[quotaID] {
		return ErrQuotaNotFound
	}
	c.quotaFilled[quotaID] = true
	return nil
}

type verdictChainSnapshot struct {
	ID        string         `json:"id"`
	AnswerID  string         `json:"answer_id"`
	Versions  []Verdict      `json:"versions"`
	Current   Verdict        `json:"current"`
	History   []HistoryEntry `json:"history"`
	AppealIDs []string       `json:"appeal_ids"`
}

type caseSnapshotBody struct {
	Format              string                          `json:"format"`
	RuleSet             RuleSet                         `json:"rule_set"`
	RuleSetConfigured   bool                            `json:"rule_set_configured"`
	Threshold           int                             `json:"threshold"`
	ThresholdConfigured bool                            `json:"threshold_configured"`
	Answers             map[string]AnswerSnapshot       `json:"answers"`
	Chains              map[string]verdictChainSnapshot `json:"chains"`
	ChainOrder          []string                        `json:"chain_order"`
	Appeals             map[string]Appeal               `json:"appeals"`
	Stats               map[string]int                  `json:"stats"`
	Restored            map[string]bool                 `json:"restored"`
	QuotaKnown          map[string]bool                 `json:"quota_known"`
	QuotaFilled         map[string]bool                 `json:"quota_filled"`
	NextVerdict         int                             `json:"next_verdict"`
	NextAppeal          int                             `json:"next_appeal"`
}

type caseSnapshotEnvelope struct {
	Format   string          `json:"format"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

// Snapshot exports rules, answers, verdicts, appeals and statistics.
func (c *SurveyInvalidVerdictCase) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	body := caseSnapshotBody{
		Format:              snapshotFormat,
		RuleSet:             cloneRuleSet(c.ruleSet),
		RuleSetConfigured:   c.ruleSetConfigured,
		Threshold:           c.threshold,
		ThresholdConfigured: c.thresholdConfigured,
		Answers:             make(map[string]AnswerSnapshot, len(c.answers)),
		Chains:              make(map[string]verdictChainSnapshot, len(c.chains)),
		ChainOrder:          append(make([]string, 0, len(c.chainOrder)), c.chainOrder...),
		Appeals:             make(map[string]Appeal, len(c.appeals)),
		Stats:               make(map[string]int, len(c.stats)),
		Restored:            make(map[string]bool, len(c.restored)),
		QuotaKnown:          make(map[string]bool, len(c.quotaKnown)),
		QuotaFilled:         make(map[string]bool, len(c.quotaFilled)),
		NextVerdict:         c.nextVerdict,
		NextAppeal:          c.nextAppeal,
	}
	for id, answer := range c.answers {
		body.Answers[id] = answer
	}
	for id, chain := range c.chains {
		body.Chains[id] = verdictChainSnapshot{
			ID:        chain.id,
			AnswerID:  chain.answerID,
			Versions:  cloneVerdicts(chain.versions),
			Current:   cloneVerdict(chain.current),
			History:   cloneHistory(chain.history),
			AppealIDs: append([]string(nil), chain.appealIDs...),
		}
	}
	for id, appeal := range c.appeals {
		body.Appeals[id] = cloneAppeal(appeal)
	}
	for answerID, count := range c.stats {
		body.Stats[answerID] = count
	}
	for answerID, restored := range c.restored {
		body.Restored[answerID] = restored
	}
	for quotaID, known := range c.quotaKnown {
		body.QuotaKnown[quotaID] = known
	}
	for quotaID, filled := range c.quotaFilled {
		body.QuotaFilled[quotaID] = filled
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	sum := sha256.Sum256(payload)
	envelope := caseSnapshotEnvelope{
		Format:   snapshotFormat,
		Payload:  payload,
		Checksum: hex.EncodeToString(sum[:]),
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the case state with an exported snapshot.
func (c *SurveyInvalidVerdictCase) Restore(data []byte) error {
	var envelope caseSnapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Format != snapshotFormat || len(envelope.Payload) == 0 || envelope.Checksum == "" {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(sum[:]) != envelope.Checksum {
		return ErrBadSnapshot
	}

	var body caseSnapshotBody
	if err := json.Unmarshal(envelope.Payload, &body); err != nil {
		return ErrBadSnapshot
	}
	restored, err := rebuildSnapshotState(body)
	if err != nil {
		return ErrBadSnapshot
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.ruleSet = restored.ruleSet
	c.ruleSetConfigured = restored.ruleSetConfigured
	c.threshold = restored.threshold
	c.thresholdConfigured = restored.thresholdConfigured
	c.answers = restored.answers
	c.chains = restored.chains
	c.chainOrder = restored.chainOrder
	c.appeals = restored.appeals
	c.appealKeys = restored.appealKeys
	c.stats = restored.stats
	c.restored = restored.restored
	c.quotaKnown = restored.quotaKnown
	c.quotaFilled = restored.quotaFilled
	c.nextVerdict = restored.nextVerdict
	c.nextAppeal = restored.nextAppeal
	return nil
}

func rebuildSnapshotState(body caseSnapshotBody) (*SurveyInvalidVerdictCase, error) {
	if body.Format != snapshotFormat {
		return nil, ErrBadSnapshot
	}
	if body.Answers == nil || body.Chains == nil || body.ChainOrder == nil ||
		body.Appeals == nil || body.Stats == nil || body.Restored == nil ||
		body.QuotaKnown == nil || body.QuotaFilled == nil {
		return nil, ErrBadSnapshot
	}

	restored := NewSurveyInvalidVerdictCase()
	restored.ruleSetConfigured = body.RuleSetConfigured
	restored.threshold = body.Threshold
	restored.thresholdConfigured = body.ThresholdConfigured
	restored.nextVerdict = body.NextVerdict
	restored.nextAppeal = body.NextAppeal

	if body.RuleSetConfigured {
		ruleSet, err := validateRuleSet(body.RuleSet.Version, body.RuleSet.Rules)
		if err != nil {
			return nil, err
		}
		restored.ruleSet = ruleSet
	}
	if body.ThresholdConfigured && body.Threshold <= 0 {
		return nil, ErrInvalidThreshold
	}
	if !body.ThresholdConfigured && body.Threshold != 0 {
		return nil, ErrBadSnapshot
	}
	if restored.nextVerdict < 0 || restored.nextAppeal < 0 {
		return nil, ErrBadSnapshot
	}

	for id, answer := range body.Answers {
		if id == "" || answer.AnswerID != id {
			return nil, ErrBadSnapshot
		}
		restored.answers[id] = answer
		if answer.QuotaID != "" {
			restored.quotaKnown[answer.QuotaID] = true
		}
	}
	if len(body.Answers) == 0 && len(body.Chains) > 0 {
		return nil, ErrBadSnapshot
	}

	for id, chainSnapshot := range body.Chains {
		if id == "" || chainSnapshot.ID != id || chainSnapshot.AnswerID == "" {
			return nil, ErrBadSnapshot
		}
		if _, ok := restored.answers[chainSnapshot.AnswerID]; !ok {
			return nil, ErrBadSnapshot
		}
		if len(chainSnapshot.Versions) == 0 {
			return nil, ErrBadSnapshot
		}

		chain := &verdictChain{
			id:        id,
			answerID:  chainSnapshot.AnswerID,
			versions:  make([]Verdict, 0, len(chainSnapshot.Versions)),
			current:   cloneVerdict(chainSnapshot.Current),
			history:   cloneHistory(chainSnapshot.History),
			appealIDs: append([]string(nil), chainSnapshot.AppealIDs...),
		}
		for index, version := range chainSnapshot.Versions {
			if version.VerdictID != id || version.AnswerID != chainSnapshot.AnswerID {
				return nil, ErrBadSnapshot
			}
			if version.Version != index+1 {
				return nil, ErrBadSnapshot
			}
			chain.versions = append(chain.versions, cloneVerdict(version))
		}
		lastVersion := chain.versions[len(chain.versions)-1]
		if chain.current.VerdictID != id || chain.current.AnswerID != chainSnapshot.AnswerID {
			return nil, ErrBadSnapshot
		}
		if chain.current.Version != lastVersion.Version {
			return nil, ErrBadSnapshot
		}
		if chain.current.RuleVersion <= 0 || len(chain.history) == 0 {
			return nil, ErrBadSnapshot
		}
		for _, entry := range chain.history {
			if entry.Version < 1 || entry.Version > chain.current.Version {
				return nil, ErrBadSnapshot
			}
			if entry.Kind != HistoryVerdict && entry.Kind != HistoryConclusion {
				return nil, ErrBadSnapshot
			}
		}
		restored.chains[id] = chain
	}

	seenOrder := make(map[string]bool, len(body.ChainOrder))
	for _, id := range body.ChainOrder {
		if seenOrder[id] {
			return nil, ErrBadSnapshot
		}
		if _, ok := body.Chains[id]; !ok {
			return nil, ErrBadSnapshot
		}
		seenOrder[id] = true
		restored.chainOrder = append(restored.chainOrder, id)
	}
	if len(restored.chainOrder) != len(restored.chains) {
		return nil, ErrBadSnapshot
	}

	for id, appeal := range body.Appeals {
		if id == "" || appeal.AppealID != id || appeal.VerdictID == "" {
			return nil, ErrBadSnapshot
		}
		chain, ok := restored.chains[appeal.VerdictID]
		if !ok || appeal.AnswerID != chain.answerID || appeal.VerdictVersion < 1 {
			return nil, ErrBadSnapshot
		}
		if appeal.VerdictVersion > chain.current.Version {
			return nil, ErrBadSnapshot
		}
		key := appealVersionKey(appeal.VerdictID, appeal.VerdictVersion)
		if _, exists := restored.appealKeys[key]; exists {
			return nil, ErrBadSnapshot
		}
		restored.appeals[id] = cloneAppeal(appeal)
		restored.appealKeys[key] = id
	}
	for _, chain := range restored.chains {
		for _, appealID := range chain.appealIDs {
			if _, ok := restored.appeals[appealID]; !ok {
				return nil, ErrBadSnapshot
			}
		}
	}
	if len(restored.appeals) != len(body.Appeals) {
		return nil, ErrBadSnapshot
	}

	for answerID, count := range body.Stats {
		if answerID == "" || count < 0 {
			return nil, ErrBadSnapshot
		}
		restored.stats[answerID] = count
	}
	for answerID, value := range body.Restored {
		if answerID == "" {
			return nil, ErrBadSnapshot
		}
		restored.restored[answerID] = value
	}
	for quotaID, known := range body.QuotaKnown {
		if quotaID == "" {
			return nil, ErrBadSnapshot
		}
		restored.quotaKnown[quotaID] = known
	}
	for quotaID, filled := range body.QuotaFilled {
		if quotaID == "" {
			return nil, ErrBadSnapshot
		}
		restored.quotaFilled[quotaID] = filled
	}
	for answerID := range restored.restored {
		if restored.stats[answerID] == 0 {
			return nil, ErrBadSnapshot
		}
	}

	return restored, nil
}

func validateRuleSet(version int, rules []InvalidRule) (RuleSet, error) {
	if version <= 0 {
		return RuleSet{}, ErrInvalidRuleSet
	}
	seen := make(map[string]struct{}, len(rules))
	validated := make([]InvalidRule, 0, len(rules))
	for _, rule := range rules {
		switch rule.RuleID {
		case RuleShortDuration, RuleStraightLine, RuleTrapWrong, RuleOpenTooShort:
		default:
			return RuleSet{}, ErrInvalidRuleSet
		}
		if rule.Points <= 0 {
			return RuleSet{}, ErrInvalidRuleSet
		}
		if _, exists := seen[rule.RuleID]; exists {
			return RuleSet{}, ErrInvalidRuleSet
		}
		seen[rule.RuleID] = struct{}{}
		validated = append(validated, rule)
	}
	return RuleSet{Version: version, Rules: validated}, nil
}

func (c *SurveyInvalidVerdictCase) nextVerdictIDLocked() string {
	for {
		c.nextVerdict++
		id := fmt.Sprintf("verdict-%d", c.nextVerdict)
		if _, exists := c.chains[id]; !exists {
			return id
		}
	}
}

func (c *SurveyInvalidVerdictCase) nextAppealIDLocked() string {
	for {
		c.nextAppeal++
		id := fmt.Sprintf("appeal-%d", c.nextAppeal)
		if _, exists := c.appeals[id]; !exists {
			return id
		}
	}
}

func appealVersionKey(verdictID string, version int) string {
	return fmt.Sprintf("%s\x00%d", verdictID, version)
}

func historyEntryFromVerdict(verdict Verdict, note string) HistoryEntry {
	return HistoryEntry{
		Version:     verdict.Version,
		Kind:        HistoryVerdict,
		State:       verdict.State,
		Score:       verdict.Score,
		RuleVersion: verdict.RuleVersion,
		Note:        note,
	}
}

func cloneAnswer(answer AnswerSnapshot) AnswerSnapshot {
	return answer
}

func cloneRuleSet(ruleSet RuleSet) RuleSet {
	cloned := RuleSet{
		Version: ruleSet.Version,
		Rules:   make([]InvalidRule, len(ruleSet.Rules)),
	}
	copy(cloned.Rules, ruleSet.Rules)
	return cloned
}

func cloneVerdict(verdict Verdict) Verdict {
	cloned := verdict
	cloned.Hits = make([]RuleHit, len(verdict.Hits))
	copy(cloned.Hits, verdict.Hits)
	return cloned
}

func cloneVerdicts(verdicts []Verdict) []Verdict {
	cloned := make([]Verdict, len(verdicts))
	for index, verdict := range verdicts {
		cloned[index] = cloneVerdict(verdict)
	}
	return cloned
}

func cloneHistory(history []HistoryEntry) []HistoryEntry {
	cloned := make([]HistoryEntry, len(history))
	copy(cloned, history)
	return cloned
}

func cloneAppeal(appeal Appeal) Appeal {
	return appeal
}
