package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-payment-05"
)

func newPaymentArbiter(t *testing.T) *impl.DuplicatePaymentArbiter {
	t.Helper()
	a := impl.NewDuplicatePaymentArbiter(60)
	if err := a.SetChannelPriority("alipay", 1); err != nil {
		t.Fatalf("SetChannelPriority(alipay) failed: %v", err)
	}
	if err := a.SetChannelPriority("wechat", 2); err != nil {
		t.Fatalf("SetChannelPriority(wechat) failed: %v", err)
	}
	return a
}

func mustCapture(t *testing.T, a *impl.DuplicatePaymentArbiter, orderID, captureID, channel string, amount, successAt int64) impl.Capture {
	t.Helper()
	capture, err := a.RegisterCapture(orderID, captureID, channel, amount, successAt)
	if err != nil {
		t.Fatalf("RegisterCapture(%q, %q, %q, %d, %d) failed: %v", orderID, captureID, channel, amount, successAt, err)
	}
	return capture
}

func mustElect(t *testing.T, a *impl.DuplicatePaymentArbiter, orderID string) impl.PrimaryElection {
	t.Helper()
	election, err := a.ElectPrimary(orderID)
	if err != nil {
		t.Fatalf("ElectPrimary(%q) failed: %v", orderID, err)
	}
	return election
}

func mustOpenCase(t *testing.T, a *impl.DuplicatePaymentArbiter, orderID string) impl.RefundCase {
	t.Helper()
	c, err := a.OpenRefundCase(orderID, "ops-1")
	if err != nil {
		t.Fatalf("OpenRefundCase(%q) failed: %v", orderID, err)
	}
	return c
}

func TestSetChannelPriorityRejectsInvalidInput(t *testing.T) {
	a := impl.NewDuplicatePaymentArbiter(60)
	if err := a.SetChannelPriority("  ", 1); !errors.Is(err, impl.ErrInvalidChannel) {
		t.Fatalf("SetChannelPriority with blank channel error = %v, want ErrInvalidChannel", err)
	}
	if err := a.SetChannelPriority("alipay", 0); !errors.Is(err, impl.ErrInvalidPriority) {
		t.Fatalf("SetChannelPriority with zero priority error = %v, want ErrInvalidPriority", err)
	}
	if err := a.SetChannelPriority("alipay", 1); err != nil {
		t.Fatalf("SetChannelPriority(alipay, 1) failed: %v", err)
	}
}

func TestRegisterCaptureValidatesInput(t *testing.T) {
	a := newPaymentArbiter(t)
	if _, err := a.RegisterCapture("", "c1", "alipay", 100, 10); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("RegisterCapture with blank order error = %v, want ErrInvalidOrder", err)
	}
	if _, err := a.RegisterCapture("o1", "", "alipay", 100, 10); !errors.Is(err, impl.ErrInvalidCapture) {
		t.Fatalf("RegisterCapture with blank capture error = %v, want ErrInvalidCapture", err)
	}
	if _, err := a.RegisterCapture("o1", "c1", "", 100, 10); !errors.Is(err, impl.ErrInvalidChannel) {
		t.Fatalf("RegisterCapture with blank channel error = %v, want ErrInvalidChannel", err)
	}
	if _, err := a.RegisterCapture("o1", "c1", "alipay", 0, 10); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("RegisterCapture with zero amount error = %v, want ErrInvalidAmount", err)
	}
	if _, err := a.RegisterCapture("o1", "c1", "alipay", 100, 0); !errors.Is(err, impl.ErrInvalidTime) {
		t.Fatalf("RegisterCapture with zero success time error = %v, want ErrInvalidTime", err)
	}
	if _, err := a.RegisterCapture("o1", "c1", "paypal", 100, 10); !errors.Is(err, impl.ErrUnknownChannel) {
		t.Fatalf("RegisterCapture with unknown channel error = %v, want ErrUnknownChannel", err)
	}
}

