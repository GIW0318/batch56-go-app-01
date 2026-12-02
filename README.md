# batch56-go-app-payment-04 / payment_recon_suspense

模块路径：`gsb/batch56-go-app-payment-04`
包名：`task`
实现文件：`payment_recon_suspense.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-04` 导入实现）

## 题面

季度审计把对账批次、差错台账和调整凭证三张表摊在会议室桌上，三处对不上：同一份渠道文件被运营重传了三次，差错项跟着翻了三倍；一条金额差和一条状态差被合成一行，核销时只清掉一半；还有一笔到期差错在关账后被人用一张金额不符的凭证冲掉，账上多出一笔没有来源的调平。财务要求把批次、差错和凭证三条线彻底拆开重做。问题落在模块 `gsb/batch56-go-app-payment-04` 的文件 `payment_recon_suspense.go`，包名 `task`，核心类型 `ReconSuspenseLedger`，负责批次指纹、明细匹配、差错分类、挂账核销与到期转损益。

关键方法签名：
NewReconSuspenseLedger() *ReconSuspenseLedger
IngestStatement(file StatementFile) (ReconBatch, error)
ReimportBatch(file StatementFile) (ReconBatch, error)
MatchByChannelTxn(batchID string, internal []InternalTxn) (MatchReport, error)
OpenSuspense(batchID string) ([]SuspenseItem, error)
AssignOwner(itemID, owner, duePeriod string) (SuspenseItem, error)
RegisterVoucher(voucherID string, amountMinor int64) (Voucher, error)
WriteOff(itemID, voucherID string) (WriteOffResult, error)
ExpireToLoss(periodID string) ([]SuspenseItem, error)
ListOpen() []SuspenseItem
GetItem(itemID string) (SuspenseItem, bool)
BatchCount() int
ReimportTotal() int
BatchByFingerprint(fingerprint string) (ReconBatch, bool)
ItemsOf(batchID string) []SuspenseItem

需要落地的行为：
1. 接收对账文件要求渠道、清算日、文件摘要与明细都不为空，缺失返回 ErrInvalidStatement；批次指纹由渠道、清算日与文件摘要共同决定。
2. 同一指纹重复导入只累计 Reimports，不新建批次、不复制明细；首次导入的批次保持 BatchCount 为一，ReimportTotal 等于重复次数；ReimportBatch 对未登记指纹返回 ErrBatchNotFound。
3. 匹配以渠道交易号为准：金额相同且状态相同记为一对，金额不同生成金额差，状态不同生成状态差；两种差异同时存在时分别成项，不得合并。
4. 渠道有明细而内部无对应流水、内部有流水而渠道无对应明细，都生成单边账；单边账带出缺失一侧的交易号，匹配报告同时给出 Matched 与 Diffs。
5. OpenSuspense 把匹配差异落成挂账项，项标识唯一，类型取金额差、状态差或单边账之一；重复调用返回原有项，不产生重复挂账。
6. AssignOwner 只对未认领项生效，写入责任方与到期账期后转已挂账；责任方或账期为空返回 ErrInvalidOwner，未知项返回 ErrItemNotFound。
7. 核销必须同时校验差错项状态与调整凭证：未挂账项返回 ErrItemState，凭证不存在返回 ErrVoucherNotFound，凭证金额与差错金额必须完全一致，金额不足或超出都不得部分核销，不符返回 ErrVoucherMismatch。
8. 一项只能核销一次，已核销或已转损益的项再核销返回 ErrItemClosed；一张凭证也只能用一次，重复引用返回 ErrVoucherUsed，核销成功后从 ListOpen 消失。
9. 到期未核销项在关账时转损益并保留原项只读，转损益后不得再次核销，未到期项不受影响；同一渠道交易号但币种不同的两条明细按单边账处理，不得互相冲抵金额差。
10. 关账进行中到达的核销请求必须按到达时点整体归属当前账期或下一账期之一，不允许跨两个账期拆开记账，也不允许出现“项已核销但未记账”的中间态。

硬约束有三类：一是批次指纹唯一且重传幂等，同指纹导入不得产生第二个批次或第二批差错项；二是差错项按类型隔离，核销必须同时引用差错项与金额匹配的调整凭证，状态与凭证的校验和写入必须原子完成；三是转损益后差错项只读，不得再次核销。第 2、3、7、8、10 条按上述口径处理，不得用合并差错项、跳过凭证校验或允许部分冲销来替代。

请交付源码，并把同一份文件的三次导入、两类差错、一次核销和一次到期转损益按时间顺序排成流水，逐笔写出批次指纹、差错项标识、凭证标识与最终状态。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
