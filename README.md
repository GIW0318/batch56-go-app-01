# batch56-go-app-booking-08

- 模块路径：`gsb/batch56-go-app-booking-08`
- 包名：`task`
- 实现文件：`booking_restriction_appeal.go`
- 测试目录：`tests/test_booking_restriction_appeal_test.go`

## 题面

周六上午的客服交接板上并排放着三张单子：一位欠费客户在限制期内连续提交了四次预约，四次结果各不相同，其中一次直接排进了当天下午的时段；他随后开的申诉把该时段占住，页面却仍显示可订，另一位客户点击后提示已满；申诉被驳回后，这个时段过了两个小时才重新放出，期间还有一位老客户因为排不进队改去了别家。值班同事只能把三张单子钉在一起，逐条向系统要证据，却发现拒绝记录、暂留与容量三本账互相对不上。请在 gsb/batch56-go-app-booking-08 的 booking_restriction_appeal.go 中补齐 RestrictionAppeal，把限制、拒绝记录、申诉暂留与容量归还串成一条可解释的链路。

需要落实的公开入口：NewRestrictionBook(capacity int) *RestrictionAppeal；SubmitBooking(customerID, slot string, now time.Time) (BookingResult, error)；ApplyRestriction(customerID string, reason ReasonCode) error；LiftRestriction(customerID string) error；OpenAppeal(customerID string, reason ReasonCode) (string, error)；HoldSlot(appealID, slot string, now time.Time, ttl time.Duration) (AppealHold, error)；ResolveAppeal(appealID string, approve bool, now time.Time) error；ReleaseHold(holdID string, now time.Time) error；DenialCount(customerID string) int。

行为要求：

1. 限制生效后，该客户的预约请求不生成正式预约，只返回带原因码的拒绝记录，同时该客户本窗口的拒绝次数加一。
2. 原因码只接受预定义取值；未知原因返回 ErrUnknownReason，且不得改动客户当前的限制状态，也不产生拒绝记录。
3. 未受限客户在容量允许时获得正式预约，预约编号非空、互不重复，并按提交顺序生成。
4. 容量按正式预约与在途暂留的总数计算，超出时返回 ErrCapacityFull，不能留下半条预约，也不能改动任何已有记录。
5. 只有处于打开状态的申诉才能申请暂留；暂留写入绝对到期时刻，等于申请时刻加有效期，有效期必须为正；申诉不存在时返回 ErrAppealNotFound。
6. 暂留不算确认预约，客户名下不会因此出现预约记录，其他客户的可用时段查询也不会把暂留当成普通预约展示。
7. 限制期内的重复请求只累加拒绝次数，不延长已有暂留的到期时刻，也不改变暂留状态；重复请求不能生成第二条暂留。
8. 申诉通过时，该申诉下仍处于暂留状态的时段转为确认预约；没有暂留时，通过只关闭申诉，不凭空生成预约。
9. 申诉驳回时释放暂留、归还容量，并累加该客户本次的拒绝次数；已经关闭的申诉不能再次裁定。
10. 释放暂留是幂等的，重复释放不报错也不重复归还容量；已经转为确认的暂留不能被释放，必须返回明确错误。
11. 到期扫描把到达到期时刻的暂留统一释放，返回本次释放的条数，重复扫描不重复计数。
12. 限制解除只影响之后的请求，此前已驳回的申诉保持原状，不会自动重开，也不会补发预约。

硬约束：同一客户的提交、暂留、裁定与释放必须串行，并发提交下容量不得超卖；暂留占用的容量计入总占用，但不出现在其他客户的可用时段里；暂留到期与申诉裁定同时发生时以先落库者为准，另一条路径只记结果，不重复释放；所有判断使用传入的 now，不读系统时钟；容量、拒绝次数与暂留状态在同一临界区内更新。

交付前请在模块目录跑 go test ./...，15 个用例应全部通过且测试文件保持原样；另外自建一个并发提交与到期扫描交错的场景，把容量与暂留的归还结果一并留下。交付内容为改好的实现、完整跑测输出，以及一页以内的容量与状态说明。

## 运行

在模块目录执行：

```bash
go test ./...
```
