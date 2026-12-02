# 强制下线时间线：用户 / 设备 / 会话三级撤销与代际比对

- 模块：`gsb/batch56-go-app-session-04`，包名 `task`
- 实现：`session_revoke_generation.go`（核心类型 `RevokeGenerationBus`）
- 取证方式：用临时驱动程序按本时间线脚本调用真实实现，逐条打印代际、会话状态与 `ValidateToken` 结果；下文所有 ID、代际数字与错误名均为实跑输出（Go 1.23.4）。
- 验证：`gofmt -l .` 无输出；`go build ./...`、`go vet ./...` 通过；`go test ./... -count=1` 为 15/15 PASS；`go test ./... -count=1 -race` 通过；`tests/` 下用例文件未改动。

## 1. 判读口径

令牌校验严格按以下顺序，任何一步失败即返回，不用后续检查覆盖前面的结论：

1. 令牌必须是本总线 `IssueToken` 登记过的凭证，否则 `ErrTokenUnknown`。
2. 用户代际比对：令牌签发戳 `Token.UserGen` 落后于当前 `userGen[UserID]` → `ErrTokenStale`。
3. 设备代际比对：令牌签发戳 `Token.DeviceGen` 落后于当前 `deviceGen[DeviceID]` → `ErrTokenStale`。
4. 会话状态检查：会话为 `revoked` → `ErrSessionRevoked`；会话不存在 → `ErrSessionNotFound`。

因此“代际落后”优先于“会话已撤销”返回；这保证离线设备拿着旧代际令牌时，即使会话清理尚未到达，也会被代际比对拦下。用户代际与设备代际是两张独立的单调递增表，互不覆盖；单会话撤销不推进任何代际，只把目标会话置为 `revoked`。

## 2. 时间线初始状态（T0）

全部 scope 代际为 0（`GenerationOf` 对未出现的 scope 缺省返回 0），8 个会话均为 `active`。

| 角色 / 情节 | 用户 | 设备 | 会话 | 令牌 | 令牌代际戳 (UG, DG) |
| --- | --- | --- | --- | --- | --- |
| 离线平板（次日仍试图续期，值班事件一） | `u-alice` | `d-tablet` | `ses-1` | `tok-1` | (0, 0) |
| Alice 的手机 | `u-alice` | `d-phone` | `ses-2` | `tok-2` | (0, 0) |
| Alice 笔记本 A | `u-alice` | `d-laptop` | `ses-3` | `tok-3` | (0, 0) |
| Alice 笔记本 B（同设备兄弟会话） | `u-alice` | `d-laptop` | `ses-4` | `tok-4` | (0, 0) |
| Bob 的手机（设备级撤销目标） | `u-bob` | `d-bob-phone` | `ses-5` | `tok-5` | (0, 0) |
| Bob 的 PC（同用户另一设备，对照） | `u-bob` | `d-bob-pc` | `ses-6` | `tok-6` | (0, 0) |
| Carol 笔记本 A（单会话撤销目标，值班事件二） | `u-carol` | `d-carol-laptop` | `ses-7` | `tok-7` | (0, 0) |
| Carol 笔记本 B（同设备兄弟会话） | `u-carol` | `d-carol-laptop` | `ses-8` | `tok-8` | (0, 0) |

`T1→T6` 是总线接受事件的逻辑发生顺序（运行手册只承诺顺序与收敛结果，不依赖墙上时钟）。

## 3. 强制下线时间线（六条主线，按发生顺序）

### 总览

