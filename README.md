# batch56-go-app-dispatch-03 / dispatch_region_capacity_loan

模块路径：`gsb/batch56-go-app-dispatch-03`
包名：`task`
实现文件：`dispatch_region_capacity_loan.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-dispatch-03` 导入实现）

## 题面

区域运力周会上，调度把一张支援单的时间线投在屏幕上：上周从北区借了邻区两个运力额度，把单子派进南区；这周额度到期要归还，南区已经排满，单子却从两边的在途清单里同时消失，客服只能手工补单。另一张表上，北区上限下调后，已经派出去的在途单被系统按新上限重算，第二天全部显示超载。问题落在模块 gsb/batch56-go-app-dispatch-03 的 dispatch_region_capacity_loan.go，包名 task，类型 RegionCapacityLoan，负责区域运力、预占、跨区借额、到期归还与超额留原区。关键入口保持以下签名：

NewRegionBook() *RegionCapacityLoan
AddRegion(regionID string, limit int) error
AdjustCapacity(regionID string, newLimit int) error
ReserveCapacity(regionID, reservationID string) (CapacityReservation, error)
CapLoan(fromRegion, toRegion string, cap int) error
RequestLoan(fromRegion, toRegion, loanKey string, units int, dueAt int64) (SupportLoan, error)
DispatchCrossRegion(orderID, fromRegion, toRegion, loanKey string) (DispatchResult, error)
ReturnLoan(loanKey string) ([]ReturnResult, error)
MarkOverflow(orderID, reason string) (OverflowRecord, error)
RegionUsage(regionID string) (RegionUsage, error)
Snapshot() RegionSnapshot

需要修好的行为：
1. 区域只接受非空标识与正数上限；重复登记同一区域报错，未登记区域的一切操作都返回区域不存在。
2. 区域运力等于在途单量加预占；登记后使用率为零，预占成功占用一个单位，超过上限的预占直接拒绝。
3. 预占标识全局唯一，重复使用同一标识报错；释放不存在的预占报错，释放成功后占用立即回落。
4. 借额按有序区域对登记上限，借出方与借入方不能相同，上限不能为负；未登记区域或非法区域对按错误处理。
5. 借额申请按单位数向目标区预占真实运力，目标区剩余不足时拒绝；同一借用键重复提交返回原借额，不重复占用，单位数或期限不同的同键请求报错。
6. 跨区派单必须引用已存在且区域对匹配的借额；借额已用满时报借额耗尽，同一订单重复派单报订单已存在。
7. 派单成功把目标区的一个借额单位转为在途，订单记入目标区并保留原区；借额已用单位与区域使用率同步变化。
8. 归还逐个处理借额下的订单：原区仍有空位时订单迁回原区，目标区在途与未用借额单位一起释放，借额标记已归还。
9. 原区已满时订单仍记回原区并标为超额，目标区释放对应在途，借额转超额；超额订单可以补记原因，未知订单报错，重复归还已关闭借额报错。
10. 区域上限调整只改新派单与新的预占判定，已在途订单的归属和计数不变；下调到低于当前占用也允许，但新的预占会因超限被拒。
11. 区域快照导出区域、预占、借额与订单，恢复后使用率、借额已用单位与原区归属一致；上限非正或状态非法的快照不得覆盖当前账本。

硬约束：在途与预占共同计入区域上限，任何派单都不能穿透；归还失败留下的超额订单仍占用原区运力，原区新的派单按含超额的运力计算。借额按区域对登记并受上限约束，重复借按借用键幂等；区域上限下调后已借出的额度不受影响，但新的借额按新上限判定；归还期限到期只触发归还尝试，不自动迁移订单，订单去向只由归还时的原区空位决定。

跑绿 tests 后，补一页运力说明，回答归还失败后订单留在哪个区、借额转成什么状态、原区使用率怎样计入超额；改动只限 dispatch_region_capacity_loan.go。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
