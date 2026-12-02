# batch56-go-app-payment-03 / payment_transition_guard

模块路径：`gsb/batch56-go-app-payment-03`
包名：`task`
实现文件：`payment_transition_guard.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-03` 导入实现）

## 题面

接口契约评审上，收单组把状态表和实际流水并排投影：同一张支付单在待支付时被直接改成了已退款，绕过了支付成功；两个客户端同时拿着版本零提交不同目标，后到的把先到的覆盖了；一张已经关单的支付单又被迟到的支付成功通知改回已支付，状态写入没有任何守卫。问题落在模块 `gsb/batch56-go-app-payment-03` 的文件 `payment_transition_guard.go`，包名 `task`，核心类型 `PaymentTransitionGuard`，负责跃迁表、期望状态与版本比对、终态封存与日志重放。

关键方法签名：
NewPaymentTransitionGuard() *PaymentTransitionGuard
DeclareTransition(from, to, actor string, requiresCredential bool) (Transition, error)
ListAllowed(state string) []Transition
CreatePayment(paymentID string, initial string) (Payment, error)
ApplyWithExpected(paymentID, to, actor, expectedState string, expectedVersion int, credential string) (ApplyResult, error)
RejectIllegal(paymentID, to, actor, expectedState string, expectedVersion int) (Rejection, error)
SealTerminal(paymentID string) (Payment, error)
RestoreFromJournal(entries []JournalEntry) (RestoreResult, error)
ExplainRejection(paymentID string) (Rejection, error)
CompareVersion(paymentID string, version int) (VersionCompare, error)

需要落地的行为：
1. 跃迁声明要求起点与终点都是已知状态、触发方非空、起点不等于终点；重复声明返回 ErrTransitionExists，未知状态返回 ErrUnknownState，已关单与已退款不得声明任何出边。
2. ListAllowed 返回某状态已声明的目标跃迁，按目标状态与触发方稳定排序；没有出边的状态返回空列表。
3. 新建支付单只允许从待支付开始，版本为零、未封存；重复单号返回 ErrPaymentExists，其他初始状态返回 ErrInvalidInitialState。
4. 执行跃迁必须同时携带期望状态与期望版本，二者与当前值一致才写入，比较与写入在同一临界区完成；成功后版本加一，跃迁日志追加一条记录。
5. 期望状态不一致返回原因码 state_mismatch，期望版本不一致返回 version_conflict，跃迁表没有对应边返回 illegal_transition，需要渠道凭据而凭据为空返回 credential_required；被拒请求要留下可查询的拒绝记录，支付单状态与版本不变。
6. 同一支付单同一版本上并发提交多个跃迁，只有一个能写入，其余按版本冲突拒绝；不同触发方抢同一版本时以先写入者为准，后到者按版本冲突拒绝；版本只能单调加一，不允许回退或跳号。
7. 已关单、已退款是绝对终态，任何跃迁请求都拒绝并给出终态原因码；已支付是已定案状态，不得改回待支付、不得重复支付或关单，只保留进入退款链路的出口；部分退款后再次全额退款只能沿已声明跃迁进入已退款，关单与支付成功同毫秒到达时以先写入者为准，不设人工改判。
8. SealTerminal 把已定案支付单封存，封存后即使跃迁表里还有边也一律拒绝；封存不改变状态与版本，重新支付只能新建支付单。
9. 跃迁日志按支付单与版本去重；RestoreFromJournal 重放日志时只接受版本连续且起点与当前状态一致的条目，版本不大于当前值的条目跳过，不覆盖现有状态，也不新增日志。
10. 对已关单支付单重放历史支付成功日志时状态保持不变、日志条数不增加；重放结果给出重放、跳过与涉及支付单数量。
11. ExplainRejection 返回最近一次拒绝的完整信息，没有记录返回 ErrNoRejection；CompareVersion 返回当前版本与给定版本的大小关系。
12. 同一支付单的跃迁、拒绝记录、封存与重放串行执行，读取方不得看到状态已改而日志未追加的中间态；日志按版本升序返回。

硬约束有两类：一是跃迁必须命中跃迁表，期望状态与版本比对和写入原子，表外请求一律带原因码拒绝；二是终态不可逆、日志按版本幂等。第 6、8、9、10 条按上述口径处理，不得用无条件覆盖或重放补写来替代。

评审复核时把每张支付单的当前状态、版本、历次日志与被拒原因并排核对，任何一条对不上都要单独列出；`go test ./...` 的输出随复核表交付。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
