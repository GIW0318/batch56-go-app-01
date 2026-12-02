# 合流门（WorkflowJoinGate）判定说明

模块：`gsb/batch56-go-app-workflow-07`，实现：`workflow_join_gate.go`，类型 `WorkflowJoinGate`。

## 一、合流判定按什么顺序收集状态

`Join(joinID)` 是硬门槛，按固定顺序判定，任何一步不满足即拒绝，后继绝不提前推进：

1. 终态检查：合流点已是 `advanced` 返回 `ErrAlreadyJoined`；已是 `failed` 返回 `ErrJoinFailed`；已是 `manual` 返回 `ErrJoinManual`。失败或转人工的合流不会静默放行。
2. 逐分支清点：按分支声明顺序遍历分支表，统计 `arrived` 与 `skipped`；只要遇到任何一路仍处于 `waiting`/`running`/`failed`，立即返回 `ErrJoinNotReady`，后继不推进。
3. 推进：仅当全部分支都是 `arrived` 或 `skipped` 时，合流点置为 `advanced`，返回唯一后继标识及到达数、跳过数（`JoinResult{Successor, Arrived, Skipped, Advanced: true}`）。

计数按分支号幂等：同一分支的重复 `Arrive` 只计一票，重复调用返回当前状态、不报错；失败分支不计入到达数。`ExplainJoin` 用同一套遍历给出 arrived / skipped / pending / failed 四类计数与后继，供事后核对。

## 二、跳过声明的有效窗口

跳过只能发生在分支开始之前：

- 分支状态为 `waiting` 时，且仅由该分支声明的 `Initiator` 本人调用 `SkipBranch` 才接受，状态转为 `skipped` 并记录操作人。
- 分支一旦 `StartBranch` 进入 `running`（或已 `arrived`），再补跳过声明一律返回 `ErrBranchStarted`，不允许开始后补录。
- 非发起人声明返回 `ErrNotInitiator`；已跳过的分支再到达返回 `ErrBranchSkipped`。

## 三、失败策略如何影响后继

`FailBranch(joinID, branchID, policy)` 只认两种策略，其余返回 `ErrInvalidPolicy`：

- `abort`：该分支置为 `failed`，整个合流点置为 `failed`；此后 `Join` 返回 `ErrJoinFailed`，后继永远不再推进。
- `manual`：该分支置为 `failed`，合流点置为 `manual` 转人工处理；此后 `Join` 返回 `ErrJoinManual`，后继同样不自动推进。

失败分支不计入到达数；转人工时其他分支保持原状态，不重置、不清空，人工处理可基于完整现场继续。

## 四、分支表在合流之后仍可追溯

- 分支表按声明顺序保存（`GetBranchStates` 按声明顺序返回），合流推进、失败、转人工后都不删除、不改写任何分支记录。
- 被跳过分支的跳过声明（状态 `skipped` 与声明人 `Actor`）在合流完成后仍保留在分支表中，供事后追责。
- `SealFork` 封存分支集合：重复封存返回 `ErrForkSealed`；封存后不再接受新的分支定义，迟到的到达被拒绝（`ErrForkSealed`），不会因为集合已封就把未到的分支当作已到达。
- 并行分支数硬上限为 `MaxParallelBranches = 8`，超限的 `Fork` 请求整体拒绝（`ErrTooManyBranches`），不截断分支集合；少于两路返回 `ErrTooFewBranches`。
