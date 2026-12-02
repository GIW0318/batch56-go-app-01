# batch56-go-app-dispatch-06 / dispatch_cancel_release

模块路径：`gsb/batch56-go-app-dispatch-06`
包名：`task`
实现文件：`dispatch_cancel_release.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-dispatch-06` 导入实现）

## 题面

客服交接班时，三张取消工单摆在桌上：第一张是司机还没接单就取消的，系统照样生成了一笔补偿；第二张是接单后取消，补偿却按固定金额给，既没看已行驶里程，也没算等待时长；第三张被同一客户端重复提交了两次，运力回池了两次，区域可用数比取消前还多。结算同事还发现，同一天的补偿被拆成一条条单独支付，对账时要手工合并。调度主管翻出当天的区域可用数，发现比交班时还多出两个位。问题落在模块 gsb/batch56-go-app-dispatch-06 的 dispatch_cancel_release.go，包名 task，类型 CancelRelease。

公开入口：
NewCancelBook(cfg CancelConfig) *CancelRelease
RegisterArea(areaID string, capacity int) error
RegisterOrder(order Order) error
SetTripRecord(orderID string, kilometers float64) error
CancelKey(orderID, requestID string) string
CancelBeforeAccept(orderID, requestID string) (Cancellation, error)
CancelAfterAccept(orderID, requestID string, reportedKM float64, waitMinutes int) (Cancellation, error)
ReleaseCapacity(orderID string) error
EvaluateCompensation(orderID string) (Compensation, error)
MergeForSettlement(cycleID string) (Settlement, error)
WaiveCompensation(orderID, reason string) error
CapacityInArea(areaID string) int
Cancellation(orderID string) (Cancellation, bool)
Compensation(orderID string) (Compensation, bool)

要修好的行为：
1. 区域登记要求标识非空、容量为正，重复登记返回 ErrAreaExists；容量可改写，改写不改动已有订单，CapacityInArea 返回该区域当前可用运力位数。
2. 订单标识与司机标识都不能为空，订单登记占用一个运力位，区域已满返回 ErrAreaFull，重复订单返回 ErrOrderExists，未知区域返回 ErrAreaNotFound，未知订单的取消与释放返回 ErrOrderNotFound。
3. 接单前取消只把订单置为取消并释放运力，不生成任何补偿记录。
4. 接单后取消先校验行程记录：缺少记录返回 ErrTripRecordMissing，上报里程超过记录返回 ErrMileageExceedsTrip，负数里程或等待时长返回 ErrInvalidUsage；校验失败不改变订单与运力。
5. 接单后取消的补偿由里程与等待两部分相加，里程按上报里程乘每公里单价并四舍五入到分，等待按分钟乘每分钟单价，两项与合计都要能查。
6. 补偿金额以上报里程为准，行程记录只作为上限，不按记录数值重新计算。
7. 取消按取消键幂等：同一订单同一请求键重复提交返回同一条取消记录与同一条补偿，不重复释放运力，也不重复生成补偿。
8. 取消键由订单与请求标识共同决定，同一组合稳定不变，不同订单不会得到同一个键。
9. ReleaseCapacity 对同一订单重复调用只释放一次，释放后区域可用数按位恢复，未取消订单调用返回 ErrOrderNotCancelled。
10. 只把待结算状态的补偿在结算周期内合并成一批，返回补偿标识列表与合计金额，合并后状态置为已结算；再次合并只处理新产生的补偿。
11. 豁免只作用于尚未结算的补偿，豁免后该补偿不进入结算批次，也不改变已经结算的批次。
12. 运力释放回区域池后若该区域已经超过上限，仍然入池并记录超额，不拒绝释放；释放与补偿互不阻塞。

硬约束：同一订单的重复取消必须按取消键收敛为一次，并发提交也只能释放一次运力、生成一条补偿；取消、释放与补偿三条链路各自幂等，补偿与运力释放解耦，释放结果不因补偿评估失败而回滚；区域容量与每笔补偿的合计都受硬上限约束，超出部分只能记录不能篡改。

重复取消和并发取消各留一份本地运行记录，另附一页说明取消、释放与补偿为何要分开；样例数据只从公开入口写入，文件里不预置任何订单。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
