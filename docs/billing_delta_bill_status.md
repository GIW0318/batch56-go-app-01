# 账单版本与差异账单状态说明（billing_delta_bill）

模块 `gsb/batch56-go-app-billing-07`，包名 `task`，实现文件 `billing_delta_bill.go`，
验收用例 `tests/test_billing_delta_bill_test.go`（15 条，未改动），
另附场景与并发验证 `tests/scenario_delta_verify_test.go`。

本次修复把“重出整单”改为“只生成差异账单”：原账单按版本只追加、永不覆盖；
每次重出产出一份引用固定基准版本的差异账单，差异行只包含新增/删除/金额变化行；
重出次数与原因码均为硬口径；所有状态流转在同一把互斥锁的临界区内串行生效。

## 一、账单版本（BillVersion）状态

版本由 `RecordBill(billID, lines)` 登记，版本号从 1 开始按账单递增，
`BillAt(billID, version)` 与 `LatestBill(billID)` 只读查询，返回的是深拷贝快照，
调用方修改返回切片不会污染台账。

| 状态常量 | 值 | 含义 |
| --- | --- | --- |
| `BillStateSent` | `"sent"` | 版本登记后的初始状态，表示该版账单已出账 |
| `BillStateAdjusted` | `"adjusted"` | 该版本被某份**已确认差异账单引用为基准版本**后标记 |

只读保证：

- 登记新版本、起草差异、挂载原因、发送差异都不会修改任何旧版本的 `Lines` 与 `Total`；
- 确认差异时只把被引用基准版本的 `State` 从 `sent` 置为 `adjusted`，金额与行内容原样保留；
- `MarkOriginalAdjusted(billID)` 是显式标记入口，按现有签名语义把该账单**最新版本**
  标记为 `adjusted`；账单不存在返回 `ErrBillNotFound`。确认流程不经过该方法，
  而是在 `ConfirmDelta` 临界区内直接标记 `DeltaBillRecord.BaseVersion` 指向的版本，
  以满足“确认与标记原账要么一起成功要么都不生效”。

登记校验（任一不满足即拒绝，且不落任何状态）：

- `billID == ""` → `ErrInvalidBillID`；
- 行为空（`nil` 或长度 0）→ `ErrInvalidLine`；
- 任一行 `LineKey` 或 `Description` 去空白后为空 → `ErrInvalidLine`；
- 同一批行内 `LineKey` 重复 → `ErrDuplicateLineKey`；
- `Total = Σ Line.Amount`（int64 求和），版本初始状态为 `sent`。

## 二、差异账单（DeltaBillRecord）状态

每份差异账单由 `DraftDelta(billID)` 创建，`DeltaID` 全局唯一（`delta-<序号>`），
记录 `BillID`、`BaseVersion`（所基于的原账单版本号）、`Lines`（变化行）与 `State`。
`Deltas(billID)` 按创建顺序返回该账单的全部差异账单快照。

| 状态常量 | 值 | 进入条件 | 允许的操作 |
| --- | --- | --- | --- |
| `DeltaStateDraft` | `"draft"` | `DraftDelta` 成功 | `AttachReason`（可反复改原因码）、`SendDelta` |
| `DeltaStateSent` | `"sent"` | `SendDelta` 通过逐行原因码检查 | `ConfirmDelta`、`RejectDelta` |
| `DeltaStateConfirmed` | `"confirmed"` | 客户确认 `ConfirmDelta` 成功 | 终态；任何再流转返回 `ErrDeltaState` |
| `DeltaStateRejected` | `"rejected"` | 客户驳回 `RejectDelta` 成功 | 终态；`ConfirmDelta` 返回 `ErrDeltaState` |

状态流转错误口径：

- 差异账单 ID 不存在：`AttachReason`/`SendDelta`/`ConfirmDelta`/`RejectDelta`
  均返回 `ErrDeltaNotFound`；`Delta(id)` 返回 `(零值, false)`；
- 非 `draft` 状态挂载原因码 → `ErrDeltaState`（已发送后原因码冻结）；
- `SendDelta` 只接受 `draft`；重复发送、对已确认/已驳回发送 → `ErrDeltaState`，
  即“发送动作只做一次”；
- `ConfirmDelta`/`RejectDelta` 只接受 `sent`：草稿直接确认/驳回、已确认再确认、
  已驳回再确认均返回 `ErrDeltaState`；
