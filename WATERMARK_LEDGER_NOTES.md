# 计量水位账实现说明（gsb/batch56-go-app-billing-10）

改动落在 `billing_meter_watermark.go`，围绕 `MeterLedger` / `MeterEvent`
补全水位、空洞、估算、补齐、重置五条主线；官方测试
`tests/test_billing_meter_watermark_test.go` 未做任何改动，另在
`tests/extra_verify_test.go` 补充乱序与并发自验。原始跑测输出见
`artifacts/go-test-record.log`。

## 水位推进与估算补齐口径

**状态模型。** 每个计量点 `MeterID` 对应一个 `meterState`，在第一条合法
事件到达时建档；没有事件的计量点视为未建档，所有查询/结算/补齐/重置均
返回 `ErrUnknownMeter`。计量点内按代际保存 `generationState`（当前水位
`watermark`、已收事件 `events`、每个被估算序号的单价 `estimated`、已补齐
标记 `doneDiff`、空洞起算时间 `gapSince`），账目行 `lines` 跨代际只追加、
每行带 `Generation`，历史永久保留。

**校验与去重。** `NewMeterLedger(waitWindow)` 在窗口 `<= 0` 时直接返回
`ErrInvalidArgument`。事件的 `MeterID` 为空、`Seq < 1`、`Quantity < 0`、
`Generation < 1` 一律返回 `ErrInvalidEvent`，不进锁内状态。同一计量点、
同一代际、同一序号只认第一次：重复上报返回
`RecordResult{Duplicate: true, Accepted: false}`，不追加第二条账目行；
并发下由同一把锁串行化，8 个相同序号并发只有 1 个 `Accepted`。

**水位只前进、不越洞。** 水位表示“已连续入账到的最大序号”。当前代事件
按 `(代际, 序号)` 落表：`Seq == watermark+1` 时立即记一条 `normal` 行并把
水位 +1，随后循环抽干所有连续就绪事件（例如补齐 `2` 后自动连带入账缓存
的 `3`）；`Seq > watermark+1` 的乱序事件只缓存、不记账，水位不动；
`Seq <= watermark` 的路径不可能产生第二条正常账（已在去重/估算分支处理）。
因此水位单调不减，任何重放都不会回退或跳过空洞。

**空洞识别与等待窗口。** 空洞取“缓存中大于水位的最小序号” `minCached`：
仅当 `minCached > watermark+1` 时存在空洞，区间为
`[watermark+1, minCached-1]`；没有缓存事件（或最小缓存恰好等于
`watermark+1`）时 `DetectGap` 返回 `open=false`。空洞自“首次成为队首空洞”
的那次上报时刻（触发事件的 `At`）起算，记为 `gapSince`；同一区间保持打开
期间不刷新起算点，区间被结算后暴露的下一段空洞从结算时刻重新起算。
`EstimateGap` / `SettleEstimated` 在 `now-gapSince < waitWindow`
（未满窗口，含差 1 秒）时返回 `ErrGapWindowNotElapsed` 且不做任何写入；
恰好满窗（`== waitWindow`）放行。

**估算定价。** 单价取“缺口前一格已入账事件”的单条用量，即
`events[watermark].Quantity`；当 `watermark == 0`（缺口从序号 1 开始）时，
改取“缺口后最近一条”也就是 `events[To+1]`（即 `minCached`）的用量。
缺口估算总量 = 单价 × 缺口序号数 `(To-From+1)`。`EstimateGap` 只计算返回
`Estimate{From,To,Quantity}`，不落账；满窗后 `SettleEstimated` 才真正出账。

**结算即推进、账目按序号顺序。** `SettleEstimated` 对整段空洞追加**一条**
`LineEstimated` 行（`Seq=From`、`To=To`、`Quantity=估算总量`），并把区间内
每个序号的“每序号估算单价”记入 `estimated[seq]`；随后把水位直接推到
`To`，再由 `drainLocked` 把 `To+1` 起的连续真实事件依次记为 `normal` 行。
于是账目顺序与序号顺序一致：`normal(缺口前) → estimated(整段缺口) →
normal(缺口后连续段)`。官方用例：`1@10`、`4@40`，窗口 50，空洞 `[2,3]`，
`now=160`（缺口首现于 `At=110`）满窗；单价取序号 1 的 10，估算
`10×2=20`，结算行 `{Seq:2, To:3, Qty:20, estimated}`，水位 `1→3` 后抽干
序号 4，最终水位 4、三行 `10+20+40=70`。结算后队首空洞消失，再次
`EstimateGap`/`SettleEstimated` 均返回 `ErrNoGap`，估算不可重复触发。

