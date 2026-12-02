# batch56-go-app-survey-10 / survey_export_projection

模块路径：`gsb/batch56-go-app-survey-10`
包名：`task`
实现文件：`survey_export_projection.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-10` 导入实现）

## 题面

<!-- prompt:start -->
客服转来的一封投诉信摆在数据治理例会上：运营按地区和岗位导出的问卷明细里没有姓名，可两张表一拼就能指认到具体是谁；同一份明细前后导出过两次，第二次的字段粒度更粗，谁也说不清哪一版才是当时对外承诺的口径；还有同事拿着上周的下载链接，在策略收紧后照样取走旧文件。导出链路上的问题落在模块 `gsb/batch56-go-app-survey-10` 的文件 `survey_export_projection.go`，包名 `task`，核心类型 `SurveyExportProjectionGuard`，负责导出受理、字段投影、小分组抑制与凭据管理。

关键入口：
`NewExportGuard(smallGroupThreshold int) *SurveyExportProjectionGuard`
`ApplyFieldPolicy(p FieldPolicy) error`
`GetExportPolicy(requestID string) ([]FieldPolicy, error)`
`RequestExport(req ExportRequest) (ExportState, error)`
`GenerateExport(requestID string) (ExportState, error)`
`ExportRows(requestID string) ([]ProjectedRow, error)`
`ExplainRedaction(requestID, field string) (RedactionNote, error)`
`IssueDownload(requestID string) (DownloadCredential, error)`
`RedeemDownload(token string) (ExportFile, error)`
`RevokeDownload(token string) error`
`ExpireExport(requestID string) error`
`ListExports(role string) []ExportState`
`SuppressSmallGroups(rows []ProjectedRow, threshold int) []ProjectedRow`

需要落地的行为：

1. 字段策略只接受 plain、bucket、range 三种类型；字段名为空、类型未知、bucket 没给保留位数、range 没给步长，一律返回 ErrInvalidPolicy，且当前生效策略保持原样。
2. 每次成功登记策略都会产生新的策略版本；请求导出时把当时的字段策略与版本一并冻结，之后的策略变更不影响已受理、已生成的导出。
3. 请求号、角色、字段清单为空，或任一行分组为空，返回 ErrInvalidRequest；请求了没有策略的字段返回 ErrUnknownPolicyField，且不登记导出。
4. 同一请求号重复提交按幂等处理，返回首次受理的结果，导出列表只出现一条记录。
5. bucket 投影保留前 N 位，其余逐位替换为星号；range 投影把数值按步长向下取整，写成左闭右开区间，例如 12000 按 5000 取整得到 [10000,15000)；数值无法解析返回 ErrInvalidFieldValue。
6. 字段策略可以限定适用角色；请求角色不在允许列表内时，该字段整体不出现在投影结果里，既不输出原值也不留占位符。
7. 导出行按分组聚合并记录成员数，成员数低于阈值的小分组整组抑制，组内任何一行都不输出，而不是逐行脱敏后保留。
8. 导出状态按已受理、可下载、已过期推进；还没生成就申请下载返回 ErrExportState；生成动作按请求号幂等，重复调用返回同一个文件号。
9. 下载凭据一次性：同一凭据只能兑换一次，重复兑换返回 ErrCredentialUsed；撤销后的凭据兑换返回 ErrCredentialRevoked；撤销已用凭据返回 ErrCredentialUsed，未知凭据返回 ErrCredentialNotFound。
10. 导出过期后不能再签发凭据，返回 ErrExportExpired；过期时尚未使用的已签发凭据同时失效，已兑换的文件不受影响。
11. ExplainRedaction 只解释本份导出冻结的策略，返回字段名、脱敏类型与该份策略版本；不同导出里看到不同粒度时，各按自己的快照解释，不互相覆盖。
12. 导出列表按请求号升序返回，按角色过滤时只返回该角色受理的导出，不指定角色返回全部。

硬约束有两类：一是策略快照与请求受理必须原子，策略变更与并发生成不得让同一导出出现两种粒度，同一请求号在任何并发下只产生一份文件；二是小分组抑制是整组行为，抑制后是否把被抑制成员计入合计行由每份导出在说明里自述，本地实现只要求被抑制的行一行都不出现。第 7、11 条按上述口径处理，不得用逐行打码代替整组抑制，也不得用事后重算策略来解释旧文件。

验收只针对本题：`go test ./...` 的 15 条用例全绿，测试不得改动、不得跳过；另外用临时程序跑同一请求号八路并发生成，确认文件号唯一。交付实现、跑测记录与一页导出说明。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
