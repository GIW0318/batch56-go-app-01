# 可见粒度与水位约定

实现入口：`calendar_freebusy_arbiter.go`。所有状态都在 `CalendarFreeBusyArbiter.mu` 临界区内变更或读取，查询会复制块与参会人切片，避免调用方改写内部状态。

## 可见粒度

| 粒度 | 设置值 | `ListVisibleFields` / `QueryFreeBusy.Fields` | 返回块内容 |
| --- | --- | --- | --- |
| 仅忙闲（未设置时的默认值） | `busy_only` | `start`、`end`、`status` | 固定返回 `EventID`、`Start`、`End`、`Status`；`Title` 为空、`Attendees` 不填充 |
| 详细 | `detail` | `start`、`end`、`status`、`title`、`attendees` | 在仅忙闲基础上填充 `Title` 与复制后的 `Attendees` |

字段顺序固定为上表顺序。`EventID` 是块身份，现有验收要求始终返回，不计入 `Fields` 这份业务字段清单。`SetVisibility` 写入后立即影响后续查询；权限调整不推进占用水位。

同一事件 `e-1000` 在 10:00–11:00（题面分钟刻度 `[600,660)`）的两种逻辑返回对照如下：

```text
仅忙闲 viewer=busy-integrator, level=busy_only
FreeBusyResult{
  CalendarID: "cal-03",
  Watermark:  1,
  Fields:      ["start", "end", "status"],
  Blocks: [{
    EventID: "e-1000",
    Start:   600,
    End:     660,
    Status:  "tentative",
  }],
}

详细 viewer=calendar-owner, level=detail
FreeBusyResult{
  CalendarID: "cal-03",
  Watermark:  1,
  Fields:      ["start", "end", "status", "title", "attendees"],
  Blocks: [{
    EventID:   "e-1000",
    Start:     600,
    End:       660,
    Status:    "tentative",
    Title:     "产品排期评审",
    Attendees: ["PM", "下游排期负责人"],
  }],
}
```

同一事件随后调用 `ConfirmEvent` 后，块状态变为 `confirmed`，日历水位从 `1` 推进到 `2`；仅忙闲与详细粒度的字段裁剪规则保持不变。

## 半开区间与排序

冲突和忙闲过滤统一使用 `start < otherEnd && otherStart < end`，即区间为 `[start, end)`。因此 `[600,660)` 与 `[660,720)` 端点相接但不冲突；`[650,700)` 与 `[600,660)` 实际相交于 `[650,660)`，会判冲突。跨日事件只要与查询区间相交就返回，例如 `[1430,1500)` 在 `[0,1440)` 和 `[1440,2880)` 两次按日查询中各出现一次；落在 `1440` 的端点按半开边界排除/包含。

查询块按 `Start`、`End`、`EventID` 依次升序排序，不依赖 Go map 遍历顺序；同一水位和同一查询参数的结果可 `reflect.DeepEqual`。

## 水位推进

- 每个日历的水位从 `0` 开始。
- 一次成功的 `ReserveTentative`、`ConfirmEvent`、`ReleaseEvent` 各使该日历水位加一；状态写入与水位推进在同一把锁内完成。
- 非法区间、未知事件、重复编号、重叠预约、状态不合法等失败调用不推进水位。
- 导出方法 `AdvanceWatermark(calendarID)` 显式推进一格并返回新值；`Watermark(calendarID)` 只读取当前值。
- `QueryFreeBusy` 要求传入水位与当前水位严格相等：小于当前值返回 `ErrWatermarkStale`，大于当前值返回 `ErrWatermarkAhead`；两种情况都返回零值结果，不返回部分块。
- `SnapshotBusy` 保存全部事件记录与当前水位；`RestoreBusy` 校验快照后原子替换该日历事件表和水位。恢复到快照时刻是快照契约的一部分，因此允许水位从恢复前的更高值回到快照值；恢复后用快照水位查询，结果与快照前捕获的结果深度相等。
