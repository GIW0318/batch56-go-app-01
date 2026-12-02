# batch56-go-app-booking-01 / booking_slot_capacity_ledger

模块路径：`gsb/batch56-go-app-booking-01`
包名：`task`
实现文件：`booking_slot_capacity_ledger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-booking-01` 导入实现）

## 题面

前台排期组这周被同一类投诉缠住：周一上午，两笔各要八座的团队预约同时递进来，前台页面都显示可约，两张确认单都发了出去，而周二的会场只能坐十人；同一个客户因为网络卡顿把同一张预约单点了两次，候补名单上却出现两个位置；下午有人取消后，排在后面的小团队被跳过去，先被塞进一个刚提交的新申请。值班同学把三张工单并排贴在白板上，才发现系统从来没有把同一个时段的容量当成一笔整账来管。问题落在模块 `gsb/batch56-go-app-booking-01` 的文件 `booking_slot_capacity_ledger.go`，包名 `task`，核心类型 `SlotCapacityLedger`，负责资源时段、容量申请、候补顺位与授予回收。

关键方法签名：
NewSlotLedger() *SlotCapacityLedger
OpenSlot(slotID string, capacity int64) (ResourceSlot, error)
SubmitRequest(slotID, requestID, fingerprint string, units int64) (CapacityRequest, error)
DecideNext(slotID string) (DecideResult, error)
GrantHead(slotID string) (CapacityRequest, error)
ConfirmGrant(slotID, requestID string) (CapacityRequest, error)
ReleaseCapacity(slotID, requestID string) (ReleaseResult, error)
PeekWaitlist(slotID string) []CapacityRequest
ExpireGrant(slotID, requestID string) (CapacityRequest, error)
SlotStatus(slotID string) (ResourceSlot, error)
WaitlistPosition(slotID, requestID string) (int, error)
RequestOf(slotID, requestID string) (CapacityRequest, bool)

需要落地的行为：
1. 开时段要求标识非空、容量为正；重复标识返回 ErrSlotExists，容量非正返回 ErrInvalidCapacity；新时段为 open，已用量为零。
2. 提交申请时时段必须存在，申请标识与请求指纹非空，单位为正；时段不存在返回 ErrSlotNotFound，非法返回 ErrInvalidRequest 或 ErrInvalidCapacity，单笔超过时段总容量返回 ErrSlotCapacityExceed。
3. 同一指纹重复提交返回原申请、原到达序号与原顺位，不新增记录；同指纹但单位或时段不同返回 ErrDuplicateRequest。
4. 裁决只看队首：余量足够时按声明容量一次占满并转 granted，已用量同步增加，该申请离开候补队列，后面的申请依次顶上一格；余量不足时队首保持 waitlisted，不拆分授予。
5. 队首申请大于当前余量但不超过时段总容量时，该时段保持空置，GrantHead 返回 ErrHeadNotGrantable，后面的小额申请不得插队。
6. 候补只按到达序号排队，PeekWaitlist 按顺位返回，WaitlistPosition 给一基顺位，非候补返回零，未知申请返回 ErrRequestNotFound。
7. 确认把 granted 转 confirmed；未授予即确认或重复确认返回 ErrRequestState。
8. 释放对 granted 与 confirmed 归还全部单位并转 cancelled，返回归还量与最新已用量；未知申请返回 ErrRequestNotFound。
9. 释放的容量先回到时段总余量，只在下一次 DecideNext 时授予队首；唤醒前余量不对任何新提交的申请可见，队首接收失败则继续等待，不得被挪到队尾或跳过。
10. 超时回收只对未确认的 granted 生效，转 expired 并归还容量；回收只清授予标记，不改变其余候补顺位，也不触发重排。
11. 同一时段的提交、裁决、确认、释放与回收串行执行，并发提交不得出现重复到达序号，已用量不得超过容量。
12. 查询返回副本：SlotStatus 给出容量、已用量与状态，RequestOf 给出申请记录，读取不得看到半更新的时段账。

硬约束有两类：一是同一资源时段串行裁决，授予不可拆分、申请不跨时段，任何时刻已用量不得超过时段容量；二是请求指纹幂等与候补顺序，重复提交复用原顺位，候补不接受优先级插队，释放只唤醒队首。第 5、9、10 条按上述口径处理，不得用跳过队首或拆零授予来替代。

复核时把被投诉时段的占用对账表摊开：哪笔申请占了多少、释放后回到哪、候补第一是谁，三列必须逐行对得上；`go test ./...` 的输出一并附在表后。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
