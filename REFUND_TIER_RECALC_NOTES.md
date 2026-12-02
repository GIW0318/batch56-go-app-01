# billing_refund_tier_recalc 交付说明

模块：`gsb/batch56-go-app-billing-04`，包 `task`。交付文件：`billing_refund_tier_recalc.go`。

验证（模块根目录）：

```bash
go build ./...
go vet ./...
go test ./... -count=1   # 15 条用例全部 PASS，tests/ 下测试文件未修改
```

## 1. 计费快照是唯一回冲口径

- `CloseBill` 时冻结用量行（`Lines`）并按共享累计用量一次性生成 3 个阶梯段：
  `[0,100)` 100 分/单位、`[100,500)` 80 分/单位、`[500,+∞)` 60 分/单位；
  段金额 = 该段占用单位数 × 该段单价，与调用方传入的行金额相互独立。
- 快照之后的退款、分摊、重算都只读取关账时的行金额与段单价；本实现没有任何
  “当前价”入口，退款受理后的调价不可能进入计价。
- `SubmitRefund` 只受理已关账账单；累计已退用量/金额分别保存在
  `Bill.RefundedUnits`、`Bill.RefundedCents`，剩余额度按
  `TotalUnits-RefundedUnits` 与 `TotalCents-RefundedCents` 两条独立通道校验，
  超任一额度即 `ErrInvalidRefund`，用量与金额不互相抵扣；失败退款不累计。

## 2. 未结算档位段的重算边界

- `FreezeSettledTiers(billID, tiers)` 把指定段标记为 `Settled=true`（下标与
  `TierSegment.Index` 一致，越界返回 `ErrTierIndex`）。
- `RecalcOpenTiers` 用 `剩余共享用量 = TotalUnits - RefundedUnits` 重新计算
  每个**未结算**段的目标单位数与目标金额；`Settled` 段直接跳过，金额、单位、
  结算标记原样保留。即使退款使累计用量跌穿该段下边界、按新曲线重算会变小，
  已结算段也不生成任何冲销（例如冻结第 0 段后退 250/300 单位，第 0 段仍保留
  10000 分，差额只来自第 1 段 16000→0，delta = -16000）。
- 差额按**增量**计算：`delta = Σ(未结算段目标金额 - 其当前工作金额)`，随后把
  未结算段的工作值更新为目标值。因此同一账单在没有新退款时重复触发，第二次起
  目标值与当前值一致，返回 0（幂等）；每来一笔新退款，下一次重算只产生该笔
  引起的增量，多笔调整可逐笔累计。
- 重算结果只写入 `Bill.PendingDelta` 并反映在 `Bill.Segments` 的工作视图上；
  `Bill.TotalCents`、原始 `Lines` 与关账快照始终不变，原账单不被改写。
- `PostAdjustment` 把 pending 差额落成一条独立 `Adjustment`（金额即本次
  delta，符号为负），随后清空 pending；无差额时返回 `ErrNoAdjustment`。
- `LinkBillVersion(adjustmentID, version)` 只接受账单关账版本 `Bill.Version`：
  版本不符返回 `ErrVersionMismatch` 且调整行保持未绑定；绑定成功后
  `Posted=true`，重复绑定返回 `ErrAdjustmentPosted`。`AuditDelta` 只汇总
  已绑定（`Posted`）调整行，因此每条审计差额都能对应到一次 `RecalcOpenTiers`
  + `PostAdjustment` + `LinkBillVersion` 的逐笔记录。调整行属于原账单版本，
  展示上只应进入下一版账单，原单金额/档位保持原样。
- 全额退款且全部段未结算时，剩余用量为 0，各段目标金额为 0，delta 恰好等于
  未结算段原金额合计（与 `TestFullRefundDeltaEqualsOriginalAmount` 一致）；
  若部分段已冻结，则只要求未结算段差额合计等于这些段的原金额合计。

## 3. 分币差与按行比例分摊

- `AllocateByLine(refundID)` 以关账快照中各用量行的**原金额**为权重，按
  `share_i = refund.AmountCents * line.AmountCents / Σ line.AmountCents`
  做整数整除（向下取整到分），不按行数平均。
- 整除后所有行份额之和可能比退款金额少 `r` 分（`0 ≤ r < 行数` 的分币差）：
  把 `r` 分**一次性**加到原金额最大的那一行（多行并列最大时取账单中的第一行，
  结果确定），保证 `Σ allocation = refund.AmountCents`，且比例分摊本身使
  每行份额不超过其原金额。
- 分摊结果缓存在 `Refund.Allocation` 并置 `Allocated=true`；重复调用直接返回
  已登记结果的副本，不再重新计算、不二次扣减，也不改动账单累计退款额
  （累计额在 `SubmitRefund` 时已登记一次）。
- 示例：行金额 100/200/300、退款 100 分时，整除份额 16/33/50，余 1 分补到
  最大行 l3，结果为 `{l1:16, l2:33, l3:51}`，合计 100。

## 4. 快照往返与恢复后继续退款

- `Snapshot()` 导出带 magic/schema 的 JSON 信封，包含账单（含行、段、累计
  退款、pending delta）、退款（含分摊 map 与 Allocated）、调整行（含绑定
  状态/版本）、各类提交顺序与调整行序号。
- `Restore` 校验 magic/schema，空数据或非法 JSON/格式返回
  `ErrBadSnapshot`（可用 `errors.Is` 判定），并整体替换账本。
- 恢复后账单版本、退款累计额度、按行分摊、已绑定调整行与 `AuditDelta` 均与
  快照一致；在恢复后的账本上继续提交退款，额度从恢复的累计值起算，不会重复
  扣减；后续重算/调整/审计与正常流程完全一致（已用临时场景验证：快照前
  -4000 已绑定，恢复后再退 50 单位，增量重算仍为 -4000，审计合计 -8000）。

## 5. 幂等与对账要点

- 同一账单重复 `RecalcOpenTiers`：第二次及以后差额为 0。
- 同一退款重复 `AllocateByLine`：返回同一分摊，不二次补币。
- 同一调整行重复 `LinkBillVersion`：第二次起 `ErrAdjustmentPosted`。
- 对账链：`Σ 已绑定 Adjustment.DeltaCents == AuditDelta(billID)`；
  每笔调整对应一次未结算段增量重算；原账单 `TotalCents` 恒等于关账快照总额。
