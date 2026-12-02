package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-payment-03"
)

func newPaymentGuard(t *testing.T) *impl.PaymentTransitionGuard {
	t.Helper()
	g := impl.NewPaymentTransitionGuard()
	declarations := []struct {
		from, to, actor string
		credential      bool
	}{
		{impl.StatePending, impl.StatePaid, "cashier", false},
		{impl.StatePending, impl.StateClosed, "cashier", false},
		{impl.StatePaid, impl.StateRefunding, "refund-clerk", false},
		{impl.StateRefunding, impl.StateRefunded, "refund-clerk", false},
		{impl.StateRefunding, impl.StatePaid, "refund-clerk", false},
	}
	for _, d := range declarations {
		if _, err := g.DeclareTransition(d.from, d.to, d.actor, d.credential); err != nil {
			t.Fatalf("DeclareTransition(%q, %q, %q) failed: %v", d.from, d.to, d.actor, err)
		}
	}
	return g
}

func paymentCode(err error) string {
	var guardErr *impl.GuardError
	if errors.As(err, &guardErr) {
		return guardErr.Code
	}
	return ""
}

func mustCreatePayment(t *testing.T, g *impl.PaymentTransitionGuard, paymentID string) impl.Payment {
	t.Helper()
	payment, err := g.CreatePayment(paymentID, impl.StatePending)
	if err != nil {
		t.Fatalf("CreatePayment(%q) failed: %v", paymentID, err)
	}
	return payment
}

func TestDeclareTransitionRejectsDuplicateAndBadState(t *testing.T) {
	g := impl.NewPaymentTransitionGuard()
	if _, err := g.DeclareTransition(impl.StatePending, impl.StatePaid, "cashier", false); err != nil {
		t.Fatalf("first declaration failed: %v", err)
	}
	if _, err := g.DeclareTransition(impl.StatePending, impl.StatePaid, "cashier", false); !errors.Is(err, impl.ErrTransitionExists) {
		t.Fatalf("duplicate declaration error = %v, want ErrTransitionExists", err)
	}
	if _, err := g.DeclareTransition("weird", impl.StatePaid, "cashier", false); !errors.Is(err, impl.ErrUnknownState) {
		t.Fatalf("unknown state error = %v, want ErrUnknownState", err)
	}
	if _, err := g.DeclareTransition(impl.StateClosed, impl.StatePaid, "cashier", false); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("terminal source error = %v, want ErrInvalidTransition", err)
	}
}

func TestListAllowedReturnsSortedTargets(t *testing.T) {
	g := newPaymentGuard(t)
	allowed := g.ListAllowed(impl.StatePending)
	if len(allowed) != 2 {
		t.Fatalf("allowed count = %d, want 2", len(allowed))
	}
	if allowed[0].To != impl.StateClosed || allowed[1].To != impl.StatePaid {
		t.Fatalf("allowed targets = %+v, want closed then paid", allowed)
	}
	if got := g.ListAllowed("weird"); len(got) != 0 {
		t.Fatalf("unknown state allowed = %+v, want none", got)
	}
}

func TestCreatePaymentStartsPendingAtVersionZero(t *testing.T) {
	g := newPaymentGuard(t)
	payment := mustCreatePayment(t, g, "pay-1")
	if payment.State != impl.StatePending || payment.Version != 0 || payment.Terminal {
		t.Fatalf("payment = %+v, want pending version 0 unsealed", payment)
	}
	if _, err := g.CreatePayment("pay-1", impl.StatePending); !errors.Is(err, impl.ErrPaymentExists) {
		t.Fatalf("duplicate payment error = %v, want ErrPaymentExists", err)
	}
	if _, err := g.CreatePayment("pay-2", impl.StatePaid); !errors.Is(err, impl.ErrInvalidInitialState) {
		t.Fatalf("non-pending initial error = %v, want ErrInvalidInitialState", err)
	}
}

func TestApplyIllegalTransitionRejectedWithCode(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StateRefunded, "cashier", impl.StatePending, 0, ""); paymentCode(err) != impl.ReasonIllegalTransition {
		t.Fatalf("illegal transition code = %q, want %q", paymentCode(err), impl.ReasonIllegalTransition)
	}
	payment, err := g.GetPayment("pay-1")
	if err != nil {
		t.Fatalf("GetPayment failed: %v", err)
	}
	if payment.State != impl.StatePending || payment.Version != 0 {
		t.Fatalf("payment after rejection = %+v, want unchanged pending version 0", payment)
	}
	rejection, err := g.ExplainRejection("pay-1")
	if err != nil {
		t.Fatalf("ExplainRejection failed: %v", err)
	}
	if rejection.Reason != impl.ReasonIllegalTransition || rejection.To != impl.StateRefunded {
		t.Fatalf("rejection = %+v, want illegal transition to refunded", rejection)
	}
}

