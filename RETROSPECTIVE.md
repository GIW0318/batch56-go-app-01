# 退款重试时间线复盘：`gsb/batch56-go-app-payment-08`

- 模块路径：`gsb/batch56-go-app-payment-08`（Go 1.23）
- 实现文件：`payment_refund_retry.go`，包名 `task`，核心类型 `RefundRetryReconciler`
- 规定用例：`tests/test_payment_refund_retry_test.go`（15 条，全部通过）
- 补充回归：`payment_refund_retry_spec_test.go`（根包白盒 9 条，覆盖金额台账、查询边界、副本隔离、排序与本复盘三条时间线）
- 复盘时间：2026-12-03，时区 Asia/Shanghai（UTC+8）
- 测试归档：`docs/go-test-record.log`（`go test ./... -count=1 -v` 全量记录）、`docs/go-test-summary.log`（`go test ./... -count=1`）、`docs/quality-checks.log`（`go build` / `go vet` / `gofmt -l` / `go test -race`）

本文三张退款单的时间线由 `TestRetrospectiveTimelines` 对真实实现回放生成，关键 `RETRO` 日志原样保存在 `docs/go-test-record.log` 中，表内时间戳（毫秒）与归档日志一致。

## 1. 事故回放与根因

值班桌上的三笔退款对应三类缺陷，全部落在 `RefundRetryReconciler` 的状态机上：

1. **超时即失败、立刻重试 → 双退**：`RF-20261203-01` 第一次渠道调用超时，旧逻辑把超时当可重试失败并立即排了第二次尝试；渠道侧其实已经退款成功，第二次调用又退一笔，用户收到两笔。根因是缺少“结果未知”态与“未知必须先查渠道终态”的闸门，渠道终态也没有压过本地重试记录。
2. **永久失败沿阶梯空转到深夜**：`RF-20261203-02` 收款账户注销（`account_closed`）是终局性失败，旧逻辑仍按可重试阶梯不断排期。根因是失败分类没有硬分流，永久失败没有直接转人工，且重试次数被无效消耗。
3. **同一尝试两个回报各生新尝试 → 次数翻倍**：`RF-20261203-03` 同一尝试的两份重复回报被分别当成新尝试创建，`AttemptCount` 直接翻倍，上限与阶梯档位随之失真。根因是回报不按尝试标识幂等归属，`ReportOutcome` 错误地承担了“建尝试”职责。

## 2. 修复后落地的不变量

- **三分类固定表**（`payment_refund_retry.go:64`）：`rate_limited`、`channel_busy`、`network_error` → `retryable`；`account_closed`、`invalid_request` → `permanent`；`timeout`、`connection_reset` → `unknown`；未知码返回 `ErrUnknownChannelCode`，分类结果写入尝试的 `Classification`。
- **超时即未知**：超时/连接重置把尝试置为 `unknown_result`，退款单保持 `executing`；未知尝试调用 `ScheduleRetry` 一律返回 `ErrUnknownResultMustQuery`，不生成新尝试。
- **未知先查、终态优先**：`QueryChannelResult` 记录渠道终态；`success` 使退款单转 `succeeded`、尝试转 `confirmed_success`，此后任何重试返回 `ErrRefundSettled`。渠道终态覆盖本地临时状态时逐条写入 `Discrepancy`（含 `LocalState` 与 `ChannelState`），`ReconcileTerminal` 返回终态与差异清单；本地已排出的下一次尝试被 `ErrRefundSettled` 挡下，不得执行。
- **固定阶梯**：只有 `failed_retryable` 尝试能排下一次；第 n 次重试取已生成尝试数对应的固定档 `backoff[n-1]`（短阶梯重复末档），与人工干预无关；新尝试 `Seq` 严格递增，`RetryPlan` 携带 `Delay` 与 `ScheduledAt`。
- **上限与人工**：尝试总数达到 `maxAttempts` 后不再建尝试，退款单转 `manual` 并写原因，`ScheduleRetry` 返回 `ErrAttemptsExhausted`；`CapAttempts` 回报 `Used/Max/Exhausted`；`ListExhausted` 按建单顺序列出已触顶且仍在人工队列的退款单（渠道终态结算后出队）。
- **永久失败直人工**：永久码回报即把退款单转 `manual` 并记原因，`ScheduleRetry` 返回 `ErrManualRequired`，不消耗重试次数。
- **金额约束**：累计渠道确认成功金额不得超过原单金额（重复成功确认被 `ErrRefundSettled`/`ErrAmountExceeded` 拦截）；本地失败回报（可重试/永久/未知）均不回补可退余额，只有 `QueryChannelResult(terminal=failed)` 的渠道终态确认后才回补。
- **查询边界**：渠道查询本身无结论（`terminal=""`）时不覆盖尝试结论；若此时尝试数已到上限，不再发起新尝试，退款单转人工，该尝试保留 `unknown_result` 待核。
- **回报幂等与归属**：同一尝试的重复回报只更新该尝试、绝不新增尝试；回报按 `(refundID, attemptID)` 归属，跨尝试互不覆盖；已 `confirmed_success`/`confirmed_failed` 的尝试收到不同结论返回 `ErrAttemptSettled`，同结论重放幂等返回。
- **人工接手与副本**：`ManualTakeover` 要求原因非空（空白原因返回 `ErrInvalidReason`），转人工并停止后续重试；`GetRefund` 与 `AttemptsOf` 返回值副本，调用方篡改不影响内部状态。

