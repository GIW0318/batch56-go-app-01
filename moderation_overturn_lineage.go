package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrCaseExists      = errors.New("case already exists")
	ErrCaseUnknown     = errors.New("case not found")
	ErrNodeUnknown     = errors.New("decision node not found")
	ErrAppealStale     = errors.New("appeal must target the current decision")
	ErrInvalidSnapshot = errors.New("invalid snapshot payload")
)

const (
	DecisionOriginal = "original"
	DecisionReview   = "review"
	DecisionOverturn = "overturn"

	AppealPending = "pending"
)

// DecisionNode 是裁决谱系中的一个只追加节点。
type DecisionNode struct {
	NodeID     string
	CaseID     string
	Kind       string
	Outcome    string
	Seq        int
	Overturned bool
}

// Appeal 是针对某个生效节点的申诉。
type Appeal struct {
	AppealID string
	CaseID   string
	NodeID   string
	Status   string
}

// CaseSummary 是案件的当前生效概览。
type CaseSummary struct {
	CaseID        string
	ContentID     string
	CurrentNodeID string
	NodeCount     int
}

// ModerationOverturnLineage 负责复审推翻的谱系与多案隔离。
type ModerationOverturnLineage struct {
}

// NewModerationOverturnLineage 建立一个空的裁决谱系仓储。
func NewModerationOverturnLineage() *ModerationOverturnLineage {
	return &ModerationOverturnLineage{}
}

// OpenCase 开案并写入原判节点。
func (l *ModerationOverturnLineage) OpenCase(caseID, contentID, nodeID, outcome string) error {
	return errNotImplemented
}

// AppendDecision 追加一个复审节点并移动当前生效指针。
func (l *ModerationOverturnLineage) AppendDecision(caseID, nodeID, outcome string) (DecisionNode, error) {
	return DecisionNode{}, errNotImplemented
}

// Overturn 追加推翻节点、标记原节点并移动当前生效指针。
func (l *ModerationOverturnLineage) Overturn(caseID, nodeID, outcome string) (DecisionNode, error) {
	return DecisionNode{}, errNotImplemented
}

// Review 处理一次复审，维持或推翻当前生效节点。
func (l *ModerationOverturnLineage) Review(caseID, nodeID string, upheld bool, outcome string) (DecisionNode, error) {
	return DecisionNode{}, errNotImplemented
}

// CurrentDecision 返回案件的当前生效裁决。
func (l *ModerationOverturnLineage) CurrentDecision(caseID string) (DecisionNode, error) {
	return DecisionNode{}, errNotImplemented
}

// FileAppeal 针对当前生效节点提起申诉。
func (l *ModerationOverturnLineage) FileAppeal(caseID, nodeID, appealID string) (Appeal, error) {
	return Appeal{}, errNotImplemented
}

// Appeals 返回案件的申诉记录。
func (l *ModerationOverturnLineage) Appeals(caseID string) []Appeal { return nil }

// Lineage 返回案件按追加顺序排列的裁决谱系。
func (l *ModerationOverturnLineage) Lineage(caseID string) ([]DecisionNode, error) {
	return nil, errNotImplemented
}

// Cases 返回同一内容下的全部案件标识。
func (l *ModerationOverturnLineage) Cases(contentID string) []string { return nil }

// Snapshot 把当前谱系仓储序列化为字节。
func (l *ModerationOverturnLineage) Snapshot() ([]byte, error) { return nil, errNotImplemented }

// Restore 从字节恢复谱系仓储。
func (l *ModerationOverturnLineage) Restore(payload []byte) error { return errNotImplemented }
