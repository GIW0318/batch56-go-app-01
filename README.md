# batch56-go-app-workflow-05 / workflow_resubmit_declarer

模块路径：`gsb/batch56-go-app-workflow-05`
包名：`task`
实现文件：`workflow_resubmit_declarer.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-05` 导入实现）

## 题面

上一版报销单被打回，发起人改完重提，审计对照两版却发现里面还夹带了两处没声明的字段改动；另一张单子反过来，声明里写着自己改了三个字段，实际只动了一个，审批人却因为提示被卡住，整单又退回重来。更糟的是一次重提把已经通过的财务节点自动重新打开，原来的签字记录被覆盖。问题落在模块 `gsb/batch56-go-app-workflow-05` 的文件 `workflow_resubmit_declarer.go`，包名 `task`，核心类型 `WorkflowResubmitDeclarer`，要求把驳回重提做成可逐字段核对、可追溯、次数受限的动作。

需要落实的公开入口：NewWorkflowResubmitDeclarer(maxResubmits int) *WorkflowResubmitDeclarer；CreateDocument(docID string, fields FieldSet) error；Submit(docID string) (Submission, error)；Reject(docID, reason string) error；DeclareChanged(docID string, fields ...string) ([]string, error)；ResubmitWithDelta(docID string, fields FieldSet) (VerifyResult, error)；VerifyDelta(docID string, declared []string) (VerifyResult, error)；GetDiffSummary(docID string) (DiffSummary, error)；CurrentFields(docID string) (FieldSet, error)；DocumentState(docID string) string；LimitReached(docID string) bool；ReopenNode(docID, nodeID string) (Node, error)；AddNode(docID, nodeID string, approved bool) error；Nodes(docID string) []Node；ListHistory(docID string) []Submission；ExplainReject(docID string) string。

需要落地的行为：
1. 建单要求单据号非空、字段至少一项，重复单据号返回 ErrDocumentExists；建单后处于草稿，首次 Submit 记录基线并进入待审。
2. 只有被驳回的单据可以重提；待审或草稿直接重提返回 ErrInvalidState；重提前必须先用 DeclareChanged 声明本次变更字段，未声明返回 ErrNoDeclaration。
3. 差异按字段粒度比较当前提交与上次提交：值不同即变更，键新增或删除也算变更，值相同的字段不算变更。
4. 未声明却被改的字段使整单拒绝：返回 ErrUndeclaredChange，结果里逐条列出未声明字段，单据保持驳回态，上次提交基线、历史与当前草稿都不被改写。
5. 声明了却没改的字段只作为提示返回，不阻断提交；VerifyDelta 只做比较，不提交、不改基线；声明与实际差异都按字段名排序，提示内容稳定可复核。
6. 重提通过后追加一条历史，序号递增，记录提交字段、声明字段与是否通过；上次提交基线更新为本次内容，驳回原因清空。
7. 重提次数有上限：达到上限后 LimitReached 为真，再次重提返回 ErrResubmitLimit，已通过的提交不回滚。
8. 已通过节点不因重提自动重开：重提只移动单据状态，节点状态与决定保持原样；要重开必须调用 ReopenNode 显式动作。
9. ReopenNode 只接受已通过节点，未知节点返回 ErrNodeNotFound，未通过节点返回 ErrNodeNotApproved；重开后节点进入 reopened，可重新审批。
10. GetDiffSummary 返回最近一次通过提交的差异摘要，包含序号、变更字段、声明字段与未声明字段；没有历史时返回 ErrNoHistory。
11. ExplainReject 返回最近一次驳回原因，通过的重提会清空该原因；ListHistory 按提交序号升序列出全部记录。
12. 同一单据的重提串行执行：并发的两次重提只能有一次通过，另一路看到声明已被消费并返回 ErrNoDeclaration，历史只追加一条。

硬约束：未声明改动整单拒绝；差异按字段粒度比对；已通过节点不自动重开，重开必须显式动作；重提次数有上限。同一单据的重提与字段编辑会被并发调用，声明、差异计算、基线更新与历史追加必须在同一临界区完成，审批人看到的最新内容与历史摘要必须来自同一次校验。

验收：`go test ./...` 全部用例通过，测试保持原样，不跳过也不按固定字段写死返回值。并发重提与节点重开请自行验证，交付实现、跑测输出和一页重提校验口径，范围限于本模块目录内的文件。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
