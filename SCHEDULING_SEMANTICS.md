# SchedulingSlotPreemption 口径说明

## 排队、溢出、抢占

- **排队**：计划点首次登记时以 `(nominalAt, 首次入队序号)` 升序进入等待队列。即使运行数已达并发上限，只要队列未满，`Enqueue` 仍返回 `queued`，不丢点；`AcquireSlot` 只在“队列非空且运行数小于并发上限”时取走队首。
- **溢出**：队列已有 `queueCap` 个点时，新计划点不再进入队列，也不挤掉任何已在队列中的点；登记一条 `overflow` 跳过记录并返回 `overflow_skipped`。它与运行槽是否空闲无关，队列硬顶优先。
- **抢占**：只有队列中的 `high` 点可抢占正在运行的非 `high` 点。调用当刻必须满足：低优先级点处于安全点（`SafePoint=true`）且不在不可中断段（`Interruptible=true`）。成功后高优先级点立即占槽，低优先级点离开运行集合并登记一条 `preempted` 跳过记录；其重试次数不变，不算一次失败。失败调用不改变任何状态。

## 释放、重试与恢复

- 运行中的点只能由 `ReleaseSlot` 结束并释放槽位；未知或已结束的运行点返回 `ErrUnknownRun`。
- `RecordRetry` 只给指定计划点的重试次数加一；抢占不改重试次数。
- `ResumeQueued` 按被抢占记录产生的先后，把仍可容纳的被抢占点重新按 `(nominalAt, 首次入队序号)` 插入队列；队列已满时剩余点保持待恢复，之后再次调用可继续恢复，绝不突破队列硬顶。
- 快照保存并恢复队列顺序、运行顺序/安全点/不可中断标记、全部跳过记录、全部计划点（含结束与溢出点，用于重复编号判定）及重试次数。恢复在一个锁内整体替换状态，不产生半恢复状态。

## 调用序列样例

```text
NewSchedulingSlotPreemption(1, 3)
Enqueue("low", 10, normal)     -> queued, queueLen=1
Enqueue("high", 20, high)      -> queued, queueLen=2
AcquireSlot()                  -> low, true          // 运行 low
MarkSafePoint("low", true)     -> nil                 // 低点到达安全点
MarkUninterruptible("low", false) -> nil
Preempt("high", "low")         -> highRunning=true, lowRetries=0
                                   // low 记一条 preempted；high 占槽
ResumeQueued()                 -> ["low"]            // low 重新排队
AcquireSlot()                  -> false, nil          // 上限 1，high 仍在运行
ReleaseSlot("high")            -> nil                 // 释放唯一运行槽
AcquireSlot()                  -> low, true           // 按队列顺序取 low
```

任何一次入队、取槽、释放、抢占或恢复都在同一把锁内完成；队列长度与运行数分别不超过构造时的硬顶，且溢出/抢占记录只追加、不覆盖。

## 跑测输出

```text
$ go test ./...
?   gsb/batch56-go-app-scheduler-03        [no test files]
ok  gsb/batch56-go-app-scheduler-03/tests  0.002s

$ go test -race ./...
?   gsb/batch56-go-app-scheduler-03        [no test files]
ok  gsb/batch56-go-app-scheduler-03/tests  1.012s

$ go vet ./...
(无输出)
```

`tests` 目录的 15 个检查全部通过，原测试文件未修改、未跳过。

## 自查留档

- **并发入队**：临时自查让 200 个 goroutine 同时向容量为 25 的队列登记唯一计划点，并在 `-race` 下运行；结果为队列恰好 25 点、overflow 恰好 175 条，没有超过硬顶或丢失跳过记录。随后把该快照恢复到 `NewSchedulingSlotPreemption(1, 1)`，恢复出的队首顺序与 25 条队列、175 条 overflow 记录均与原状态一致。临时自查文件在验证后移除。
- **快照恢复**：临时自查先构造 `low` 运行、`tie-a`/`tie-b` 等待、`high` 抢占的状态，并给 `low` 记录一次重试；快照恢复到容量为 1 的新实例后，`high` 仍在运行，`low` 以待恢复抢占点保存。调用 `ResumeQueued()` 返回 `["low"]`，队列按名义时刻与首次入队序号重排为 `low, tie-a, tie-b`，重试次数仍为 1；再次调用返回空。同样在 `-race` 下通过。
