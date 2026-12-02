# workflow-04 时间线复盘裁决表

- 模块：`gsb/batch56-go-app-workflow-04`，包 `task`，实现文件 `workflow_withdraw_sequencer.go`
- 复盘日期：2026-12-03（Asia/Shanghai）
- 取数方式：`go run ./cmd/replay` 真实调用 `WorkflowWithdrawSequencer` 重放时间线；提交序号、登记先后、生效/冲突均取自接口返回与 `ExplainState` / `ResolveConflict`
- 定序规则：裁决键为 `(提交序号 SubmitSeq, 登记先后 ArrivalOrd)`，键最小者唯一生效；序号相同按登记先后裁决；落败动作保留原序号与登记序，仅入冲突记录

## 一、墙上两条回执：14:01 同意 vs 14:02 撤回（回执晚到）

实例 `TL-WALL-01`：发起人 `alice`，审批人 `u1/u2/u3`（对应待办列表里三条失效任务）。提交侧时间：同意点击于 14:01（`SubmitSeq=1`），撤回提交于 14:02（`SubmitSeq=2`）；同意回执晚到，故系统临界区内的登记序为撤回 `ArrivalOrd=1`、同意 `ArrivalOrd=2`。

| 动作记录 | 提交序号 | 登记先后 | 记录 ID | 最终裁决 | 裁决依据 |
| --- | ---: | ---: | --- | --- | --- |
| 撤回 Withdraw（发起人 alice，14:02 提交；回执先到、先登记） | 2 | 1 | `TL-WALL-01-W-1` | **冲突（落败存档）** | 排序键 (2, 1) 劣于生效动作 decision（提交序号 1） |
| 同意 Decision/Approve（审批人 u1，14:01 点击；回执晚到、后登记） | 1 | 2 | `TL-WALL-01-D-2` | **生效（唯一裁决胜者）** | 排序键 (1, 2) 为全实例最小键，decision 生效 |

裁决结果：`ExplainState` → 状态 `completed`，生效动作 `decision`，生效序号 `1`；`ResolveConflict` → 胜者 `decision@1`，败者 `withdraw`；冲突清单 `[TL-WALL-01-W-1]`（撤回记录由生效改为冲突）。

待办核对：发起后 `ListPending(TL-WALL-01)=[u1 u2 u3]`（三条均有效）→ 撤回登记后为 `[]`（三条全部失效）→ 小序号同意覆盖撤回后仍为 `[]`，**待办保持失效、不复活**。两个组看到的“自己生效”中，只有提交序号更小的同意最终生效；撤回虽先登记，仍按提交序号裁决为冲突。

## 二、另一张单子：撤回之后才到的同意

实例 `TL-LATE-02`：撤回于 14:20 提交并登记（`SubmitSeq=1, ArrivalOrd=1`）；同意于 14:25 才到，提交与登记都更晚（`SubmitSeq=2, ArrivalOrd=2`）。旧缺陷会把状态改回 `approving`；本实现只把该同意追加为冲突说明，状态保持 `withdrawn`。

| 动作记录 | 提交序号 | 登记先后 | 记录 ID | 最终裁决 | 裁决依据 |
| --- | ---: | ---: | --- | --- | --- |
| 撤回 Withdraw（14:20 提交并登记） | 1 | 1 | `TL-LATE-02-W-1` | **生效（唯一裁决胜者）** | 排序键 (1, 1) 为全实例最小键，withdraw 生效 |
| 同意 Decision/Approve（14:25 才到，提交序号更大） | 2 | 2 | `TL-LATE-02-D-2` | **冲突（落败存档）** | 排序键 (2, 2) 劣于生效动作 withdraw（提交序号 1） |

记录留痕：落败同意 `DecisionRecord{Applied:false, ConflictOf:TL-LATE-02-W-1, Note:"冲突存档：decision 提交序号 2、登记序 2 裁决落败；生效动作为 withdraw（提交序号 1、登记序 1），本条只记录冲突，不改变实例状态"}`；`ExplainState` → `withdrawn / withdraw@1`，冲突清单含该同意记录。

## 三、重提换号、历史只读与轮次上限

