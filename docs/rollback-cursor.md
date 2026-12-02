# 目录回滚与渠道游标说明（一页版）

模块 `gsb/batch56-go-app-catalog-10`，实现文件 `catalog_generation_repush.go`，包名 `task`，核心类型 `CatalogGenerationRepusher`。

## 模型与不变量
- **代际不可变**：`CreateGeneration` 校验清单非空、SKU 非空、SKU 不重复（否则 `ErrInvalidGeneration`）；编号从 1 自增。条目在入库与 `GetGeneration` 返回时均做切片拷贝，发布后任何人都改不到代际内容。
- **可见指针唯一**：`visible` 是当前对外展示的代际号。新代际发布即成为可见；`GetGeneration(id)` 可按编号取任意代际（含已不可见的旧代际）。
- **回滚只拨指针**：`CompleteRepush` 只把 `visible` 切到目标代际，绝不删除或覆盖起点代际/目标代际的任何数据；因此回滚后仍可 `GetGeneration` 切回新代际（前滚）。
- **单任务半应用闸门**：内部 `activeTask` 指向唯一处于 `pushing` 的任务。存在该任务时，`CreateGeneration` 与 `StartRepush` 一律返回 `ErrRepushPending`。所有状态由一把 `sync.Mutex` 保护，并发发起回滚时“检查闸门 + 登记任务”在同一临界区完成，保证只有一个任务成立。

## 差异计划（逐渠道一致）
- 起点 `From = 当前 visible`，终点 `To = StartRepush(target)` 的目标代际；目标不存在返回 `ErrGenerationNotFound`。
- 差异判定只看 `Title` 与 `Price`：
  - 仅起点存在的 SKU → `ChangeDelete`（带 `From`）；
  - 仅目标存在的 SKU → `ChangeAdd`（带 `To`）；
  - 两边都有且标题或价格不同 → `ChangeUpdate`（带 `From/To`）。
- 计划顺序固定为 **删除 → 变更 → 新增**，同类内按 SKU 升序；每个渠道拿到内容相同的有序计划（独立切片副本），`Total = len(plan)`。

## 推送顺序与游标
- 每个渠道一个 `ChannelCursor{Channel, Pushed, Acked, Total}`，在 `StartRepush` 时初始化；渠道之间完全独立，一个渠道推完不影响其他渠道。
- `PushRemoval/PushChange/PushAddition(taskID, channel, sku)` 要求“方法对应的 Kind 与 SKU”恰好等于该渠道 `plan[Pushed]`：错推类型、SKU 不匹配、跳步、重复推送都返回 `ErrPushOrder`，且 `Pushed` 不前进。
- 未知任务返回 `ErrRepushNotFound`，未登记渠道返回 `ErrChannelNotFound`。

## 渠道确认规则
- `AckPerChannel(taskID, channel, acked)` 的合法范围是 `[Acked, Pushed]`：
  - `acked < Acked` → `ErrCursorRegression`（确认只能前进）；
  - `acked > Pushed` → `ErrCursorAhead`（确认不能超过已推条数）；
  - `acked == Acked`（重复确认）或在区间内前进均接受，并写回 `Acked`。
- 因为 `Acked ≤ Pushed ≤ Total`，故 `Acked == Total` 必然意味着计划已全部推送且已确认。

## 完成与中止
- `ListIncomplete(taskID)` 返回所有 `Acked != Total` 的渠道并按名称排序；任务号未知时返回 `nil`（该方法签名无 error）。
- `CompleteRepush` 是唯一切换可见指针的入口：任一渠道未确认满 `Total` → `ErrRepushIncomplete`，指针不动、任务保持 `pushing`；全部确认后任务置 `complete`、`visible = To`、清除闸门。
- `AbortRepush` 把任务置 `aborted` 并清除闸门，**可见指针保持不动**（仍指向回滚起点代际）；中止后即可发布新代际、发起新回滚。
- 任务状态与可见指针始终一致：`complete` 对应指针已切到 `To`；`aborted` 对应指针停在 `From`。

## 事故症状 → 机制对照
- 删除商品在渠道复活：计划强制删除段排在最前，推送严格按序校验，删除不可能被漏掉或跳过。
- 渠道未确认就标完成：完成以“每个渠道 `Acked == Total`”为硬门槛，`ListIncomplete` 可审计未确认渠道。
- 半应用期间继续发布：`activeTask` 闸门同时拦截新代际发布与新回滚发起。
- 旧数据被覆盖、无法切回：代际只增不改不删，回滚仅切换指针，新旧代际始终可查询。
- 八路并发发起同一回滚：互斥临界区 + 活动任务检查，8 个调用恰好 1 个成功、7 个收到 `ErrRepushPending`，`TaskCount() == 1`。

## 长期不确认的收敛约定
模块只保证半应用期间的状态一致性与发布阻断；渠道长期不确认时的人工收敛（催确认、按渠道本地墓碑核对、值班决策补确认后 `CompleteRepush` 或 `AbortRepush` 后重发）按运行手册值班约定执行，不在本模块内自动超时收敛。

## 复现命令
```bash
go test ./... -count=1 -v          # 15 条用例
go test ./... -count=1 -race       # 并发/竞态复验
go run ./cmd/concurrent_rollback_check   # 八路并发单赢家验收程序
```
运行记录见 `docs/test-run-record.md`，原始日志见 `docs/records/`。
