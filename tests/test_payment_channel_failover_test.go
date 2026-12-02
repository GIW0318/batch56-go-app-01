package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-payment-09"
)

func paymentChannels() []impl.Channel {
	return []impl.Channel{
		{ChannelID: "c1", Health: 100, FeeBps: 10},
		{ChannelID: "c2", Health: 90, FeeBps: 20},
		{ChannelID: "c3", Health: 90, FeeBps: 15},
		{ChannelID: "c4", Health: 80, FeeBps: 5},
	}
}

func mustLedger(t *testing.T) *impl.ChannelFailoverLedger {
	t.Helper()
	l, err := impl.NewChannelFailoverLedger(paymentChannels())
	if err != nil {
		t.Fatalf("new ledger: %v", err)
	}
	return l
}

func mustBegin(t *testing.T, l *impl.ChannelFailoverLedger, paymentID, channelID string) impl.Attempt {
	t.Helper()
	attempt, err := l.BeginAttempt(paymentID, channelID)
	if err != nil {
		t.Fatalf("begin attempt: %v", err)
	}
	return attempt
}

func TestNewRejectsDuplicateChannel(t *testing.T) {
	_, err := impl.NewChannelFailoverLedger([]impl.Channel{
		{ChannelID: "dup", Health: 80, FeeBps: 10},
		{ChannelID: "dup", Health: 70, FeeBps: 20},
	})
	if !errors.Is(err, impl.ErrDuplicateChannel) {
		t.Fatalf("want ErrDuplicateChannel, got %v", err)
	}
}

func TestRankChannelsByHealthThenFee(t *testing.T) {
	l := mustLedger(t)
	ranked := l.RankChannels("pay-rank")
	if len(ranked) != 4 {
		t.Fatalf("want 4 channels, got %d", len(ranked))
	}
	want := []string{"c1", "c3", "c2", "c4"}
	for i, channelID := range want {
		if ranked[i].ChannelID != channelID {
			t.Fatalf("rank %d = %s, want %s", i, ranked[i].ChannelID, channelID)
		}
	}
}

func TestBeginAttemptRejectsUnknownChannel(t *testing.T) {
	l := mustLedger(t)
	if _, err := l.BeginAttempt("pay-1", "missing"); !errors.Is(err, impl.ErrUnknownChannel) {
		t.Fatalf("want ErrUnknownChannel, got %v", err)
	}
}

func TestBeginAttemptOpensAttempt(t *testing.T) {
	l := mustLedger(t)
	attempt := mustBegin(t, l, "pay-2", "c1")
	if attempt.AttemptID == "" || attempt.State != impl.AttemptOpen || attempt.Sequence != 1 {
		t.Fatalf("unexpected attempt: %+v", attempt)
	}
	if got := len(l.AuditAttempts("pay-2")); got != 1 {
		t.Fatalf("want 1 attempt in chain, got %d", got)
	}
	blocked, err := l.BlockParallel("pay-2")
	if err != nil {
		t.Fatalf("block parallel: %v", err)
	}
	if !blocked {
		t.Fatalf("open attempt must block a parallel attempt")
	}
}

func TestBeginAttemptBlockedWhileOpen(t *testing.T) {
	l := mustLedger(t)
	mustBegin(t, l, "pay-3", "c1")
	if _, err := l.BeginAttempt("pay-3", "c2"); !errors.Is(err, impl.ErrAttemptOpen) {
		t.Fatalf("want ErrAttemptOpen, got %v", err)
	}
}

func TestClassifyExplicitRejection(t *testing.T) {
	l := mustLedger(t)
	class, err := l.ClassifyRejection(impl.Rejection{ChannelID: "c1", Code: "declined"})
	if err != nil {
		t.Fatalf("classify: %v", err)
	}
	if class != impl.ClassExplicit {
		t.Fatalf("want %s, got %s", impl.ClassExplicit, class)
	}
}

func TestClassifyUnknownRejection(t *testing.T) {
	l := mustLedger(t)
	class, err := l.ClassifyRejection(impl.Rejection{ChannelID: "c1", Code: "timeout"})
	if err != nil {
		t.Fatalf("classify: %v", err)
	}
	if class != impl.ClassUnknown {
		t.Fatalf("want %s, got %s", impl.ClassUnknown, class)
	}
}

func TestClassifyQueryConfirmedNotAccepted(t *testing.T) {
	l := mustLedger(t)
	class, err := l.ClassifyRejection(impl.Rejection{ChannelID: "c1", Code: "timeout", QueryConfirmed: true})
	if err != nil {
		t.Fatalf("classify: %v", err)
	}
	if class != impl.ClassNotAccepted {
		t.Fatalf("want %s, got %s", impl.ClassNotAccepted, class)
	}
}

func TestFailoverOnceRejectsUnknownResult(t *testing.T) {
	l := mustLedger(t)
	attempt := mustBegin(t, l, "pay-4", "c1")
	if _, err := l.FailoverOnce("pay-4", attempt.AttemptID, impl.ClassUnknown); !errors.Is(err, impl.ErrSwitchNotAllowed) {
		t.Fatalf("want ErrSwitchNotAllowed, got %v", err)
	}
	kept, err := l.Attempt(attempt.AttemptID)
	if err != nil {
		t.Fatalf("attempt: %v", err)
	}
	if kept.State != impl.AttemptOpen {
		t.Fatalf("unknown result must keep attempt open, got %q", kept.State)
	}
	blocked, err := l.BlockParallel("pay-4")
	if err != nil {
		t.Fatalf("block parallel: %v", err)
	}
	if !blocked {
		t.Fatalf("attempt must stay in flight after rejected switch")
	}
}

