# batch56-go-app-booking-09

## 题面

团体预约交接本上压着两张同一团的单子：一位成员退订后，前台把团体总名额从十二个直接降到十一个，费用却还按十二个人头挂着；另一张是领队要求整单取消，点完取消还剩两个人留在名单里占着场地。客服主管要求先解释清楚：退掉的那个名额为什么没有回到可售池，团费为什么没有跟着成员数走。请把团体预约的名额与费用归属理清楚，落点在 gsb/batch56-go-app-booking-09 的 booking_group_allocation.go，类型 GroupAllocation，包名 task。

需要提供的入口：NewGroupBooking(groupID, leaderID string, capacity int, unitPriceCents int64, discountBPS int) (*GroupAllocation, error)、AddMember(memberID string) (MemberSeat, error)、RemoveMember(memberID string) (int, error)、ReplaceMember(seq int, newHolder string) (MemberSeat, error)、CancelMember(memberID string) (CancelResult, error)、CancelGroup(release func(seq int) error) (CancelGroupResult, error)、RecomputeGroupFee() (int64, error)、SettleRemaining() (Settlement, error)；另外提供 Seats() []MemberSeat、Seat(seq int) (MemberSeat, error)、UsedCapacity() int、State() string、CloseReplacementWindow() error、HolderHistory(seq int) []string、PendingAdjustment() int64、Confirm() error。

行为要求：
1. 建团体时人数上限与单价必须为正、折扣必须在 0 到 10000 之间，否则返回 ErrInvalidBooking；团体身份由 GroupID 固定，后续操作不得换号。
2. 加成员按到达顺序分配名额序号，从 1 开始递增且不复用；满员返回 ErrGroupFull，同一成员重复加入返回 ErrDuplicateMember，两种失败都不占容量。
3. 组建期内 RemoveMember 可以整条移除名额并返回剩余名额数；确认之后只允许走成员取消流程。
4. 成员取消只把该成员的名额置为已取消并释放这一个名额，团体容量保持原值，其他名额与序号不动。
5. 成员变动后团体费用按剩余有效名额重算：单价乘有效名额，再按团体折扣折让，金额以分为单位；重算结果同时用于列表展示与本期账单，两处必须一致。
6. 领队整单取消时先冻结全部有效名额，再按名额序号升序逐个调用释放函数；全部释放成功团体进入已关闭，占用容量归零。
7. 逐个释放中某个名额失败时，该名额转待人工、团体进入待人工状态，已释放成功的名额不回滚，团体也不退回已确认；待人工状态需要人工确认后才能继续处理，系统不自动重试整单取消。
8. 成员替换在截止前只换绑定人：名额序号、团体身份与占用容量都不变，历史持有人按名额保留。
9. 替换窗口关闭后 ReplaceMember 返回 ErrReplacementClosed，替换未知序号返回 ErrSeatUnknown；窗口由 CloseReplacementWindow 显式关闭，关闭后只允许查看历史持有人。
10. SettleRemaining 汇总剩余有效名额数与应结金额；已取消名额不参与费用与结算，结算本身不改变团体状态，也不释放名额。
11. 成员取消产生的折扣差额不向客户追回，差额只记入 PendingAdjustment 留到下一期调整，当前账期体现重算后的团费。

硬约束：团体容量只在团体层持有，任意时刻已用容量不得超过上限，取消成员只释放该成员自己的名额；加成员、取消与替换会被多个受理通道并发调用，容量判定与名额写入必须在同一临界区完成，不能超卖；整单取消的释放顺序固定按名额序号升序，冻结后不得再插入单个取消或替换。

验收：go test ./... 跑完 15 条检查全部通过；测试文件不得改动、不得跳过、不得按固定输入写死返回值。退订与整单取消的先后顺序、并发加成员请自行验证，交付实现与测试输出，改动只留在本目录。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-booking-09`，包名 `task`，源文件 `booking_group_allocation.go`。