## 3. 退款单分节复盘

> 表中“计划时刻”取尝试记录的 `NextRetryAt`（毫秒时间戳，UTC+8）：对触发排期的失败尝试，它是其下一新尝试的计划时刻；对新生成的尝试，它是自身计划执行时刻；`—` 表示该尝试没有产生排期。

### 3.1 `RF-20261203-01`：超时误判，渠道已成功（双退事故的正确收敛）

| 项 | 值 |
| --- | --- |
| 原单号 / 渠道 | `ORD-20261203-7781` / `wechat` |
| 退款金额 | `50000` 分（¥500.00） |
| reconciler 配置 | `maxAttempts=3`，`backoff=[1000,2000]` |
| 最终停在 | **成功（`succeeded`，渠道终态 `success`）** |

时间线（与 `docs/go-test-record.log` 的 `RETRO section=01` 一致）：

| 时刻 | 动作 | 结果 |
| --- | --- | --- |
| 02:00:00.000 | `SubmitRefund` | 建单 `executing`，生成 seq 1（`att-RF-20261203-01-1`，`initiated`） |
| 02:00:32.000 | `ReportOutcome(seq1, success=false, code=timeout)` | 分类 `unknown`，尝试转 `unknown_result`，订单保持 `executing` |
| 02:00:33.000 | `ScheduleRetry(seq1)` | 返回 `ErrUnknownResultMustQuery`，**未生成 seq 2**，尝试数仍为 1 |
| 02:00:41.000 | `QueryChannelResult(seq1, "success")` | 渠道终态成功：订单转 `succeeded`，seq1 转 `confirmed_success` |
| 02:00:41 后 | `ReconcileTerminal` / 再次 `ScheduleRetry` | 终态 `success`，差异清单 1 条；重试被 `ErrRefundSettled` 挡下 |

尝试明细：

| 序号 | 尝试 ID | 渠道码 | 分类 | 计划时刻 | 最终状态 |
| --- | --- | --- | --- | --- | --- |
| 1 | `att-RF-20261203-01-1` | `timeout` | `unknown` | —（未知结果禁止排期） | `confirmed_success`（订单 `succeeded`） |

差异清单（`ReconcileTerminal` 返回，逐条写明本地与渠道状态）：

- `AttemptID=att-RF-20261203-01-1`：`LocalState=unknown_result` → `ChannelState=success`；原因：`channel terminal success overrides local attempt state unknown_result`。

**超时原因一行**：超时是本端在等待窗口内没收到渠道应答，只证明“结果未知”，不证明渠道退款失败；因此必须先查渠道终态，而不是立刻重试——本单渠道实际已退款成功，修复后全单只有 1 次尝试、1 笔退款，双退被根除。

### 3.2 `RF-20261203-02`：收款账户注销，永久失败不再空转

| 项 | 值 |
| --- | --- |
| 原单号 / 渠道 | `ORD-20261203-7782` / `alipay` |
| 退款金额 | `12800` 分（¥128.00） |
| reconciler 配置 | `maxAttempts=5`，`backoff=[60000,120000,300000,600000]`（旧链路会沿此阶梯重试到深夜） |
| 最终停在 | **人工（`manual`）** |

时间线（与归档日志 `RETRO section=02` 一致）：

