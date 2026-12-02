# CalendarFreeBusyArbiter 交付说明

模块：`gsb/batch56-go-app-calendar-03`

## 交付文件

- `calendar_freebusy_arbiter.go`：`CalendarFreeBusyArbiter` 完整实现，包含可见粒度裁剪、半开区间冲突、水位校验、生命周期状态、排序、快照恢复和并发锁。
- `VISIBILITY_WATERMARK.md`：半页字段清单、两种粒度返回对照、半开区间与水位推进说明。
- `SELFCHECK_CONCURRENCY.md`：并发预约/确认/释放混合自查记录。
- `SELFCHECK_SNAPSHOT.md`：快照保存、破坏恢复、回滚和查询深度相等自查记录。
- `selfcheck/main.go`：可重复运行的公开 API 自查程序，支持 `concurrency`、`snapshot`、`edges`、`all` 模式。
- `artifacts/final-verification.log`：`go version`、`gofmt`、`git diff --check`、`go vet`、`go test -v`、`go test -race` 完整输出。
- `artifacts/selfcheck-logs/`：race 自查与官方用例重复 50 次的原始日志。

既有测试文件 `tests/test_calendar_freebusy_arbiter_test.go` 未修改；`git diff --stat -- tests/test_calendar_freebusy_arbiter_test.go` 无输出。

## 验收结果

在模块根目录执行：

```bash
go test ./...
```

实际普通模式输出：

```text
?   	gsb/batch56-go-app-calendar-03	[no test files]
?   	gsb/batch56-go-app-calendar-03/selfcheck	[no test files]
ok  	gsb/batch56-go-app-calendar-03/tests	0.003s
```

`go test ./... -count=1 -v` 中既有 15 个检查全部 `PASS`：

1. `TestBusyOnlyHidesTitleAndAttendees`
2. `TestDetailVisibilityShowsTitleAndAttendees`
3. `TestDefaultVisibilityIsBusyOnly`
4. `TestListVisibleFieldsPerLevel`
5. `TestTouchingIntervalsDoNotConflict`
6. `TestOverlappingIntervalConflicts`
7. `TestTentativeCountsAsBusy`
8. `TestReleasedBlockDisappears`
9. `TestConfirmEventKeepsBusyWithStatus`
10. `TestConfirmRequiresTentative`
11. `TestStaleWatermarkRejected`
12. `TestQueryAtSameWatermarkIsDeterministic`
13. `TestQueryUsesHalfOpenRangeBoundaries`
14. `TestSnapshotRestoreRoundTrip`
15. `TestConcurrentReserveKeepsWatermarkConsistent`

额外验证：

```bash
go vet ./...
go test -race ./... -count=1
go run -race ./selfcheck -mode=all
go run -race ./selfcheck -mode=edges
```

以上命令均成功；race detector 未报告数据竞争。并发与快照专项还分别使用官方用例 `-count=50 -race` 重复验证 50 次，日志位于 `artifacts/selfcheck-logs/`。

## 实现要点

- 单把互斥锁保护日历 map、事件 map、可见性 map 和水位；每个变更的状态写入与水位递增在同一临界区完成。
- 事件以 `eventID` 为唯一键；重复编号返回 `ErrDuplicateEvent`，因此重复暂定不会追加第二条块记录。
- 仅 `tentative`、`confirmed` 参与忙闲和冲突；`released` 保留为状态记录但被过滤，重复释放返回 `ErrNotBusy`。
- 区间谓词为 `start < otherEnd && otherStart < end`，端点相接不冲突，跨区间事件按相交条件纳入。
- 查询水位必须与当前值相等；落后返回 `ErrWatermarkStale`，超前返回 `ErrWatermarkAhead`，且不返回部分结果。
- 快照使用 JSON 保存排序后的事件和水位；恢复先完整解码校验，再在锁内整体替换事件表与水位。
- 查询块按 `Start`、`End`、`EventID` 排序；返回的参会人切片经过复制，避免内部状态被调用方别名修改。

## 复现自查

```bash
go test ./... -count=1 -v
go test -race ./... -count=1
go run -race ./selfcheck -mode=concurrency
go run -race ./selfcheck -mode=snapshot
go run -race ./selfcheck -mode=edges
```
