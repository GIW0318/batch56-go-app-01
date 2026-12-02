# 并发预约自查记录

- 时间：2026-12-03 03:39 CST（Asia/Shanghai）
- 环境：`go version go1.23.4 linux/amd64`，Go race detector
- 实现：`calendar_freebusy_arbiter.go`
- 自查程序：`selfcheck/main.go`（`-mode=concurrency`）
- 日志：`artifacts/selfcheck-logs/selfcheck-concurrency.log`
- 官方用例重复竞态日志：`artifacts/selfcheck-logs/official-concurrency-race-count50.log`

## 执行命令

```bash
go run -race ./selfcheck -mode=concurrency
go test -race ./tests \
  -run '^TestConcurrentReserveKeepsWatermarkConsistent$' \
  -count=50 -v
```

## 自查场景

1. 预置 `detail-viewer=detail`、`busy-viewer=busy_only` 两个可见粒度。
2. 16 个 worker，每个创建并确认 8 个事件，共 128 个唯一事件编号；事件区间按序号放在互不重叠的 `[sequence*1000, sequence*1000+100)`。
3. 阶段一等待全部“预约 + 确认”完成，检查水位为 `256 = 2 × 128`，详细和仅忙闲查询都返回 128 个块。
4. 启动 4 个 reader 并发读取当前水位；reader 遇到 `ErrWatermarkStale`/`ErrWatermarkAhead` 时重试，其余错误立即失败，并校验状态、字段裁剪和 `Start/End/EventID` 排序。
5. 阶段二由 16 个 release worker 释放全部 128 个事件；等待 reader 退出后做最终断言。
6. 最终检查成功变更计数、水位、空忙闲结果以及旧/新水位错误。

## 实际输出

```text
[concurrency] workers=16 events=128 lifecycle-mutations=384 readers=4
[concurrency] phase-one wm=256 blocks=128; final wm=384 active-blocks=0
[concurrency] PASS: mixed reserve/confirm/release, exact watermark count, sorted views, no partial query state
SELFCHECK ALL PASS
```

官方 `TestConcurrentReserveKeepsWatermarkConsistent` 在 `-race -count=50` 下重复 50 次均通过，日志结尾为：

```text
--- PASS: TestConcurrentReserveKeepsWatermarkConsistent (0.00s)
PASS
ok  	gsb/batch56-go-app-calendar-03/tests	1.025s
```

## 结论

- 128 个事件经历预约、确认、释放共 384 次成功变更后，`Watermark` 与程序内成功计数均为 `384`。
- 并发 reader 未观察到非法状态、字段泄漏或乱序块；race detector 未报告数据竞争。
- 所有状态变更在同一互斥临界区内提交事件状态和水位，查询在同一锁内构造完整结果，满足“查询只能看到完整一致状态”。
