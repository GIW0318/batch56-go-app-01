package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-billing-03"
)

func mustPrepaidAccount(t *testing.T, balance, creditLimit int64) *impl.PrepaidCreditLine {
	t.Helper()
	account, err := impl.NewPrepaidAccount("acct-1", balance, creditLimit, 1)
	if err != nil {
		t.Fatalf("NewPrepaidAccount failed: %v", err)
	}
	return account
}

func mustReserve(t *testing.T, account *impl.PrepaidCreditLine, service string, amount int64) impl.Reservation {
	t.Helper()
	reservation, err := account.ReserveEstimate(service, amount)
	if err != nil {
		t.Fatalf("ReserveEstimate(%q,%d) failed: %v", service, amount, err)
	}
	return reservation
}

func mustSettle(t *testing.T, account *impl.PrepaidCreditLine, reservationID string, actual int64) impl.Settlement {
	t.Helper()
	settlement, err := account.SettleActual(reservationID, actual)
	if err != nil {
		t.Fatalf("SettleActual(%q,%d) failed: %v", reservationID, actual, err)
	}
	return settlement
}

func TestNewPrepaidAccountRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name    string
		account string
		balance int64
		credit  int64
		period  int
	}{
		{name: "empty account", account: "", balance: 100, credit: 100, period: 1},
		{name: "negative balance", account: "acct", balance: -1, credit: 100, period: 1},
		{name: "negative credit", account: "acct", balance: 100, credit: -1, period: 1},
		{name: "zero period", account: "acct", balance: 100, credit: 100, period: 0},
	}
	for _, tc := range cases {
		if _, err := impl.NewPrepaidAccount(tc.account, tc.balance, tc.credit, tc.period); !errors.Is(err, impl.ErrInvalidAccount) {
			t.Fatalf("%s: error = %v, want ErrInvalidAccount", tc.name, err)
		}
	}
}

func TestNewAccountStartsNormal(t *testing.T) {
	account := mustPrepaidAccount(t, 500, 200)
	if got := account.State(); got != impl.AccountNormal {
		t.Fatalf("state = %q, want %q", got, impl.AccountNormal)
	}
	if got := account.Balance(); got != 500 {
		t.Fatalf("balance = %d, want 500", got)
	}
	if got := account.CreditAvailable(); got != 200 {
		t.Fatalf("credit available = %d, want 200", got)
	}
	if got := len(account.Arrears()); got != 0 {
		t.Fatalf("arrears length = %d, want 0", got)
	}
}

func TestReserveEstimateHoldsBalanceFirst(t *testing.T) {
	account := mustPrepaidAccount(t, 500, 200)
	reservation := mustReserve(t, account, "svc-a", 200)
	if reservation.State != impl.ReservationHeld || reservation.Estimated != 200 || reservation.ID == "" {
		t.Fatalf("reservation = %+v, want held estimate 200 with id", reservation)
	}
	if got := account.Balance(); got != 300 {
		t.Fatalf("balance after reserve = %d, want 300", got)
	}
	if got := account.CreditAvailable(); got != 200 {
		t.Fatalf("credit after reserve = %d, want 200", got)
	}
	if got := account.State(); got != impl.AccountNormal {
		t.Fatalf("state after reserve = %q, want %q", got, impl.AccountNormal)
	}
}

func TestReserveEstimateFallsBackToCredit(t *testing.T) {
	account := mustPrepaidAccount(t, 100, 200)
	reservation := mustReserve(t, account, "svc-a", 250)
	if reservation.Estimated != 250 {
		t.Fatalf("reservation estimate = %d, want 250", reservation.Estimated)
	}
	if got := account.Balance(); got != 0 {
		t.Fatalf("balance = %d, want 0", got)
	}
	if got := account.CreditAvailable(); got != 50 {
		t.Fatalf("credit available = %d, want 50", got)
	}
	if got := account.State(); got != impl.AccountCredit {
		t.Fatalf("state = %q, want %q", got, impl.AccountCredit)
	}
}

func TestReserveRejectsInvalidServiceAndAmount(t *testing.T) {
	account := mustPrepaidAccount(t, 100, 100)
	if _, err := account.ReserveEstimate("", 10); !errors.Is(err, impl.ErrInvalidService) {
		t.Fatalf("blank service error = %v, want ErrInvalidService", err)
	}
	if _, err := account.ReserveEstimate("svc-a", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount error = %v, want ErrInvalidAmount", err)
	}
	if _, err := account.ReserveEstimate("svc-a", -5); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative amount error = %v, want ErrInvalidAmount", err)
	}
}

