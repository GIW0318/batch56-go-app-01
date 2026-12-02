package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// 分步开通相关的错误码。
var (
	ErrNotImplemented   = errors.New("not implemented")
	ErrInvalidPlan      = errors.New("invalid stage plan")
	ErrInvalidStage     = errors.New("invalid stage")
	ErrStageState       = errors.New("invalid stage state")
	ErrStageNotIssued   = errors.New("stage not ready for passport")
	ErrPassportNotFound = errors.New("stage passport not found")
	ErrPassportConsumed = errors.New("stage passport already consumed")
	ErrPassportVoid     = errors.New("stage passport not consumable")
	ErrNothingToResume  = errors.New("nothing to resume")
	ErrBadSnapshot      = errors.New("bad snapshot")
)

// 阶段状态。
const (
	StagePending     = "pending"
	StageRunning     = "running"
	StageIssued      = "issued"
	StageConsumed    = "consumed"
	StageInterrupted = "interrupted"
	StageRolledBack  = "rolled_back"
)

// 凭证状态。
const (
	PassportIssued   = "issued"
	PassportConsumed = "consumed"
	PassportVoid     = "void"
)

// 能力包状态。
const (
	CapabilityEnabled  = "enabled"
	CapabilityReadOnly = "read_only"
)

// StageSpec 描述一个开通阶段。
type StageSpec struct {
	No         int
	Name       string
	Capability string
}

// StageView 是阶段状态的只读视图。
type StageView struct {
	No         int
	Name       string
	State      string
	PassportID string
}

// Passport 是阶段完成时签发的凭证。
type Passport struct {
	ID              string
	StageNo         int
	MaterialVersion string
	Artifact        string
	Status          string
	IssuedAt        time.Time
}

// Capability 是阶段开通出的能力包。
type Capability struct {
	Name     string
	StageNo  int
	State    string
	Artifact string
}

// Residue 是回滚后登记的能力残留。
type Residue struct {
	Capability string
	StageNo    int
	Reason     string
}

// ResumePoint 是断点重入的位置。
type ResumePoint struct {
	NextStage    int
	LastConsumed int
}

// RollbackResult 是回滚结果。
type RollbackResult struct {
	StageNo    int
	Capability string
	State      string
	Residue    Residue
}

type stageRecord struct {
	spec           StageSpec
	state          string
	passportID     string
	rollbackReason string
	rollbackCount  int
}

type passportRecord struct {
	passport    Passport
	planVersion int
	consumedAt  time.Time
	voidedAt    time.Time
	voidReason  string
}

type capabilityRecord struct {
	capability Capability
}

type residueRecord struct {
	residue    Residue
	at         time.Time
	passportID string
}

// OnboardingStagePassport 管理固定阶段链的阶段凭证与断点重入。
type OnboardingStagePassport struct {
	mu sync.Mutex

	onboardingID    string
	planned         bool
	planVersion     int
	stages          []stageRecord
	passports       []passportRecord
	capabilities    []capabilityRecord
	residues        []residueRecord
	interrupted     bool
	interruptedAt   time.Time
	nextPassportSeq int
}

// NewOnboardingStagePassport 创建一个分步开通管理器。
func NewOnboardingStagePassport(onboardingID string) *OnboardingStagePassport {
	return &OnboardingStagePassport{
		onboardingID:    onboardingID,
		nextPassportSeq: 1,
	}
}

