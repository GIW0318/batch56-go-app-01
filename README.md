# batch56-go-app-payment-09

## 题面

值班交接本上记着两笔争议：一笔在主渠道超时后切到备渠道，主渠道隔了几分钟也回了成功，用户被扣两次；另一笔两个渠道同时扣款，系统却记成两笔独立支付，退款对象也选错。交接班还提到，有的单子在结果未知时就急着切换，旧尝试没关就发了新渠道，整条尝试链说不清先后。支付尝试链落在 gsb/batch56-go-app-payment-09 的 payment_channel_failover.go，类型 ChannelFailoverLedger，包名 task。

需要提供：NewChannelFailoverLedger(channels []Channel) (*ChannelFailoverLedger, error)、RankChannels(paymentID string) []Channel、BeginAttempt(paymentID, channelID string) (Attempt, error)、ClassifyRejection(r Rejection) (string, error)、BlockParallel(paymentID string) (bool, error)、FailoverOnce(paymentID, fromAttemptID, class string) (Attempt, error)、RecordOutcome(attemptID, outcome string, at int64) (Attempt, error)、ResolveWinner(paymentID string) (Winner, error)、AuditAttempts(paymentID string) []Attempt、PaymentState(paymentID string) (string, error)、Attempt(attemptID string) (Attempt, error)、ChannelHealth(channelID string) (int, error)。

行为与边界：
1. 渠道标识重复、健康分越界或费率为负时建台账失败；渠道按健康分降序、费率升序、标识字典序参与选路，排序不依赖渠道登记顺序。
2. 同一支付单同时只能有一个未关闭尝试；已有在途尝试时再发起新尝试报错，未知渠道不得发尝试，空支付单号同样拒绝。
3. 明确拒绝、结果未知与查询确认未受理分开分类；空拒绝码、未知渠道的分类请求报错，查询确认优先于超时，分类结果要能落回尝试链。
4. 只有明确失败或查询确认未受理才允许切换；结果未知与可重试失败一律拒绝切换，原尝试保持开放，不得先关旧再回头补证据。
5. 切换前必须关闭旧尝试，切换后按选路结果创建下一渠道的新尝试；关闭与新建在同一次提交内完成，中间不允许出现两条在途尝试。
6. 同一支付单最多切换一次，第二次切换报错；切换后的尝试仍占用该支付单的在途位置，不允许新旧渠道并行发送，也不允许同一渠道重复发。
7. 尝试结果分成功、失败与结果未知；结果未知保留在途，失败关闭尝试，成功记录成功时刻，成功时刻必须为正且同一尝试只记一次。
8. ResolveWinner 只按成功时刻最早者归属；两个渠道都成功时，晚到的一笔标记为重复支付，不改写已归属的尝试，也不改变已定的退款对象。
9. 主备两个渠道都明确拒绝时，支付单进入失败终态，不再接受新的尝试；终态不允许被后续迟到通知改写，尝试链仍完整可查。
10. 切换后主渠道的迟到成功通知一律进入重复支付流程，不得覆盖已归属的备渠道成功，也不得触发退款对象变更，重复支付单独记账。
11. 切换瞬间渠道健康分变化不影响本次已经选定的备渠道，下一次支付重新选路，已选定的尝试不因健康分回落而回退。
12. AuditAttempts 按尝试序号返回完整链条；PaymentState 区分在途、已成功与重复支付，未知支付单查询报错。

硬约束：切换判定、旧尝试关闭、新尝试创建与成功归属在同一把锁内完成，并发切换只能成功一次；未关闭旧尝试不得发送新尝试；双成功后归属只认最早成功时刻，另一笔只登记重复；尝试链只增不删，失败与关闭状态不可被后来的成功通知就地覆盖。

交付尝试链实现与一份切换前后状态对照，附上双成功裁决的归属记录和结果未知时保持开放的核对；go test ./... 的既有检查须全部通过，测试文件保持原样。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-payment-09`，包名 `task`，源文件 `payment_channel_failover.go`。
