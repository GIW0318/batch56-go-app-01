# 驳回重提校验口径（一页）

模块 `gsb/batch56-go-app-workflow-05` · 包 `task` · 实现 `workflow_resubmit_declarer.go`
核心类型 `WorkflowResubmitDeclarer`。所有判定只依赖字段名与字段值，不按固定字段写死。

## 1. 单据状态机

```
CreateDocument ──> draft ──Submit(seq=1, 记基线)──> pending ──Reject(reason)──> rejected
                          ▲                                            │
                          │                                            │ ResubmitWithDelta 通过
                          └──────────────────── state=pending ◄───────┘
```

- 建单：`docID` 非空（否则 `ErrInvalidDocumentID`）、字段至少一项（否则 `ErrInvalidFields`）、
  重复号 `ErrDocumentExists`；建单即草稿，字段做防御性拷贝。
- 首次 `Submit` 仅允许从 `draft` 发起：追加 `Seq=1, Accepted=true` 历史，当前内容成为对比基线，状态转 `pending`。
- `Reject` 记录最近驳回原因、状态转 `rejected`，并开启新一轮“一次性声明票证”。

## 2. 重提门控顺序（同一把锁内依次判定）

`ResubmitWithDelta(docID, fields)` 在单个临界区（`sync.Mutex` 覆盖该 declarer 全部单据状态）内完成：

1. 单据不存在 → `ErrDocumentNotFound`。
2. 声明票证不是 `active`（从未 `DeclareChanged`，或已被上一次成功重提消费为 `consumed`）→ `ErrNoDeclaration`。
   并发双提时，赢家消费票证并把状态移到 `pending`；输家拿到锁后看到票证已消费，仍按要求得到 `ErrNoDeclaration`。
3. 状态不是 `rejected`（草稿/待审且持有有效票证的直接重提）→ `ErrInvalidState`。
4. 已成功重提次数 `resubmits >= maxResubmits` → `ErrResubmitLimit`；`LimitReached` 同义。
5. 字段级差异与三分类（见第 3 节）。
6. 存在未声明变更 → 整单拒绝 `ErrUndeclaredChange`，返回逐条排序的 `VerifyResult.Undeclared`；
   单据保持 `rejected`，票证保留（可补声明/改数据后重试），基线、历史、当前草稿、驳回原因一律不改写。
7. 全部实际变更都已声明 → 原子提交（见第 4 节），返回 `Accepted=true` 与提示列表，`error=nil`。

`DeclareChanged` 接收可变字段名，返回/存储排序、去重、去空名后的声明列表；同一轮可重复声明，以最后一次为准。

## 3. 字段级差异与三分类口径

对比对象：本次提交载荷 `fields`（incoming）与“上次提交基线” `baseline`（首次为 `Submit` 内容，之后为最近一次通过重提内容）。

- 变更 `changed`（按字段名排序）：
  - 同名键值不同 → 变更；
  - incoming 新增键（基线无）→ 变更；
  - 基线有、incoming 删除的键 → 变更；
  - 同名且值相同 → 不算变更。
- `Undeclared = changed − declared`：未声明却变更的字段，排序后逐条列出；**非空即整单拒绝**（硬约束）。
- `Unchanged = declared − changed`：声明了但实际没动的字段（含声明了不存在的键），排序后作为提示；
  同时生成稳定、含字段名的 `Warnings` 文案。**只提示、不阻断**——这正是“声明三个只改一个”不再卡单的口径。
- `VerifyDelta(docID, declared)` 用当前草稿 `CurrentFields` 与基线做同样比对，只返回结论：
  不提交、不消费票证、不改基线/历史/草稿；声明与差异输出均排序，结果可重复复核。

## 4. 通过后的原子提交与追溯

校验通过与落库在同一临界区内一次完成，保证审批人读到的最新内容与历史摘要来自同一次校验：

- 票证置 `consumed` 并清空声明；`resubmits++`（只计成功重提，失败的整单拒绝不占额度）。
- 追加历史 `Submission{Seq: len(history)+1 递增, Fields: 本次字段副本, Declared: 声明副本, Accepted: true}`；
  `ListHistory` 按 `Seq` 升序返回深拷贝。
- `current` 与 `baseline` 都更新为本次提交内容（与历史记录使用独立副本，`UpdateField` 不会污染已存历史）。
- 刷新 `DiffSummary{Seq, ChangedFields, Declared, Undeclared(空)}`；`GetDiffSummary` 返回最近一次通过提交的摘要；
  无任何历史（未 `Submit`）→ `ErrNoHistory`。
- 状态转 `pending`；`ExplainReject` 的最近驳回原因清空。已通过的历史与节点决定不因后续限额/失败而回滚。

## 5. 次数上限

- 构造 `NewWorkflowResubmitDeclarer(maxResubmits)`；上限只约束“成功重提”次数，首次 `Submit` 的 `Seq=1` 不计入。
- 达到上限后 `LimitReached=true`，再次重提返回 `ErrResubmitLimit`；此前已通过的提交与摘要保持不变。

## 6. 审批节点：重提不碰节点，重开必须显式

- `AddNode(docID, nodeID, approved)` 按插入顺序登记节点：`approved=true` → `approved`（`ReadOnly=true`），否则 `pending`。
- `ResubmitWithDelta` 只移动单据状态，**不创建、不重开、不改写任何节点状态/决定/签字**；`Nodes` 返回副本。
- `ReopenNode(docID, nodeID)` 仅接受 `approved` 节点：未知 → `ErrNodeNotFound`；非 `approved`（如 `pending`/`reopened`）
  → `ErrNodeNotApproved`；成功后节点进入 `reopened`、`ReadOnly=false`，原决定字段保留，等待重新审批。
- `ApproveNode(docID, nodeID, decision)` 允许 `pending`/`reopened` 节点落决定（空决定 `ErrInvalidDecision`，
  已 `approved` → `ErrNodeAlreadyApproved`），通过后回到 `approved` 并记录 `Decision`。
- 并发对同一节点重开：临界区内状态迁移保证只有一次 `approved→reopened` 成功，其余得到 `ErrNodeNotApproved`。

## 7. 并发与验证

- 同一单据（及同一 declarer 内各单据）的声明写入、差异计算、基线更新、历史追加、节点迁移均在同一把互斥锁内；
  返回给调用方的 map/slice 全部为副本，调用方改写不影响内部状态。
- 验收命令（模块目录）：`gofmt -l .` 无输出；`go vet ./...`；`go build ./...`；`go test ./... -count=1` 全绿；
  `go test ./... -race -count=1` 无数据竞争。
- 已自行验证：官方 15 个用例全部通过；额外 9 个边界/并发用例（字段增删改分类、提示不阻断、拒绝后票证保留可重试、
  上限不回滚、草稿/待审门控、16 路并发重开单赢家、8 路并发重提单赢家、编辑与重提并发 race、防御性拷贝）
  在 `-race -count=1` 及 `-count=20/50` 重复压测下稳定通过。证据见 `test-output.txt` 与 `concurrency-verify-output.txt`。