func TestRegisterCaptureRejectsDuplicateCaptureID(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c1", "alipay", 100, 10)
	if _, err := a.RegisterCapture("o2", "c1", "wechat", 100, 20); !errors.Is(err, impl.ErrDuplicateCapture) {
		t.Fatalf("duplicate capture id error = %v, want ErrDuplicateCapture", err)
	}
	if got := len(a.ListByOrder("o1")); got != 1 {
		t.Fatalf("order captures = %d, want 1", got)
	}
}

func TestRegisterCaptureStartsAsSuccess(t *testing.T) {
	a := newPaymentArbiter(t)
	capture := mustCapture(t, a, "o1", "c1", "alipay", 1999, 100)
	if capture.OrderID != "o1" || capture.CaptureID != "c1" || capture.Channel != "alipay" {
		t.Fatalf("capture identity = %+v, want o1/c1/alipay", capture)
	}
	if capture.Amount != 1999 || capture.SuccessAt != 100 || capture.State != impl.CaptureSuccess {
		t.Fatalf("capture fields = %+v, want amount 1999 at 100 state success", capture)
	}
}

func TestDetectDuplicateWithinWindow(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c1", "alipay", 100, 100)
	mustCapture(t, a, "o1", "c2", "wechat", 100, 130)
	verdict, err := a.DetectDuplicate("o1")
	if err != nil {
		t.Fatalf("DetectDuplicate failed: %v", err)
	}
	if !verdict.Duplicate || len(verdict.Others) != 1 {
		t.Fatalf("verdict = %+v, want duplicate with one other capture", verdict)
	}
	if verdict.Primary.CaptureID != "c1" || verdict.Others[0].CaptureID != "c2" {
		t.Fatalf("verdict captures = %+v, want primary c1 other c2", verdict)
	}
	mustCapture(t, a, "o2", "c3", "alipay", 100, 100)
	mustCapture(t, a, "o2", "c4", "alipay", 100, 110)
	sameChannel, err := a.DetectDuplicate("o2")
	if err != nil {
		t.Fatalf("DetectDuplicate(o2) failed: %v", err)
	}
	if sameChannel.Duplicate {
		t.Fatalf("same-channel captures reported as duplicate: %+v", sameChannel)
	}
}

func TestDetectDuplicateOutsideWindow(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c1", "alipay", 100, 100)
	mustCapture(t, a, "o1", "c2", "wechat", 100, 200)
	verdict, err := a.DetectDuplicate("o1")
	if err != nil {
		t.Fatalf("DetectDuplicate failed: %v", err)
	}
	if verdict.Duplicate || len(verdict.Others) != 0 {
		t.Fatalf("verdict outside window = %+v, want no duplicate", verdict)
	}
}

func TestElectPrimaryPicksEarliestSuccess(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c-late", "alipay", 100, 150)
	mustCapture(t, a, "o1", "c-early", "wechat", 100, 100)
	election := mustElect(t, a, "o1")
	if election.Primary.CaptureID != "c-early" {
		t.Fatalf("elected primary = %q, want c-early", election.Primary.CaptureID)
	}
	if election.Reason == "" || len(election.Candidates) != 2 {
		t.Fatalf("election = %+v, want reason and two candidates", election)
	}
	again := mustElect(t, a, "o1")
	if again.Primary.CaptureID != "c-early" {
		t.Fatalf("repeated election primary = %q, want c-early", again.Primary.CaptureID)
	}
	list := a.ListByOrder("o1")
	states := map[string]string{}
	for _, capture := range list {
		states[capture.CaptureID] = capture.State
	}
	if states["c-early"] != impl.CapturePrimary || states["c-late"] != impl.CaptureDuplicate {
		t.Fatalf("capture states = %+v, want c-early primary and c-late duplicate", states)
	}
}

func TestElectPrimaryUsesChannelPriorityOnTie(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c-wechat", "wechat", 100, 100)
	mustCapture(t, a, "o1", "c-alipay", "alipay", 100, 100)
	election := mustElect(t, a, "o1")
	if election.Primary.CaptureID != "c-alipay" {
		t.Fatalf("tied election primary = %q, want c-alipay", election.Primary.CaptureID)
	}
}

