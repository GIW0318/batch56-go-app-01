# batch56-go-app-survey-01 / survey_quota_reservation

模块路径：`gsb/batch56-go-app-survey-01`
包名：`task`
实现文件：`survey_quota_reservation.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-01` 导入实现）

## 题面

周一上午，客服转来一张投诉单：问卷页面提示配额已满，受访者换了个投放渠道却提交成功。运营顺手核对当天统计，又翻出两处对不上：回收份数比准入记录少了三份，分组配额明明还有余量，页面却拦住了一个本可进另一组的受访者。几处记录摊在一起，才看出后台只有一张总数表，分组和占位从来没被当成两笔账来管。问题落在模块 `gsb/batch56-go-app-survey-01` 的文件 `survey_quota_reservation.go`，包名 `task`，核心类型 `SurveyQuotaReservationBook`，负责总配额、分组配额、占位与候补四件事。

关键方法签名：
NewSurveyQuotaReservationBook(ttlSeconds int64) *SurveyQuotaReservationBook
OpenQuota(quotaID string, totalLimit int) (QuotaState, error)
SetGroupLimit(quotaID, group string, limit int) error
SubmitResponse(quotaID, respondentID, group string, at int64) (QuotaDecision, error)
ReserveQuota(quotaID, group string, at int64) (Reservation, error)
CompleteResponse(reservationID string, at int64) (Reservation, error)
ReleaseReservation(reservationID string, at int64) (ReleaseOutcome, error)
JoinWaitlist(quotaID, respondentID, group string, at int64) (WaitEntry, error)
ExpireReservations(now int64) (int, error)
GetQuotaState(quotaID string) (QuotaState, error)
GetGroupState(quotaID, group string) (GroupState, error)
ExplainReject(quotaID, group string) (RejectInfo, error)
ListReservations(quotaID string) []Reservation
ListWaitlist(quotaID string) []WaitEntry
Snapshot() ([]byte, error) 与 Restore([]byte) error

需要落地的行为：
1. 开配额要求问卷标识非空、总上限为正；重复标识返回 ErrQuotaExists，上限非正返回 ErrInvalidLimit。新配额已用量与占位数都为零，剩余等于总上限。
2. 总配额与分组配额同时校验，两层都有余量才准入；未单独设置上限的分组只受总配额约束。分组状态里的上限为零表示该组没有单独设限。
3. SubmitResponse 对拒绝给出业务结论：Admitted 为 false，Layer 指出是 total 还是 group，且不产生占位；准入时创建 reserved 占位并一并返回。
4. ReserveQuota 是同一套准入的底层入口，被拒时返回 ErrQuotaLayerFull，错误里带上具体层名，便于调用方区分。
5. 准入只占位不改已用：占位期间已用不变、占位数加一、剩余量相应减少；占位的到期时刻按到达时刻加构造时给定的有效期记录下来。
6. CompleteResponse 把 reserved 转 used，已用加一、占位减一；对已使用或已释放的占位返回 ErrReservationState，对不存在的占位返回 ErrReservationNotFound。
7. ReleaseReservation 把占位归还余量并置为 released，返回 Released 标记；对同一占位重复释放返回 Released 为 false，余量不得重复增加。
8. 占位超过有效期仍未完成时，ExpireReservations 一次性回收并返回回收条数；过期回收与主动释放共用同一套归还口径。
9. 候补只在占位释放或过期回收时按到达序号补位：队首生成一条新的 reserved 占位，其余候补保持原序号与顺序；补位不增加已用量。
10. 同一受访者重复加入同一问卷的候补只保留一条并返回原序号；已在其他问卷持有候补位时再加入返回 ErrWaitlistHeld；ListWaitlist 只列仍在排队的候补。
11. ExplainReject 在准入前说明下一笔提交会被哪一层拦住：总量不足给 total，分组不足给 group，都有余量时层名为空，并给出两层剩余量。
12. 快照与恢复要保住各问卷的总量、分组上限、占位状态与到期时刻、候补序号与状态；恢复后继续释放或回收，补位顺序不变。

硬约束有两类。一是顺序与幂等：候补严格按到达序号补位，同一受访者只持一个候补位；释放与过期回收的归还幂等，重复调用不得把余量加回去，快照恢复后仍然成立。二是并发与原子：准入时两层配额的检查与占位创建、释放时的归还与补位必须在同一临界区内完成，并发提交不能把同一份余量发给两个人，读到的总量、占位数与候补数不得新旧混杂。

验收只看本题。先给一次两层配额同时接近上限的准入清单，标明每笔被哪一层拦下；再给一次占位过期回收后的补位记录，要求候补序号连续、余量对得上。`go test ./...` 要跑出 15 条全过，测试不改、不跳过。最后交一页纸：占位有效期怎么算，补位在什么时机触发。

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
