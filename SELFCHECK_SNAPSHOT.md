# 快照恢复自查记录

- 时间：2026-12-03 03:39 CST（Asia/Shanghai）
- 环境：`go version go1.23.4 linux/amd64`，Go race detector
- 实现：`calendar_freebusy_arbiter.go` 的 `SnapshotBusy` / `RestoreBusy`
- 自查程序：`selfcheck/main.go`（`-mode=snapshot`）
- 日志：`artifacts/selfcheck-logs/selfcheck-snapshot.log`
- 官方用例重复竞态日志：`artifacts/selfcheck-logs/official-snapshot-race-count50.log`

## 执行命令

```bash
go run -race ./selfcheck -mode=snapshot
go test -race ./tests \
  -run '^TestSnapshotRestoreRoundTrip$' \
  -count=50 -v
```

## 自查场景

1. 为 `alice` 设置 `detail` 粒度，写入 3 个事件：
   - `e-1000`：`[600,660)`，标题“10:00 产品排期评审”，参会人 `alice,bob`，暂定。
   - `e-1140`：`[700,760)`，详细信息，预约后确认。
   - `e-cross-day`：`[1430,1500)`，跨日事件，暂定。
2. 在水位 `4` 捕获详细查询和默认仅忙闲查询；连续两次快照字节一致，并记录 SHA-256。
3. 快照后执行三次成功变更：释放 `e-1000`、新增 `e-after-snapshot [900,960)`、确认 `e-cross-day`，水位从 `4` 到 `7`。
4. 用损坏 JSON 调用 `RestoreBusy`，确认返回 `ErrInvalidArgument` 且水位仍为 `7`，失败恢复不破坏当前状态。
5. 恢复原始快照，断言水位回到 `4`，且恢复后的详细/仅忙闲查询分别与快照前捕获结果 `reflect.DeepEqual`。
6. 验证恢复后水位 `5` 返回 `ErrWatermarkAhead`；按日和边缘区间验证跨日半开语义；用 `ExplainBlock` 核对恢复后的完整事件。

## 实际输出

```text
[snapshot] snapshot-bytes=464 sha256=d97a48b34aeeef443e63db1a21795fff6af2e6cb14ef45d30d046c4b382c7fc1
[snapshot] watermark before=4; post-mutation=7; restored=4
[snapshot] restored full-range detail blocks=3; day1=3 day2=1
[snapshot] PASS: deterministic snapshot, atomic restore, DeepEqual query, half-open cross-day edges
SELFCHECK ALL PASS
```

官方 `TestSnapshotRestoreRoundTrip` 在 `-race -count=50` 下重复 50 次均通过，日志结尾为：

```text
--- PASS: TestSnapshotRestoreRoundTrip (0.00s)
PASS
ok  	gsb/batch56-go-app-calendar-03/tests	1.023s
```

## 结论

- 快照包含全部事件记录与水位；同一状态连续快照字节一致。
- 损坏快照被整单拒绝，不会部分覆盖日历。
- 有效恢复后水位回到快照值，同一水位的详细和仅忙闲查询均与快照时刻深度相等。
- 跨日事件在 `[0,1440)` 返回 3 块、在 `[1440,2880)` 只返回跨日块；事件起点位于查询上界 `1430` 时按半开区间排除。
- race detector 未报告数据竞争，官方快照用例重复 50 次通过。