func TestSettleActualRefundsDifference(t *testing.T) {
	account := mustPrepaidAccount(t, 500, 200)
	reservation := mustReserve(t, account, "svc-a", 400)
	settlement := mustSettle(t, account, reservation.ID, 350)
	if settlement.Estimated != 400 || settlement.Actual != 350 {
		t.Fatalf("settlement amounts = %+v, want estimate 400 actual 350", settlement)
	}
	if settlement.FromBalance != 350 || settlement.FromCredit != 0 {
		t.Fatalf("settlement funding = %+v, want 350 from balance and 0 from credit", settlement)
	}
	if settlement.Refund != 50 || settlement.Arrears != 0 {
		t.Fatalf("settlement refund/arrears = %+v, want refund 50 and no arrears", settlement)
	}
	if got := account.Balance(); got != 150 {
		t.Fatalf("balance after settle = %d, want 150", got)
	}
	if got := account.State(); got != impl.AccountNormal {
		t.Fatalf("state after settle = %q, want %q", got, impl.AccountNormal)
	}
	if _, err := account.SettleActual(reservation.ID, 10); !errors.Is(err, impl.ErrReservationSettled) {
		t.Fatalf("double settle error = %v, want ErrReservationSettled", err)
	}
}

func TestSettleActualChargesExtraFromBalanceAndCredit(t *testing.T) {
	account := mustPrepaidAccount(t, 100, 200)
	reservation := mustReserve(t, account, "svc-a", 250)
	settlement := mustSettle(t, account, reservation.ID, 300)
	if settlement.FromBalance != 100 || settlement.FromCredit != 200 {
		t.Fatalf("settlement funding = %+v, want 100 balance plus 200 credit", settlement)
	}
	if settlement.Refund != 0 || settlement.Arrears != 0 {
		t.Fatalf("settlement = %+v, want neither refund nor arrears", settlement)
	}
	if got := account.Balance(); got != 0 {
		t.Fatalf("balance = %d, want 0", got)
	}
	if got := account.CreditAvailable(); got != 0 {
		t.Fatalf("credit available = %d, want 0", got)
	}
	if got := account.State(); got != impl.AccountCredit {
		t.Fatalf("state = %q, want %q", got, impl.AccountCredit)
	}
}

func TestSettleActualShortfallCreatesArrear(t *testing.T) {
	account := mustPrepaidAccount(t, 100, 100)
	reservation := mustReserve(t, account, "svc-a", 200)
	settlement := mustSettle(t, account, reservation.ID, 260)
	if settlement.FromBalance != 100 || settlement.FromCredit != 100 {
		t.Fatalf("settlement funding = %+v, want the full balance and credit", settlement)
	}
	if settlement.Arrears != 60 {
		t.Fatalf("settlement arrears = %d, want 60", settlement.Arrears)
	}
	if got := account.State(); got != impl.AccountArrears {
		t.Fatalf("state = %q, want %q", got, impl.AccountArrears)
	}
	arrears := account.Arrears()
	if len(arrears) != 1 {
		t.Fatalf("arrears length = %d, want 1", len(arrears))
	}
	if arrears[0].ServiceID != "svc-a" || arrears[0].Amount != 60 || arrears[0].Sequence != 1 {
		t.Fatalf("arrear = %+v, want svc-a 60 sequence 1", arrears[0])
	}
}

func TestSettleRejectsUnknownAndSettledReservation(t *testing.T) {
	account := mustPrepaidAccount(t, 100, 100)
	if _, err := account.SettleActual("res-404", 10); !errors.Is(err, impl.ErrUnknownReservation) {
		t.Fatalf("unknown reservation error = %v, want ErrUnknownReservation", err)
	}
	reservation := mustReserve(t, account, "svc-a", 50)
	if _, err := account.SettleActual(reservation.ID, -1); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative actual error = %v, want ErrInvalidAmount", err)
	}
	mustSettle(t, account, reservation.ID, 50)
	if _, err := account.SettleActual(reservation.ID, 50); !errors.Is(err, impl.ErrReservationSettled) {
		t.Fatalf("settled reservation error = %v, want ErrReservationSettled", err)
	}
}