// PlanStages 设定固定的阶段序列。
//
// 首次计划会被完整保存。后续只允许在同一阶段号链上修订尚未消费阶段的
// 元数据；修订会提升计划版本并作废此前未消费的凭证。已经消费或回滚的
// 阶段元数据不能再变，避免历史能力与当前计划失去对应关系。
func (o *OnboardingStagePassport) PlanStages(stages []StageSpec) error {
	if !validPlan(stages) {
		return ErrInvalidPlan
	}
	next := cloneSpecs(stages)

	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		o.stages = make([]stageRecord, len(next))
		for i, spec := range next {
			o.stages[i] = stageRecord{spec: spec, state: StagePending}
		}
		o.planned = true
		o.planVersion = 1
		return nil
	}

	if plansEqual(o.stages, next) {
		return nil
	}
	if len(next) != len(o.stages) || o.interrupted {
		return ErrStageState
	}

	for i, stage := range o.stages {
		if stage.state == StageRunning {
			return ErrStageState
		}
		hasOpenedCapability := o.capabilityIndexLocked(stage.spec.No) >= 0
		if (stage.state == StageConsumed || stage.state == StageRolledBack ||
			hasOpenedCapability) && !specsEqual(stage.spec, next[i]) {
			return ErrStageState
		}
	}

	o.planVersion++
	for i := range o.stages {
		o.stages[i].spec = next[i]
	}
	for i := range o.stages {
		if o.stages[i].state != StageIssued {
			continue
		}
		if p := o.findPassportLocked(o.stages[i].passportID); p != nil {
			o.voidPassportLocked(p, "plan_changed", time.Now())
		}
		o.stages[i].state = StagePending
		o.stages[i].passportID = ""
	}
	return nil
}

// Stages 返回阶段序列。
func (o *OnboardingStagePassport) Stages() []StageSpec {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return []StageSpec{}
	}
	out := make([]StageSpec, len(o.stages))
	for i := range o.stages {
		out[i] = o.stages[i].spec
	}
	return out
}

// StartStage 开始一个阶段。
func (o *OnboardingStagePassport) StartStage(no int, at time.Time) (StageView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return StageView{}, ErrInvalidPlan
	}
	idx := o.stageIndexLocked(no)
	if idx < 0 {
		return StageView{}, ErrInvalidStage
	}

	stage := &o.stages[idx]
	switch stage.state {
	case StagePending:
		if no > 1 && !o.hasConsumedPassportLocked(no-1) {
			return StageView{}, ErrStageState
		}
	case StageRolledBack:
		if no > 1 && !o.hasConsumedPassportLocked(no-1) {
			return StageView{}, ErrStageState
		}
	default:
		return StageView{}, ErrStageState
	}

	stage.state = StageRunning
	return o.stageViewLocked(idx), nil
}

// IssuePassport 为执行中的阶段签发凭证。
func (o *OnboardingStagePassport) IssuePassport(no int, materialVersion, artifact string, at time.Time) (Passport, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return Passport{}, ErrInvalidPlan
	}
	idx := o.stageIndexLocked(no)
	if idx < 0 {
		return Passport{}, ErrInvalidStage
	}
	if strings.TrimSpace(materialVersion) == "" || strings.TrimSpace(artifact) == "" {
		return Passport{}, ErrStageNotIssued
	}
	if o.stages[idx].state != StageRunning {
		return Passport{}, ErrStageNotIssued
	}

	passport := Passport{
		ID:              o.nextPassportIDLocked(),
		StageNo:         no,
		MaterialVersion: materialVersion,
		Artifact:        artifact,
		Status:          PassportIssued,
		IssuedAt:        at,
	}
	o.passports = append(o.passports, passportRecord{
		passport:    passport,
		planVersion: o.planVersion,
	})
	o.stages[idx].state = StageIssued
	o.stages[idx].passportID = passport.ID
	return passport, nil
}

// ConsumePassport 消费凭证并开通能力包。
func (o *OnboardingStagePassport) ConsumePassport(passportID string, at time.Time) (Capability, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	pidx := o.passportIndexLocked(passportID)
	if pidx < 0 {
		return Capability{}, ErrPassportNotFound
	}
	if !o.planned {
		return Capability{}, ErrInvalidPlan
	}
	record := &o.passports[pidx]
	switch record.passport.Status {
	case PassportConsumed:
		return Capability{}, ErrPassportConsumed
	case PassportVoid:
		return Capability{}, ErrPassportVoid
	case PassportIssued:
	default:
		return Capability{}, ErrPassportVoid
	}

	sidx := o.stageIndexLocked(record.passport.StageNo)
	if sidx < 0 ||
		record.planVersion != o.planVersion ||
		o.stages[sidx].state != StageIssued ||
		o.stages[sidx].passportID != passportID {
		return Capability{}, ErrPassportVoid
	}
	if record.passport.StageNo > 1 && !o.hasConsumedPassportLocked(record.passport.StageNo-1) {
		return Capability{}, ErrPassportVoid
	}

	record.passport.Status = PassportConsumed
	record.consumedAt = at
	o.stages[sidx].state = StageConsumed

	capability := Capability{
		Name:     o.stages[sidx].spec.Capability,
		StageNo:  record.passport.StageNo,
		State:    CapabilityEnabled,
		Artifact: record.passport.Artifact,
	}
	if cidx := o.capabilityIndexLocked(record.passport.StageNo); cidx >= 0 {
		o.capabilities[cidx].capability = capability
	} else {
		o.capabilities = append(o.capabilities, capabilityRecord{capability: capability})
	}
	return capability, nil
}

