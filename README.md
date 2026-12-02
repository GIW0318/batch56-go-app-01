# batch56-go-app-workflow-09 / workflow_recusal_registry

模块路径：`gsb/batch56-go-app-workflow-09`
包名：`task`
实现文件：`workflow_recusal_registry.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-09` 导入实现）

## 题面

合规复核抽查到一单采购审批：审批人和供应商同属一个集团，回避清单里早有登记，单子却在前一周走完了全部节点；复核同事把同类单据一起拉出来，发现另外两单的审批人其实与供应商无关，却被一并标成可疑，重开流程还把原决定整条覆盖掉，事后连谁批过都查不到，复核结论至今挂在群里，谁也拿不出一份能逐条解释命中依据的清单。问题落在模块 gsb/batch56-go-app-workflow-09 的 workflow_recusal_registry.go，包名 task，核心类型 WorkflowRecusalRegistry，负责回避登记、命中判定、同角色改派、历史决定复核与按原节点重开。

需要落实的公开入口：
NewWorkflowRecusalRegistry() *WorkflowRecusalRegistry
RegisterDocument(doc Document) error
DeclareRecusal(rec Recusal) error
MatchConflict(documentID, approverID string, at time.Time) (MatchReport, bool, error)
Reassign(documentID, role string, candidates []string, at time.Time) (string, error)
RecordDecision(documentID, approverID, verdict, summary string, at time.Time) (Decision, error)
ImportDecision(dec Decision) error
ReviewDecision(decisionID string, at time.Time) (Decision, error)
VoidDecision(decisionID string, at time.Time) error
ReopenNode(documentID, nodeID string, at time.Time) (NodeState, error)
ListRecusals(approverID string) []Recusal
ExplainMatch(documentID, approverID string, at time.Time) (MatchReport, bool, error)
Decisions(documentID string) []Decision
Node(documentID string) (NodeState, bool)

行为要求：
1. DeclareRecusal 登记审批人与对象的回避关系，必须写明关联字段、命中值与生效区间；起止时刻颠倒或关键字段为空返回 ErrInvalidRecusal。
2. 同一审批人、同一对象、同一时段的回避登记不得重叠，重叠登记返回 ErrRecusalOverlap；同一审批人的回避登记条数设有上限，超出返回 ErrRecusalLimitReached，既有登记不受影响。
3. MatchConflict 按单据的关联字段与生效区间判定：字段值等于登记值且复核时刻落在区间内才算命中，超出区间或值不同都不算。
4. ExplainMatch 返回命中的登记编号、字段、值与原因说明，供复核留档；未命中时返回假。
5. 命中回避的审批人不得对该单据作出决定，RecordDecision 返回 ErrMustRecuse，且不落任何决定记录。
6. Reassign 在同一角色候选中按顺序挑选第一个未命中回避的人并写回节点；候选全部命中返回 ErrNoEligibleApprover，单据不存在返回 ErrDocumentNotFound。
7. 合法审批人作出的决定以待复核状态落库，同一节点只允许一条决定，重复提交返回 ErrNodeDecided。
8. 历史决定通过 ImportDecision 导入，导入时不执行回避校验；ReviewDecision 按决定发生的时刻重新核对回避规则，命中则标记为应回避待判无效，未命中标记为有效。
9. VoidDecision 只能作废复核标记为应回避的决定，对合法决定调用返回 ErrNotVoidable；作废后决定转为只读。
10. ReopenNode 按原单据与原节点重开，节点回到待办且带重开标记；没有已作废决定时返回 ErrNothingToReopen。
11. 重开后原决定作为只读证据保留，仍可按单据查询，不得删除或改写。
12. 回避登记只约束其生效区间内的审批；合法决定复核后状态与摘要保持原样，不因登记变化被推翻，复核与重新审批都能回溯到具体登记编号。

硬约束：同一节点的决定提交必须串行，四个协程同时提交只能成功一条，其余返回 ErrNodeDecided；复核、作废与重开在同一临界区内推进，查询方不得看到节点已重开而决定仍未作废的中间态；回避登记与决定复核使用同一份区间口径，历史合法决定不因新登记被回溯改写；回避登记条数是容量硬上限，达到上限后只能拒绝新登记，不得淘汰旧登记或覆盖其区间。

随交付一并给出回避命中、决定状态与节点状态三栏的对照表，以及一条应回避决定的复核与重开前后记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
