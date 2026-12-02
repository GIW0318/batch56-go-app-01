# batch56-go-app-catalog-03 / catalog_category_migration

模块路径：`gsb/batch56-go-app-catalog-03`
包名：`task`
实现文件：`catalog_category_migration.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-03` 导入实现）

## 题面

类目运营评审翻出一批事故单：一批商品从旧类目迁到新类目后，新类目的必填材质属性空着一半，前台筛选查不到商品；另一个同名属性在旧类目是文本、新类目是数值，迁移时被直接继承，原来的规格值被改写成另一串字符；还有一次回滚把运营在新类目补填的值全部删掉，只能重填。评审要求迁移单先算清属性差集再提交。问题落在模块 `gsb/batch56-go-app-catalog-03` 的文件 `catalog_category_migration.go`，包名 `task`，核心类型 `CategoryMigrationPlanner`，负责类目版本、属性差集、缺口补齐、提交绑定与回滚保留。

关键方法签名：
NewCategoryMigrationPlanner() *CategoryMigrationPlanner
RegisterCategory(categoryID string, version int, attrs []AttrSpec) (Category, error)
CreateSKU(skuID, categoryID string, attrs map[string]string) (SKU, error)
PlanMigration(migrationID, skuID, toCategoryID string) (Migration, error)
DiffAttributes(migrationID string) (AttributeDiff, error)
InheritCommon(migrationID string) (int, error)
FillGap(migrationID, name, value string) (Migration, error)
CommitMigration(migrationID string) (CommitResult, error)
RollbackMigration(migrationID string) (RollbackResult, error)
ListOrphans(migrationID string) []string
ExplainGap(migrationID, name string) (AttrGap, error)

需要落地的行为：
1. 类目登记以类目标识加版本为键，版本为正、属性名与类型非空且不重复；重复登记返回 ErrCategoryExists，非法返回 ErrInvalidCategory。
2. 创建商品要求类目已登记、商品标识非空且未重复；类目不存在返回 ErrCategoryNotFound，重复商品返回 ErrSKUExists，缺必填属性返回 ErrBlockingGap。
3. 迁移单在创建时绑定商品当前类目版本与目标类目当前版本，状态为草稿；商品或目标类目不存在分别返回 ErrSKUNotFound 与 ErrCategoryNotFound，重复迁移单返回 ErrMigrationExists。
4. DiffAttributes 把新旧必填属性集合分成三类：同名同类型为公共属性，同名不同类型为映射属性，只在目标类目出现的为缺口属性；三类各自按属性名稳定排序；同名同类型但单位不同的属性不算可直接继承，进入映射清单。
5. 缺口属性中目标类目要求必填的标记为阻断级；公共属性可直接继承，映射属性必须显式给值。
6. InheritCommon 只把公共属性在旧类目里的值复制到迁移值集合，返回复制条数；映射属性与缺口属性不复制，已有值不覆盖。
7. FillGap 只接受映射属性或缺口属性，未知属性返回 ErrUnknownAttribute，值为空返回 ErrAttributeType；补齐后该属性的阻断标记清除，ExplainGap 给出阻断原因。
8. 存在未补齐的阻断级缺口时 CommitMigration 返回 ErrBlockingGap，商品仍留在旧类目，迁移单状态不变。
9. 所有必填属性都有值后才允许提交；提交在同一临界区完成商品类目与类目版本的绑定，迁移单转已生效，返回绑定后的商品与迁移单。
10. 回滚只对已生效迁移单有效，状态不符返回 ErrMigrationState；回滚把商品恢复到旧类目与原版本，并把新类目已填值保留为草稿，不物理删除；回滚后旧类目已下线的属性值仍随商品保留，不因版本回退删除。
11. ListOrphans 列出旧类目里存在、目标类目里已不存在的属性名，按名称排序；这些属性的值随商品回滚保留，状态查询给出绑定版本。
12. 同一迁移单的差集计算、补齐、提交与回滚串行执行，并发提交同一迁移单只有一个成功，商品类目版本只绑定一次；读取方不得看到商品已换类目而迁移单仍未生效的中间态；提交与批量导入并发时以先取得商品写入权的操作为准，后到者重新预检。

硬约束有两类：一是预检必须同时给出公共、映射与缺口三类清单，阻断级缺口未补齐不得提交；二是提交时商品与类目版本原子绑定，回滚保留新填值作为草稿、不物理删除。第 6、8、9、10 条按上述口径处理，不得用同名强行继承或回滚清空来替代。

复核时把每个 SKU 的旧类目值、新类目值、缺口清单与回滚草稿并排贴出，四列逐行对得上才算完成；`go test ./...` 的输出与迁移对照表一并交付。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
