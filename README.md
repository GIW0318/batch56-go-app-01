# batch56-go-app-audit-08 / audit_shard_merger

模块路径：`gsb/batch56-go-app-audit-08`
包名：`task`
实现文件：`audit_shard_merger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-08` 导入实现）

## 题面

季度交接班那天，三份分片审计清单摊在会议桌上：甲片从第 1 条交到第 40 条，乙片只交到第 22 条，丙片整段没有交；汇总表却把 1 到 60 条凑成了一份完整记录，缺的那截被临时补了两条说明。复核时又发现，同一批段落在两次汇总里的顺序对不上，一条跨片同刻的操作一会儿在前一会儿在后；想追查缺的那一段，结果里没有任何缺口标记。范围是模块 gsb/batch56-go-app-audit-08 的 audit_shard_merger.go，包名 task，类型 AuditShardMerger，负责分片登记、段封存、区间合并与缺口标注。

公开入口：
NewAuditShardMerger(policy MergePolicy) *AuditShardMerger
RegisterShard(shardID string) error
AppendEntry(shardID, subject, payload string, timestamp int64) (AuditEntry, error)
SealSegment(shardID string, fromSeq, toSeq int) (Segment, error)
Merge(req MergeRequest) (MergeResult, error)
ReplayMerge(req MergeRequest) (MergeResult, error)
GetCoverage(shardID string) ([]SeqRange, error)
ListGaps(resultID string) ([]Gap, error)
ExplainOrder(resultID string) (OrderReport, error)

要落地的行为：
1. 分片标识非空且不重复，重复登记返回 ErrShardExists，空标识返回 ErrInvalidShard；片内条目按序递增并记录全局入链序号，摘要由内容确定。
2. 封段区间从 1 起、末位不越过链尾，段记录首尾摘要与条数；重复封同一区间返回原段，与已封段交叠返回 ErrSegmentOverlap，越界返回 ErrInvalidRange。
3. 只有封存段能参与合并：引用未封区间返回 ErrSegmentNotSealed，首尾摘要与段记录不符返回 ErrSegmentDigestMismatch，引用不存在的分片返回 ErrUnknownShard。
4. 合并请求声明目标区间并逐片提供覆盖段，同一段被重复引用返回 ErrDuplicateSegment；单次合并的段数与条目数各有上限，超出返回 ErrMergeTooLarge，不得只做一部分后继续。
5. 合并先逐片校验段首尾摘要与片内序号连续，缺片或缺段时不得补造条目，结果标为不完整并逐条列出缺口；已被覆盖的条目照常进入结果，不能因为不完整就整份作废。
6. 缺整片记 missing_shard，片内缺段记 missing_segment，缺口按片与入链区间成段列出，ListGaps 与结果里的缺口一致，重放同一请求时缺口清单不得漂移。
7. 合并结果排序按全局入链序号，不按分片号；跨片同刻条目以入链序定先后，两次合并同一段集合得到同一顺序。
8. 同一段集合重复合并与重放返回同一份结果标识，不生成第二份结果；结果标识由目标区间与段摘要共同决定，与请求里段的排列顺序无关。
9. 结果只读：ResultEntries 与 ListGaps 返回副本，改动副本不影响已存结果，也不改变后续重放的输出。
10. GetCoverage 返回已封存的连续区间，相邻段并成一段、中间断开的分成两段；ExplainOrder 给出排序策略、条数、首尾入链序号与是否跨片。
11. 未封段被提前消费、缺口被补造条目、结果按分片号排序、同段集合产出两份结果，这四种情况都必须被拒绝或在结果里显式暴露，不能静默通过。

硬约束：只有封存段可参与合并，段集合重复合并按摘要幂等；缺口必须显式列出且不得补造；排序只认入链序，不按分片号；单次合并的段数与条目数受硬顶，超限直接报错，不做部分合并。

复核材料要能直接对着清单看：缺口位置、实际条数、跨片顺序三列，加上同一段集合重放前后的结果标识与缺口清单，缺段不许用说明条目补。go test ./... 的输出一并附上，实现只用标准库。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
