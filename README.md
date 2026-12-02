# batch56-go-app-audit-03

- 模块路径：`gsb/batch56-go-app-audit-03`
- 包名：`task`
- 实现文件：`audit_tenant_scope_reader.go`
- 测试目录：`tests/test_audit_tenant_scope_reader_test.go`

## 题面

法务转来一份跨部门调证函：要把同一时间段内三个租户的操作记录并成一份答复，其中一个租户我们手里没有授权。调证函要求第二天中午前答复，每个租户的记录都要能单独交代来龙去脉。上一版实现给了个空结果，答复里看不出是没有记录还是查不了；另一个租户的日志库当天超时，整份答复直接报错重试，前两个已经查好的分区白跑。更麻烦的是，事后没人说得清这份答复到底查过谁。

请在 gsb/batch56-go-app-audit-03 的 audit_tenant_scope_reader.go 中实现 AuditTenantScopeReader，把查询计划、分区执行、缺口标注与查询留痕做成一条可解释的链路。

需要落实的公开入口：NewAuditTenantScopeReader(maxTenants int) *AuditTenantScopeReader；GrantAccess(tenant string, credentialVersion int)；AddChainEntries(tenant string, entries []ChainEntry)；FailPartition(tenant, reason string)；FailAccessAppend(tenant, reason string)；PlanQuery(planID string, tenants []string, from, to int64, credentialVersion int) (QueryPlan, error)；RunPartition(planID, tenant string) (PartitionResult, error)；MergeResults(planID string, at int64) (MergedResult, error)；ListPartitions(planID string) []PartitionResult；GetGaps(planID string) []Gap；RecordAccess(planID, tenant string, at int64) (AccessRecord, error)；ExplainScope(planID, tenant string) (string, error)；Cancel(planID string) error；AccessLog(tenant string) []AccessRecord。

行为要求：

1. PlanQuery 受理时钉住租户集合、时间区间与凭据版本；区间左闭右开，At 落在 [from,to) 内的记录才进入分区结果，区间外的记录不因补齐而混入。
2. 只有持有所需凭据版本的租户进入计划；无授权租户不进入查询集合，ExplainScope 分别返回 no_grant 与 credential_version_mismatch，未出现在请求里的租户返回 not_requested。
3. 计划受理后租户集合与凭据版本不可变；中途给某租户升级凭据，不改已受理计划的执行范围。
4. 单次查询的租户数有上限，超出返回 ErrTenantLimitExceeded；重复的计划编号返回 ErrDuplicatePlan。
5. 分区独立求值：某个分区失败只把该分区记为 gap 并带上原因，其余分区照常返回 ok，不因一个分区失败整体报错，也不拿空记录充数。
6. 未授权租户既不算成功分区也不算缺口，整体完整度记为 partial，结果头的租户清单只列实际被查的租户；全部授权租户都成功才记为 complete。
7. 所有分区执行完才能合并，存在未执行分区时返回 ErrPartitionsIncomplete。
8. 合并按入链序号升序稳定排序，序号相同的保持分区先后；结果头写明 complete 或 partial。
9. 部分分区失败时，缺口清单一条不漏，成功分区的记录照常合并。
10. 查询留痕与结果返回原子完成：任一被查租户的访问链写入失败，整次合并失败且不留下半份留痕；同一计划同一租户最多一条访问条目，重复合并不再追加。
11. Cancel 之后尚未执行的分区不再执行，运行返回 ErrPlanCanceled，分区列表里未执行的分区标为 canceled。
12. 并发发起同一计划的留痕与合并时，访问条目只增一条，缺口与合并结果不互相污染。

硬约束一：顺序与幂等。合并按入链序号稳定排序；同一计划重复合并返回同样的结果与同样的缺口清单，每个被查租户的访问条目恰好一条。

硬约束二：原子性。查询留痕与结果返回要么一起完成要么都不发生；取消发生在合并之后时不回收已写下的访问条目，但也不再追加。

交付改好的实现与跑测记录，另附半页的分区失败与留痕判定顺序，并给一份三租户里有一个无授权、一个缺口的合并样例。

tests 里的 15 个检查必须一条不红地跑完，测试不动、不跳过；同一计划的重复合并与并发留痕另行自查。

## 运行

在模块目录执行：

```bash
go test ./...
```
