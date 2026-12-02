# batch56-go-app-geo-05 / geo_dwell_settler

模块路径：`gsb/batch56-go-app-geo-05`
包名：`task`
实现文件：`geo_dwell_settler.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-05` 导入实现）

运行方式：在题目目录执行 `go test ./...`。

## 题面

运行手册的异常停留一节快被翻烂了：同一辆车在物流园东门停了四十分钟，统计里却记成两段各二十五分钟；另一辆车明明只停了十二分钟，因为一段速度跳到每小时一百八十公里的定位点被算进去，报表写成二十三分钟。园区按停留时长收装卸费，司机拿着两版截图来对账，班长要求把合并、异常点剔除与结算唯一性说清。改动落在模块 `gsb/batch56-go-app-geo-05` 的文件 `geo_dwell_settler.go`，包名 `task`，核心类型 `GeoDwellSegmentSettler`，负责围栏、停留分段、区间合并与结算。

关键方法签名：
NewGeoDwellSegmentSettler(radiusM, maxSpeedMPS float64, maxDwellSec int64) *GeoDwellSegmentSettler
SetFence(fenceID string, centerX, centerY, radiusM float64) (Fence, error)
TrackDwell(deviceID, fenceID string, p Point) (DwellSegment, error)
PruneNoise(points []Point, maxSpeed float64) ([]Point, int, error)
CloseDwell(deviceID, segmentID string, at int64) (DwellSegment, error)
SettleDwell(deviceID, segmentID string, at int64) (Settlement, error)
MergeDwellSegments(deviceID string, segmentIDs []string) (DwellSegment, error)
ListDwells(deviceID string) []DwellSegment
Settlements(deviceID string) []Settlement
ExplainDwell(deviceID, segmentID string) (DwellExplanation, error)
GetDwellState(deviceID, segmentID string) (string, error)
FenceDwellTotal(fenceID string) int64

需要落地的行为：
1. SetFence 要求围栏标识非空、半径为正，否则返回 ErrInvalidFence；存下的围栏带标识、圆心与半径。
2. TrackDwell 要求围栏已登记、设备标识非空、时刻与坐标可用，否则返回 ErrFenceNotFound、ErrInvalidDevice 或 ErrInvalidPoint；采样点在围栏外返回 ErrPointOutside，当前分段保持不变。
3. 连续在内且相对上一有效点位移小于半径阈值时累计停留，累计值等于末点时刻减起点时刻，末点与状态同步更新，分段标识保持不变。
4. 速度超过上限的采样点先剔除，不进入累计、也不作为后续位移的参照；下一个有效点仍与上一有效点比较位移。
5. 新分段以首个有效点为起点并生成稳定分段标识；登记时刻早于上一段结束的补点另起一段，起点取该补点时刻，便于后续按区间重叠合并。
6. CloseDwell 只对累计中的分段生效，写入离开时刻并转已关闭；重复关闭返回 ErrSegmentState；累计达到最大时长时按最大时长写入结束并同样转已关闭。
7. SettleDwell 只对已关闭分段生效，未关闭返回 ErrSegmentOpen，未知分段返回 ErrSegmentNotFound；结算时长为结束时刻减起点时刻，结算序号从 1 起，只结算一次，重复调用返回 ErrAlreadySettled。
8. 结算后分段状态转已结算，Settlements 按结算顺序返回该设备的记录，条数与成功结算次数一致，结算记录带分段标识、围栏标识与时点。
9. MergeDwellSegments 要求同一设备至少两段且标识全部存在，按区间重叠合并：起点取最小、终点取最大、累计取并集长度；合并段保留全部分段标识并转 merged 状态。
10. 区间不相接的合并整段拒绝并返回 ErrNoOverlap，参与分段的状态与已有结算记录都不得改变；参与合并的段若已结算，整次拒绝。
11. PruneNoise 保持原顺序剔除速度超过阈值的点并返回剔除数量，阈值非正返回 ErrInvalidSpeed。
12. ListDwells 按创建顺序返回分段副本，ExplainDwell 给出状态、累计、来源标识与是否已结算，GetDwellState 只查单段状态，FenceDwellTotal 汇总该围栏已结算秒数，合并后不得把原分段与合并段重复计入。

硬约束分两类。其一是结算幂等：同一停留段无论重复提交多少次只产生一条结算记录，围栏总时长只加一次，已结算段拒绝再次关闭或再次合并。其二是区间合并的整段原子性：只有参与分段全部存在且区间连通时才生成合并段，任何校验失败都不改动原分段、不新增结算，合并结果按并集计算而不是把各段时长相加。

交接时把同一辆车的原始点、被剔除的异常点、分段区间与结算记录四列对齐，异常点单独标出速度；合并前后各给一版区间表，`go test ./...` 的运行结果随区间表提交。
