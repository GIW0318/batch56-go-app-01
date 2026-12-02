# batch56-go-app-geo-07 / geo_transfer_merge

模块路径：`gsb/batch56-go-app-geo-07`
包名：`task`
实现文件：`geo_transfer_merge.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-07` 导入实现）

## 题面

运营交接班的记录本上写着同一件事的两种说法：一次从南区经中转站到东区的巡检，系统记了两条到达，销售按两条记录给客户打了两次电话；另一次跨区跑了整整一个下午，中途隔了六个小时，却被压成一条转移，时长算出来翻了一倍。交接时还发现，同一份上报补传了三遍，每次起止时刻都往后挪，越补越乱。值班同学把三条记录并排放，才发现系统既把「经过」当成了「到达」，又把「超时」当成了「同一次」。问题落在模块 `gsb/batch56-go-app-geo-07` 的文件 `geo_transfer_merge.go`，包名 `task`，核心类型 `GeoTransferMergeLedger`，负责跨区移动的合并、途经记录、超窗拆分与重复上报的幂等。

关键方法签名：
NewGeoTransferMergeLedger(window int64) (*GeoTransferMergeLedger, error)
RecordMove(moveID, subjectID, fromZone, toZone string, at int64) (Move, error)
MergeTransfer(subjectID string) ([]Transfer, error)
ListTransfers(subjectID string) []Transfer
Arrivals(subjectID string) []Arrival
SplitTransfer(transferID string, at int64) ([]Transfer, error)
ExplainPath(transferID string) (TransferPath, error)
CloseTransfer(transferID string) (Transfer, error)
GetTransferState(transferID string) (Transfer, error)
ReplayEvidence(transferID, evidenceID string, at int64) (Transfer, error)

需要落地的行为：
1. 建账要求合并窗口为正，零或负返回 ErrInvalidWindow。
2. 记录移动要求移动标识非空且不重复、对象与起止区非空、时刻为正、起止区不同；非法返回 ErrInvalidMove，重复移动标识返回 ErrDuplicateMove。
3. 合并按对象进行，只处理尚未合并的移动；没有待合并移动返回 ErrNoPendingMoves。
4. 相邻两跳满足上一跳终点等于下一跳起点、且时间差不超过窗口时并入同一条转移：起点取第一跳的起点，终点取最后一跳的终点，中间经过的区只记为途经。
5. 途经区不产生到达事件；一条转移只在终点生成一条到达，到达时刻取该转移的结束时刻。
6. 时间差超过窗口的两跳视为两次独立移动，分别成转移、分别产生到达。
7. 上一跳终点与下一跳起点不衔接时不得合并，即使时间差在窗口内也要拆成两条转移。
8. 合并结果按对象隔离，ListTransfers 只返回该对象的转移，创建顺序稳定，上报条数与合并后的转移条数可以分别核对。
9. 拆分要求拆分点严格落在转移起止之间，否则返回 ErrInvalidSplitPoint；拆分生成两条子转移，子记录保留原转移标识作为父引用，原转移转为已拆分。
10. 关闭只对已合并的转移生效，重复关闭返回 ErrTransferClosed；关闭后状态为 closed。
11. 证据重放按证据标识去重，只补充证据列表，不得改动起止时刻；转移不存在返回 ErrTransferNotFound。
12. 路径说明给出起点、终点、途经区、段数、起止时刻；状态查询返回转移副本。

硬约束有两类：一是同一次移动只产生一条转移，途经区不计到达；二是同一转移重复上报幂等，只补证据不改起止时刻。合并、拆分、关闭与取证都要能应对并发上报，不得出现同一移动被计两次。

中途折返的移动是否算一条转移，按起点与终点是否相同单独判定，不计入常规合并；第二跳恰好落在窗口边界时归前一次还是后一次，以窗口内合并优先为准。

复核时把一次跨三区移动的路径说明摊开：起点、途经、终点、到达事件各一行，旁边放一组超窗样例做对照，再附一条重复上报前后的起止时刻对照；`go test ./...` 的结果附在后面。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
