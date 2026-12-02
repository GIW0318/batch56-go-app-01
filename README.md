# batch56-go-app-filevault-10 / filevault_archive_recall

模块路径：`gsb/batch56-go-app-filevault-10`
包名：`task`
实现文件：`filevault_archive_recall.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-10` 导入实现）

## 题面

<!-- prompt:start -->
客户服务群里转来一张下载工单：半年前转进归档层的三份项目资料，客户今天要下载，运维点开只看到转圈；同一份资料被三个人先后点开，待办里排了三条一模一样的取回请求；窗口开了十分钟又自动关掉，客户再点还是转圈。更麻烦的是有人为了腾空间，在取回还没完成时就把归档对象删掉，回来连记录都对不上。值班同学翻了三张工单才发现，归档层、取回队列和可读窗口是三个各自为政的状态，谁也没有把同一份资料的多个人工操作并成一次。问题落在模块 `gsb/batch56-go-app-filevault-10` 的文件 `filevault_archive_recall.go`，包名 `task`，核心类型 `FilevaultArchiveRecall`，负责归档对象、取回请求合并、可读窗口与删除前置条件。

关键方法签名：
NewFilevaultArchiveRecall(maxInFlight int) (*FilevaultArchiveRecall, error)
PutObject(objectID, accountID string, size int64) (VaultObject, error)
Archive(objectID string) (VaultObject, error)
RequestRecall(objectID string, priority int, now int64) (RecallRequest, error)
MergeRecall(objectID string, priority int, now int64) (RecallRequest, error)
GetRecallState(objectID string, priority int) (RecallRequest, error)
CompleteRecall(objectID string, priority int, now int64) (RecallRequest, error)
FailRecall(objectID string, priority int, now int64) (RecallRequest, error)
RetryRecall(objectID string, priority int, now int64) (RecallRequest, error)
CancelRecall(objectID string, priority int) (RecallRequest, error)
ReadWindow(objectID string, priority int, now int64) (ReadResult, error)
DeleteArchived(objectID string) (VaultObject, error)
ListRecalls() []RecallRequest
ListObjects() []VaultObject

需要落地的行为：
1. 创建实例时单账号在途取回上限必须为正，否则拒绝创建。
2. 对象登记要求标识与账号非空、大小为正；重复对象拒绝。
3. 只有在线对象能转入归档；重复归档、取回中再次归档都按状态错误处理，未知对象返回未找到。
4. 归档对象的读一律不可读：没有在途取回时状态为归档，有在途取回时状态为取回中，读接口只回报状态，不返回对象内容。
5. 取回请求按对象与优先级区分；同对象同优先级已有在途请求时，严格提交返回已在取回错误。
6. 合并提交把同对象同优先级的意愿并入唯一请求并累加次数，不新建排队项；不同优先级各自一条，到达时刻只保留首次提交时刻。
7. 单账号在途取回请求数受创建时上限约束，超限拒绝；取消后释放名额。
8. 取回完成转入可读窗口，窗口长度取 ReadWindowTTL 并从完成时刻起算，窗口内读可读并给出到期时刻；窗口到期自动回到归档，之后的读不可读；可读窗口只对完成取回的那个优先级生效，其他优先级仍按各自的请求状态处理。
9. 窗口内的重复读不延长窗口，到期时刻只由取回完成时刻决定。
10. 取回失败保留请求记录；失败请求只允许重试一次，再次重试拒绝；失败请求仍占用在途名额，取消或重试后按各自规则释放。
11. 删除归档对象前必须没有在途取回；未取消时删除被拒，取消后可删，删除后读返回对象不存在。
12. 合并请求取消后计数清零；同一对象同一优先级的并发合并只产生一条请求，次数等于提交次数。

硬性约束：同对象同优先级的取回必须合并，不能排成多条；可读窗口到期即回收，不因读取刷新；删除必须先取消未完成取回；单账号在途取回数受上限硬顶；同一对象的合并、完成、取消与删除可并发调用，任一时刻只暴露完整状态。

交付源码、跑测输出，以及一页取回状态与可读窗口的对照表，并说明失败请求为何保留记录。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
