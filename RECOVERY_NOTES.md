# OnboardingProvisionRecovery 状态迁移与补偿顺序说明

模块：`gsb/batch56-go-app-onboarding-08`；实现：`onboarding_provision_recovery.go`；
 canonical 测试：`tests/test_onboarding_provision_recovery_test.go`（15 例，原样未改）；
 补自查：`selfcheck/selfcheck_test.go`（5 例）；完整跑测输出：`artifacts/test_output.txt`。

## 1. 串行模型与幂等键
- 每个申请一个 `OnboardingProvisionRecovery`，所有公开入口共用一把 `sync.Mutex`，
 登记/重试/补偿/快照/恢复严格串行；返回切片均为副本，内部状态不外泄。
- 声明顺序在 `PlanCapabilities` 接受后冻结（重复名、空清单 → `ErrInvalidPlan`；
 未登记调用动作 → `ErrNotPlanned`）。
- 幂等键按“申请 + 动作 + 包”确定且稳定：
  - `ProvisionKey(n)` = `gsb/batch56-go-app-onboarding-08:<appID>:provision:<n>`
  - `CompensationKey(n)` = `gsb/batch56-go-app-onboarding-08:<appID>:compensation:<n>`
  - 开通键与补偿键互不相同，不同包、不同申请不共享；同一动作重复执行命中同一键。

## 2. 能力包状态迁移
```
pending ──Provision(n,true)──▶ provisioned      (attempts 0→1)
pending ──Provision(n,false)─▶ failed          (attempts 0→1)
failed  ──RetryFailed 选中(attempts<max)──▶ failed (attempts+1，进入返回清单)
failed  ──RetryFailed 且 attempts>=max──▶ pending_compensation（不返回、不再排队）
failed  ──Provision(n,true) 重试回执──▶ provisioned
pending/failed/pending_compensation ──MarkRetained──▶ retained
pending_compensation ──BeginCompensation 入逆序队列──▶ 等待 Compensate
队首 ──Compensate(n,true)──▶ compensated（出队）
队首 ──Compensate(n,false)──▶ manual；队列内其余包同点全部转 manual；队列清空
manual ──ReleaseManual──▶ 原 manual 包回 pending 且 attempts=0；compensated 保持关闭
```
- `provisioned`/`retained` 是可用好态：不重试、不补偿；重复成功回执 →
 `ErrAlreadyProvisioned`，不产生第二套记录、不增加尝试次数。
- `compensated` 为关闭态，不再重开（对其 `Provision` 返回 `ErrAlreadyProvisioned`）。
- 尝试次数口径：首次 `Provision` 记第 1 次；`RetryFailed` 每调度一个可重试包记 1 次；
 重试结果回执不重复计数。

## 3. 申请整体状态与提交通道
- `pending`：已登记，尚无成功推进；`partial`：部分包成功/保留；`retrying`：存在失败包。
- 全部包为 `provisioned`/`retained` → `provisioned`；任一 failed/pending/pending_compensation
 都不算开通完成；有成功包但未全好 → `partial`。
- `compensating`：补偿已开始且队列非空；队列全部成功排空 → `compensated`。
- 补偿动作失败 → `manual`（人工处置），冻结提交通道；`AllowResubmit` 在
 failed 未决、`compensating`、`manual` 三种情形均返回 `false`；
 仅 `provisioned`/`compensated`（以及 `ReleaseManual` 放行后的新一轮）返回 `true`。
- 无 `pending_compensation` 包时 `BeginCompensation`：尚有 failed/pending →
 `ErrRetriesRemaining`；否则 → `ErrNothingToCompensate`。

## 4. 补偿顺序（逆声明序）
1. `BeginCompensation` 从 `names` 末尾向前收集 `pending_compensation`，
   得到执行队列，例如声明 `[a,b,c]` → 队列 `[c,b,a]`，`NextCompensation` 恒为队首。
2. `Compensate(n,ok)` 只接受当前队首；顺序不符（先调 `a`、重复调已补偿的 `c`、
   对成功/保留包补偿）→ `ErrCompensationOrder`，且不做任何状态变更。
3. 队首成功：该包 `compensated` 并出队；队列空 → 整体 `compensated`，允许重新提交。
4. 队首失败（`ok=false` 是结果而非调用错误，方法返回 nil）：当前包与队列中所有未补偿包
   同点转 `manual`，补偿队列与残留清单同时清空；已补偿包保持 `compensated`，绝不单独重开。
5. 上限到达后、补偿开始前到达的成功回执：`Provision(n,true)` 按原包归属转为
   `provisioned` 并移出补偿范围（补偿进行中迟到成功也同点摘出队列），
   不新建第二套开通记录，也不把已成功包重新排队。
6. 人工 `ReleaseManual` 后按原清单从第一包重走：旧 manual 包尝试次数清零重新计；
   已 `compensated` 的包跳过不重开；未补偿段全部成功后收尾为 `provisioned`。

## 5. 快照、一致性与并发
- `Snapshot` 输出版本化 JSON：声明顺序 `names`、每包 `state/attempts`、整体 state、
   `comp_queue`（剩余队列）与放行标志；按固定结构与顺序序列化，可字节级往返。
- `Restore` 校验版本、重名、队列项存在且为 `pending_compensation`、
  以及 `compensating` 下队列与待补偿集合的逆序一致性，通过后整体替换内部状态；
  恢复只装载，不触发任何开通/补偿动作。恢复后队列即剩余待补偿项，已补偿包不会重复补偿。
- 状态与残留清单在同一临界区更新：任何时刻读不到半份中间态，也读不到队列之外的补偿项。
- 并发硬约束由单锁保证；`selfcheck` 中 64 个 goroutine 对同一包并发成功回执，
  恰好 1 次成功、63 次 `ErrAlreadyProvisioned`，`go test -race` 无报告。

## 6. 验证结果
- `go test ./...`：`tests` 包 15/15 PASS（原测试文件 `git diff` 为空）；
  `selfcheck` 包 5/5 PASS，其中含两处指定自查：
  `TestSelfCheckSnapshotRestoreNoDuplicateCompensation`、
  `TestSelfCheckMidCompensationFailureRecovery`。
- `go test -race -count=1 ./...` 两个测试包均 `ok`；`go vet ./...` 无告警；`gofmt -l` 无输出。
