# batch56-go-app-dispatch-04

## 题面

周一站长会上，运营把插单前后的两张排队截图并排投在幕布上：急单插进来之后，原本排在一号到五号的普通单全部往后挪了一位，收件顺序和承诺时效一起乱掉；更严重的是有一单司机已经接走，调度系统仍把它标成可被插单抢占，站长当场叫停了整条线的自动派单。复盘还发现，插单申请失败后预留额度照样被扣掉，几次失败下来，预留位莫名其妙少了一半；插单释放之后，普通单又被排到队首，原来的排队序号彻底丢了。问题落在模块 gsb/batch56-go-app-dispatch-04 的 dispatch_priority_insert.go，类型 PriorityInsert，需要把预留槽、插单准入与普通队列的恢复关系重新定清。

接口：NewPriorityBoard(total int) (*PriorityInsert, error)；SetReservedRatio(percent int) error；EnqueueNormal(orderID string) (int, error)；DispatchNormal() (string, bool)；RequestInsert(orderID string, priority int) (Insert, error)；CheckPreemptable(orderID string) (bool, error)；OccupySlot(orderID string) error；ReleaseSlot(orderID string) error；CancelAccepted(orderID string) error；Snapshot() ([]byte, error)；Restore([]byte) error。

1. 总运力十个位，预留比例初始 30%，预留位按总运力乘比例向下取整，普通位为总运力减预留位；比例调整后两类位同步重算。
2. 预留比例只能在 0 到 100 之间调整；调大后若普通位少于已占用的普通位，拒绝调整并保持原比例，已接单的普通单不受影响。
3. 普通单入队拿递增排队序号，插单不得改变任何普通单的序号；插单期间的入队、派单、释放都不能重排普通队列。
4. 插单只占预留位，不得占用普通位；预留位空闲时普通单也不得使用，普通位满后普通单继续等待，直到预留释放或比例调整。
5. 同一优先级最多占预留位的一半，向下取整；单个优先级不得占满全部预留位，高优先级也不能长期挤占低优先级的额度。
6. 已被司机接单的普通单不可抢占，检查接口返回不可抢占；仍在排队中的普通单可以标记为可抢占，但插单本身仍只走预留位。
7. 插单失败不消耗预留额度；申请通过但占槽失败时，申请保留为待准入，不自动释放，也不重复占用额度。
8. 同一插单键重复申请幂等，返回同一条插单记录，不重复占额度；插单键按去空格、转小写归一。
9. 插单释放后普通单按原排队序号恢复，不重排、不插到队首；恢复的是原序号，不是释放时刻的队首位置。
10. 已接单普通单被取消后，释放的运力先回到普通池，不自动转成插单额度；插单额度只能由预留比例调整产生。
11. 插单、占槽、释放与普通派单并发时，预留额度与普通位占用不得穿透，任何时刻都不能出现超卖。
12. 快照往返后排队序号、已接单集合、插单占用、待准入申请与预留比例一致，恢复后继续派单不重排。

硬约束：插单不占普通位，已接单不可抢；失败与重复申请不耗额度；排队序号在插单期间不变；预留额度与普通位占用是硬上限，并发占槽也不能超过比例算出的容量。

在模块根目录用 go test ./... 验证 dispatch_priority_insert.go，15 条用例一条不少全部通过，测试与断言不得修改或跳过；再用一页写清预留分层与释放后的恢复顺序。

## 运行

模块路径 `gsb/batch56-go-app-dispatch-04`，包名 `task`。在模块根目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_dispatch_priority_insert_test.go`。
