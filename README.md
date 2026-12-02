# batch56-go-app-dispatch-09

## 题面

配送路线评审会上，调度把改道后的路线投到屏幕上：中途插入一个站点后，后面三个站点的收货时间全部超出预约窗，系统却显示路线已生效；司机回传的到达时间比计划晚了半小时，剩下的站点窗口也没跟着挪。请把多点配送的改道校验与到站顺延整理成可执行的规则，位置在 gsb/batch56-go-app-dispatch-09 的 dispatch_multi_stop_route.go，类型 MultiStopRoute，包名 task。

需要提供的入口：NewRoute(routeID string, startMinute, hopMinutes int) (*MultiStopRoute, error)、AddStop(stopID string, openMinute, closeMinute int) (StopWindow, error)、LockDepartedSegment(upToSeq int) error、ProposeReorder(order []int) (ReorderPlan, error)、ValidateRemaining(plan ReorderPlan) error、ApplyReorder(plan ReorderPlan) (ReorderPlan, error)、ArriveStop(seq, atMinute int) (StopWindow, error)、ShiftWindows(fromSeq int) ([]StopWindow, error)；另外提供 Stop(seq int) (StopWindow, error)、Stops() []StopWindow、Order() []string、LockedPrefix() int、State() string。

行为要求：
1. 建路线要求路线标识非空、起点不早于零、相邻站点行进分钟为正，否则返回 ErrInvalidRoute；计划到达按起点加行进时间逐站累加。
2. 加站点只允许在出发前进行，时间窗要求开启不晚于关闭且均非负，否则返回 ErrInvalidWindow；新站点按访问顺序取序号，未到达站点的实际到达时刻记为 -1。
3. LockDepartedSegment 锁定到指定序号为止的已出发段，序号超出范围返回 ErrInvalidSegment；锁定后该段站点不可再改，也不能再追加新站点，追加返回 ErrRouteDeparted。
4. ProposeReorder 只接受未出发段序号的一个排列；含已锁定序号返回 ErrSegmentLocked，重复或超出范围返回 ErrInvalidOrder。
5. ValidateRemaining 从最后一个已出发站点的计划时刻起，按方案顺序逐站推算：先等窗再行进，任一站点推算到达晚于关闭时刻即返回 ErrWindowViolation，后续站点不再继续推算。
6. ApplyReorder 先做完整校验，通过后一次性改写下未出发段的访问顺序与计划时刻；校验不通过整次拒绝，原路线保持，不保留任何部分调整。
7. 改道生效后站点序号按新的访问顺序重排，站点身份与时间窗不因改道被改写。
8. 到站按访问顺序推进，只能记录下一个未到达站点，跳站到达返回 ErrOutOfOrder；到站后该站并入已出发段。
9. 同一站点重复上报到达时按站点序号只记一次，第二次只更新实际到达时刻，不新增站点记录，也不重复推进已出发段。
10. ShiftWindows 以已到站点的实际到达与计划到达之差为偏移，只顺延该站点之后尚未到达站点的窗口与计划时刻，返回被顺延的站点；已到达站点的记录不改，对未到达站点调用返回 ErrNotArrived。
11. 顺延后的窗口必须保持开启不晚于关闭，偏移只能整体平移，不得单独改动某个边界；偏移为负时窗口整体回移，站点顺序保持不变。

硬约束：已出发段锁定后只能调整未出发段，任何改道都必须重新校验全部后续站点，校验与生效在同一次调用内完成；到站推进按序号单调，重复上报与并发上报都不得让同一站点记两次或跳段；改道整次生效或整次拒绝，拒绝后原顺序、原计划时刻与原窗口全部保持；同一份改道方案重复提交的结果必须一致，不因调用次数改变路线。

收尾以 go test ./... 的 15 条检查全部通过为准；测试文件一个字符不改、不跳过、不按固定站点写死。改道被拒后的原路线、到站后的窗口顺延，请在本地各推演一遍并留下输出，交付实现与两份记录。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-dispatch-09`，包名 `task`，源文件 `dispatch_multi_stop_route.go`。
