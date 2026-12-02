# 链头推进与断点标记写入顺序说明（一页）

模块 `gsb/batch56-go-app-audit-01`，实现文件 `audit_chain_splicer.go`，核心类型 `AuditChainSplicer`。

## 1. 每租户的状态

每个租户 `tenantID` 持有一份独立状态（`tenantState`）：

- `chain []chainNode`：已落链节点，按链接顺序排列；普通节点占序号 `Seq`，断点节点占区间 `[FromSeq, ToSeq]`，节点自带 `AuditEntry.Digest` 与 `PrevDigest`。
- `headDigest`：链尾摘要，即当前链头；空链为 `""`。
- `pending []AuditEntry`：悬挂区，**严格按到达顺序**保存（最旧到达在队首），用于上限淘汰；`ListPending` 返回时才按序号排序。
- `pendingByPrev map[prevDigest][]seq`：悬挂区按前驱摘要建的索引。
- `bySeq map[seq]AuditEntry`：租户内序号身份表，保证同租户同序号只有一条。
- `breaks []BreakRange`：已登记断点区间清单，按登记顺序排列。

整个 `AuditChainSplicer` 用一把 `sync.Mutex` 保护所有租户；所有公开入口都在临界区内完成读改写。

## 2. 普通条目的写入顺序（`Append` / `AppendBatch`）

1. 参数校验：租户号非空、摘要非空、`seq > 0`，否则分别包装 `ErrInvalidTenant` / `ErrDigestRequired` / `ErrInvalidSeq` 返回。
2. 加锁，取（或懒建）租户状态。
3. 断点区间判定：`seq` 落在任一已登记断点 `[FromSeq,ToSeq]` 内，直接返回 `ErrSeqBehindBreak`（需求 9：断点后的缺口迟到记录一律拒绝）。
4. 序号去重：`bySeq[seq]` 已存在则**原样返回第一条**（含其摘要、内容、状态），不新增节点、不二次计数、不动链头（需求 4、5）。
5. 链接判定：`PrevDigest == 当前链头` 则以 `StateAppended` 追加为链尾节点并把 `headDigest` 推进到该条摘要；否则以 `StatePending` 进入悬挂区，写入到达序切片与前驱索引，不丢弃、不提前计数（需求 2）。
6. 悬挂上限：插入后若 `len(pending) > maxPending`，循环取**到达序队首**（最旧到达，绝不按序号挑选）摘除，调用断点写入把该条 `seq` 转成 `[seq,seq]` 断点（需求 10）。

`AppendBatch` 先一次性校验整批，再在同一把锁内按切片到达序逐条走同一管线；但直接上链判定使用**批开始时捕获的链头** `batchHead`，因此批内后一条对前一条的链接（如用例中的 `seq3→seq1→seq2` 批次）也留在悬挂区，由 `AttachPending` 统一拼接，保证“批保持到达顺序、拼接严格按序号/链接顺序”。

## 3. 悬挂拼接顺序（`AttachPending`）

循环执行：通过前驱索引 `pendingByPrev[headDigest]` 取出所有 `PrevDigest == 当前链头` 的悬挂序号，取其中**序号最小**的一条（再由 `bySeq` 取条目）；从到达序切片与前驱索引摘除，状态置 `StateSpliced`，追加到链尾并推进 `headDigest = 其 Digest`，计数加一；然后用新链头继续查索引，直到没有任何可链接候选。一次调用即可沿 `d1→d2→d3…` 连续推进多级；若两个悬挂条目争用同一前驱，序号小的先拼，序号大的链接不成立则继续悬挂，不会跳号。

## 4. 断点标记与链头推进的写入顺序（重点）

`MarkBreak`（带显式 `reason`，空原因返回 `ErrReasonRequired`）与 `FillGap`（区间非法返回 `ErrInvalidRange`，返回覆盖序号个数 `ToSeq-FromSeq+1`）都走同一个 `writeBreakLocked`，在**同一临界区**内按以下逻辑顺序提交：

1. 生成断点标记摘要 `markerDigest`（SHA-256 派生，带租户、起止序号、原因、单调计数器与当前链头，保证唯一）。
2. 构造标记条目：`State=StateBreak`、`Seq=FromSeq`、`PrevDigest = 当前 headDigest`——即标记先接在旧链尾之后，成为新的链尾节点。
3. 把标记节点 `append` 进 `chain`。
4. 把 `BreakRange{FromSeq,ToSeq}` `append` 进 `breaks` 清单。
5. **最后**赋值 `headDigest = markerDigest`：链头推进是整个断点写入的线性化点。
6. 清理悬挂区中序号落在该区间内的条目（缺口对应的悬挂记录被唯一补救标记取代）。

因为步骤 3–5 都在同一把互斥锁内，且 `VerifyRange` / `Head` / `ListPending` / `Snapshot` 也要拿同一把锁，外部观察者要么看到“旧链头 + 旧断点清单”，要么看到“新标记节点 + 新断点区间 + 新链头”的完整一致状态，绝不会读到链头已换而断点清单尚未登记（或反过来）的半更新结果。硬约束要求的“断点标记写入与链头推进原子完成、验证读到的链头与断点清单不能半更新”由此保证。

## 5. 断点之后的链延伸

断点标记本身是链上节点，其摘要参与后续哈希链接：标记之后的正常条目只要 `PrevDigest == markerDigest` 就经第 2 节步骤 5 直接上链，链从标记继续延伸（`TestMarkBreakAppendsMarkerAndChainContinues` 与场景 3 均验证 `d1,d2 → 断点[3,3] → d4(prev=marker)`）。

## 6. 核验与快照

- `VerifyRange(t,from,to)`：区间非法（`from<=0` 或 `to<from`）返回 `ErrInvalidRange`；未知租户返回 `ErrTenantNotFound`。`Count` 只统计链上序号落在区间内的**普通条目**（悬挂条目不提前计数，断点标记不计普通条）；`Breaks` 返回与区间相交的断点清单；`FirstDigest/LastDigest` 按链顺序取与区间相交的首、尾节点摘要。
- `Snapshot` 以带 magic/version 的 JSON 序列化全部租户的链节点（含断点 span）、链头、悬挂区（到达序）、断点区间与标记计数器；`Restore` 校验 magic/version 后整体替换状态并重建前驱索引与序号表。恢复后追加、超限淘汰与 `AttachPending` 的结果与中断前逐字节一致（演示场景“快照/恢复一致性”双侧 DeepEqual 断言通过）。

## 7. 复现与验收结果

```bash
go build ./... && go vet ./...
go test ./... -count=1          # tests/ 下 15 条用例全部 PASS
go run ./cmd/acceptance         # 300 乱序 / 重复序号 / 缺口断点 / 上限与快照 共 51 项断言
bash scripts/acceptance.sh       # 上述全套并落盘 artifacts/
```

关键实测数字见 `artifacts/acceptance-report.txt` 与 `artifacts/acceptance-summary.md`：300 条固定乱序追加后一次拼接 298 条，`VerifyRange(1,300)` 为 `Count=300 Breaks=0 First=d001 Last=d300 Head=d300`；重复序号（含跨批）始终返回首条；缺口 `MarkBreak(3,3)` 断点 `[{3,3}]`、标记/链头 `brk111fa1d1cb690a3d`，续链后 `Head=d4`。
