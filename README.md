# batch56-go-app-workflow-01 / workflow_addsign_inserter

模块路径：`gsb/batch56-go-app-workflow-01`
包名：`task`
实现文件：`workflow_addsign_inserter.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-01` 导入实现）

## 题面

财务在付款单上追加了一位复核人，单据却从此停在原审批人手上：原审批人点提交，页面提示还有前置节点；复核人那边什么也没收到，第二天单据被催办，才发现加签节点建在了原节点之后，谁也不知道该谁先动。顺着时间线翻，同一张单据上还出现过两次相同签名的加签，深度被重复累计，取消一次后原节点仍卡在等待里。问题落在模块 `gsb/batch56-go-app-workflow-01` 的文件 `workflow_addsign_inserter.go`，包名 `task`，核心类型 `WorkflowAddsignInserter`，负责前后加签、嵌套深度、待办恢复与决定归属。

需要落地的公开入口：

NewWorkflowAddsignInserter(maxBeforeDepth int) *WorkflowAddsignInserter
RegisterNode(documentID, nodeID, approver string) error
AddSignBefore(documentID, targetNodeID, signerID string) (AddSignNode, error)
AddSignAfter(documentID, targetNodeID, signerID string) (AddSignNode, error)
CompleteAddSign(documentID, addSignID, outcome string) (Decision, error)
ResumeOriginal(documentID, originalNodeID string) error
ApproveOriginal(documentID, nodeID, approver, outcome string) (Decision, error)
CancelAddSign(documentID, addSignID string) error
ListPending(documentID string) []PendingItem
GetDepth(documentID, originalNodeID string) int
Decisions(documentID string) []Decision
ExplainOwner(documentID, decisionID string) (OwnerExplanation, error)

行为要求：

1. 登记原审批节点时，单号、节点号、审批人都不能为空，同一单据同一节点只能登记一次。
2. 前加签在当前待办节点之前插入加签节点，被加签的原节点转为等待；等待期间原审批人提交审批要报错。
3. 前加签完成后原节点自动恢复待办，不需要人工再点；恢复后原审批人可以正常提交并留下自己的决定。
4. 后加签只插在原节点之后，不改变原节点的待办状态；后加签节点不能再作为前加签或后加签的父节点。
5. 同一加签人对同一原节点的重复加签按签名幂等，只保留一个节点，后一次不重复占用深度。
6. 前加签可以嵌套，但深度有上限；超过上限再加签直接拒绝，不留下半条节点记录。
7. 前加签被取消时，若其父节点没有其他在途前加签，父节点立即恢复待办。
8. 加签节点的决定记在加签人名下，原节点的决定记在原审批人名下，两类决定分开保存，不能互相覆盖。
9. 待办列表只列当前可处理的节点，等待中的原节点和已取消的加签节点都不出现。
10. 深度按原节点上当前在途的前加签链计算，完成或取消一层之后深度随之回落。
11. 按决定号解释责任人时，未知决定号要报错；同一决定解释多次结果保持一致。

硬约束有两类：一是前加签未完成时原待办不可审，完成后必须自动恢复，重复加签幂等且深度不重复累加，节点状态与决定记录要一起落账，任何一步失败不得留下半条加签或半条决定；二是前加签深度有硬上限，超限拒绝而不是截断，取消与完成都要让深度真实回落，同一张单据上的加签节点、待办与决定必须能被同一次读取完整看到。第 5、6、7 条按上述口径处理，不得用允许原节点插队审批或永久保留加签节点来替代。

验收只看本题：把一张付款单的前加签、嵌套加签、后加签、取消与完成串成一条时间线，逐节点列出状态、深度与决定责任人；再给出深度超限被拒的记录与待办列表快照；跑 `go test ./...` 时 15 条用例全过，测试不改、不跳过；另附一页说明加签节点与原节点的状态转换和决定归属。

## 运行方式

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
