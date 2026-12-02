package task

import (
	"errors"
	"sync"
	"testing"
)

// 本文件是交付核对用的演示/不变量测试（包内测试，可直接核对尝试链内部状态）。
// 既有评分测试保持在 tests/test_payment_channel_failover_test.go，未做改动。

func dlvChannels() []Channel {
	return []Channel{
		{ChannelID: "c1", Health: 100, FeeBps: 10},
		{ChannelID: "c2", Health: 90, FeeBps: 20},
		{ChannelID: "c3", Health: 90, FeeBps: 15},
		{ChannelID: "c4", Health: 80, FeeBps: 5},
	}
}

func dlvLedger(t *testing.T) *ChannelFailoverLedger {
	t.Helper()
	ledger, err := NewChannelFailoverLedger(dlvChannels())
	if err != nil {
		t.Fatalf("new delivery ledger: %v", err)
	}
	return ledger
}

func dlvMustBegin(t *testing.T, ledger *ChannelFailoverLedger, paymentID, channelID string) Attempt {
	t.Helper()
	attempt, err := ledger.BeginAttempt(paymentID, channelID)
	if err != nil {
		t.Fatalf("BeginAttempt(%s, %s): %v", paymentID, channelID, err)
	}
	return attempt
}

func dlvMustClassify(t *testing.T, ledger *ChannelFailoverLedger, rejection Rejection) string {
	t.Helper()
	class, err := ledger.ClassifyRejection(rejection)
	if err != nil {
		t.Fatalf("ClassifyRejection(%+v): %v", rejection, err)
	}
	return class
}

func dlvMustFailover(t *testing.T, ledger *ChannelFailoverLedger, paymentID, fromAttemptID, class string) Attempt {
	t.Helper()
	attempt, err := ledger.FailoverOnce(paymentID, fromAttemptID, class)
	if err != nil {
		t.Fatalf("FailoverOnce(%s, %s, %s): %v", paymentID, fromAttemptID, class, err)
	}
	return attempt
}

func dlvIDList(channels []Channel) []string {
	ids := make([]string, len(channels))
	for i, channel := range channels {
		ids[i] = channel.ChannelID
	}
	return ids
}

func dlvPaymentState(t *testing.T, ledger *ChannelFailoverLedger, paymentID string) string {
	t.Helper()
	state, err := ledger.PaymentState(paymentID)
	if err != nil {
		t.Fatalf("PaymentState(%s): %v", paymentID, err)
	}
	return state
}

func dlvDuplicates(ledger *ChannelFailoverLedger, paymentID string) []DuplicateRecord {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	payment := ledger.payments[paymentID]
	if payment == nil {
		return nil
	}
	records := make([]DuplicateRecord, len(payment.duplicates))
	copy(records, payment.duplicates)
	return records
}

func dlvDumpChain(t *testing.T, ledger *ChannelFailoverLedger, paymentID string) {
	t.Helper()
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	payment := ledger.payments[paymentID]
	if payment == nil {
		t.Logf("  chain[%s] <missing>", paymentID)
		return
	}
	t.Logf("  chain[%s] failoverUsed=%t terminalFail=%t", paymentID, payment.failoverUsed, payment.terminalFail)
	for _, node := range payment.chain {
		t.Logf("    seq=%d id=%s channel=%s state=%s successAt=%d boundClass=%q outcome=%q",
			node.attempt.Sequence, node.attempt.AttemptID, node.attempt.ChannelID,
			node.attempt.State, node.attempt.SuccessAt, node.boundClass, node.outcome)
	}
}

func dlvSetHealth(ledger *ChannelFailoverLedger, channelID string, health int) {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	channel := ledger.channels[channelID]
	channel.Health = health
	ledger.channels[channelID] = channel
}

