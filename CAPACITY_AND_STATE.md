# 容量与状态说明（RestrictionAppeal）

## 三本账
- 拒绝账：`denials[customer]` 按发生顺序保存 `Denial`；受限客户每次 `SubmitBooking` 追加一条，申诉驳回再追加一条（申诉原因，`Slot` 为空表示裁定级拒绝）。`DenialCount` 即该账本长度。
- 暂留账：`holds` 记录每个 `AppealHold` 的绝对到期时刻 `ExpiresAt = now + ttl` 与状态 `held / converted / released`；只有 `held` 占用容量。
- 容量账：`CapacityUsed = 正式预约数 + 状态为 held 的暂留数`，统一由临界区内的 `occupied()` 计算，任何时刻不超过构造容量。

## 状态流转
- 客户限制：`ApplyRestriction`（原因码须在预定义集合内，否则 `ErrUnknownReason` 且零副作用）→ 生效 `Active=true`；`LiftRestriction` 仅置 `Active=false`，历史拒绝与已关闭申诉均不回滚、不重开、不补预约。
- 申诉：仅生效受限客户可开，状态 `open → approved / rejected`；已关闭再裁定返回 `ErrAppealResolved`。
- 暂留：仅 `open` 申诉可申请，`ttl` 必须为正（否则 `ErrInvalidTTL`）；`SubmitBooking` 永远不创建暂留，重复受限请求只加拒绝数，不触碰任何已有暂留。
- 裁定：通过时该申诉下所有 `held` 暂留原地转为 `converted` 并补登正式预约（占用容量不变，只是科目重分类）；驳回时 `held` 暂留全部 `released`、容量归还、拒绝数 +1。无暂留的通过只关申诉，不生成预约。
- 释放：`ReleaseHold` 对 `released` 幂等（不重复归还），对 `converted` 返回 `ErrHoldConverted`；`ExpireHolds(now)` 扫描所有 `ExpiresAt <= now` 的 `held` 暂留，统一释放并返回本次条数，重复扫描返回 0。

## 并发与一致性
- 单一 `sync.Mutex` 串行化提交、暂留、裁定、释放与扫描；容量检查与写入、拒绝计数、暂留状态变更在同一临界区内完成，因此容量绝不超卖，正式预约编号按临界区获取顺序单调生成、互不重复。
- 暂留计入总占用（其他客户会收到 `ErrCapacityFull`），但不出现在 `Bookings()` 中，即不作为普通预约展示。
- 到期扫描与申诉裁定并发时，先拿到锁的路径落库；后到路径只看到终态：已释放则跳过、已转换则跳过，同一暂留不会被释放两次，容量只归还一次。
- 所有时间判断只使用调用方传入的 `now`，实现不读取系统时钟。