| 序 | 动作 | 撤销记录 | 代际变化 | 会话状态结论 | 关键令牌校验结果 |
| --- | --- | --- | --- | --- | --- |
| T1 | `RevokeUser("u-alice")` 用户级撤销 | `rev-1`（user/u-alice，Gen=1，Seq=1） | `u-alice` 0→1；其余代际不变 | `ses-1..ses-4` active→revoked | `tok-1`（离线平板旧令牌）→ `ErrTokenStale`；Bob/Carol 令牌仍 OK |
| T2 | `RevokeDevice("d-bob-phone")` 设备级撤销 | `rev-2`（device/d-bob-phone，Gen=1，Seq=2） | `d-bob-phone` 0→1；`u-bob` 仍 0 | `ses-5`→revoked；`ses-6` 仍 active | `tok-5`→`ErrTokenStale`（设备代际落后）；`tok-6`→OK |
| T3 | `RevokeSession("ses-7")` 单会话撤销 | `rev-3`（session/ses-7，Gen=0，Seq=3） | 两级代际均不推进（`u-carol=0`、`d-carol-laptop=0`） | 仅 `ses-7`→revoked；`ses-8` 仍 active | `tok-7`→`ErrSessionRevoked`；补签 `tok-9`（当前代际）仍 `ErrSessionRevoked`；`tok-8`→OK；重复撤销返回同一 `rev-3` |
| T4 | `ApplyBroadcast` 乱序广播①：u-carol Gen=3 `revoke`（新高代际先到） | 不新增登记 | `u-carol` 0→3（直接落到事件代际） | `ses-7` 已 revoked；`ses-8` 被广播收敛→revoked | `tok-7/tok-8/tok-9`（UG 戳 0）→ `ErrTokenStale` |
| T5 | `ApplyBroadcast` 乱序广播②：u-carol Gen=2 `revoke`（旧消息晚到） | 不新增登记 | 2 ≤ 当前 3，丢弃，`u-carol` 保持 3 | 状态全部保持 revoked，无回改 | `applied=false, err=nil`；`tok-8`→`ErrTokenStale` |
| T6 | `ApplyBroadcast` 乱序广播③：u-carol Gen=9 `restore`（误点恢复） | 不新增登记 | 恢复一律拒绝，`u-carol` 保持 3，不回退 | `ses-7/ses-8` 保持 revoked | `applied=false, err=ErrIrreversible`；`tok-7/tok-8`→`ErrTokenStale` |

`TotalRevocations()` 全程只登记本地三级撤销记录：T1 后为 1，T2 后为 2，T3（含重复调用）后为 3，T4–T6 广播应用不新增记录，最终仍为 3。

### T1 — 用户级撤销：管理员撤掉 Alice 的全部会话（值班事件一）

调用 `RevokeUser("u-alice")`，实跑输出：

```text
rev=rev-1 scope=user id=u-alice gen=1 seq=1 sessions=[ses-1 ses-2 ses-3 ses-4] broadcast=false
```

返回 `Generation=1`、`Seq=1`；随后 `GenerationOf(user,"u-alice")=1`。用户代际递增与关会话在同一把总线锁内完成，且只动 `userGen["u-alice"]`：`d-tablet/d-phone/d-laptop` 设备代际仍为 0，`u-bob/u-carol` 用户代际仍为 0。

逐条状态与校验（实跑）：

```text
STATE tablet  ses-1 = revoked
STATE phone   ses-2 = revoked
STATE lapA    ses-3 = revoked
STATE lapB    ses-4 = revoked
STATE bobPh   ses-5 = active
STATE carolA  ses-7 = active
VALIDATE tok-1 stamps(UG=0,DG=0) -> ErrTokenStale   # 离线平板第二天的旧令牌
VALIDATE tok-2 stamps(UG=0,DG=0) -> ErrTokenStale
VALIDATE tok-3 stamps(UG=0,DG=0) -> ErrTokenStale
VALIDATE tok-4 stamps(UG=0,DG=0) -> ErrTokenStale
VALIDATE tok-5 stamps(UG=0,DG=0) -> OK session=ses-5 state=active
VALIDATE tok-6 stamps(UG=0,DG=0) -> OK session=ses-6 state=active
VALIDATE tok-7 stamps(UG=0,DG=0) -> OK session=ses-7 state=active
ListRevoked(u-alice): 1 records -> rev-1
```

结论：离线平板 `tok-1` 签发时用户代际为 0，T1 后当前用户代际为 1，校验在代际比对环节即返回 `ErrTokenStale`，续期被拒；不需要依赖“会话列表是否已清理”。他用户 Bob/Carol 不受影响，证明用户级代际按 scope 隔离、互不覆盖。

### T2 — 设备级撤销：撤掉 Bob 的手机设备

调用 `RevokeDevice("d-bob-phone")`，实跑输出：

```text
rev=rev-2 scope=device id=d-bob-phone gen=1 seq=2 sessions=[ses-5]
GENS: u-bob=0 d-bob-phone=1 d-bob-pc=0
STATE bobPhone ses-5 = revoked
STATE bobPC    ses-6 = active
VALIDATE tok-5 stamps(UG=0,DG=0) -> ErrTokenStale   # 用户代际齐平，设备代际 0<1
VALIDATE tok-6 stamps(UG=0,DG=0) -> OK session=ses-6 state=active
```