// TestDeliveryTrace_BeforeAfterFailover 产出切换前后状态对照。
func TestDeliveryTrace_BeforeAfterFailover(t *testing.T) {
	ledger := dlvLedger(t)
	paymentID := "pay-demo-before-after"

	ranked := ledger.RankChannels(paymentID)
	t.Logf("ranking: %v (health desc, fee asc, id lex)", dlvIDList(ranked))
	if got := dlvIDList(ranked); len(got) != 4 || got[0] != "c1" || got[1] != "c3" || got[2] != "c2" || got[3] != "c4" {
		t.Fatalf("unexpected ranking: %v", got)
	}

	old := dlvMustBegin(t, ledger, paymentID, "c1")
	t.Logf("BEFORE switch: begin %s seq=%d channel=%s state=%s",
		old.AttemptID, old.Sequence, old.ChannelID, old.State)

	class := dlvMustClassify(t, ledger, Rejection{ChannelID: "c1", Code: "timeout", QueryConfirmed: true})
	t.Logf("BEFORE switch: rejection c1 code=timeout queryConfirmed=true -> class=%s", class)
	if class != ClassNotAccepted {
		t.Fatalf("want %s, got %s", ClassNotAccepted, class)
	}

	blocked, err := ledger.BlockParallel(paymentID)
	if err != nil {
		t.Fatalf("BlockParallel before: %v", err)
	}
	chainBefore := ledger.AuditAttempts(paymentID)
	t.Logf("BEFORE switch: BlockParallel=%v; AuditAttempts=%d node(s)", blocked, len(chainBefore))
	dlvDumpChain(t, ledger, paymentID)
	if !blocked || len(chainBefore) != 1 || chainBefore[0].State != AttemptOpen {
		t.Fatalf("before switch invariant broken: blocked=%v chain=%+v", blocked, chainBefore)
	}

	next := dlvMustFailover(t, ledger, paymentID, old.AttemptID, class)
	t.Logf("AFTER switch : FailoverOnce -> new %s seq=%d channel=%s state=%s",
		next.AttemptID, next.Sequence, next.ChannelID, next.State)
	if next.ChannelID != "c3" || next.Sequence != 2 || next.State != AttemptOpen {
		t.Fatalf("unexpected backup attempt: %+v", next)
	}

	closed, err := ledger.Attempt(old.AttemptID)
	if err != nil {
		t.Fatalf("lookup old attempt: %v", err)
	}
	t.Logf("AFTER switch : old %s channel=%s state=%s (class bound to chain)",
		closed.AttemptID, closed.ChannelID, closed.State)
	if closed.State != AttemptClosed {
		t.Fatalf("old attempt must be closed, got %q", closed.State)
	}

	blockedAfter, err := ledger.BlockParallel(paymentID)
	if err != nil {
		t.Fatalf("BlockParallel after: %v", err)
	}
	stateAfter := dlvPaymentState(t, ledger, paymentID)
	t.Logf("AFTER switch : BlockParallel=%v (new attempt occupies the slot); PaymentState=%s",
		blockedAfter, stateAfter)
	if !blockedAfter || stateAfter != PaymentPending {
		t.Fatalf("after switch slot/state wrong: blocked=%v state=%s", blockedAfter, stateAfter)
	}
	dlvDumpChain(t, ledger, paymentID)

	chainAfter := ledger.AuditAttempts(paymentID)
	if len(chainAfter) != 2 || chainAfter[0].State != AttemptClosed || chainAfter[1].State != AttemptOpen {
		t.Fatalf("chain after switch wrong: %+v", chainAfter)
	}
}

