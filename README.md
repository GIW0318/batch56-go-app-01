# batch56-go-app-calendar-04 / calendar_invite_reply_tally

模块路径：`gsb/batch56-go-app-calendar-04`
包名：`task`
实现文件：`calendar_invite_reply_tally.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-04` 导入实现）

## 题面

客服这周接到组织者的投诉：一场周会邀请发出去以后，同一位参会人先在页面上点了接受，过了一会儿又点了拒绝，组织者页面上两个状态同时挂着，接受人数还多算了一个；另一场活动取消之后，有人补发了一条接受回复，活动又被拉回已确认；还有人把参会人身份转交给同事后，旧身份的接受记录仍然被算进统计。组织者把截图发过来时，接受与拒绝两个标记都亮着。问题落在模块 `gsb/batch56-go-app-calendar-04` 的文件 `calendar_invite_reply_tally.go`，包名 `task`，核心类型 `CalendarInviteReplyTally`，负责邀请、回复登记、身份转交、取消冻结与回复汇总。

关键方法签名：
NewCalendarInviteReplyTally() *CalendarInviteReplyTally
Invite(eventID, attendeeID string) (AttendeeState, error)
Respond(eventID, attendeeID, reply string, seq int64, at int64, stableKey string) (AttendeeState, error)
TransferAttendee(eventID, fromAttendee, toAttendee string) (TransferResult, error)
CancelEvent(eventID string) (EventState, error)
TallyResponses(eventID string) (Tally, error)
GetAttendeeState(eventID, attendeeID string) (AttendeeState, error)
ReplayResponses(eventID string) ([]ReplyRecord, error)
ExplainWinner(eventID, attendeeID string) (WinnerExplanation, error)
ListAttendees(eventID string) ([]AttendeeState, error)
EventState(eventID string) (EventState, error)

需要落地的行为：
1. 邀请要求事件号与参会人号非空，分别返回 ErrInvalidEvent 与 ErrInvalidAttendee，重复邀请同一位参会人返回原有状态，不新增记录；新参会人初始为待回复。
2. 回复只接受接受、拒绝、暂定三种取值，否则返回 ErrInvalidReply；序号为正、时刻为正、稳定键非空，任一不满足分别返回 ErrInvalidSeq、ErrInvalidTime、ErrInvalidStableKey；事件不存在返回 ErrUnknownEvent，参会人不在邀请里返回 ErrUnknownAttendee。
3. 每位参会人在每个事件上只保留一条当前回复；序号更大者胜，同序号按回复时刻更早者胜，序号与时刻都相同用稳定键字典序更小者胜。
4. 没有胜出的回复照样登记为记录，标为未生效并写明落败原因，当前状态与计数都不变。
5. ExplainWinner 说明当前胜出回复的序号、时刻、稳定键与胜出原因；没有回复时返回 ErrNoReply。
6. 汇总按当前回复统计接受、拒绝、暂定与待回复四类，同一位参会人只计一次，转历史与已失效不计入前三类。
7. 取消事件后状态为已取消，全部参会人的回复冻结为已失效，重复取消返回 ErrEventCancelled；取消后再来的回复只登记为迟到记录，不改状态。
8. 身份转交要求原参会人在邀请中、目标身份尚未加入，事件已取消时拒绝；目标身份已加入返回 ErrAttendeeExists，目标身份为空返回 ErrInvalidAttendee；原身份的回复转历史，目标身份从待回复开始。
9. ReplayResponses 按登记先后返回该事件的全部回复记录，并标出是否生效；ListAttendees 按参会人号排列。
10. 同一参会人被重复邀请时，只保留一份当前状态，旧邀请上的历史回复不重复计入当前统计。
11. 取消后重建同名事件，旧回复不继承到新事件，新事件从待回复重新开始。
12. 同一参会人的多条回复并发登记时只有一个胜出，序号与时刻裁决在同一临界区内完成，计数不出现重复；落败记录保留原序号与时刻。

硬约束有两类：一是回复唯一与可复算，同一人同一事件只留一条当前回复，裁决顺序固定；二是终态冻结，取消是终态，之后任何回复不改状态、不重新计数。

复核时请把这场活动的参会人、当前回复与胜出原因逐行列出来，接受数与拒绝数必须和汇总对得上，凡是落败的回复也要能说清是被哪一条盖掉的；`go test ./...` 的结果随汇总一并提交。

## 运行方式

在模块根目录执行：

```
go test ./...
```
