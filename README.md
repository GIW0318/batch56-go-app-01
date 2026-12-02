# batch56-go-app-catalog-01 / catalog_duplicate_merge

模块路径：`gsb/batch56-go-app-catalog-01`
包名：`task`
实现文件：`catalog_duplicate_merge.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-01` 导入实现）

## 题面

目录治理周会上，运营只放了一张截图：同一款茶叶的两份主档并排躺着，品牌、规格、条码完全一样，却各自挂着一个渠道。追问下去，问题不止这一对：仅凭标题相似，两份不同条码的商品被自动并成了一条，价格历史混在一起；上周合并掉的旧编码，这周又被新商品重新申请，历史订单全指到了错的商品上。几件事指向同一处：合并只改主档字段，编码去向没人管。问题落在模块 `gsb/batch56-go-app-catalog-01` 的文件 `catalog_duplicate_merge.go`，包名 `task`，核心类型 `DuplicateMasterMerger`，负责强弱键判定、主副档合并、映射迁移与编码墓碑。

关键方法签名：
NewDuplicateMasterMerger() *DuplicateMasterMerger
RegisterMaster(code, brand, spec, barcode, title, category string) (Master, error)
GetMaster(code string) (Master, error)
SetPendingOrders(code string, count int) error
ProposeCandidate(codeA, codeB string, at int64) (Candidate, error)
ClassifyStrongKey(candidateID string) (string, error)
QueueManualReview(candidateID string, at int64) (Candidate, error)
MergeMaster(candidateID string, at int64) (MergeRecord, error)
MigrateMappings(retiredCode string) (int, error)
RetireCode(code, intoCode string, at int64) (MergeRecord, error)
ResolveCode(code string) (string, error)
AddMapping(code, channel, externalID string) error
ListMappings(masterCode string) []ChannelMapping
AddPricePoint(code string, at, amount int64) error
ListPrices(masterCode string) []PricePoint
ListMerges() []MergeRecord
ListCandidates() []Candidate
Snapshot() ([]byte, error) 与 Restore([]byte) error

需要落地的行为：
1. 主档编码、品牌、规格、条码都必须有值，缺一返回 ErrInvalidCode；编码重复返回 ErrCodeExists；已转墓碑的编码不得再登记，返回 ErrCodeRetired。
2. 强键由品牌、规格、条码三者组成并整体比较，一致才算强键；标题与类目只作弱键提示，不参与强键判定。
3. ProposeCandidate 的两个编码必须都是有效主档，第一个作为主档候选、第二个作为副档候选；强键进入合并队列，状态 queued；弱键只登记为待人工，状态 suggested。
4. ClassifyStrongKey 按同一口径返回 strong 或 weak；候选不存在返回 ErrCandidateNotFound。
5. QueueManualReview 只接受弱键候选，把状态改成 manual；对强键候选调用返回 ErrNotWeakKey。
6. MergeMaster 只接受强键且仍在队列里的候选；弱键返回 ErrNotStrongKey，已合并或状态不符返回 ErrCandidateState，候选不存在返回 ErrCandidateNotFound。
7. 合并一次提交不可拆回：主档保持有效，副档改 merged 并记下并入的主档，副档的渠道映射、价格历史整体迁到主档，返回迁移条数。
8. 合并提交时写入墓碑：副档编码从此解析到主档，墓碑编码不可复用；同一候选重复提交须拒绝且不产生第二份墓碑。
9. ResolveCode 对有效编码返回自身，对墓碑编码返回主档，未知编码返回 ErrCodeNotFound；解析只读不改写。
10. 渠道同步可能迟到：AddMapping 允许写到已转墓碑的编码上，MigrateMappings 把该编码下残余的映射迁到主档并返回条数；对有效编码调用返回 ErrNotRetired。
11. ListMappings 按渠道名升序返回某主档的映射；ListPrices 按时间升序返回价格历史；ListMerges 按提交顺序返回合并记录；ListCandidates 按登记顺序返回候选。
12. 快照与恢复要保住主档状态、候选、映射、价格与合并记录；恢复后墓碑解析、迁移条数与合并记录同中断前一致。

硬约束有两类。一是强键与弱键的边界：强键完全一致才自动进合并队列，弱键只提示，不得仅凭标题相似自动合并。二是原子与不可逆：合并提交时主副档映射迁移与墓碑写入必须一次完成，墓碑永久解析到主档且不可复用，合并不可拆回，纠错只能新建主档。条码相同但品牌不同的两组主档如何归类、副档仍有未完成渠道订单时合并是否阻塞、墓碑编码在外部渠道仍被引用时的解析优先级，这三处口径题面不给定论，按选定做法实现并在一页说明里写清，前后自洽即可。

验收只看本题：强键相同的两份主档自动入队的记录，要求合并后只保留一个有效主档、副档映射与价格都落到主档；旧编码被新商品申请的处理结果，要求申请被拒且解析仍指向主档。15 条用例全过、测试不改不跳过是底线。另附一段文字，交代强弱键判定与墓碑迁移的先后。

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
