# 规则版本冻结与夏令时消歧口径说明

模块：`gsb/batch56-go-app-calendar-01`，实现：`calendar_zone_projection.go`，核心类型 `CalendarZoneProjectionLedger`。

## 一、规则版本冻结

- 每个时区维护一个"当前规则集版本"，缺省为 1，`PinRuleSet(zone, version)` 只升不降（不高于当前版本报 `ErrInvalidRuleSet`）。
- **事件创建时**把组织者时区的当前版本钉进 `Event.RuleSetVersion`，此后该事件的全部投影只读这个冻结版本；时区升级只作用于之后新建的事件。
- 已发出的投影不会因为时区规则集升级而被重算或重发：`ProjectLocal` 命中缓存（参会人时区 + 事件钉住版本均一致）时原样返回，重复投影幂等、不产生新版本。
- 唯一改变旧事件版本的途径是显式 `RepinRuleSet(eventID, version)`：目标版本必须已发布（否则 `ErrUnknownRuleSet`）且高于当前钉住版本（否则 `ErrInvalidRuleSet`）。重投影把旧投影标记 `Valid=false`，新投影 `Version` 加一、`RuleSetVersion` 切到新版本。
- 事件取消（`CancelEvent`）后，`ProjectLocal` / `RepinRuleSet` 一律拒绝（`ErrEventCancelled`），取消前已产生的投影保留，可通过 `ListProjections` / `QueryDayWindow` 查到。
- 所有写操作与同事件的投影提交在互斥锁下串行完成，`ListProjections` 只会读到旧版本全集或新版本全集，不会半新半旧；列表每个参会人只保留当前有效的一份，按加入顺序返回。

## 二、投影与消歧口径

- 投影一律按事件存储的**绝对 UTC 时刻**换算到参会人时区，不经过组织者本地时间二次换算。
- 本地墙钟落在夏令时**缺口**（春季拨快，本地时刻不存在）时：按前移一个间隙处理，偏移取切换后的新偏移，消歧码 `gap_forward`。
- 本地墙钟落在**重复区间**（秋季拨回，同一墙钟出现两次）时：取较早（较大）的偏移，消歧码 `ambiguous_earlier`。
- 其余情况消歧码为 `normal`。判定只依赖"UTC 时刻 + 时区"，因此参会人改时区再改回，得到的消歧结果完全一致。
- `ExplainOffset` 返回与投影一致的偏移秒数与消歧码；未知参会人报 `ErrAttendeeNotFound`。

## 三、验收对照（与测试用例一致）

| 场景 | 事件绝对时刻 | 投影结果 | 偏移 | 消歧码 |
| --- | --- | --- | --- | --- |
| 北京建会 → 纽约 | 2025-06-10 09:00 +0800（01:00 UTC） | 2025-06-09 21:00（周一晚） | -14400 | normal |
| 北京建会 → 伦敦 | 同上 | 2025-06-10 02:00（周二凌晨） | +3600 | normal |
| 春季缺口（纽约） | 2025-03-09 07:30 UTC | 03:30（02:30 不存在，前移一小时） | -14400 | gap_forward |
| 秋季重复（纽约） | 2025-11-02 05:30 UTC | 01:30（取较早的 EDT） | -14400 | ambiguous_earlier |

幂等与冻结验证：同一事件同一参会人连续投影三次，结果完全一致且列表只留一版；`PinRuleSet` 升级后，旧事件投影的 `RuleSetVersion`、`Version`、本地时刻均不变，新建事件才使用新版本。
