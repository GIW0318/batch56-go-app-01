# batch56-go-app-calendar-02

## 题面

季度抽查翻到一段日程日志：一次例会改期，操作人只改了当周那一场，系统却把整串未来会议一起挪到新时间；另一处更怪，单场取消过的会议在下次生成日程时又冒了出来，同一天出现两条同刻安排。还有人连续提交了两次改期，后台留着两条互不相同的记录，谁也说不清哪条算数。审计要求把规则与单次例外分开：规则只描述怎么重复，例外只影响那一次。改动落在 gsb/batch56-go-app-calendar-02 的 calendar_series_exception.go，类型 CalendarSeriesExceptionRegistry，包名 task。

需要提供的入口：NewCalendarSeriesExceptionRegistry() *CalendarSeriesExceptionRegistry、CreateSeries(seriesID string, startAt int64, intervalDays int, endAt int64) (Series, error)、MaterializeOccurrences(seriesID string, until int64) (int, error)、AddException(seriesID string, originalAt int64, kind string, newAt int64, reason string) (ExceptionRecord, error)、CancelOccurrence(seriesID string, originalAt int64, reason string) (ExceptionRecord, error)、TruncateSeries(seriesID string, truncateAt int64) error、ListOccurrences(seriesID string) []Occurrence、ResolveOccurrence(seriesID string, originalAt int64) (Occurrence, error)、ExplainException(seriesID string, originalAt int64) (ExceptionRecord, error)、Series(seriesID string) (Series, error)、SeriesCount() int、ExceptionCount(seriesID string) int、OccurrenceAt(seriesID string, originalAt int64) (Occurrence, bool)。

行为要求：
1. 建系列要求系列号非空、起始时刻为正、间隔天数至少为一、结束时刻为零或晚于起始时刻，否则返回 ErrInvalidSeries；系列号重复返回 ErrSeriesExists。
2. 系列只保存重复规则，发生点由规则按固定间隔物化：MaterializeOccurrences 物化到指定时刻为止，返回本次新增条数；已存在的发生点不重复创建，取值范围受系列结束时刻约束。
3. 发生点按原始时刻唯一标识并统一登记；列表按原始时刻升序返回，每条带原始时刻、当前时刻、状态与例外版本号。
4. 单次例外以系列号加原始发生时刻为键挂接：AddException 只作用于这一个发生点，系列规则、其他发生点与系列结束时刻都不改变。
5. 例外只接受改期与取消两种：改期要求目标时刻为正，取消要求目标时刻为零，理由为空或类型不认识都返回 ErrInvalidException；未物化或不在规则网格上的时刻返回 ErrOccurrenceUnknown。
6. 同一发生点第二次提交例外按版本替换而不是新增：ExceptionCount 保持一条，版本号加一，当前时刻取最后一次提交，列表里不出现第二条同刻日程。
7. CancelOccurrence 是取消的快捷入口，取消后发生点仍占位、状态为已取消、当前时刻保持原始时刻，供后续核对。
8. 取消过的发生点再次物化不得复活：它已经存在于登记表中，物化跳过它，状态与版本都不回退。
9. 收尾只丢弃收尾点之后的发生点：TruncateSeries 把收尾点之后的普通发生点置为已丢弃，它们不再出现在列表与查询里，也不会被重新物化。
10. 收尾时已经物化的例外保留：改期或取消过的发生点不受收尾影响，即使原始时刻晚于收尾点，也继续可见。
11. 收尾后把系列结束时间改到更晚时刻，不会让已丢弃的发生点恢复，也不会让收尾点之后重新长出发生点；要延续只能另建系列。
12. 例外始终挂在原始发生时刻上：物化窗口前后变化只影响新发生点，已有例外的归属与版本不随窗口漂移。

硬约束：同一发生点的例外唯一，重复提交按版本替换而不是追加；物化与例外写入对同一系列串行执行，并发物化不得产生重复发生点；收尾点之后不得再物化，已丢弃的发生点不得通过任何路径复活；系列规则一经建立不再改写，单次例外不能反过来影响规则。

验收：go test ./... 跑完 15 条检查全部通过，测试文件保持原样；收尾与例外的先后、同一发生点重复提交请自行复现；交付实现与跑测记录，改动只在本目录。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-calendar-02`，包名 `task`，源文件 `calendar_series_exception.go`。
