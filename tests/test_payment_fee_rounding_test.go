package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-payment-10"
)

func newFeeLedger(t *testing.T) *impl.FeeRoundingLedger {
	t.Helper()
	ledger := impl.NewFeeLedger()
	if ledger == nil {
		t.Fatalf("NewFeeLedger returned nil")
	}
	return ledger
}

func mustSetRule(t *testing.T, ledger *impl.FeeRoundingLedger, channel, merchant string, rateBPS int64) impl.FeeRule {
	t.Helper()
	rule, err := ledger.SetFeeRule(channel, merchant, rateBPS)
	if err != nil {
		t.Fatalf("SetFeeRule(%s,%s,%d) failed: %v", channel, merchant, rateBPS, err)
	}
	return rule
}

func mustBookFee(t *testing.T, ledger *impl.FeeRoundingLedger, paymentID, channel, merchant string, amount int64) impl.FeeRecord {
	t.Helper()
	record, err := ledger.BookFee(paymentID, channel, merchant, amount)
	if err != nil {
		t.Fatalf("BookFee(%s,%d) failed: %v", paymentID, amount, err)
	}
	return record
}

func sumSplit(lines []impl.SplitLine) int64 {
	total := int64(0)
	for _, line := range lines {
		total += line.Net
	}
	return total
}

func TestSetFeeRuleRejectsInvalidRateAndIdentifiers(t *testing.T) {
	ledger := newFeeLedger(t)
	if _, err := ledger.SetFeeRule("", "merchant-a", 100); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("empty channel error = %v, want ErrInvalidRule", err)
	}
	if _, err := ledger.SetFeeRule("channel-a", "", 100); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("empty merchant error = %v, want ErrInvalidRule", err)
	}
	if _, err := ledger.SetFeeRule("channel-a", "merchant-a", -1); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("negative rate error = %v, want ErrInvalidRule", err)
	}
	if _, err := ledger.SetFeeRule("channel-a", "merchant-a", 10001); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("rate above 100 percent error = %v, want ErrInvalidRule", err)
	}
}

func TestResolveFeeRuleReturnsLatestVersion(t *testing.T) {
	ledger := newFeeLedger(t)
	first := mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	if first.Version != 1 || first.RateBPS != 100 || !first.Active {
		t.Fatalf("first rule = %+v, want version 1 rate 100 active", first)
	}
	second := mustSetRule(t, ledger, "channel-a", "merchant-a", 200)
	if second.Version != 2 || second.RateBPS != 200 {
		t.Fatalf("second rule = %+v, want version 2 rate 200", second)
	}
	resolved, err := ledger.ResolveFeeRule("channel-a", "merchant-a")
	if err != nil {
		t.Fatalf("ResolveFeeRule failed: %v", err)
	}
	if resolved.Version != 2 || resolved.RateBPS != 200 {
		t.Fatalf("resolved rule = %+v, want version 2 rate 200", resolved)
	}
	if _, err := ledger.ResolveFeeRule("channel-b", "merchant-a"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("unknown rule error = %v, want ErrRuleNotFound", err)
	}
	if err := ledger.DeactivateRule("channel-a", "merchant-a"); err != nil {
		t.Fatalf("DeactivateRule failed: %v", err)
	}
	if _, err := ledger.ResolveFeeRule("channel-a", "merchant-a"); !errors.Is(err, impl.ErrRuleInactive) {
		t.Fatalf("inactive rule error = %v, want ErrRuleInactive", err)
	}
}

func TestComputeFeeUsesFixedHalfUpRounding(t *testing.T) {
	ledger := newFeeLedger(t)
	cases := []struct {
		amount  int64
		rateBPS int64
		want    int64
	}{
		{amount: 1, rateBPS: 5000, want: 1},
		{amount: 3, rateBPS: 5000, want: 2},
		{amount: 100, rateBPS: 125, want: 1},
		{amount: 10000, rateBPS: 100, want: 100},
	}
	for _, tc := range cases {
		fee, err := ledger.ComputeFee(tc.amount, tc.rateBPS)
		if err != nil {
			t.Fatalf("ComputeFee(%d,%d) failed: %v", tc.amount, tc.rateBPS, err)
		}
		if fee != tc.want {
			t.Fatalf("ComputeFee(%d,%d) = %d, want %d", tc.amount, tc.rateBPS, fee, tc.want)
		}
	}
}

func TestComputeFeeRejectsInvalidInput(t *testing.T) {
	ledger := newFeeLedger(t)
	if _, err := ledger.ComputeFee(0, 100); !errors.Is(err, impl.ErrInvalidPayment) {
		t.Fatalf("zero amount error = %v, want ErrInvalidPayment", err)
	}
	if _, err := ledger.ComputeFee(-5, 100); !errors.Is(err, impl.ErrInvalidPayment) {
		t.Fatalf("negative amount error = %v, want ErrInvalidPayment", err)
	}
	if _, err := ledger.ComputeFee(100, 10001); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("rate above 100 percent error = %v, want ErrInvalidRule", err)
	}
}

