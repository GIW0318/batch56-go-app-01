# batch56-go-app-scheduler-04 / scheduling_dependency_skip

模块路径：`gsb/batch56-go-app-scheduler-04`
包名：`task`
实现文件：`scheduling_dependency_skip.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-04` 导入实现）

## 题面

接口契约评审会上，排障组把一次夜间批处理的步骤依赖图和各步状态并排投在屏幕上：上游那一步因为条件不满足没有执行，下游却照常跑完并报了成功；另一条链上，上游失败被标记为可容忍，降级标记却一路传到末端，连没有直接关系的步骤也被算成降级；还有一次，失败不可容忍的步骤被记成失败并进了重试队列，整晚空转。评审结论很直接：跳过、降级、失败和阻塞必须有各自确定的含义，收尾不能靠猜。问题落在模块 `gsb/batch56-go-app-scheduler-04` 的文件 `scheduling_dependency_skip.go`，包名 `task`，核心类型 `SchedulingDependencySkip`，负责运行计划、依赖图钉住、步骤推进、跳过传播、容忍失败与收尾判定。

关键方法签名：
NewSchedulingDependencySkip() *SchedulingDependencySkip
PlanRun(runID string, steps []StepSpec) (RunPlan, error)
PinGraph(runID string) (GraphPin, error)
RunStep(runID, stepID string) (StepState, error)
FailStep(runID, stepID, reason string) (StepState, error)
SkipStep(runID, stepID, reason string) (StepState, error)
TolerateFailure(runID, stepID string) (StepState, error)
BlockDownstream(runID, stepID string) ([]StepState, error)
FinishRun(runID string) (RunSummary, error)
StepStates(runID string) ([]StepState, error)
Snapshot(runID string) ([]byte, error)
Restore(data []byte) (string, error)

需要落地的行为：
1. 计划运行要求运行号非空、步骤表非空、步骤标识不重复（重复返回 ErrDuplicateStep）、依赖只能指向已声明的步骤（否则返回 ErrUnknownStep），运行号为空返回 ErrInvalidRunID，步骤标识为空返回 ErrInvalidStepID，步骤表为空返回 ErrEmptyPlan，依赖成环返回 ErrCycleDetected；重复计划同一运行号返回 ErrRunExists。
2. 依赖图在 PinGraph 时钉住，返回版本号、步骤数与边数；同一运行再次钉图返回 ErrGraphPinned；钉住后再提交计划同样被拒，本次运行的步骤状态不受影响。
3. 未钉图前推进步骤返回 ErrGraphNotPinned；钉图后，上游尚未完成就推进返回 ErrUpstreamNotReady。
4. 条件跳过只允许作用于待执行步骤，跳过记下原因，并让全部下游标为因依赖跳过；被跳过的步骤不执行，对它们调用推进返回 ErrStepState。
5. FailStep 把待执行或降级中的步骤记为失败并保留原因；重复上报失败返回 ErrStepState。
6. TolerateFailure 只接受失败且未处理过的步骤：该步骤转为降级，只有直接下游标为降级，再下一层保持待执行并可按正常方式推进。
7. 不可容忍的失败经 BlockDownstream 处理时，失败源头与全部下游一起转为阻塞，阻塞不计为失败，也不再接受推进。
8. FinishRun 要求依赖图已钉住、所有步骤处于完成、跳过、降级或阻塞之一，否则返回 ErrFinishIncomplete。
9. 收尾至少需要一个完成步骤，否则返回 ErrNoCompletedStep；汇总给出完成、跳过、降级、阻塞四类计数，计数只按最终相位统计，存在阻塞时 Success 为 false，完成后重复收尾返回 ErrRunFinished。
10. StepStates 按计划声明顺序返回副本，调用方修改返回值不影响内部状态；运行号不存在返回 ErrUnknownRun。
11. Snapshot 与 Restore 往返保留钉图信息与各步状态，恢复后可以继续推进；无法解析的内容返回 ErrInvalidSnapshot。
12. 同一运行由多个执行协程并发推进时，同一步骤只能真正执行一次，状态推进与收尾判定在同一临界区内完成。

硬约束有两类：一是依赖图在运行启动时钉住，本次运行不受后续计划变更影响，钉住的图同时包含步骤与边，恢复后仍按原边集判定前后关系；二是收尾口径与并发口径，跳过与降级只沿依赖边传播，收尾必须状态完备，并发推进不能出现两个完成或半更新。

复核时把这次批处理的步骤状态表摊开：每一步的相位、跳过原因、是否执行、降级来源逐行对齐，`go test ./...` 的输出一并贴在表后。

## 运行方式

在模块根目录执行：

```
go test ./...
```
