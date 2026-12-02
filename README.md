# batch56-go-app-session-04 / session_revoke_generation

模块路径：`gsb/batch56-go-app-session-04`
包名：`task`
实现文件：`session_revoke_generation.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-04` 导入实现）

## 题面

运行手册翻到强制下线那一页，值班记录写着三件事：管理员撤了某个用户的全部会话，用户的一台离线平板第二天仍用旧令牌续期成功；另一台设备单会话撤销后，广播消息乱序到达，旧消息又把状态改回有效；还有一次管理员误点恢复，已撤销的会话被重新放行。安全组要求把用户、设备、会话三级撤销和代际比对拆开重做。问题落在模块 `gsb/batch56-go-app-session-04` 的文件 `session_revoke_generation.go`，包名 `task`，核心类型 `RevokeGenerationBus`，负责三级撤销、代际推进、令牌校验与广播收敛。

关键方法签名：
NewRevokeGenerationBus() *RevokeGenerationBus
Login(userID, deviceID string) (Session, error)
IssueToken(sessionID string) (Token, error)
ValidateToken(token Token) (Session, error)
GenerationOf(scope, scopeID string) (int64, error)
BumpGeneration(scope, scopeID string) (int64, error)
RevokeUser(userID string) (Revocation, error)
RevokeDevice(deviceID string) (Revocation, error)
RevokeSession(sessionID string) (Revocation, error)
BroadcastRevocation(revocationID string) (Revocation, error)
AckRevocation(revocationID, deviceID string) (Revocation, error)
ApplyBroadcast(event BroadcastEvent) (bool, error)
ListRevoked(userID string) []Revocation
SessionState(sessionID string) (string, error)
TotalRevocations() int

需要落地的行为：
1. 登录要求用户与设备标识非空，否则返回 ErrInvalidIdentity；新会话为有效态，并记录签发时的用户代际与设备代际。
2. 令牌签发时同时打上用户代际与设备代际；校验先比对两级代际，再检查会话状态，任一代际落后一律返回 ErrTokenStale，未知令牌返回 ErrTokenUnknown。
3. 用户级撤销递增用户代际并关闭该用户当前所有会话；设备级撤销递增设备代际并关闭该设备上的会话；两级代际各自单调递增，互不覆盖。
4. 单会话撤销只关闭目标会话，不推进用户或设备代际；同一设备上的其他会话保持有效，重复撤销同一会话幂等，返回原撤销记录且不再递增。
5. 离线设备携带旧代际续期必须被拒：用户级撤销后，即使会话记录尚未收到清理，旧令牌也因用户代际落后而失效。
6. 代际齐平后仍要看会话状态：已撤销会话即使重新签发到当前代际的令牌，校验也必须返回 ErrSessionRevoked。
7. 撤销事件登记后可按撤销号广播；重复广播幂等，不新增撤销记录；设备确认只在广播之后受理，未广播即确认返回 ErrInvalidBroadcast，重复确认不重复计数。
8. 广播按代际应用：外部撤销事件代际不高于当前代际时丢弃并返回 false，代际更高时推进本地代际并返回 true；到达顺序不影响最终代际。
9. 旧代际的恢复消息不得把已撤销状态改回有效：恢复类事件一律拒绝并返回 ErrIrreversible，代际与会话状态都保持不变。
10. 撤销不可撤回，重新登录只能新建会话；用户代际递增后新登录的会话继承当时的设备代际，广播尚未确认时设备重新登录的准入按当前代际判定，同一会话被两级撤销同时命中时以先生效的一级为准。

硬约束有两类：一是三级代际各自单调递增、撤销只增不减，任何广播或恢复都不得回退代际；二是令牌校验必须同时比对用户代际、设备代际与会话状态，旧代际消息一律丢弃。第 2、5、8、9、10 条按上述口径处理，不得用“只清当前会话列表”或“后到消息覆盖前到”替代。

源码之外再交一条强制下线时间线：用户级撤销、设备级撤销、单会话撤销和三条乱序广播按发生顺序排列，逐条注明代际、会话状态与令牌校验结果。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
