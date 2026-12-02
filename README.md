# batch56-go-app-billing-07 / billing_delta_bill

模块路径：`gsb/batch56-go-app-billing-07`
包名：`task`
实现文件：`billing_delta_bill.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-billing-07` 导入实现）

## 题面

月度对账会上，财务翻出同一个账期的三份账单：客户手里拿的是第一版，系统详情默认展示第二版，催收邮件附的又是第三版，三份金额各不相同，没人说得清以哪份为准；更麻烦的是，客户确认了最新差异后，原账单被覆盖，历史版本查不到，同一行费用在两次重出里还被加了两次。问题落在模块 gsb/batch56-go-app-billing-07 的 billing_delta_bill.go，包名 task，类型 DeltaBill。请把重出账单改成只生成差异账单，并保持原账可查，公开签名保持不变：

NewDeltaBillBook() *DeltaBill
RecordBill(billID string, lines []BillLine) (BillVersion, error)
BillAt(billID string, version int) (BillVersion, bool)
LatestBill(billID string) (BillVersion, bool)
CompareVersions(billID string, fromVersion, toVersion int) ([]DeltaLine, error)
DraftDelta(billID string) (DeltaBillRecord, error)
AttachReason(deltaID, lineKey, reason string) error
SendDelta(deltaID string) (DeltaBillRecord, error)
ConfirmDelta(deltaID string) (DeltaBillRecord, error)
RejectDelta(deltaID string) (DeltaBillRecord, error)
MarkOriginalAdjusted(billID string) error
RemainingRedraws(billID string) int
SetRedrawLimit(billID string, limit int) error
Delta(deltaID string) (DeltaBillRecord, bool)
Deltas(billID string) []DeltaBillRecord

需要修好的行为：
1. 登记账单只追加版本，版本号从一递增，旧版本只读可查；账单号为空、行数为零、行键为空、行说明为空或同行键重复都拒绝；合计由行金额求和。
2. 比较任意两个版本，只列出发生变化的行：新增行、删除行、金额变化行，按行键升序返回；版本不存在返回版本错误，版本号相同或内容一致按无差异返回。
3. 起草差异账单时以最新版本的上一版为基准，只收录比较出的变化行，记录引用的基准版本，状态为草稿；不足两个版本按版本不存在拒绝起草。
4. 差异行必须附原因码，空原因码拒绝，未知行键拒绝；已发送的差异账单不再接受原因码修改。
5. 发送前逐行检查原因码，缺一条就整份拒绝发送；发送成功后状态为已发送，发送动作只做一次。
6. 客户确认只对已发送状态生效，确认后差异账单为已确认；客户驳回同样只对已发送状态生效，驳回后为已驳回，已驳回的差异账单不能再确认。
7. 原账单金额只读：登记新版本、起草差异、发送差异都不得改动任何旧版本的行与合计。
8. 重出次数按账单限额，起草一次扣一次，额度用尽后拒绝起草；限额可设置，负数限额拒绝，未知账单拒绝。
9. 差异账单被确认后，它所引用的原账单版本标记为已调整但金额保持不变，后续对账以原账单金额加已确认差异账单的合计为准。
10. 客户驳回差异账单不会自动恢复原账单状态，只能在剩余次数内重新起草，重新起草仍以原账单的上一版为基准。
11. 同一行键的差异重复出现在后续重出时，按首次金额保留，后续只更新原因码，不得把金额再加一遍。
12. 每次发送与确认都保留差异行的原因码与所属基准版本，可按账单追溯到具体是哪一版、哪一行、什么原因发生了变化。

硬性约束：原账单任何版本只读，差异账单只列变化行，不得整单复制；每份差异账单必须引用它所基于的原账单版本；重出次数是硬上限，额度为零时不得再起草；同一账单的起草、发送、确认、驳回串行生效，确认与标记原账要么一起成功要么都不生效。

验收要求：go test ./... 的十五条用例全部通过，测试文件不得改动、不得跳过；自行验证并发确认同一份差异账单只成功一次。提交 billing_delta_bill.go、账单版本与差异账单的状态说明，并写清重出次数与原因码的口径；签名按现有代码执行。

## 运行方式

在模块目录执行：

```
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