func TestApplyRequiresCredential(t *testing.T) {
	g := impl.NewPaymentTransitionGuard()
	if _, err := g.DeclareTransition(impl.StatePending, impl.StatePaid, "risk-bot", true); err != nil {
		t.Fatalf("DeclareTransition failed: %v", err)
	}
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "risk-bot", impl.StatePending, 0, ""); paymentCode(err) != impl.ReasonCredentialRequired {
		t.Fatalf("missing credential code = %q, want %q", paymentCode(err), impl.ReasonCredentialRequired)
	}
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "risk-bot", impl.StatePending, 0, "channel-token"); err != nil {
		t.Fatalf("ApplyWithExpected with credential failed: %v", err)
	}
}

func TestApplyStateMismatchCode(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePaid, 0, ""); paymentCode(err) != impl.ReasonStateMismatch {
		t.Fatalf("state mismatch code = %q, want %q", paymentCode(err), impl.ReasonStateMismatch)
	}
}

func TestApplyVersionMismatchCode(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePending, 3, ""); paymentCode(err) != impl.ReasonVersionConflict {
		t.Fatalf("version mismatch code = %q, want %q", paymentCode(err), impl.ReasonVersionConflict)
	}
}

func TestApplySuccessAdvancesVersionAndJournal(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	result, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePending, 0, "")
	if err != nil {
		t.Fatalf("ApplyWithExpected failed: %v", err)
	}
	if !result.Changed || result.Payment.State != impl.StatePaid || result.Payment.Version != 1 {
		t.Fatalf("apply result = %+v, want paid at version 1", result)
	}
	journal := g.JournalOf("pay-1")
	if len(journal) != 1 {
		t.Fatalf("journal length = %d, want 1", len(journal))
	}
	entry := journal[0]
	if entry.Version != 1 || entry.From != impl.StatePending || entry.To != impl.StatePaid || entry.Actor != "cashier" {
		t.Fatalf("journal entry = %+v, want pending to paid at version 1", entry)
	}
}

func TestConcurrentSameVersionOnlyOneWins(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	const workers = 8
	results := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePending, 0, "")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	conflicts := 0
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		if paymentCode(err) != impl.ReasonVersionConflict {
			t.Fatalf("concurrent error = %v, want version conflict", err)
		}
		conflicts++
	}
	if successes != 1 || conflicts != workers-1 {
		t.Fatalf("successes = %d conflicts = %d, want 1 and %d", successes, conflicts, workers-1)
	}
	payment, err := g.GetPayment("pay-1")
	if err != nil {
		t.Fatalf("GetPayment failed: %v", err)
	}
	if payment.State != impl.StatePaid || payment.Version != 1 {
		t.Fatalf("payment = %+v, want paid at version 1", payment)
	}
	if got := len(g.JournalOf("pay-1")); got != 1 {
		t.Fatalf("journal length = %d, want 1", got)
	}
}

func TestTerminalSealRejectsRefundEdge(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePending, 0, ""); err != nil {
		t.Fatalf("pay transition failed: %v", err)
	}
	sealed, err := g.SealTerminal("pay-1")
	if err != nil {
		t.Fatalf("SealTerminal failed: %v", err)
	}
	if !sealed.Terminal {
		t.Fatalf("sealed payment = %+v, want terminal", sealed)
	}
	if _, err := g.ApplyWithExpected("pay-1", impl.StateRefunding, "refund-clerk", impl.StatePaid, 1, ""); paymentCode(err) != impl.ReasonTerminal {
		t.Fatalf("transition after seal code = %q, want %q", paymentCode(err), impl.ReasonTerminal)
	}
	payment, err := g.GetPayment("pay-1")
	if err != nil {
		t.Fatalf("GetPayment failed: %v", err)
	}
	if payment.State != impl.StatePaid || payment.Version != 1 {
		t.Fatalf("payment after seal rejection = %+v, want paid at version 1", payment)
	}
}

func TestClosedPaymentIgnoresLatePayReplay(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StateClosed, "cashier", impl.StatePending, 0, ""); err != nil {
		t.Fatalf("close transition failed: %v", err)
	}
	result, err := g.RestoreFromJournal([]impl.JournalEntry{
		{PaymentID: "pay-1", Version: 1, From: impl.StatePending, To: impl.StatePaid, Actor: "cashier"},
	})
	if err != nil {
		t.Fatalf("RestoreFromJournal failed: %v", err)
	}
	if result.Skipped != 1 || result.Replayed != 0 {
		t.Fatalf("restore result = %+v, want one skipped", result)
	}
	payment, err := g.GetPayment("pay-1")
	if err != nil {
		t.Fatalf("GetPayment failed: %v", err)
	}
	if payment.State != impl.StateClosed || payment.Version != 1 {
		t.Fatalf("payment after replay = %+v, want closed at version 1", payment)
	}
	if got := len(g.JournalOf("pay-1")); got != 1 {
		t.Fatalf("journal length after replay = %d, want 1", got)
	}
}

