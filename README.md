# batch56-go-app-calendar-01 / calendar_zone_projection

模块路径：`gsb/batch56-go-app-calendar-01`
包名：`task`
实现文件：`calendar_zone_projection.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-01` 导入实现）

## 题面

客服工单写着同一场评审会在两个城市被读成了两个日期：组织者在北京订了周二上午九点，纽约同事收到的邀请落在周一晚上，伦敦同事打开详情页却显示周二凌晨；夏令时切换那一周更乱，有人收到的时间比页面上的早一小时，回执里也没有任何消歧说明。运营把三张截图并排放在桌上，发现历史事件在规则集升级后被整体重算，已经发出去的参会通知时间也跟着变了。问题落在模块 `gsb/batch56-go-app-calendar-01` 的文件 `calendar_zone_projection.go`，包名 `task`，核心类型 `CalendarZoneProjectionLedger`，负责事件冻结的规则版本、参会人本地投影与夏令时消歧。

需要落地的公开入口：

NewCalendarZoneProjectionLedger() *CalendarZoneProjectionLedger
CreateEvent(eventID string, startUTC time.Time, organizerZone string) (Event, error)
AddAttendee(eventID, attendeeID, zone string) (Attendee, error)
ChangeAttendeeZone(eventID, attendeeID, zone string) (Attendee, error)
PinRuleSet(zone string, version int) error
ProjectLocal(eventID, attendeeID string) (Projection, error)
RepinRuleSet(eventID string, version int) ([]Projection, error)
ExplainOffset(eventID, attendeeID string) (OffsetExplanation, error)
QueryDayWindow(eventID string, fromUTC, toUTC time.Time) ([]Projection, error)
ListProjections(eventID string) []Projection
CancelEvent(eventID string) error

行为要求：

1. 建事件要求事件号非空、开始时刻非零、组织者时区合法；事件创建时钉住该时区当前的规则集版本。
2. 参会人按事件号加参会人号唯一，时区必须合法；重复添加要报错，改时区走单独入口。
3. 本地投影只读事件钉住的规则集版本，参会人所在时区的当前版本升级不改变既有投影，也不重发已经发出的邀请。
4. 投影按事件的绝对时刻换算，不按组织者本地时间二次换算；同一事件同一参会人重复投影返回完全一致的结果，不产生新版本。
5. 本地时刻落在夏令时缺口时按前移一个间隙处理，并给出缺口消歧码；落在重复区间时取较早偏移，并给出重复消歧码；参会人改时区再改回时仍回到同一消歧结果。
6. 规则集升级只作用于新建事件，升级后旧事件继续用旧版本，新事件用新版本。
7. 显式重投影把事件切到已发布的新版本，旧投影标记失效，新投影版本号加一；版本不存在或不高于当前钉住版本要报错。
8. 偏移解释接口返回偏移秒数与消歧码，未知参会人要报错。
9. 按日期窗口查询只返回开始时刻落在窗口内的投影；窗口起点晚于终点要报错。
10. 事件取消后不得再产出新投影，重投影也要拒绝；取消前已有的投影保留可查。
11. 投影列表每个参会人只保留当前有效的一份，按参会人加入顺序返回。
12. 同一事件的投影与重投影按事件号串行，列表读到的要么是旧版本全集，要么是新版本全集，不能半新半旧。

硬约束有两类：一是同一事件同一时区的重复投影必须幂等，不产生新版本，规则集版本在事件创建时冻结，升级只影响新事件或显式重投影；二是投影提交按事件号串行，取消后不得再产出新投影，列表读取不能看到新旧版本混排。第 3、4、10 条按上述口径处理，不得在读取投影时临时套用当前规则集。

验收只看本题：给出北京建会、纽约与伦敦两个投影的日期对照，再给出夏令时缺口与重复区间各一条投影，标明偏移与消歧码；同一事件重复投影三次只留一版，规则集升级后旧事件投影不变；跑 `go test ./...` 时 15 条用例全过，测试不改、不跳过；另附一页说明规则版本冻结与消歧口径。

## 运行方式

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
