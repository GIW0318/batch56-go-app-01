# batch56-go-app-moderation-09

## 题面

复审会议纪要上，同一段内容挂着两个案件：甲案原判下架，乙案原判限流。会议推翻甲案后，值班同学按纪要执行，乙案的限流也被一起撤掉，作者信用分被误恢复；另一位作者对三个月前已被推翻的节点提申诉，工单居然还能流转。合规同事要求把两件事分开回答：推翻到底改了哪条链，旧节点还能不能继续申诉。请把复审推翻的裁决谱系与多案隔离做成可查的实现，位置在 gsb/batch56-go-app-moderation-09 的 moderation_overturn_lineage.go，类型 ModerationOverturnLineage，包名 task。

需要提供的入口：NewModerationOverturnLineage() *ModerationOverturnLineage、OpenCase(caseID, contentID, nodeID, outcome string) error、AppendDecision(caseID, nodeID, outcome string) (DecisionNode, error)、Overturn(caseID, nodeID, outcome string) (DecisionNode, error)、Review(caseID, nodeID string, upheld bool, outcome string) (DecisionNode, error)、CurrentDecision(caseID string) (DecisionNode, error)、FileAppeal(caseID, nodeID, appealID string) (Appeal, error)、Appeals(caseID string) []Appeal、Lineage(caseID string) ([]DecisionNode, error)、Cases(contentID string) []string、Snapshot() ([]byte, error)、Restore(payload []byte) error。

行为要求：
1. OpenCase 开案并写入序号 1 的原判节点，案件标识重复返回 ErrCaseExists；同一内容可以挂多个案件，按内容查询时按开案顺序返回案件标识。
2. AppendDecision 追加维持类节点，序号在案件内连续递增，当前生效指针移到新节点；旧节点保留且内容不改。
3. Overturn 追加推翻节点，把原当前节点标记为已被推翻并把指针移到新节点；被推翻节点仍留在原位可查，不覆盖、不删除，新追加的推翻节点自身即成为该案件的当前处置。
4. Review 处理一次复审：upheld 为真时追加维持节点、原节点保持生效；为假时按推翻处理，追加推翻节点并把原节点标记为已推翻。
5. CurrentDecision 返回案件当前生效节点，案件不存在返回 ErrCaseUnknown；每个案件的当前指针只能指向一个节点，返回的是节点快照，调用方改写返回值不能影响谱系。
6. FileAppeal 只受理针对当前生效节点的申诉，对旧节点的申诉返回 ErrAppealStale；申诉记录节点号与待处理状态。
7. 同一内容下多个案件互不影响：推翻一个案件的当前处置只改该案件的谱系与指针，其他案件的节点、指针与申诉记录都不动。
8. Lineage 按节点序号升序返回整个谱系，只追加不改写；节点序号在案件内保持连续，不因推翻重排，序号一旦分配也不回收。
9. Appeals 返回案件已登记的申诉；对当前节点的申诉与对旧节点的申诉在记录上能分清来源节点。
10. Snapshot 与 Restore 支持进程重启：恢复后当前指针、谱系节点与已推翻标记保持一致；载荷损坏返回 ErrInvalidSnapshot，不能恢复出半条谱系。

硬约束：谱系只追加，任何复审或推翻都不能改写既有节点的结论与序号；每个案件的当前生效指针唯一，指针移动与节点追加在同一次调用内完成，并发复审同一案件只能留下一个指针结果；推翻只作用于当前生效处置所属案件，不得跨案件回滚；读取谱系与追加节点可以并发发生，读方不得看到写了一半的节点。

交付口径：go test ./... 的 15 条检查全部通过；测试不改、不跳过、不按固定节点号写死。并发复审同一案件、以及重启后的指针一致性，请自行写小程序跑一遍；交付实现、跑测输出和一张当前指针与节点序号的对照表。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-moderation-09`，包名 `task`，源文件 `moderation_overturn_lineage.go`。
