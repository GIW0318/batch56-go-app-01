# batch56-go-app-moderation-08

- 模块路径：`gsb/batch56-go-app-moderation-08`
- 包名：`task`
- 实现文件：`moderation_credit_daily_cap.go`
- 测试目录：`tests/test_moderation_credit_daily_cap_test.go`

## 题面

运营周报上，一位作者的信用分两天里从九十二掉到四十一：周一批量删了七条违规内容，每一条都按满额扣分，单日净扣没有上限；周二又收到一条补扣，分数直接见底，作者申诉时运营才发现周一的扣分里有一半发生在同一天，却没有进待生效池，周报上的加减分流水和信用分变化因此对不上。请在 gsb/batch56-go-app-moderation-08 的 moderation_credit_daily_cap.go 中实现 ModerationCreditDailyCap，把信用分的日净变化、待生效池与档位判定做成可解释的账。

需要落实的公开入口：NewModerationCreditDailyCap(startCredit, dailyDeductCap, dailyAddCap int) *ModerationCreditDailyCap；PostEvent(authorID, eventKey string, delta int, at time.Time) (LedgerEntry, error)；SettleDay(authorID string, day time.Time) (int, error)；ReleasePool(authorID string, day time.Time) (int, error)；CreditOf(authorID string) int；PendingPool(authorID string) int；AdjustManual(authorID string, delta int, at time.Time) error；Ledger(authorID string) []LedgerEntry；TierOf(authorID string) string；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为要求：

1. 事件按自然日结算净变化，单日净扣与净加各有独立上限，互不挤占；日期以传入的 at 为准，只取日期部分。
2. 落在上限内的部分立即计入信用分，超出部分进入待生效池，记录在流水里，不直接丢弃，也不改写原始增量；生效量与入池量之和必须等于原始增量。
3. 待生效池在次日首次结算时按当日剩余额度释放，仍有超出就继续留池，逐日释放直到清零；释放不产生新的流水条目。
4. 同一事件键重复提交幂等，第二次返回第一次的流水，不重复扣分也不重复入池；事件键为空返回明确错误。
5. 流水逐条记录事件键、原始增量、生效量与入池量，按提交顺序排列，重复事件不新增条目。
6. 某一天结算后该日封账，再向该日提交事件返回 ErrDayClosed；封账只拒新事件，不改已生效的分数。
7. SettleDay 返回该日已生效的净变化合计，重复结算返回同一结果，不重复加分或扣分。
8. 待生效池的释放量按当日剩余额度封顶，额度用完后同日再释放返回零；次日重新获得额度后继续释放。
9. 信用分只影响之后的档位判定：不低于八十分记可信，不低于五十分记正常，低于五十分记受限，已生效的处置不回滚；同一作者跨天变化按新分数重新定档。
10. 人工调整单独记账，不占用当日净变化上限，也不混入事件流水，调整后的分数仍按阈值定档。
11. 快照保存信用分、待生效池与流水，恢复后逐项一致，恢复不重放已入池的事件。
12. 当日同时有加分与扣分时，按净变化结算，加分与扣分都不越过各自上限，也不把一方的溢出挪给另一方。

硬约束：同一作者同一天的事件在并发提交下按上限结算，生效总量不得超过单日上限；待生效池跨天累积时按入池顺序释放，释放不越过当日剩余额度；结算与入池在同一临界区内完成；信用变化不回溯改写已经生效的处置档位；同一天的上限只按生效量计算，入池量不重复占用上限。

交付门槛是在模块目录跑通 go test ./...，15 个用例全绿且测试不被改动；并发提交、跨天释放、封账后补录三类自查各留一份记录。交付实现、跑测输出与一页以内的日上限、待生效池口径说明。

## 运行

在模块目录执行：

```bash
go test ./...
```
