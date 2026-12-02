package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

var (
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

	snapshotVersion = 1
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

// caseRecord 持有单个案件的只追加谱系、唯一当前指针与申诉记录。
type caseRecord struct {
	caseID     string
	contentID  string
	nodes      []DecisionNode
	currentSeq int
	appeals    []Appeal
}

// snapshotCase 是单个案件的快照载荷。
type snapshotCase struct {
	CaseID     string         `json:"caseId"`
	ContentID  string         `json:"contentId"`
	CurrentSeq int            `json:"currentSeq"`
	Nodes      []DecisionNode `json:"nodes"`
	Appeals    []Appeal       `json:"appeals"`
}

// snapshotPayload 是整个谱系仓储的快照载荷。
type snapshotPayload struct {
	Version  int                 `json:"version"`
	Cases    []snapshotCase      `json:"cases"`
	Contents map[string][]string `json:"contents"`
}

// ModerationOverturnLineage 负责复审推翻的谱系与多案隔离。
type ModerationOverturnLineage struct {
	mu           sync.RWMutex
	cases        map[string]*caseRecord
	caseOrder    []string
	contentCases map[string][]string
}

// NewModerationOverturnLineage 建立一个空的裁决谱系仓储。
func NewModerationOverturnLineage() *ModerationOverturnLineage {
	return &ModerationOverturnLineage{
		cases:        make(map[string]*caseRecord),
		contentCases: make(map[string][]string),
	}
}

// OpenCase 开案并写入序号 1 的原判节点；案件标识重复返回 ErrCaseExists。
func (l *ModerationOverturnLineage) OpenCase(caseID, contentID, nodeID, outcome string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.cases[caseID]; exists {
		return ErrCaseExists
	}

	original := DecisionNode{
		NodeID:  nodeID,
		CaseID:  caseID,
		Kind:    DecisionOriginal,
		Outcome: outcome,
		Seq:     1,
	}
	record := &caseRecord{
		caseID:     caseID,
		contentID:  contentID,
		nodes:      []DecisionNode{original},
		currentSeq: 1,
	}
	l.cases[caseID] = record
	l.caseOrder = append(l.caseOrder, caseID)
	l.contentCases[contentID] = append(l.contentCases[contentID], caseID)
	return nil
}

// AppendDecision 追加维持类节点，序号在案件内连续递增，并把当前生效指针移到新节点。
func (l *ModerationOverturnLineage) AppendDecision(caseID, nodeID, outcome string) (DecisionNode, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	record, ok := l.cases[caseID]
	if !ok {
		return DecisionNode{}, ErrCaseUnknown
	}
	node := record.appendNode(nodeID, DecisionReview, outcome)
	record.currentSeq = node.Seq
	return node, nil
}

// Overturn 追加推翻节点，把原当前节点标记为已被推翻，并把指针移到新推翻节点。
func (l *ModerationOverturnLineage) Overturn(caseID, nodeID, outcome string) (DecisionNode, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	record, ok := l.cases[caseID]
	if !ok {
		return DecisionNode{}, ErrCaseUnknown
	}
	return record.overturnCurrent(nodeID, outcome), nil
}

// Review 处理一次复审：upheld 为真时追加维持节点，原当前处置继续生效（指针不动）；
// upheld 为假时按推翻处理，追加推翻节点并标记原当前节点。
func (l *ModerationOverturnLineage) Review(caseID, nodeID string, upheld bool, outcome string) (DecisionNode, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	record, ok := l.cases[caseID]
	if !ok {
		return DecisionNode{}, ErrCaseUnknown
	}
	if upheld {
		return record.appendNode(nodeID, DecisionReview, outcome), nil
	}
	return record.overturnCurrent(nodeID, outcome), nil
}

// CurrentDecision 返回案件当前生效节点的快照；案件不存在返回 ErrCaseUnknown。
func (l *ModerationOverturnLineage) CurrentDecision(caseID string) (DecisionNode, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	record, ok := l.cases[caseID]
	if !ok {
		return DecisionNode{}, ErrCaseUnknown
	}
	return record.currentNode(), nil
}

// FileAppeal 只受理针对当前生效节点的申诉；针对旧节点返回 ErrAppealStale。
func (l *ModerationOverturnLineage) FileAppeal(caseID, nodeID, appealID string) (Appeal, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	record, ok := l.cases[caseID]
	if !ok {
		return Appeal{}, ErrCaseUnknown
	}
	if nodeID != record.currentNode().NodeID {
		return Appeal{}, ErrAppealStale
	}
	appeal := Appeal{
		AppealID: appealID,
		CaseID:   caseID,
		NodeID:   nodeID,
		Status:   AppealPending,
	}
	record.appeals = append(record.appeals, appeal)
	return appeal, nil
}

// Appeals 返回案件已登记的全部申诉（按登记顺序，记录携带来源节点号）。
func (l *ModerationOverturnLineage) Appeals(caseID string) []Appeal {
	l.mu.RLock()
	defer l.mu.RUnlock()

	record, ok := l.cases[caseID]
	if !ok {
		return nil
	}
	return append([]Appeal(nil), record.appeals...)
}

// Lineage 按节点序号升序返回整个只追加谱系的快照。
func (l *ModerationOverturnLineage) Lineage(caseID string) ([]DecisionNode, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	record, ok := l.cases[caseID]
	if !ok {
		return nil, ErrCaseUnknown
	}
	return append([]DecisionNode(nil), record.nodes...), nil
}

// Cases 返回同一内容下按开案顺序排列的案件标识。
func (l *ModerationOverturnLineage) Cases(contentID string) []string {
	l.mu.RLock()
	defer l.mu.RUnlock()

	return append([]string(nil), l.contentCases[contentID]...)
}

// Snapshot 把当前谱系仓储序列化为字节，供进程重启后恢复。
func (l *ModerationOverturnLineage) Snapshot() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	payload := snapshotPayload{
		Version:  snapshotVersion,
		Cases:    make([]snapshotCase, 0, len(l.caseOrder)),
		Contents: make(map[string][]string, len(l.contentCases)),
	}
	for _, caseID := range l.caseOrder {
		record := l.cases[caseID]
		payload.Cases = append(payload.Cases, snapshotCase{
			CaseID:     record.caseID,
			ContentID:  record.contentID,
			CurrentSeq: record.currentSeq,
			Nodes:      append([]DecisionNode(nil), record.nodes...),
			Appeals:    append([]Appeal(nil), record.appeals...),
		})
	}
	for contentID, caseIDs := range l.contentCases {
		payload.Contents[contentID] = append([]string(nil), caseIDs...)
	}
	return json.Marshal(payload)
}

