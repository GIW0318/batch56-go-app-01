# batch56-go-app-calendar-07 / calendar_workday_rule_stack

模块路径：`gsb/batch56-go-app-calendar-07`
包名：`task`
实现文件：`calendar_workday_rule_stack.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-07` 导入实现）

## 题面

月末结算排期会上，运营把上个月的结算日程投到屏幕上：本应落在 10 月 8 日的结算被顺延到 10 月 12 日，长假加周末一路推，最后跑进了下个月；同一张表里，10 月 10 日明明是调休补班日，系统却按休息日又顺延一天，财务关账硬是晚了一整天。更糟的是规则升级后，上月已经排定的日程被整体挪了位置，谁也说不出哪一版规则算的。范围是模块 gsb/batch56-go-app-calendar-07 的 calendar_workday_rule_stack.go，包名 task，类型 CalendarWorkdayRuleStack，负责基础周历、地区节假日、调休补班三层叠加求值、顺延与按规则重排。

公开入口：
NewCalendarWorkdayRuleStack() *CalendarWorkdayRuleStack
SetBaseWeek(days []time.Weekday) error
ApplyHolidaySet(region string, dates []time.Time) error
MakeupWorkday(region string, dates []time.Time) error
PublishRuleSet() (int, error)
ResolveWorkday(region string, day time.Time) (bool, error)
ExplainWorkday(region string, day time.Time) (WorkdayExplanation, error)
ShiftToWorkday(region string, day time.Time, maxDays int) (time.Time, error)
SnapshotRuleSet() (RuleSnapshot, error)
ReflowByRule(items []ScheduledItem, version int) (ReflowResult, error)
ListRuleVersions() []int
ScheduleItem(id, region string, day time.Time) (ScheduledItem, error)
Item(id string) (ScheduledItem, bool)

要修好的行为：
1. SetBaseWeek 配置基础周历，空集合返回 ErrInvalidBaseWeek；尚未配置基础周历时发布返回 ErrNoBaseWeek。
2. ApplyHolidaySet 与 MakeupWorkday 按地区登记节假日与补班日，地区为空返回 ErrEmptyRegion，日期集合为空返回 ErrNoDates；同一日期重复登记按集合去重。
3. 工作日由基础周历、地区节假日、调休补班三层叠加，后层覆盖前层：补班日优先判为工作日，节假日优先判为非工作日，其余按基础周历。
4. 求值只读已发布规则集快照，草稿改动不影响已发布版本的求值；PublishRuleSet 把当前草稿冻结成新版本并返回版本号，首个发布版本为 1，之后每次递增。
5. 已发布规则集不可修改，只能再发新版本；同一快照、同一地区、同一日期的求值结果唯一，多次调用必须一致。
6. ResolveWorkday 返回该日期是否工作日；地区为空返回 ErrEmptyRegion，尚无已发布规则集返回 ErrNoRuleSet。
7. ExplainWorkday 返回日期、地区、是否工作日、命中层级、规则版本与原因，日期按 2006-01-02 格式输出；层级只能是 base、holiday、makeup 三者之一。
8. ShiftToWorkday 逐日向后查找第一个工作日，起点本身是工作日就原样返回；maxDays 非正返回 ErrInvalidShiftLimit。
9. 顺延达到最大次数仍未找到工作日时返回 ErrShiftLimit 并给出原因，不静默把日期缩到上限那一天。
10. ScheduleItem 把日程钉在当时的已发布规则版本上；规则升级后已排定日程不自动移动，Item 查询仍是原日期与原版本。
11. ReflowByRule 只在显式按新规则重排时移动日程，返回重排后的条目、原版本、目标版本与重排前快照，并更新已排定日程的日期与版本；目标版本不存在返回 ErrRuleVersionNotFound。
12. SnapshotRuleSet 深拷贝基础周历、节假日与补班集合，调用方改动返回值不影响求值；ListRuleVersions 按升序列出版本。

硬约束：同一规则快照下同一地区同一日期只能有一个求值结果，任何调用路径都不例外；已发布规则集不可修改，只能发布新版本，旧版本求值口径保持不变；顺延有最大次数，超限必须返回失败并带原因，不能悄悄截断到上限；跨地区日程同时命中两个地区规则时按哪一层裁决、调休补班日只对部分岗位生效时如何处理，这两个口径要在交付说明里写清，求值入口按单地区、全员口径处理。

通过标准为 go test ./... 的 15 条用例全部通过，不许改测试、跳过或按固定输入写死；规则升级与顺延超限各跑一遍并留下记录。交付源码与跑测记录，另附一页说明：三层叠加的判定顺序、已发布快照如何保留、显式重排前后各留什么；已排定日程不随规则升级自动移动，验收时会先看这一条。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