// TestDeliveryTrace_DualSuccessAttribution 覆盖三种双成功裁决形状与归属记录。
func TestDeliveryTrace_DualSuccessAttribution(t *testing.T) {
	t.Run("pinned_backup_wins_then_primary_late", func(t *testing.T) {
		ledger := dlvLedger(t)
		paymentID := "pay-demo-dual-pinned"

		primary := dlvMustBegin(t, ledger, paymentID, "c1")
		class := dlvMustClassify(t, ledger, Rejection{ChannelID: "c1", Code: "timeout", QueryConfirmed: true})
		backup := dlvMustFailover(t, ledger, paymentID, primary.AttemptID, class)

		if _, err := ledger.RecordOutcome(backup.AttemptID, OutcomeSuccess, 120); err != nil {
			t.Fatalf("backup success: %v", err)
		}
		winnerOne, err := ledger.ResolveWinner(paymentID)
		if err != nil {
			t.Fatalf("resolve #1: %v", err)
		}
		t.Logf("attribution #1 (backup success at t=120): Winner=%+v PaymentState=%s",
			winnerOne, dlvPaymentState(t, ledger, paymentID))
		if winnerOne.AttemptID != backup.AttemptID || winnerOne.ChannelID != "c3" || winnerOne.DuplicateAttemptID != "" {
			t.Fatalf("first attribution must pin backup: %+v", winnerOne)
		}

		lateSnapshot, err := ledger.RecordOutcome(primary.AttemptID, OutcomeSuccess, 300)
		if err != nil {
			t.Fatalf("late primary success must be accepted as duplicate evidence: %v", err)
		}
		t.Logf("late primary success at t=300 on %s: returned snapshot state=%s successAt=%d (chain state not overwritten)",
			primary.AttemptID, lateSnapshot.State, lateSnapshot.SuccessAt)
		if lateSnapshot.State != AttemptClosed || lateSnapshot.SuccessAt != 0 {
			t.Fatalf("closed primary node must not be overwritten: %+v", lateSnapshot)
		}

		winnerTwo, err := ledger.ResolveWinner(paymentID)
		if err != nil {
			t.Fatalf("resolve #2: %v", err)
		}
		t.Logf("attribution #2 (after late primary): Winner=%+v PaymentState=%s",
			winnerTwo, dlvPaymentState(t, ledger, paymentID))
		for _, record := range dlvDuplicates(ledger, paymentID) {
			t.Logf("duplicate book: %+v", record)
		}
		dlvDumpChain(t, ledger, paymentID)

		if winnerTwo.AttemptID != backup.AttemptID || winnerTwo.ChannelID != "c3" {
			t.Fatalf("pinned backup attribution must not change: %+v", winnerTwo)
		}
		if winnerTwo.DuplicateAttemptID != primary.AttemptID {
			t.Fatalf("want duplicate %s, got %+v", primary.AttemptID, winnerTwo)
		}
		if state := dlvPaymentState(t, ledger, paymentID); state != PaymentDuplicate {
			t.Fatalf("want %s, got %s", PaymentDuplicate, state)
		}
		records := dlvDuplicates(ledger, paymentID)
		if len(records) != 1 {
			t.Fatalf("want exactly 1 duplicate record, got %+v", records)
		}
		record := records[0]
		if record.AttemptID != primary.AttemptID || record.ChannelID != "c1" ||
			record.SuccessAt != 300 || record.WinnerID != backup.AttemptID ||
			record.Reason != DuplicateReasonLateAfterClosure {
			t.Fatalf("wrong late duplicate book: %+v", record)
		}
		chain := ledger.AuditAttempts(paymentID)
		if chain[0].State != AttemptClosed || chain[0].SuccessAt != 0 {
			t.Fatalf("primary chain node overwritten: %+v", chain[0])
		}
		if chain[1].State != AttemptSucceeded || chain[1].SuccessAt != 120 {
			t.Fatalf("backup chain node wrong: %+v", chain[1])
		}
	})

	t.Run("earliest_success_time_wins", func(t *testing.T) {
		ledger := dlvLedger(t)
		paymentID := "pay-demo-dual-earliest"

		primary := dlvMustBegin(t, ledger, paymentID, "c1")
		backup := dlvMustFailover(t, ledger, paymentID, primary.AttemptID, ClassExplicit)

		if _, err := ledger.RecordOutcome(backup.AttemptID, OutcomeSuccess, 500); err != nil {
			t.Fatalf("backup success: %v", err)
		}
		latePrimary, err := ledger.RecordOutcome(primary.AttemptID, OutcomeSuccess, 100)
		if err != nil {
			t.Fatalf("late primary claim: %v", err)
		}
		t.Logf("both claims before adjudication: backup %s at=500 (state=succeeded), primary %s at=100 (state=%s, late claim)",
			backup.AttemptID, primary.AttemptID, latePrimary.State)

		winner, err := ledger.ResolveWinner(paymentID)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		t.Logf("earliest-time adjudication: Winner=%+v", winner)
		for _, record := range dlvDuplicates(ledger, paymentID) {
			t.Logf("duplicate book: %+v", record)
		}
		dlvDumpChain(t, ledger, paymentID)

		if winner.AttemptID != primary.AttemptID || winner.ChannelID != "c1" ||
			winner.DuplicateAttemptID != backup.AttemptID {
			t.Fatalf("earliest success at=100 must win: %+v", winner)
		}
		records := dlvDuplicates(ledger, paymentID)
		if len(records) != 1 {
			t.Fatalf("want 1 duplicate record, got %+v", records)
		}
		record := records[0]
		if record.AttemptID != backup.AttemptID || record.ChannelID != "c3" ||
			record.SuccessAt != 500 || record.WinnerID != primary.AttemptID ||
			record.Reason != DuplicateReasonDualSuccess {
			t.Fatalf("wrong dual-success book: %+v", record)
		}
		chain := ledger.AuditAttempts(paymentID)
		if chain[0].State != AttemptClosed || chain[0].SuccessAt != 0 {
			t.Fatalf("closed primary node must stay closed: %+v", chain[0])
		}
	})

	t.Run("two_normal_successes_one_payment", func(t *testing.T) {
		ledger := dlvLedger(t)
		paymentID := "pay-demo-dual-parallel"

		first := dlvMustBegin(t, ledger, paymentID, "c1")
		if _, err := ledger.RecordOutcome(first.AttemptID, OutcomeSuccess, 100); err != nil {
			t.Fatalf("first success: %v", err)
		}
		second := dlvMustBegin(t, ledger, paymentID, "c2")
		if _, err := ledger.RecordOutcome(second.AttemptID, OutcomeSuccess, 200); err != nil {
			t.Fatalf("second success: %v", err)
		}

		winner, err := ledger.ResolveWinner(paymentID)
		if err != nil {
			t.Fatalf("resolve merged: %v", err)
		}
		t.Logf("parallel double-charge shape: %s/c1 at=100 and %s/c2 at=200 both succeeded",
			first.AttemptID, second.AttemptID)
		t.Logf("merged adjudication: Winner=%+v PaymentState=%s",
			winner, dlvPaymentState(t, ledger, paymentID))
		dlvDumpChain(t, ledger, paymentID)

		if winner.AttemptID != first.AttemptID || winner.ChannelID != "c1" ||
			winner.DuplicateAttemptID != second.AttemptID {
			t.Fatalf("earliest of two normal successes must win: %+v", winner)
		}
		if state := dlvPaymentState(t, ledger, paymentID); state != PaymentDuplicate {
			t.Fatalf("want %s, got %s", PaymentDuplicate, state)
		}
		records := dlvDuplicates(ledger, paymentID)
		if len(records) != 1 || records[0].AttemptID != second.AttemptID ||
			records[0].WinnerID != first.AttemptID || records[0].Reason != DuplicateReasonDualSuccess {
			t.Fatalf("wrong merged duplicate book: %+v", records)
		}
	})
}