func TestBookFeeSnapshotsRuleVersion(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	record := mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	if record.Fee != 100 || record.Net != 9900 || record.RuleVersion != 1 {
		t.Fatalf("record = %+v, want fee 100 net 9900 version 1", record)
	}
	mustSetRule(t, ledger, "channel-a", "merchant-a", 300)
	reloaded, err := ledger.ListByPayment("pay-1")
	if err != nil {
		t.Fatalf("ListByPayment failed: %v", err)
	}
	if reloaded.Fee != 100 || reloaded.RuleVersion != 1 {
		t.Fatalf("record after rate change = %+v, want fee 100 version 1", reloaded)
	}
}

func TestBookFeeIsIdempotent(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	first := mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	second := mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	if first != second {
		t.Fatalf("repeated booking = %+v, want %+v", second, first)
	}
	if got := ledger.PaymentCount(); got != 1 {
		t.Fatalf("payment count = %d, want 1", got)
	}
	if second.Fee != 100 {
		t.Fatalf("fee after repeated booking = %d, want 100", second.Fee)
	}
}

func TestSnapshotRuleReturnsFrozenRule(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 300)
	snapshot, err := ledger.SnapshotRule("pay-1")
	if err != nil {
		t.Fatalf("SnapshotRule failed: %v", err)
	}
	if snapshot.Version != 1 || snapshot.RateBPS != 100 {
		t.Fatalf("snapshot = %+v, want version 1 rate 100", snapshot)
	}
	if _, err := ledger.SnapshotRule("pay-missing"); !errors.Is(err, impl.ErrPaymentNotFound) {
		t.Fatalf("snapshot of unknown payment error = %v, want ErrPaymentNotFound", err)
	}
}

func TestSplitPaymentConservesAmountWithRemainder(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	record := mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10001)
	if record.Fee != 100 || record.Net != 9901 {
		t.Fatalf("record = %+v, want fee 100 net 9901", record)
	}
	lines, err := ledger.SplitPayment("pay-1", []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("SplitPayment failed: %v", err)
	}
	if len(lines) != 4 {
		t.Fatalf("split line count = %d, want 4: %+v", len(lines), lines)
	}
	if lines[0].Net != 3300 || lines[1].Net != 3300 || lines[2].Net != 3300 {
		t.Fatalf("share lines = %+v, want 3300 each", lines[:3])
	}
	if lines[3].Account != "ledger" || lines[3].Net != 1 {
		t.Fatalf("remainder line = %+v, want ledger with 1", lines[3])
	}
	if got := sumSplit(lines); got != record.Net {
		t.Fatalf("split sum = %d, want %d", got, record.Net)
	}
	if got := sumSplit(lines) + record.Fee; got != record.Amount {
		t.Fatalf("split plus fee = %d, want %d", got, record.Amount)
	}
}

func TestSplitPaymentRejectsInvalidWeights(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	if _, err := ledger.SplitPayment("pay-1", nil); !errors.Is(err, impl.ErrInvalidSplit) {
		t.Fatalf("empty weights error = %v, want ErrInvalidSplit", err)
	}
	if _, err := ledger.SplitPayment("pay-1", []int64{0, 0}); !errors.Is(err, impl.ErrInvalidSplit) {
		t.Fatalf("zero weights error = %v, want ErrInvalidSplit", err)
	}
	if _, err := ledger.SplitPayment("pay-1", []int64{-1, 2}); !errors.Is(err, impl.ErrInvalidSplit) {
		t.Fatalf("negative weight error = %v, want ErrInvalidSplit", err)
	}

	zeroNet := newFeeLedger(t)
	mustSetRule(t, zeroNet, "channel-a", "merchant-a", 10000)
	mustBookFee(t, zeroNet, "pay-zero", "channel-a", "merchant-a", 100)
	if _, err := zeroNet.SplitPayment("pay-zero", []int64{1}); !errors.Is(err, impl.ErrInvalidSplit) {
		t.Fatalf("zero net split error = %v, want ErrInvalidSplit", err)
	}
}

func TestRefundFeeNotReturnedWithoutPolicy(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	result, err := ledger.RefundFee("pay-1", 10000)
	if err != nil {
		t.Fatalf("RefundFee failed: %v", err)
	}
	if result.FeeRefunded != 0 {
		t.Fatalf("fee refunded = %d, want 0", result.FeeRefunded)
	}
	if result.Reason == "" {
		t.Fatalf("refund reason is empty, want a recorded reason")
	}
	record, err := ledger.ListByPayment("pay-1")
	if err != nil {
		t.Fatalf("ListByPayment failed: %v", err)
	}
	if record.Status != impl.RecordRefunded || record.Refunded != 10000 || record.FeeRefunded != 0 {
		t.Fatalf("record after refund = %+v, want refunded without fee", record)
	}
}

