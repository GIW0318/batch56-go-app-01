# batch56-go-app-catalog-08 / catalog_import_roots

模块路径：`gsb/batch56-go-app-catalog-08`
包名：`task`
实现文件：`catalog_import_roots.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-08` 导入实现）

## 题面

运营把上周的导入复盘贴在白板上：父行价格校验失败，子行照样落库，商品列表里多出一批没有父级的孤儿；同一份文件重导一遍，商品数量直接翻倍；还有一份文件里父子互相引用，跑了一夜也没结束。值班同学把三份文件的行号摊开，发现问题不在数据，而在导入按文件行号顺序逐行落库，既不看父子依赖，也没有重导口径。问题落在模块 `gsb/batch56-go-app-catalog-08` 的文件 `catalog_import_roots.go`，包名 `task`，核心类型 `ImportRootAtomicPlanner`，负责批次解析、依赖图、根级原子落库与重导幂等。

关键方法签名：
NewImportRootAtomicPlanner() *ImportRootAtomicPlanner
ParseBatch(batchID string, rows []ImportRow) (ParsedBatch, error)
BuildDependencyGraph(batchID string) (DependencyGraph, error)
ValidateRoot(batchID, rootRowID string) (RootValidation, error)
ApplyRootSubtree(batchID, rootRowID string) (RootResult, error)
ReportPartial(batchID string) (BatchReport, error)
ReimportBatch(batchID string, rows []ImportRow) (BatchReport, error)
RejectCycle(batchID string) ([]RejectedRoot, error)
ListRejected(batchID string) []RejectedRoot
CatalogCount() int
RevisionOf(businessKey string) (int, error)
SubtreeOf(batchID, rootRowID string) ([]ImportRow, error)

需要落地的行为：
1. 解析：ParseBatch 要求批次标识非空、行非空，行标识唯一且非空；重复行标识返回 ErrDuplicateRowID，缺项返回 ErrInvalidRow 或 ErrEmptyBatch。
2. 建图：BuildDependencyGraph 按父行关系建子表，父行为空的进根列表，父行不在本批次的进缺失父列表，父子互相引用或自引用归入环组。
3. 拓扑：批次内按依赖拓扑处理，父行先于子行；SubtreeOf 返回某根及其全部后代，顺序为父在前、同级按文件顺序。
4. 根校验：ValidateRoot 校验根行业务键非空、价格为正，并检查整棵子树；根行不合格、父行缺失或处于环中一律判无效并写明原因，无效根不落库也不计入成功根数。
5. 根级原子：ApplyRootSubtree 只在整棵子树校验通过时落库，任何一行不通过则整根不落库，失败不留下半棵子树；成功按根计数，返回落库行数与修订号。
6. 计数口径：CatalogCount 只统计已落库商品，被拒绝的根不贡献任何行；同一批次内每个根最多落库一次，重复应用同一根返回首次结果，不重复落库。
7. 拒绝清单：RejectCycle 把每个环组的代表行与每个缺失父行送入拒绝清单，写明原因；ListRejected 返回副本，坏根不阻塞同批次的好根。
8. 部分成功：ReportPartial 按根汇总已落库、已拒绝与待处理，给出全成功、部分成功或失败；待处理存在时状态为处理中。
9. 同一业务键在一个批次内出现两次且父行不同时，按行标识分别保留，落库时后到的一行按重复键拒绝整根，不静默合并。
10. 根行通过而某个子行校验失败时整根拒绝，子树一行不落库，成功计数仍以根为单位。
11. 重导指纹按子树内容计算，与文件行序无关：行序变化但内容一致只登记重复，不生成修订。
12. 重导：ReimportBatch 按根业务键与指纹判定，指纹相同登记重复且商品数量不变；指纹不同为该根生成新修订，更新标题、价格与行标识，修订号加一，不新增商品。

硬约束有两类：一是根级原子与拓扑顺序，父行先于子行、根失败整棵子树不落库；二是重导幂等，按业务键与内容指纹判定，指纹相同只登记重复，指纹不同才生成修订。第 9 至 11 条是这次复盘盯住的三处边界；跳过子行、按文件行号重建商品都算未通过。

复盘表以批次为行、以根为列，填上落库行数、拒绝原因与重导判定，坏根与好根并列可见；`go test ./...` 的记录贴在表后。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