// TestDeliveryTrace_UnknownRemainsOpen 核对结果未知时尝试保持开放、切换被拒。
func TestDeliveryTrace_UnknownRemainsOpen(t *testing.T) {
	ledger := dlvLedger(t)
	paymentID := "pay-demo-unknown-open"
	attempt := dlvMustBegin(t, ledger, paymentID, "c1")

	checkOne := dlvMustClassify(t, ledger, Rejection{ChannelID: "c1", Code: "timeout"})
	t.Logf("check 1: classify c1 code=timeout (no query) -> %s", checkOne)
	if checkOne != ClassUnknown {
		t.Fatalf("want %s, got %s", ClassUnknown, checkOne)
	}

	if _, err := ledger.FailoverOnce(paymentID, attempt.AttemptID, checkOne); !errors.Is(err, ErrSwitchNotAllowed) {
		t.Fatalf("unknown class switch must be rejected, got %v", err)
	}
	kept, err := ledger.Attempt(attempt.AttemptID)
	if err != nil {
		t.Fatalf("lookup attempt: %v", err)
	}
	blocked, err := ledger.BlockParallel(paymentID)
	if err != nil {
		t.Fatalf("block parallel: %v", err)
	}
	t.Logf("check 2: FailoverOnce(class=unknown) rejected; attempt state=%s; BlockParallel=%t",
		kept.State, blocked)
	if kept.State != AttemptOpen || !blocked {
		t.Fatalf("unknown-class rejection must keep attempt open and occupied")
	}

	updated, err := ledger.RecordOutcome(attempt.AttemptID, OutcomeUnknown, 0)
	if err != nil {
		t.Fatalf("record unknown outcome: %v", err)
	}
	blocked, err = ledger.BlockParallel(paymentID)
	if err != nil {
		t.Fatalf("block parallel after unknown: %v", err)
	}
	t.Logf("check 3: RecordOutcome(unknown) -> state=%s; BlockParallel=%t (still in flight)",
		updated.State, blocked)
	if updated.State != AttemptUnknown || !blocked {
		t.Fatalf("unknown outcome must keep the attempt in flight")
	}

	retryable := dlvMustClassify(t, ledger, Rejection{ChannelID: "c1", Code: "network_busy"})
	t.Logf("check 4: classify c1 code=network_busy -> %s (retryable never allows switch)", retryable)
	if retryable != ClassRetryable {
		t.Fatalf("want %s, got %s", ClassRetryable, retryable)
	}
	if _, err := ledger.FailoverOnce(paymentID, attempt.AttemptID, retryable); !errors.Is(err, ErrSwitchNotAllowed) {
		t.Fatalf("retryable switch must be rejected, got %v", err)
	}
	if _, err := ledger.FailoverOnce(paymentID, attempt.AttemptID, ClassUnknown); !errors.Is(err, ErrSwitchNotAllowed) {
		t.Fatalf("unknown const switch must be rejected, got %v", err)
	}

	final, err := ledger.Attempt(attempt.AttemptID)
	if err != nil {
		t.Fatalf("final lookup: %v", err)
	}
	blocked, err = ledger.BlockParallel(paymentID)
	if err != nil {
		t.Fatalf("final block: %v", err)
	}
	chain := ledger.AuditAttempts(paymentID)
	t.Logf("check 5: after all rejected switches: attempt state=%s; BlockParallel=%t; chain nodes=%d",
		final.State, blocked, len(chain))
	dlvDumpChain(t, ledger, paymentID)
	if final.State != AttemptUnknown || !blocked || len(chain) != 1 {
		t.Fatalf("attempt must remain open-chain/unknown with a single node: %+v blocked=%t", final, blocked)
	}
}

