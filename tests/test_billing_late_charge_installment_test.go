package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch56-go-app-billing-02"
)

func newBillingTestBook() *impl.LateChargeBook {
	return impl.NewLateChargeBook(impl.LateChargeConfig{
		CapRatio:   0.10,
		PendingTTL: 24 * time.Hour,
	})
}

func registerBillingTestBill(t *testing.T, book *impl.LateChargeBook, bill impl.Bill) {
	t.Helper()
	if err := book.RegisterBill(bill); err != nil {
		t.Fatalf("RegisterBill returned error: %v", err)
	}
}

func billingTestUsage() impl.LateUsage {
	return impl.LateUsage{
		ID:             "usage-1",
		BillID:         "bill-1",
		AccountID:      "acct-1",
		MeterKey:       "egress-gb",
		MeterVersion:   "meter-v2",
		PeriodStart:    time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		PeriodEnd:      time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		Quantity:       10,
		UnitPriceCents: 500,
	}
}

func TestRegisterBillValidatesInput(t *testing.T) {
	book := newBillingTestBook()
	if err := book.RegisterBill(impl.Bill{ID: "", AccountID: "acct-1", Period: "2026-05", AmountCents: 1000}); !errors.Is(err, impl.ErrInvalidBill) {
		t.Fatalf("empty bill id error = %v, want ErrInvalidBill", err)
	}
	if err := book.RegisterBill(impl.Bill{ID: "bad", AccountID: "acct-1", Period: "2026-05", AmountCents: -1}); !errors.Is(err, impl.ErrInvalidBill) {
		t.Fatalf("negative bill amount error = %v, want ErrInvalidBill", err)
	}
	bill := impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed}
	registerBillingTestBill(t, book, bill)
	if err := book.RegisterBill(bill); !errors.Is(err, impl.ErrBillExists) {
		t.Fatalf("duplicate bill error = %v, want ErrBillExists", err)
	}
	stored, ok := book.BillOf("bill-1")
	if !ok {
		t.Fatal("BillOf did not find registered bill")
	}
	if stored.AccountID != "acct-1" || stored.AmountCents != 100000 {
		t.Fatalf("stored bill = %+v, want account acct-1 amount 100000", stored)
	}
}

func TestSubmitLateUsageCreatesPendingCharge(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	usage := billingTestUsage()
	charge, err := book.SubmitLateUsage(usage)
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	if charge.AmountCents != 5000 {
		t.Fatalf("charge amount = %d, want 5000", charge.AmountCents)
	}
	if charge.Status != impl.ChargePending {
		t.Fatalf("charge status = %q, want %q", charge.Status, impl.ChargePending)
	}
	if charge.Fingerprint == "" {
		t.Fatal("charge fingerprint is empty")
	}
	if charge.Fingerprint != book.FingerprintUsage(usage) {
		t.Fatalf("charge fingerprint = %q, want %q", charge.Fingerprint, book.FingerprintUsage(usage))
	}
}

func TestSameFingerprintCreatesOneCharge(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	usage := billingTestUsage()
	first, err := book.SubmitLateUsage(usage)
	if err != nil {
		t.Fatalf("first SubmitLateUsage returned error: %v", err)
	}
	second, err := book.SubmitLateUsage(usage)
	if err != nil {
		t.Fatalf("second SubmitLateUsage returned error: %v", err)
	}
	if !second.Duplicate {
		t.Fatal("second submission was not marked Duplicate")
	}
	if second.ID != first.ID {
		t.Fatalf("second charge id = %q, want %q", second.ID, first.ID)
	}
	if got := len(book.ChargesForBill("bill-1")); got != 1 {
		t.Fatalf("charge count = %d, want 1", got)
	}
}

func TestFingerprintStableAndDistinct(t *testing.T) {
	book := newBillingTestBook()
	usage := billingTestUsage()
	fp := book.FingerprintUsage(usage)
	if fp == "" {
		t.Fatal("FingerprintUsage returned empty fingerprint")
	}
	if again := book.FingerprintUsage(usage); again != fp {
		t.Fatalf("same usage fingerprint = %q, want %q", again, fp)
	}
	other := usage
	other.MeterKey = "storage-gb"
	if book.FingerprintUsage(other) == fp {
		t.Fatal("different meter key produced the same fingerprint")
	}
	other = usage
	other.MeterVersion = "meter-v3"
	if book.FingerprintUsage(other) == fp {
		t.Fatal("different meter version produced the same fingerprint")
	}
}