// Restore 从字节恢复谱系仓储。载荷损坏或不一致时返回 ErrInvalidSnapshot，
// 并保证当前仓储不被替换成半条谱系。
func (l *ModerationOverturnLineage) Restore(payload []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	var data snapshotPayload
	if err := json.Unmarshal(payload, &data); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}

	records, order, contents, err := buildRestoredState(&data)
	if err != nil {
		return err
	}

	l.cases = records
	l.caseOrder = order
	l.contentCases = contents
	return nil
}

// appendNode 分配案件内连续的下一个序号并追加节点；调用方须持有写锁。
func (r *caseRecord) appendNode(nodeID, kind, outcome string) DecisionNode {
	node := DecisionNode{
		NodeID:  nodeID,
		CaseID:  r.caseID,
		Kind:    kind,
		Outcome: outcome,
		Seq:     len(r.nodes) + 1,
	}
	r.nodes = append(r.nodes, node)
	return node
}

// overturnCurrent 标记原当前节点已被推翻，追加推翻节点并移动唯一指针；
// 既有节点的结论与序号保持不变。调用方须持有写锁。
func (r *caseRecord) overturnCurrent(nodeID, outcome string) DecisionNode {
	r.nodes[r.currentSeq-1].Overturned = true
	node := r.appendNode(nodeID, DecisionOverturn, outcome)
	r.currentSeq = node.Seq
	return node
}

// currentNode 返回当前指针所指节点的值快照；调用方须持有读锁或写锁。
func (r *caseRecord) currentNode() DecisionNode {
	return r.nodes[r.currentSeq-1]
}