结论：设备级撤销只递增 `deviceGen["d-bob-phone"]` 并关闭绑定该设备的 `ses-5`；同一用户在 `d-bob-pc` 上的 `ses-6` 与 `tok-6` 完全不受影响。`tok-5` 的用户代际相等、设备代际落后，按口径返回 `ErrTokenStale`（与 T1 的用户代际命中形成两条独立通道）。

T2 附带验证行为 7 的登记—广播—确认流程（挂在 `rev-2` 上，实跑）：

```text
AckRevocation(rev-2, d-bob-phone) 在广播前 -> ErrInvalidBroadcast
BroadcastRevocation(rev-2) #1 -> broadcast=true seq=2
BroadcastRevocation(rev-2) #2 -> broadcast=true total=2（幂等，不新增记录）
AckRevocation(rev-2, d-bob-phone) #1 -> acks=[d-bob-phone]
AckRevocation(rev-2, d-bob-phone) #2 -> acks=[d-bob-phone]（重复确认不重复计数）
```

### T3 — 单会话撤销：只关 Carol 笔记本 A，兄弟会话保持有效（值班事件二的本地动作）

调用 `RevokeSession("ses-7")`，实跑输出：

```text
rev=rev-3 scope=session id=ses-7 gen=0 seq=3 sessions=[ses-7]
GENS: u-carol=0 d-carol-laptop=0     # 两级代际均未推进
STATE carolA ses-7 = revoked
STATE carolB ses-8 = active
VALIDATE tok-7 (UG=0,DG=0) -> ErrSessionRevoked      # 代际齐平，轮到状态检查
VALIDATE tok-8 (UG=0,DG=0) -> OK session=ses-8 state=active
IssueToken(ses-7) -> tok-9 stamps(UG=0,DG=0) IssueErr=nil
VALIDATE tok-9（撤销后重新签发到当前代际）-> ErrSessionRevoked
RevokeSession(ses-7) 重复 -> id=rev-3 seq=3 gen=0 total=3 same=true
ListRevoked(u-carol): 1 records -> rev-3(session/ses-7)
```

结论：单会话撤销只翻转目标会话状态、登记一条 `Generation=0` 的 session 级记录，用户/设备代际保持 0；同设备兄弟会话 `ses-8` 及其令牌正常。原令牌与补签令牌的代际都与当前齐平，因此失败原因落到会话状态，返回 `ErrSessionRevoked`——对应硬约束“代际齐平后仍要看会话状态”。重复撤销返回原 `rev-3`，`TotalRevocations` 不增加。

### T4 — 乱序广播①：高代际撤销事件先到达，推进代际并收敛状态

对 `u-carol` 应用 `BroadcastEvent{Scope:"user", ScopeID:"u-carol", Generation:3, Kind:"revoke"}`。此时本地 `u-carol=0`（T3 是会话级撤销，未动用户代际）。实跑：

```text
ApplyBroadcast -> applied=true err=nil
GENS[T4] u-carol=3 d-carol-laptop=0
STATE carolA ses-7 = revoked（T3 已关闭，不重复处理）
STATE carolB ses-8 = revoked（广播收敛：该用户名下仍 active 的会话被关闭）
VALIDATE tok-7 stamps(UG=0) -> ErrTokenStale
VALIDATE tok-8 stamps(UG=0) -> ErrTokenStale
VALIDATE tok-9 stamps(UG=0) -> ErrTokenStale
```

结论：事件代际 3 高于当前 0，本地用户代际直接推进到 3（单调前进，不做加法回退），并把同用户尚未关闭的 `ses-8` 收敛为 revoked。三个令牌的签发用户代际都是 0，代际比对先于状态，统一返回 `ErrTokenStale`。

### T5 — 乱序广播②：旧代际撤销消息晚到，丢弃且不改状态

随后应用 `Generation:2` 的同 scope `revoke` 事件（典型的乱序：较早发出的低版本消息在高版本之后到达）。实跑：