// TestDeliveryInvariants_Boundaries 覆盖构造校验、分类校验、终态与时间戳边界。
func TestDeliveryInvariants_Boundaries(t *testing.T) {
	if _, err := NewChannelFailoverLedger([]Channel{{ChannelID: "h", Health: 101, FeeBps: 0}}); !errors.Is(err, ErrInvalidChannel) {
		t.Fatalf("health >100 must fail with ErrInvalidChannel, got %v", err)
	}
	if _, err := NewChannelFailoverLedger([]Channel{{ChannelID: "h", Health: -1, FeeBps: 0}}); !errors.Is(err, ErrInvalidChannel) {
		t.Fatalf("negative health must fail with ErrInvalidChannel, got %v", err)
	}
	if _, err := NewChannelFailoverLedger([]Channel{{ChannelID: "h", Health: 100, FeeBps: -1}}); !errors.Is(err, ErrInvalidChannel) {
		t.Fatalf("negative fee must fail with ErrInvalidChannel, got %v", err)
	}
	if _, err := NewChannelFailoverLedger([]Channel{{ChannelID: "", Health: 100, FeeBps: 0}}); !errors.Is(err, ErrInvalidChannel) {
		t.Fatalf("empty channel id must fail with ErrInvalidChannel, got %v", err)
	}

	shuffled := []Channel{
		{ChannelID: "c4", Health: 80, FeeBps: 5},
		{ChannelID: "c2", Health: 90, FeeBps: 20},
		{ChannelID: "c1", Health: 100, FeeBps: 10},
		{ChannelID: "c3", Health: 90, FeeBps: 15},
	}
	shuffledLedger, err := NewChannelFailoverLedger(shuffled)
	if err != nil {
		t.Fatalf("shuffled ledger: %v", err)
	}
	if got := dlvIDList(shuffledLedger.RankChannels("pay-shuffle")); len(got) != 4 ||
		got[0] != "c1" || got[1] != "c3" || got[2] != "c2" || got[3] != "c4" {
		t.Fatalf("ranking must not depend on registration order: %v", got)
	}

	ledger := dlvLedger(t)
	if _, err := ledger.BeginAttempt("", "c1"); !errors.Is(err, ErrInvalidPayment) {
		t.Fatalf("empty payment must be ErrInvalidPayment, got %v", err)
	}
	if _, err := ledger.ClassifyRejection(Rejection{ChannelID: "c1", Code: ""}); !errors.Is(err, ErrInvalidRejection) {
		t.Fatalf("empty code must be ErrInvalidRejection, got %v", err)
	}
	if _, err := ledger.ClassifyRejection(Rejection{ChannelID: "nope", Code: "timeout"}); !errors.Is(err, ErrUnknownChannel) {
		t.Fatalf("unknown channel classify must be ErrUnknownChannel, got %v", err)
	}
	if _, err := ledger.Attempt("att-missing"); !errors.Is(err, ErrAttemptUnknown) {
		t.Fatalf("unknown attempt lookup must be ErrAttemptUnknown, got %v", err)
	}
	if _, err := ledger.ChannelHealth("nope"); !errors.Is(err, ErrUnknownChannel) {
		t.Fatalf("unknown channel health must be ErrUnknownChannel, got %v", err)
	}
	if health, err := ledger.ChannelHealth("c1"); err != nil || health != 100 {
		t.Fatalf("ChannelHealth(c1) = %d, %v", health, err)
	}
	if _, err := ledger.PaymentState("pay-missing"); !errors.Is(err, ErrPaymentNotFound) {
		t.Fatalf("unknown payment state must error, got %v", err)
	}
	if chain := ledger.AuditAttempts("pay-missing"); len(chain) != 0 {
		t.Fatalf("unknown payment audit should be empty, got %+v", chain)
	}

	attempt := dlvMustBegin(t, ledger, "pay-outcome", "c1")
	if _, err := ledger.RecordOutcome(attempt.AttemptID, OutcomeSuccess, 0); !errors.Is(err, ErrInvalidSuccessAt) {
		t.Fatalf("success at=0 must be rejected, got %v", err)
	}
	if _, err := ledger.RecordOutcome(attempt.AttemptID, OutcomeSuccess, 10); err != nil {
		t.Fatalf("first success: %v", err)
	}
	if _, err := ledger.RecordOutcome(attempt.AttemptID, OutcomeSuccess, 20); !errors.Is(err, ErrAttemptSettled) {
		t.Fatalf("duplicate success on same attempt must be ErrAttemptSettled, got %v", err)
	}
	if _, err := ledger.RecordOutcome(attempt.AttemptID, "bogus", 1); !errors.Is(err, ErrInvalidOutcome) {
		t.Fatalf("invalid outcome must be ErrInvalidOutcome, got %v", err)
	}

	// 规则 9：主备都明确拒绝 -> 失败终态，拒绝新尝试，迟到通知不改写链条。
	terminal := dlvLedger(t)
	terminalPayment := "pay-terminal-fail"
	primary := dlvMustBegin(t, terminal, terminalPayment, "c1")
	backup := dlvMustFailover(t, terminal, terminalPayment, primary.AttemptID, ClassExplicit)
	if _, err := terminal.RecordOutcome(backup.AttemptID, OutcomeFailed, 0); err != nil {
		t.Fatalf("backup failed outcome: %v", err)
	}
	if state := dlvPaymentState(t, terminal, terminalPayment); state != PaymentFailed {
		t.Fatalf("both channels rejected must be terminal %q, got %q", PaymentFailed, state)
	}
	if _, err := terminal.BeginAttempt(terminalPayment, "c4"); !errors.Is(err, ErrPaymentTerminal) {
		t.Fatalf("terminal payment must reject new attempts, got %v", err)
	}
	if _, err := terminal.FailoverOnce(terminalPayment, backup.AttemptID, ClassExplicit); !errors.Is(err, ErrFailoverExhausted) {
		t.Fatalf("second switch must be ErrFailoverExhausted, got %v", err)
	}
	latePrimary, err := terminal.RecordOutcome(primary.AttemptID, OutcomeSuccess, 999)
	if err != nil {
		t.Fatalf("late notification on terminal payment should not error: %v", err)
	}
	lateBackup, err := terminal.RecordOutcome(backup.AttemptID, OutcomeSuccess, 999)
	if err != nil {
		t.Fatalf("late notification on terminal backup should not error: %v", err)
	}
	if latePrimary.State != AttemptClosed || latePrimary.SuccessAt != 0 {
		t.Fatalf("terminal primary chain rewritten: %+v", latePrimary)
	}
	if lateBackup.State != AttemptFailed || lateBackup.SuccessAt != 0 {
		t.Fatalf("terminal backup chain rewritten: %+v", lateBackup)
	}
	if state := dlvPaymentState(t, terminal, terminalPayment); state != PaymentFailed {
		t.Fatalf("terminal state must survive late notifications, got %s", state)
	}
	chain := terminal.AuditAttempts(terminalPayment)
	if len(chain) != 2 || chain[0].State != AttemptClosed || chain[1].State != AttemptFailed {
		t.Fatalf("terminal chain must remain complete and unchanged: %+v", chain)
	}
	dlvDumpChain(t, terminal, terminalPayment)
}

