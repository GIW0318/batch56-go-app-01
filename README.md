# batch56-go-app-audit-01 / audit_chain_splicer

模块路径：`gsb/batch56-go-app-audit-01`
包名：`task`
实现文件：`audit_chain_splicer.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-01` 导入实现）

## 题面

季度审计的问询单上只有一条结论，没有过程：某租户当天的客服改单与财务付款都写进了同一条链，可前后两条记录的摘要接不上，中间那段既找不到条目，也说不清是漏记还是乱序。客服后来补传了三条迟到的操作记录，系统把它们全数退回；同一租户同一序号的记录被重复写入两次，验证报告里却只显示一条通过。问题落在模块 `gsb/batch56-go-app-audit-01` 的文件 `audit_chain_splicer.go`，包名 `task`，核心类型 `AuditChainSplicer`，负责按租户分链、前驱悬挂、序号拼接与断点标记。

需要落地的公开入口：

NewAuditChainSplicer(maxPending int) *AuditChainSplicer
Append(tenantID string, seq int64, digest, prevDigest, payload string) (AuditEntry, error)
AppendBatch(tenantID string, entries []EntryInput) ([]AuditEntry, error)
AttachPending(tenantID string) (int, error)
FillGap(tenantID string, fromSeq, toSeq int64) (int, error)
MarkBreak(tenantID string, fromSeq, toSeq int64, reason string) (AuditEntry, error)
VerifyRange(tenantID string, fromSeq, toSeq int64) (RangeReport, error)
Head(tenantID string) (string, error)
ListPending(tenantID string) []AuditEntry
Snapshot() ([]byte, error) 与 Restore([]byte) error

行为要求：

1. 每条条目带本租户的前驱摘要与租户内序号，序号从 1 起；租户号为空、摘要为空、序号非正都要拒绝。
2. 写入按到达顺序处理：前驱摘要等于当前链头的条目直接上链，对不上的进悬挂区，既不丢弃也不提前计数。
3. 悬挂区按前驱摘要索引，前驱到达后由 AttachPending 按序号顺序一次性拼接，一次调用可以连续推进多级。
4. 同一租户同一序号重复写入只返回原条目，不建第二条，也不二次计数；链头摘要保持不变。
5. 同一序号的重复写入跨越两批追加时同样只保留第一批的那条，后一批不得改写原条目的摘要与内容。
6. 无法补齐的缺口用 MarkBreak 在链尾写断点标记，标记带明确的起止序号和原因，原因为空要报错。
7. FillGap 把一段确认补不回来的序号区间一次性登记为断点，返回覆盖的序号个数，并推进链头。
8. 断点标记自身参与后续摘要：标记之后的正常条目必须以标记摘要为前驱，链才能继续延伸。
9. 断点标记之后，原缺口对应的悬挂条目再到达一律拒绝，链上只留一条补救记录。
10. 悬挂区有条数上限，超限时按到达时间最旧的条目先转成断点，不静默丢弃，也不改按序号挑选。
11. VerifyRange 按区间返回普通条目数、断点清单与区间首尾摘要；区间非法要报错，未知租户也要报错。
12. 快照与恢复要保住各租户的链、链头、悬挂区与断点区间；恢复后继续追加和拼接的结果与中断前一致。

硬约束有两类：一是同一租户同一序号只保留一条、悬挂拼接严格按序号顺序，断点标记写入与链头推进必须原子完成，验证读到的链头与断点清单不能是半更新的；二是悬挂区有条数与驻留上限，超限转断点而不是丢弃，快照恢复后悬挂条目与断点区间一起还原。第 4、9、10 条按上述口径处理，不得靠拒绝乱序写入或清空悬挂区来回避。

验收只看本题：给出一次 300 条乱序追加的区间核验结果，要求断点为零、条数与请求区间一致；再给出一次重复序号写入与一次无法补齐缺口的验证清单，标明断点区间与链头摘要；跑 `go test ./...` 时 15 条用例全过，测试不改、不跳过；另附一页说明链头推进与断点标记的写入顺序。

## 运行方式

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

## 交付物与验收

- 实现：`audit_chain_splicer.go`（包 `task`，`AuditChainSplicer` 全部公开入口）。
- 验收演示：`cmd/acceptance/main.go`，覆盖 300 条乱序追加零断点核验、重复序号（含跨批）、`MarkBreak`/`FillGap` 缺口清单、悬挂上限转断点与快照恢复一致性；运行 `go run ./cmd/acceptance`。
- 一键验收：`bash scripts/acceptance.sh`（构建 + vet + 15 条用例 `-v` + 演示，日志落 `artifacts/`）。
- 链头推进与断点标记写入顺序说明：`CHAIN_WRITE_ORDER.md`（一页）。
- 本次实测结果：`artifacts/acceptance-summary.md` 与原始输出 `artifacts/acceptance-report.txt`、`artifacts/go-test-15.log`。
