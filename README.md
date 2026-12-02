# 待确认预约的闭馆扣除与释放裁决

## 题面

周六上午的场馆运营复盘会上，值班经理把三张工单并排摊开：游泳馆临时闭馆两天，闭馆前提交的待确认预约在闭馆第一天就被夜间扫描清掉；一位客户在释放后十分钟补点确认，系统既拒绝又扣了一笔退款；同一批预约被连续扫了两遍，同一条预约出了两张退款单。更麻烦的是，闭馆两天里扫描一次都没停，把本来还在确认窗口内的预约也算成了过期。核对落在模块 gsb/batch56-go-app-booking-05 的 booking_confirmation_deadline.go，核心类型是 ConfirmationDeadline，需要把确认窗口、闭馆扣除与释放裁决补齐。

对外入口（非法输入返回对应错误码）：

func NewDeadlineBoard(confirmWindowMinutes int) *ConfirmationDeadline
func (b *ConfirmationDeadline) CreatePending(id string, createdAt int64, closures []ClosureSpan) (int64, error)
func (b *ConfirmationDeadline) ExtendByClosure(id string, closure ClosureSpan) (int64, error)
func (b *ConfirmationDeadline) Confirm(id string, at int64) error
func (b *ConfirmationDeadline) SweepExpired(now int64) []string
func (b *ConfirmationDeadline) RejectLateConfirm(id string, at int64) error
func (b *ConfirmationDeadline) RefundOnce(id string) (bool, error)
func (b *ConfirmationDeadline) FenceVersion() uint64

辅助读取入口为 Status、DeadlineOf、SeqOf、PendingCount、RefundCount，状态取值为 pending、confirmed、released、rejected。

需要补齐的行为：

1. 创建待确认预约时返回确认截止时刻：创建时刻加确认窗口，闭馆时段不计入；预约状态为 pending，序号从 1 起按创建顺序递增。
2. 新增闭馆时段时按它与原窗口的实际重叠时长顺延截止时刻，返回新截止时刻，同时更新 DeadlineOf 的读数。
3. 确认只在 pending 且未过截止时刻时生效，状态转为 confirmed；已确认、已释放或已过截止时刻的确认返回错误，提交时刻早于创建时刻也按非法处理。
4. 扫描只处理截止时刻不晚于当前时刻的 pending 预约，把它们转为 released 并返回本次释放的标识；confirmed 的预约不受影响。
5. 扫描幂等：同一时刻重复扫描返回空列表，不重复释放、不重复计数，也不生成退款。
6. 确认与扫描竞争同一个释放栅栏，FenceVersion 在每次状态提交时加一；先提交的一方生效，后到的一方看到已提交状态不再改状态，没有状态变化的扫描不推进栅栏版本。
7. 迟到确认只对 released 预约生效，状态转为 rejected；对 pending 或已拒绝的预约调用返回 ErrNotReleased。
8. 迟到确认被拒时生成退款，且每个预约最多一笔；RefundOnce 幂等，第二次调用返回 false 且不增加退款单。
9. 闭馆时段按与确认窗口的实际重叠逐段扣除，跨多个日历日时逐段累计，不按整天近似。
10. 栅栏只比较版本推进，不比较墙钟；墙钟回拨不能让已经释放的预约回到待确认，时钟校准只影响展示时间。
11. 迟到确认被拒后原预约不可复活，重新预约必须使用新的标识并占用新的序号。
12. 所有状态变更在同一临界区完成，并发确认与并发扫描只能产生一个结果。

硬约束：并发与原子性方面，确认、释放、拒绝与退款在同一提交点完成，任何读取方不得看到中间态；幂等方面，扫描与退款重复执行不产生第二份结果；顺序方面，序号严格单调，释放一旦提交不可逆。非法输入统一返回 ErrUnknownReservation、ErrAlreadyDecided、ErrDeadlinePassed 或 ErrNotReleased。

交付 booking_confirmation_deadline.go 的实现、一份说明闭馆扣除与栅栏裁决如何复核的记录，以及本机跑通的测试输出。扣除记录按时间顺序列出每次闭馆重叠计算与栅栏版本变化，原有测试保持原样，依赖只用标准库，改动不再外传。

## 模块与包

- 模块路径：gsb/batch56-go-app-booking-05
- 包名：task
- 实现文件：booking_confirmation_deadline.go
- 测试目录：tests

## 运行方式

```bash
go test ./...
```
