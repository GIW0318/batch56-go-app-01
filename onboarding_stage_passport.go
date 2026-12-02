package task

import (
	"errors"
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

// OnboardingStagePassport 管理固定阶段链的阶段凭证与断点重入。
type OnboardingStagePassport struct {
	onboardingID string
}

// NewOnboardingStagePassport 创建一个分步开通管理器。
func NewOnboardingStagePassport(onboardingID string) *OnboardingStagePassport {
	return &OnboardingStagePassport{onboardingID: onboardingID}
}

// PlanStages 设定固定的阶段序列。
func (o *OnboardingStagePassport) PlanStages(stages []StageSpec) error {
	return ErrNotImplemented
}

// Stages 返回阶段序列。
func (o *OnboardingStagePassport) Stages() []StageSpec {
	return nil
}

// StartStage 开始一个阶段。
func (o *OnboardingStagePassport) StartStage(no int, at time.Time) (StageView, error) {
	return StageView{}, ErrNotImplemented
}

// IssuePassport 为执行中的阶段签发凭证。
func (o *OnboardingStagePassport) IssuePassport(no int, materialVersion, artifact string, at time.Time) (Passport, error) {
	return Passport{}, ErrNotImplemented
}

// ConsumePassport 消费凭证并开通能力包。
func (o *OnboardingStagePassport) ConsumePassport(passportID string, at time.Time) (Capability, error) {
	return Capability{}, ErrNotImplemented
}

// Interrupt 中断当前开通。
func (o *OnboardingStagePassport) Interrupt(at time.Time) error {
	return ErrNotImplemented
}

// Resume 从最后一个已消费凭证之后重入。
func (o *OnboardingStagePassport) Resume(at time.Time) (ResumePoint, error) {
	return ResumePoint{}, ErrNotImplemented
}

// Rollback 回滚某个已消费阶段。
func (o *OnboardingStagePassport) Rollback(stageNo int, reason string, at time.Time) (RollbackResult, error) {
	return RollbackResult{}, ErrNotImplemented
}

// StageState 返回阶段状态。
func (o *OnboardingStagePassport) StageState(no int) (StageView, error) {
	return StageView{}, ErrNotImplemented
}

// Passports 返回全部凭证。
func (o *OnboardingStagePassport) Passports() []Passport {
	return nil
}

// Capabilities 返回全部能力包。
func (o *OnboardingStagePassport) Capabilities() []Capability {
	return nil
}

// Residues 返回回滚残留清单。
func (o *OnboardingStagePassport) Residues() []Residue {
	return nil
}

// Snapshot 导出阶段、凭证、能力包与残留。
func (o *OnboardingStagePassport) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore 从快照恢复。
func (o *OnboardingStagePassport) Restore(data []byte) error {
	return ErrNotImplemented
}
