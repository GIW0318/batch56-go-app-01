# batch56-go-app-survey-06 / survey_anonymity_salt

模块路径：`gsb/batch56-go-app-survey-06`
包名：`task`
实现文件：`survey_anonymity_salt.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-06` 导入实现）

## 题面

合规审计的现场记录里夹着一张匿名问卷导出表：表头声明只留答卷与分析口径，附表却能按提交时间、手机号后四位和地区拼回具体的人；客服也接到当事人问询：明明是匿名填的，运营为什么能说出他填过哪一版。另一张记录写着，问卷改版后同一批受访者被当成新样本重新计入，两版名单还被并到了一起。问题落在模块 `gsb/batch56-go-app-survey-06` 的文件 `survey_anonymity_salt.go`，包名 `task`，核心类型 `SurveyAnonymitySaltRing`，负责匿名受理、加盐分桶去重、盐代际轮换与匿名导出。

关键方法签名：
NewSaltRing(opts RingOptions) (*SurveyAnonymitySaltRing, error)
PublishVersion(version string) (SaltVersion, error)
RotateSalt(version string) (SaltVersion, error)
SubmitAnonymous(version, respondent string, answers map[string]string) (Submission, error)
DeriveBucket(version, respondent string) (string, error)
CheckDuplicate(version, respondent string) (bool, error)
ExplainBucket(version, respondent string) (BucketExplanation, error)
ExportAnonymized(version string) ([]AnonymizedRow, error)
PurgeIdentity(buf []byte) error
RegisterCollision(version, bucket, note string) (CollisionRecord, error)
Collisions(version string) ([]CollisionRecord, error)
ListSaltVersions() []SaltVersion
SubmissionCount(version string) (int, error)

需要落地的行为：
1. 建环要求分桶长度在 8 到 32 个十六进制字符之间，非法返回 ErrInvalidRingOptions；发布版本标识非空，空标识返回 ErrEmptyVersion，重复发布返回 ErrVersionExists，新版本从第一代盐起、状态为生效。
2. 提交只接受存在版本、非空受访者引用与非空答卷；版本不存在返回 ErrUnknownVersion，空引用返回 ErrEmptyRespondent，空答卷返回 ErrEmptyAnswers。
3. 分桶值由版本标识与定长十六进制摘要拼成，形如 v1/9f3a 开头；同一版本同一代盐内，同一受访者引用得到的分桶值稳定。
4. 受理只在调用栈内使用受访者引用算分桶，落库与导出只留答卷、分桶与受理序号；PurgeIdentity 把调用方传入的引用缓冲就地清零，空缓冲返回 ErrEmptyIdentityBuffer，原始引用不得出现在任何导出记录里。
5. 同一版本内分桶已存在时按重复提交拒绝，返回 ErrDuplicateBucket 与原记录标识，答卷不覆盖、序号不增。
6. 不同受访者同版本得到不同分桶，各自独立受理；导出按受理序号升序返回该版本全部答卷行。
7. 跨版本分桶不可比较：同一受访者在两个版本的分桶值不同，在一个版本的提交不会在另一个版本被判重复，不存在从分桶反查受访者的路径。
8. 轮换盐把该版本推进到下一代，旧盐停用、新盐生效，代际与轮换次数各加一，已受理记录的分桶与导出保持不变；轮换进行中到达的提交用旧盐还是新盐，实现须给出唯一口径并在说明里写清，不得出现同一提交两次受理。
9. 导出只含序号、版本、分桶与答卷，返回的答卷是副本，调用方改写不影响已存记录；导出不存在的版本返回 ErrUnknownVersion，Collisions 对未知版本同样报错。
10. 分桶碰撞导致不同受访者被误判为重复时，按版本与分桶单独登记碰撞记录，登记只写说明文本，不补录受访者引用；对外解释只引用碰撞记录与分桶，不得借登记表反查个人。
11. 同一版本的受理与碰撞登记串行执行，并发提交同一受访者只能成功一条，其余按重复提交拒绝，受理计数与导出条数一致。

硬约束有两类：一是原始身份不落库、不写日志、不进导出，引用只在调用栈内出现、用完就地清零；二是同一版本内分桶稳定、跨版本分桶不可比较，重复提交按分桶去重且并发下只能成功一条。第 8、10 条按上述口径处理，不得用重新加盐覆盖旧记录或补录身份来替代。

复核时把该版本受理流水与导出表逐行对齐，确认每行只有分桶、答卷与序号；在模块目录跑通 go test ./...，并把轮换前后的导出差异附在同一页。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