// buildRestoredState 完整校验快照并构造全新状态；任何不一致都返回 ErrInvalidSnapshot。
func buildRestoredState(data *snapshotPayload) (map[string]*caseRecord, []string, map[string][]string, error) {
	if data.Version != snapshotVersion {
		return nil, nil, nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidSnapshot, data.Version)
	}

	records := make(map[string]*caseRecord, len(data.Cases))
	order := make([]string, 0, len(data.Cases))

	for _, sc := range data.Cases {
		if sc.CaseID == "" {
			return nil, nil, nil, fmt.Errorf("%w: empty case id", ErrInvalidSnapshot)
		}
		if _, duplicate := records[sc.CaseID]; duplicate {
			return nil, nil, nil, fmt.Errorf("%w: duplicate case %q", ErrInvalidSnapshot, sc.CaseID)
		}
		if sc.ContentID == "" {
			return nil, nil, nil, fmt.Errorf("%w: case %q missing content id", ErrInvalidSnapshot, sc.CaseID)
		}
		if len(sc.Nodes) == 0 {
			return nil, nil, nil, fmt.Errorf("%w: case %q has no nodes", ErrInvalidSnapshot, sc.CaseID)
		}
		if sc.CurrentSeq < 1 || sc.CurrentSeq > len(sc.Nodes) {
			return nil, nil, nil, fmt.Errorf("%w: case %q current seq %d out of range", ErrInvalidSnapshot, sc.CaseID, sc.CurrentSeq)
		}

		nodeIDs := make(map[string]struct{}, len(sc.Nodes))
		for index, node := range sc.Nodes {
			if node.Seq != index+1 {
				return nil, nil, nil, fmt.Errorf("%w: case %q seq gap at index %d", ErrInvalidSnapshot, sc.CaseID, index)
			}
			if node.CaseID != sc.CaseID {
				return nil, nil, nil, fmt.Errorf("%w: node %q case mismatch", ErrInvalidSnapshot, node.NodeID)
			}
			if node.NodeID == "" {
				return nil, nil, nil, fmt.Errorf("%w: case %q has empty node id", ErrInvalidSnapshot, sc.CaseID)
			}
			if _, duplicate := nodeIDs[node.NodeID]; duplicate {
				return nil, nil, nil, fmt.Errorf("%w: case %q duplicate node id %q", ErrInvalidSnapshot, sc.CaseID, node.NodeID)
			}
			nodeIDs[node.NodeID] = struct{}{}
		}
		if sc.Nodes[0].Kind != DecisionOriginal || sc.Nodes[0].Seq != 1 {
			return nil, nil, nil, fmt.Errorf("%w: case %q first node must be original seq 1", ErrInvalidSnapshot, sc.CaseID)
		}

		for _, appeal := range sc.Appeals {
			if appeal.CaseID != sc.CaseID {
				return nil, nil, nil, fmt.Errorf("%w: appeal %q case mismatch", ErrInvalidSnapshot, appeal.AppealID)
			}
			if _, exists := nodeIDs[appeal.NodeID]; !exists {
				return nil, nil, nil, fmt.Errorf("%w: appeal %q targets unknown node %q", ErrInvalidSnapshot, appeal.AppealID, appeal.NodeID)
			}
			if appeal.Status != AppealPending {
				return nil, nil, nil, fmt.Errorf("%w: appeal %q has unsupported status %q", ErrInvalidSnapshot, appeal.AppealID, appeal.Status)
			}
		}

		records[sc.CaseID] = &caseRecord{
			caseID:     sc.CaseID,
			contentID:  sc.ContentID,
			nodes:      append([]DecisionNode(nil), sc.Nodes...),
			currentSeq: sc.CurrentSeq,
			appeals:    append([]Appeal(nil), sc.Appeals...),
		}
		order = append(order, sc.CaseID)
	}

	contents := make(map[string][]string, len(data.Contents))
	referenced := make(map[string]struct{}, len(data.Cases))
	for contentID, caseIDs := range data.Contents {
		if contentID == "" {
			return nil, nil, nil, fmt.Errorf("%w: empty content id", ErrInvalidSnapshot)
		}
		seen := make(map[string]struct{}, len(caseIDs))
		for _, caseID := range caseIDs {
			record, exists := records[caseID]
			if !exists {
				return nil, nil, nil, fmt.Errorf("%w: content %q references unknown case %q", ErrInvalidSnapshot, contentID, caseID)
			}
			if record.contentID != contentID {
				return nil, nil, nil, fmt.Errorf("%w: case %q registered under mismatched content", ErrInvalidSnapshot, caseID)
			}
			if _, duplicate := seen[caseID]; duplicate {
				return nil, nil, nil, fmt.Errorf("%w: content %q lists case %q twice", ErrInvalidSnapshot, contentID, caseID)
			}
			seen[caseID] = struct{}{}
			referenced[caseID] = struct{}{}
		}
		contents[contentID] = append([]string(nil), caseIDs...)
	}
	for caseID := range records {
		if _, listed := referenced[caseID]; !listed {
			return nil, nil, nil, fmt.Errorf("%w: case %q missing from content index", ErrInvalidSnapshot, caseID)
		}
	}

	return records, order, contents, nil
}
