# batch56-go-app-onboarding-09

## 题面

下游风控按登记信息取数时发现同一家主体有两套地址：一套是审核通过时登记的，一套是后来在页面上改的，两边都能查到生效记录；运营想把地址改回旧值，却被告知没有可改入口。两版登记信息并排放在对账单上，谁也说不清哪一版才算登记事实。请把入驻登记的快照与变更差异单做成唯一事实来源，位置在 gsb/batch56-go-app-onboarding-09 的 onboarding_registry_snapshot.go，类型 OnboardingRegistrySnapshot，包名 task。

需要提供的入口：NewOnboardingRegistrySnapshot() *OnboardingRegistrySnapshot、FreezeSnapshot(subjectID string, fields map[string]string, at string) (RegistrySnapshot, error)、UpdateField(subjectID, field, value string) error、OpenChangeOrder(subjectID, orderID string, changes map[string]string) (ChangeOrder, error)、ApplyChange(orderID, field, value string) error、ApproveChange(orderID, effectiveAt string) (RegistrySnapshot, error)、RejectChange(orderID string) error、EffectiveSnapshot(subjectID, at string) (RegistrySnapshot, error)、CurrentSnapshot(subjectID string) (RegistrySnapshot, error)、SnapshotHistory(subjectID string) ([]RegistrySnapshot, error)、ReopenApplication(subjectID, applicationID string) (ReopenResult, error)、Snapshot() ([]byte, error)、Restore(payload []byte) error。

行为要求：
1. 审核通过时用 FreezeSnapshot 把申请版本冻结为版本 1 的登记快照，字段按传入值保存且快照只读；同一主体已有当前快照时再次冻结返回 ErrSnapshotExists，不允许覆盖。
2. UpdateField 是页面直改入口，对已冻结主体一律返回 ErrSnapshotImmutable，任何字段变更只能走差异单；直改入口只做拒绝，不产生新版本。
3. OpenChangeOrder 要求主体已有当前快照否则返回 ErrSubjectUnknown、变更集合非空否则返回 ErrEmptyChange、差异单号不重复否则返回 ErrOrderExists，并记下所依据的快照号。
4. ApplyChange 只允许改差异单开单时列出的字段，未列字段返回 ErrFieldNotListed；待批期间可以更新已列字段的新值。
5. ApproveChange 批准差异单：以所依据快照为底，只覆盖差异单列出的字段，未列字段按原值继承；字段覆盖只发生在列出的键上，其余键一个都不动；生成版本号加一的新快照，旧快照保持只读，当前生效指针切到新版本。
6. 新快照在 effectiveAt 生效；EffectiveSnapshot 按时刻返回当时生效的版本，CurrentSnapshot 返回最后版本；同一主体任何时刻只有一个当前快照。
7. 差异单只能批准一次，重复批准或对已驳回差异单批准都返回 ErrOrderState；RejectChange 驳回后当前快照不变，版本链也不增加。
8. SnapshotHistory 按版本号升序返回全部快照；旧快照只读，任何变更都生成新版本而不是改写旧版本，版本号按生成顺序保留，不跳号也不复用。
9. ReopenApplication 重开申请时引用当前快照号返回草稿态结果，不覆盖旧快照，也不改变当前快照与版本链；引用只记录快照号，不复制快照内容。
10. Snapshot 与 Restore 用于进程重启后恢复：恢复后当前快照、版本链与差异单状态保持一致；载荷损坏返回 ErrInvalidPayload，不能恢复出半套数据，也不能留下上一份仓储的残留主体。

硬约束：同一主体同一时刻只有一个当前快照，当前指针切换与版本链追加必须同时完成，读方不能看到两个当前版本或缺失的版本号；差异单只允许修改列出的字段，未列字段按快照继承，不得被当成空值清空；快照与版本链只追加不改写，恢复后的版本链必须完整。

验收：go test ./... 的 15 条检查全部通过，测试文件不动、不跳过、不按固定字段值写死；差异单批准前后的快照版本要能逐版本对照。交付实现、跑测输出和一份版本对照说明，只改本地。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-onboarding-09`，包名 `task`，源文件 `onboarding_registry_snapshot.go`。