```text
ApplyBroadcast(gen=2) -> applied=false err=nil
GENS[T5] u-carol=3
STATE ses-7 = revoked, ses-8 = revoked   # 没有任何“后到覆盖前到”
VALIDATE tok-8 -> ErrTokenStale
```

结论：`2 <= 3`，旧消息按代际规则丢弃（返回 `false, nil`），代际停在 3，会话状态保持 revoked。值班记录中“旧消息又把状态改回有效”的路径在本实现中不存在：广播应用是按代际的 max 收敛，不是 last-write-wins，且撤销只允许 active→revoked 单向翻转。

### T6 — 乱序广播③：恢复类消息一律拒绝（值班事件三：误点恢复）

最后应用 `BroadcastEvent{Scope:"user", ScopeID:"u-carol", Generation:9, Kind:"restore"}`（即便携带更高代际 9）。实跑：

```text
ApplyBroadcast(restore, gen=9) -> applied=false err=ErrIrreversible
GENS[T6] u-carol=3                      # 代际不回退、不被恢复消息改写
STATE ses-7 = revoked, ses-8 = revoked   # 会话状态不恢复
VALIDATE tok-7 -> ErrTokenStale
VALIDATE tok-8 -> ErrTokenStale
TotalRevocations final = 3
```

结论：恢复类事件在代际比较之前就被拒绝，返回 `ErrIrreversible`，代际与会话状态双双保持不变；已撤销会话不会因“误点恢复”或恢复广播重新放行。撤销不可撤回，恢复访问的唯一路径是 `Login` 新建会话并取得当前代际戳的新令牌（见旁证 B）。

## 4. 值班三件事 → 时间线节点 → 实现口径

| 值班记录的故障 | 时间线对应 | 修复口径（本实现） |
| --- | --- | --- |
| 管理员撤了某用户全部会话，离线平板第二天用旧令牌续期成功 | T1（并见旁证 A） | `RevokeUser` 递增用户代际并关闭会话；`ValidateToken` 先比用户代际，旧戳 (UG=0) 对当前 1 直接 `ErrTokenStale`，与会话清理是否完成无关 |
| 单会话撤销后广播乱序，旧消息把状态改回有效 | T3 + T4 + T5（并见旁证 C） | 单会话撤销不推代际、只翻状态且幂等；`ApplyBroadcast` 按代际严格大于才推进，低代际丢弃返回 false；状态只做 active→revoked 单向收敛 |
| 管理员误点恢复，已撤销会话被重新放行 | T6（并见 T3 的 `tok-9`） | `Kind=restore` 一律 `ErrIrreversible`，代际/状态不变；即使给 revoked 会话补签到当前代际的令牌，状态检查仍返回 `ErrSessionRevoked` |

## 5. 边界语义旁证（同一源码的独立实跑）

**旁证 A — 代际推进先于会话清理（行为 5 的根因保证）。** 独立总线只调用 `BumpGeneration(user,"u-x")`（不调用撤销、不关会话）：

```text
BumpGeneration user/u-x -> 1; SessionState(ses-1) = active（会话记录仍为 active）
VALIDATE tok-1 stamps(UG=0,DG=0) -> ErrTokenStale
```

**旁证 B — 广播尚未确认时设备重新登录，按当前代际准入（行为 10）。**

```text
RevokeDevice(d-y) -> rev-1 gen=1 broadcast=false（广播尚未发出/确认）
re-Login(u-y,d-y) -> ses-2 state=active UG=0 DG=1 err=nil   # 继承当时设备代际
new token tok-2 stamps UG=0 DG=1
VALIDATE old-device-token tok-1 (0,0) -> ErrTokenStale
VALIDATE new-relogin-token tok-2 (0,1) -> OK session=ses-2 state=active
广播后 Ack(rev-1, d-y) -> acks=[d-y]
```

即登录不被“广播是否已确认”阻塞：新会话以当前代际戳签发，校验齐平即放行；旧设备令牌因设备代际落后仍被拒。

**旁证 C — 到达顺序不影响最终代际（行为 8）。** 两个独立总线分别按两种顺序到达同一组 revoke 事件，再各收一条 Gen=1 旧消息：

```text
order [2,3]: arrive gen=2 -> applied=true  localUG=2
             arrive gen=3 -> applied=true  localUG=3
             arrive gen=1 -> applied=false finalUG=3
order [3,2]: arrive gen=3 -> applied=true  localUG=3
             arrive gen=2 -> applied=false localUG=3
             arrive gen=1 -> applied=false finalUG=3
```

