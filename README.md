# batch56-go-app-catalog-02 / catalog_price_versions

模块路径：`gsb/batch56-go-app-catalog-02`
包名：`task`
实现文件：`catalog_price_versions.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-02` 导入实现）

## 题面

定价评审会上，商品运营把价格版本表、预约改价单和订单快照并排放在投影上：同一个 SKU 同时挂着两个当前价，客服按其中一个报了价；预约改价撤销时，正在生效的旧价也被一起撤掉，前台直接显示无价；更离谱的是一张上周的订单，金额被这周的新价改写，财务对账差了整整一截。技术同学补充，两个同事同时发布同一 SKU 的版本，区间互相覆盖，谁后写谁生效。问题落在模块 `gsb/batch56-go-app-catalog-02` 的文件 `catalog_price_versions.go`，包名 `task`，核心类型 `PriceEffectiveQueue`，负责价格版本预约、区间校验、到点生效、预约撤销与订单快照。

关键方法签名：
NewPriceEffectiveQueue() *PriceEffectiveQueue
SchedulePrice(skuID string, version int, price int64, from, to, now time.Time) (PriceVersion, error)
ValidateWindow(skuID string, from, to time.Time) error
PublishDue(skuID string, now time.Time) ([]PriceVersion, error)
CancelScheduled(skuID string, version int) (PriceVersion, error)
ResolveAt(skuID string, at time.Time) (PriceVersion, error)
SnapshotForOrder(orderID, skuID string, at time.Time) (OrderPriceSnapshot, error)
OrderSnapshot(orderID string) (OrderPriceSnapshot, bool)
CompareVersions(skuID string, versionA, versionB int) (VersionDiff, error)
ListEffective(skuID string, now time.Time) []PriceVersion
ListScheduled(skuID string, now time.Time) []PriceVersion
VersionAt(skuID string, version int) (PriceVersion, bool)

需要落地的行为：
1. 预约价格要求 SKU 标识非空、版本号为正且大于该 SKU 已有版本号、价格非负，违反分别返回 ErrInvalidSKU、ErrVersionOrder、ErrInvalidPrice；同一版本号重复登记返回 ErrVersionExists。
2. 生效区间按左闭右开处理，终止时刻为空表示开放区间；起始不早于终止、或起始早于当前时刻，返回 ErrInvalidWindow。
3. 同一 SKU 的价格区间不得重叠：预约新版本或单独校验窗口时，与任何未撤销版本相交都返回 ErrWindowOverlap；首尾相接不算重叠。
4. PublishDue 只处理起始时刻已到的预约版本，未到点的保持 scheduled；若该版本的生效区间已经整体过去，则直接记为 expired，不留在生效列表。
5. 发布按版本号升序返回本次处理掉的版本；同一 SKU 重复发布不重复返回，也不重复切换状态。
6. 新版本生效时，区间已经结束的旧版本转为 expired；同一时刻最多只有一个版本处于 effective，任何时刻解析结果唯一。
7. CancelScheduled 只撤销尚未生效的版本，撤销后当前生效价不变；对已生效版本返回 ErrVersionEffective，对已过期或已撤销版本返回 ErrVersionNotScheduled，未知版本返回 ErrVersionNotFound。
8. ResolveAt 按左闭右开区间返回覆盖该时刻的唯一版本，起始时刻算命中、终止时刻不命中；没有版本覆盖返回 ErrNoEffectivePrice；已撤销版本不参与解析。
9. SnapshotForOrder 按下单时刻解析版本并写入不可变快照，订单标识为空返回 ErrInvalidOrder；同一订单标识重复下单返回首次快照，不因后续改价或时间变化而改写。
10. 订单快照写入后，后续新版本生效、预约撤销或区间过期都不回溯订单金额；新订单按各自下单时刻取价，不同订单可以落在不同版本上。
11. CompareVersions 返回两个版本的金额、起始与终止差异标记；任一版本不存在返回 ErrVersionNotFound；ListEffective 只列出当前 effective 版本，ListScheduled 只列出 scheduled 版本，均按版本号升序。
12. 同一 SKU 的预约与发布串行：并发发布同一 SKU 时版本按版本号顺序切换，不出现两个 effective 版本，也不出现区间被覆盖；并发预约不得产生重叠区间。

硬约束有四类：同一 SKU 的价格区间不得重叠、边界按左闭右开；未来版本只在生效时刻切换，撤销只作用于未生效版本；订单快照按下单时刻解析、后续改价不回溯；同一 SKU 的发布串行且版本号单调。第 2、3、6、9 条按上述口径处理。

同一 SKU 三个连续版本画成时间轴，标明各自生效与失效时刻、两次下单落在哪一段，另附撤销预约前后当前价的对照。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
