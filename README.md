# batch56-go-app-geo-04 / geo_geometry_version_pin

模块路径：`gsb/batch56-go-app-geo-04`
包名：`task`
实现文件：`geo_geometry_version_pin.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-04` 导入实现）

## 题面

上周的围栏变更上线后，物流组把一周的进出报表重跑了一遍，发现上周三之前的历史归属全变了：同一批点位在旧报表里算在园区内，新报表却全判成界外，客服按新结果给客户退了三笔费用。更麻烦的是版本切换那一刻的判定说不清用了哪一版几何，运维把围栏删除重建后，旧判定记录直接查不到。问题落在模块 `gsb/batch56-go-app-geo-04` 的文件 `geo_geometry_version_pin.go`，包名 `task`，核心类型 `GeoGeometryVersionPin`，负责几何版本、生效时刻、判定钉住与历史重放。

关键方法签名：
NewGeoGeometryVersionPin() *GeoGeometryVersionPin
PublishGeometry(fenceID, versionID string, shape Polygon) (GeometryVersion, error)
PinVersion(fenceID, versionID string, effectiveAt time.Time) (GeometryVersion, error)
ActiveVersion(fenceID string, at time.Time) (string, error)
EvaluateAt(fenceID string, point Point, at time.Time) (Verdict, error)
GetPinnedVerdict(recordID string) (Verdict, bool)
ReplayHistorical(fenceID, recordID string, replayAt time.Time) (Verdict, error)
ListVersions(fenceID string) []GeometryVersion
RetireVersion(fenceID, versionID string) error
ExplainVersion(fenceID, versionID string) VersionExplanation
VersionPinCount(fenceID, versionID string) int
RecordCount(fenceID string) int

需要落地的行为：
1. 发布几何要求围栏与版本标识非空，否则返回 ErrInvalidVersion；顶点少于三个返回 ErrInvalidShape；同一围栏重复版本标识返回 ErrVersionExists。
2. 发布时对几何做快照，调用方之后再改传入切片不得影响已发布内容；版本一旦绑定生效时刻，几何本身不可再变。
3. 草稿版本经 PinVersion 绑定生效时刻后转已发布；生效时刻必须严格晚于同围栏已发布的最近版本，否则返回 ErrEffectiveOrder，该版本保持草稿。
4. 新版本生效时，原最近版本转已替代并记录 SupersededBy；已替代版本仍按时间区间服务历史求值，不因被替代而消失。
5. 求值按判定时刻选版本：取生效时刻不晚于该时刻的最近版本；该时刻早于首个版本生效时刻返回 ErrNoActiveVersion，围栏不存在返回 ErrFenceNotFound。
6. 每个判定必须记录实际使用的版本号；GetPinnedVerdict 按记录号返回点位、版本号、内外结论与原始判定时刻，未找到返回 false。
7. 版本切换有明确生效边界：切换时刻之前到达的点永远用旧版本，切换之后到达的点用新版本，两条结论分别钉在各自版本上。
8. 重放只对显式请求执行：ReplayHistorical 按记录的原判定时刻选版本，而不是按重放时刻，重放后的版本号必须与原判定一致。
9. 重放请求跨越版本切换点时，一次重放仍只用一个版本，即原点时刻生效的那一版；不得把一次重放拆成多段各用不同版本。
10. 点在版本生效时刻同一毫秒到达时，归属按该时刻生效的版本一边倒，不允许同一毫秒既算旧版又算新版，也不允许随机选版。
11. 退役版本只读：RetireVersion 只能作用于非当前版本，退役最近版本返回 ErrVersionActive；退役后仍可用历史时刻求值，但不得再作为新判定或新绑定使用，历史判定记录继续可查。

硬约束有两类：一是几何版本不可变、判定必须钉住版本号，任何求值都要能回答“当时用的是哪一版”；二是版本选择只看判定时刻，重放不得按重放时刻改版本。第 7、8、10 条按上述口径处理，不得用“始终用最新版本”或“重放时重算最新版”替代。

交回源码时附一张版本对账表，把一周内三段时间的判定记录按版本号分组，列清原始时刻、重放时刻、结论与所用版本号，`go test ./...` 输出贴在表后。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