两种到达顺序的最终代际都是 3，旧消息都被丢弃。

**旁证 D — 同一会话被两级撤销命中，先生效的一级为准（行为 10）。**

```text
u-w/d-w 登录 ses-1；RevokeUser(u-w) -> rev-1(user) gen=1 closed=[ses-1]，ses-1=revoked
RevokeSession(ses-1) -> 返回 rev-1 scope=user gen=1 total=1（不新增登记，归属先生效的用户级撤销）
重新登录 -> ses-2 戳 (UG=1,DG=0) active；RevokeDevice(d-w) -> rev-2(device) gen=1 closed=[ses-2]
RevokeSession(ses-2) -> 返回 rev-2 scope=device total=2（归属先生效的设备级撤销）
```

## 6. 十条行为与硬约束的落地位置

| 要求 | 落地实现（`session_revoke_generation.go`） |
| --- | --- |
| 1 空标识 `ErrInvalidIdentity`；新会话 active 并记录签发时两级代际 | `Login`（`:162`），会话 `UserGen/DeviceGen` 取自当前 map |
| 2 令牌双代际戳；先代际后状态；落后 `ErrTokenStale`；未知令牌 `ErrTokenUnknown` | `IssueToken`（`:190`）、`ValidateToken`（`:219`） |
| 3 用户/设备撤销各自递增独立代际并关闭所辖会话，互不覆盖 | `RevokeUser`（`:289`）、`RevokeDevice`（`:312`）、`closeSessionsLocked`（`:144`） |
| 4 单会话撤销不推代际、兄弟会话存活、重复撤销幂等返回原记录 | `RevokeSession`（`:337`）与 `sessionRevocations` 去重表 |
| 5 旧代际离线令牌在用户撤销后必拒，不依赖会话清理 | `ValidateToken` 代际优先；旁证 A 证明仅 bump 代际即可拦截 |
| 6 代际齐平后 revoked 会话的新令牌仍 `ErrSessionRevoked` | `IssueToken` 允许对 revoked 会话补签当前代际戳；`ValidateToken` 末段状态检查（T3 的 `tok-9` 实测） |
| 7 撤销号广播幂等；未广播确认 `ErrInvalidBroadcast`；重复确认不计数 | `BroadcastRevocation`（`:367`）、`AckRevocation`（`:386`） |
| 8 广播按代际应用：不高于当前丢弃返回 false，更高推进并返回 true；顺序无关 | `ApplyBroadcast`（`:418`），严格 `Generation > current` 才写入；旁证 C 双顺序对照 |
| 9 恢复类事件一律 `ErrIrreversible`，代际与状态不变 | `ApplyBroadcast` 入口先判 `BroadcastKindRestore`（`session_revoke_generation.go:423`） |
| 10 不可撤回、重登只建新会话；新登录继承当时代际；未确认广播不阻塞重登准入；两级命中先生效为准 | `Login` 每次分配新 `ses-N` 并盖当前代际；`Session.RevokedBy` 记录首个关闭记录，`RevokeSession` 对已被宽口径关闭的会话返回原 owner（旁证 B/D） |
| 硬约束：三级代际单调、撤销只增不减、广播/恢复不回退 | 所有代际写入只有 `map[id]++` 或“仅当事件代际更大时赋值”；会话状态只允许 `active→revoked`；撤销记录只追加（`revokeOrder`），重复会话撤销与重复广播/确认走幂等返回 |

## 7. 复现命令

```bash
cd /home/cat/feedback/uid65577
gofmt -l .          # 无输出
go build ./...
go vet ./...
go test ./... -count=1          # tests/ 下 15 条用例全部 PASS
go test ./... -count=1 -race    # 并发撤销用例下无数据竞争
```

15 条用例覆盖：空身份、新令牌校验、用户撤销递增+关会话、离线旧令牌 `ErrTokenStale`、revoked 会话补签仍 `ErrSessionRevoked`、设备撤销隔离、会话撤销兄弟存活与幂等、未知令牌/会话、代际单调与 scope 校验、广播幂等、确认须先广播且去重、旧代际广播丢弃、恢复拒绝、8 并发 `RevokeUser` 代际恰为 8 且登记 8 条。