func TestCapForPeriodUsesOriginalBillAmount(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 200000, Status: impl.BillClosed})
	cap, err := book.CapForPeriod("bill-1")
	if err != nil {
		t.Fatalf("CapForPeriod returned error: %v", err)
	}
	if cap != 20000 {
		t.Fatalf("cap = %d, want 20000", cap)
	}
	if _, err := book.CapForPeriod("missing"); !errors.Is(err, impl.ErrBillNotFound) {
		t.Fatalf("missing bill cap error = %v, want ErrBillNotFound", err)
	}
	badBook := impl.NewLateChargeBook(impl.LateChargeConfig{CapRatio: 1.5, PendingTTL: time.Hour})
	if err := badBook.RegisterBill(impl.Bill{ID: "bill-2", AccountID: "acct-2", Period: "2026-05", AmountCents: 1000, Status: impl.BillClosed}); err != nil {
		t.Fatalf("RegisterBill on bad config returned error: %v", err)
	}
	if _, err := badBook.CapForPeriod("bill-2"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("invalid cap ratio error = %v, want ErrInvalidConfig", err)
	}
}

func TestChargeOverCapSplitsExcess(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	usage := billingTestUsage()
	usage.Quantity = 25
	usage.UnitPriceCents = 1000
	charge, err := book.SubmitLateUsage(usage)
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	if charge.AmountCents != 25000 {
		t.Fatalf("charge amount = %d, want 25000", charge.AmountCents)
	}
	installments, err := book.SplitInstallments(charge.ID)
	if err != nil {
		t.Fatalf("SplitInstallments returned error: %v", err)
	}
	if len(installments) < 2 {
		t.Fatalf("installment count = %d, want at least 2", len(installments))
	}
	if installments[0].AmountCents != 10000 {
		t.Fatalf("first installment = %d, want 10000", installments[0].AmountCents)
	}
	var total int64
	for _, installment := range installments {
		total += installment.AmountCents
	}
	if total != 25000 {
		t.Fatalf("installment total = %d, want 25000", total)
	}
}

func TestChargeWithinCapHasSingleInstallment(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	usage := billingTestUsage()
	usage.Quantity = 16
	usage.UnitPriceCents = 500
	charge, err := book.SubmitLateUsage(usage)
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	installments, err := book.SplitInstallments(charge.ID)
	if err != nil {
		t.Fatalf("SplitInstallments returned error: %v", err)
	}
	if len(installments) != 1 {
		t.Fatalf("installment count = %d, want 1", len(installments))
	}
	if installments[0].AmountCents != 8000 {
		t.Fatalf("installment amount = %d, want 8000", installments[0].AmountCents)
	}
}

func TestConfirmChargePostsReceivable(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	charge, err := book.SubmitLateUsage(billingTestUsage())
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	if got := len(book.Receivables("acct-1")); got != 0 {
		t.Fatalf("receivable count before confirm = %d, want 0", got)
	}
	confirmed, err := book.ConfirmCharge(charge.ID, time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ConfirmCharge returned error: %v", err)
	}
	if confirmed.Status != impl.ChargeConfirmed {
		t.Fatalf("confirmed status = %q, want %q", confirmed.Status, impl.ChargeConfirmed)
	}
	receivables := book.Receivables("acct-1")
	if len(receivables) != 1 {
		t.Fatalf("receivable count = %d, want 1", len(receivables))
	}
	if receivables[0].AmountCents != 5000 {
		t.Fatalf("receivable amount = %d, want 5000", receivables[0].AmountCents)
	}
	if _, err := book.ConfirmCharge(charge.ID, time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)); !errors.Is(err, impl.ErrChargeState) {
		t.Fatalf("second confirm error = %v, want ErrChargeState", err)
	}
	if got := len(book.Receivables("acct-1")); got != 1 {
		t.Fatalf("receivable count after second confirm = %d, want 1", got)
	}
}

func TestUnconfirmedChargeNotInReceivables(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	charge, err := book.SubmitLateUsage(billingTestUsage())
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	if got := len(book.Receivables("acct-1")); got != 0 {
		t.Fatalf("receivable count = %d, want 0 for pending charge", got)
	}
	stored, ok := book.ChargeOf(charge.ID)
	if !ok {
		t.Fatal("ChargeOf did not find submitted charge")
	}
	if stored.Status != impl.ChargePending {
		t.Fatalf("charge status = %q, want %q", stored.Status, impl.ChargePending)
	}
}

func TestPaidBillIssuesCreditNote(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Paid: true, Status: impl.BillClosed})
	charge, err := book.SubmitLateUsage(billingTestUsage())
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	note, err := book.IssueCreditNote(charge.ID, time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("IssueCreditNote returned error: %v", err)
	}
	if note.ID == "" || note.ChargeID != charge.ID {
		t.Fatalf("credit note = %+v, want charge %s", note, charge.ID)
	}
	if note.AmountCents != charge.AmountCents {
		t.Fatalf("credit note amount = %d, want %d", note.AmountCents, charge.AmountCents)
	}
	if got := len(book.Receivables("acct-1")); got != 0 {
		t.Fatalf("receivable count after credit note = %d, want 0", got)
	}
}

