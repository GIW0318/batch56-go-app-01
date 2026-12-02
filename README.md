# batch56-go-app-scheduler-09 / scheduling_occurrence_key

模块路径：`gsb/batch56-go-app-scheduler-09`
包名：`task`
实现文件：`scheduling_occurrence_key.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-09` 导入实现）

## 题面

联调评审单上并排贴着同一个计划号的两次提交：第一次的参数摘要写着华南仓、单批五百，第二次改成华东仓、单批三百，返回的运行号却是同一个，结果内容也一模一样；评审追问这份结果还能复用多久时，第三次提交在完成两小时之后才到，系统照样把它算成同一次执行，账上多出一条没人认领的计划点。问题落在模块 gsb/batch56-go-app-scheduler-09 的 scheduling_occurrence_key.go，包名 task，核心类型 SchedulingOccurrenceKey，负责计划点幂等键的派生、提交、结果查询、保留期判定与过期标记。

需要落实的公开入口：
NewSchedulingOccurrenceKey(opts OccurrenceKeyOptions) (*SchedulingOccurrenceKey, error)
DeriveKey(planID string, nominal time.Time, params map[string]string) (string, error)
SubmitOccurrence(planID string, nominal time.Time, params map[string]string, source string, now time.Time) (OccurrenceResult, error)
LookupResult(key string) (OccurrenceResult, bool)
RetireKey(key string, now time.Time) error
ReuseOrCreate(key string, now time.Time) (OccurrenceResult, error)
KeyState(key string) string
Retention() time.Duration
Occurrences(planID string) []OccurrenceResult
Snapshot() ([]byte, error)
Restore(data []byte) error

行为要求：
1. 幂等键只由计划号、名义时刻与参数摘要三部分组成；参数摘要按键名排序后计算，不允许掺入时间戳、序号或随机值，同一组输入任意次派生必须得到同一个键。
2. 参数摘要发生变化时派生新键并按新的计划点执行，旧键下的结果不参与复用；只改计划号或名义时刻时按同样口径生成不同的键。
3. 不同计划号即使名义时刻与参数完全一致，也不能共享键或共享结果。
4. 首次提交生成运行号并立即完成，尝试序号为一，状态为完成，返回派生键、参数摘要与完成时刻。
5. 保留期内用同键再次提交，直接返回原运行号与原结果，复用标记为真，尝试序号不变，不新增执行记录。
6. 超出保留期后同键提交按新计划点处理：尝试序号加一，生成新运行号，并标明此前结果已过期；旧结果仍可按原键查询，新的执行记录单独留存。
7. 保留期以完成时刻为起点计算，边界上重复提交的归属必须唯一且与保留期口径一致，不得出现同一时刻既复用又新建。
8. 提交来源不参与键的组成：参数摘要相同的两次请求即使来自不同入口，也只算一次执行，不得因入口不同另开计划点。
9. RetireKey 可提前把键置为过期，过期键的再次提交按新点处理；对未知键执行 RetireKey 返回 ErrKeyNotFound。
10. Occurrences 按计划号列出该计划下的全部尝试，按完成时刻与尝试序号排列，不同计划互不混入。
11. 每个计划的键数受上限约束，新增键超过上限返回 ErrKeyLimitReached，已在册的键仍可复用。
12. Snapshot 与 Restore 必须保留每个键的完成时刻与过期状态，恢复后剩余保留期与中断前一致。

硬约束：同一键的并发提交必须串行判定，八个协程同时提交只能产生一次执行与一个运行号；参数摘要、键与结果在同一临界区内落库，查询方不得看到只有键没有结果的中间态；快照恢复后不得把已过期的键重新当作有效；键上限是硬边界，超出即拒绝而不是淘汰旧键。

交付时请给出键三元组、参数摘要与保留期剩余量的对照表，并附一次快照恢复前后同一键复用结果的核对记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 19 条用例
