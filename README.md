# batch56-go-app-payment-05 / payment_duplicate_arbiter

模块路径：`gsb/batch56-go-app-payment-05`
包名：`task`
实现文件：`payment_duplicate_arbiter.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-05` 导入实现）

运行方式：在题目目录执行 `go test ./...`。

## 题面

对账日当天下午，财务把一张订单、两笔支付回执和渠道流水并排贴在白板上：客户在甲渠道先付成功，四秒后乙渠道也回了成功，系统按渠道优先级把乙当成主支付，退款时钱退给了乙；另一单的重复案还没等到运营确认，后台就自动执行了退款，客户随后又主动付了一次，订单被退了两遍。主管要求把重复判定、主支付裁决与退款确认拆成三步。改动落在模块 `gsb/batch56-go-app-payment-05` 的文件 `payment_duplicate_arbiter.go`，包名 `task`，核心类型 `DuplicatePaymentArbiter`，负责支付尝试、重复判定、主支付裁决与退款案。

关键方法签名：
NewDuplicatePaymentArbiter(successWindow int64) *DuplicatePaymentArbiter
SetChannelPriority(channel string, priority int) error
RegisterCapture(orderID, captureID, channel string, amount int64, successAt int64) (Capture, error)
DetectDuplicate(orderID string) (DuplicateVerdict, error)
ElectPrimary(orderID string) (PrimaryElection, error)
SettleCapture(orderID, captureID string) (Capture, error)
OpenRefundCase(orderID, operator string) (RefundCase, error)
ConfirmRefund(caseID, operator string) (RefundCase, error)
ExecuteRefund(caseID string) (RefundCase, error)
RejectDuplicate(caseID, operator, reason string) (RefundCase, error)
EscalateManual(caseID, note string) (RefundCase, error)
MarkPrimaryRefunded(orderID string) (RefundCase, error)
ListByOrder(orderID string) []Capture
GetCase(caseID string) (RefundCase, error)
CasesByOrder(orderID string) []RefundCase

需要落地的行为：
1. SetChannelPriority 要求渠道标识非空、优先级为正，否则返回 ErrInvalidChannel 或 ErrInvalidPriority；未登记优先级的渠道不能登记支付。
2. RegisterCapture 校验订单号、交易号、渠道、金额与成功时刻，缺失返回 ErrInvalidOrder、ErrInvalidCapture、ErrInvalidChannel、ErrInvalidAmount 或 ErrInvalidTime；未知渠道返回 ErrUnknownChannel，交易号重复返回 ErrDuplicateCapture。
3. 登记成功的支付尝试状态为 success，金额与成功时刻原样保留；ListByOrder 按登记顺序返回该订单的尝试副本。
4. DetectDuplicate 按业务订单比较成功时刻与渠道：不同渠道且成功时刻落在窗口内才算重复，返回主支付与其余重复尝试；同渠道或超出窗口不算重复，窗口内重复才允许继续开案。
5. ElectPrimary 先取成功时刻最早者；时刻相同取优先级数值小者；再相同按交易号字典序。结果必须唯一且可复算，重复调用得到同一主支付，同时把主支付置为 primary、其余置为 duplicate。
6. SettleCapture 对单一成功尝试可直接入账；订单存在两笔及以上尝试时必须先裁决，未裁决返回 ErrArbitrationRequired；只有 primary 能入账并转 settled，重复尝试入账返回 ErrDuplicateSettle。
7. OpenRefundCase 只在订单存在重复时成立，否则返回 ErrNoDuplicate；同一订单只能有一个未结案，重复开案返回 ErrCaseExists；案件要引用主支付与重复尝试的交易号，金额取重复尝试金额，状态为待确认。
8. ConfirmRefund 只对待确认案件生效，操作人不能为空，否则返回 ErrInvalidOperator 或 ErrCaseState；确认后记录确认人并转已确认，重复确认返回 ErrCaseState。
9. ExecuteRefund 只对已确认案件生效，未确认返回 ErrNotConfirmed 且不发生资金动作；执行成功后转已退款并置退款标记，重复执行返回 ErrAlreadyRefunded。
10. MarkPrimaryRefunded 表示主支付发起退款，订单下未结的重复案转待重新裁决；此后对该案的确认与执行都返回 ErrCaseState，不允许主支付与重复支付同时退款。
11. RejectDuplicate 把待确认或已确认的案件关闭并记录原因，不产生退款；EscalateManual 把案件转人工复核并记录说明；案件不存在返回 ErrCaseNotFound。
12. GetCase 与 CasesByOrder 返回副本，读取不得看到半更新的案件；未知案件返回 ErrCaseNotFound，主支付退款后案件状态以最新一次查询为准。

硬约束分两类。其一是判定先于入账：同一订单的成功尝试必须完成重复判定与主支付裁决后才允许入账，裁决结果对同一输入必须一致，不能按登记先后或遍历顺序漂移。其二是确认与退款的双重闸门：未确认案件不得执行退款，确认后也只允许执行一次，并发执行时只有一路成功，主支付退款后重复案立即失去执行资格。

交付时把订单、两笔尝试、主支付裁决和退款案摊成一张对账表，主支付、重复金额、案件状态三列逐行核对，`go test ./...` 的输出贴在对账表右侧。