func TestFailoverOnceClosesOldAndOpensNext(t *testing.T) {
	l := mustLedger(t)
	old := mustBegin(t, l, "pay-5", "c1")
	next, err := l.FailoverOnce("pay-5", old.AttemptID, impl.ClassExplicit)
	if err != nil {
		t.Fatalf("failover: %v", err)
	}
	if next.ChannelID != "c3" || next.State != impl.AttemptOpen || next.Sequence != 2 {
		t.Fatalf("unexpected backup attempt: %+v", next)
	}
	closed, err := l.Attempt(old.AttemptID)
	if err != nil {
		t.Fatalf("old attempt: %v", err)
	}
	if closed.State != impl.AttemptClosed {
		t.Fatalf("old attempt must be closed, got %q", closed.State)
	}
}

func TestFailoverOnceOnlyOnce(t *testing.T) {
	l := mustLedger(t)
	old := mustBegin(t, l, "pay-6", "c1")
	next, err := l.FailoverOnce("pay-6", old.AttemptID, impl.ClassExplicit)
	if err != nil {
		t.Fatalf("first failover: %v", err)
	}
	if _, err := l.FailoverOnce("pay-6", next.AttemptID, impl.ClassExplicit); !errors.Is(err, impl.ErrFailoverExhausted) {
		t.Fatalf("want ErrFailoverExhausted, got %v", err)
	}
}

func TestRecordOutcomeSuccessResolvesWinner(t *testing.T) {
	l := mustLedger(t)
	attempt := mustBegin(t, l, "pay-7", "c1")
	if _, err := l.RecordOutcome(attempt.AttemptID, impl.OutcomeSuccess, 120); err != nil {
		t.Fatalf("record outcome: %v", err)
	}
	winner, err := l.ResolveWinner("pay-7")
	if err != nil {
		t.Fatalf("resolve winner: %v", err)
	}
	if winner.AttemptID != attempt.AttemptID || winner.DuplicateAttemptID != "" {
		t.Fatalf("unexpected winner: %+v", winner)
	}
	state, err := l.PaymentState("pay-7")
	if err != nil {
		t.Fatalf("payment state: %v", err)
	}
	if state != impl.PaymentSucceeded {
		t.Fatalf("want %s, got %s", impl.PaymentSucceeded, state)
	}
}

func TestRecordOutcomeUnknownStaysInFlight(t *testing.T) {
	l := mustLedger(t)
	attempt := mustBegin(t, l, "pay-8", "c1")
	updated, err := l.RecordOutcome(attempt.AttemptID, impl.OutcomeUnknown, 0)
	if err != nil {
		t.Fatalf("record unknown outcome: %v", err)
	}
	if updated.State != impl.AttemptUnknown {
		t.Fatalf("want %s, got %s", impl.AttemptUnknown, updated.State)
	}
	blocked, err := l.BlockParallel("pay-8")
	if err != nil {
		t.Fatalf("block parallel: %v", err)
	}
	if !blocked {
		t.Fatalf("unknown result must keep the attempt in flight")
	}
	if _, err := l.FailoverOnce("pay-8", attempt.AttemptID, impl.ClassUnknown); !errors.Is(err, impl.ErrSwitchNotAllowed) {
		t.Fatalf("want ErrSwitchNotAllowed, got %v", err)
	}
}

func TestAuditAttemptsKeepsOrderAndState(t *testing.T) {
	l := mustLedger(t)
	old := mustBegin(t, l, "pay-9", "c1")
	if _, err := l.FailoverOnce("pay-9", old.AttemptID, impl.ClassExplicit); err != nil {
		t.Fatalf("failover: %v", err)
	}
	chain := l.AuditAttempts("pay-9")
	if len(chain) != 2 {
		t.Fatalf("want 2 attempts, got %d", len(chain))
	}
	if chain[0].Sequence != 1 || chain[1].Sequence != 2 {
		t.Fatalf("attempt chain out of order: %+v", chain)
	}
	if chain[0].State != impl.AttemptClosed || chain[1].State != impl.AttemptOpen {
		t.Fatalf("unexpected attempt states: %+v", chain)
	}
}

func TestConcurrentBeginAttemptHasSingleWinner(t *testing.T) {
	l := mustLedger(t)
	var wg sync.WaitGroup
	successes := make(chan impl.Attempt, 6)
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			attempt, err := l.BeginAttempt("pay-10", "c1")
			if err != nil {
				errs <- err
				return
			}
			successes <- attempt
		}()
	}
	wg.Wait()
	close(successes)
	close(errs)
	for err := range errs {
		if !errors.Is(err, impl.ErrAttemptOpen) {
			t.Fatalf("unexpected begin error: %v", err)
		}
	}
	count := 0
	for range successes {
		count++
	}
	if count != 1 {
		t.Fatalf("want exactly one open attempt, got %d", count)
	}
	if got := len(l.AuditAttempts("pay-10")); got != 1 {
		t.Fatalf("want 1 attempt in chain, got %d", got)
	}
}