// TestDeliveryConcurrentFailoverSingleWinner 验证并发切换只有一次成功。
func TestDeliveryConcurrentFailoverSingleWinner(t *testing.T) {
	ledger := dlvLedger(t)
	paymentID := "pay-demo-conc-fail"
	old := dlvMustBegin(t, ledger, paymentID, "c1")

	const goroutines = 12
	var wg sync.WaitGroup
	successes := make(chan Attempt, goroutines)
	errs := make(chan error, goroutines)
	start := make(chan struct{})
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			attempt, err := ledger.FailoverOnce(paymentID, old.AttemptID, ClassExplicit)
			if err != nil {
				errs <- err
				return
			}
			successes <- attempt
		}()
	}
	close(start)
	wg.Wait()
	close(successes)
	close(errs)

	successCount := 0
	for attempt := range successes {
		successCount++
		if attempt.ChannelID != "c3" || attempt.Sequence != 2 || attempt.State != AttemptOpen {
			t.Fatalf("unexpected winning failover attempt: %+v", attempt)
		}
	}
	if successCount != 1 {
		t.Fatalf("want exactly one successful concurrent failover, got %d", successCount)
	}
	for err := range errs {
		if !errors.Is(err, ErrFailoverExhausted) {
			t.Fatalf("loser must get ErrFailoverExhausted, got %v", err)
		}
	}
	chain := ledger.AuditAttempts(paymentID)
	if len(chain) != 2 || chain[0].State != AttemptClosed || chain[1].State != AttemptOpen {
		t.Fatalf("concurrent failover chain wrong: %+v", chain)
	}
	blocked, err := ledger.BlockParallel(paymentID)
	if err != nil || !blocked {
		t.Fatalf("new attempt must occupy the in-flight slot: blocked=%v err=%v", blocked, err)
	}
}