- 驳回**不会**恢复或改动任何原账单版本状态；只能在剩余重出次数内重新起草，
  新草稿仍以当前最新两版的基准关系计算（见下节）。

## 三、版本比较与起草基准口径

`CompareVersions(billID, fromVersion, toVersion)` 是原始的版本间差异 API，
不做任何金额锚定：

- 账单不存在 → `ErrBillNotFound`；任一版本号越界（含 0、负数、超过最大版本）
  → `ErrVersionNotFound`；
- 版本号相同，或两版按行键比较后金额全部一致（描述变化不产生差异行，
  差异类型只认新增/删除/金额变化）→ `ErrNoChanges`；
- 结果按 `LineKey` 升序，每行字段口径：
  - 仅目标版存在 → `added`：`OldAmount=0`，`NewAmount=目标金额`；
  - 仅基准版存在 → `removed`：`OldAmount=基准金额`，`NewAmount=0`；
  - 两版都在但金额不同 → `changed`：`OldAmount=基准金额`，`NewAmount=目标金额`；
  - 比较结果中的 `ReasonCode` 一律为空，原因码只在差异账单上挂载。

`DraftDelta` 的基准选择固定为“最新版本的上一版”：设当前版本数为 `n`，
则 `BaseVersion = n-1`，比较对为 `CompareVersions(billID, n-1, n)`。
因此：

- 只有 1 个版本时拒绝起草 → `ErrVersionNotFound`（且不扣减重出次数）；
- 最新两版内容一致导致无变化 → `ErrNoChanges`，不创建空差异账单、不扣次数；
- 草稿行只收录比较出的变化行（按行键升序），绝不整单复制；
- 每份草稿都写入并保留 `BaseVersion`，配合每行原因码，可经
  `BillAt(billID, BaseVersion)` 与 `BillAt(billID, BaseVersion+1)`
  追溯到具体哪一版、哪一行、金额如何变化、附什么原因。

### 同一行键重复重出的金额口径（行为 11）

台账按账单维护“首次差异行锚点” `firstLine[LineKey]`：某行键**首次**进入某份
差异账单时，其 `OldAmount/NewAmount` 作为首次金额保留；之后任何重出草稿再次收录
同一行键时，该差异行金额沿用首次锚点（行的 `Kind` 与排序仍由当次版本比较决定），
锚点只增不改，**不会把后续金额累加到首次金额之上**，也不会回写账单版本。
新草稿的原因码仍为空，由 `AttachReason` 逐行填写——即重复重出“金额按首次保留，
后续只更新原因码”。典型场景是客户驳回后用同一基准对重新起草：版本未变，
比较结果与首次完全一致，金额自然等同首次；跨版本链中同一费用行再次出现时，
同样锚定首次金额，杜绝“同一行费用在两次重出里被加两次”。
注意 `CompareVersions` 始终返回未经锚定的真实版本差异，锚定只发生在 `DraftDelta`
生成差异账单时。

## 四、重出次数口径

- 每个账单的限额初始为常量 `DefaultRedrawLimit = 3`，`used` 为已成功起草的份数；
  `RemainingRedraws(billID) = max(0, limit - used)`，未知账单返回 `0`。
- “起草一次扣一次”：仅当 `DraftDelta` 通过账单存在、版本数 ≥ 2、额度 > 0、
  且比较出至少一行变化后，才创建差异记录并令 `used++`；任何校验失败都不扣次数。
  因此额度为 0 时（含 `SetRedrawLimit(billID, 0)`）不得再起草，
  返回 `ErrRedrawLimit`。
- `SetRedrawLimit(billID, limit)` 直接设置该账单的**限额总量**（不是剩余量）：
  `limit < 0` → `ErrInvalidRedrawLimit`；账单不存在 → `ErrBillNotFound`；
  非负整数（含 0）均接受，之后 `RemainingRedraws` 按 `limit - used` 计算并下限取 0。
- 并发起草同样受硬上限保护：所有 `DraftDelta` 在同一把互斥锁内完成
  “额度检查 → 生成 → 计数”，32 个并发起草、限额 5 的验证中恰好 5 份成功、
  其余全部 `ErrRedrawLimit`。

## 五、原因码口径

- 原因码是差异行的必填业务字段，挂在 `DeltaLine.ReasonCode` 上，
  以 `AttachReason(deltaID, lineKey, reason)` 写入；存储前对首尾空白做裁剪，
  裁剪后为空（如 `""`、`"   "`）→ `ErrInvalidReason`。