// Interrupt 中断当前开通。
func (o *OnboardingStagePassport) Interrupt(at time.Time) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return ErrInvalidPlan
	}
	if o.interrupted {
		return nil
	}

	interruptedAny := false
	for i := range o.stages {
		stage := &o.stages[i]
		switch stage.state {
		case StageRunning, StageIssued:
			stage.state = StageInterrupted
			interruptedAny = true
		}
	}
	for i := range o.passports {
		record := &o.passports[i]
		if record.passport.Status == PassportIssued {
			o.voidPassportLocked(record, "interrupted", at)
		}
	}
	if !interruptedAny {
		return ErrStageState
	}

	o.interrupted = true
	o.interruptedAt = at
	return nil
}

// Resume 从最后一个已消费凭证之后重入。
func (o *OnboardingStagePassport) Resume(at time.Time) (ResumePoint, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.interrupted {
		return ResumePoint{}, ErrNothingToResume
	}

	lastConsumed := o.lastConsumedStageLocked()
	point := ResumePoint{
		NextStage:    lastConsumed + 1,
		LastConsumed: lastConsumed,
	}
	for i := range o.stages {
		if o.stages[i].state != StageInterrupted {
			continue
		}
		o.stages[i].state = StagePending
		o.stages[i].passportID = ""
	}
	o.interrupted = false
	o.interruptedAt = time.Time{}
	return point, nil
}

// Rollback 回滚某个已消费阶段。
func (o *OnboardingStagePassport) Rollback(stageNo int, reason string, at time.Time) (RollbackResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return RollbackResult{}, ErrInvalidPlan
	}
	idx := o.stageIndexLocked(stageNo)
	if idx < 0 {
		return RollbackResult{}, ErrInvalidStage
	}
	if o.stages[idx].state != StageConsumed {
		return RollbackResult{}, ErrStageState
	}
	cidx := o.capabilityIndexLocked(stageNo)
	if cidx < 0 || o.capabilities[cidx].capability.State != CapabilityEnabled {
		return RollbackResult{}, ErrStageState
	}

	capability := &o.capabilities[cidx].capability
	capability.State = CapabilityReadOnly
	o.stages[idx].state = StageRolledBack
	o.stages[idx].rollbackReason = reason
	o.stages[idx].rollbackCount++

	residue := Residue{
		Capability: capability.Name,
		StageNo:    stageNo,
		Reason:     reason,
	}
	o.residues = append(o.residues, residueRecord{
		residue:    residue,
		at:         at,
		passportID: o.stages[idx].passportID,
	})
	return RollbackResult{
		StageNo:    stageNo,
		Capability: capability.Name,
		State:      capability.State,
		Residue:    residue,
	}, nil
}

// StageState 返回阶段状态。
func (o *OnboardingStagePassport) StageState(no int) (StageView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !o.planned {
		return StageView{}, ErrInvalidPlan
	}
	idx := o.stageIndexLocked(no)
	if idx < 0 {
		return StageView{}, ErrInvalidStage
	}
	return o.stageViewLocked(idx), nil
}

// Passports 返回全部凭证。
func (o *OnboardingStagePassport) Passports() []Passport {
	o.mu.Lock()
	defer o.mu.Unlock()

	out := make([]Passport, len(o.passports))
	for i := range o.passports {
		out[i] = o.passports[i].passport
	}
	return out
}

// Capabilities 返回全部能力包。
func (o *OnboardingStagePassport) Capabilities() []Capability {
	o.mu.Lock()
	defer o.mu.Unlock()

	out := make([]Capability, len(o.capabilities))
	for i := range o.capabilities {
		out[i] = o.capabilities[i].capability
	}
	return out
}

