# batch56-go-app-payment-01 / payment_callback_ledger

模块路径：`gsb/batch56-go-app-payment-01`
包名：`task`
实现文件：`payment_callback_ledger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-01` 导入实现）

## 题面

月末对账时，财务在一笔渠道交易上停住了：内部流水记了两次入账，两条回执各有自己的编号。顺着这条往下翻，同一批里还有一条更早的通知把已经支付的订单改回了待支付，另有一条重复通知的摘要和首条对不上，系统却当成新交易收下。同一天里支付成功和支付状态查询还混在同一个交易号下，谁也说不清算一条还是两条。问题落在模块 `gsb/batch56-go-app-payment-01` 的文件 `payment_callback_ledger.go`，包名 `task`，核心类型 `CallbackReceiptLedger`，负责回执身份、摘要校验、事件排序与支付单推进。

关键方法签名：
NewCallbackReceiptLedger() *CallbackReceiptLedger
AcceptNotification(n Notification) (Receipt, error)
VerifyDigest(receiptID, digest string) (Receipt, error)
ApplyReceipt(receiptID string) (PaymentOrder, error)
MarkDuplicate(receiptID string, at int64) (Receipt, error)
ResolveOrdering(seqA int64, atA int64, seqB int64, atB int64) int
ListByPayment(orderID string) []Receipt
ListReceipts() []Receipt
SealReceipt(receiptID string) (Receipt, error)
ReplayPending() []Receipt
GetOrder(orderID string) (PaymentOrder, error)
MarkRefunded(orderID string) (PaymentOrder, error)
Snapshot() ([]byte, error) 与 Restore([]byte) error

需要落地的行为：
1. 每条通知的身份由渠道、渠道商户号、渠道交易号、通知类型四元组确定；任何一项为空返回 ErrInvalidNotification，摘要为空返回 ErrDigestRequired。通知类型不同不得合并为同一身份，渠道重发时类型发生变化的按新身份登记。
2. 同一身份的第一条通知落为权威回执，状态 received，Authority 为 true，重复次数为零；首次接收时按支付单号建立一条待支付记录。
3. 同一身份再次到达且摘要与权威回执一致时，不新建回执，只把重复次数加一，回执状态与支付单都不动。
4. 同一身份再次到达但摘要不一致一律拒收，返回 ErrDigestMismatch，重复次数不增加，也不追加任何证据。
5. VerifyDigest 用调用方给回的摘要与权威回执比对：不一致返回 ErrDigestMismatch 且状态不变；一致把 received 转 verified；已验证的回执重复校验幂等；不存在返回 ErrReceiptNotFound。
6. ApplyReceipt 只接受 verified 的回执；未校验、已应用、已封存或已登记为迟到的回执返回 ErrReceiptState。
7. 推进规则先比事件序号：序号更大就应用；序号更小一律登记为迟到，回执状态 late，返回 ErrStaleEvent，支付单不回退。
8. 序号相同时比渠道事件时刻：更晚的可以应用；更早的按迟到处理；两者都相同以先落库的回执为准，后来的只登记证据。
9. 应用成功把支付单从待支付推进到已支付，记下已应用序号与时刻；对已支付订单再应用更晚的事件只更新已应用水位，不回退状态。
10. ResolveOrdering 按同一口径比较两组序号与时刻：左侧更新返回 1，右侧更新返回 -1，无法区分返回 0。
11. MarkDuplicate 对已存在的回执追加一次重复到达；ListByPayment 返回某支付单的全部回执并按事件序号升序，迟到回执也在其中。
12. SealReceipt 只封存已应用的回执，封存后重复封存返回 ErrReceiptState；ReplayPending 只列已验证未应用的回执，按事件序号升序；快照恢复要保住回执、重复次数与已应用水位。

硬约束有两类。一是身份与计数：同一通知身份的权威回执只能有一条，重复通知只累计次数；摘要校验失败一律拒收，不进入重试计数。二是原子与不回退：序号比较与支付单写入必须在同一临界区内完成，迟到通知不得回退状态，只能追加证据；并发投递不能产生两条权威回执，也不能把水位写回更小值。

验收只看本题：连续投递同一身份的三条支付成功通知，给出权威回执数、重复次数与推进次数；再给一次先大序号后小序号的投递记录，标明迟到回执落在哪里。测试不改、不跳过，`go test ./...` 跑满 15 条全过。交付说明里需要讲清事件排序与迟到登记谁先谁后。

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
