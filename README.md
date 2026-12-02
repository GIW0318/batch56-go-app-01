# batch56-go-app-booking-06 / booking_composite_capacity

模块路径：`gsb/batch56-go-app-booking-06`
包名：`task`
实现文件：`booking_composite_capacity.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-booking-06` 导入实现）

## 题面

排期评审会开到一半，运营把两张各自都通过的场地申请叠在一起：第一张申请灯光与音响，第二张申请舞台与供电，单看每张都在余量内，合到同一间多功能厅却同时压满承重与供电两条上限，系统仍然两笔都放行；一台要求独占舞台的设备也被排进了正在使用的普通活动。月底核对又发现，取消其中一单只退回了部分维度，另一单的余量凭空少了一截。场地主管按维度核了两遍，仍对不上。问题落在模块 gsb/batch56-go-app-booking-06 的 booking_composite_capacity.go，包名 task，类型 CompositeCapacity。

公开入口：
NewCapacityBook() *CapacityBook
DeclareDimensions(resourceID string, limits []DimUsage) error
DefineService(resourceID string, spec ServiceSpec) error
SetExclusive(resourceID, serviceID string) error
CheckComposite(resourceID string, serviceIDs []string) (CapacityVector, error)
ReserveComposite(resourceID string, serviceIDs []string) (string, error)
ConfirmComposite(bookingID string) error
ReleaseComposite(bookingID string) error
RecomputeAvailable(resourceID string) (CapacityVector, error)
LowerCapacity(resourceID string, limits []DimUsage) error
Booking(bookingID string) (CompositeBooking, bool)
BookingsFor(resourceID string) []string

要修好的行为：
1. 建账时逐个声明维度，维度名不能为空、上限必须为正；同一次声明出现重复维度返回 ErrDuplicateDimension，空集合返回 ErrInvalidDimensions，同一资源重复建账返回 ErrResourceExists。
2. 服务定义挂在资源下，只能使用已声明的维度，未声明返回 ErrUndefinedDimension，重复的服务标识返回 ErrServiceExists，每项服务按维度给出单次消耗量。
3. 组合校验把组内所有服务在每个维度上的消耗求和，任一维度超过上限就整组拒绝并返回 ErrCapacityExceeded，通过时按维度逐项返回扣除后的余量，不能只给总和。
4. 占位全有或全无：校验失败不生成占位记录、不改动任何余额；成功时生成一条状态为 reserved 的组合，标识非空。
5. 待确认组合可以确认，状态从 reserved 进入 confirmed；已取消的组合再确认返回 ErrInvalidState，不存在的组合返回 ErrBookingNotFound。
6. 待确认与已确认的组合都可以取消，取消后状态进入 cancelled，各维度回到占位前的余量，且只影响本组合，不牵动其他在办组合。
7. RecomputeAvailable 只累加 reserved 与 confirmed 两种状态的组合，按维度返回剩余量，未确认与已取消的占位都不计入。
8. 互斥服务单独占位时，场上不允许存在任何其他在办组合；互斥组合在场时提交普通组合返回 ErrExclusiveConflict，普通组合在场时提交互斥组合同样拒绝。
9. 互斥服务只能单独成组，组合里既带互斥服务又夹带其他服务时整组拒绝，不能只记录部分消耗。
10. 容量下调按维度改写上限，不改动已有组合；下调后只要任一维度超出新上限，新的组合一律拒绝。
11. 组合取消时逐维释放的数量以占位当时记录的快照为准，之后服务定义被改写也不改变本次释放量。
12. 互斥登记不会强制清退已经在场的普通组合，只阻止新的普通组合进入，直到普通组合自然结束。

硬约束：同一资源的并发占位必须原子判定，多个请求同时争抢同一段余量时只能有一个成功，其余拿到 ErrCapacityExceeded 且不留下部分占位；组合状态只能沿 reserved、confirmed、fulfilled 或 cancelled 前进，越级确认与重复占用都不允许；每个维度的上限是硬顶，任何路径都不得透支。

改好后请附上一份本地的并发抢占运行记录，以及一页容量维度与状态流转说明；组合占位的判定必须留在本题公开入口内。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