**补齐只追加差异。** 已估算序号的真实事件通过 `ReconcileLate`（或上报路径
识别到 `estimated[seq]` 后自动走同一内核）处理：差异
`Difference = 实际用量 - 该序号每序号估算单价`，追加一条
`LineDifference` 行（`Seq=该序号`、`Quantity=Difference`，可为负），
原 `LineEstimated` 行原样保留、绝不回写或整体重算；`DiffLine` 同时回带
`Estimated/Actual/Difference`。官方用例中序号 2 估算单价 10、实报 25，
追加差异行 `+15`，总额 `70→85`。对未估算序号（包括已正常入账的序号 4）
调用补齐返回 `ErrNotEstimated`，不会悄悄转成普通入账。同一补齐重放幂等：
已补齐的序号再次调用只回带首次差异、`appended=false`，不再追加行，
同一代际任意重放不改变总额。

**重置与代际隔离。** `ResetMeter(id)` 要求计量点已建档（否则
`ErrUnknownMeter`），随后 `currentGen++`、为新一代建空 `generationState`
（水位 0、无事件/估算），旧代际状态与全部历史行保留。新一代从序号 1
重新计费，新行带新 `Generation`。任何 `Generation != currentGen` 的迟到事件
（典型为重置后旧代际序号，哪怕与新代际序号撞号）只进入 `foreign` 归档并
返回 `RecordResult{Archived: true, Accepted: false}`，不计费、不推进当前
水位；重复的旧代际事件按 `(代际,序号)` 判重为 `Duplicate`。对旧代际估算
序号调用 `ReconcileLate` 同样只归档、不追加差异。

**读取副本与合计。** `Lines` 在锁内 `make` 新切片并 `copy`，返回的是值拷贝
（`LedgerLine` 全为值字段），调用方改写返回值或 append 都污染不到账本；
`TotalQuantity` 在同一把锁内对全部行（含 estimated/difference、跨代际）
按 `Quantity` 求和，差异行为负时总额相应调减。

**并发与原子性。** 上报、`AdvanceWatermark`、`DetectGap`、`EstimateGap`、
结算、补齐、重置以及全部读方法都持有同一把 `sync.Mutex`；“追加账目行 +
写估算表 + 推进水位 + 抽干后续行”在一次临界区内完成，锁释放前其他 goroutine
看不到中间态，读方不会见到推进一半的水位或写了一半的账目。并发同序号上报
由 map 判重保证仅一次接受；并发结算同一空洞只有一个赢家出估算行，其余得
`ErrNoGap`；并发补齐同一序号只有一条差异行。

## 跑测记录

环境：Go `go1.23.4 linux/amd64`，模块 `gsb/batch56-go-app-billing-10`。
复跑：

```bash
cd /home/cat/feedback/uid65505
gofmt -l .          # 无输出
go vet ./...        # 通过
go build ./...      # 通过
go test ./... -count=1 -v
go test ./... -count=1 -race
go test ./tests/ -count=20
```

结果：`go test ./...` 共 26 条测试全部 `PASS`、0 失败；其中官方
`tests/test_billing_meter_watermark_test.go` 的 **15 条全绿**：

1. `TestNewMeterLedgerRejectsNonPositiveWindow`
2. `TestRecordEventRejectsInvalid`
3. `TestSequentialEventsBillAndAdvance`
4. `TestDuplicateSequenceNotBilledTwice`
5. `TestOutOfOrderDoesNotRegressWatermark`
6. `TestDetectGapReportsMissingSpan`
7. `TestEstimateRequiresWaitWindow`
8. `TestSettleEstimatedBillsGapAndAdvances`
9. `TestSettleWithoutGapFails`
10. `TestLateReconcileEmitsOnlyDifference`
11. `TestReconcileUnknownOrUnestimatedFails`
12. `TestResetMeterStartsNewGeneration`
13. `TestEstimateGapAfterSettleNoLongerOpen`
14. `TestConcurrentRecordSingleAcceptance`
15. `TestUnknownMeterQueriesFail`

自行补验的 11 条（`tests/extra_verify_test.go`，均 PASS）：零水位估算取缺口后
最近用量与补齐、多段空洞按序结算与窗口重计时、`Lines` 返回副本隔离、未知
计量点全接口报错与非法补齐、重置后旧代际归档/撞号不重复计费/旧代际补齐
不入账、负差异调减、5 组确定性乱序排列按序号顺序入账、64 序号并发上报 +
16 重复风暴 + 4 读方、32 并发结算单赢家、32 路并发补齐（Record 与
Reconcile 混合）单差异行、上报/结算/补齐/重置/读方混合 race 压测。

`go test ./... -count=1 -race` 无数据竞争；`go test ./tests/ -count=20`
重复压测通过。完整带时间戳输出保存于 `artifacts/go-test-record.log`。