- 挂载对象必须是存在的差异账单（否则 `ErrDeltaNotFound`）且处于 `draft`
  （否则 `ErrDeltaState`）；`lineKey` 必须是该差异账单实际包含的行键，
  否则 `ErrDeltaLineNotFound`。草稿期内同一行可反复修改原因码。
- `SendDelta` 发送前逐行检查：任一行原因码为空（或纯空白）即整份拒绝，
  返回 `ErrMissingReason`，状态保持 `draft`，已填写的原因不丢失，补齐后可重新发送。
- 发送成功后状态变为 `sent`，原因码与基准版本随之冻结；之后无论发送、确认、
  驳回还是查询，差异记录中都保留该次发送/确认时的原因码与 `BaseVersion`
  （`Delta`/`Deltas` 返回深拷贝快照）。

## 六、确认、驳回与原账标记的原子性

- `ConfirmDelta` 仅对 `sent` 生效：在同一临界区内先把差异账单置为 `confirmed`，
  再把其 `BaseVersion` 对应版本置为 `adjusted`；两步之间没有任何可失败的外部操作，
  因而“确认差异”与“标记原账已调整”要么一起生效，要么因状态/存在性校验失败而
  都不生效。确认不改变任何金额。
- `RejectDelta` 仅对 `sent` 生效，只把差异账单置为 `rejected`，不标记原账、
  不恢复版本状态；客户若仍需对账，只能在剩余次数内重新起草。
- 所有公开方法共用一把 `sync.Mutex`，同一账单的起草、挂载、发送、确认、驳回
  严格串行；并发确认同一份 `sent` 差异账单时，仅一个请求看到 `sent` 并成功，
  其余请求得到 `ErrDeltaState`。

## 七、对账与追溯口径

- 原账单任何版本的金额只读；对账基准是差异账单**引用的基准版本合计**
  `BillAt(billID, BaseVersion).Total`。
- 一份差异账单的净额合计为 `Σ(NewAmount - OldAmount)`（新增行 Old=0、
  删除行 New=0、变化行为差额）；后续对账金额 = 所引用原账单版本金额
  + **已确认**差异账单的净额合计。草稿、已发送未确认、已驳回的差异均不计入。
- 追溯链：`Deltas(billID)` 给出创建顺序的全部差异；每份记录含 `BaseVersion`、
  每行 `LineKey/Kind/OldAmount/NewAmount/ReasonCode` 与最终 `State`；
  配合 `BillAt` 的历史版本，可回答“哪一版 → 哪一版、哪一行、什么原因、
  客户是否确认”。

## 八、验证记录

在模块目录执行（Go 1.23.4）：

```bash
gofmt -l .                 # 无输出
go vet ./...               # 通过
go build ./...             # 通过
go test ./... -count=1 -v  # 15 条验收用例全部 PASS
go test ./... -count=1 -race
go test ./... -count=20
go test ./tests/ -run 'TestScenarioConcurrentConfirmOnlyOneSucceeds|TestScenarioConcurrentDraftHonorsHardLimit' -count=100 -race
```

附加场景测试（`tests/scenario_delta_verify_test.go`，全部 PASS，`-race` 无竞争）：

- `TestScenarioConcurrentConfirmOnlyOneSucceeds`：128 个 goroutine 并发确认同一
  份已发送差异，成功数恰好 1，其余均为 `ErrDeltaState`，基准版本标记为 adjusted
  且金额仍为 100；该用例 `-count=100 -race` 复跑稳定。
- `TestScenarioConcurrentDraftHonorsHardLimit`：限额 5、32 个并发起草，恰好 5 份
  成功、27 份 `ErrRedrawLimit`，剩余次数为 0。
- `TestScenarioRejectRedraftRetainsFirstAmount`：驳回后重出仍基准 v1、金额沿用
  首次 100→150、原因码更新为新值；被驳回的首份不能再确认；限额调到已用次数后
  再起草命中 `ErrRedrawLimit`；两份记录的原因码/基准版本均可追溯。
- `TestScenarioThreeVersionsTraceChain`：v1/v2 上确认 d1 后再录 v3，d2 基准为 v2；
  重复行键按首次金额锚定；确认分别把 v1、v2 标记 adjusted，v3 保持 sent 与原金额；
  公开 `CompareVersions(1,3)` 仍返回真实 100→220。
- `TestScenarioReturnedRecordsAreCopies`：篡改 `BillAt`/`DraftDelta` 返回切片后，
  台账内版本与差异记录不受影响。
