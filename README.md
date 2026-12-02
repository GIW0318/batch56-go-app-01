# batch56-go-app-calendar-10 / calendar_share_visibility

模块路径：`gsb/batch56-go-app-calendar-10`
包名：`task`
实现文件：`calendar_share_visibility.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-10` 导入实现）

## 题面

<!-- prompt:start -->
安全审计报告第一页写着一条越权：外部合作方只拿到“仅忙闲”的共享，却在会议详情接口读到了议程正文；报告第二页更麻烦，撤销共享的第二天，合作方刷新之前打开的页面，正文照常出现；第三页记着一次转授，只读合作方把同一份日历转给了自己的外包，粒度反而从仅忙闲放大到详情。三页报告指向同一件事：授权、视图和转授各算各的版本，谁也没有把可见粒度当成硬边界。日历组需要在授权、视图与转授三处同时收口。问题落在模块 `gsb/batch56-go-app-calendar-10` 的文件 `calendar_share_visibility.go`，包名 `task`，核心类型 `CalendarShareVisibilityGuard`，负责共享授权、可见视图签发、按粒度裁剪字段与转授收窄。

关键方法签名：
NewCalendarShareVisibilityGuard() *CalendarShareVisibilityGuard
CreateCalendar(calendarID, owner string) (Calendar, error)
AddEvent(calendarID string, event CalendarEvent) (CalendarEvent, error)
GrantShare(calendarID, grantee, role, granularity string) (ShareGrant, error)
RevokeShare(calendarID, grantee string) ([]ShareGrant, error)
ExpireShare(calendarID, grantee string) ([]ShareGrant, error)
CheckVisibility(calendarID, grantee string) (ShareGrant, error)
IssueView(calendarID, grantee string) (VisibilityView, error)
ReissueView(viewID string) (VisibilityView, error)
QueryWithVisibility(viewID string) (VisibilityResult, error)
RegrantSubshare(calendarID, fromGrantee, toGrantee, role, granularity string) (ShareGrant, error)
ListGrantees(calendarID string) ([]ShareGrant, error)
ExplainDenial(calendarID, grantee string) (DenialExplanation, error)

需要落地的行为：
1. 创建日历要求标识与所有者非空，重复日历拒绝。
2. 事件登记要求日历存在、事件标识与标题非空；重复事件拒绝。
3. 授权按日历、角色与可见粒度三元组生效；角色与粒度取值受限，同一三元组再次授权推进版本号；同一用户在同一日历下可以持有不同角色的授权，但每条授权都要独立记版本。
4. 同一授权版本下可见字段集合固定：仅忙闲只给占用与状态位，标题级多给标题，详情级全给。
5. 查询按视图绑定的授权版本裁剪字段；视图版本与当前授权不一致即失效，返回失效错误，不能靠刷新继续读，视图签发后字段集合固定，刷新只能拿到同一版本或直接失效。
6. 撤销立即生效：已签发视图立即失效，撤销后的刷新与重签都被拒，撤销返回被撤销的授权记录，未撤销的授权不受影响。
7. 过期与撤销同样处理：授权过期后旧视图按其版本失效，新视图必须重新申请。
8. 转授只能收窄：目标粒度不得超过来源粒度，目标角色不得超过来源角色，超出直接拒绝并记录来源。
9. 转授来源必须有生效授权；来源已撤销、已过期或不存在时拒绝转授。
10. 同一用户同时持有两个不同粒度的生效授权时，查询取粒度最宽的一条裁剪，视图仍绑定被选中的那条授权版本。
11. 授权过期后已经开始的导出任务按导出时的快照继续，不因过期中断；新查询一律按最新授权版本判断。
12. 单个日历的授权记录数有上限，超限拒绝新增；同一日历的授权变更与视图查询可并发调用，查询只看到变更前或变更后的完整授权，并发变更后签发的视图必须绑定变更后的完整版本。

硬性约束：同一授权版本下字段集合固定，不得按调用方临时放宽；转授粒度与角色都不得超过原授权，超出直接拒绝；撤销与过期立即生效，旧视图按授权版本失效；单日历授权记录数受上限硬顶。

交付源码、跑测记录，以及一页可见粒度与转授收窄的字段对照。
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