| 时刻 | 动作 | 结果 |
| --- | --- | --- |
| 02:01:00.000 | `SubmitRefund` | 建单 `executing`，生成 seq 1（`att-RF-20261203-02-1`，`initiated`） |
| 02:01:01.500 | `ReportOutcome(seq1, false, code=account_closed)` | 分类 `permanent`，尝试转 `failed_permanent`；订单立即转 `manual`，原因 `channel code "account_closed" classified as permanent failure; refund handed to manual handling` |
| 02:01:02.000 | `ScheduleRetry(seq1)` | 返回 `ErrManualRequired`，**不生成 seq 2**，阶梯档位一个都不消耗，尝试数仍为 1 |

尝试明细：

| 序号 | 尝试 ID | 渠道码 | 分类 | 计划时刻 | 最终状态 |
| --- | --- | --- | --- | --- | --- |
| 1 | `att-RF-20261203-02-1` | `account_closed` | `permanent` | —（永久失败直接人工，不进入阶梯） | `failed_permanent`（订单 `manual`） |

**永久失败原因一行**：收款账户注销（`account_closed`）是渠道明确给出的终局性失败，重试不会让账户恢复可用；修复后第一次回报即转人工、`ScheduleRetry` 直接返回 `ErrManualRequired`，不再按 60s/120s/300s/600s 阶梯空转到深夜，也不消耗重试次数。后续由运营核对收款账户、换卡或走线下退款；在渠道终态 `failed` 确认前，可退余额不回补。

### 3.3 `RF-20261203-03`：同一尝试重复回报幂等，阶梯固定且序号严格递增

| 项 | 值 |
| --- | --- |
| 原单号 / 渠道 | `ORD-20261203-7783` / `wechat` |
| 退款金额 | `39900` 分（¥399.00） |
| reconciler 配置 | `maxAttempts=3`，`backoff=[1000,2000]` |
| 最终停在 | **成功（`succeeded`，渠道终态 `success`）** |

时间线（与归档日志 `RETRO section=03` 一致；归档中可见 `duplicate reports same id=true states=failed_retryable/failed_retryable attemptCount=1`）：

| 时刻 | 动作 | 结果 |
| --- | --- | --- |
| 02:02:00.000 | `SubmitRefund` | 生成 seq 1（`att-RF-20261203-03-1`） |
| 02:02:00.800 | 回报① `ReportOutcome(seq1, false, rate_limited)` | seq1 → `failed_retryable` / `retryable` |
| 02:02:01.500 | 回报②（同一 `attemptID` 重复投递，同码） | 只更新 seq1，状态仍 `failed_retryable`；`AttemptCount=1`，**不新增尝试、次数不翻倍** |
| 02:02:01.500 | `ScheduleRetry(seq1, at=02:02:01.500)` | 第 1 次重试取第 1 档 `Delay=1000`，计划时刻 `02:02:02.500`，生成 seq 2 `att-RF-20261203-03-2`（`Seq=2`） |
| 02:02:02.600 | `ReportOutcome(seq2, false, channel_busy)` | seq2 → `failed_retryable` / `retryable` |
| 02:02:02.600 | `ScheduleRetry(seq2, at=02:02:02.600)` | 第 2 次重试按已生成尝试数取第 2 档 `Delay=2000`，计划时刻 `02:02:04.600`，生成 seq 3 `att-RF-20261203-03-3`（`Seq=3`） |
| 02:02:04.700 | `ReportOutcome(seq3, success=true, code="")` | seq3 → `confirmed_success`；订单转 `succeeded`，`ChannelTerminal=success`，`AttemptCount=3` |
| 02:02:04.70 后 | `ReconcileTerminal` | 终态 `success`，差异清单 1 条：`att-RF-20261203-03-3` 本地 `initiated` → 渠道 `success` |

尝试明细（归档 `RETRO section=03 row` 原文）：

| 序号 | 尝试 ID | 渠道码 | 分类 | 计划时刻 | 最终状态 |
| --- | --- | --- | --- | --- | --- |
| 1 | `att-RF-20261203-03-1` | `rate_limited`（同一 ID 收到两份回报） | `retryable` | 02:02:02.500（seq2 计划时刻） | `failed_retryable`（本地历史记录，已被后续成功终态超越） |
| 2 | `att-RF-20261203-03-2` | `channel_busy` | `retryable` | 02:02:04.600（seq3 计划时刻） | `failed_retryable`（本地历史记录，已被后续成功终态超越） |
| 3 | `att-RF-20261203-03-3` | —（成功回报无渠道码） | — | 02:02:04.600（本条计划执行时刻） | `confirmed_success`（订单 `succeeded`） |

