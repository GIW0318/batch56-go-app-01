# 交付说明 — batch56-go-app-calendar-10

针对安全审计三页报告（仅忙闲越权读正文、撤销后刷新仍可见、转授粒度放大），在授权、视图、转授三处统一收口到 `CalendarShareVisibilityGuard`。

## 交付物

- 源码：`calendar_share_visibility.go`（包 `task`，模块 `gsb/batch56-go-app-calendar-10`）。
- 跑测记录：`records/test-report.md`（汇总）+ `records/go-test-verbose.log`、`records/go-test-race.log`、`records/go-test-race-concurrency-x10.log`、`records/go-test-count20.log`、`records/go-static-checks.log`（原始输出）。
- 字段对照一页纸：`docs/visibility-field-matrix.md`（粒度×字段裁剪、角色/粒度等级与转授收窄判定、版本失效时序、错误码）。
- 补充规格用例：`tests/spec_coverage_test.go`（10 个，覆盖过期、多授权取最宽、同三元组版本推进、导出快照、转授链、上限含转授、并发 race 与撤销隔离）；原有 15 个用例未改动。

## 验证结果

- `gofmt -l .` 无输出；`go vet ./...` 通过；`go build ./...` 通过。
- `go test ./... -count=1 -v`：25/25 PASS（原 15 + 新增 10）。
- `go test ./... -count=1 -race`：通过，无 data race；并发用例 `-count=10 -race` 与全量 `-count=20` 均稳定通过。

## 核心设计

- 授权为追加式记录：每次 `GrantShare`/成功 `RegrantSubshare` 生成唯一 `GrantID` 与日历修订版本 `Version`；同一三元组再授权版本递增；同一被授权人可并存多条不同角色/粒度生效授权。
- 视图签发时绑定选中的最宽授权 `GrantID+Version`，`Fields` 按 `busy < title < details` 固定拷贝；查询只按视图固定字段投影，并校验绑定 grant 仍 active、版本一致且仍是当前选中最宽版本，否则 `ErrViewInvalidated`。
- 撤销/过期立即把该 grantee 全部 active 授权置终态并级联失效视图；刷新（重复 Query）只能拿同一版本或直接失效；重签/Reissue 在无生效授权时分别返回 `ErrGrantRevoked`/`ErrGrantExpired`/`ErrNoGrant`。
- 转授以来源最宽生效授权为上限，粒度秩与角色秩均不得超过来源，超出返回包裹 `ErrSubshareAmplified` 的错误并记录来源；来源缺失/撤销/过期分别返回 `ErrNoGrant`/`ErrGrantRevoked`/`ErrGrantExpired`。
- 单日历授权记录硬顶 `MaxGrantsPerCalendar=64`（含转授与历史记录）；单一互斥锁串行化全部状态与查询，保证并发下只观察到变更前或变更后的完整授权；查询结果为分离快照，已开始的导出不因过期中断，新查询一律按最新版本判定。

复现命令：

```bash
cd /home/cat/feedback/uid65558   # 模块根目录
gofmt -l .
go vet ./...
go build ./...
go test ./... -count=1 -v
go test ./... -count=1 -race
```
