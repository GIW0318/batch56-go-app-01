# batch56-go-app-session-02 / session_refresh_singleflight

模块路径：`gsb/batch56-go-app-session-02`
包名：`task`
实现文件：`session_refresh_singleflight.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-02` 导入实现）

## 题面

客户端联调复盘会上，测试同学把两段日志并排投在屏幕上：同一个刷新令牌并发发了两次续期，两端各拿到一个新令牌，之后各自续期互不认账；隔了半分钟，旧令牌在宽限期外又被拿来刷新，服务端照样放行，整条令牌链其实已经分叉。安全同事追问重放检测的范围，值班同学答不上来，因为上次只撤了当前这一枚令牌，同族其余令牌还在用。问题落在模块 `gsb/batch56-go-app-session-02` 的文件 `session_refresh_singleflight.go`，包名 `task`，核心类型 `RefreshSingleFlight`，负责令牌登记、单飞轮换、宽限期回放、重放检测与整族撤销。

关键方法签名：
NewRefreshSingleFlight(grace time.Duration) *RefreshSingleFlight
RegisterToken(familyID, token string, at time.Time) (TokenRecord, error)
BeginRefresh(token, requestID string, at time.Time) (RefreshTicket, error)
JoinInflight(token, requestID string) (RefreshTicket, error)
RotateToken(token, requestID, newToken string, at time.Time) (Rotation, error)
CompleteRefresh(token, requestID string, at time.Time) (Rotation, error)
ReturnRotated(token, requestID string, at time.Time) (Rotation, error)
AllowGrace(token string, at time.Time) bool
DetectReplay(token string, at time.Time) (ReplayVerdict, error)
RevokeFamily(familyID string) (int, error)
RotationAt(token string) (Rotation, bool)
RotationByRequest(requestID string) (Rotation, bool)
TokenState(token string) (TokenRecord, bool)
FamilyTokens(familyID string) []TokenRecord

需要落地的行为：
1. 登记令牌要求令牌族标识与令牌值非空，分别返回 ErrInvalidFamily 与 ErrInvalidToken；重复令牌返回 ErrTokenExists；新令牌状态为 valid，并记入所属令牌族。
2. BeginRefresh、RotateToken、CompleteRefresh 遇到未知令牌都返回 ErrTokenUnknown；已撤销令牌返回 ErrTokenRevoked；令牌有效且当前没有轮换在途时，登记执行者并返回 Executor 为 true 的票据。
3. 同一令牌已有轮换在途时，后续 BeginRefresh 加入同一轮次，返回 Executor 为 false 且轮换标识相同的票据；JoinInflight 在没有在途轮换时返回 ErrNoInflight。
4. 只有执行者能调用 RotateToken 生成新令牌，其他请求标识调用返回 ErrNotExecutor；新令牌不得为空、不得与旧令牌相同、不得已登记；重复提交同一枚新令牌返回原轮换，换成另一枚返回 ErrRotationDone。
5. CompleteRefresh 只由执行者完成，且必须先有轮换出的新令牌，否则返回 ErrRotationMissing；发布时旧令牌转为 rotated、新令牌在同一令牌族内转为 valid。
6. 发布与旧令牌作废在同一临界区完成：CompleteRefresh 返回后，读取方要么看到旧令牌仍为 valid 且轮换未发布，要么看到旧令牌已 rotated 且新令牌已 valid。
7. 轮换结果带轮换标识与请求标识，发布后 GraceUntil 等于发布时间加宽限期；ReturnRotated 在宽限期内对同一令牌返回同一个新令牌，不再次轮换，超出宽限返回 ErrGraceExpired，尚未轮换的令牌返回 ErrNotRotated。
8. AllowGrace 在发布时间到宽限截止之间返回 true，截止时刻本身算在宽限内，超过截止返回 false；尚未发布或未知令牌返回 false。
9. 宽限期外旧令牌再次出现视为重放：DetectReplay 返回重放标记并撤销整条令牌族，族内所有令牌状态变为 revoked；BeginRefresh 遇到宽限期外的旧令牌返回 ErrTokenReplay，并同样撤销整族；RevokeFamily 把族内所有令牌置为 revoked 并返回本次撤销的令牌数，已撤销的令牌保持 revoked。
10. RotationAt 按旧令牌返回轮换记录，RotationByRequest 按任一加入过该轮次的请求标识返回同一份已发布轮换；同一请求标识重复取回是幂等操作，返回同一轮换且不推进令牌状态，轮换记录按发布顺序只追加。
11. 并发 BeginRefresh 同一令牌时只能有一个执行者，其余全部加入同一轮次；轮换完成前任何请求都不能生成第二枚新令牌，完成后族内只多出一枚有效令牌。

硬约束有两类：并发与原子性方面，同一刷新令牌同一时刻只有一个轮换执行者，轮换发布与旧令牌作废在同一临界区完成；幂等与顺序方面，同一请求标识重复续期只取回同一条已发布轮换，不重复轮换或生成令牌，宽限期外旧令牌一律拒绝并撤销整族。第 3、6、9、10 条按此口径处理，不得各自轮换或只撤当前令牌。

复盘材料按两请求并发续期的时间线组织，标出执行者登记、加入轮次与宽限截止的位置，并给出重放前后整族令牌状态的两列对照。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
