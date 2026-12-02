package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-payment-01"
)

func newLedger(t *testing.T) *impl.CallbackReceiptLedger {
	t.Helper()
	l := impl.NewCallbackReceiptLedger()
	if l == nil {
		t.Fatal("NewCallbackReceiptLedger returned nil")
	}
	return l
}

func sampleNotification(channel, txn string, seq, at int64, digest string) impl.Notification {
	return impl.Notification{
		Channel:      channel,
		MerchantID:   "merchant-1",
		ChannelTxnID: txn,
		NotifyType:   "payment_success",
		OrderID:      "order-1",
		EventSeq:     seq,
		EventAt:      at,
		Digest:       digest,
		Payload:      "amount=100",
		ReceivedAt:   at + 1,
	}
}

func mustAccept(t *testing.T, l *impl.CallbackReceiptLedger, n impl.Notification) impl.Receipt {
	t.Helper()
	receipt, err := l.AcceptNotification(n)
	if err != nil {
		t.Fatalf("AcceptNotification(%q, %q, seq %d) failed: %v", n.Channel, n.ChannelTxnID, n.EventSeq, err)
	}
	return receipt
}

func mustVerify(t *testing.T, l *impl.CallbackReceiptLedger, id, digest string) impl.Receipt {
	t.Helper()
	receipt, err := l.VerifyDigest(id, digest)
	if err != nil {
		t.Fatalf("VerifyDigest(%q) failed: %v", id, err)
	}
	return receipt
}

func mustApply(t *testing.T, l *impl.CallbackReceiptLedger, id string) impl.PaymentOrder {
	t.Helper()
	order, err := l.ApplyReceipt(id)
	if err != nil {
		t.Fatalf("ApplyReceipt(%q) failed: %v", id, err)
	}
	return order
}

func mustOrder(t *testing.T, l *impl.CallbackReceiptLedger, orderID string) impl.PaymentOrder {
	t.Helper()
	order, err := l.GetOrder(orderID)
	if err != nil {
		t.Fatalf("GetOrder(%q) failed: %v", orderID, err)
	}
	return order
}

func TestAcceptCreatesAuthoritativeReceipt(t *testing.T) {
	l := newLedger(t)
	receipt := mustAccept(t, l, sampleNotification("wechat", "tx-1", 7, 100, "digest-1"))
	if receipt.ReceiptID == "" {
		t.Fatal("accepted receipt has an empty id")
	}
	if !receipt.Authority || receipt.State != impl.ReceiptReceived || receipt.DuplicateCount != 0 {
		t.Fatalf("receipt = %+v, want the authoritative received record", receipt)
	}
	if receipt.OrderID != "order-1" || receipt.Channel != "wechat" || receipt.NotifyType != "payment_success" {
		t.Fatalf("receipt identity = %+v, want the notification fields kept", receipt)
	}
	if receipts := l.ListReceipts(); len(receipts) != 1 {
		t.Fatalf("receipt count = %d, want 1", len(receipts))
	}
	bad := sampleNotification("wechat", "tx-2", 8, 200, "")
	if _, err := l.AcceptNotification(bad); !errors.Is(err, impl.ErrDigestRequired) {
		t.Fatalf("empty digest error = %v, want ErrDigestRequired", err)
	}
	bad = sampleNotification("", "tx-3", 9, 300, "digest-3")
	if _, err := l.AcceptNotification(bad); !errors.Is(err, impl.ErrInvalidNotification) {
		t.Fatalf("empty channel error = %v, want ErrInvalidNotification", err)
	}
}

func TestRepeatedNotificationsOnlyCountDuplicates(t *testing.T) {
	l := newLedger(t)
	base := sampleNotification("wechat", "tx-1", 7, 100, "digest-1")
	mustAccept(t, l, base)
	base.ReceivedAt = 101
	second := mustAccept(t, l, base)
	base.ReceivedAt = 102
	third := mustAccept(t, l, base)
	if second.DuplicateCount != 1 || third.DuplicateCount != 2 {
		t.Fatalf("duplicate counters = %d then %d, want 1 then 2", second.DuplicateCount, third.DuplicateCount)
	}
	if receipts := l.ListReceipts(); len(receipts) != 1 {
		t.Fatalf("receipt count = %d, want the three arrivals to share one receipt", len(receipts))
	}
	order := mustOrder(t, l, "order-1")
	if order.State != impl.OrderPending || order.AppliedSeq != 0 {
		t.Fatalf("order after duplicates = %+v, want it untouched and pending", order)
	}
}