func TestElectPrimaryRequiresTwoCaptures(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c1", "alipay", 100, 100)
	verdict, err := a.DetectDuplicate("o1")
	if err != nil {
		t.Fatalf("DetectDuplicate failed: %v", err)
	}
	if verdict.Duplicate {
		t.Fatalf("single capture reported as duplicate: %+v", verdict)
	}
	if _, err := a.ElectPrimary("o1"); !errors.Is(err, impl.ErrNoDuplicate) {
		t.Fatalf("ElectPrimary on single capture error = %v, want ErrNoDuplicate", err)
	}
}

func TestSettleRequiresArbitrationAndOnlyPrimary(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c1", "alipay", 100, 100)
	mustCapture(t, a, "o1", "c2", "wechat", 100, 130)
	if _, err := a.SettleCapture("o1", "c1"); !errors.Is(err, impl.ErrArbitrationRequired) {
		t.Fatalf("settle before election error = %v, want ErrArbitrationRequired", err)
	}
	mustElect(t, a, "o1")
	settled, err := a.SettleCapture("o1", "c1")
	if err != nil {
		t.Fatalf("SettleCapture(primary) failed: %v", err)
	}
	if settled.State != impl.CaptureSettled {
		t.Fatalf("settled capture state = %q, want settled", settled.State)
	}
	if _, err := a.SettleCapture("o1", "c2"); !errors.Is(err, impl.ErrDuplicateSettle) {
		t.Fatalf("settle duplicate error = %v, want ErrDuplicateSettle", err)
	}
}

func TestOpenRefundCaseRequiresDuplicate(t *testing.T) {
	a := newPaymentArbiter(t)
	mustCapture(t, a, "o1", "c1", "alipay", 100, 100)
	if _, err := a.OpenRefundCase("o1", "ops-1"); !errors.Is(err, impl.ErrNoDuplicate) {
		t.Fatalf("OpenRefundCase without duplicate error = %v, want ErrNoDuplicate", err)
	}
	mustCapture(t, a, "o1", "c2", "wechat", 80, 120)
	c, err := a.OpenRefundCase("o1", "ops-1")
	if err != nil {
		t.Fatalf("OpenRefundCase failed: %v", err)
	}
	if c.State != impl.CasePending || c.PrimaryCaptureID != "c1" || c.DuplicateCaptureID != "c2" {
		t.Fatalf("refund case = %+v, want pending c1/c2", c)
	}
	if c.Amount != 80 || c.Refunded {
		t.Fatalf("refund case amount/refunded = %d/%v, want 80/false", c.Amount, c.Refunded)
	}
	if _, err := a.OpenRefundCase("o1", "ops-1"); !errors.Is(err, impl.ErrCaseExists) {
		t.Fatalf("second OpenRefundCase error = %v, want ErrCaseExists", err)
	}
}

func TestConfirmRefundRequiresPendingCase(t *testing.T) {
	a := newPaymentArbiter(t)
	c := mustOpenCaseForTwo(t, a, "o1")
	if _, err := a.ExecuteRefund(c.CaseID); !errors.Is(err, impl.ErrNotConfirmed) {
		t.Fatalf("ExecuteRefund before confirm error = %v, want ErrNotConfirmed", err)
	}
	stored, err := a.GetCase(c.CaseID)
	if err != nil {
		t.Fatalf("GetCase failed: %v", err)
	}
	if stored.Refunded {
		t.Fatalf("refund executed without confirmation")
	}
	if _, err := a.ConfirmRefund(c.CaseID, " "); !errors.Is(err, impl.ErrInvalidOperator) {
		t.Fatalf("ConfirmRefund with blank operator error = %v, want ErrInvalidOperator", err)
	}
	confirmed, err := a.ConfirmRefund(c.CaseID, "ops-2")
	if err != nil {
		t.Fatalf("ConfirmRefund failed: %v", err)
	}
	if confirmed.State != impl.CaseConfirmed || confirmed.ConfirmedBy != "ops-2" {
		t.Fatalf("confirmed case = %+v, want confirmed by ops-2", confirmed)
	}
	if _, err := a.ConfirmRefund(c.CaseID, "ops-2"); !errors.Is(err, impl.ErrCaseState) {
		t.Fatalf("repeat ConfirmRefund error = %v, want ErrCaseState", err)
	}
}

