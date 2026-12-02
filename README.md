# batch56-go-app-geo-08 / geo_drift_governor

模块路径：`gsb/batch56-go-app-geo-08`
包名：`task`
实现文件：`geo_drift_governor.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-08` 导入实现）

## 题面

值班群凌晨被一条告警刷屏：一辆车在围栏内停了四十分钟，两个定位点之间跳了八百米，系统立刻判它离开围栏，连推三条离栏提醒；下一个点又跳回来，再推三条回栏提醒。另一辆车的设备连续丢星半小时，信号恢复后值班员收到一整串迟到的进出记录，谁也说不清哪些是真进出。问题落在模块 `gsb/batch56-go-app-geo-08` 的文件 `geo_drift_governor.go`，包名 `task`，核心类型 `GeoDriftSignalGovernor`，负责有效点判定、漂移窗口、信号降级与围栏事件。

关键方法签名：
NewGeoDriftSignalGovernor() *GeoDriftSignalGovernor
SetDeviceProfile(deviceType string, maxSpeed float64, driftThreshold int) error
ValidatePoint(deviceType string, p GeoPoint) (PointVerdict, error)
DetectDrift(deviceType string, p GeoPoint) (bool, error)
SuspendEvaluation(deviceID string, at int64) (SignalState, error)
ResumeEvaluation(deviceID string, at int64) (SignalState, error)
CountDrift(deviceID string) int
ListDriftWindows(deviceID string) []DriftWindow
ExplainDrift(deviceID, pointID string) (DriftExplanation, error)
GetSignalState(deviceID string) (SignalState, error)
FenceStateOf(deviceID string) (string, error)
Events(deviceID string) []FenceEvent
DistanceMeters(a, b GeoPoint) float64

需要落地的行为：
1. 设备档案：SetDeviceProfile 要求设备类型非空、最大速度为正、漂移阈值为正；非法返回 ErrInvalidProfile；判定时按设备类型取当前阈值的快照，后续改配置不回改已经记录的判定。
2. 点校验：ValidatePoint 要求点标识、设备标识非空且时刻为正；缺项返回 ErrInvalidPoint；设备类型没有档案返回 ErrProfileNotFound。
3. 首个点：没有任何前序有效点时按有效点接收，写入设备的围栏状态，但不产生进出事件。
4. 漂移判定：与上一有效点的平面距离除以时间差得到速度，严格超过设备类型最大速度即判漂移；时间不前进的点同样按漂移处理并写明原因。
5. 漂移不推进：漂移点不更新最后有效点、不改变围栏状态、不产生进出事件，只累加漂移计数并记入当前漂移窗口；漂移计数只增不减，供值班统计与复盘引用。
6. 漂移窗口：连续漂移归入同一窗口，记录起点、最新时刻与点数；遇到有效点关闭窗口，新一段漂移另开窗口。
7. 信号降级：连续漂移达到设备类型阈值时信号转降级，记下触发原因与时刻；降级期间仍按最后有效点判定新点是否漂移，但不推进围栏，最后有效点也不因降级而改变。
8. 降级静默：降级期间不产出任何进出事件，围栏状态停在降级前的值。
9. 恢复：降级后出现的有效点让信号回到正常，从最后有效点继续；恢复时只按该点与既有围栏状态比较一次，必要时补一条标注恢复的进出事件，但不补发降级期间缺失的每一条记录。
10. 手动暂停：SuspendEvaluation 把设备置为人工暂停并记原因，暂停期间所有点一律不判定、不计数、不产事件；ResumeEvaluation 从最后有效点恢复，对非降级信号返回 ErrSignalState。
11. 只读探测：DetectDrift 只回答是否漂移，不写计数、不改信号、不动窗口；CountDrift 返回累计漂移点数，ListDriftWindows 按发生顺序返回窗口副本。

硬约束有两类：一是漂移点绝不推进围栏状态，降级期间不产出事件，恢复从最后有效点继续且不补发；二是设备阈值按类型配置并在判定时取快照，同一段位移在不同设备类型下可以得出不同结论。第 9、10 条按上述口径处理，不得用清空漂移计数或重放降级期间的点来替代。

值班交接前，把这辆车的有效点、漂移窗口、围栏事件按时间轴画成一条线，逐点标注判定依据与所用阈值；`go test ./...` 的记录随后归档。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
