# batch56-go-app-booking-02

## 题面

华东与新加坡两家门店共用一套预约看板，交接班时同一笔跨夜预约被两边各记了一天：门店说这笔算今天的，区域报表说它属于昨天，取消时客服算出的剩余时间也比系统少了大半天。门店交接的纸质记录和新看板各说各话，区域财务已经按两套口径各算了一遍容量。请在模块 `gsb/batch56-go-app-booking-02` 的文件 `booking_business_day_attributor.go` 里补齐包 `task` 的核心类型 `BusinessDayAttributor`，营业日归属只认场馆当地日历，跨日预约只切分容量份额、不拆预约身份。

关键方法签名：

NewAttributor() *BusinessDayAttributor
LoadVenueCalendar(cal VenueCalendar) error
CalendarVersion(venueID string) (int, error)
LocalizeInstant(venueID string, local time.Time) (time.Time, error)
CreateReservation(res Reservation) error
Attribute(res Reservation) (Attribution, error)
SplitShares(res Reservation) ([]BusinessDayShare, error)
SharesOf(reservationID string) []BusinessDayShare
ReleaseShares(reservationID string, businessDays []string) (ReleaseResult, error)
RescheduleBooking(reservationID string, newLocalStart time.Time, newDuration time.Duration) (Attribution, error)
ConfirmBooking(reservationID string, at time.Time) (Attribution, error)
WindowRemaining(reservationID string, now time.Time) (WindowStatus, error)

需要落地的行为：

1. 装载场馆日历时校验场馆标识、版本、偏移与营业日开始分钟；标识为空或开始分钟超出范围返回 ErrInvalidCalendar，未装载场馆查询返回 ErrVenueNotFound。
2. 预约标识、场馆与正时长缺一不可；同一标识重复登记返回 ErrInvalidReservation，未知场馆返回 ErrVenueNotFound。
3. 归属营业日按开始时刻在场馆当地日历中的日期判定，当地时刻早于营业日开始分钟的，归到前一个营业日；同一预约两端查询必须落到同一个营业日，不允许按查询方时区各算一次。
4. 当地日历出现缺口时，提交的不存在本地时刻顺延到缺口之后，归属与开始时刻都按顺延后的位置计算。
5. 重复时刻取较早偏移解析开始时刻；结束时刻按实际经过时长推算。
6. 跨日预约按当地日界切成逐日份额，各份额时长之和等于预约原时长；份额只承载容量计量，边界落在营业日开始的当地时刻，最后一段到预约结束为止。
7. 跨日不拆预约身份：份额共享同一预约标识，份额查询与预约数量都不因跨日增加。
8. 改期生成新的归属并按新时长重切份额，原份额整体释放；预约状态不允许时返回 ErrReservationState。
9. 份额可单独释放；释放不存在的营业日返回 ErrShareNotFound，重复释放同一份额返回 ErrShareReleased，剩余份额保持可查。
10. 取消窗口按营业日计数：窗口 N 天，截止时刻为归属营业日之后第 N 天的营业日开始时刻，剩余时间按该截止时刻与当前时刻之差计算；窗口不按固定二十四小时折算，跨过营业日开始分钟时剩余量会随之变化。
11. 预约按草稿、已确认、进行中、已完成推进；只有草稿能确认，重复确认或越级推进返回 ErrInvalidTransition。
12. 快照保存场馆日历版本、预约归属与份额；恢复后归属、份额与释放状态一致，损坏载荷返回 ErrBadSnapshot。

硬约束：营业日归属只认场馆日历，已确认预约的归属不因日历版本升级回改；份额按当地日界切分且合计守恒，最后一日为零长度时保留占位标记参与归属查询；窗口按营业日而非固定小时计数。同一场馆的日历装载版本单调递增，旧版本归属只读保留。归属判定与份额释放要并发安全，同一预约的改期与释放不能交叉出半套份额。

交付源码、一份跨两个日界的份额清单，以及一次取消窗口剩余时间的计算记录，并说明缺口顺延与重复时刻各一例。

## 运行方式

```bash
cd batch56-go-app-booking-02
go test ./...
```

模块路径为 `gsb/batch56-go-app-booking-02`，包名为 `task`，实现文件为 `booking_business_day_attributor.go`。