**幂等说明一行**：两份回报的 `AttemptID` 完全相同，`ReportOutcome` 在已存在的尝试上原地更新，因此重复回报既不创建 seq 2/seq 3 的影子尝试，也不让 `AttemptCount` 翻倍；严格递增的序号只由 `ScheduleRetry` 在通过分类、未知闸门与上限检查后生成。

## 4. 三单结论汇总

| 退款单 | 金额 | 生成尝试数 | 重复回报是否增试 | 最终停在 | 处置要点 |
| --- | --- | --- | --- | --- | --- |
| `RF-20261203-01` | ¥500.00 | 1 | 无重复 | **成功** | 超时归未知 → 先查渠道 → 确认成功；未排重试，无双退，留 1 条差异 |
| `RF-20261203-02` | ¥128.00 | 1 | 无重复 | **人工** | `account_closed` 永久失败即转人工并记原因；阶梯不启动、不耗次数 |
| `RF-20261203-03` | ¥399.00 | 3 | 是重复回报但只更新同一尝试 | **成功** | 回报幂等；阶梯 1000/2000 固定两档；seq3 成功收敛，留 1 条差异 |

三单合计渠道确认成功金额 ¥899.00（01 与 03 各一笔原额），不存在同一退款单累计确认超过原单金额的情况；02 在渠道终态确认失败前余额不回补、停在人工待核。

## 5. 十二条行为落地对照

| 行为 | 落地位置 |
| --- | --- |
| 1. 建单校验、重复标识 `ErrRefundExists`、首尝试与序号从 1 递增 | `payment_refund_retry.go:220`（`SubmitRefund`） |
| 2. 三分类、未知码 `ErrUnknownChannelCode`、分类记在尝试上 | 码表 `payment_refund_retry.go:64`；`ClassifyFailure` `payment_refund_retry.go:215`；落字段 `payment_refund_retry.go:294` |
| 3. 超时转未知、订单保持执行、未知排期报 `ErrUnknownResultMustQuery` | `payment_refund_retry.go:300` 与 `payment_refund_retry.go:451`（`ScheduleRetry`） |
| 4. 未知先查、成功收敛、后续重试 `ErrRefundSettled` | `QueryChannelResult` `payment_refund_retry.go:387`；`confirmSuccessLocked` `payment_refund_retry.go:326` |
| 5. 渠道终态优先、已排下一试不得执行、差异清单逐条含本地/渠道状态 | 差异写入 `payment_refund_retry.go:346`；`ReconcileTerminal` `payment_refund_retry.go:542`；排期闸门 `payment_refund_retry.go:443` |
| 6. 仅可重试可排期、固定阶梯第 n 档按已生成尝试数取、序号严格递增、计划带延迟与时刻 | `ScheduleRetry` `payment_refund_retry.go:429`（档位 `payment_refund_retry.go:472`，建尝试 `payment_refund_retry.go:480`） |
| 7. 触顶不建新尝试、转人工记因、`ErrAttemptsExhausted`、`ListExhausted` | 上限闸门 `payment_refund_retry.go:462`；`CapAttempts` `payment_refund_retry.go:502`；`ListExhausted` `payment_refund_retry.go:565` |
| 8. 永久失败直转人工、`ScheduleRetry` 报 `ErrManualRequired`、不耗次数 | 永久分流 `payment_refund_retry.go:303`；人工态闸门 `payment_refund_retry.go:445` |
| 9. 跨尝试累计不超原单金额；失败当刻不回补、渠道终态确认后回补 | 成功金额守卫 `payment_refund_retry.go:334`（`ErrAmountExceeded` 定义于 `payment_refund_retry.go:27`）；失败回补 `payment_refund_retry.go:373`；用例 `payment_refund_retry_spec_test.go` 的 `TestSpecAmountLedgerRestoresOnlyAfterChannelFailure`、`TestSpecDoubleSuccessCannotExceedOriginalAmount` |
| 10. 查询无结论且次数到顶：不新尝试、转人工、尝试留未知待核 | `QueryChannelResult` 空终态分支 `payment_refund_retry.go:400`；用例 `TestSpecQueryInconclusiveAtCapGoesManual` |
| 11. 重复回报幂等不增试、按尝试标识归属、跨尝试不覆盖、已结算异结论 `ErrAttemptSettled` | `ReportOutcome` `payment_refund_retry.go:261`（已结算分支 `payment_refund_retry.go:274`） |
| 12. `ManualTakeover` 原因非空并停止重试；`CapAttempts` 三字段；`AttemptsOf`/`GetRefund` 返回副本 | `ManualTakeover` `payment_refund_retry.go:520`；`CapAttempts` `payment_refund_retry.go:502`；`GetRefund` `payment_refund_retry.go:580`；`AttemptsOf` `payment_refund_retry.go:592`；副本用例 `TestSpecReturnedValuesAreCopies` |
| 配置校验（`maxAttempts≥1`、阶梯非空/正延迟/不递减） | `NewRefundRetryReconciler` `payment_refund_retry.go:155` |

