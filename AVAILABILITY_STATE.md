# 可接单状态说明

`DriverAvailability` 把排班窗口、在线心跳、当前订单和可派池意向合成一个可接单状态。
所有状态变更与池列表读取都由同一把互斥锁保护，因此同一司机的变更按调用顺序串行生效。

## 合成顺序

`ComposeState` 按以下顺序判定，先命中者直接返回：

1. `now` 不在 `[Shift.Start, Shift.End)` 内：`off_shift`。窗口结束时刻按窗口外处理。
2. 从未上报心跳（`LastHeartbeat == 0`）：`offline`。
3. 存在当前订单：未接单为 `assigned`，已接单为 `on_trip`。在途订单优先于心跳超时，心跳丢失不会清掉订单。
4. `now - LastHeartbeat > heartbeatTimeout`（等于阈值仍有效）：`heartbeat_lost`。
5. 可派池意向为真且上述条件均满足：`in_pool`。
6. 其余情况：`awaiting_heartbeat`。

## 入池与派单

`EnterPool` 依次检查：司机存在、当前在排班窗口内、已有心跳、心跳未超时、没有当前订单。
任一不满足即返回对应错误；成功后置 `Pool = true`。窗口外的心跳不会让司机进入可派池。

`AssignOrder` 只接受此刻真正满足上述全部条件且仍在池中的司机；订单号为空返回
`ErrInvalidOrder`，已有订单返回 `ErrOrderActive`，其余不可派情况返回 `ErrNotInPool`。
派单成功后清掉池意向并记录当前订单，状态变为 `assigned`。`AcceptOrder` 只允许把
`assigned` 变为 `on_trip`，重复接单返回 `ErrOrderActive`。

`CompleteOrder` 只结束 `on_trip` 订单。完单会清空订单、退出可派池并进入等待下一次心跳
的状态；新的心跳到达且仍满足窗口条件后才会自动重新入池。窗口结束不撤销在途订单，
但在旧窗口内完单不会立即回到可派池。

心跳超时只阻止新的入池和派单；已经派出或已经接下的订单继续保留，直到完单。
`LeavePool` 后同样回到 `awaiting_heartbeat`，再次入池仍要重新检查窗口、心跳与订单三态。

## 事件序号

`ApplyEvent` 要求 `Seq > 0`。每个司机保存已成功应用的最大序号 `LastSeq`：

- `Seq > LastSeq` 的事件正常应用，成功后推进 `LastSeq`。
- `Seq <= LastSeq` 的其他旧事件直接忽略，不覆盖已生效的排班、池或订单状态。
- `Seq <= LastSeq` 的心跳是特例：只把 `LastHeartbeat` 更新为更晚的时刻，不推进心跳代次，
  不触发入池或改回旧的池状态。

完单后使用心跳代次判断是否收到“下一次心跳”：完单时记录当前代次，之后新的心跳（而非旧序号
事件）使代次前进，才允许自动重新入池。
