# batch56-go-app-dispatch-01 / dispatch_token_generation

模块路径：`gsb/batch56-go-app-dispatch-01`
包名：`task`
实现文件：`dispatch_token_generation.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-dispatch-01` 导入实现）

## 题面

事故复盘把派单时间线按秒摊开：十点零七分，两位司机先后点了接单，页面都给两人回了成功；十点零八分，客服把订单取消，十点零九分同一张单又被一位司机接走；后台里同一订单躺着三条接单记录，两条来自同一代令牌，一条来自更早那批发出的令牌。值班同学把三份日志并排放在桌上，越看越像同一张订单被当成了三张单。问题落在模块 `gsb/batch56-go-app-dispatch-01` 的文件 `dispatch_token_generation.go`，包名 `task`，核心类型 `DispatchToken`，负责派单令牌、代际推进、接单归属与取消记录。

关键方法签名：
NewDispatchBoard() *DispatchToken
IssueToken(orderID string, now, ttl int64) (Token, error)
Accept(orderID, driverID, tokenID string, now int64) (AcceptResult, error)
RejectStale(orderID, tokenID string) (AcceptResult, error)
ConsumeToken(orderID, tokenID string) (Token, error)
CancelOrder(orderID, reason string) (OrderState, error)
CurrentGeneration(orderID string) (int64, error)
ResultOf(orderID string) (Acceptance, bool)
TokenOf(orderID string) (Token, error)
OrderStateOf(orderID string) (OrderState, error)
DispatchCount(orderID string) int

需要落地的行为：
1. 签发令牌要求订单标识非空、有效期为正；非法返回 ErrInvalidOrderID 或 ErrInvalidTTL，首次签发代际为一，令牌为 active。
2. 同一订单同一时刻只有一个当前令牌；未接单前再次签发把旧令牌置 superseded，新令牌代际严格更高，旧令牌不能再接单。
3. 接单必须持当前代际且 active 的令牌；成功只写一条接单结果，代际立即加一，令牌转 consumed。
4. 唯一归属：并发多司机接单只有一个成功，其余返回未成功与已他接原因，接单记录只落一条，落败的尝试不写入第二份记录，重复调用返回同一结果。
5. 旧代际令牌的接受一律拒绝并返回已他接，拒绝只记原因，不改动当前接单结果；RejectStale 单独登记拒旧记录并返回 stale_generation，未知令牌返回 ErrTokenNotFound。
6. 接单成功后取消不回退代际，只生成取消记录；再次派单必须签发更高代际的新令牌，旧令牌始终不可用。
7. 过期判定：接单时刻不早于令牌到期时刻即按过期拒绝，返回 token_expired；过期令牌不反向改写既有接单结果。
8. 消费只对已成功接单的令牌生效，转 consumed；未接单或重复消费返回 ErrTokenState。
9. 取消对已派与已接单订单都生成取消记录，写明原因与发生时刻，状态转 cancelled，取消次数加一；重复取消返回 ErrOrderCancelled。
10. 查询：CurrentGeneration 返回当前代际，ResultOf 返回唯一接单结果与是否存在，TokenOf 返回当前令牌副本，OrderStateOf 返回订单状态副本。
11. 台账口径：DispatchCount 返回该订单已签发令牌数，只增不减；TokenOf 与 OrderStateOf 对不存在订单返回 ErrOrderNotFound。
12. 同一订单的签发、接单、消费、取消与拒旧登记串行执行，代际严格递增；并发下不得出现两个成功接单，也不得出现两个当前令牌，拒旧登记与接单记录分开保存，便于复盘时核对失败发生在哪一代。

硬约束有两类：一是同一订单的裁决串行、接单结果只落一次，同一时刻只能有一个当前令牌；二是代际与取消的顺序，接单成功即推进代际，取消不回退代际，旧代际令牌一律拒绝。第 5、6、7 条按上述口径处理，不得用清空接单结果或复用旧令牌来替代。

复盘会上按派单令牌表的五列逐行核对：订单、代际、令牌状态、接单司机、取消次数，缺一列都不算交付，跑测输出随表留档。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
