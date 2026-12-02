# batch56-go-app-geo-02 / geo_fence_ownership

模块路径：`gsb/batch56-go-app-geo-02`
包名：`task`
实现文件：`geo_fence_ownership.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-02` 导入实现）

## 题面

运营周会上，区域负责人把一张点位清单投到屏幕上：同一个点位同时落进三个围栏，区域统计把它在三个片区各算了一次，日报的到访量直接翻了三倍；另一个点位所在围栏上周已经停用，新上报的位置却还在往里挂。值班同学翻出裁决记录，发现同层级、同优先级的两个围栏谁当归属全看当天服务启动顺序，第二天重跑结果又变了。问题落在模块 `gsb/batch56-go-app-geo-02` 的文件 `geo_fence_ownership.go`，包名 `task`，核心类型 `GeoFenceOwnershipArbiter`，负责围栏登记、点位归类、唯一归属裁决、重叠关联与停用恢复。

关键方法签名：
NewGeoFenceOwnershipArbiter() *GeoFenceOwnershipArbiter
RegisterFence(fenceID string, level, priority int, minX, minY, maxX, maxY float64) (Fence, error)
ClassifyPoint(pointID string, x, y float64) ([]string, error)
ResolveOwner(pointID string, x, y float64) (Ownership, error)
ExplainOwner(pointID string) (OwnershipExplanation, error)
QueryOwnership(pointID string) (Ownership, bool)
ListOverlaps(fenceID string) []string
DeactivateFence(fenceID string) (Fence, error)
ReinstateFence(fenceID string) (Fence, error)
OwnershipCount(fenceID string) int
ListOwned(fenceID string) []string
FenceAt(fenceID string) (Fence, bool)

需要落地的行为：
1. 登记围栏要求标识非空、层级与优先级非负、矩形上界严格大于下界，违反返回 ErrInvalidFence；重复标识返回 ErrFenceExists；创建序号按登记先后递增。
2. ClassifyPoint 只列出当前启用且包含该点的围栏，按裁决优先级排序：层级深的在前，同层优先级高的在前，同层同优先级创建序号小的在前；没有命中时返回空列表。
3. ResolveOwner 在同一份候选里选出唯一归属，层级最深优先，其次优先级最高，最后创建最早；没有任何启用围栏覆盖时返回 ErrNoFenceOwner。
4. 归属结果记录主围栏、被排除的关联围栏、裁决层级、优先级与裁决原因；关联围栏按同一裁决优先级排列；只有主围栏计入区域统计，关联围栏只作记录。
5. 多个候选时，裁决原因取实际分出胜负的那一级：层级不同记 level，层级相同优先级不同记 priority，前两项都相同记 sequence，只有一个候选记 single；同层同优先级先登记的稳定胜出，重复解析同一份候选得到同一结果。
6. ExplainOwner 与 QueryOwnership 读取已裁决归属；未裁决的点返回 ErrPointNotFound 或 false；同一标识重复解析返回首次裁决，不因坐标微调改写历史。
7. ListOverlaps 按矩形相交列出与该围栏有几何重叠的其他围栏，按创建序号排序，不含自身；统计口径不因重叠而重复计数。
8. 停用围栏后不再产生新归属，历史归属记录保留并可查，记录标记为已归档；重复停用返回 ErrFenceInactive，未知围栏返回 ErrFenceNotFound。
9. 重新启用只影响其后新解析的点：启用后新点可再次归属该围栏，重复启用返回 ErrFenceActive。
10. OwnershipCount 与 ListOwned 只统计以该围栏为主归属的点位，关联围栏的计数始终为零；列表按点位标识升序。
11. 并发解析同一点位时只能落一份归属，多路结果一致；登记、停用、启用与解析共享同一份围栏视图，读取方看不到半更新的围栏表。

硬约束有三类：一个点只有一个归属围栏，裁决顺序固定且同一输入可复算，停用围栏不接新点。第 3、5、8 条按上述口径处理，不得用随机挑选或按遍历顺序覆盖来替代。

三点位、三围栏的裁决过程整理成对照表，逐行写明层级、优先级、创建序号与最终归属，并注明哪个围栏只是关联记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
