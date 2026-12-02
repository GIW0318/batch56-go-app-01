# batch56-go-app-geo-03 / geo_offline_reorder

模块路径：`gsb/batch56-go-app-geo-03`
包名：`task`
实现文件：`geo_offline_reorder.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-03` 导入实现）

## 题面

时间线复盘会上，调度主管把司机老陈的补传路线投在墙上：离线两小时后补传的三十多个点位按到达顺序落库，路线在城南来回折返了四趟；补传中间缺了三个序号，系统没等补齐就处理，两个围栏的进出事件前后颠倒；同一序号重复上传的两条点又被各算了一次，停留时长直接翻倍。问题落在模块 `gsb/batch56-go-app-geo-03` 的文件 `geo_offline_reorder.go`，包名 `task`，核心类型 `GeoOfflineTrackReorderer`，负责离线点缓冲、按设备序号重排、缺口判定与推断段标记。

关键方法签名：
NewGeoOfflineTrackReorderer(window int64) *GeoOfflineTrackReorderer
SetGapWindow(window int64) error
BufferOffline(deviceID string, points []OfflinePoint) (BufferResult, error)
OrderBySequence(deviceID string) ([]OfflinePoint, error)
DetectGap(deviceID string) (GapInfo, error)
Interpolate(deviceID string, fromSeq, toSeq int64) ([]OfflinePoint, error)
MarkInferred(deviceID string, seq int64) (OfflinePoint, error)
FlushBuffer(deviceID string) (FlushResult, error)
GetTrack(deviceID string) (Track, error)
ExplainGap(deviceID string) (GapInfo, error)
Events(deviceID string) []GeoEvent
StaySeconds(deviceID string) int64

需要落地的行为：
1. 缓冲要求设备标识非空、每个点的序号为正；不合法返回 ErrInvalidPoint，合法点进入待处理缓冲，返回缓冲、重复与拒收计数。
2. 处理顺序只按设备本地序号，不看到达顺序；OrderBySequence 返回按序号升序排列的缓冲点。
3. 重复序号只保留首次到达的那条，后来者只登记为重复，不覆盖坐标与时间，也不重复参与统计。
4. 已处理序列的下一号与缓冲区最小待处理号之间出现空洞即为缺口，DetectGap 返回缺口起止、缺失数量与状态；缺失数量不超过窗口时状态为等待补齐。
5. FlushBuffer 从已处理序列的下一号开始按序推进，序号连续的点直接处理为实测点；遇到缺口且缺失数量不超过窗口时剩余点保持缓冲、计入挂起数量，不跳号处理。
6. 缺口在窗口内被后续补传点补齐后，再次 FlushBuffer 按序处理全部点，不生成推断点；补齐前的点不得越过缺口先落盘。
7. 缺失数量超过窗口时按已知两侧点线性插值生成中间点，插值点标记为推断，FlushBuffer 返回推断数量；推断点只补足序列，不产生围栏进出事件。
8. Interpolate 按起止序号与两侧已知点线性插值纬度、经度与时间，生成闭区间内的全部中间点并标记推断；找不到两侧依据返回 ErrGapNotFound。
9. MarkInferred 把指定已处理点标记为推断并归入推断段；点不存在返回 ErrPointNotFound；同一序号重复标记保持幂等。设备换机后本地序号从零重新开始，新旧设备序号不直接比较，按登记顺序分段拼接，换机后的低序号不判为重复或倒序。
10. GetTrack 返回按序号升序的已处理点与分段，分段按连续实测或连续推断切分，给出每段的起止序号与点数；未处理点不出现在行程中。
11. Events 只根据实测点计算围栏进出，推断段内部不产生进出事件；StaySeconds 按首末点时间差计算停留秒数，推断段的时间计入停留但不计入进出。
12. 同一设备的缓冲、缺口判定、插值与落盘串行执行，FlushBuffer 与 BufferOffline 并发时只能看到完整的旧序列或完整的新序列；SetGapWindow 非正返回 ErrInvalidWindow。ExplainGap 对已插值的缺口给出缺失数量与处理说明，未知设备返回 ErrGapNotFound；缺口在窗口内长期不补齐时，超过最长缓冲时长即按推断处理并丢弃仍缺失的占位，返回丢弃数量与说明。

硬约束有两类：一是处理顺序只认设备序号，缺口未补齐不得跳号处理，重复序号只保留首条；二是推断段只服务停留统计，不得生成任何进出事件。第 5、6、7、11 条按上述口径处理，不得用到达顺序或重复计数来替代。

复盘结论按点位序号列出每次进出的依据，并单独标出推断段覆盖的序号区间；`go test ./...` 的输出与分段表一并交付。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
