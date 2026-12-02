# batch56-go-app-scheduler-03

- 模块路径：`gsb/batch56-go-app-scheduler-03`
- 包名：`task`
- 实现文件：`scheduling_slot_preemption.go`
- 测试目录：`tests/test_scheduling_slot_preemption_test.go`

## 题面

周三下午的容量评审表上并排摆着三列数字：并发上限、排队长度和在飞运行数。评审问到一半就卡住了——达到上限之后，新到的计划点到底是排队还是直接丢掉？高优先级计划点等不及了能不能把正在跑的低优先级顶掉？被顶掉的那个算不算失败、要不要占重试次数？三个问题谁也答不上来，值班组只能先把上限调大，结果夜里队列越堆越长，内存一路涨到告警。

请在 gsb/batch56-go-app-scheduler-03 的 scheduling_slot_preemption.go 中实现 SchedulingSlotPreemption，把并发槽位、排队队列、溢出跳过与抢占记录做成一套有确定语义的调度记账。计划点按名义时刻登记，并发上限与队列长度都有硬顶，抢占只发生在安全点，被抢占的点单独留痕。

需要落实的公开入口：NewSchedulingSlotPreemption(maxConcurrent, queueCap int) *SchedulingSlotPreemption；Enqueue(id string, nominalAt int64, priority string) (EnqueueResult, error)；AcquireSlot() (QueueEntry, bool, error)；ReleaseSlot(id string) error；MarkSafePoint(id string, safe bool) error；MarkUninterruptible(id string, blocked bool) error；RecordRetry(id string) (int, error)；Preempt(highID, lowID string) (PreemptResult, error)；ResumeQueued() []string；QueueState() []QueueEntry；Slots() []Slot；SkipRecords() []SkipRecord；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为要求：

1. 计划点按名义时刻升序排队，名义时刻相同的按入队先后；AcquireSlot 只在运行数未达并发上限且队列非空时取队首，取不到时 ok 为 false 且不返回错误。
2. 达到并发上限后 Enqueue 仍返回排队结果，不丢弃计划点，结果里带上当前队列长度；运行中的点只由 ReleaseSlot 释放容量，Slots 只列当前占槽的点。
3. 队列长度有硬顶，超出的计划点登记为溢出跳过，返回 overflow_skipped 且不报错，不进入队列，并在跳过记录中留一条 overflow。
4. 重复的计划点编号返回 ErrDuplicatePoint；释放未知或已结束的运行返回 ErrUnknownRun。
5. 只有高优先级计划点可以抢占正在运行的低优先级点；同优先级或低抢高返回 ErrPreemptNotAllowed；高优先级点不在队列中返回 ErrUnknownPoint。
6. 抢占必须在安全点发起，未标记安全点返回 ErrNotSafePoint；运行点处于不可中断段时返回 ErrUninterruptible，该点继续运行；安全点标记在运行中可能变化，抢占是否成立只看调用当刻的标记。
7. 被抢占点记为 preempted 跳过，重试次数保持不变；RecordRetry 只增加指定点的重试次数并返回新值。
8. ResumeQueued 把被抢占点放回队列并返回编号，重复调用不再重复入队。
9. 并发上限或队列长度在构造时小于 1 的按 1 处理；槽位与队列在同一次状态变更内更新。
10. 快照保存队列、运行点、安全点与不可中断标记、跳过记录和重试次数；恢复后的排队与运行状态与快照时刻一致，恢复后仍可继续抢占。
11. 队列已满时新到的点一律按溢出处理，不挤掉已在队列中的点；高优先级点也要先入队，才能被抢占调用取用。
12. 被抢占点恢复后按队列既有规则重新定位，不单独插到队首或队尾。

硬约束一：并发与原子性。入队、取槽、释放、抢占、恢复可能同时发生，队列长度不得超过硬顶，运行数不得超过并发上限，溢出与被抢占记录一条都不能丢。

硬约束二：快照与重启恢复。快照必须能完整描述当时的队列顺序、运行标记与跳过记录，恢复后继续调度不出现重复运行或凭空消失的计划点。

一页以内的口径说明请先写：排队、溢出、抢占各自算什么；实现与跑测输出随后附上，再加一份取槽与抢占的调用序列样例。

跑完 go test ./... 时 tests 目录的 15 个检查要全部转绿，测试文件一个字都不改、不跳过；并发入队与快照恢复各写一段自查留档。

## 运行

在模块目录执行：

```bash
go test ./...
```