func TestExecuteRefundBlocksAfterPrimaryRefund(t *testing.T) {
	a := newPaymentArbiter(t)
	c := mustOpenCaseForTwo(t, a, "o1")
	reopened, err := a.MarkPrimaryRefunded("o1")
	if err != nil {
		t.Fatalf("MarkPrimaryRefunded failed: %v", err)
	}
	if reopened.State != impl.CaseRearbitrate {
		t.Fatalf("case state after primary refund = %q, want rearbitrating", reopened.State)
	}
	if _, err := a.ConfirmRefund(c.CaseID, "ops-2"); !errors.Is(err, impl.ErrCaseState) {
		t.Fatalf("ConfirmRefund after primary refund error = %v, want ErrCaseState", err)
	}
	if _, err := a.ExecuteRefund(c.CaseID); !errors.Is(err, impl.ErrCaseState) {
		t.Fatalf("ExecuteRefund after primary refund error = %v, want ErrCaseState", err)
	}
	stored, err := a.GetCase(c.CaseID)
	if err != nil {
		t.Fatalf("GetCase failed: %v", err)
	}
	if stored.Refunded {
		t.Fatalf("duplicate refunded after primary refund")
	}
}

func TestRejectAndEscalateCloseCase(t *testing.T) {
	a := newPaymentArbiter(t)
	rejected := mustOpenCaseForTwo(t, a, "o1")
	closed, err := a.RejectDuplicate(rejected.CaseID, "ops-3", "same acquiring channel")
	if err != nil {
		t.Fatalf("RejectDuplicate failed: %v", err)
	}
	if closed.State != impl.CaseClosed || closed.Note == "" || closed.Refunded {
		t.Fatalf("rejected case = %+v, want closed with note and no refund", closed)
	}
	escalated := mustOpenCaseForTwo(t, a, "o2")
	manual, err := a.EscalateManual(escalated.CaseID, "needs finance review")
	if err != nil {
		t.Fatalf("EscalateManual failed: %v", err)
	}
	if manual.State != impl.CaseManualReview || manual.Note != "needs finance review" {
		t.Fatalf("escalated case = %+v, want manual review with note", manual)
	}
	if _, err := a.RejectDuplicate("missing", "ops-3", "x"); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("RejectDuplicate on missing case error = %v, want ErrCaseNotFound", err)
	}
}

func TestConcurrentExecuteRefundOnlyOnce(t *testing.T) {
	a := newPaymentArbiter(t)
	c := mustOpenCaseForTwo(t, a, "o1")
	if _, err := a.ConfirmRefund(c.CaseID, "ops-2"); err != nil {
		t.Fatalf("ConfirmRefund failed: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.ExecuteRefund(c.CaseID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	ok, refunded := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, impl.ErrAlreadyRefunded):
			refunded++
		default:
			t.Fatalf("unexpected concurrent refund error: %v", err)
		}
	}
	if ok != 1 || refunded != 7 {
		t.Fatalf("concurrent refund outcome ok=%d already=%d, want 1/7", ok, refunded)
	}
	stored, err := a.GetCase(c.CaseID)
	if err != nil {
		t.Fatalf("GetCase failed: %v", err)
	}
	if !stored.Refunded || stored.State != impl.CaseRefunded {
		t.Fatalf("stored case = %+v, want refunded", stored)
	}
}

func mustOpenCaseForTwo(t *testing.T, a *impl.DuplicatePaymentArbiter, orderID string) impl.RefundCase {
	t.Helper()
	mustCapture(t, a, orderID, orderID+"-c1", "alipay", 100, 100)
	mustCapture(t, a, orderID, orderID+"-c2", "wechat", 80, 120)
	return mustOpenCase(t, a, orderID)
}
