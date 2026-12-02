# batch56-go-app-booking-03 / booking_reschedule_chain

模块路径：`gsb/batch56-go-app-booking-03`
包名：`task`
实现文件：`booking_reschedule_chain.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-booking-03` 导入实现）

## 题面

客服交接班的工单夹里，同一张预约单被改了三次：客户说只补了四十元差价，账单却显示第三次比第二次还便宜；前台说新时段已经锁住，原时段却还挂在日历上；最麻烦的一单是最后一次改期报错后，新旧两个时段一起消失，客户第二天到店没有位置。问题落在模块 gsb/batch56-go-app-booking-03 的 booking_reschedule_chain.go，包名 task，类型 RescheduleChain，负责把一次预约的所有改期串成可追溯的修订链，并在同一次提交里完成新时段占用与旧时段释放。关键入口保持以下签名：

NewChain(opts ChainOptions) (*RescheduleChain, error)
QuoteReschedule(toSlot string) (RescheduleQuote, error)
HoldNewSlot(toSlot string) (HoldToken, error)
CommitSwap(token HoldToken, at int64) (Revision, error)
RollbackSwap(token HoldToken) error
PriceDelta(toSlot string) (int64, error)
RemainingChanges() int
History() []Revision
CancelWindowEnd() int64
Snapshot() RescheduleSnapshot
Restore(RescheduleSnapshot) error

需要修好的行为：
1. 建链只接受非空预约号、非空初始时段、正数最大改期次数与正数快照版本；初始时段在最初价格快照里查不到价格时拒绝建链，不生成半条链。
2. 试算改期返回目标时段、差价、快照版本与政策版本；同价目快照中目标时段价格减去最初时段价格即为差价，目标等于当前时段或价格缺失都直接报错。
3. 新时段先占用，占用成功后链进入换位中；占用失败返回时段不可用，链仍停在已确认态，原时段不受影响。
4. 换位提交先释放旧时段；释放成功才把新时段记为当前时段并追加一条修订，修订号从一递增，记录新旧时段、差价、快照版本与政策版本。
5. 旧时段释放失败时，同一次提交内回滚新占位，链回到已确认态，原时段保持有效，不追加修订，剩余次数不减少；若回滚新占位本身也失败，链进入待人工悬挂态，原时段仍然有效。
6. 主动放弃换位只释放新占位，不动旧时段，不写修订；已失效或未知的占位令牌一律拒绝。
7. 差价始终按最初确认快照的价格与政策版本计算，不采用上一次改期后的价格；连续改期时每一次修订都记录同一个最初快照版本。
8. 改期次数在修订链上累计，成功改期才扣减；次数用尽后试算与占位都返回次数已尽，只能取消后重新预订。
9. 取消把链置为已关闭，之后不再接受占位与提交；重复取消保持关闭。历史修订按修订号返回，调用方修改返回切片不得影响链内记录。
10. 改期成功后，取消窗口按新时段的提交时刻重新起算，不继承旧窗口的剩余时长；快照恢复后窗口终点与当前时段保持一致。

硬约束：新旧时段的占用与释放在同一次提交流程内完成，任何一步失败都不能留下半改状态，也不允许先删旧位再试新位；最初价格快照在链内只读，后续价目表下架也不影响已有链的差价复算；修订链只追加不修改，历史条目对外只读，快照导出与恢复保持同一份价格与政策版本。

改完在模块目录跑测试；提交时附一段回滚说明，交代旧位释放失败后链停在哪个状态、新占位如何退回。实现只落在 booking_reschedule_chain.go。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
