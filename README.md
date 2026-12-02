# batch56-go-app-onboarding-01 / onboarding_intake_assembler

模块路径：`gsb/batch56-go-app-onboarding-01`
包名：`task`
实现文件：`onboarding_intake_assembler.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-onboarding-01` 导入实现）

## 题面

合规审计抽到同一家商户的三份入驻材料：网页渠道传了营业执照，门店渠道又传了一份更清晰的，合作渠道补了开户许可；受理台账里三份记录并排躺着，谁也说不清哪份材料算数。更糟的是，材料还没凑齐、两份执照摘要又对不上时，档案已经被送去审核，下游按半套材料给出了通过结论；同一家商户在另一个入口又生成了一份在审档案。问题落在模块 `gsb/batch56-go-app-onboarding-01` 的文件 `onboarding_intake_assembler.go`，包名 `task`，核心类型 `OnboardingIntakeAssembler`，负责材料项判重、版本冲突、档案齐备、送审冻结与快照恢复。

关键方法签名：
NewOnboardingIntakeAssembler() *OnboardingIntakeAssembler
OpenDossier(naturalKey string, required []string) (Dossier, error)
SubmitMaterial(dossierID, materialType, digest, source string) (Material, error)
ResolveConflict(dossierID, materialType, selectedDigest string) (Conflict, error)
SealDossier(dossierID string) (Dossier, error)
SubmitForReview(dossierID string) (Dossier, error)
AddSupplement(dossierID, materialType, digest, source string) (Material, error)
DossierState(dossierID string) (Dossier, error)
Materials(dossierID string) []Material
Conflicts(dossierID string) []Conflict
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 开档案要求自然键非空、必备材料类型非空且不重复；非法返回 ErrInvalidNaturalKey 或 ErrInvalidRequired，同一自然键重复打开返回同一份档案。
2. 收材料要求档案存在、类型与摘要、来源非空；非法返回 ErrInvalidMaterial，未知档案返回 ErrDossierNotFound。
3. 材料项键为材料类型加内容摘要，同键重复只累加来源并去重来源，不新增材料项。
4. 同一类型出现不同摘要即生成未决冲突，两份材料都保留，双方来源都记；冲突未决时档案不算齐备。
5. 裁决冲突指定该类型选中的摘要，冲突转 resolved；摘要不属于该类型返回 ErrConflictNotFound，重复裁决返回 ErrConflictResolved。
6. 齐备要求必备类型齐全且没有未决冲突，SealDossier 把档案转 ready；缺材料或冲突未决返回 ErrDossierNotReady。
7. 送审先判冲突再判状态：存在未决冲突时返回 ErrConflictUnresolved，冲突已解决但档案未齐备或仍在收集态返回 ErrDossierNotReady；通过后转 in_review 并递增版本。
8. 送审即冻结在审版本，Materials 只返回送审时的材料集合；在审期间到达的新材料不改变在审内容与版本号。
9. 补充包只在 in_review 可用，新材料进补充包并按类型加摘要判重；非在审状态返回 ErrDossierState，补充包不扩充当前在审版本。
10. 查询返回副本：DossierState 给出状态、版本、必备类型与冲突数，Materials 与 Conflicts 按材料类型稳定排序。
11. 快照导出档案、材料、冲突与补充包；恢复后状态、版本、冲突裁决与来源数量与导出时一致，损坏载荷返回 ErrBadSnapshot 且不清空现有档案。
12. 同一自然键同一时刻只有一份在审档案，并发打开与提交按受理序号裁决；材料收录、冲突裁决与送审在同一临界区完成，同一档案并发提交同键材料只登记一次。

硬约束有两类：一是同一自然键在审档案唯一，送审前的齐备判定同时检查必备类型与未决冲突；二是送审冻结与快照恢复，送审版本只读、新材料只能进补充包，快照恢复后冲突状态与来源标记保持一致。第 4、8、9、11 条按上述口径处理，不得用静默覆盖旧摘要或把新材料塞进在审版本来替代。

材料来源清单样例按材料类型列出选中的摘要、保留的来源与裁决时间，并写清在审版本与补充包各装了什么；测试输出随清单一起交。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