// Residues 返回回滚残留清单。
func (o *OnboardingStagePassport) Residues() []Residue {
	o.mu.Lock()
	defer o.mu.Unlock()

	out := make([]Residue, len(o.residues))
	for i := range o.residues {
		out[i] = o.residues[i].residue
	}
	return out
}

// StageResidues 返回指定阶段的回滚残留，按登记顺序排列。
func (o *OnboardingStagePassport) StageResidues(no int) []Residue {
	o.mu.Lock()
	defer o.mu.Unlock()

	out := make([]Residue, 0)
	for i := range o.residues {
		if o.residues[i].residue.StageNo == no {
			out = append(out, o.residues[i].residue)
		}
	}
	return out
}

const snapshotVersion = 1

type stageSnapshot struct {
	No             int    `json:"no"`
	Name           string `json:"name"`
	Capability     string `json:"capability"`
	State          string `json:"state"`
	PassportID     string `json:"passportID"`
	RollbackReason string `json:"rollbackReason,omitempty"`
	RollbackCount  int    `json:"rollbackCount,omitempty"`
}

type passportSnapshot struct {
	Passport
	PlanVersion int       `json:"planVersion"`
	ConsumedAt  time.Time `json:"consumedAt,omitempty"`
	VoidedAt    time.Time `json:"voidedAt,omitempty"`
	VoidReason  string    `json:"voidReason,omitempty"`
}

type residueSnapshot struct {
	Residue
	At         time.Time `json:"at,omitempty"`
	PassportID string    `json:"passportID,omitempty"`
}

type onboardingSnapshot struct {
	Version         int                `json:"version"`
	OnboardingID    string             `json:"onboardingID"`
	Planned         bool               `json:"planned"`
	PlanVersion     int                `json:"planVersion"`
	NextPassportSeq int                `json:"nextPassportSeq"`
	Interrupted     bool               `json:"interrupted"`
	InterruptedAt   time.Time          `json:"interruptedAt,omitempty"`
	Stages          []stageSnapshot    `json:"stages"`
	Passports       []passportSnapshot `json:"passports"`
	Capabilities    []Capability       `json:"capabilities"`
	Residues        []residueSnapshot  `json:"residues"`
}

// Snapshot 导出阶段、凭证、能力包与残留。
func (o *OnboardingStagePassport) Snapshot() ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	snapshot := onboardingSnapshot{
		Version:         snapshotVersion,
		OnboardingID:    o.onboardingID,
		Planned:         o.planned,
		PlanVersion:     o.planVersion,
		NextPassportSeq: o.nextPassportSeq,
		Interrupted:     o.interrupted,
		InterruptedAt:   o.interruptedAt,
		Stages:          make([]stageSnapshot, len(o.stages)),
		Passports:       make([]passportSnapshot, len(o.passports)),
		Capabilities:    make([]Capability, len(o.capabilities)),
		Residues:        make([]residueSnapshot, len(o.residues)),
	}
	for i := range o.stages {
		stage := o.stages[i]
		snapshot.Stages[i] = stageSnapshot{
			No:             stage.spec.No,
			Name:           stage.spec.Name,
			Capability:     stage.spec.Capability,
			State:          stage.state,
			PassportID:     stage.passportID,
			RollbackReason: stage.rollbackReason,
			RollbackCount:  stage.rollbackCount,
		}
	}
	for i := range o.passports {
		passport := o.passports[i]
		snapshot.Passports[i] = passportSnapshot{
			Passport:    passport.passport,
			PlanVersion: passport.planVersion,
			ConsumedAt:  passport.consumedAt,
			VoidedAt:    passport.voidedAt,
			VoidReason:  passport.voidReason,
		}
	}
	for i := range o.capabilities {
		snapshot.Capabilities[i] = o.capabilities[i].capability
	}
	for i := range o.residues {
		residue := o.residues[i]
		snapshot.Residues[i] = residueSnapshot{
			Residue:    residue.residue,
			At:         residue.at,
			PassportID: residue.passportID,
		}
	}
	return json.Marshal(snapshot)
}