func TestApplyAdvancesOrderOnce(t *testing.T) {
	l := newLedger(t)
	receipt := mustAccept(t, l, sampleNotification("wechat", "tx-1", 7, 100, "digest-1"))
	mustVerify(t, l, receipt.ReceiptID, "digest-1")
	order := mustApply(t, l, receipt.ReceiptID)
	if order.State != impl.OrderPaid || order.AppliedSeq != 7 || order.AppliedAt != 100 {
		t.Fatalf("order after apply = %+v, want paid at sequence 7 and time 100", order)
	}
	stored := mustOrder(t, l, "order-1")
	if stored.AppliedSeq != 7 {
		t.Fatalf("stored order applied sequence = %d, want 7", stored.AppliedSeq)
	}
	if _, err := l.ApplyReceipt(receipt.ReceiptID); !errors.Is(err, impl.ErrReceiptState) {
		t.Fatalf("second apply error = %v, want ErrReceiptState", err)
	}
	if again := mustOrder(t, l, "order-1"); again.AppliedSeq != 7 {
		t.Fatalf("order after the second apply = %+v, want it advanced only once", again)
	}
}

func TestTamperedDuplicateIsRejectedWithoutCounting(t *testing.T) {
	l := newLedger(t)
	base := sampleNotification("wechat", "tx-1", 7, 100, "digest-1")
	first := mustAccept(t, l, base)
	base.Digest = "tampered"
	if _, err := l.AcceptNotification(base); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("tampered duplicate error = %v, want ErrDigestMismatch", err)
	}
	receipts := l.ListReceipts()
	if len(receipts) != 1 {
		t.Fatalf("receipt count = %d, want the rejected arrival to create nothing", len(receipts))
	}
	if receipts[0].ReceiptID != first.ReceiptID || receipts[0].DuplicateCount != 0 {
		t.Fatalf("stored receipt = %+v, want an unchanged duplicate counter", receipts[0])
	}
}

func TestVerifyDigestFlow(t *testing.T) {
	l := newLedger(t)
	receipt := mustAccept(t, l, sampleNotification("wechat", "tx-1", 7, 100, "digest-1"))
	if _, err := l.VerifyDigest(receipt.ReceiptID, "other"); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("mismatched digest error = %v, want ErrDigestMismatch", err)
	}
	if current := l.ListReceipts()[0]; current.State != impl.ReceiptReceived {
		t.Fatalf("state after a failed verification = %q, want %q", current.State, impl.ReceiptReceived)
	}
	verified := mustVerify(t, l, receipt.ReceiptID, "digest-1")
	if verified.State != impl.ReceiptVerified {
		t.Fatalf("state after verification = %q, want %q", verified.State, impl.ReceiptVerified)
	}
	counted, err := l.MarkDuplicate(receipt.ReceiptID, 110)
	if err != nil {
		t.Fatalf("MarkDuplicate failed: %v", err)
	}
	if counted.DuplicateCount != 1 || counted.State != impl.ReceiptVerified {
		t.Fatalf("receipt after MarkDuplicate = %+v, want one duplicate on a verified receipt", counted)
	}
	if _, err := l.VerifyDigest("ghost", "digest-1"); !errors.Is(err, impl.ErrReceiptNotFound) {
		t.Fatalf("unknown receipt error = %v, want ErrReceiptNotFound", err)
	}
}

func TestApplyRequiresVerifiedReceipt(t *testing.T) {
	l := newLedger(t)
	receipt := mustAccept(t, l, sampleNotification("wechat", "tx-1", 7, 100, "digest-1"))
	if _, err := l.ApplyReceipt(receipt.ReceiptID); !errors.Is(err, impl.ErrReceiptState) {
		t.Fatalf("apply before verification error = %v, want ErrReceiptState", err)
	}
	if order := mustOrder(t, l, "order-1"); order.State != impl.OrderPending {
		t.Fatalf("order after a refused apply = %+v, want pending", order)
	}
	if _, err := l.GetOrder("ghost"); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown order error = %v, want ErrOrderNotFound", err)
	}
}

func TestNewerEventSequenceAdvancesOrder(t *testing.T) {
	l := newLedger(t)
	first := mustAccept(t, l, sampleNotification("wechat", "tx-1", 10, 1000, "digest-1"))
	mustVerify(t, l, first.ReceiptID, "digest-1")
	mustApply(t, l, first.ReceiptID)
	second := mustAccept(t, l, sampleNotification("alipay", "tx-2", 12, 1100, "digest-2"))
	mustVerify(t, l, second.ReceiptID, "digest-2")
	order := mustApply(t, l, second.ReceiptID)
	if order.AppliedSeq != 12 || order.AppliedAt != 1100 {
		t.Fatalf("order after the newer event = %+v, want sequence 12 at 1100", order)
	}
}

