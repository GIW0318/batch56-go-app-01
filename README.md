# 批量派单的逐行预占与总截止转人工

## 题面

凌晨的批量派单窗口结束后，调度台把一张对账表推给值班同学：一批十三单里三单因为司机容量不足失败，运维点了重试，结果已派成功的十单又被派了一遍，十三位司机各收到两条任务；另一批在总截止时刻之后仍在往司机端推单，预占的容量也没释放；第三张单子更直接，收口后的失败清单与司机端实际收到的任务对不上，少记了一行。问题落在模块 gsb/batch56-go-app-dispatch-05 的 dispatch_batch_dispatch.go，核心类型 DispatchBatch，需要把逐单预占、单点回滚、失败重试与总截止转人工补齐。

对外入口（非法输入返回对应错误码）：

func NewBatch(batchID string, createdAt, deadlineSeconds int64) *DispatchBatch
func (b *DispatchBatch) AddLine(key, driver string) error
func (b *DispatchBatch) ReservePerLine(key string, freeCapacity int) error
func (b *DispatchBatch) DispatchLine(key string) error
func (b *DispatchBatch) RollbackLine(key string) error
func (b *DispatchBatch) RetryFailed(freeCapacity map[string]int) []string
func (b *DispatchBatch) CloseBatch() ([]string, []string)
func (b *DispatchBatch) DeadlineSweep(now int64) []string

辅助读取入口为 LineState、BatchState、ReservedCount、RetryCount、SuccessList、FailedList、ManualList、AssignManual，行状态取值为 pending、reserved、dispatched、failed、manual。

需要补齐的行为：

1. 建批次时按创建时刻加总截止秒数算出唯一截止时刻，批次进入 running，截止时刻不因后续任何一次重试或收口而延长。
2. 加行按行键去重，行键或司机为空返回 ErrInvalidLine；每行初始为 pending。
3. 逐单预占只看调用方给出的可用容量：该值大于零即预占成功，容量不足时该行转 failed 并返回 ErrNoCapacity，不占用任何司机容量，也不影响其他行。
4. 预占成功的行转 reserved 并给对应司机计一个占用；重复预占同一行不再重复占用，占用数只按本批已预占的行统计。
5. 派单只接受 reserved 行，成功转 dispatched；状态不符返回 ErrLineState。
6. 回滚只接受 reserved 行，释放占用并转 failed；对已派单的行回滚返回 ErrLineState，占用保持不变。
7. 重试只处理 failed 行，按行键从失败清单里取；成功行不进入重试，重试次数只在真正重派时加一，有行重派成功时批次转 retrying。
8. 重试时司机容量已被占用则该行保持 failed，不排队等容量，也不阻塞其他行的重试。
9. 收口返回成功与失败两份清单，顺序按加入顺序；全部成功时批次为 closed，有失败时为 partial，清单与实际行状态一致，重复收口返回同样的两份清单。
10. 总截止时刻到达后，所有未派单的行释放占用并转 manual，批次转 manual，返回本次转人工的行键清单，清单按加入顺序排列。
11. 截止时刻之前扫描不做任何变更，也不推进批次状态；扫描可重复执行，已转人工的行不会再次进入清单。
12. 收口后仍允许对转人工行单独指派司机，但批次状态不因此重新打开。

硬约束：逐单预占、逐行回滚，失败只影响本行；重试按行键幂等，成功行不得被第二次派出；超时行必须释放预占并转人工，同一截止时刻只允许一次转人工；批次状态与行状态的变更在同一临界区完成，并发预占与扫描不得出现同一容量被重复占用。

交付 dispatch_batch_dispatch.go 的实现、一份说明失败清单与转人工清单如何逐行核对的操作记录，以及本机跑通的测试输出。操作记录按行列出预占前后的司机占用数与批次状态变化，既有测试保持原样，依赖限于标准库，改动留在本仓库不外发。

## 模块与包

- 模块路径：gsb/batch56-go-app-dispatch-05
- 包名：task
- 实现文件：dispatch_batch_dispatch.go
- 测试目录：tests

## 运行方式

```bash
go test ./...
```