func TestDrawCreditRequiresExhaustedBalanceAndCap(t *testing.T) {
	withBalance := mustPrepaidAccount(t, 50, 100)
	if _, err := withBalance.DrawCredit(10); !errors.Is(err, impl.ErrBalanceNotEmpty) {
		t.Fatalf("draw with balance error = %v, want ErrBalanceNotEmpty", err)
	}

	account := mustPrepaidAccount(t, 0, 100)
	advance, err := account.DrawCredit(60)
	if err != nil {
		t.Fatalf("DrawCredit failed: %v", err)
	}
	if advance.Amount != 60 || advance.Period != 1 || advance.State != impl.CreditOpen || advance.ID == "" {
		t.Fatalf("advance = %+v, want 60 in period 1 and open", advance)
	}
	if got := account.CreditAvailable(); got != 40 {
		t.Fatalf("credit available = %d, want 40", got)
	}
	if got := account.State(); got != impl.AccountCredit {
		t.Fatalf("state = %q, want %q", got, impl.AccountCredit)
	}
	if _, err := account.DrawCredit(60); !errors.Is(err, impl.ErrCreditLimitReached) {
		t.Fatalf("over-limit draw error = %v, want ErrCreditLimitReached", err)
	}
	if _, err := account.DrawCredit(0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero draw error = %v, want ErrInvalidAmount", err)
	}
}

func TestCheckStopKeepsRunningWithCreditAvailable(t *testing.T) {
	account := mustPrepaidAccount(t, 100, 100)
	reservation := mustReserve(t, account, "svc-a", 150)
	mustSettle(t, account, reservation.ID, 150)
	if got := account.Balance(); got != 0 {
		t.Fatalf("balance = %d, want 0", got)
	}
	if got := account.CreditAvailable(); got != 50 {
		t.Fatalf("credit available = %d, want 50", got)
	}
	decision, err := account.CheckStop(1)
	if err != nil {
		t.Fatalf("CheckStop failed: %v", err)
	}
	if decision.Insufficient || decision.ShouldStop || decision.Consecutive != 0 {
		t.Fatalf("decision = %+v, want sufficient without stop", decision)
	}
	if err := account.StopService("nonpayment"); !errors.Is(err, impl.ErrStopNotAllowed) {
		t.Fatalf("stop without two points error = %v, want ErrStopNotAllowed", err)
	}
}

func TestCheckStopRequiresTwoConsecutivePoints(t *testing.T) {
	account := mustPrepaidAccount(t, 50, 50)
	reservation := mustReserve(t, account, "svc-a", 120)
	settlement := mustSettle(t, account, reservation.ID, 120)
	if settlement.Arrears != 20 {
		t.Fatalf("arrears = %d, want 20", settlement.Arrears)
	}

	first, err := account.CheckStop(5)
	if err != nil {
		t.Fatalf("CheckStop(5) failed: %v", err)
	}
	if !first.Insufficient || first.Consecutive != 1 || first.ShouldStop {
		t.Fatalf("first decision = %+v, want insufficient with one point", first)
	}
	second, err := account.CheckStop(6)
	if err != nil {
		t.Fatalf("CheckStop(6) failed: %v", err)
	}
	if !second.Insufficient || second.Consecutive != 2 || !second.ShouldStop {
		t.Fatalf("second decision = %+v, want insufficient with two points and stop", second)
	}
	third, err := account.CheckStop(8)
	if err != nil {
		t.Fatalf("CheckStop(8) failed: %v", err)
	}
	if third.Consecutive != 1 || third.ShouldStop {
		t.Fatalf("non-consecutive decision = %+v, want a reset counter", third)
	}
	if _, err := account.CheckStop(8); !errors.Is(err, impl.ErrInvalidSettlementPoint) {
		t.Fatalf("repeated point error = %v, want ErrInvalidSettlementPoint", err)
	}
	if _, err := account.CheckStop(0); !errors.Is(err, impl.ErrInvalidSettlementPoint) {
		t.Fatalf("zero point error = %v, want ErrInvalidSettlementPoint", err)
	}
}

func TestStopServiceAndOutageRequests(t *testing.T) {
	account := mustPrepaidAccount(t, 10, 10)
	reservation := mustReserve(t, account, "svc-a", 50)
	mustSettle(t, account, reservation.ID, 50)
	if _, err := account.CheckStop(1); err != nil {
		t.Fatalf("CheckStop(1) failed: %v", err)
	}
	if _, err := account.CheckStop(2); err != nil {
		t.Fatalf("CheckStop(2) failed: %v", err)
	}
	if err := account.StopService("nonpayment"); err != nil {
		t.Fatalf("StopService failed: %v", err)
	}
	if got := account.State(); got != impl.AccountStopped {
		t.Fatalf("state = %q, want %q", got, impl.AccountStopped)
	}
	if err := account.StopService("again"); !errors.Is(err, impl.ErrAlreadyStopped) {
		t.Fatalf("second stop error = %v, want ErrAlreadyStopped", err)
	}
	outcome, err := account.HandleRequest("svc-a")
	if err != nil {
		t.Fatalf("HandleRequest failed: %v", err)
	}
	if outcome != impl.RequestRejectedOutage {
		t.Fatalf("outage outcome = %q, want %q", outcome, impl.RequestRejectedOutage)
	}
	if _, err := account.HandleRequest(""); !errors.Is(err, impl.ErrInvalidService) {
		t.Fatalf("blank request service error = %v, want ErrInvalidService", err)
	}
}

