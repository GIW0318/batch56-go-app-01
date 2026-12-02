# CalendarWorkdayRuleStack 交付说明

## 1. 三层叠加的判定顺序

单次求值只针对传入的一个 `region`，按以下固定顺序裁决：

1. `makeup`：命中该地区补班日集合，直接判定为工作日。
2. `holiday`：命中该地区节假日集合，判定为非工作日。
3. `base`：其余日期按 `SetBaseWeek` 配置的基础周历判定。

也就是后登记的补班层覆盖节假日层，节假日层覆盖基础周历。同一日期同时出现在补班与节假日集合时，以 `makeup` 为准；`ExplainWorkday` 的 `Layer` 始终只会是 `base`、`holiday`、`makeup` 之一。日期集合登记时即按 `2006-01-02` 去重，发布快照内保持集合语义。

**跨地区口径**：公开入口都是单地区求值，不做跨地区合并。一个 `ScheduledItem` 只携带一个 `region`，其日期、顺延和重排都只走该地区规则；同一日期在多个地区分别求值时，各自按本地区三层结果裁决。若业务需要多地区共同约束，应分别登记条目，由调用方在业务层合并结果。

**岗位口径**：当前接口没有岗位维度，调休补班日按地区内全员生效。若未来只有部分岗位补班，应在调用前按岗位拆分地区键或增加岗位维度，不能依赖本模块自动区分。

## 2. 已发布快照如何保留

- 草稿区（`draftBase`、`draftHolidays`、`draftMakeups`）与已发布区（`versions`）完全分离。
- `PublishRuleSet` 先校验基础周历存在，再对当前草稿做深拷贝，冻结为版本 `len(versions)+1`；首版为 1，之后每次发布递增。
- 已发布版本只追加、不修改。`ResolveWorkday`、`ExplainWorkday`、`ShiftToWorkday` 只读取最新已发布版本；草稿改动在再次发布前不生效。
- `SnapshotRuleSet` 返回最新版本的深拷贝，基础周历、节假日集合、补班集合均可被调用方修改而不污染求值。
- 旧版本对象一直保留，供 `ReflowByRule` 按指定历史版本显式求值。同一版本、同一地区、同一日期在所有调用路径中共用同一判定函数，结果唯一且稳定。

## 3. 顺延与显式重排

- `ShiftToWorkday` 从起点开始检查；起点已是工作日则原样返回。`maxDays` 表示起点之后最多允许的逐日顺延次数：检查起点及最多 `maxDays` 次后移。参数非正返回 `ErrInvalidShiftLimit`。
- 达到最大次数仍无工作日时返回包裹了具体原因的 `ErrShiftLimit`，原因包含起点、地区、上限和最后检查日期；返回零值时间，不把结果悄悄截断到上限那天。
- `ScheduleItem` 只把日期和当时的已发布版本写入日程，不做顺延；规则升级后已排定日程不会自动移动，`Item` 仍返回原日期和原版本。
- `ReflowByRule` 是唯一会移动已排定日程的入口。它按显式目标版本逐条顺延到第一个工作日，返回：
  - `Previous`：重排前条目的完整副本（原日期、原版本）；
  - `Items`：重排后条目（新日期、目标版本）；
  - `FromVersion` / `ToVersion`：原版本与目标版本。
  同时回写已存在的同 ID 日程。目标版本不存在返回 `ErrRuleVersionNotFound`。

## 4. 跑测记录

| 记录 | 内容 |
| --- | --- |
| `artifacts/records/01-go-test-all-verbose.log` | `go test ./... -v -count=1`，15 条用例全部 PASS |
| `artifacts/records/02-static-checks.log` | build、vet、gofmt、`-count=5` 与 race 检查 |
| `artifacts/records/03-rule-upgrade-record.log` | 草稿隔离、日程钉版不自动移动、显式重排 |
| `artifacts/records/04-shift-limit-record.log` | 跳过休息日、命中补班、超限返回 `ErrShiftLimit` |
| `artifacts/records/05-scenario-demo.log` | 10 月结算端到端场景复盘 |
