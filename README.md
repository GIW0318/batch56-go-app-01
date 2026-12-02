# batch56-go-app-calendar-05 / calendar_reschedule_release

模块路径：`gsb/batch56-go-app-calendar-05`
包名：`task`
实现文件：`calendar_reschedule_release.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-05` 导入实现）

## 题面

运行手册里记着一条：会议改期后旧时段仍被占，第二天按两份预约排了两拨人；另一回同一个释放回执重复到达，旧时段被释放了两次，顺手把别人刚订的时段也冲掉了；连续改期三次的那场评审，中间那个版本一直挂在忙闲里，查询页面上同一场会议出现三个时段。问题落在模块 `gsb/batch56-go-app-calendar-05` 的文件 `calendar_reschedule_release.go`，包名 `task`，核心类型 `CalendarRescheduleReleaseLedger`，要求把改期做成派生新版本、旧版本待释放、回执确认后才退出忙闲的账本。

需要落实的公开入口：NewCalendarRescheduleReleaseLedger() *CalendarRescheduleReleaseLedger；CreateEvent(eventID string, slot Interval) (EventVersion, error)；Reschedule(eventID string, newSlot Interval) (RescheduleResult, error)；PreemptSlot(eventID string, slot Interval) (EventVersion, error)；ReleaseSlot(eventID string, version int) (PendingRelease, error)；AckRelease(eventID string, version int) (PendingRelease, error)；ListPendingReleases(eventID string) []PendingRelease；GetEventTimeline(eventID string) []TimelineEntry；CancelReschedule(eventID string, seq int) error；ExplainOccupancy(slot Interval) []Occupancy；BusyIntervals() []Occupancy；EventVersions(eventID string) []EventVersion。

需要落地的行为：
1. 建日程要求事件号非空、起止时刻合法且起小于止；重复事件号返回 ErrEventExists，时段与既有占用重叠返回 ErrSlotConflict。
2. 改期不移动占用：Reschedule 先为新时段预占并派生新版本，预占成功后才把原生效版本转入待释放；预占失败返回 ErrSlotConflict，原时段与原版本一律不变。
3. 预占检查其他事件的全部生效与待释放占用，忽略本事件自己的版本；PreemptSlot 只派生并预占新版本，不改动旧版本，ReleaseSlot 才把指定生效版本转入待释放。
4. 待释放版本在回执确认前仍算占用：冲突检查、ExplainOccupancy 与 BusyIntervals 都要把待释放时段算进去，新预约不得使用该时段。
5. AckRelease 按事件号加版本号确认释放，确认后该版本退出忙闲并置为已释放，待释放清单里不再出现。
6. 释放回执幂等：同一事件同一版本的重复回执不重复释放、不改变其他事件的占用，返回的待释放记录仍标记为已确认。
7. 同一事件连续改期按改期序号串行：新的改期把上一个待释放版本取代为过期状态并立即退出忙闲，待释放清单里同一事件最多保留最新一条。
8. 中间版本不对查询可见：被取代的版本不出现在 ExplainOccupancy 与 BusyIntervals 里，但历史时间线仍保留它的改期记录。
9. 时间线按改期序号升序记录每次改期的原时段、新时段与新版本号；EventVersions 按版本号升序列出全部版本及状态。
10. CancelReschedule 只取消最近一次尚未确认释放的改期：新版本作废退出忙闲，原版本回到生效，待释放记录移除；序号不匹配返回 ErrRescheduleNotFound，已确认释放返回 ErrReleaseAlreadyAcked。
11. 未知事件号与未知版本号分别返回 ErrEventNotFound 与 ErrVersionNotFound；释放非待释放版本返回 ErrVersionNotPending。

硬约束：新版本预占成功才允许旧版本进入待释放；释放按回执幂等，重复回执不重复释放；同一事件改期串行，中间版本不对查询可见。改期、预占、释放与回执会被多个入口并发调用，同一事件的操作必须串行且同一时段只能被一个版本占到；忙闲查询只能看到完成一次改期或一次释放之后的完整状态。

验收：`go test ./...` 全部用例通过，不改测试、不跳过、不按固定时刻写死结果。并发改期与重复回执请自行验证，实现、跑测输出与一页忙闲及待释放清单样例交付后即完成，目录外的文件保持原样。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
