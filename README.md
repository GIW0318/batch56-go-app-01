# batch56-go-app-filevault-05 / filevault_version_compactor

模块路径：`gsb/batch56-go-app-filevault-05`
包名：`task`
实现文件：`filevault_version_compactor.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-05` 导入实现）

## 题面

法务按三个月前的版本号来调阅一份配置，打开却发现那个版本已经被并进基线，页面上只剩最新内容，旧号再也查不到；运维去补，又发现被钉住的合规版本和仍被外部引用的一份也被卷进了收敛，追溯链当场断掉。另一次收敛执行到一半，新写入的内容被一并扫进候选集，客户刚存的东西直接消失。问题落在模块 `gsb/batch56-go-app-filevault-05` 的文件 `filevault_version_compactor.go`，包名 `task`，核心类型 `FilevaultVersionCompactor`，要求把连续小版本的收敛做成可解释、不可逆、旧号可等价读取的动作。

需要落实的公开入口：NewFilevaultVersionCompactor(maxVersionsPerPlan int) *FilevaultVersionCompactor；AddVersion(versionID, content string) (Version, error)；AddReference(versionID, referenceID string) error；PlanCompaction(versionIDs []string) (CompactionPlan, error)；PinVersion(versionID string) error；Unpin(versionID string) error；Compact(plan CompactionPlan) (CompactionResult, error)；ResolveOldVersion(versionID string) (ResolveResult, error)；ListCompacted() []CompactedVersion；DiffSummary(versionID string) (DiffSummary, error)；AbortCompaction(planID string) error；Versions() []Version。

需要落地的行为：
1. 版本内容按 key=value 行保存，版本号唯一且非空；重复版本号返回 ErrVersionExists，内容为空或行格式不合法返回 ErrInvalidContent。
2. AddReference 给版本登记外部引用，未知版本返回 ErrVersionNotFound；同一版本被引用后不参与任何收敛。
3. PlanCompaction 只接受库内连续的一段版本：输入不连续返回 ErrNotContiguous，未知版本返回 ErrVersionNotFound，已收敛版本返回 ErrVersionCompacted；钉住或有外部引用的版本从候选集中排除，不报错。
4. 排除之后候选少于两个返回 ErrTooFewVersions，超过单次上限返回 ErrTooManyVersions；计划生成基线身份，基线内容取候选里序号最大的版本。
5. Compact 执行计划：生成基线版本，把候选逐个标为已收敛并写入基线身份，差异摘要记录相对基线的变更键、新增键与删除键。
6. 收敛不可逆：已收敛版本不能再次进入计划，也不能通过再次收敛还原；执行过的计划不能重复执行，返回 ErrPlanClosed。
7. 按旧号读取：未收敛版本返回 original 视图与原内容；已收敛版本返回 compacted 视图、基线身份，以及与原版本等价的内容，不得悄悄返回最新版。
8. DiffSummary 只对已收敛版本给出摘要，未收敛返回 ErrVersionNotCompacted；变更键、新增键与删除键按字典序稳定返回。
9. PinVersion 钉住版本使其退出候选；已收敛版本不可再钉，返回 ErrVersionCompacted；Unpin 只解除未收敛版本的钉住。
10. AbortCompaction 中止尚未执行的计划，之后执行该计划返回 ErrPlanClosed；未知计划号返回 ErrPlanNotFound，中止不改变任何版本的状态。
11. 收敛期间的新写入生成独立新版本，既不进入本次候选也不被覆盖；ListCompacted 按版本序号升序列出映射。
12. 未知版本号的读取、摘要与引用返回 ErrVersionNotFound；收敛执行与旧号读取并发时，读取只能看到收敛前或收敛后的完整状态。

硬约束：钉住版本与仍被外部引用的版本不参与收敛；旧号读取必须与原版本内容等价并标注收敛视图；收敛不可逆，不能靠再收敛还原；单次收敛版本数有上限。收敛执行与旧号读取会被并发调用，同一时刻只能看到收敛前或收敛后的完整版本表；收敛期间的新写入必须有独立身份，不得被卷进本次候选集。

验收：`go test ./...` 全部用例通过，测试不改不跳，也不按固定内容写死返回值。并发读取与收敛请自行补验证，随实现附上跑测输出和一页差异摘要样例即可，不需要改动库外任何文件。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
