# 跑测记录 — batch56-go-app-calendar-10 / calendar_share_visibility

- 模块：`gsb/batch56-go-app-calendar-10`（包 `task`）
- 实现文件：`calendar_share_visibility.go`
- 用例目录：`tests/`（交付用例 `test_calendar_share_visibility_test.go` 15 个；补充规格用例 `spec_coverage_test.go` 10 个）
- 环境：Linux x86_64，Go `go1.23.4 linux/amd64`，gcc `/usr/bin/gcc`（支持 `-race`）
- 记录时间：2026-12-03（Asia/Shanghai）/ 2026-12-02 UTC

## 执行命令与结果

| 命令 | 结果 | 原始日志 |
| --- | --- | --- |
| `gofmt -l .` | 无输出（全部格式合规） | `records/go-static-checks.log` |
| `go build ./...` | `build OK` | `records/go-static-checks.log` |
| `go vet ./...` | `vet OK`（无告警） | `records/go-static-checks.log` |
| `go test ./... -count=1 -v` | **25/25 PASS**（15 交付 + 10 补充） | `records/go-test-verbose.log` |
| `go test ./... -count=1 -race` | `ok gsb/batch56-go-app-calendar-10/tests`，无数据竞争 | `records/go-test-race.log` |
| `go test ./tests/ -count=10 -race -run TestSpecConcurrent` | 并发用例连跑 10 轮全过 | `records/go-test-race-concurrency-x10.log` |
| `go test ./... -count=20` | 连跑 20 轮全过，无 flake | `records/go-test-count20.log` |
| `go clean -testcache && go test ./... -count=1 -shuffle=on`（连跑 2 次） | 清缓存 + 随机用例顺序均通过，无跨用例依赖 | 终端核验（未单独存日志） |

复现：在模块根目录（本目录）依次执行 `gofmt -l .`、`go vet ./...`、`go build ./...`、`go test ./... -count=1`、`go test ./... -count=1 -race`。

## 交付用例（`tests/test_calendar_share_visibility_test.go`）— 15/15 PASS

`TestCreateCalendarValidation`、`TestAddEventValidation`、`TestGrantShareValidation`、`TestCheckVisibilityNoGrantThenRevoked`、`TestBusyGranularityHidesTitleAndDetails`、`TestTitleGranularityShowsTitleOnly`、`TestDetailsGranularityShowsAllFields`、`TestNewGrantInvalidatesIssuedView`、`TestRevokeInvalidatesIssuedView`、`TestReissueAfterRevokeIsRejected`、`TestReissueAfterRegrantSucceeds`、`TestSubshareGranularityAmplificationRejected`、`TestSubshareRoleAmplificationRejected`、`TestSubshareRequiresActiveSourceGrant`、`TestGrantLimitPerCalendar`。

## 补充规格用例（`tests/spec_coverage_test.go`）— 10/10 PASS

| 用例 | 覆盖的题面行为 |
| --- | --- |
| `TestSpecExpireMirrorsRevoke` | 行为 7：过期立即失效、`ErrGrantExpired`/`DenialExpired`、过期后重签与 Reissue 被拒、重新授权后恢复 |
| `TestSpecMultiGrantWidestBinding` | 行为 10：双粒度并存取最宽、视图绑定选中记录版本；更窄新授权不影响宽视图；更强同粒度授权使旧视图失效 |
| `TestSpecSameTripleRegrantAdvancesVersion` | 行为 3/5：同三元组再授权版本号递增、旧视图版本失配失效、新视图绑定新版本 |
| `TestSpecExportSnapshotIsDetached` | 行为 11：查询结果为独立快照，篡改不污染守护状态；过期不影响已交付快照；新查询仍按最新版本校验 |
| `TestSpecViewNotFoundAndDenialCodes` | `ErrViewNotFound`、`no_grant`/`allowed` 解释码 |
| `TestSpecSubshareChainNarrowingAndSourceRecord` | 行为 8/9：跨转授链收窄、链上放大拒绝且错误记录 `source=partner`、来源授权必须生效 |
| `TestSpecGrantLimitIncludesSubshareRecords` | 行为 12 硬顶：64 条上限对直接授权与转授记录同时生效 |
| `TestSpecAuditThreePagesRegression` | 三页审计场景端到端回归（busy 不泄漏、撤销后多次刷新均失效、转授放大被拒） |
| `TestSpecConcurrentGrantQueryRace` | 行为 12：6 写者 + 8 读者 + 4 列表者并发，`-race` 干净；成功查询永不越过视图固定字段边界 |
| `TestSpecConcurrentRevokeIsolation` | 行为 6/12：并发撤销 bob 期间 carol 的稳定详情视图 1000 次查询全部正确，验证未撤销授权不受影响 |

## 静态检查

- `gofmt -l .` 无输出；新增/修改文件均已 `gofmt -w`。
- `go vet ./...` 无输出、退出码 0。
- `go build ./...` 退出码 0。
- `go test -race` 与 `-count=20` 均通过，并发路径无 data race。