func TestOlderLateNotificationBecomesEvidenceOnly(t *testing.T) {
	l := newLedger(t)
	first := mustAccept(t, l, sampleNotification("wechat", "tx-1", 10, 1000, "digest-1"))
	mustVerify(t, l, first.ReceiptID, "digest-1")
	mustApply(t, l, first.ReceiptID)
	late := mustAccept(t, l, sampleNotification("alipay", "tx-2", 9, 1200, "digest-2"))
	mustVerify(t, l, late.ReceiptID, "digest-2")
	if _, err := l.ApplyReceipt(late.ReceiptID); !errors.Is(err, impl.ErrStaleEvent) {
		t.Fatalf("late notification error = %v, want ErrStaleEvent", err)
	}
	order := mustOrder(t, l, "order-1")
	if order.AppliedSeq != 10 || order.State != impl.OrderPaid {
		t.Fatalf("order after the late notification = %+v, want it unchanged at sequence 10", order)
	}
	receipts := l.ListByPayment("order-1")
	if len(receipts) != 2 {
		t.Fatalf("receipts of the order = %d, want the applied and the late record", len(receipts))
	}
	if receipts[0].ReceiptID != late.ReceiptID || receipts[0].State != impl.ReceiptLate {
		t.Fatalf("late receipt = %+v, want it recorded as evidence", receipts[0])
	}
	if receipts[1].ReceiptID != first.ReceiptID || receipts[1].State != impl.ReceiptApplied {
		t.Fatalf("applied receipt = %+v, want the original applied record", receipts[1])
	}
}

func TestEqualSequenceLaterEventTimeWins(t *testing.T) {
	l := newLedger(t)
	first := mustAccept(t, l, sampleNotification("wechat", "tx-1", 10, 1000, "digest-1"))
	mustVerify(t, l, first.ReceiptID, "digest-1")
	mustApply(t, l, first.ReceiptID)
	second := mustAccept(t, l, sampleNotification("alipay", "tx-2", 10, 2000, "digest-2"))
	mustVerify(t, l, second.ReceiptID, "digest-2")
	order := mustApply(t, l, second.ReceiptID)
	if order.AppliedSeq != 10 || order.AppliedAt != 2000 {
		t.Fatalf("order after the same sequence with a later time = %+v, want applied at 2000", order)
	}
}

func TestEqualSequenceEarlierEventTimeIsLate(t *testing.T) {
	l := newLedger(t)
	first := mustAccept(t, l, sampleNotification("wechat", "tx-1", 10, 1000, "digest-1"))
	mustVerify(t, l, first.ReceiptID, "digest-1")
	mustApply(t, l, first.ReceiptID)
	second := mustAccept(t, l, sampleNotification("alipay", "tx-2", 10, 500, "digest-2"))
	mustVerify(t, l, second.ReceiptID, "digest-2")
	if _, err := l.ApplyReceipt(second.ReceiptID); !errors.Is(err, impl.ErrStaleEvent) {
		t.Fatalf("earlier event time error = %v, want ErrStaleEvent", err)
	}
	if order := mustOrder(t, l, "order-1"); order.AppliedAt != 1000 {
		t.Fatalf("order applied time = %d, want the original 1000", order.AppliedAt)
	}
}

func TestEqualSequenceAndTimeKeepsTheFirstReceipt(t *testing.T) {
	l := newLedger(t)
	first := mustAccept(t, l, sampleNotification("wechat", "tx-1", 10, 1000, "digest-1"))
	mustVerify(t, l, first.ReceiptID, "digest-1")
	mustApply(t, l, first.ReceiptID)
	second := mustAccept(t, l, sampleNotification("alipay", "tx-2", 10, 1000, "digest-2"))
	mustVerify(t, l, second.ReceiptID, "digest-2")
	if _, err := l.ApplyReceipt(second.ReceiptID); !errors.Is(err, impl.ErrStaleEvent) {
		t.Fatalf("indistinguishable event error = %v, want ErrStaleEvent", err)
	}
	receipts := l.ListByPayment("order-1")
	if len(receipts) != 2 {
		t.Fatalf("receipts = %d, want the second arrival kept as evidence", len(receipts))
	}
	var secondState string
	for _, r := range receipts {
		if r.ReceiptID == second.ReceiptID {
			secondState = r.State
		}
	}
	if secondState != impl.ReceiptLate {
		t.Fatalf("second receipt state = %q, want %q", secondState, impl.ReceiptLate)
	}
}

