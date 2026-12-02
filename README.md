# batch56-go-app-workflow-08 / workflow_version_migrator

模块路径：`gsb/batch56-go-app-workflow-08`
包名：`task`
实现文件：`workflow_version_migrator.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-08` 导入实现）

## 题面

流程改版上线第二天，客服系统里一半在途单据卡住：新版本删掉了复核节点，老单据还在等复核人，页面却已经按新节点渲染；有人手动把老单据改成新节点，旧记录被覆盖，事后追责拿不出原始路径；同一个单据还被两位管理员同时发起迁移，两份迁移记录都显示成功。运营翻记录才发现，新版本发布后所有在途单据的版本号都被改写了，旧节点上的待办没人认领。范围是模块 gsb/batch56-go-app-workflow-08 的 workflow_version_migrator.go，包名 task，类型 WorkflowVersionMigrator，负责定义发布、实例钉版、节点映射与迁移收尾。

公开入口：
NewWorkflowVersionMigrator(policy MigrationPolicy) *WorkflowVersionMigrator
PublishVersion(definitionID string, version int, nodes []string) error
PinDefinition(instanceID, definitionID string, version int) (Instance, error)
MapNode(instanceID, fromNode, toNode string) error
ListGaps(instanceID string) ([]string, error)
Migrate(instanceID string) (MigrationReport, error)
SealOldVersion(instanceID string) (Instance, error)
AbortMigration(instanceID string) error
ExplainMapping(instanceID, node string) (MappingExplanation, error)
Records(instanceID string) ([]VersionRecord, error)

要落地的行为：
1. 版本号从 1 起只增不减，重复版本返回 ErrVersionExists，回退返回 ErrVersionOrder，空定义或空节点返回 ErrInvalidDefinition；节点列表不得有重名。
2. 实例创建时按指定版本钉住并取该版节点快照，版本未发布返回 ErrVersionNotFound，实例重复返回 ErrInstanceExists；钉住之后节点不随新版本变化。
3. 新版本发布只服务新建实例，不改变在途实例已钉住的版本与节点；在途实例按原版本继续推进，新实例按最新版本创建。
4. 映射只接受实例当前版本里的旧节点与最新版本里的新节点，任一不存在返回 ErrUnknownNode；同一旧节点重复登记以最后一次为准。
5. 缺口按旧节点顺序列出；缺口未补齐时 Migrate 返回 ErrMappingIncomplete 并列全缺口，不做半套迁移，实例仍停在原版本。
6. 映射完整才能发起迁移，发起后实例进入 migrating，旧记录转为只读，对外只暴露旧版本记录直到收尾；同一实例同一时刻只允许一次迁移在途，重复发起返回 ErrMigrationInFlight。
7. 收尾生成目标版本的新记录，旧记录保持只读，实例按新版本与新节点推进；记录按版本号可查、返回副本，封存记录改写返回 ErrRecordSealed。
8. 中止迁移让实例回到活跃并保留原版本；中止后旧记录仍为只读，已登记映射保留，补齐缺口后可以重新发起。
9. 单次迁移的节点数受硬顶，超出返回 ErrTooManyNodes；迁移目标只能是当前最新发布版本，已是最新时返回 ErrAlreadyLatest。
10. ExplainMapping 对每个旧节点给出映射目标或缺口状态；有缺口时说明该节点停在原版本，不得硬套到新节点，查询本身不改变迁移状态。
11. 迁移失败、中止、重复发起三条路径都不得产生两份有效记录；旧记录只有一份，只读状态在收尾与中止后保持一致，记录列表里不出现同版本的两条。

硬约束：实例创建即钉版本，发布只影响新实例；迁移必须有完整映射，有缺口就停在原版本并列清缺口；同一实例在途迁移唯一，单次节点数受硬顶；旧记录只读，不能靠回滚制造两份有效记录。

卡住的单据逐张列四列：钉住版本、缺口节点、迁移是否在途、旧记录是否只读；另附两位管理员同时发起迁移时只有一次进入 migrating 的复现记录。go test ./... 的输出跟在后面，实现只用标准库。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