| 实例 | 角色 | 来源/对应 | 重提轮次 | 状态 | 有效待办 | 说明 |
| --- | --- | --- | ---: | --- | --- | --- |
| `TL-C1` | `origin`（只读） | 后继 `TL-C2` | 0 | `withdrawn` | `[]` | 首次撤回后待办全部失效；`LinkHistory` 返回 `Role=origin, ReadOnly=true, Counterpart=TL-C2` |
| `TL-C2` | `resubmitted`（新提交） | 原实例 `TL-C1` | 1 | `approving` | `[u1 u2]` | 换号新建、复制审批人、待办全新有效；引用 `TL-C1` 为只读历史 |
| `TL-C3` | `resubmitted`（新提交） | 原实例 `TL-C2` | 2 | `withdrawn` | `[]` | 第二轮重提成功后再次撤回 |
| `TL-C4` | — | — | — | 未创建 | — | 第三轮 `Resubmit(TL-C3, TL-C4)` 返回 `ErrResubmitLimit` |

隔离与防覆盖核对：

- 沿用旧号 `Resubmit(TL-C1, TL-C1)` → `ErrInstanceExists`（修复“重提沿用原实例号、历史被新单覆盖”）。
- `LinkHistory(TL-C1)` = `[{InstanceID:TL-C1, Role:origin, CounterpartID:TL-C2, ReadOnly:true}]`；`LinkHistory(TL-C2)` = `[{InstanceID:TL-C2, Role:resubmitted, CounterpartID:TL-C1, ReadOnly:false}]`；三链中间节点 `TL-C2` 返回前后两条对应关系。
- 原实例 `TL-C1` 重提后 `ListPending` 仍为空，待办不复活；新实例 `TL-C2` 待办为 `[u1,u2]`，顺序与邀请一致。
- 已完成实例 `TL-DONE`（`u1` 拒绝生效 → `completed`）调用 `Resubmit` → `ErrInstanceState`；其后 `u2` 的同意 → `ErrInstanceClosed`。

## 四、封存边界（`SealWithdrawn`）

实例 `TL-SEAL`：撤回（seq1）生效后，封存前到达的同意（seq2）按高序号记为冲突并追加说明，状态仍为 `withdrawn`；`SealWithdrawn` 后状态为 `sealed`。

| 操作（封存后） | 结果 |
| --- | --- |
| `Decide(TL-SEAL, u1, approve, 3)` | `ErrInstanceSealed` |
| `Withdraw(TL-SEAL, alice, 3)` | `ErrInstanceSealed` |
| `Resubmit(TL-SEAL, TL-SEAL-2)` | `ErrInstanceSealed` |
| 再次 `SealWithdrawn(TL-SEAL)` | `ErrInstanceState`（仅 `withdrawn` 可封存） |

## 五、同序号平局裁决

实例 `TL-TIE`：撤回与同意的 `SubmitSeq` 均为 `5`；撤回先登记（`ArrivalOrd=1`）、同意后登记（`ArrivalOrd=2`）。序号相同时按登记先后裁决：撤回生效（`withdrawn`），同意记为冲突（`ConflictOf=TL-TIE-W-1`）。

## 六、并发提交裁决压测

对 200 个独立实例并发提交 `Withdraw(seq=4)` 与 `Decide(seq=2)`（同一临界区内确定登记序与裁决）：

- 200/200 轮最终 `ExplainState` = `completed / decision@2`，`ResolveConflict.Winner=decision`，裁决结果唯一。
- 调度交错统计：撤回先获锁并登记、随后被小序号同意覆盖、撤回作为冲突留存 3 轮；同意先获锁并生效、撤回在窗口检查处返回 `ErrWithdrawAfterDecision` 197 轮。两种交错的最终状态完全一致，查询均只见临界区提交后的一致状态。
- 冲突记录始终保留原 `SubmitSeq` 与 `ArrivalOrd`（见上表 RecordID 与序号列）；`go test -race ./... -count=3` 无数据竞争。

## 七、复核结论

1. 定序唯一：撤回与决定按 `(提交序号, 登记先后)` 唯一裁决，小序号生效、同序号比登记序，落败方只入冲突记录，不改变状态。
2. 窗口与隔离：撤回仅限发起人且在首个生效决定之前；小序号决定可覆盖已生效撤回（转 `completed`、撤回改冲突、待办保持失效）；高序号迟到决定只追加说明，不把状态改回审批中。
3. 重提隔离：重提必换号、复制审批人、新待办全部有效，原实例只读且待办不复活；同流程最多两轮重提，第三轮 `ErrResubmitLimit`；完成/封存实例分别拒绝重提。
4. 封存冻结：封存前迟到决定仅留痕；封存后撤回、决定、重提一律 `ErrInstanceSealed`。
5. 并发安全：单一互斥临界区串行化登记与裁决，`go test ./...` 全部通过（15 个用例），`-race` 多轮无竞争。

