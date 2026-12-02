# batch56-go-app-survey-08 / survey_staging_promotion

模块路径：`gsb/batch56-go-app-survey-08`
包名：`task`
实现文件：`survey_staging_promotion.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-08` 导入实现）

## 题面

客服后台这周收到两张互相矛盾的工单：一张说批次导入失败，答卷表里却多出半批新数据；另一张说同一份导入文件被点了两次提升，统计报表直接翻倍。运营把导入回执、统计页和正式答卷表摊在桌上对了一下午，最后确认问题出在导入直接写正式表：没有影子区，没有提升记录，失败回滚也只是一句口头承诺。问题落在模块 `gsb/batch56-go-app-survey-08` 的文件 `survey_staging_promotion.go`，包名 `task`，核心类型 `SurveyStagingBatchPromoter`，负责影子批次、全量校验、原子提升与冲突裁决。

关键方法签名：
NewSurveyStagingBatchPromoter() *SurveyStagingBatchPromoter
StageBatch(batchID string, version int64, rows []StagedRow, at int64) (StagedBatch, error)
ValidateStaged(batchID string, version int64, at int64) (StagedBatch, error)
PromoteBatch(batchID string, version int64, at int64) (Promotion, error)
ResolveCollision(batchID string, version int64, rowID string) (CollisionDecision, error)
DiscardStaged(batchID string, version int64) (StagedBatch, error)
SubmitOnline(respondent string, submittedAt int64, answer string) (ProductionResponse, error)
ListStaged() []StagedBatch
GetPromotion(batchID string, version int64) (Promotion, bool)
ExplainCollision(batchID string, version int64) []CollisionDecision
ProductionCount() int

需要落地的行为：
1. 接收：StageBatch 要求批次标识非空、版本为正、行非空；同一批次同一版本重复接收返回 ErrBatchExists，同一批次更高版本另立影子批次；新批次为已接收，接收时刻写入 ReceivedAt。
2. 全量校验：ValidateStaged 逐行检查行标识、答卷人、提交时刻与答案；同一批次同一答卷人只保留提交时刻最早的一行，其余标 duplicate_in_batch；任一行不合格整批转已拒绝，全部合格转可提升；重复校验返回同一结果。
3. 提升前置：PromoteBatch 只对可提升批次生效，非可提升返回 ErrBatchNotPromotable，正式表保持原样；成功后批次转已提升并写入提升单。
4. 提升原子：整批按版本一次性切换，正式表要么完整接受本批全部合格行，要么一条不落；切换失败不留下任何半批数据。
5. 提升幂等：同一批次版本重复提升返回首次提升单，提升时刻、成功与拒绝计数都不变，正式表条数不再增长。
6. 冲突裁决：影子行与正式表同一答卷人已有在线答卷时，按提交时刻较早者胜；在线更早或同时，影子行转拒绝并记 collision_online，在线答卷保留。
7. 反超：影子行提交时刻严格早于在线答卷时，提升后由影子行接管正式表，冲突说明记 collision_import，运营可据此核对哪份答卷被替换。
8. 丢弃：DiscardStaged 只把影子批次转已丢弃，正式表与统计都不受影响；已提升批次不能丢弃，返回 ErrBatchState；丢弃后不能再提升。
9. 查询：ResolveCollision 返回单行裁决，该行没有冲突记录返回 ErrRowNotFound；ExplainCollision 按行列出全部裁决；GetPromotion 对未提升返回 false；ListStaged 按批次标识、版本升序返回副本。
10. 提升过程中并发到达的在线提交，以提升单落定的时刻为界：先进入正式表的参与本次裁决，之后到达的留到下一次提升再处理，提升单只登记本次处理过的行。
11. 影子批次里与正式表答卷内容完全一致的行仍按冲突处理，由提交时刻裁决，并在冲突说明中注明为同一答卷，不静默跳过。

硬约束有两类：一是提升的原子性与幂等，整批要么按版本全部落正式表要么一条不落，重复提升只返回原提升单；二是影子区与正式区隔离，影子行不进入正式表计数，冲突裁决必须留下可追溯的说明。第 10、11 条按上述边界判定；清空正式表或跳过冲突行都不算修好。

复盘时把影子批次、提升单、冲突拒绝三张台账逐行对齐，标明每一行最终去了哪里、依据哪一次提交时刻；`go test ./...` 的输出附在台账后面。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
