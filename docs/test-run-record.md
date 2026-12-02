# 跑测记录：batch56-go-app-geo-10 / geo_fence_version_rollover

- 时间：2026-12-03 05:02 (Asia/Shanghai)
- 环境：`go version go1.23.4 linux/amd64`
- 模块：`gsb/batch56-go-app-geo-10`（`go.mod` 无第三方依赖）
- 基线提交：`6722c589e67b5e5fee00541c2d149c83d7cdd38a`
- 用例文件 `tests/test_geo_fence_version_rollover_test.go` 未改动：
  sha256 `459eae288563d57248cc646a0fb9ff3316f24515c1a6a06b64c9fc3a9c457be2`，`git diff HEAD -- tests/` 为空。
- 完整原始日志：`docs/run-checks.log`；一键复跑：`bash scripts/run_checks.sh`。

## 1. 规定命令结果

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 通过，无输出 |
| `go vet ./...` | 通过，无输出 |
| `gofmt -l .` | 无输出（格式合规） |
| `go test ./... -count=1` | `ok gsb/batch56-go-app-geo-10/tests` |
| `go test ./... -count=1 -v` | 15/15 PASS |
| `go test ./... -count=3 -race` | `ok .../tests`（3 轮 + 竞态检测） |
| `go run -race ./cmd/verify-scenario` | PASS，退出码 0 |

## 2. 既有 15 条用例（原样文件，逐条通过）

```text
--- PASS: TestCreateVersionStartsDraftAndRejectsDuplicate
--- PASS: TestActivateVersionRetiresPreviousActive
--- PASS: TestRetireVersionOnlyFromActive
--- PASS: TestIngestPointSelectsVersionByDeviceTime
--- PASS: TestExplainAttributionReportsVersionForDeviceTime
--- PASS: TestIngestPointRejectsInvalidPoint
--- PASS: TestIngestPointDuplicateTripleIsIdempotent
--- PASS: TestConcurrentIngestSameTripleCreatesOneEvent
--- PASS: TestCrossVersionPresenceSplitIntoSegments
--- PASS: TestBackfillPointsSortsByDeviceTime
--- PASS: TestBackfillDuplicatesDoNotDoubleCount
--- PASS: TestBackfillOutOfWindowOnlyRecordsEvidence
--- PASS: TestOverlappingFencesProduceSinglePrimaryEvent
--- PASS: TestSnapshotRestorePreservesRolloverState
--- PASS: TestEvaluateCrossingFiltersAndSortsEvents
PASS
ok  gsb/batch56-go-app-geo-10/tests
```

`TestConcurrentIngestSameTripleCreatesOneEvent` 在 `-race` 下同样通过（8 goroutine 屏障并发同一三元组，`EventCount()==1`）。

## 3. 第二件判定标准：乱序补传两遍 + 八路并发

核验程序 `cmd/verify-scenario/main.go` 构造覆盖四类事故的同一批 8 个点位（超窗证据 1 个、重叠围栏同刻 2 候选、跨版本拆段、批次内重复三元组），分别用两个不同乱序种子在两个独立台账上执行 `BackfillPoints`，随后各起 8 个 goroutine 并发 `IngestPoint` 同一时刻的重叠点位；另在同一台账上换种子二次补传同一批，并做快照/恢复与逐字节比对。

两次独立运行输出完全一致：

```text
round A: EventCount=5 backfillCreated=5 duplicates=3 outOfWindow=1 concurrentDuplicateReports=8
round B: EventCount=5 backfillCreated=5 duplicates=3 outOfWindow=1 concurrentDuplicateReports=8
```

统一后的事件台账（落账顺序，两次运行逐行相同）：

```text
  t=2000 fence=fence-main  version=vm-old dir=enter    seg=1 kind=primary state=confirmed
  t=2000 fence=fence-ovl  version=vo-low dir=enter    seg=1 kind=bypass  state=bypassed
  t=6000 fence=fence-main  version=vm-new dir=segment  seg=2 kind=primary state=confirmed
  t=8000 fence=fence-main  version=vm-new dir=exit     seg=2 kind=primary state=confirmed
  t=8000 fence=fence-ovl  version=vo-low dir=exit     seg=1 kind=bypass  state=bypassed
```

主事件归属（两次运行完全一致，3 条）：

```text
PRIMARY t=2000 fence=fence-main version=vm-old dir=enter   seg=1
PRIMARY t=6000 fence=fence-main version=vm-new dir=segment seg=2
PRIMARY t=8000 fence=fence-main version=vm-new dir=exit    seg=2
```

旁路记录（2 条，保留在台账并计入 `EventCount`）：

```text
BYPASS  t=2000 fence=fence-ovl version=vo-low dir=enter seg=1
BYPASS  t=8000 fence=fence-ovl version=vo-low dir=exit  seg=1
```

核验程序同时断言并通过：

- 排序时刻 `Sorted == [1500 2000 2000 3000 6000 6000 7000 8000]`，与到达顺序无关；
- 同批点位换一种乱序在同一台账二次 `BackfillPoints`：`Created==0`、`EventCount` 保持 5、事件明细与主事件归属不变（重复补点零增长）；
- 八路并发重复上报 8 次全部返回 `Duplicate=true`，台账仍为 5 条；
- `Snapshot -> Restore -> Snapshot` 两次导出逐字节相同，恢复后事件签名与主事件归属一致；`Restore([]byte("{not-a-snapshot"))` 返回 `ErrInvalidSnapshot`。

开发期临时探针另覆盖 30 种随机乱序等价性、同优先级围栏编号排序、`ExplainAttribution` 归属段重建、版本状态错误路径、并发 Ingest+Snapshot 竞态（`-race`）；探针验证后已删除，仓库仅保留题目原测试文件。

## 4. 交付物

- 实现：`geo_fence_version_rollover.go`（13 个入口与既有导出类型/常量/错误原样保留）。
- 口径说明：`docs/attribution-policy.md`（版本选择、拆段时点、超窗证据边界）。
- 一致性核验：`cmd/verify-scenario/main.go`。
- 一键门禁：`scripts/run_checks.sh`；原始日志：`docs/run-checks.log`。
