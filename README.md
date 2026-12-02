# batch56-go-app-geo-01 / geo_fence_hysteresis

模块路径：`gsb/batch56-go-app-geo-01`
包名：`task`
实现文件：`geo_fence_hysteresis.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-01` 导入实现）

## 题面

翻看夜班运行手册，周四这一页被值班同学用红笔圈了三处：一台冷链车在仓库边界来回挪了十米，围栏提醒一小时里进出十几次，司机以为设备坏了；另一台车刚驶入园区，系统先报了一次离开，事后翻证据点才发现进入的样本只有一条；还有一台车的行驶记录是离线补传的，补点把夜里已经翻转过的状态又翻回了白天。三条记录并排贴在白板上，问题不在定位精度，而在进出判定只看了单点。问题落在模块 `gsb/batch56-go-app-geo-01` 的文件 `geo_fence_hysteresis.go`，包名 `task`，核心类型 `GeoFenceHysteresisMachine`，负责围栏参数、双阈值滞回、证据窗口与翻转事件。

关键方法签名：
NewGeoFenceHysteresisMachine() *GeoFenceHysteresisMachine
RegisterFence(fenceID string, enterMargin, leaveMargin float64, minPoints int) (Fence, error)
SetHysteresis(fenceID string, enterMargin, leaveMargin float64, minPoints int) error
IngestPoint(deviceID, fenceID string, margin float64, at int64) (Presence, error)
EvaluateFence(deviceID, fenceID string) (Presence, error)
GetPresence(deviceID, fenceID string) (Presence, error)
ExplainWindow(deviceID, fenceID string) (EvidenceWindow, error)
GetEvidence(deviceID, fenceID string) []Point
ListTransitions(deviceID string) []Transition
ListPresences(deviceID string) []Presence
ResetPresence(deviceID, fenceID string) error
Snapshot() ([]byte, error) 与 Restore([]byte) error

需要落地的行为：
1. 点的余量为正表示在围栏内，为负表示在外，绝对值是到边界的距离；设备标识为空、时间戳非正、围栏未登记都要拒绝，未知围栏返回 ErrFenceNotFound。
2. 登记围栏要求进入余量、离开余量都为正、点数至少为一，否则 ErrInvalidHysteresis；重复登记返回 ErrFenceExists；参数调整走 SetHysteresis，未知围栏返回 ErrFenceNotFound。
3. 状态取值只有在外、在内与未知；设备在某围栏的第一条点被接受后状态确定为在外，此后同一设备同一围栏同一时刻只有一个状态。
4. 进入要同时满足两个条件：连续若干点的余量都达到进入余量，且条数达到点数门槛；只满足条数不满足余量的点不推进进入判定。
5. 离开同理：连续若干点在外且余量达到离开余量才翻转；任一条不满足就不翻转。
6. 只有翻转才产生事件，事件带序号、起止状态、发生时刻与证据窗口；窗口含点数、内外与中间点数、首末时刻和余量序列，翻转后窗口从下一个点重新累积。
7. 中间点只进证据窗口，不产生事件；EvaluateFence 在不下新点的情况下按当前窗口重判一次，结果与状态一致且不重复发事件。
8. 同一设备同一围栏重复投递完全相同的点只返回当前状态，不追加证据、不发事件；同一时刻携带不同余量返回 ErrPointConflict。
9. 时间戳早于该状态已接受的最新点返回 ErrPointOutOfOrder，状态、证据与事件都不变，离线补点不得把已翻转的状态翻回去。
10. GetEvidence 按到达顺序返回当前窗口的点；ExplainWindow 返回窗口摘要；ListTransitions 只列该设备的事件，序号全局递增。
11. ResetPresence 清空当前状态与窗口并回到未知，已产生的事件保留；ListPresences 列出该设备各围栏的当前状态。
12. 快照与恢复要保住围栏参数、各设备状态、候选计数、窗口点与事件序号；恢复后继续投点，翻转与事件序号同中断前衔接。

硬约束有两类。一是状态唯一与串行：同一设备同一围栏同一时刻只能有一个状态，翻转处理串行，重复点不得重复发事件。二是窗口与资源上限：每台设备每个围栏只在内存里保留一个当前窗口，窗口随翻转或重置清空，不随补点无限增长；快照恢复后窗口与候选计数必须和快照时刻一致。

验收只看本题：一次边界抖动的进出记录，要求一小时内进出事件不超过两次；一次离线补点的处理记录，标明被拒的时间戳与保留下来的状态。15 条用例必须跑过，测试不改、不跳过。交付时把双阈值和证据窗口如何配合讲清楚。

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
