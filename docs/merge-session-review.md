# 合并会话收敛复盘说明

实现落在 `session_account_merge.go`（包 `task`，类型 `AccountMergeSession`）。
全部状态变更收敛在 `AccountMergeSession.mu` 一把互斥锁内，任何读接口
（`SessionState` / `ListPending` / `MergeState` / `RebindSessions`）都必须先拿到同一把锁，
因此外部永远观测不到半提交态。

## 一次提交的时序（CommitMerge）

提交全过程在 `mu` 的同一个临界区内按序完成，中间不释放锁：

1. 校验合并单存在且处于 `frozen`（`committed` 报 `ErrMergeCommitted`，其余报 `ErrInvalidState`）。
2. 扫描台账，按设备分组旧账号（from）与保留账号（to）的全部 `active` 会话；已撤销会话不参与。
3. 设备冲突裁决：同一设备同时持有双方会话时，取签发序号最大（设备上最后一条）的会话保留，
   其余按冲突置 `revoked`——同一设备不会出现双主，也不会出现两条待确认。
4. 旧账号每条幸存的有效会话在同一循环里改挂保留账号、置 `pending`、打上合并单号，
   逐条计数（重绑条数）。
5. 合并单状态置 `committed`，返回重绑条数，临界区结束。

因为 2–5 步之间锁不释放，任何并发读看到的要么是提交前（旧账号有效、合并单冻结），
要么是提交后（旧账号会话已全部挂到保留账号且待确认、旧账号永久停发），
不存在"旧账号仍有效、新归属未落"的中间可见态。支付与提交的先后由提交时刻裁决：
提交完成后会话身份已是保留账号，不再按旧身份结算；提交前未完成的支付
随会话在确认阶段的统一撤销一并拦截。

## 并发确认核对记录

`RequireConfirm` 在锁内先校验会话属于该合并单且为 `pending`，然后原子地：
置该会话 `confirmed`，并把同一合并单下其余全部 `pending` 会话置 `revoked`。
两个 goroutine 并发确认两条待确认会话时，后到者看到的已是 `confirmed`（非待确认），
返回 `ErrNotPending`，因此并发确认只产生一条已确认会话。

核对记录（`go test ./... -count=1 -race -v`，2026-12-03）：

- `TestConcurrentConfirmLeavesSingleIdentity`：两条待确认会话并发确认，
  结果 confirmed=1、revoked=1，`-race` 无数据竞争告警，PASS。
- `TestRequireConfirmRevokesOtherPendingSessions`：确认一条后其余待确认同批撤销，
  `ListPending` 归零，PASS。
- `TestRequireConfirmOnlyOnce`：重复确认返回 `ErrNotPending`，已确认会话不会降回待确认，PASS。
- 全部 15 个既有用例通过，测试文件未改动。

## 取消合并前后的签发能力对照

| 阶段 | 旧账号（from） | 保留账号（to） |
| --- | --- | --- |
| 草稿（open 后） | 可签发 | 可签发 |
| 冻结中 | `ErrLoginBlocked`（`RejectNewLogin` 同样拒绝） | `IssueSession` 拒绝；`RejectNewLogin` 只开一条合并窗口会话 |
| 取消后 | 恢复签发 | 恢复签发 |
| 提交后 | 永久 `ErrLoginBlocked` | 恢复签发；已重绑会话只能走确认流程 |

取消只把合并单置为 `cancelled` 并解除签发冻结：已撤销会话保持撤销（撤销是终态，
`RevokeSession` 对重复撤销报 `ErrInvalidSession`），会话归属在冻结期从未被改写，
审计归属仍记在原账号；已提交的合并取消时报 `ErrMergeCommitted`。
