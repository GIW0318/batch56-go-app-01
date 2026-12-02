package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidBranch    = errors.New("branch id must not be empty")
	ErrBranchExists     = errors.New("branch already registered")
	ErrUnknownBranch    = errors.New("branch is not registered")
	ErrInvalidCondition = errors.New("condition field, operator or version is invalid")
	ErrVersionNotFound  = errors.New("condition version has no rules")
	ErrInvalidInstance  = errors.New("instance id must not be empty")
	ErrNoMatch          = errors.New("no branch condition matched")
	ErrAmbiguous        = errors.New("more than one branch condition matched")
	ErrNotEvaluated     = errors.New("instance has no pending evaluation")
	ErrNotFrozen        = errors.New("instance has no frozen branch")
	ErrAlreadyFrozen    = errors.New("instance already has a frozen branch")
	ErrSameBranch       = errors.New("new branch equals the frozen branch")
	ErrSealed           = errors.New("branch snapshot is sealed")
	ErrUnknownInstance  = errors.New("instance not found")
	ErrNotAmbiguous     = errors.New("pending evaluation is not ambiguous")
)

// BranchCondition is one rule row of one condition version.
type BranchCondition struct {
	Version  int
	BranchID string
	Field    string
	Op       string
	Value    int64
}

// FormData is the submitted business form.
type FormData map[string]int64

// Evaluation is the outcome of evaluating one instance against a version.
type Evaluation struct {
	InstanceID string
	Version    int
	Candidates []string
	Selected   string
	NoMatch    bool
	Ambiguous  bool
	Frozen     bool
}

// FrozenBranch is the immutable branch snapshot of one instance.
type FrozenBranch struct {
	InstanceID       string
	BranchID         string
	ConditionVersion int
	InputDigest      string
	FrozenAt         int64
	Sealed           bool
	Revision         int
}

// SubmitResult is the outcome of a submit that froze a branch.
type SubmitResult struct {
	Frozen     FrozenBranch
	Candidates []string
}

// RejectReport records why a ticket was refused.
type RejectReport struct {
	InstanceID string
	Reason     string
	Candidates []string
}

// EvalExplanation explains which rule selected the frozen branch.
type EvalExplanation struct {
	InstanceID       string
	BranchID         string
	ConditionVersion int
	Field            string
	Op               string
	Value            int64
	InputDigest      string
}

// WorkflowBranchSnapshotter evaluates branch conditions once and freezes the
// result per workflow instance.
type WorkflowBranchSnapshotter struct {
	mu         sync.Mutex
	branches   map[string]Branch
	conditions map[int][]BranchCondition
	instances  map[string]*workflowInstance
}

// Branch is one registered approval branch.
type Branch struct {
	ID    string
	Name  string
	Level int
}

type pendingEvaluation struct {
	version    int
	candidates []string
	selected   string
	rule       BranchCondition
	digest     string
}

type workflowInstance struct {
	id               string
	state            string
	pending          *pendingEvaluation
	frozen           *FrozenBranch
	frozenRule       BranchCondition
	frozenCandidates []string
	rejectReason     string
	rejectCandidates []string
}

const (
	stateEvaluated = "evaluated"
	stateFrozen    = "frozen"
	stateRejected  = "rejected"
	stateSealed    = "sealed"
)

// NewWorkflowBranchSnapshotter builds an empty snapshotter.
func NewWorkflowBranchSnapshotter() *WorkflowBranchSnapshotter {
	return &WorkflowBranchSnapshotter{
		branches:   make(map[string]Branch),
		conditions: make(map[int][]BranchCondition),
		instances:  make(map[string]*workflowInstance),
	}
}

