# batch56-go-app-filevault-04 / filevault_staging_publisher

模块路径：`gsb/batch56-go-app-filevault-04`
包名：`task`
实现文件：`filevault_staging_publisher.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-04` 导入实现）

## 题面

运营在批量替换一批资料时踩了一次很重的中间态：新一版图片传到一半，旧版本被提前盖掉，前台页面出现半新半旧的排版；另一个批次里，客户端基于的基线版本已经被别人推进，提交照样落了下去，两版内容同时可读；失败的那次提交还把暂存块算进了正式配额，后续正常上传直接被拒。值班同学把三张工单摆在一起，才发现写路径和读路径根本不在一个可见性口径上。问题落在模块 `gsb/batch56-go-app-filevault-04` 的文件 `filevault_staging_publisher.go`，包名 `task`，核心类型 `FilevaultStagingPublisher`，负责暂存写入、基线校验、按提交序号串行提交与可见版本切换。

关键方法签名：
NewFilevaultStagingPublisher(quotaBytes int64) (*FilevaultStagingPublisher, error)
SeedFile(fileID, versionID string, content []byte) (Version, error)
StageBegin(fileID, stageID, baseVersion string) (Stage, error)
StageChunk(stageID string, chunk []byte) (int64, error)
CheckBase(fileID, baseVersion string) error
Commit(fileID, stageID string, commitSeq int64) (Version, error)
GetStaged(stageID string) ([]byte, error)
DiscardStage(stageID string) error
ListPending(fileID string) ([]Stage, error)
PromoteStatus(fileID string) (Version, error)
VisibleContent(fileID string) ([]byte, error)

需要落地的行为：
1. 建发布器要求配额为正，否则返回 ErrInvalidQuota；导入已有版本要求文件号与版本号非空，重复文件返回 ErrFileExists。
2. 开暂存要求文件已存在（文件不存在返回 ErrUnknownFile）、暂存号非空且未用过、基线等于当前可见版本；基线不符返回 ErrBaseAdvanced，暂存号重复返回 ErrStageExists。
3. 写块只接受暂存中的暂存号（未知暂存号返回 ErrUnknownStage），空块返回 ErrInvalidChunk；写块累加该暂存已写字节数并返回总量。
4. 暂存区容量由建发布器时给的配额封顶，所有暂存块合计超过配额时返回 ErrStageQuotaExceed，已写入的块保持原样。
5. 暂存块与元数据不在正式读路径出现：提交前 VisibleContent 与 PromoteStatus 仍返回旧版本，只有 GetStaged 能看到暂存内容，GetStaged 返回副本，调用方修改不影响暂存内容；未知文件在这些读路径上返回 ErrUnknownFile。
6. 提交按提交序号串行：序号非正返回 ErrInvalidCommitSeq，小于等于该文件上次提交序号返回 ErrStaleCommitSeq。
7. 提交时重新校验基线，基线已前进则整批拒绝并返回 ErrBaseAdvanced，可见版本不变，不做自动合并。
8. 基线未变时一次性切换：新版本变为可见、旧版本转为已下线、暂存转已提交，PromoteStatus 只能看到新版本，中间不存在两版同时可见的读窗口。
9. 同一文件并发提交只有一个生效，另一个按基线或序号被拒；不同文件之间互不阻塞，被拒提交不改变任何可见内容。
10. CheckBase 按当前可见版本判定，过期基线返回 ErrBaseAdvanced；未知文件返回 ErrUnknownFile。
11. DiscardStage 只丢弃暂存中的暂存号，重复丢弃返回 ErrStageState；GetStaged 对已提交或已丢弃的暂存号同样拒绝，丢弃后暂存字节从暂存区容量中释放。
12. 正式配额统计只算可见版本，不含暂存内容；提交被拒后暂存仍可继续写块，便于基于新版本重新提交。

硬约束有两类：一是暂存不可见与容量上限，任何读路径都不能提前暴露暂存块；二是提交的串行与原子性，基线校验与可见切换必须一次完成，并发提交不能出现双可见。

复核时按文件列一张对照表：当前可见版本、待提交暂存、拒绝原因与提交序号并排；表里要能看到每个批次被拒后是按哪一版基线重提的，`go test ./...` 通过后再把配额占用口径写清楚一起交。

## 运行方式

在模块根目录执行：

```
go test ./...
```