## 6. `go test ./...` 记录归档

归档命令（在模块根目录 `/home/cat/feedback/uid65596` 执行）：

```bash
go test ./... -count=1          # 摘要：docs/go-test-summary.log，两个包均 ok，EXIT=0
go test ./... -count=1 -v       # 全量逐条：docs/go-test-record.log，24 条 PASS / 0 条 FAIL
go build ./...                  # docs/quality-checks.log：build_exit=0
go vet ./...                    # vet_exit=0
gofmt -l .                      # 无输出（gofmt 干净）
go test -race ./... -count=1   # 两个包均 ok，race_exit=0
```

`tests/` 下规定的 15 条用例（归档日志中全部 `--- PASS`）：

1. `TestNewRejectsInvalidConfig` — 非法上限/空阶梯/零延迟/递减阶梯均 `ErrInvalidConfig`
2. `TestSubmitRefundCreatesFirstAttempt` — 建单 executing、AttemptCount=1、seq 1 initiated 且 ID 非空
3. `TestSubmitRefundRejectsInvalid` — 空标识 `ErrInvalidRefund`、零金额 `ErrInvalidAmount`、重复标识 `ErrRefundExists`
4. `TestClassifyFailureGroupsChannelCodes` — 6 个码三分类正确，未知码 `ErrUnknownChannelCode`
5. `TestTimeoutOutcomeIsUnknownAndBlocksRetry` — timeout → unknown_result，排期报 `ErrUnknownResultMustQuery`，不增尝试
6. `TestQuerySuccessSettlesRefund` — 查询成功 → 订单 succeeded、尝试 confirmed_success、再排期 `ErrRefundSettled`
7. `TestQueryTerminalOverridesLocalRetryRecord` — 渠道成功压过本地 failed_retryable，计划 seq2 已排出但被挡；`ReconcileTerminal` 返回 1 条差异且本地状态为 `failed_retryable`
8. `TestPermanentFailureGoesManual` — `account_closed` 即 manual 且原因非空，排期 `ErrManualRequired`，仍只有 1 尝试
9. `TestRetryLadderUsesFixedDelays` — 第 1 档 100ms 计划 seq2@1100；第 2 档 200ms 计划 seq3@1400
10. `TestAttemptCapExhaustsAndGoesManual` — 3 次用尽后第 4 次排期 `ErrAttemptsExhausted`、订单 manual、`ListExhausted` 命中
11. `TestManualTakeoverBlocksRetry` — 原因非空转 manual 并阻断重试；空原因 `ErrInvalidReason`
12. `TestDuplicateOutcomeReportKeepsOneAttempt` — 同尝试重复回报返回同一 ID、状态不变、尝试数与计数均为 1
13. `TestConflictingReportAfterSettleRejected` — 成功结算后收到失败回报返回 `ErrAttemptSettled`，订单仍 succeeded
14. `TestCapAttemptsReportsUsage` — `Used/Max/Exhausted` 随尝试增长正确翻转
15. `TestReconcileWithoutTerminalFails` — 未查询对账报 `ErrTerminalUnknown`；非法终态 `pending` 报 `ErrInvalidTerminal`；未知退款查询为空

根包补充 9 条（同一份归档日志，全部 `--- PASS`）：`TestSpecConfigBoundaries`、`TestSpecAmountLedgerRestoresOnlyAfterChannelFailure`、`TestSpecDoubleSuccessCannotExceedOriginalAmount`、`TestSpecQueryInconclusiveAtCapGoesManual`、`TestSpecReturnedValuesAreCopies`、`TestSpecReconcileIsStableAndCarriesLocalChannelStates`、`TestSpecListExhaustedKeepsSubmissionOrder`、`TestSpecReportUnknownAttemptAndCrossRefundIsolation`、`TestRetrospectiveTimelines`。

## 7. 复现方式

```bash
cd /home/cat/feedback/uid65596
go test ./... -count=1
```

预期输出：

```text
ok  	gsb/batch56-go-app-payment-08	0.00x s
ok  	gsb/batch56-go-app-payment-08/tests	0.00x s
```
