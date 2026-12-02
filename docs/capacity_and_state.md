# 容量维度与组合状态流转说明

适用文件：`booking_composite_capacity.go`（包 `task`，类型 `CapacityBook`）。

## 1. 容量维度模型

- 每个资源通过 `DeclareDimensions` 独立建账，维度名非空、上限为正；同次声明重复维度返回 `ErrDuplicateDimension`，空集合返回 `ErrInvalidDimensions`，资源重复建账返回 `ErrResourceExists`。
- 服务定义（`DefineService`）挂在资源下，只能引用该资源已声明的维度，否则返回 `ErrUndefinedDimension`；同一资源下服务标识重复返回 `ErrServiceExists`。
- 组合校验把组内全部服务在每个维度上的消耗求和，判定式为：

  `在场活跃占用(维度) + 本次组合消耗(维度) ≤ 该维度上限`

  任一维度不满足即整组拒绝，返回 `ErrCapacityExceeded`，不产生任何占位、不改动任何余额。
- `CheckComposite` 通过时按维度逐项返回“若本组占位后”的剩余量；上限是硬顶，任何路径都不会出现负占用（容量下调后的重算可能显示负值，用于暴露已存在的超配事实，但不会放行新组合）。

## 2. 组合状态流转

```
ReserveComposite
      |
      v
  reserved --ConfirmComposite--> confirmed --FulfillComposite--> fulfilled
      |                               |
      +----------ReleaseComposite----+
                      |
                      v
                  cancelled
```

- `reserved`：占位成功后的唯一初始状态，占用计入余量，标识非空。
- `confirmed`：仅允许从 `reserved` 确认进入；越级、重复确认返回 `ErrInvalidState`。
- `fulfilled`：仅允许从 `confirmed` 进入，进入后不再占用容量，也不能再取消。
- `cancelled`：仅 `reserved` 与 `confirmed` 可取消；已取消/已履约再操作返回 `ErrInvalidState`，不存在的组合返回 `ErrBookingNotFound`。
- `RecomputeAvailable` 只累加 `reserved` 与 `confirmed` 两类组合；`cancelled`、`fulfilled` 均不计入。

## 3. 全有或全无与快照释放

- 占位判定与写入在同一把写锁内完成（见第 5 节），失败时不写入任何记录；`BookingsFor` 的记录数只随成功占位增长。
- 占位成功时把组内逐维合计消耗量复制进组合记录 `Consumed` 作为快照，服务列表同样复制，避免外部切片后续修改影响存量组合。
- 取消时不回查服务定义，直接按快照逐维退出统计，因此服务定义之后如何改写都不改变本次释放量；取消只改变本组合状态，其他在办组合的占用不受影响。

## 4. 互斥规则

- `SetExclusive` 只登记标记，从不清退已经在场的普通组合（规则 12）。
- 互斥服务只能单独成组：组内出现互斥服务且还夹带其他服务（或多个互斥服务）时，整组返回 `ErrExclusiveConflict`，不记录部分消耗。
- 只要场上存在活跃组合（`reserved`/`confirmed`）：
  - 提交互斥组合 → `ErrExclusiveConflict`；
  - 场上已有互斥组合时提交普通组合 → `ErrExclusiveConflict`；
  - 资源已登记互斥服务、普通组合尚未自然结束时，新的普通组合同样被挡在门外，待在场组合取消或履约后互斥服务方可进入。

## 5. 并发原子性

- `CapacityBook` 内置一把 `sync.RWMutex`，覆盖账套、服务定义、互斥登记、组合记录与序号。
- `ReserveComposite` 的“余量判定 → 互斥判定 → 写入占位”全程持有写锁，等价于一次原子比较并提交；并发争抢同一段余量时只有一个请求成功，其余拿到 `ErrCapacityExceeded`，且不会留下部分占位。
- `CheckComposite` 与 `RecomputeAvailable` 使用读锁，保证读到的是某一时刻一致的维度视图。
- 所有判定逻辑都保留在题面公开入口内部（私有辅助 `evaluateLocked` 仅在持锁的公开方法内被调用），没有旁路写入路径。

## 6. 容量下调

- `LowerCapacity` 按维度覆写上限，不新增/删除维度、不触碰任何已有组合；未声明维度返回 `ErrUndefinedDimension`，非正上限、空名、重复维度沿用建账期的同类错误。
- 下调后新组合的判定自动使用新上限，任一维度（含活跃占用叠加后）超限即拒绝新占位；存量组合保持原状态与快照，可通过 `RecomputeAvailable` 观察是否已超配。
