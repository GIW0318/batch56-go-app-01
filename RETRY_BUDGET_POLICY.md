# 重试预算口径说明（SchedulingRetryBudget）

面向值班组的一页止损口径：一条重试链还能试几次、什么时候必须停、停下来算哪一类结果。

## 一、预算四要素（建预算时固定，运行期不可变）

- `MaxAttempts`：次数硬顶，一条链最多排入的尝试条数（不含耗尽登记）。
- `Deadline`：绝对截止时刻，退避只推迟下一次尝试，永远不挪动截止。
- `BaseDelay` / `MaxDelay`：基础退避与退避硬顶；任一非正或 `MaxDelay < BaseDelay` 建预算即返回 `ErrInvalidBudgetSpec`。

## 二、什么时候必须停（两道止损线，先到者生效）

- 次数线：已排入尝试数达到 `MaxAttempts`，理由记 `attempts`。
- 截止线：排程时刻 `now >= Deadline`，理由记 `deadline`。
- 失败结算时若下一次最早时刻 `NextAt >= Deadline`，按截止收口，`NextAt` 直接截到 `Deadline`，不再排下一次。
- 触发任一线即登记**一条且仅一条**预算耗尽记录（状态 `budget_exhausted`），预算进入 `exhausted` 终态，之后 `PlanAttempt` 一律返回 `ErrBudgetExhausted`，人工 `Exhaust` 追加返回 `ErrBudgetState`。
- `Cancel` 是与耗尽并列的终态：在途尝试标记为 `cancelled`，之后排程与失败结算都返回 `ErrBudgetCancelled`，`CanRetry` 为假。终态之间互不转换。

## 三、停下来算哪一类结果（三套计数互不混淆）

- `TotalAttempts`：真正排入过的尝试条数；耗尽登记不是尝试，不计入；成功不回退、不清零。
- `FailedCount`：只数结算为 `failed` 的尝试；耗尽与取消都不算失败，历史失败条数永不回退。
- `ExhaustedCount`：单独计预算耗尽条数；并发下也只会是 1。
- 尝试登记按序号从 1 递增，耗尽记录追加在末尾（序号接续但不占尝试名额），`Attempts()` 全量按序可读。

## 四、退避口径

- `NextDelay(n)`：从 `BaseDelay` 起按同一类别连续失败次数逐次翻倍，达到 `MaxDelay` 后恒等封顶；同一输入恒等返回，无抖动。
- 口径：连续 1 次失败用 `BaseDelay`，第 n 次用 `min(BaseDelay * 2^(n-1), MaxDelay)`。
- `RecordFailure` 返回的 `NextAt = 结算时刻 + Delay`；越过截止时按上一节收口。

## 五、分类连续计数（报表口径）

- 连续失败按错误类别各自维护，`ContinuousFailures(class)` 按类别读取。
- 同一类别连续失败中间夹了一次其他类别失败，原类别计数中断归零，本次类别从 1 重新累计。
- `RecordSuccess(class)` 只清零传入类别，其他类别不受影响；成功只影响连续计数，不动总量与历史失败。

## 六、并发与快照

- `PlanAttempt`、`RecordFailure`、`Cancel` 等所有状态变更在同一把互斥锁的临界区内完成“判定 + 登记”，不会排到次数硬顶之外，也不会产生两条耗尽登记。
- `Snapshot` 导出某一时刻的完整状态（规格、预算状态、尝试登记、在途标记、失败/耗尽计数、耗尽理由、分类连续计数）；`Restore` 只接受同规格实例，深拷贝恢复，已登记尝试不重复计数，恢复后下一次排程序号继续递增。
