# 三段汇率来源与版本核对说明

模块 `gsb/batch56-go-app-billing-05`，实现文件 `billing_fx_snapshot.go`。
同一笔用量（示例：100 EUR，发生日 2026-03-01，账期 2026-03，记账币种 CNY，账单币种 USD）
在三个阶段的取值来源、版本与读数如下，三段各自记账，任何重算整段一致，不跨段混用。

## 第一段：发生日折算（recorded → converted）

- 取值来源：`rates` 台账中键为 `发生日|来源币种|记账币种` 的快照，只取发生日当天，
  缺失即转入 `pending` 并返回 `ErrRateMissing`，不借用前后任何一天的汇率。
- 版本核对：`PutRate` 对同一键拒绝低版本覆盖高版本（`ErrStageMismatch`）；
  折算时把该快照的来源与版本整体抄入用量的 `usageRate`，之后 `rates` 台账再更新也不影响已折算金额。
- 读数：100 EUR × 8（ECB v3，2026-03-01）= 800 CNY 记账金额；
  `RateOrigin(id, 1)` 返回 `("ECB", 3, true)`，此时 `RateOrigin(id, 2)` 返回 `false`。

## 第二段：账期锁定（converted → locked）

- 取值来源：`locks` 台账中该账期的锁定汇率，只接受 `记账币种 → 账单币种` 币对，
  币对不符返回 `ErrStageMismatch`；账期未锁定就折账单币种返回 `ErrRateMissing`。
- 版本核对：同一账期只能锁定一次，重复锁定相同汇率幂等返回成功，
  锁定不同汇率返回 `ErrPeriodLocked`；锁定汇率存放在独立只读台账，
  后续 `PutRate` 无法覆盖它。折算时把锁定快照的来源与版本整体抄入用量的 `lockRate`。
- 读数：锁定前 `BillTotal("2026-03")` 为 0（未折算、已折算未锁定的用量都不计入）；
  锁定后 800 CNY × 0.125（Treasury v7）= 100 USD 账单金额，
  `BillTotal("2026-03")` 为 100；`RateOrigin(id, 2)` 返回 `("Treasury", 7, true)`。
  记账币种台账保持 800 CNY 不变，锁定汇率只作用于账单币种金额。

## 第三段：退款回冲（复用第一段汇率）

- 取值来源：用量在第一段记住的 `usageRate`（发生日汇率），不按退款当日汇率重算，
  也不使用账期锁定汇率；退款跨账期时仍用原交易汇率。
- 版本核对：退款金额 = 退款原币金额 × `usageRate.Value`，来源与版本以
  `RateOrigin(id, 1)` 读数为准；示例中发生日汇率后续被更新为 9（ECB v4）后，
  退 50 EUR 仍按 v3 的 8 回冲，得 400 CNY。
- 读数：退款不改变用量状态与账单合计，只返回回冲的记账币种金额。

## 待定价补价（pending → converted）

- 发生日汇率缺失时用量进入 `pending`，`PendingCount` 加一；补价前重复 `ResolvePending`
  继续返回 `ErrRateMissing` 并保持 `pending`。
- 补价后重新折算仍以原发生日为准取 `rates` 中该日快照，不采用补价当天的汇率，
  成功后状态回到 `converted`，来源与版本重新记入第一段。

## 一致性约束

- 所有折算与锁定在同一把互斥锁的临界区内完成，并发折算不会看到半套来源版本。
- 重复折算（`ConvertAtUsageDate` / `ConvertToBillCurrency`）幂等，直接返回首次结果；
  重复锁定相同汇率幂等，锁定不同汇率报错。
- 验证：`go test ./...` 全部通过，`go test -race -count=2 ./...` 无数据竞争。
