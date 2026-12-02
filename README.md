# batch56-go-app-calendar-06 / calendar_allday_coverage

模块路径：`gsb/batch56-go-app-calendar-06`
包名：`task`
实现文件：`calendar_allday_coverage.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-06` 导入实现）

## 题面

财务对账时发现，一场三天的团建在工时表里记了四天：第一天和最后一天各被算了一次，中间那天又被算了一次，合计怎么也对不上；同一位同事把日程切到另一个时区，全天事件整体漂到前一天，考勤又按错误日期扣了年假；活动取消以后，单日视图里那三天仍各自挂着一条记录，统计口径和页面显示各说各话；值班同学把工时汇总、日程页面、考勤扣减三张表摊在桌上，三处日期各差一天，谁也说不清以哪一版为准。问题落在模块 `gsb/batch56-go-app-calendar-06` 的文件 `calendar_allday_coverage.go`，包名 `task`，核心类型 `CalendarAllDayCoverageIndex`，负责全天事件的逐日切分、日界归属、单日视图与取消失效。

关键方法签名：
NewCalendarAllDayCoverageIndex(boundaryHour int) (*CalendarAllDayCoverageIndex, error)
CreateAllDay(id, calendarID, startDate, endDate string) (AllDayEvent, error)
SplitAcrossDays(eventID string) ([]DayFragment, error)
ListDayCoverage(calendarID, date string) []DayFragment
QueryDay(calendarID, date, displayTZ string) (DayView, error)
CountCoverage(calendarID, fromDate, toDate string) (int, error)
CancelAllDay(eventID string) (int, error)
ChangeDayBoundary(hour int) error
ExplainDateOwnership(eventID string) ([]OwnershipNote, error)
CreateTimed(id, calendarID, date string, startMin, endMin int) (TimedEvent, error)
FragmentCount(eventID string) int
ActiveFragmentCount(eventID string) int

需要落地的行为：
1. 日界小时限定在 0 到 23，否则返回 ErrInvalidBoundary；所有日期使用 2006-01-02 格式，解析失败返回 ErrInvalidDate。
2. CreateAllDay 的起止日期都算在内，结束早于开始返回 ErrInvalidRange，事件标识重复返回 ErrEventExists；创建时记录当时的日界并按日切分。单个索引最多容纳 512 个全天事件与 2048 个片段，超出返回 ErrCapacityExceeded，创建与切分要么全部落库、要么一个不落。
3. SplitAcrossDays 对每个事件每天恰好给出一个片段，重复调用不新增片段；未知事件返回 ErrEventNotFound，片段顺序按日期升序。
4. 片段以事件号加日期唯一，同一天不会因重复切分出现两条，事件号与日期在片段上都能追溯。
5. QueryDay 里全天事件只计一次并排在定时事件之前，定时事件按开始分钟、再按标识排序，Order 给出完整显示顺序。
6. ListDayCoverage 只列生效片段；CountCoverage 统计区间内生效片段的天数，区间反向返回 ErrInvalidRange，跨月与跨年都按日历日计算，统计只认片段，不重新按事件起止日期推算。
7. CancelAllDay 一次使全部片段失效，不逐日删除，返回失效片段数；取消后单日视图与日覆盖都不再显示这些片段，但事件记录与片段总数仍可追溯。
8. 跨时区查看只更换展示时区，DisplayTZ 原样回显，日期归属与全天计数都不变，定时事件的排序也不受影响。
9. 日界调整只影响之后创建的片段，历史片段保留切出时的日界与归属，统计与查询都按片段自带的日界解释，新建事件从新日界起算。
10. 结束日期等于开始日期的全天事件同样包含当天；日界调整发生在跨日事件中途时，已经切出的后半段片段仍按切出时的日界归属，不随新日界重算。

三条边界不能松动：一是同一事件同一天只能有一个片段，重复切分与重复取消都幂等，取消必须一次性让全部片段失效；二是创建事件与逐日切分要么全部落库、要么一个不落，索引的事件数与片段数都是硬顶，超限不产生半个事件；三是日期归属在切分时固定，日界变更与展示时区都只能影响此后的片段或显示，不能改写历史归属。

交一张三日对照表：日期、片段归属、当时日界、是否生效四列并排，另起一列写同一事件在另一展示时区下的日期；表后附跑测记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