// RegisterBranch adds one approval branch.
func (s *WorkflowBranchSnapshotter) RegisterBranch(id, name string, level int) error {
	if id == "" {
		return ErrInvalidBranch
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.branches[id]; ok {
		return ErrBranchExists
	}
	s.branches[id] = Branch{ID: id, Name: name, Level: level}
	return nil
}

// RegisterCondition adds one rule row to a condition version.
func (s *WorkflowBranchSnapshotter) RegisterCondition(c BranchCondition) error {
	if c.Version <= 0 || c.Field == "" || !validOperator(c.Op) {
		return ErrInvalidCondition
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.branches[c.BranchID]; !ok || c.BranchID == "" {
		return ErrUnknownBranch
	}
	s.conditions[c.Version] = append(s.conditions[c.Version], c)
	return nil
}

// ListCandidates lists the branches whose conditions match a form.
func (s *WorkflowBranchSnapshotter) ListCandidates(version int, form FormData) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conditions, ok := s.conditions[version]
	if !ok || len(conditions) == 0 {
		return nil, ErrVersionNotFound
	}
	return matchingBranches(conditions, form), nil
}

// EvaluateBranch evaluates one instance and keeps the result pending.
func (s *WorkflowBranchSnapshotter) EvaluateBranch(instanceID string, form FormData, version int) (Evaluation, error) {
	if instanceID == "" {
		return Evaluation{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if inst, ok := s.instances[instanceID]; ok && inst.frozen != nil {
		return evaluationFromFrozen(inst), nil
	}

	candidates, selected, rule, digest, err := s.evaluate(version, form)
	evaluation := Evaluation{
		InstanceID: instanceID,
		Version:    version,
		Candidates: append([]string(nil), candidates...),
	}
	if err != nil {
		evaluation.NoMatch = errors.Is(err, ErrNoMatch)
		evaluation.Ambiguous = errors.Is(err, ErrAmbiguous)
		s.reject(instanceID, err, candidates)
		return evaluation, err
	}

	evaluation.Selected = selected
	inst := s.instances[instanceID]
	if inst == nil {
		inst = &workflowInstance{id: instanceID}
		s.instances[instanceID] = inst
	}
	inst.state = stateEvaluated
	inst.pending = &pendingEvaluation{
		version:    version,
		candidates: append([]string(nil), candidates...),
		selected:   selected,
		rule:       rule,
		digest:     digest,
	}
	inst.frozen = nil
	inst.frozenRule = BranchCondition{}
	inst.frozenCandidates = nil
	inst.rejectReason = ""
	inst.rejectCandidates = nil
	return evaluation, nil
}

// FreezeBranch freezes the pending evaluation of one instance.
func (s *WorkflowBranchSnapshotter) FreezeBranch(instanceID string, at int64) (FrozenBranch, error) {
	if instanceID == "" {
		return FrozenBranch{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	inst, ok := s.instances[instanceID]
	if !ok || inst.pending == nil {
		if ok && inst.frozen != nil {
			return FrozenBranch{}, ErrAlreadyFrozen
		}
		return FrozenBranch{}, ErrNotEvaluated
	}
	return s.freezeLocked(inst, at), nil
}

// Submit evaluates and freezes one instance in one atomic step.
func (s *WorkflowBranchSnapshotter) Submit(instanceID string, form FormData, version int, at int64) (SubmitResult, error) {
	if instanceID == "" {
		return SubmitResult{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if inst, ok := s.instances[instanceID]; ok && inst.frozen != nil {
		return SubmitResult{
			Frozen:     *inst.frozen,
			Candidates: append([]string(nil), inst.frozenCandidates...),
		}, nil
	}

	candidates, selected, rule, digest, err := s.evaluate(version, form)
	if err != nil {
		s.reject(instanceID, err, candidates)
		return SubmitResult{Candidates: append([]string(nil), candidates...)}, err
	}

	inst := s.instances[instanceID]
	if inst == nil {
		inst = &workflowInstance{id: instanceID}
		s.instances[instanceID] = inst
	}
	inst.state = stateEvaluated
	inst.pending = &pendingEvaluation{
		version:    version,
		candidates: append([]string(nil), candidates...),
		selected:   selected,
		rule:       rule,
		digest:     digest,
	}
	inst.frozen = nil
	inst.frozenRule = BranchCondition{}
	inst.frozenCandidates = nil
	inst.rejectReason = ""
	inst.rejectCandidates = nil
	frozen := s.freezeLocked(inst, at)
	return SubmitResult{
		Frozen:     frozen,
		Candidates: append([]string(nil), inst.frozenCandidates...),
	}, nil
}

// GetFrozen returns the frozen branch of one instance.
func (s *WorkflowBranchSnapshotter) GetFrozen(instanceID string) (FrozenBranch, error) {
	if instanceID == "" {
		return FrozenBranch{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.instances[instanceID]
	if !ok || inst.frozen == nil {
		return FrozenBranch{}, ErrNotFrozen
	}
	return *inst.frozen, nil
}

// AmendForm applies a form amendment without changing the frozen branch.
func (s *WorkflowBranchSnapshotter) AmendForm(instanceID string, form FormData) (FrozenBranch, error) {
	if instanceID == "" {
		return FrozenBranch{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.instances[instanceID]
	if !ok || inst.frozen == nil {
		return FrozenBranch{}, ErrNotFrozen
	}
	return *inst.frozen, nil
}

// ChangeBranch generates a new instance with an explicitly chosen branch.
func (s *WorkflowBranchSnapshotter) ChangeBranch(instanceID, newBranchID string, at int64) (FrozenBranch, error) {
	if instanceID == "" {
		return FrozenBranch{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	inst, ok := s.instances[instanceID]
	if !ok || inst.frozen == nil {
		return FrozenBranch{}, ErrNotFrozen
	}
	if inst.frozen.Sealed {
		return FrozenBranch{}, ErrSealed
	}
	if _, ok := s.branches[newBranchID]; !ok || newBranchID == "" {
		return FrozenBranch{}, ErrUnknownBranch
	}
	if newBranchID == inst.frozen.BranchID {
		return FrozenBranch{}, ErrSameBranch
	}

	revision := inst.frozen.Revision + 1
	newID := s.newInstanceID(instanceID, revision)
	frozen := FrozenBranch{
		InstanceID:       newID,
		BranchID:         newBranchID,
		ConditionVersion: inst.frozen.ConditionVersion,
		InputDigest:      inst.frozen.InputDigest,
		FrozenAt:         at,
		Revision:         revision,
	}
	candidates := []string{newBranchID}
	changed := &workflowInstance{
		id:               newID,
		state:            stateFrozen,
		frozen:           &frozen,
		frozenCandidates: append([]string(nil), candidates...),
	}
	if rule, ok := firstRuleForBranch(s.conditions[frozen.ConditionVersion], newBranchID); ok {
		changed.frozenRule = rule
	}
	s.instances[newID] = changed
	return frozen, nil
}

// ExplainEval explains which rule produced the frozen branch.
func (s *WorkflowBranchSnapshotter) ExplainEval(instanceID string) (EvalExplanation, error) {
	if instanceID == "" {
		return EvalExplanation{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	inst, ok := s.instances[instanceID]
	if !ok {
		return EvalExplanation{}, ErrNotFrozen
	}
	if inst.frozen != nil {
		return EvalExplanation{
			InstanceID:       instanceID,
			BranchID:         inst.frozen.BranchID,
			ConditionVersion: inst.frozen.ConditionVersion,
			Field:            inst.frozenRule.Field,
			Op:               inst.frozenRule.Op,
			Value:            inst.frozenRule.Value,
			InputDigest:      inst.frozen.InputDigest,
		}, nil
	}
	if inst.pending != nil {
		return EvalExplanation{
			InstanceID:       instanceID,
			BranchID:         inst.pending.selected,
			ConditionVersion: inst.pending.version,
			Field:            inst.pending.rule.Field,
			Op:               inst.pending.rule.Op,
			Value:            inst.pending.rule.Value,
			InputDigest:      inst.pending.digest,
		}, nil
	}
	return EvalExplanation{}, ErrNotFrozen
}

// RejectAmbiguous refuses a ticket whose pending evaluation is ambiguous.
func (s *WorkflowBranchSnapshotter) RejectAmbiguous(instanceID string) (RejectReport, error) {
	if instanceID == "" {
		return RejectReport{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	inst, ok := s.instances[instanceID]
	if !ok || inst.rejectReason != "ambiguous" {
		return RejectReport{}, ErrNotAmbiguous
	}
	inst.state = stateRejected
	return RejectReport{
		InstanceID: instanceID,
		Reason:     "more than one branch condition matched",
		Candidates: append([]string(nil), inst.rejectCandidates...),
	}, nil
}

// SealBranch seals the frozen branch snapshot.
func (s *WorkflowBranchSnapshotter) SealBranch(instanceID string, at int64) (FrozenBranch, error) {
	if instanceID == "" {
		return FrozenBranch{}, ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	inst, ok := s.instances[instanceID]
	if !ok || inst.frozen == nil {
		return FrozenBranch{}, ErrNotFrozen
	}
	if inst.frozen.Sealed {
		return *inst.frozen, nil
	}
	inst.frozen.Sealed = true
	inst.state = stateSealed
	return *inst.frozen, nil
}

// InstanceState reports the lifecycle state of one instance.
func (s *WorkflowBranchSnapshotter) InstanceState(instanceID string) (string, error) {
	if instanceID == "" {
		return "", ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.instances[instanceID]
	if !ok {
		return "", ErrUnknownInstance
	}
	return inst.state, nil
}

// FormDigest returns the frozen input digest of one instance.
func (s *WorkflowBranchSnapshotter) FormDigest(instanceID string) (string, error) {
	if instanceID == "" {
		return "", ErrInvalidInstance
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.instances[instanceID]
	if !ok {
		return "", ErrNotFrozen
	}
	if inst.frozen != nil {
		return inst.frozen.InputDigest, nil
	}
	if inst.pending != nil {
		return inst.pending.digest, nil
	}
	return "", ErrNotFrozen
}

func (s *WorkflowBranchSnapshotter) evaluate(version int, form FormData) ([]string, string, BranchCondition, string, error) {
	conditions, ok := s.conditions[version]
	if !ok || len(conditions) == 0 {
		return nil, "", BranchCondition{}, "", ErrVersionNotFound
	}
	candidates := matchingBranches(conditions, form)
	digest := digestForm(form)
	switch len(candidates) {
	case 0:
		return candidates, "", BranchCondition{}, digest, ErrNoMatch
	case 1:
	default:
		return candidates, "", BranchCondition{}, digest, ErrAmbiguous
	}
	selected := candidates[0]
	rule, _ := firstMatchingRule(conditions, selected, form)
	return candidates, selected, rule, digest, nil
}

func (s *WorkflowBranchSnapshotter) freezeLocked(inst *workflowInstance, at int64) FrozenBranch {
	pending := inst.pending
	frozen := FrozenBranch{
		InstanceID:       inst.id,
		BranchID:         pending.selected,
		ConditionVersion: pending.version,
		InputDigest:      pending.digest,
		FrozenAt:         at,
		Revision:         1,
	}
	inst.frozen = &frozen
	inst.frozenRule = pending.rule
	inst.frozenCandidates = append([]string(nil), pending.candidates...)
	inst.pending = nil
	inst.state = stateFrozen
	return frozen
}

func (s *WorkflowBranchSnapshotter) reject(instanceID string, cause error, candidates []string) {
	inst := s.instances[instanceID]
	if inst == nil {
		inst = &workflowInstance{id: instanceID}
		s.instances[instanceID] = inst
	}
	inst.state = stateRejected
	inst.pending = nil
	inst.frozen = nil
	inst.frozenRule = BranchCondition{}
	inst.frozenCandidates = nil
	inst.rejectCandidates = append([]string(nil), candidates...)
	switch {
	case errors.Is(cause, ErrAmbiguous):
		inst.rejectReason = "ambiguous"
	case errors.Is(cause, ErrNoMatch):
		inst.rejectReason = "no_match"
	case errors.Is(cause, ErrVersionNotFound):
		inst.rejectReason = "version_not_found"
	default:
		inst.rejectReason = "evaluation_failed"
	}
}

func (s *WorkflowBranchSnapshotter) newInstanceID(base string, revision int) string {
	root := fmt.Sprintf("%s-rev-%d", base, revision)
	id := root
	for n := 2; ; n++ {
		if _, exists := s.instances[id]; !exists {
			return id
		}
		id = fmt.Sprintf("%s-%d", root, n)
	}
}

func evaluationFromFrozen(inst *workflowInstance) Evaluation {
	return Evaluation{
		InstanceID: inst.frozen.InstanceID,
		Version:    inst.frozen.ConditionVersion,
		Candidates: append([]string(nil), inst.frozenCandidates...),
		Selected:   inst.frozen.BranchID,
		Frozen:     true,
	}
}

func matchingBranches(conditions []BranchCondition, form FormData) []string {
	seen := make(map[string]struct{})
	candidates := make([]string, 0, len(conditions))
	for _, condition := range conditions {
		if conditionMatches(condition, form) {
			if _, ok := seen[condition.BranchID]; ok {
				continue
			}
			seen[condition.BranchID] = struct{}{}
			candidates = append(candidates, condition.BranchID)
		}
	}
	sort.Strings(candidates)
	return candidates
}

func firstMatchingRule(conditions []BranchCondition, branchID string, form FormData) (BranchCondition, bool) {
	for _, condition := range conditions {
		if condition.BranchID == branchID && conditionMatches(condition, form) {
			return condition, true
		}
	}
	return BranchCondition{}, false
}

func firstRuleForBranch(conditions []BranchCondition, branchID string) (BranchCondition, bool) {
	for _, condition := range conditions {
		if condition.BranchID == branchID {
			return condition, true
		}
	}
	return BranchCondition{}, false
}

func conditionMatches(condition BranchCondition, form FormData) bool {
	actual, ok := form[condition.Field]
	if !ok {
		return false
	}
	switch condition.Op {
	case ">=":
		return actual >= condition.Value
	case ">":
		return actual > condition.Value
	case "<=":
		return actual <= condition.Value
	case "<":
		return actual < condition.Value
	case "==":
		return actual == condition.Value
	default:
		return false
	}
}

func validOperator(op string) bool {
	switch op {
	case ">=", ">", "<=", "<", "==":
		return true
	default:
		return false
	}
}

func digestForm(form FormData) string {
	type entry struct {
		Key   string `json:"key"`
		Value int64  `json:"value"`
	}
	entries := make([]entry, 0, len(form))
	for key, value := range form {
		entries = append(entries, entry{Key: key, Value: value})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
	payload, _ := json.Marshal(entries)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
