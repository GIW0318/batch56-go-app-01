# batch56-go-app-filevault-02

## 题面

夜里断网重连，两台客户端几乎同时来续传同一个文件：服务端给两边都开了会话，块位图各写各的，落盘时后面写入的块把前面的覆盖掉，文件校验不过。值班记录里还有一段：接管时把旧会话的位图整块复制过去，其中一个块的摘要其实已经对不上，新会话却把它当成已完成，重传永远补不到这个块。另一次是同一文件键一晚上反复易手七次，谁也说不清最后哪份位图算数。改动落在 gsb/batch56-go-app-filevault-02 的 filevault_session_takeover.go，类型 FilevaultSessionTakeover，包名 task。

需要提供的入口：NewFilevaultSessionTakeover(maxTakeovers int) (*FilevaultSessionTakeover, error)、OpenSession(fileKey, owner string, blockCount int) (UploadSession, error)、TakeOver(fileKey, owner string) (TakeoverResult, error)、InheritBlocks(sessionID string, verify func(index int, digest string) bool) (InheritResult, error)、SubmitChunk(sessionID string, index int, digest string) error、VerifyChunk(fileKey string, index int, digest string) bool、CloseSession(sessionID string) (int, error)、AbortSession(sessionID string) error、ListSessions(fileKey string) []UploadSession、Bitmap(fileKey string) []int、ChunkStatus(fileKey string, index int) string、TakeoverCount(fileKey string) int、ActiveSession(fileKey string) (UploadSession, bool)。

行为要求：
1. 建管理器时接管上限必须为正，否则返回 ErrInvalidConfig；上限按文件键各自计数，是硬顶。
2. 同一个文件键同一时刻只允许一个活跃会话：已有活跃会话时再开会话返回 ErrActiveSession，不能出现两个会话并行写同一文件的块。
3. 会话按代际编号，第一个会话为第 1 代，接管产生的新会话代际加一；ListSessions 按代际升序返回，状态取活跃、已冻结、已接管、已关闭、已放弃之一。
4. SubmitChunk 只接受活跃会话；块序号必须落在块数范围内，否则返回 ErrChunkRange；摘要为空返回 ErrInvalidChunk；同一会话内重复提交同一块返回 ErrChunkAlreadyConfirmed，位图不重复计。
5. Bitmap 返回活跃会话已确认与已继承的块序号，按序号升序；ChunkStatus 返回单个块的状态；两者都只看活跃会话。
6. TakeOver 必须串行：先把旧会话冻结为已接管并交出块位图，再开新会话；旧会话的候选块数由已确认与已继承的块得出，接管次数按文件键累加。
7. 接管次数达到上限后，TakeOver 返回 ErrTakeoverLimit，既不冻结当前会话也不产生新会话；要继续只能换一个文件键重新开始，新文件键的位图从空开始。
8. InheritBlocks 对旧会话的每个已确认块逐块调用校验函数，通过的块在新会话标记为已继承并保留原摘要，不通过的块留在待传状态、列入 Rejected，由新会话重新上传并从零计数。
9. 被接管方迟到的提交一律返回 ErrSessionTakenOver，不写盘、不改变新会话的位图；关闭后的会话提交返回 ErrSessionClosed，放弃后的会话返回 ErrSessionAborted。
10. CloseSession 要求全部块已确认或已继承，否则返回 ErrIncompleteUpload；收尾成功后会话转为已关闭并让出文件键，返回已确认块数。
11. AbortSession 只能放弃活跃会话，放弃后文件键重新可开；已确认块不保留，位图为空。
12. VerifyChunk 按活跃会话里保存的摘要比对，块未确认或摘要不符都返回 false，不改动任何状态。

硬约束：同一文件键的开会与接管必须串行，并发开会话只能有一个成功，块位图与接管计数在同一临界区更新；继承必须逐块校验，禁止整份复制旧位图；接管上限是硬顶，超过后不得通过任何路径绕过；被接管方按会话代际拒绝，迟到提交不能覆盖新会话已确认的块。

验收：go test ./... 跑完 15 条检查全部通过，测试与断言不得改动；并发开会话、接管上限与迟到提交请自行构造场景核对；交付实现、跑测记录与一页接管时序说明，只改本目录。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-filevault-02`，包名 `task`，源文件 `filevault_session_takeover.go`。
