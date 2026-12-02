# batch56-go-app-dispatch-07 / dispatch_driver_availability

模块路径：`gsb/batch56-go-app-dispatch-07`
包名：`task`
实现文件：`dispatch_driver_availability.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-dispatch-07` 导入实现）

## 题面

值班告警台上，司机值守的三条曲线同时红了：有人下了班还在接单，排班窗口结束两小时仍有新订单落进来；另一批司机心跳断了，调度却把他们留在可派池里，单子派不出去；还有司机跑完一单，状态立刻跳回可派，下一单在没收到新心跳前就压了过来。问题落在模块 gsb/batch56-go-app-dispatch-07 的 dispatch_driver_availability.go，包名 task，类型 DriverAvailability。请把可接单状态改成由排班窗口、在线心跳与当前订单三者合成，公开签名保持不变：

NewAvailabilityBoard(heartbeatTimeout int64) *DriverAvailability
SetShift(driverID string, start, end int64) error
Heartbeat(driverID string, at int64) error
ComposeState(driverID string, now int64) (string, error)
EnterPool(driverID string, now int64) error
LeavePool(driverID string) error
AssignOrder(driverID, orderID string, now int64) error
AcceptOrder(driverID string) error
CompleteOrder(driverID string, now int64) error
ApplyEvent(event Event) error
PoolDrivers(now int64) []string

需要修好的行为：
1. 排班窗口必须起始早于结束，司机标识为空拒绝；窗口内且心跳新鲜是进入可派池的前提，窗口外上线一律不进入可派池。
2. 心跳记录最近在线时刻，司机不存在或时刻非正拒绝；心跳年龄按当前时刻减最近心跳计算，从未上报心跳返回明确错误。
3. 合成状态按排班、心跳、订单三者依次判定：窗口外为下班，从未心跳为离线，心跳超过超时阈值为心跳丢失，有在途订单按派单或履约返回，其余为可派或在等心跳。
4. 进入可派池要求当前处于排班窗口内、心跳未超时且没有在途订单，任一不满足都拒绝并给出对应原因；主动离池后回到等心跳状态，重新入池仍按同一组条件判定。
5. 派单只能发给可派池中的司机，订单号为空或司机已有订单时拒绝；派单成功后司机离开可派池，状态变为已派单。
6. 司机接单后状态由已派单转为履约中；没有订单或订单已在履约时再次接单要拒绝。
7. 完单清掉当前订单并进入等心跳状态，不得立即回到可派池；下一次心跳到达后才重新入池。
8. 心跳超时只影响新的派单，已经接下的在途订单保持有效，订单号与履约状态都不因心跳超时被清掉。
9. 可派池列表按司机标识升序返回，只包含当前时刻真正可派的司机，心跳丢失或窗口外的司机不出现。
10. 排班窗口结束时刻仍在履约的订单不受影响，完单后也不会在旧窗口内重新入池，要等下一个窗口。
11. 心跳超时只作用于新派单，已经派出但司机尚未接单的订单仍按原派单轮次继续，不因超时被收回。
12. 同一司机的两条心跳事件按事件序号应用，旧序号的心跳只更新最近心跳时刻，不改变当前可派状态。

硬性约束：排班、心跳与当前订单三态必须同时满足才可派，任何一态缺失都不得入池；心跳超时不得影响在途订单；完单后必须等下一次心跳才重新入池；事件按序号应用，旧事件不得把已生效状态改回旧值；同一司机的状态变更与池列表读取必须串行一致。

验收要求：go test ./... 的十五条用例全部通过，测试文件不得改动、不得跳过；自行验证同一司机并发心跳与派单不会出现双重入池。随源码提交一页可接单状态说明，写明排班、心跳、订单的判定顺序与事件序号用法；公开签名不动。

## 运行方式

在模块目录执行：

```
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
