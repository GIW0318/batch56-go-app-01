# 跑测记录：batch56-go-app-catalog-10

## 环境
- 时间：2026-12-03 01:44 CST（Asia/Shanghai）
- Go：`go version go1.23.4 linux/amd64`（`/usr/local/go`），race 依赖的 gcc 为 `/usr/bin/gcc`
- 模块：`gsb/batch56-go-app-catalog-10`（`go.mod` 声明 `go 1.23`，仅标准库依赖）
- 基线提交：`300f3fd66b602f5c268aee64419d4fa5e8d3b48e`
- 测试文件：`tests/test_catalog_generation_repush_test.go`，15 条用例；本次未修改、未跳过（`git diff -- tests/` 为空，md5 `5c39a1d3a8c7747c9767ad9d2fb9e5e7`）

## 修复前基线
实现文件中 `NewCatalogRepusher` 返回 `nil`，`go test ./...` 下 15 条用例全部失败，首条报错为：
```
test_catalog_generation_repush_test.go:89: NewCatalogRepusher([web]) returned nil
```

## 验收命令与结果

### 1. 格式与静态检查
```bash
gofmt -w catalog_generation_repush.go cmd/concurrent_rollback_check/main.go
gofmt -l .          # 无输出
go vet ./...        # 无输出
go build ./...      # 成功
```
复验（最终状态）：`gofmt -l .` 无输出；`go vet ./...` 输出 `vet: clean`；`go build ./...` 通过。

### 2. 规定验收：`go test ./...`
命令：`go test ./... -count=1`
```
?   	gsb/batch56-go-app-catalog-10	[no test files]
?   	gsb/batch56-go-app-catalog-10/cmd/concurrent_rollback_check	[no test files]
ok  	gsb/batch56-go-app-catalog-10/tests	0.002s
```
原始日志：`docs/records/final-go-test.log`、`docs/records/go-test-count1.log`。

### 3. 15 条用例逐条结果
命令：`go test ./... -count=1 -v`（完整日志 `docs/records/go-test-verbose.log`）
```
=== RUN   TestCreateGenerationRejectsDuplicateSKU
--- PASS: TestCreateGenerationRejectsDuplicateSKU (0.00s)
=== RUN   TestCreateGenerationRejectsEmptySKUAndItems
--- PASS: TestCreateGenerationRejectsEmptySKUAndItems (0.00s)
=== RUN   TestGenerationsAreImmutable
--- PASS: TestGenerationsAreImmutable (0.00s)
=== RUN   TestDiffPlansDeleteChangeAddInOrder
--- PASS: TestDiffPlansDeleteChangeAddInOrder (0.00s)
=== RUN   TestRepushLookupsRejectUnknownTargetAndChannel
--- PASS: TestRepushLookupsRejectUnknownTargetAndChannel (0.00s)
=== RUN   TestPushRejectsChangesOutOfPlanOrder
--- PASS: TestPushRejectsChangesOutOfPlanOrder (0.00s)
=== RUN   TestHalfAppliedRepushBlocksNewGenerations
--- PASS: TestHalfAppliedRepushBlocksNewGenerations (0.00s)
=== RUN   TestPushAdvancesEachChannelCursorIndependently
--- PASS: TestPushAdvancesEachChannelCursorIndependently (0.00s)
=== RUN   TestAckRejectsRegressionAndAhead
--- PASS: TestAckRejectsRegressionAndAhead (0.00s)
=== RUN   TestCompleteRequiresEveryChannel
--- PASS: TestCompleteRequiresEveryChannel (0.00s)
=== RUN   TestCompleteSwitchesVisiblePointer
--- PASS: TestCompleteSwitchesVisiblePointer (0.00s)
=== RUN   TestRollbackKeepsTheNewerGenerationQueryable
--- PASS: TestRollbackKeepsTheNewerGenerationQueryable (0.00s)
=== RUN   TestAbortKeepsVisiblePointerAndAllowsPublish
--- PASS: TestAbortKeepsVisiblePointerAndAllowsPublish (0.00s)
=== RUN   TestConcurrentStartRepushHasSingleWinner
--- PASS: TestConcurrentStartRepushHasSingleWinner (0.00s)
=== RUN   TestRollForwardAfterRollback
--- PASS: TestRollForwardAfterRollback (0.00s)
PASS
ok  	gsb/batch56-go-app-catalog-10/tests	0.003s
```
合计 15/15 PASS，无 SKIP。

### 4. 竞态与重复稳定性
```bash
go test ./... -count=1 -race
# ?  	gsb/batch56-go-app-catalog-10	[no test files]
# ok  	gsb/batch56-go-app-catalog-10/tests	1.012s
go test ./tests/ -count=10
# ok  	gsb/batch56-go-app-catalog-10/tests	0.007s
```
原始日志：`docs/records/go-test-race.log`、`docs/records/go-test-count10.log`。

### 5. 八路并发回滚验收程序
程序：`cmd/concurrent_rollback_check/main.go`（注册 `web/app/mobile/kiosk` 四渠道；先发布代际 1 `{A,B}`、代际 2 `{B,C}`，再由 8 个 goroutine 同时 `StartRepush(1)`）。

命令：`go run ./cmd/concurrent_rollback_check`（原始日志 `docs/records/concurrent-check.log`）
```
burst: workers=8 winners=1 pending=7 unexpected=0 taskCount=1 visible=2
winner task: id=1 from=2 to=1 status=pushing
cursor web     pushed=0 acked=0 total=3
cursor app     pushed=0 acked=0 total=3
cursor mobile  pushed=0 acked=0 total=3
cursor kiosk   pushed=0 acked=0 total=3
gate check: second StartRepush while half-applied -> ErrRepushPending
abort check: task status=aborted, visible stays 2
RESULT: PASS - eight concurrent starts established exactly one task
```
- `go run -race ./cmd/concurrent_rollback_check` 同样输出 `RESULT: PASS`，无 data race（日志 `docs/records/concurrent-check-race.log`）。
- 连续运行 5 次，每次均为 `winners=1 pending=7 taskCount=1` 且 `RESULT: PASS`（日志 `docs/records/concurrent-check-runs.log`），无抖动。

## 交付物清单
- `catalog_generation_repush.go`：`CatalogGenerationRepusher` 完整实现（不可变代际、有序差异计划、逐渠道推送/确认游标、任务闸门与完成/中止状态机、互斥并发保护）。
- `cmd/concurrent_rollback_check/main.go`：八路并发单赢家验收程序（可 `go run` 复现）。
- `docs/rollback-cursor.md`：一页回滚与游标说明。
- `docs/test-run-record.md`：本跑测记录。
- `docs/records/`：上述命令的原始输出日志。
- 测试文件 `tests/test_catalog_generation_repush_test.go` 保持原样，未改动、未跳过。
