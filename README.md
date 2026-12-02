# batch56-go-app-calendar-03

- 模块路径：`gsb/batch56-go-app-calendar-03`
- 包名：`task`
- 实现文件：`calendar_freebusy_arbiter.go`
- 测试目录：`tests/test_calendar_freebusy_arbiter_test.go`

## 题面

接口契约评审开到第二小时，下游排期工具的负责人把两份截图拍在桌上。评审记录里还写着一句：忙闲接口的返回从来没人对过字段清单，权限调整也只在新会话里生效。第一份截图是仅忙闲权限的集成方拉到的忙闲接口返回，里面带着会议标题和参会人；第二份是排期结果，10:00 到 11:00 与 11:00 到 12:00 两场会被判成了冲突，排期工具据此把整段下午都锁死了。再往下问，水位落后时接口会返回半份忙闲，排期工具拿它排出了重叠会议。

请在 gsb/batch56-go-app-calendar-03 的 calendar_freebusy_arbiter.go 中实现 CalendarFreeBusyArbiter，按可见粒度裁剪返回字段，用半开区间判定冲突，并用水位守住整单一致性。

需要落实的公开入口：NewCalendarFreeBusyArbiter() *CalendarFreeBusyArbiter；SetVisibility(viewer, calendarID, level string) error；ReserveTentative(calendarID, eventID, title string, start, end int64, attendees []string) error；ConfirmEvent(calendarID, eventID string) (Event, error)；ReleaseEvent(calendarID, eventID string) error；CheckConflict(calendarID string, start, end int64) ([]Event, error)；QueryFreeBusy(viewer, calendarID string, from, to int64, watermark int64) (FreeBusyResult, error)；AdvanceWatermark(calendarID string) int64；Watermark(calendarID string) int64；ExplainBlock(calendarID, eventID string) (BusyBlock, error)；SnapshotBusy(calendarID string) ([]byte, error)；RestoreBusy(calendarID string, data []byte) error；ListVisibleFields(viewer, calendarID string) ([]string, error)。

行为要求：

1. 忙闲只返回占用块，块的字段由查询方对该日历的可见粒度决定；仅忙闲粒度只给起、止、状态，详细粒度才给标题与参会人，未设置粒度的按仅忙闲处理，查询结果头带上本次可用的字段清单。
2. ListVisibleFields 按粒度返回字段名：仅忙闲为 start、end、status，详细为 start、end、status、title、attendees，顺序固定。
3. 冲突检测与忙闲查询都按半开区间 [start,end) 判定，端点相接不算冲突；跨端点的事件按实际相交部分计算，不看它是否完整落在区间内。
4. 暂定与确认都算占用并带状态位；已释放的块不再出现在忙闲里，也不参与冲突判定。
5. 暂定事件转确认后仍是占用，状态位变为 confirmed；只有暂定事件可以确认，重复确认返回 ErrNotTentative。
6. 新建日历的水位从 0 起，暂定、确认、释放各推进一格，水位只升不降，AdvanceWatermark 返回推进后的水位；查询必须携带与日历一致的水位，落后返回 ErrWatermarkStale 并整单拒绝，超前返回 ErrWatermarkAhead，不返回部分块。
7. 同一水位下的重复查询结果完全一致，块按开始时刻、结束时刻与事件编号依次排序，不依赖遍历顺序。
8. 预约与查询的时间区间非法（起不小于止）返回 ErrInvalidRange；重复的事件编号返回 ErrDuplicateEvent，与占用块重叠的预约返回 ErrOverlap。
9. 同一事件在确认前被再次暂定时，忙闲只保留一条占用记录，不因重复暂定把块拆成两条。
10. 跨日事件按日查询时，仅在与查询区间相交的日子返回占用，端点落在区间边缘的那一天按半开区间处理。
11. 快照保存某日历的全部占用块与水位，恢复后同一水位下的查询结果与快照时刻一致。
12. 并发预约、确认与释放时，水位按成功变更次数推进，查询只能看到完整的一致状态。

硬约束一：并发与原子性。并发预约、确认与释放时水位按成功变更次数推进，查询只能看到完整状态，不出现半更新。

硬约束二：水位与快照一致性。水位落后或超前都整单拒绝，同一水位下结果确定；快照恢复后同一水位的查询结果与快照时刻一致。

请交回实现和跑测输出；各可见粒度返回哪些字段、水位如何推进，另用半页写清，并附两种粒度的返回对照。

跑完 go test ./... 后 15 个检查全部通过，测试不许改；并发预约与快照恢复各留一份自查记录。

## 运行

在模块目录执行：

```bash
go test ./...
```