func TestTopUpClearsArrearsAndRestoresInOrder(t *testing.T) {
	account := mustPrepaidAccount(t, 200, 0)

	first := mustReserve(t, account, "svc-a", 100)
	mustSettle(t, account, first.ID, 250)
	second := mustReserve(t, account, "svc-b", 100)
	mustSettle(t, account, second.ID, 120)

	if _, err := account.CheckStop(1); err != nil {
		t.Fatalf("CheckStop(1) failed: %v", err)
	}
	if _, err := account.CheckStop(2); err != nil {
		t.Fatalf("CheckStop(2) failed: %v", err)
	}
	if err := account.StopService("nonpayment"); err != nil {
		t.Fatalf("StopService failed: %v", err)
	}
	if _, err := account.RestoreInOrder(); !errors.Is(err, impl.ErrNotRestoring) {
		t.Fatalf("restore before top-up error = %v, want ErrNotRestoring", err)
	}

	result, err := account.TopUp(170)
	if err != nil {
		t.Fatalf("TopUp failed: %v", err)
	}
	if result.Amount != 170 || result.Applied != 170 || result.Remaining != 0 {
		t.Fatalf("top-up result = %+v, want 170 fully applied", result)
	}
	if len(result.Cleared) != 2 || result.Cleared[0] != "svc-a" || result.Cleared[1] != "svc-b" {
		t.Fatalf("cleared order = %v, want [svc-a svc-b]", result.Cleared)
	}
	if result.State != impl.AccountRestoring {
		t.Fatalf("top-up state = %q, want %q", result.State, impl.AccountRestoring)
	}

	restored, err := account.RestoreInOrder()
	if err != nil {
		t.Fatalf("RestoreInOrder failed: %v", err)
	}
	if len(restored) != 2 || restored[0].ServiceID != "svc-a" || restored[1].ServiceID != "svc-b" {
		t.Fatalf("restore order = %+v, want svc-a then svc-b", restored)
	}
	if restored[0].Sequence != 1 || restored[1].Sequence != 2 {
		t.Fatalf("restore sequences = %+v, want 1 then 2", restored)
	}
	if got := account.State(); got != impl.AccountNormal {
		t.Fatalf("state after restore = %q, want %q", got, impl.AccountNormal)
	}
	if got := len(account.Arrears()); got != 0 {
		t.Fatalf("arrears after restore = %d, want 0", got)
	}
}

func TestSnapshotRestoreKeepsBillingState(t *testing.T) {
	account := mustPrepaidAccount(t, 100, 100)
	reservation := mustReserve(t, account, "svc-a", 200)
	mustSettle(t, account, reservation.ID, 260)

	snap := account.Snapshot()
	if snap.Balance != 0 || snap.CreditUsed != 100 || snap.CreditLimit != 100 {
		t.Fatalf("snapshot money = %+v, want zero balance with full credit used", snap)
	}
	if snap.State != impl.AccountArrears {
		t.Fatalf("snapshot state = %q, want %q", snap.State, impl.AccountArrears)
	}
	if len(snap.Reservations) != 1 || len(snap.Arrears) != 1 {
		t.Fatalf("snapshot contents = %+v, want one reservation and one arrear", snap)
	}

	fresh := mustPrepaidAccount(t, 1, 1)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := fresh.State(); got != impl.AccountArrears {
		t.Fatalf("restored state = %q, want %q", got, impl.AccountArrears)
	}
	if got := fresh.CreditAvailable(); got != 0 {
		t.Fatalf("restored credit available = %d, want 0", got)
	}
	arrears := fresh.Arrears()
	if len(arrears) != 1 || arrears[0].Amount != 60 {
		t.Fatalf("restored arrears = %+v, want one item of 60", arrears)
	}
	arrears[0].Amount = 1
	if got := fresh.Arrears()[0].Amount; got != 60 {
		t.Fatalf("arrears were mutated through the returned slice: %d", got)
	}

	bad := snap
	bad.State = "broken"
	if err := fresh.Restore(bad); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
