# batch56-go-app-workflow-02

## 题面

主管休假前把一批单据交给同事，回来发现两件怪事：一件被同事转给了第三人，链条越拉越长；另一件一直没人处理，凭据到期后系统直接把它标成通过。财务翻签署记录只看到一个名字，既没有代理人也没有被代理人，事后责任落不下来。人事要求把两类委派分开：转签是永久换人，代理只是临时帮办，决定必须两个名字都在场。改动落在 gsb/batch56-go-app-workflow-02 的 workflow_delegate_guard.go，类型 WorkflowDelegateGuard，包名 task。

需要提供的入口：NewWorkflowDelegateGuard() *WorkflowDelegateGuard、Submit(todoID, approver string, at int64) (Todo, error)、Transfer(todoID, from, to string, at int64) (Todo, error)、GrantProxy(principal, agent string, expiresAt int64) (ProxyGrant, error)、ActAsProxy(todoID, agent, decision string, at int64) (Decision, error)、Decide(todoID, approver, decision string, at int64) (Decision, error)、RevokeProxy(grantID string, at int64) error、ListProxied(principal string) []Todo、ReclaimOnExpiry(principal string, at int64) ([]string, error)、ExplainSigner(todoID string) (Decision, error)、RejectChain(todoID, agent, to string, at int64) error、Annotate(todoID, agent, text string, at int64) error、Grants(principal string) []ProxyGrant、ActiveGrant(principal string, at int64) (ProxyGrant, bool)、Todo(todoID string) (Todo, error)。

行为要求：
1. 建单要求单号与审批人都非空、时间点为正，否则返回 ErrInvalidTodo；单号重复返回 ErrDuplicateTodo。新单状态为待处理、模式为直接办理。
2. Transfer 只能由当前审批人发起，且单据尚未决定；转签后受理人换成目标人、模式记为已转签，原审批人彻底失去该单，之后由原审批人提交决定返回 ErrNotAssignee。
3. 代理凭据要求签发人、代理人非空、到期时刻为正，否则返回 ErrInvalidGrant；同一位被代理人同时只能有一张有效凭据，重复签发返回 ErrProxyExists。
4. ActAsProxy 只对凭据覆盖的待办生效：凭据按被代理人与代理人配对查找，找不到返回 ErrNoProxy；凭据被撤销返回 ErrProxyRevoked；到达或越过到期时刻返回 ErrProxyExpired，且不通过、不改单。
5. 代理做出的决定同时记录被代理人与代理人两个名字，模式记为代理办理，签署时刻取提交时刻；ExplainSigner 返回同一条决定，未决定返回 ErrNotDecided。
6. 代理人不得把待办再转签给第三人，深度固定为一：RejectChain 对正在代理的人返回 ErrProxyChain，对不在代理关系里的人返回 ErrNoProxy。
7. 凭据到期后，未处理的待办由 ReclaimOnExpiry 收回被代理人：受理人保持原审批人不变、状态仍是待处理、模式回到直接办理，绝不自动通过；名单按单号升序返回。
8. 到期归还后，代理人此前留下的处理意见对原审批人只读展示：意见随单保存、顺序不变，归还本身不改写、不删除任何一条意见。
9. 撤销凭据立即生效，之后的新决定一律返回 ErrProxyRevoked；撤销不影响已经做出的双签决定，签署记录仍按原样可查。
10. 代理期间代理人擅自再转签被拒后，不得产生新的待办，也不得改变原单的受理人。
11. ListProxied 列出某位被代理人名下待处理且处于代理关系的单，按单号升序；Annotate 只接受该代理人的有效凭据，文本为空返回 ErrInvalidNote。
12. 同一张单只会有一条决定：并发提交时只有一个成功，其余返回 ErrTodoDecided；Todo 返回的单据副本包含全部意见，调用方修改副本不影响内部记录。

硬约束：代理深度固定为一，任何路径都不得把代理关系接到第二层；决定必须双签，缺任一方都不算有效决定；凭据到期只归还待办、不自动通过，到期判定以绝对时刻为准；撤销立即拒绝新决定，已产生的签署记录不可改写。

验收：go test ./... 的 15 条检查全部通过，不得跳过或按样例硬编码；凭据到期与撤销的先后、并发提交同一单据请自行核对；交付实现与跑测输出，另附双签字段说明，范围限本目录。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-workflow-02`，包名 `task`，源文件 `workflow_delegate_guard.go`。
