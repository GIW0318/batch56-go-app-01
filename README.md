# batch56-go-app-session-03 / session_trust_tier

模块路径：`gsb/batch56-go-app-session-03`
包名：`task`
实现文件：`session_trust_tier.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-03` 导入实现）

## 题面

安全审计把设备信任表、会话能力与验证记录并排摊开：一台从未见过的设备首次登录就拿到了全量能力，二次验证形同虚设；另一台设备验证通过后令牌被重签，其他端的会话一起失效；还有一台设备的信任到期两个小时，写操作仍然畅通，直到用户主动登出才收回。问题落在模块 `gsb/batch56-go-app-session-03` 的文件 `session_trust_tier.go`，包名 `task`，核心类型 `TrustTierGate`，负责设备登记、受限会话、二次验证、信任升级与到期降级。

关键方法签名：
NewTrustTierGate() *TrustTierGate
RegisterDevice(deviceID, userID string) (DeviceTrust, error)
IssueRestrictedSession(sessionID, deviceID, userID, token string, now int64) (Session, error)
CompleteSecondFactor(deviceID, userID, method string, strong bool) (SecondFactorRecord, error)
ElevateTrust(deviceID, userID string, now, ttl int64) (DeviceTrust, error)
ExpireTrust(deviceID string, now int64) (DeviceTrust, error)
DowngradeSession(sessionID string) (Session, error)
ListCapabilities(sessionID string) []string
RevokeTrust(deviceID string) (DeviceTrust, error)
CheckCapability(sessionID, capability string) (bool, error)

需要落地的行为：
1. 设备登记要求设备标识与用户标识非空，初始等级为未信任、没有信任到期时刻；重复登记返回 ErrDeviceExists，空标识返回 ErrInvalidDevice。
2. 新设备只能签发受限会话，会话能力固定为读取本人资料与列出本人数据两项；签发要求设备已登记、用户一致、会话标识与令牌非空，重复会话返回 ErrSessionExists。
3. 受限会话对写、分享、导出等能力一律拒绝，CheckCapability 返回假；查询未知会话返回 ErrSessionNotFound。
4. CompleteSecondFactor 记录验证方式与是否强验证，只写记录、不直接提升等级；设备与用户不匹配返回 ErrUserMismatch，验证方式为空返回 ErrInvalidDevice。
5. ElevateTrust 要求该设备最近一次验证为强验证，否则返回 ErrSecondFactorRequired；提升后等级为已信任，信任到期时刻为当前时刻加有效期，有效期非正返回 ErrInvalidDevice；验证方式降为弱验证时已提升的信任回退受限，需重新强验证。
6. 升级只改会话能力位，不重签令牌：会话令牌字符串保持不变，能力集立即从受限集扩展为已信任集。
7. 等级有上限，同一设备重复验证与重复提升只刷新信任到期时刻，不叠加等级、不重复追加能力；新的到期时刻早于原到期时刻时不缩短。
8. ExpireTrust 在绝对到期时刻到达时把设备降为已过期，并立即把该设备全部会话的能力收回受限集；未到期时等级与能力不变，降级不登出会话、不更换令牌；到期瞬间已在执行的高权限操作可按进入时能力完成，之后不得再发起新的高权限操作。
9. DowngradeSession 只收回指定会话的能力，同一设备的其他会话不受影响；未知会话返回 ErrSessionNotFound。
10. RevokeTrust 把设备等级降为未信任并收回该设备全部会话的高权限能力，之后重新登记同一设备仍按新设备处理；设备换绑到另一用户不继承原信任，须重新走受限会话与验证。
11. ListCapabilities 返回当前能力集的稳定排序副本，重复能力只保留一份；CheckCapability 对未知能力返回假而不报错。
12. 同一设备的登记、验证、升级、到期与撤销串行执行，会话能力查询不得看到升级一半的能力集；设备信任与到期时刻以查询时返回的副本为准。

硬约束有两类：一是新设备初始只拿受限能力，升级只改能力位、不重签令牌，到期即时降级且等级有上限；二是并发与原子性，同一设备的登记、验证、升级、到期与撤销按到达顺序串行执行，升级与降级各自原子生效，会话查询只能看到完整的旧能力集或新能力集。第 6、7、8、12 条按上述口径处理，不得用重签令牌、叠加等级或半套能力来替代。

审计复核时按设备列出登记时间、验证记录、信任到期时刻与各会话当前能力，四项要能互相对上；`go test ./...` 的输出与能力矩阵一并交付。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