// Restore 从快照恢复。
func (o *OnboardingStagePassport) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot onboardingSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := snapshot.validate(); err != nil {
		return ErrBadSnapshot
	}

	stages, passports, capabilities, residues := snapshot.records()

	o.mu.Lock()
	defer o.mu.Unlock()

	o.planned = snapshot.Planned
	o.planVersion = snapshot.PlanVersion
	o.stages = stages
	o.passports = passports
	o.capabilities = capabilities
	o.residues = residues
	o.interrupted = snapshot.Interrupted
	o.interruptedAt = snapshot.InterruptedAt
	o.nextPassportSeq = snapshot.NextPassportSeq
	if o.nextPassportSeq < len(o.passports)+1 {
		o.nextPassportSeq = len(o.passports) + 1
	}
	if snapshot.OnboardingID != "" && o.onboardingID == "" {
		o.onboardingID = snapshot.OnboardingID
	}
	return nil
}

func validPlan(stages []StageSpec) bool {
	if len(stages) == 0 {
		return false
	}
	names := make(map[string]struct{}, len(stages))
	capabilities := make(map[string]struct{}, len(stages))
	for i, stage := range stages {
		if stage.No != i+1 ||
			strings.TrimSpace(stage.Name) == "" ||
			strings.TrimSpace(stage.Capability) == "" {
			return false
		}
		if _, exists := names[stage.Name]; exists {
			return false
		}
		if _, exists := capabilities[stage.Capability]; exists {
			return false
		}
		names[stage.Name] = struct{}{}
		capabilities[stage.Capability] = struct{}{}
	}
	return true
}

func cloneSpecs(stages []StageSpec) []StageSpec {
	out := make([]StageSpec, len(stages))
	copy(out, stages)
	return out
}

func specsEqual(a, b StageSpec) bool {
	return a.No == b.No && a.Name == b.Name && a.Capability == b.Capability
}

func plansEqual(current []stageRecord, next []StageSpec) bool {
	if len(current) != len(next) {
		return false
	}
	for i := range current {
		if !specsEqual(current[i].spec, next[i]) {
			return false
		}
	}
	return true
}

func (o *OnboardingStagePassport) stageIndexLocked(no int) int {
	if no < 1 || no > len(o.stages) {
		return -1
	}
	idx := no - 1
	if o.stages[idx].spec.No != no {
		return -1
	}
	return idx
}

func (o *OnboardingStagePassport) passportIndexLocked(id string) int {
	if id == "" {
		return -1
	}
	for i := range o.passports {
		if o.passports[i].passport.ID == id {
			return i
		}
	}
	return -1
}

func (o *OnboardingStagePassport) findPassportLocked(id string) *passportRecord {
	idx := o.passportIndexLocked(id)
	if idx < 0 {
		return nil
	}
	return &o.passports[idx]
}

func (o *OnboardingStagePassport) capabilityIndexLocked(stageNo int) int {
	for i := range o.capabilities {
		if o.capabilities[i].capability.StageNo == stageNo {
			return i
		}
	}
	return -1
}

func (o *OnboardingStagePassport) hasConsumedPassportLocked(stageNo int) bool {
	for i := len(o.passports) - 1; i >= 0; i-- {
		passport := o.passports[i]
		if passport.passport.StageNo == stageNo &&
			passport.passport.Status == PassportConsumed {
			return true
		}
	}
	return false
}

func (o *OnboardingStagePassport) lastConsumedStageLocked() int {
	last := 0
	for i := range o.passports {
		passport := o.passports[i]
		if passport.passport.Status != PassportConsumed {
			continue
		}
		if passport.passport.StageNo > last {
			last = passport.passport.StageNo
		}
	}
	return last
}

func (o *OnboardingStagePassport) stageViewLocked(idx int) StageView {
	stage := o.stages[idx]
	return StageView{
		No:         stage.spec.No,
		Name:       stage.spec.Name,
		State:      stage.state,
		PassportID: stage.passportID,
	}
}

func (o *OnboardingStagePassport) voidPassportLocked(record *passportRecord, reason string, at time.Time) {
	if record == nil || record.passport.Status != PassportIssued {
		return
	}
	record.passport.Status = PassportVoid
	record.voidedAt = at
	record.voidReason = reason
}