func TestRestoreFromJournalDedupesByVersion(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	entries := []impl.JournalEntry{
		{PaymentID: "pay-1", Version: 1, From: impl.StatePending, To: impl.StatePaid, Actor: "cashier"},
		{PaymentID: "pay-1", Version: 2, From: impl.StatePaid, To: impl.StateRefunding, Actor: "refund-clerk"},
		{PaymentID: "pay-1", Version: 2, From: impl.StatePaid, To: impl.StateRefunding, Actor: "refund-clerk"},
		{PaymentID: "pay-1", Version: 1, From: impl.StatePending, To: impl.StatePaid, Actor: "cashier"},
	}
	result, err := g.RestoreFromJournal(entries)
	if err != nil {
		t.Fatalf("RestoreFromJournal failed: %v", err)
	}
	if result.Replayed != 2 || result.Skipped != 2 || result.Payments != 1 {
		t.Fatalf("restore result = %+v, want two replayed two skipped one payment", result)
	}
	payment, err := g.GetPayment("pay-1")
	if err != nil {
		t.Fatalf("GetPayment failed: %v", err)
	}
	if payment.State != impl.StateRefunding || payment.Version != 2 {
		t.Fatalf("payment = %+v, want refunding at version 2", payment)
	}
	journal := g.JournalOf("pay-1")
	if len(journal) != 2 || journal[0].Version != 1 || journal[1].Version != 2 {
		t.Fatalf("journal = %+v, want versions 1 and 2", journal)
	}
}

func TestExplainRejectionReturnsLatest(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StateRefunded, "cashier", impl.StatePending, 0, ""); paymentCode(err) != impl.ReasonIllegalTransition {
		t.Fatalf("first rejection code = %q, want illegal transition", paymentCode(err))
	}
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePending, 9, ""); paymentCode(err) != impl.ReasonVersionConflict {
		t.Fatalf("second rejection code = %q, want version conflict", paymentCode(err))
	}
	latest, err := g.ExplainRejection("pay-1")
	if err != nil {
		t.Fatalf("ExplainRejection failed: %v", err)
	}
	if latest.Reason != impl.ReasonVersionConflict || latest.To != impl.StatePaid || latest.ExpectedVersion != 9 || latest.CurrentVersion != 0 {
		t.Fatalf("latest rejection = %+v, want version conflict on paid at expected 9", latest)
	}
	if _, err := g.ExplainRejection("pay-2"); !errors.Is(err, impl.ErrNoRejection) {
		t.Fatalf("no rejection error = %v, want ErrNoRejection", err)
	}
}

func TestCompareVersionRelation(t *testing.T) {
	g := newPaymentGuard(t)
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePending, 0, ""); err != nil {
		t.Fatalf("pay transition failed: %v", err)
	}
	cases := []struct {
		version  int
		relation int
	}{
		{0, 1},
		{1, 0},
		{5, -1},
	}
	for _, c := range cases {
		compare, err := g.CompareVersion("pay-1", c.version)
		if err != nil {
			t.Fatalf("CompareVersion(%d) failed: %v", c.version, err)
		}
		if compare.Current != 1 || compare.Version != c.version || compare.Relation != c.relation {
			t.Fatalf("CompareVersion(%d) = %+v, want current 1 relation %d", c.version, compare, c.relation)
		}
	}
}

func TestGetPaymentUnknownAndJournalOrder(t *testing.T) {
	g := newPaymentGuard(t)
	if _, err := g.GetPayment("pay-missing"); paymentCode(err) != impl.ReasonPaymentNotFound {
		t.Fatalf("missing payment code = %q, want %q", paymentCode(err), impl.ReasonPaymentNotFound)
	}
	mustCreatePayment(t, g, "pay-1")
	if _, err := g.ApplyWithExpected("pay-1", impl.StatePaid, "cashier", impl.StatePending, 0, ""); err != nil {
		t.Fatalf("pay transition failed: %v", err)
	}
	if _, err := g.ApplyWithExpected("pay-1", impl.StateRefunding, "refund-clerk", impl.StatePaid, 1, ""); err != nil {
		t.Fatalf("refund transition failed: %v", err)
	}
	journal := g.JournalOf("pay-1")
	if len(journal) != 2 {
		t.Fatalf("journal length = %d, want 2", len(journal))
	}
	if journal[0].Version != 1 || journal[0].To != impl.StatePaid || journal[1].Version != 2 || journal[1].To != impl.StateRefunding {
		t.Fatalf("journal = %+v, want pending to paid then paid to refunding", journal)
	}
}
