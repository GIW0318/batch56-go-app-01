# batch56-go-app-booking-04

## 题面

月末账单复核时，财务把同一笔取消的两份账并排摊开：客服视图按受理那一刻的档位收了两成违约金，财务视图按处理完成时刻落进了全额档，边界前后只差一分钟的两笔取消也因此各算一档；另一笔十间夜的团队预约只退了四间夜，违约金仍按整单十间夜计算，客户拿着两张金额相差一倍的账单来投诉。运营翻出确认记录，发现价格在确认之后调过一次，两套算法一套用确认价、一套用当前价，谁也说不清哪份才对。问题落在模块 gsb/batch56-go-app-booking-04 的 booking_cancel_penalty_window.go，类型 CancelPenaltyWindow，需要把取消定档、容量释放与违约金结算重新对齐。

接口：NewWindowBook() *CancelPenaltyWindow；AddWindow(id string, startAt int64, pricePerUnit int64, units int) error；ClassifyWindow(bookingID string, acceptedAt int64) (string, error)；SubmitCancellation(bookingID string, units int, acceptedAt int64) (Cancellation, error)；ReleaseUnits(cancelID string) (int, error)；ComputePenalty(cancelID string) (int64, error)；SettlePenalty(cancelID string) error；RetryPending() (int, error)；History() []Cancellation；Snapshot() ([]byte, error)；Restore([]byte) error。

1. 取消档位只看受理时刻与资源开始时刻的差值：差值达到 72 小时免收，24 到 72 小时收两成，2 到 24 小时收五成，不足 2 小时全额；差值恰好等于 72、24、2 小时时归入较宽的一档，也就是较轻的那一档。
2. 受理时刻已经晚于资源开始时刻的取消，一律按全额档处理，不再回看更早记录。
3. 受理时资源尚未开始、处理完成时资源已经开始的迟到取消，仍按受理时刻定档，不按处理完成时刻改判，也不因处理排队时间长短而升降档。
4. 部分取消按实际释放的容量单位重算违约金，不得按整单确认量计算；释放多少单位就按多少单位计价。
5. 违约金一律使用确认时写入的快照单价，之后调价只影响新确认的预约，不影响已受理取消的计价。
6. 部分取消释放后，未取消部分的确认快照、单价与余量口径保持不变，不得随释放动作回写或重算。
7. 取消单按受理、定档、释放、计费四步推进；释放未完成时计费必须拒绝，不能先出账再补释放。
8. 释放与计费解耦：计费环节失败不回滚已经释放的容量，只把取消单标成待重试，等结算通道恢复后补账。
9. 待重试结算的重试是幂等的，成功一次后再触发不会重复入账；释放同样幂等，重复释放返回首次释放的单位数，不重复增加余量。
10. 窗口与取消历史按受理顺序可查，多笔部分取消各自留痕，不合并、不覆盖。
11. 快照往返后窗口余量、取消状态、已释放单位与违约金保持一致，恢复后未结算的取消仍停在原来的待结算或待重试状态。
12. 确认量为零或负、单价为零或负的窗口不得建立；取消单位超过剩余确认量时拒绝受理。

容量释放以确认余量为账本，释放动作只减少可取消余量；释放成功后即使计费失败，余量也不再回涨，结算重试只补计费，不重做释放。

硬约束：同一取消的重复释放与重复结算只能各生效一次，重试不得叠加；释放与结算各自幂等，任何路径都不能释放超过确认量的单位；快照恢复后未结算取消保持原状态，不得凭空完成，也不得把已释放容量重新记回。

验收口径：改完 booking_cancel_penalty_window.go 后在模块根目录跑 go test ./...，15 条用例全部通过，测试与断言保持原样、不跳过；另写明三档边界与释放、计费失败的先后顺序。

## 运行

模块路径 `gsb/batch56-go-app-booking-04`，包名 `task`。在模块根目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_booking_cancel_penalty_window_test.go`。
