# batch56-go-app-catalog-10 / catalog_generation_repush

模块路径：`gsb/batch56-go-app-catalog-10`
包名：`task`
实现文件：`catalog_generation_repush.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-10` 导入实现）

## 题面

<!-- prompt:start -->
运行手册第十七页记录了一次目录回滚事故：回滚完成后，部分渠道的商品页仍显示新代际的价格，已删除的商品在渠道上又复活，某个渠道还没确认就被标成回滚完成，半应用期间居然还能继续发布新目录；事后想切回新代际，发现旧数据已经被覆盖，只能从备份恢复。问题落在模块 `gsb/batch56-go-app-catalog-10` 的文件 `catalog_generation_repush.go`，包名 `task`，核心类型 `CatalogGenerationRepusher`，负责不可变代际、逐渠道差异重推、渠道确认游标与半应用阻断。

关键入口：
`NewCatalogRepusher(channels []string) *CatalogGenerationRepusher`
`CreateGeneration(items []Item) (Generation, error)`
`GetGeneration(id int) (Generation, error)`
`VisibleGeneration() int`
`LookupVisible(sku string) (Item, bool)`
`StartRepush(target int) (RepushTask, error)`
`PlanRepush(taskID int, channel string) ([]Change, error)`
`PushRemoval(taskID int, channel, sku string) error`
`PushChange(taskID int, channel, sku string) error`
`PushAddition(taskID int, channel, sku string) error`
`AckPerChannel(taskID int, channel string, acked int) (ChannelCursor, error)`
`CursorOf(taskID int, channel string) (ChannelCursor, error)`
`ListIncomplete(taskID int) []string`
`CompleteRepush(taskID int) (RepushTask, error)`
`AbortRepush(taskID int) (RepushTask, error)`
`TaskCount() int`

需要落地的行为：

1. 每次发布生成一个不可变代际，编号自增；SKU 为空、SKU 重复或条目清单为空返回 ErrInvalidGeneration，代际生成后其条目不可再改。
2. 新代际生成即成为可见代际；GetGeneration 可以按编号取到任意代际，包括已经不可见的旧代际。
3. 回滚以当前可见代际为起点、指定目标代际，差异逐渠道计算，并按删除、变更、新增的顺序排好；同类内按 SKU 升序，各渠道计划一致。
4. 差异判定看标题与价格，任一项不同即为变更；只在可见代际存在的 SKU 记为删除，只在目标代际存在的记为新增。
5. 开始回滚时登记任务与每个渠道的游标；存在未完成回滚任务时，创建新代际与再次发起回滚都返回 ErrRepushPending。
6. 推送必须严格按计划顺序：该推删除时推变更、SKU 不匹配或重复推送都返回 ErrPushOrder，游标不前进。
7. 每个渠道的游标独立推进，一个渠道推完不影响另一个渠道；游标同时记录已推条数与计划总条数。
8. 渠道确认只能前进：确认数小于当前确认数返回 ErrCursorRegression，超过已推条数返回 ErrCursorAhead，等于已推条数或重复确认都接受。
9. 所有渠道确认数等于总条数才允许完成；存在未确认渠道时完成返回 ErrRepushIncomplete，ListIncomplete 列出这些渠道并按名称排序。
10. 完成回滚只切换可见指针到目标代际，新代际仍可查询；回滚完成后可见查询里不再出现被删除的 SKU，渠道侧是否保留本地墓碑由渠道自定。
11. 中止回滚保留原可见指针，任务状态记为已中止；中止之后可以继续发布新代际。
12. 目标代际不存在返回 ErrGenerationNotFound，未登记的渠道返回 ErrChannelNotFound，未知任务编号返回 ErrRepushNotFound。

硬约束有两类：一是代际不可变、回滚只切换可见指针，任何回滚都不得覆盖或删除新代际的数据；二是逐渠道确认，未全部确认前任务保持半应用并阻断新的发布，完成与中止都必须让可见指针与任务状态一致，渠道长期不确认时如何收敛由值班手册另行约定。第 3、9 条按上述口径处理，不得只推变更不推删除，也不得在渠道未确认时提前标记完成。

验收：`go test ./...` 的 15 条用例全绿，测试不得改动、不得跳过；再用临时程序让八路同时发起同一目标代际的回滚，确认只有一个任务成立。交付实现、跑测记录与一页回滚与游标说明。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
