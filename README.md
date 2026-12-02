# batch56-go-app-session-05 / session_risk_stepdown

模块路径：`gsb/batch56-go-app-session-05`
包名：`task`
实现文件：`session_risk_stepdown.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-05` 导入实现）

运行方式：在题目目录执行 `go test ./...`。

## 题面

凌晨两点的值班群里，客服贴出三段录屏：一位出差用户在酒店网络登录，系统直接弹了拒绝，业务员当天没能提交合同；另一位用户被要求二次验证，通过后页面跳回登录页，原会话里的购物车清空；还有一位已经完成挑战的用户，十分钟后刷新页面又被要求重新挑战。三件事指向同一段登录风控逻辑，值班经理要求把登录评分、会话降级和二次挑战拆开，并且每一笔判断都能拿出当时的评分依据。改动落在模块 `gsb/batch56-go-app-session-05` 的文件 `session_risk_stepdown.go`，包名 `task`，核心类型 `RiskStepdown`，负责登录风险快照、会话降级与二次挑战。

关键方法签名：
NewRiskStepdown(threshold, maxAttempts int, challengeTTL int64) *RiskStepdown
ScoreLogin(accountID, loginID, deviceID, place string, hour int, newDevice, newPlace bool) (RiskSnapshot, error)
SnapshotRisk(loginID string) (RiskSnapshot, error)
ExplainScore(loginID string) ([]RiskItem, error)
StepDownSession(loginID, sessionID string) (Session, error)
RequireChallenge(sessionID string, at int64) (Challenge, error)
ClearChallenge(challengeID string) (Session, error)
FailChallenge(challengeID string, at int64) (Challenge, error)
ExpireChallenge(challengeID string, at int64) (Challenge, error)
GetSession(sessionID string) (Session, error)
ListFlagged(accountID string) []Session
CloseSession(sessionID string) (Session, error)
ChallengeOf(sessionID string) (Challenge, error)

需要落地的行为：
1. ScoreLogin 要求账号与登录标识非空、小时在 0 到 23 之间，否则返回 ErrInvalidAccount、ErrInvalidLogin 或 ErrInvalidHour；同一登录标识重复评分返回 ErrLoginExists。
2. 风险分由三项合成：地点变化 40 分、设备新异 30 分、登录时段早于 7 点或晚于 23 点 20 分；快照记录各项编码、分值、合计与登录信息，合计为各项之和，三项都不命中时合计为零。
3. 风险分只在登录时计算并快照，会话存续期间不得重算；SnapshotRisk 与 ExplainScore 返回快照副本，调用方改动不影响内部记录。
4. StepDownSession 按快照合计与阈值签发会话：达到或超过阈值为 restricted，低于阈值为 normal；超阈值不得拒绝登录，未知登录返回 ErrLoginNotFound，会话标识重复返回 ErrSessionExists。
5. 会话上的风险合计取自登录快照，挑战发起、失败、过期与通过都不改变该数值。
6. RequireChallenge 只对 restricted 且没有未结挑战的会话生效，否则返回 ErrSessionState 或 ErrChallengeExists；挑战记录待验证状态、最大尝试次数与到期时刻，到期时刻为发起时刻加配置时效，一个会话同时只保留一个未结挑战。
7. ClearChallenge 把待验证挑战置为通过，并把当前会话升级为 normal；其他账号或同账号的其他会话不受影响；对已失败或已过期的挑战返回 ErrChallengeState。
8. FailChallenge 每次给尝试次数加一；达到最大次数时挑战转失败并关闭所属会话，已失败挑战再调用返回 ErrChallengeState，未知挑战返回 ErrChallengeNotFound。
9. ExpireChallenge 只在当前时刻超过到期时刻时把挑战置为过期并关闭所属会话；时刻等于或早于到期时刻返回 ErrChallengeNotExpired。
10. 会话关闭后不得再发起挑战或关闭第二次，CloseSession 只允许从 restricted 或 normal 转 closed，重复关闭返回 ErrSessionState。
11. ListFlagged 只返回该账号处于 restricted 的会话，按建立顺序排列并返回副本；normal 与 closed 不得出现在清单里。
12. GetSession 与 ChallengeOf 返回单个记录副本，未知会话或挑战分别返回 ErrSessionNotFound、ErrChallengeNotFound。

硬约束分两类。其一是快照不可变：风险分与评分依据在登录那一刻固化，会话期间任何挑战动作、查询或重新登录都不得改写已有快照与会话上的风险合计。其二是挑战的次数与时效硬顶：尝试次数达到上限或超过到期时刻就必须关闭会话，挑战通过只提升当前这一条会话，不能顺带放开其他会话。

交接时把每个受限会话的评分项、合计、挑战次数与最终状态摊成一行，同一账号的多条会话分行列出，把 `go test ./...` 的通过记录抄在清单末尾。