// TestDeliveryRule11_SelectedChannelPinned 验证切换瞬间健康分变化不回退已选渠道。
func TestDeliveryRule11_SelectedChannelPinned(t *testing.T) {
	ledger := dlvLedger(t)
	paymentID := "pay-demo-rule11"
	primary := dlvMustBegin(t, ledger, paymentID, "c1")
	backup := dlvMustFailover(t, ledger, paymentID, primary.AttemptID, ClassExplicit)
	if backup.ChannelID != "c3" {
		t.Fatalf("first backup should be c3 under initial ranking, got %s", backup.ChannelID)
	}

	// 切换瞬间 c3 健康分暴跌：实时排名改变，但本次已选定的尝试必须钉在 c3。
	dlvSetHealth(ledger, "c3", 0)
	if health, err := ledger.ChannelHealth("c3"); err != nil || health != 0 {
		t.Fatalf("ChannelHealth(c3) = %d, %v", health, err)
	}
	pinned, err := ledger.Attempt(backup.AttemptID)
	if err != nil {
		t.Fatalf("pinned attempt lookup: %v", err)
	}
	if pinned.ChannelID != "c3" || pinned.State != AttemptOpen {
		t.Fatalf("selected attempt must stay pinned to c3: %+v", pinned)
	}
	ranked := dlvIDList(ledger.RankChannels(paymentID))
	t.Logf("ranking after c3 health drop: %v", ranked)
	if len(ranked) != 4 || ranked[0] != "c1" || ranked[1] != "c2" || ranked[2] != "c4" || ranked[3] != "c3" {
		t.Fatalf("live ranking should reflect new health: %v", ranked)
	}
	dlvDumpChain(t, ledger, paymentID)

	// 下一次支付按新健康分重新选路：c1 之后的备渠道变为 c2。
	nextPayment := "pay-demo-rule11-next"
	nextPrimary := dlvMustBegin(t, ledger, nextPayment, "c1")
	nextBackup := dlvMustFailover(t, ledger, nextPayment, nextPrimary.AttemptID, ClassExplicit)
	if nextBackup.ChannelID != "c2" {
		t.Fatalf("next payment must re-route with updated health, want c2 got %s", nextBackup.ChannelID)
	}
}
