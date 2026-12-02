# batch56-go-app-dispatch-02

## 题面

周五晚高峰后的派单复盘会上，运营把两张时间线并排投出来：同一单在十七点零三分被派给甲，十七点零四分又显示乙接单，后台却只有一条归属；另一单三轮都没人接，系统停在原地，谁也说不出它该去人工池还是继续等。司机说自己是看到派单才点的，调度说时间早就过了。调度长把三张派单截图贴在复盘板上，要求先讲清每轮谁在候选里、超时以后单子归谁，再谈补偿。请在模块 `gsb/batch56-go-app-dispatch-02` 的文件 `dispatch_round_escalation.go` 里补齐包 `task` 的核心类型 `DispatchRound`，改派按轮次推进，每轮候选集在轮次开始时冻结。

关键方法签名：

NewRoundBoard(name string) *DispatchRound
RegisterOrder(orderID string, cfg OrderConfig) error
OfferRound(orderID string, at time.Time) (RoundView, error)
FreezeCandidates(orderID string, round int) ([]string, error)
AcceptInRound(orderID, driverID string, at time.Time) (AcceptResult, error)
AdvanceOnTimeout(orderID string, at time.Time) (RoundView, error)
MarkLate(orderID, driverID string, at time.Time) error
EscalateManual(orderID string, at time.Time) (ManualTicket, error)
RoundHistory(orderID string) []RoundRecord
Assignment(orderID string) (Assignment, bool)
LateAccepts(orderID string) []LateAccept

需要落地的行为：

1. 登记订单要求订单标识、轮次超时为正、每轮候选非空且同一轮不重复；不合法或重复登记返回 ErrInvalidOrder。
2. 发起轮次时按配置冻结该轮候选名单与顺序，轮次截止时刻等于发起时刻加超时；同一订单已有进行中轮次时返回 ErrRoundNotOpen。
3. 冻结后的候选名单是只读副本，调用方修改返回值不影响内部名单，后续查询仍按原顺序返回；冻结发生在发起时刻，之后新增或下线的司机都不改动这一轮的名单。
4. 截止前到达的接受按到达顺序处理，同一轮只认第一个成功者；后续接受返回 Accepted=false 并报 ErrRoundDecided，归属不改变。
5. 超时只推进到下一轮，不重新排序、不插入新候选；下一轮名单严格取自登记时的配置，轮次推进不重算上一轮的接受时限。
6. 候选轮次全部耗尽立即转人工池，订单进入人工状态并出现在 ManualPool 中，不留在派单轮次里。
7. 截止后到达的接受记为迟到接受，只进入迟到统计，Accepted=false，归属保持为空或原值，不生成第二条归属记录。
8. 同一轮内多位司机先后接受时按到达顺序裁决，只产生一条归属；已经产生归属的轮次再接受返回 ErrRoundDecided。
9. 候选集冻结后新上线的司机不进入当前轮，只能进入下一轮；冻结名单不因司机上下线变化。
10. 超时与接受在同一时刻到达时，以接受是否在轮次截止前落库为准，截止后一律记迟到。
11. 转人工后原轮次候选的接受全部拒绝，人工指派不继承轮次代际；人工池中的订单不能再发起普通轮次。
12. 轮次历史记录每轮候选、结果与起止时刻；快照保存轮次、归属与迟到记录，恢复后归属与历史一致；历史记录按轮次升序返回，不得把不同订单的记录混在一起。

硬约束：候选集在轮次内冻结，超时只推进轮次；候选耗尽立即转人工池；迟到接受不改变归属。同一订单的发起、接受、超时推进与转人工必须串行，并发接受只能产生一条归属；不同订单之间不得互相阻塞。转人工与普通轮次互斥，同一订单只能处在其中一种状态。

交付源码、一份三轮耗尽的轮次历史，以及一次迟到接受的归属核对记录。

## 运行方式

```bash
cd batch56-go-app-dispatch-02
go test ./...
```

模块路径为 `gsb/batch56-go-app-dispatch-02`，包名为 `task`，实现文件为 `dispatch_round_escalation.go`。
