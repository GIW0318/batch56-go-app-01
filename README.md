# batch56-go-app-session-09

## 题面

账号安全复盘会上，客服把三张工单并排贴出：两个账号合并生效后，被并入账号的旧会话仍能下单；用户在两端各点了一次确认，两端都保留着有效身份；合并窗口里新登录还落在旧账号。安全同学补充说，合并取消过一次，之前已经撤销的会话又冒了出来，审计也说不清它原先属于谁。合并会话收敛落在 gsb/batch56-go-app-session-09 的 session_account_merge.go，类型 AccountMergeSession，包名 task。

需要提供：NewAccountMergeSession() *AccountMergeSession、OpenMerge(mergeID, fromAccount, toAccount string) (Merge, error)、FreezeTarget(mergeID string) error、RebindSessions(mergeID string) ([]Session, error)、RequireConfirm(mergeID, sessionID string) (Session, error)、CommitMerge(mergeID string) (int, error)、RejectNewLogin(mergeID, accountID string) (Session, error)、ListPending(mergeID string) []Session、CancelMerge(mergeID string) error、IssueSession(accountID, deviceID string) (Session, error)、SessionState(sessionID string) (Session, error)、RevokeSession(sessionID string) error、MergeState(mergeID string) (string, error)。

行为与边界：
1. 合并单号、被并入账号、保留账号都不得为空，两个账号必须不同；同一合并单号只能开一次，任一方已在另一张未结合并单里时拒绝新单，已取消的单不再占位。
2. 草稿态可签发普通会话；FreezeTarget 把合并单置为冻结，并冻结双方的新会话签发，重复冻结报错且不改变已冻结状态。
3. 冻结期内 IssueSession 对两个账号都返回拒绝；RejectNewLogin 对旧账号拒绝，对保留账号只开一条合并窗口会话，其他账号不属于本合并单。
4. RebindSessions 在冻结期给出将重绑定到保留账号的会话清单，供提交前核对，不改变会话归属与状态，清单按会话标识稳定排序。
5. CommitMerge 在一次提交里完成重绑定与生效：旧账号的全部有效会话改挂保留账号并置待确认，返回重绑条数，已撤销会话不参与重绑。
6. 合并生效后旧账号永久停止签发；保留账号恢复签发，但已重绑的会话只能走确认流程，不能直接当作普通有效会话使用。
7. ListPending 只列合并单下待确认的会话，保留账号原有会话与冻结期新开的合并窗口会话不进入待确认，已确认或已撤销的也不在列。
8. RequireConfirm 只接受待确认会话；确认一条后，同一合并单其余待确认会话统一撤销，不留下第二份有效身份，撤销动作与确认同批完成。
9. 同一会话只能确认一次，重复确认或对非待确认会话确认报错；已确认会话不能被降回待确认，也不能被重新绑定到另一个账号。
10. 用户在待确认会话里发起支付时，合并提交与支付的先后由提交时刻裁决，提交完成后的会话不得再按旧身份结算，未完成的支付随会话撤销一并拦截。
11. 同一物理设备同时持有两个账号会话时，重绑定以设备上最后确认的那条为准，另一条按冲突撤销，不得出现双主或两条都待确认。
12. CancelMerge 只对冻结中的合并单生效；取消后双方恢复签发能力，但已撤销的会话保持撤销，审计归属仍记在原账号，已提交的合并不能取消。

硬约束：重绑定、置待确认与合并生效必须在同一把锁的同一提交里完成，提交过程中不得出现旧账号仍有效、新归属未落的中间可见态；确认与统一撤销串行，并发确认只能产生一个已确认会话；已撤销会话不因取消或回滚恢复；会话归属变更只发生在提交内，重绑定清单本身不落库。

交付合并会话实现与一份一次提交的时序说明，附上并发确认后仍只有一份有效身份的核对记录，以及取消合并前后的签发能力对照；go test ./... 的既有检查须全部通过，测试文件保持原样。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-session-09`，包名 `task`，源文件 `session_account_merge.go`。
