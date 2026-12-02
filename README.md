# batch56-go-app-onboarding-08

- 模块路径：`gsb/batch56-go-app-onboarding-08`
- 包名：`task`
- 实现文件：`onboarding_provision_recovery.go`
- 测试目录：`tests/test_onboarding_provision_recovery_test.go`

## 题面

周一早上的值班交接本上，同一张开通申请被记了三行：一行说三个能力包已成功，一行说其中一个失败，第三行说补偿已经做了一半。接手的人打开系统，申请状态仍是待开通，失败包还在重试队列里，已成功的那两个包又收到一次开通回执；三行记录互相矛盾，却都能在系统里找到对应的字段。请在 gsb/batch56-go-app-onboarding-08 的 onboarding_provision_recovery.go 中实现 OnboardingProvisionRecovery，让分步开通在部分失败时只补失败的一段，并能干净收尾。

需要落实的公开入口：NewOnboardingProvisionRecovery(applicationID string) *OnboardingProvisionRecovery；PlanCapabilities(names []string) error；Provision(name string, ok bool) error；RetryFailed(maxAttempts int) ([]string, error)；MarkRetained(name string) error；BeginCompensation() error；Compensate(name string, ok bool) error；RecoveryState() OnboardingState；AllowResubmit() (bool, error)；Snapshot() ([]byte, error)；Restore(data []byte) error；ProvisionKey(name string) string。

行为要求：

1. 能力包按声明顺序登记，重复名称或空清单返回 ErrInvalidPlan，登记后顺序不再变化；未登记就调用后续动作返回 ErrNotPlanned。
2. 每个能力包开通后落入成功、保留或待补偿三态：成功态不再重试也不参与补偿，保留态可继续使用但不进入重试与补偿。
3. 同一能力包的开通重复成功返回 ErrAlreadyProvisioned，不得产生第二套开通记录，也不增加尝试次数。
4. 失败的能力包留在失败态；RetryFailed 只返回仍可重试的失败包，已达上限的包转入待补偿，返回清单按声明顺序排列。
5. 重试达到上限后必须转入补偿，不能继续排队重试；上限到达之后、补偿开始之前到达的成功回执按原能力包归属，不新建第二套开通记录，也不把已成功的包重新排队。
6. 补偿按声明的逆序执行，顺序不符返回 ErrCompensationOrder；补偿执行到一半再次失败时，已补偿的能力包保持已补偿，未补偿的转入人工，不许把已补偿的包单独重开；全部补偿完成后整体为已补偿。
7. 补偿开始前该申请不得再次提交开通，AllowResubmit 在失败、补偿中与补偿失败三种状态下都返回 false，恢复为已开通或已补偿后才允许。
8. 补偿失败进入人工处置并冻结提交通道；人工放行后重新开通按原清单从第一包重新走，不复用旧的尝试次数，已补偿的能力包不再重开。
9. 全部能力包处于成功或保留态才推进为已开通，只有部分包成功时整体为部分成功，任一包失败或待补偿都不能算开通完成；没有待补偿包时 BeginCompensation 返回 ErrNothingToCompensate。
10. 每个能力包的开通与补偿使用互不相同的幂等键，同一动作重复执行命中同一键，不同能力包之间不共享键。
11. 快照包含各包状态、尝试次数与补偿队列，恢复后与快照前逐项一致，恢复不会触发新的开通或补偿动作。
12. 状态与残留清单同点更新，任何时刻都读不到半份中间态，也读不到残留清单里不存在的补偿项。

硬约束：重试只作用于失败能力包，已成功与保留的包不参与；补偿未完成或失败时冻结该申请的提交通道；快照恢复后已补偿与待补偿清单必须一致；同一申请的登记、重试、补偿与恢复在并发下必须串行，不能出现两套能力。

收尾前在模块目录跑 go test ./...，要求 15 个用例全过、测试文件原样；快照恢复与补偿中途失败两处补自查，确认恢复后不会重复补偿。交付实现、跑测输出，以及一页以内的状态迁移与补偿顺序说明。

## 运行

在模块目录执行：

```bash
go test ./...
```
