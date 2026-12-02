# batch56-go-app-catalog-07 / catalog_variant_matrix

模块路径：`gsb/batch56-go-app-catalog-07`
包名：`task`
实现文件：`catalog_variant_matrix.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-07` 导入实现）

## 题面

商品结构评审会上，同一款鞋的属性轴增删过两次，前台变体数量与仓库编码表对不上：新增一个颜色后该出的规格没出，删掉一个尺码把三个月前卖过的变体直接删了，历史订单点进去查不到商品；更糟的是每次重算矩阵，所有变体编码重新生成，对接的渠道全部要重新映射。问题落在模块 `gsb/batch56-go-app-catalog-07` 的文件 `catalog_variant_matrix.go`，包名 `task`，核心类型 `VariantMatrixBuilder`，负责属性轴声明、矩阵生成、增删差异、墓碑与稳定编码。

关键方法签名：
NewVariantMatrixBuilder(productID string) (*VariantMatrixBuilder, error)
DeclareAxes(axes []Axis) error
GenerateMatrix() ([]Variant, error)
DiffMatrix(axes []Axis) (MatrixDiff, error)
StabilizeCode(values []string) (string, error)
RetireVariant(code string) (Variant, error)
PublishMatrix() (MatrixVersion, error)
ResolveLegacyVariant(code string) (Variant, error)
ListVariants() []Variant
ListRetired() []Variant
SetVariantPrice(code string, price int64) error
SetVariantStock(code string, stock int64) error
RecordSale(code string, qty int64) error

需要落地的行为：
1. 建矩阵要求商品标识非空，否则返回 ErrInvalidProduct。
2. 声明属性轴要求至少一根轴、轴名非空且不重复、每根轴的取值非空且同轴内不重复；非法取值返回 ErrInvalidAxis，重名轴返回 ErrDuplicateAxis。
3. 生成矩阵按已声明轴的取值做笛卡尔积，数量等于各轴取值数之积；没有声明轴返回 ErrNoAxes。
4. 编码由商品标识与按轴顺序拼接的取值派生，同一商品、同一组取值在任何一次生成中得到同一编码；取值个数与轴数不符或取值为空返回 ErrInvalidVariant。
5. 重复生成保留已有变体的编码、价格、库存与销售数量，只补新增组合，不重建已有变体。
6. 差异计算只比对新增与退役：提案中多出的组合列入新增，现有在售组合中缺席的列入退役，其余列入不变；差异计算不修改任何变体。
7. 新增一个属性值只新增对应组合，已有变体的编码与数据不变。
8. 退役把变体转为墓碑并保留编码、价格、库存与销量；重复退役返回 ErrVariantRetired，未知编码返回 ErrVariantNotFound；不提供物理删除。
9. 已产生销售的变体退役后仍可解析：ResolveLegacyVariant 对墓碑同样返回，历史订单凭编码还能取到商品。
10. 发布把当前在售变体记为一个版本，旧版本标记为已替代但旧版本变体继续可解析；同一集合重复发布返回 ErrNothingToPublish，没有在售变体返回 ErrNoVariants。
11. 价格与库存只能改在售变体，墓碑返回 ErrVariantRetired，负值返回 ErrInvalidVariant；销售登记只接受正数量，矩阵重算不清零已设价格与库存。
12. 声明、生成、退役与发布串行执行，并发生成不得产生重复编码，发布读取不得看到半套矩阵。

硬约束有两类：一是变体编码由商品与属性值稳定派生，重算与发布都不改变已有编码；二是属性值移除只退役不删除，已售变体保留墓碑，矩阵差异只处理新增与退役、不重建已有变体。

属性轴本身被删除时，其下所有变体按编码顺序逐个退役，不因为轴消失而连带清空；同一属性值在多个轴重复出现时，变体仍按轴顺序区分，不合并成一条；发布失败后已经生成的新变体保留在草稿矩阵里，不回滚也不删除。

复核时给出一次属性值增删前后的变体对照：编码、状态、价格与库存各一列，标出哪些落进墓碑、哪些是新增，再附重复生成一次的编码比对；`go test ./...` 的输出附在对照表末尾。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