func (o *OnboardingStagePassport) nextPassportIDLocked() string {
	id := fmt.Sprintf("%s-%d-%d", o.onboardingID, o.planVersion, o.nextPassportSeq)
	for o.passportIndexLocked(id) >= 0 {
		o.nextPassportSeq++
		id = fmt.Sprintf("%s-%d-%d", o.onboardingID, o.planVersion, o.nextPassportSeq)
	}
	o.nextPassportSeq++
	return id
}

func (s *onboardingSnapshot) validate() error {
	if s.Version != snapshotVersion || s.PlanVersion < 0 || s.NextPassportSeq < 0 {
		return ErrBadSnapshot
	}
	if !s.Planned {
		if len(s.Stages) != 0 || len(s.Passports) != 0 ||
			len(s.Capabilities) != 0 || len(s.Residues) != 0 ||
			s.Interrupted {
			return ErrBadSnapshot
		}
		return nil
	}
	if len(s.Stages) == 0 || s.PlanVersion < 1 {
		return ErrBadSnapshot
	}

	specs := make([]StageSpec, len(s.Stages))
	for i, stage := range s.Stages {
		specs[i] = StageSpec{
			No:         stage.No,
			Name:       stage.Name,
			Capability: stage.Capability,
		}
		if !validStageState(stage.State) || stage.RollbackCount < 0 {
			return ErrBadSnapshot
		}
	}
	if !validPlan(specs) {
		return ErrBadSnapshot
	}
	hasInterruptedStage := false
	for _, stage := range s.Stages {
		if stage.State == StageInterrupted {
			hasInterruptedStage = true
			break
		}
	}
	if hasInterruptedStage != s.Interrupted {
		return ErrBadSnapshot
	}

	passportByID := make(map[string]passportSnapshot, len(s.Passports))
	passportByStage := make(map[int][]passportSnapshot, len(s.Stages))
	for _, passport := range s.Passports {
		if passport.ID == "" || passport.StageNo < 1 || passport.StageNo > len(s.Stages) {
			return ErrBadSnapshot
		}
		if _, exists := passportByID[passport.ID]; exists {
			return ErrBadSnapshot
		}
		if !validPassportStatus(passport.Status) || passport.PlanVersion < 1 {
			return ErrBadSnapshot
		}
		passportByID[passport.ID] = passport
		passportByStage[passport.StageNo] = append(passportByStage[passport.StageNo], passport)
	}

	for _, stage := range s.Stages {
		switch stage.State {
		case StageIssued:
			if stage.PassportID == "" {
				return ErrBadSnapshot
			}
			passport, ok := passportByID[stage.PassportID]
			if !ok || passport.StageNo != stage.No ||
				passport.Status != PassportIssued ||
				passport.PlanVersion != s.PlanVersion {
				return ErrBadSnapshot
			}
		case StageConsumed, StageRolledBack:
			if stage.PassportID == "" {
				return ErrBadSnapshot
			}
			passport, ok := passportByID[stage.PassportID]
			if !ok || passport.StageNo != stage.No ||
				passport.Status != PassportConsumed {
				return ErrBadSnapshot
			}
		case StagePending:
			if stage.PassportID != "" {
				return ErrBadSnapshot
			}
		case StageRunning:
			if stage.PassportID != "" {
				passport, ok := passportByID[stage.PassportID]
				if !ok || passport.StageNo != stage.No ||
					passport.Status != PassportConsumed {
					return ErrBadSnapshot
				}
			}
		case StageInterrupted:
			if stage.PassportID != "" {
				passport, ok := passportByID[stage.PassportID]
				if !ok || passport.StageNo != stage.No ||
					(passport.Status != PassportVoid &&
						passport.Status != PassportConsumed) {
					return ErrBadSnapshot
				}
			}
		}
		if stage.PassportID != "" {
			passport, ok := passportByID[stage.PassportID]
			if !ok || passport.StageNo != stage.No {
				return ErrBadSnapshot
			}
		}
	}
	for _, stagePassports := range passportByStage {
		issued := 0
		for _, passport := range stagePassports {
			if passport.Status == PassportIssued {
				issued++
				stage := s.Stages[passport.StageNo-1]
				if stage.State != StageIssued ||
					stage.PassportID != passport.ID ||
					passport.PlanVersion != s.PlanVersion {
					return ErrBadSnapshot
				}
			}
		}
		if issued > 1 {
			return ErrBadSnapshot
		}
	}

	capabilityByStage := make(map[int]Capability, len(s.Capabilities))
	capabilityByName := make(map[string]struct{}, len(s.Capabilities))
	for _, capability := range s.Capabilities {
		if capability.StageNo < 1 || capability.StageNo > len(s.Stages) ||
			!validCapabilityState(capability.State) ||
			strings.TrimSpace(capability.Name) == "" {
			return ErrBadSnapshot
		}
		if _, exists := capabilityByStage[capability.StageNo]; exists {
			return ErrBadSnapshot
		}
		if _, exists := capabilityByName[capability.Name]; exists {
			return ErrBadSnapshot
		}
		capabilityByStage[capability.StageNo] = capability
		capabilityByName[capability.Name] = struct{}{}
	}
	for _, passport := range s.Passports {
		if passport.Status != PassportConsumed {
			continue
		}
		capability, ok := capabilityByStage[passport.StageNo]
		if !ok {
			return ErrBadSnapshot
		}
		stage := s.Stages[passport.StageNo-1]
		if stage.State == StagePending && capability.State != CapabilityReadOnly {
			return ErrBadSnapshot
		}
	}

	for _, stage := range s.Stages {
		if stage.State == StageConsumed || stage.State == StageRolledBack {
			capability, ok := capabilityByStage[stage.No]
			if !ok {
				return ErrBadSnapshot
			}
			if stage.State == StageRolledBack && capability.State != CapabilityReadOnly {
				return ErrBadSnapshot
			}
			if stage.State == StageConsumed && capability.State != CapabilityEnabled {
				return ErrBadSnapshot
			}
		}
	}
	for stageNo, capability := range capabilityByStage {
		if capability.Name != s.Stages[stageNo-1].Capability {
			return ErrBadSnapshot
		}
	}
	for _, residue := range s.Residues {
		if residue.StageNo < 1 || residue.StageNo > len(s.Stages) ||
			strings.TrimSpace(residue.Capability) == "" {
			return ErrBadSnapshot
		}
		if _, ok := capabilityByStage[residue.StageNo]; !ok {
			return ErrBadSnapshot
		}
		if capabilityByStage[residue.StageNo].Name != residue.Capability {
			return ErrBadSnapshot
		}
	}
	return nil
}