func TestExpirePendingMarksOldCharges(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	charge, err := book.SubmitLateUsage(billingTestUsage())
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	expired, err := book.ExpirePending(time.Now().Add(48 * time.Hour))
	if err != nil {
		t.Fatalf("ExpirePending returned error: %v", err)
	}
	if len(expired) != 1 || expired[0] != charge.ID {
		t.Fatalf("expired charges = %v, want [%s]", expired, charge.ID)
	}
	stored, ok := book.ChargeOf(charge.ID)
	if !ok {
		t.Fatal("ChargeOf did not find expired charge")
	}
	if stored.Status != impl.ChargeExpired {
		t.Fatalf("expired charge status = %q, want %q", stored.Status, impl.ChargeExpired)
	}
}

func TestOriginalBillAmountReadOnly(t *testing.T) {
	book := newBillingTestBook()
	original := impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed}
	registerBillingTestBill(t, book, original)
	charge, err := book.SubmitLateUsage(billingTestUsage())
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	if _, err := book.ConfirmCharge(charge.ID, time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("ConfirmCharge returned error: %v", err)
	}
	stored, ok := book.BillOf("bill-1")
	if !ok {
		t.Fatal("BillOf did not find original bill")
	}
	if stored.AmountCents != original.AmountCents {
		t.Fatalf("bill amount = %d, want unchanged %d", stored.AmountCents, original.AmountCents)
	}
	if stored.Paid != original.Paid || stored.Status != original.Status {
		t.Fatalf("bill = %+v, want paid/status unchanged", stored)
	}
}

func TestInstallmentsUseConsecutiveLaterPeriods(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 200000, Status: impl.BillClosed})
	usage := billingTestUsage()
	usage.Quantity = 65
	usage.UnitPriceCents = 1000
	charge, err := book.SubmitLateUsage(usage)
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	installments, err := book.SplitInstallments(charge.ID)
	if err != nil {
		t.Fatalf("SplitInstallments returned error: %v", err)
	}
	if len(installments) < 2 {
		t.Fatalf("installment count = %d, want at least 2", len(installments))
	}
	if installments[0].Period != "2026-05" || installments[0].AmountCents != 20000 {
		t.Fatalf("first installment = %+v, want 2026-05 amount 20000", installments[0])
	}
	var total int64
	for i, installment := range installments {
		if i > 0 && installment.Period <= installments[i-1].Period {
			t.Fatalf("installment periods not increasing: %q then %q", installments[i-1].Period, installment.Period)
		}
		if installment.AmountCents > 20000 {
			t.Fatalf("installment %+v exceeds cap 20000", installment)
		}
		total += installment.AmountCents
	}
	if total != 65000 {
		t.Fatalf("installment total = %d, want 65000", total)
	}
}

func TestConfirmExpiredChargeRejected(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	charge, err := book.SubmitLateUsage(billingTestUsage())
	if err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	if _, err := book.ExpirePending(time.Now().Add(48 * time.Hour)); err != nil {
		t.Fatalf("ExpirePending returned error: %v", err)
	}
	if _, err := book.ConfirmCharge(charge.ID, time.Date(2026, 6, 3, 9, 0, 0, 0, time.UTC)); !errors.Is(err, impl.ErrChargeState) {
		t.Fatalf("confirm expired charge error = %v, want ErrChargeState", err)
	}
	if got := len(book.Receivables("acct-1")); got != 0 {
		t.Fatalf("receivable count = %d, want 0", got)
	}
}

func TestSnapshotRestoreKeepsFingerprintDedup(t *testing.T) {
	book := newBillingTestBook()
	registerBillingTestBill(t, book, impl.Bill{ID: "bill-1", AccountID: "acct-1", Period: "2026-05", AmountCents: 100000, Status: impl.BillClosed})
	usage := billingTestUsage()
	if _, err := book.SubmitLateUsage(usage); err != nil {
		t.Fatalf("SubmitLateUsage returned error: %v", err)
	}
	data, err := book.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewLateChargeBook(impl.LateChargeConfig{CapRatio: 0.10, PendingTTL: 24 * time.Hour})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	again, err := restored.SubmitLateUsage(usage)
	if err != nil {
		t.Fatalf("restored SubmitLateUsage returned error: %v", err)
	}
	if !again.Duplicate {
		t.Fatal("resubmission after restore was not marked Duplicate")
	}
	if got := len(restored.ChargesForBill("bill-1")); got != 1 {
		t.Fatalf("restored charge count = %d, want 1", got)
	}
}