func TestResolveOrderingComparesSequenceAndTime(t *testing.T) {
	l := newLedger(t)
	cases := []struct {
		seqA, atA, seqB, atB int64
		want                 int
	}{
		{5, 100, 3, 200, 1},
		{3, 100, 5, 200, -1},
		{5, 100, 5, 200, -1},
		{5, 200, 5, 100, 1},
		{5, 100, 5, 100, 0},
	}
	for _, c := range cases {
		got := l.ResolveOrdering(c.seqA, c.atA, c.seqB, c.atB)
		if got != c.want {
			t.Fatalf("ResolveOrdering(%d, %d, %d, %d) = %d, want %d", c.seqA, c.atA, c.seqB, c.atB, got, c.want)
		}
	}
}

func TestSealRequiresAppliedReceipt(t *testing.T) {
	l := newLedger(t)
	receipt := mustAccept(t, l, sampleNotification("wechat", "tx-1", 7, 100, "digest-1"))
	mustVerify(t, l, receipt.ReceiptID, "digest-1")
	mustApply(t, l, receipt.ReceiptID)
	sealed, err := l.SealReceipt(receipt.ReceiptID)
	if err != nil {
		t.Fatalf("SealReceipt failed: %v", err)
	}
	if sealed.State != impl.ReceiptSealed {
		t.Fatalf("sealed receipt state = %q, want %q", sealed.State, impl.ReceiptSealed)
	}
	if _, err := l.SealReceipt(receipt.ReceiptID); !errors.Is(err, impl.ErrReceiptState) {
		t.Fatalf("second seal error = %v, want ErrReceiptState", err)
	}
	other := mustAccept(t, l, sampleNotification("wechat", "tx-9", 9, 300, "digest-9"))
	if _, err := l.SealReceipt(other.ReceiptID); !errors.Is(err, impl.ErrReceiptState) {
		t.Fatalf("seal of an unverified receipt error = %v, want ErrReceiptState", err)
	}
}

func TestReplayPendingListsUnappliedReceipts(t *testing.T) {
	l := newLedger(t)
	applied := mustAccept(t, l, sampleNotification("wechat", "tx-1", 2, 100, "digest-1"))
	mustVerify(t, l, applied.ReceiptID, "digest-1")
	mustApply(t, l, applied.ReceiptID)
	low := mustAccept(t, l, sampleNotification("wechat", "tx-2", 5, 200, "digest-2"))
	mustVerify(t, l, low.ReceiptID, "digest-2")
	high := mustAccept(t, l, sampleNotification("wechat", "tx-3", 7, 300, "digest-3"))
	mustVerify(t, l, high.ReceiptID, "digest-3")
	pending := l.ReplayPending()
	if len(pending) != 2 {
		t.Fatalf("pending receipts = %d, want the two unapplied ones", len(pending))
	}
	if pending[0].ReceiptID != low.ReceiptID || pending[1].ReceiptID != high.ReceiptID {
		t.Fatalf("pending order = %+v, want ascending event sequence", pending)
	}
}

func TestSnapshotRestorePreservesCounters(t *testing.T) {
	l := newLedger(t)
	base := sampleNotification("wechat", "tx-1", 10, 1000, "digest-1")
	receipt := mustAccept(t, l, base)
	base.ReceivedAt = 1001
	mustAccept(t, l, base)
	base.ReceivedAt = 1002
	mustAccept(t, l, base)
	mustVerify(t, l, receipt.ReceiptID, "digest-1")
	mustApply(t, l, receipt.ReceiptID)
	if _, err := l.SealReceipt(receipt.ReceiptID); err != nil {
		t.Fatalf("SealReceipt failed: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLedger(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	receipts := restored.ListReceipts()
	if len(receipts) != 1 {
		t.Fatalf("restored receipts = %d, want 1", len(receipts))
	}
	if receipts[0].State != impl.ReceiptSealed || receipts[0].DuplicateCount != 2 {
		t.Fatalf("restored receipt = %+v, want a sealed record with two duplicates", receipts[0])
	}
	order := mustOrder(t, restored, "order-1")
	if order.State != impl.OrderPaid || order.AppliedSeq != 10 {
		t.Fatalf("restored order = %+v, want it paid at sequence 10", order)
	}
	if pending := restored.ReplayPending(); len(pending) != 0 {
		t.Fatalf("restored pending receipts = %d, want none", len(pending))
	}
	if _, err := restored.SealReceipt(receipts[0].ReceiptID); !errors.Is(err, impl.ErrReceiptState) {
		t.Fatalf("seal after restore error = %v, want ErrReceiptState", err)
	}
}
