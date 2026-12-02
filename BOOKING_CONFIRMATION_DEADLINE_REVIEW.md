# 确认窗口、闭馆扣除与释放栅栏复核记录

## 计算口径

- 确认窗口按“开放时间”消耗：只有不处于闭馆区间的时间才计入窗口。
- 闭馆区间统一按左闭右开 `[Start, End)` 处理；创建时刻之前的部分裁掉，零长度区间忽略，倒置区间判为非法。
- 多段闭馆先按起点排序，再合并相交或相邻区间，避免重叠闭馆被重复扣除。
- 从创建时刻开始逐段消耗窗口：若下一段闭馆在剩余窗口耗尽前开始，先扣除此前开放时间，再跳过整段闭馆；若闭馆恰在截止时刻开始，不产生顺延。
- `ExtendByClosure` 保存累计区间并从原创建时刻重算，因此跨日、长闭馆、重复闭馆和重叠闭馆都按实际秒数累计，不按整天取整。

## 时间顺序复核

设 `NewDeadlineBoard(30)`，确认窗口为 1800 秒。

| 步骤 | 操作 | 重叠与扣减 | 结果 / 栅栏 |
|---|---|---|---|
| 1 | `CreatePending("r1", 1000, [{1500,1900}])` | 开放 `[1000,1500]` 消耗 500 秒；闭馆 `[1500,1900]` 跳过 400 秒；剩余 1300 秒 | 截止 `1900+1300=3200`；序号 1；`fence=0` |
| 2 | `SweepExpired(1800)` | 截止 3200 尚未到期；无状态变化 | 返回空；`fence=0` |
| 3 | `ExtendByClosure("r1", {3000,5000})` | 合并为 `[1500,1900]`、`[3000,5000]`；开放时间 500+1100=1600 秒，剩余 200 秒 | 截止 `5000+200=5200`；`fence=0` |
| 4 | `Confirm("r1", 5100)` | 5100 在截止 5200 之前 | `pending -> confirmed`；`fence=1` |
| 5 | `SweepExpired(6000)` | 已确认预约不受扫描影响 | 返回空；`fence=1` |
| 6 | `CreatePending("r2", 2500, nil)` | 无闭馆，2500+1800 | 截止 4300；序号 2；`fence=1` |
| 7 | `CreatePending("r3", 3500, nil)` | 无闭馆，3500+1800 | 截止 5300；序号 3；`fence=1` |
| 8 | `SweepExpired(4400)` | r2 的 4300 已到期，r3 的 5300 未到期 | 仅释放 `[r2]`；`fence=2` |
| 9 | `SweepExpired(4400)` 重复执行 | r2 已是 `released`，没有状态变化 | 返回空；`fence=2` |
| 10 | `RejectLateConfirm("r2", 4500)` | r2 为 `released`；同临界区写入 `rejected` 与首笔退款 | 状态 `rejected`；退款 1；`fence=3` |
| 11 | `RefundOnce("r2")` 重复执行 | 退款已存在，不再生成 | 返回 `false, nil`；退款仍为 1；`fence=3` |
| 12 | `CreatePending("r2", 5000, nil)` | 原标识已被拒绝且不可复用 | 返回 `ErrAlreadyDecided`；序号与栅栏均不变 |

闭馆期间的扫描不会释放仍处于开放窗口内的预约；同一时刻重复扫描返回空列表，不重复释放、不重复计数、不生成退款。

## 栅栏与并发裁决

- `Confirm`、`SweepExpired` 的实际释放、`RejectLateConfirm` 均在同一把互斥锁内完成状态读取、裁决和写入。
- `FenceVersion` 按成功状态提交推进：确认一次加一；扫描批次作为一次提交，只要本批至少释放一条就加一；迟到确认导致拒绝加一；无状态变化的扫描、创建、闭馆顺延、单纯退款不推进栅栏。
- 截止时刻恰好等于扫描时刻时，确认和扫描都能参与竞争，但锁决定先后：先确认则转为 `confirmed`，先扫描则转为 `released`；后到者看到终态并返回错误。
- 到期状态一旦提交为 `released`，之后的确认只返回 `ErrAlreadyDecided`；迟到确认只依据已提交状态裁决，不依据调用方墙钟，因此时钟回拨不会复活预约。
- 迟到拒绝与退款在同一提交点完成；`RefundOnce` 与拒绝并发时仍至多生成一笔退款。

## 本机验证

执行：

```bash
gofmt -w booking_confirmation_deadline.go tests/test_booking_confirmation_deadline_edge_test.go
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
```

结果：

```text
go vet ./...             PASS
go test ./...            ok  gsb/batch56-go-app-booking-05/tests
go test -race ./...      ok  gsb/batch56-go-app-booking-05/tests
```

测试包含原有 15 条用例及新增的跨日闭馆、重叠区间、截止边界、退款并发、时钟回拨与标识复用用例。
