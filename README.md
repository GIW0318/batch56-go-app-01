# batch56-go-app-catalog-06 / catalog_bundle_split

模块路径：`gsb/batch56-go-app-catalog-06`
包名：`task`
实现文件：`catalog_bundle_split.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-06` 导入实现）

## 题面

商品结构评审会上，运营把组合商品的主档、刚拆出的子 SKU 列表和一张三个月前的历史订单摆在一起。组合里某个组件上周改价，子 SKU 的售价跟着变了；历史订单点开退款，售后对象从组合变成了子 SKU，仓库不知道该退哪一件；同一个组合还被拆了两次，生成两套编码。问题落在模块 `gsb/batch56-go-app-catalog-06` 的文件 `catalog_bundle_split.go`，包名 `task`，核心类型 `BundleSplitPlanner`，负责组合登记、拆分规划、子 SKU 派生、价格快照与历史订单解析。

关键方法签名：
NewBundleSplitPlanner(opts PlannerOptions) (*BundleSplitPlanner, error)
RegisterBundle(bundleID string, components []ComponentRef) (Bundle, error)
RegisterLegacyOrder(orderID, bundleID string, at int64) (LegacyOrder, error)
RepriceComponent(componentID string, price int64) (ComponentPrice, error)
ReviseComponentAttributes(componentID string, attrs map[string]string) (ComponentRef, error)
SnapshotComponentPrice(bundleID string) (PriceSnapshot, error)
PlanSplit(bundleID string, at int64) (SplitPlan, error)
DeriveChildSKU(bundleID, componentID string) (ChildSKU, error)
CommitSplit(bundleID string) (SplitResult, error)
RetireBundle(bundleID string) (Bundle, error)
ResolveLegacyOrder(orderID string) (LegacyResolution, error)
ListChildren(bundleID string) []ChildSKU
BundleState(bundleID string) (Bundle, error)
SplitPlanOf(bundleID string) (SplitPlan, bool)
ListBundles() []Bundle
ChildSKUOf(bundleID, componentID string) (ChildSKU, bool)

需要落地的行为：
1. 建规划器要求组件上限为正，否则返回 ErrInvalidOptions。
2. RegisterBundle 要求组合号非空、组件清单非空、组件号与组件编码非空且不重复、数量为正、价格非负，重复组合返回 ErrBundleExists，超上限返回 ErrTooManyComponents，其余非法返回 ErrInvalidBundle 或 ErrInvalidComponent；登记后组合为在售态、拆分序号为零。
3. 登记与查询都返回副本：调用方改写传入的组件切片或属性表，不得影响已存组合；改写返回值的属性表，同样不得回写。
4. SnapshotComponentPrice 在首次调用时冻结组合内各组件的当前价格并分配快照序号，重复调用返回同一份快照；之后 RepriceComponent 只改组件现价，不改已冻结快照。
5. PlanSplit 要求组合已有价格快照，否则返回 ErrPriceNotSnapshotted；首次调用生成拆分单并记录快照序号与拆分时刻，组合转拆分中；重复调用返回原拆分单，不重新生成。
6. DeriveChildSKU 为每个组件分配全新的子 SKU 编码，不得复用组件编码；子 SKU 继承拆分时刻的属性与数量，价格取快照价，初始为待上架；同一组件重复派生返回同一子 SKU。
7. 组合拆分时若某个组件已停售，仍要为它生成子 SKU，但子 SKU 标记停售待处理，不得因此跳过其它组件的子 SKU。
8. 子 SKU 上架前组件属性又被修改时，子 SKU 仍保持拆分时刻的属性，不在生成之后被组件新属性覆盖。
9. CommitSplit 一次生成全部子 SKU 并把组合转为已退役只读；重复提交返回同一结果且子 SKU 不翻倍，并提交只能得到一套子 SKU；退役组合的规划与拆分返回 ErrBundleRetired，退役未知组合返回 ErrBundleNotFound，重复退役保持原状。
10. RegisterLegacyOrder 在登记时捕获组合的组件与价格快照；拆分完成后 ResolveLegacyOrder 仍按组合快照解析，结果标明为组合（ResolvedAs 取 bundle），行里是组件编码而不是子 SKU 编码；历史订单的部分退款也按组合快照分摊，不改指子 SKU；未知订单返回 ErrOrderNotFound，重复登记返回 ErrOrderExists，未知组合返回 ErrBundleNotFound。

硬约束有四类：一是子 SKU 必须使用新编码并继承组件属性；二是子 SKU 价格取拆分时刻快照，不随组件后续改价漂移；三是历史订单继续解析组合快照，不重定向到子 SKU；四是同一组合只拆分一次，重复规划与提交幂等，拆分后组合只读。第 7、8、10 条按上述口径处理，不得用复用组件编码或把历史订单改指子 SKU 来替代。

复核时把拆分前后的组件价格、子 SKU 编码与历史订单解析摊在一页上，逐行核对没有价格漂移与对象错位；在模块目录跑通 go test ./...，并附一份子 SKU 派生与快照对照表。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