func (s *onboardingSnapshot) records() ([]stageRecord, []passportRecord, []capabilityRecord, []residueRecord) {
	stages := make([]stageRecord, len(s.Stages))
	for i, stage := range s.Stages {
		stages[i] = stageRecord{
			spec: StageSpec{
				No:         stage.No,
				Name:       stage.Name,
				Capability: stage.Capability,
			},
			state:          stage.State,
			passportID:     stage.PassportID,
			rollbackReason: stage.RollbackReason,
			rollbackCount:  stage.RollbackCount,
		}
	}
	passports := make([]passportRecord, len(s.Passports))
	for i, passport := range s.Passports {
		passports[i] = passportRecord{
			passport:    passport.Passport,
			planVersion: passport.PlanVersion,
			consumedAt:  passport.ConsumedAt,
			voidedAt:    passport.VoidedAt,
			voidReason:  passport.VoidReason,
		}
	}
	capabilities := make([]capabilityRecord, len(s.Capabilities))
	for i, capability := range s.Capabilities {
		capabilities[i] = capabilityRecord{capability: capability}
	}
	residues := make([]residueRecord, len(s.Residues))
	for i, residue := range s.Residues {
		residues[i] = residueRecord{
			residue:    residue.Residue,
			at:         residue.At,
			passportID: residue.PassportID,
		}
	}
	return stages, passports, capabilities, residues
}

func validStageState(state string) bool {
	switch state {
	case StagePending, StageRunning, StageIssued, StageConsumed, StageInterrupted, StageRolledBack:
		return true
	default:
		return false
	}
}

func validPassportStatus(status string) bool {
	switch status {
	case PassportIssued, PassportConsumed, PassportVoid:
		return true
	default:
		return false
	}
}

func validCapabilityState(state string) bool {
	switch state {
	case CapabilityEnabled, CapabilityReadOnly:
		return true
	default:
		return false
	}
}