func TestRefundFeeReturnedWhenPolicyAllows(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	if err := ledger.SetChannelPolicy("channel-a", impl.RefundPolicy{FullRefundReturnsFee: true}); err != nil {
		t.Fatalf("SetChannelPolicy failed: %v", err)
	}
	result, err := ledger.RefundFee("pay-1", 10000)
	if err != nil {
		t.Fatalf("RefundFee failed: %v", err)
	}
	if result.FeeRefunded != 100 {
		t.Fatalf("fee refunded = %d, want 100", result.FeeRefunded)
	}
}

func TestRefundFeeHappensOnlyOnce(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	if err := ledger.SetChannelPolicy("channel-a", impl.RefundPolicy{FullRefundReturnsFee: true}); err != nil {
		t.Fatalf("SetChannelPolicy failed: %v", err)
	}
	if _, err := ledger.RefundFee("pay-1", 10000); err != nil {
		t.Fatalf("first RefundFee failed: %v", err)
	}
	if _, err := ledger.RefundFee("pay-1", 10000); !errors.Is(err, impl.ErrAlreadyRefunded) {
		t.Fatalf("second RefundFee error = %v, want ErrAlreadyRefunded", err)
	}
	record, err := ledger.ListByPayment("pay-1")
	if err != nil {
		t.Fatalf("ListByPayment failed: %v", err)
	}
	if record.FeeRefunded != 100 {
		t.Fatalf("fee refunded after repeated refund = %d, want 100", record.FeeRefunded)
	}
}

func TestRefundRejectsAmountAbovePayment(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	if _, err := ledger.RefundFee("pay-1", 20000); !errors.Is(err, impl.ErrRefundTooLarge) {
		t.Fatalf("oversized refund error = %v, want ErrRefundTooLarge", err)
	}
	record, err := ledger.ListByPayment("pay-1")
	if err != nil {
		t.Fatalf("ListByPayment failed: %v", err)
	}
	if record.Status != impl.RecordBooked || record.Refunded != 0 {
		t.Fatalf("record after rejected refund = %+v, want untouched booked record", record)
	}
	if _, err := ledger.RefundFee("pay-missing", 100); !errors.Is(err, impl.ErrPaymentNotFound) {
		t.Fatalf("refund of unknown payment error = %v, want ErrPaymentNotFound", err)
	}
}

func TestExplainRoundingMatchesBookedFee(t *testing.T) {
	ledger := newFeeLedger(t)
	mustSetRule(t, ledger, "channel-a", "merchant-a", 100)
	record := mustBookFee(t, ledger, "pay-1", "channel-a", "merchant-a", 10000)
	explanation, err := ledger.ExplainRounding("pay-1")
	if err != nil {
		t.Fatalf("ExplainRounding failed: %v", err)
	}
	if explanation.PaymentID != "pay-1" || explanation.Amount != 10000 || explanation.Fee != record.Fee {
		t.Fatalf("explanation = %+v, want pay-1 amount 10000 fee %d", explanation, record.Fee)
	}
	if explanation.RuleVersion != 1 || explanation.Rounding != impl.RoundingHalfUp {
		t.Fatalf("explanation rule = version %d rounding %q, want version 1 half-up", explanation.RuleVersion, explanation.Rounding)
	}
}

func TestAllocateRemainderKeepsLedgerLine(t *testing.T) {
	ledger := newFeeLedger(t)
	lines, err := ledger.AllocateRemainder(100, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("AllocateRemainder failed: %v", err)
	}
	if len(lines) != 4 {
		t.Fatalf("line count = %d, want 4: %+v", len(lines), lines)
	}
	if lines[0].Account != "share-1" || lines[1].Account != "share-2" || lines[2].Account != "share-3" {
		t.Fatalf("share accounts = %+v, want share-1..share-3", lines[:3])
	}
	if lines[3].Account != "ledger" || lines[3].Net != 1 {
		t.Fatalf("ledger line = %+v, want ledger 1", lines[3])
	}
	if got := sumSplit(lines); got != 100 {
		t.Fatalf("allocated sum = %d, want 100", got)
	}
	exact, err := ledger.AllocateRemainder(99, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("AllocateRemainder exact failed: %v", err)
	}
	if len(exact) != 3 {
		t.Fatalf("exact line count = %d, want 3: %+v", len(exact), exact)
	}
	if got := sumSplit(exact); got != 99 {
		t.Fatalf("exact sum = %d, want 99", got)
	}
}
