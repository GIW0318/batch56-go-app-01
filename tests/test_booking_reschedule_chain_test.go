package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-booking-03"
)

type chainSlotLedger struct {
	held        map[string]bool
	failHold    map[string]bool
	failRelease map[string]bool
}

func newChainSlotLedger(initial string) *chainSlotLedger {
	return &chainSlotLedger{
		held:        map[string]bool{initial: true},
		failHold:    map[string]bool{},
		failRelease: map[string]bool{},
	}
}

func (l *chainSlotLedger) Hold(slotID string) error {
	if l.failHold[slotID] {
		return errors.New("calendar rejected the hold")
	}
	if l.held[slotID] {
		return errors.New("slot is already held")
	}
	l.held[slotID] = true
	return nil
}

func (l *chainSlotLedger) Release(slotID string) error {
	if l.failRelease[slotID] {
		return errors.New("calendar rejected the release")
	}
	if !l.held[slotID] {
		return errors.New("slot is not held")
	}
	delete(l.held, slotID)
	return nil
}

func defaultBookingOptions(ledger impl.SlotLedger) impl.ChainOptions {
	return impl.ChainOptions{
		BookingID:   "bk-1001",
		InitialSlot: "A",
		Snapshot: impl.PriceSnapshot{
			Version:       3,
			PolicyVersion: "policy-3",
			SlotPrices:    map[string]int64{"A": 100, "B": 150, "C": 80, "D": 60},
		},
		MaxChanges:   3,
		ConfirmedAt:  10,
		CancelWindow: 60,
		Ledger:       ledger,
	}
}

func mustBookingChain(t *testing.T, ledger impl.SlotLedger) *impl.RescheduleChain {
	t.Helper()
	chain, err := impl.NewChain(defaultBookingOptions(ledger))
	if err != nil {
		t.Fatalf("NewChain failed: %v", err)
	}
	return chain
}

func mustBookingHold(t *testing.T, chain *impl.RescheduleChain, slot string) impl.HoldToken {
	t.Helper()
	token, err := chain.HoldNewSlot(slot)
	if err != nil {
		t.Fatalf("HoldNewSlot(%q) failed: %v", slot, err)
	}
	return token
}

func mustBookingCommit(t *testing.T, chain *impl.RescheduleChain, token impl.HoldToken, at int64) impl.Revision {
	t.Helper()
	rev, err := chain.CommitSwap(token, at)
	if err != nil {
		t.Fatalf("CommitSwap(%q) failed: %v", token.SlotID, err)
	}
	return rev
}

func TestNewChainRejectsInvalidOptions(t *testing.T) {
	ledger := newChainSlotLedger("A")
	base := defaultBookingOptions(ledger)

	cases := []struct {
		name string
		opts impl.ChainOptions
	}{
		{name: "empty booking", opts: func() impl.ChainOptions { o := base; o.BookingID = ""; return o }()},
		{name: "empty initial slot", opts: func() impl.ChainOptions { o := base; o.InitialSlot = ""; return o }()},
		{name: "zero max changes", opts: func() impl.ChainOptions { o := base; o.MaxChanges = 0; return o }()},
		{name: "negative max changes", opts: func() impl.ChainOptions { o := base; o.MaxChanges = -1; return o }()},
		{name: "zero snapshot version", opts: func() impl.ChainOptions { o := base; o.Snapshot.Version = 0; return o }()},
		{name: "nil ledger", opts: func() impl.ChainOptions { o := base; o.Ledger = nil; return o }()},
	}
	for _, tc := range cases {
		if _, err := impl.NewChain(tc.opts); !errors.Is(err, impl.ErrInvalidChain) {
			t.Fatalf("%s: NewChain error = %v, want ErrInvalidChain", tc.name, err)
		}
	}

	missingPrice := base
	missingPrice.InitialSlot = "Z"
	if _, err := impl.NewChain(missingPrice); !errors.Is(err, impl.ErrPriceUnavailable) {
		t.Fatalf("missing initial price error = %v, want ErrPriceUnavailable", err)
	}
}

func TestNewChainStartsConfirmed(t *testing.T) {
	ledger := newChainSlotLedger("A")
	chain := mustBookingChain(t, ledger)
	if got := chain.Status(); got != impl.StatusConfirmed {
		t.Fatalf("status = %q, want %q", got, impl.StatusConfirmed)
	}
	if got := chain.CurrentSlot(); got != "A" {
		t.Fatalf("current slot = %q, want A", got)
	}
	if got := chain.RemainingChanges(); got != 3 {
		t.Fatalf("remaining changes = %d, want 3", got)
	}
	if got := len(chain.History()); got != 0 {
		t.Fatalf("history length = %d, want 0", got)
	}
	if !ledger.held["A"] {
		t.Fatalf("initial slot must stay held in the calendar")
	}
}

func TestQuoteRescheduleUsesInitialSnapshot(t *testing.T) {
	chain := mustBookingChain(t, newChainSlotLedger("A"))
	quote, err := chain.QuoteReschedule("B")
	if err != nil {
		t.Fatalf("QuoteReschedule(B) failed: %v", err)
	}
	if quote.FromSlot != "A" || quote.ToSlot != "B" {
		t.Fatalf("quote slots = %q -> %q, want A -> B", quote.FromSlot, quote.ToSlot)
	}
	if quote.Delta != 50 {
		t.Fatalf("quote delta = %d, want 50", quote.Delta)
	}
	if quote.SnapshotVersion != 3 || quote.PolicyVersion != "policy-3" {
		t.Fatalf("quote snapshot = version %d policy %q, want 3 / policy-3", quote.SnapshotVersion, quote.PolicyVersion)
	}
	if !quote.Allowed {
		t.Fatalf("quote allowed = false, want true")
	}
}

func TestQuoteRescheduleRejectsSameSlotAndUnknownPrice(t *testing.T) {
	chain := mustBookingChain(t, newChainSlotLedger("A"))
	if _, err := chain.QuoteReschedule("A"); !errors.Is(err, impl.ErrSameSlot) {
		t.Fatalf("same slot quote error = %v, want ErrSameSlot", err)
	}
	if _, err := chain.QuoteReschedule("Z"); !errors.Is(err, impl.ErrPriceUnavailable) {
		t.Fatalf("unknown price quote error = %v, want ErrPriceUnavailable", err)
	}
	if _, err := chain.PriceDelta("Z"); !errors.Is(err, impl.ErrPriceUnavailable) {
		t.Fatalf("unknown price delta error = %v, want ErrPriceUnavailable", err)
	}
}

func TestHoldNewSlotOccupiesTargetSlot(t *testing.T) {
	ledger := newChainSlotLedger("A")
	chain := mustBookingChain(t, ledger)
	token := mustBookingHold(t, chain, "B")
	if token.SlotID != "B" || token.ID == "" {
		t.Fatalf("hold token = %+v, want slot B and non-empty id", token)
	}
	if got := chain.Status(); got != impl.StatusSwapping {
		t.Fatalf("status after hold = %q, want %q", got, impl.StatusSwapping)
	}
	if !ledger.held["B"] {
		t.Fatalf("target slot B must be held in the calendar")
	}
	if got := chain.RemainingChanges(); got != 3 {
		t.Fatalf("remaining changes after hold = %d, want 3", got)
	}
}

func TestHoldNewSlotRejectsConcurrentSwapAndUnavailableSlot(t *testing.T) {
	chain := mustBookingChain(t, newChainSlotLedger("A"))
	mustBookingHold(t, chain, "B")
	if _, err := chain.HoldNewSlot("C"); !errors.Is(err, impl.ErrSwapInProgress) {
		t.Fatalf("second hold error = %v, want ErrSwapInProgress", err)
	}

	blockedLedger := newChainSlotLedger("A")
	blockedLedger.failHold["B"] = true
	blocked := mustBookingChain(t, blockedLedger)
	if _, err := blocked.HoldNewSlot("B"); !errors.Is(err, impl.ErrSlotUnavailable) {
		t.Fatalf("unavailable hold error = %v, want ErrSlotUnavailable", err)
	}
	if got := blocked.Status(); got != impl.StatusConfirmed {
		t.Fatalf("status after failed hold = %q, want %q", got, impl.StatusConfirmed)
	}
	if blockedLedger.held["B"] {
		t.Fatalf("failed hold must not leave the target slot held")
	}
}

func TestCommitSwapReleasesOldSlotAndAppendsRevision(t *testing.T) {
	ledger := newChainSlotLedger("A")
	chain := mustBookingChain(t, ledger)
	token := mustBookingHold(t, chain, "B")
	rev := mustBookingCommit(t, chain, token, 40)
	if rev.Number != 1 || rev.FromSlot != "A" || rev.ToSlot != "B" {
		t.Fatalf("revision = %+v, want number 1 from A to B", rev)
	}
	if rev.Delta != 50 || rev.SnapshotVersion != 3 || rev.PolicyVersion != "policy-3" {
		t.Fatalf("revision pricing = %+v, want delta 50 version 3 policy-3", rev)
	}
	if rev.Status != impl.RevisionCommitted {
		t.Fatalf("revision status = %q, want %q", rev.Status, impl.RevisionCommitted)
	}
	if got := chain.Status(); got != impl.StatusConfirmed {
		t.Fatalf("status after commit = %q, want %q", got, impl.StatusConfirmed)
	}
	if got := chain.CurrentSlot(); got != "B" {
		t.Fatalf("current slot after commit = %q, want B", got)
	}
	if got := chain.RemainingChanges(); got != 2 {
		t.Fatalf("remaining changes after commit = %d, want 2", got)
	}
	if got := len(chain.History()); got != 1 {
		t.Fatalf("history length after commit = %d, want 1", got)
	}
	if ledger.held["A"] {
		t.Fatalf("old slot A must be released after commit")
	}
	if !ledger.held["B"] {
		t.Fatalf("new slot B must stay held after commit")
	}
}

func TestCommitSwapReleaseFailureRollsBackNewHold(t *testing.T) {
	ledger := newChainSlotLedger("A")
	ledger.failRelease["A"] = true
	chain := mustBookingChain(t, ledger)
	token := mustBookingHold(t, chain, "B")
	if _, err := chain.CommitSwap(token, 50); !errors.Is(err, impl.ErrReleaseFailed) {
		t.Fatalf("commit with release failure error = %v, want ErrReleaseFailed", err)
	}
	if got := chain.Status(); got != impl.StatusConfirmed {
		t.Fatalf("status after failed commit = %q, want %q", got, impl.StatusConfirmed)
	}
	if got := chain.CurrentSlot(); got != "A" {
		t.Fatalf("current slot after failed commit = %q, want A", got)
	}
	if got := chain.RemainingChanges(); got != 3 {
		t.Fatalf("remaining changes after failed commit = %d, want 3", got)
	}
	if got := len(chain.History()); got != 0 {
		t.Fatalf("history length after failed commit = %d, want 0", got)
	}
	if ledger.held["B"] {
		t.Fatalf("new hold B must be rolled back when old release fails")
	}
	if !ledger.held["A"] {
		t.Fatalf("original slot A must remain held after failed commit")
	}
}

func TestRollbackSwapReleasesTargetOnly(t *testing.T) {
	ledger := newChainSlotLedger("A")
	chain := mustBookingChain(t, ledger)
	token := mustBookingHold(t, chain, "B")
	if err := chain.RollbackSwap(token); err != nil {
		t.Fatalf("RollbackSwap failed: %v", err)
	}
	if got := chain.Status(); got != impl.StatusConfirmed {
		t.Fatalf("status after rollback = %q, want %q", got, impl.StatusConfirmed)
	}
	if ledger.held["B"] {
		t.Fatalf("rolled back hold B must be released")
	}
	if !ledger.held["A"] {
		t.Fatalf("original slot A must stay held after rollback")
	}
	if got := len(chain.History()); got != 0 {
		t.Fatalf("history length after rollback = %d, want 0", got)
	}
	if err := chain.RollbackSwap(token); !errors.Is(err, impl.ErrUnknownHold) {
		t.Fatalf("second rollback error = %v, want ErrUnknownHold", err)
	}
}

func TestPriceDeltaStaysOnInitialSnapshotAcrossReschedules(t *testing.T) {
	ledger := newChainSlotLedger("A")
	chain := mustBookingChain(t, ledger)

	first := mustBookingHold(t, chain, "B")
	mustBookingCommit(t, chain, first, 40)
	second := mustBookingHold(t, chain, "C")
	mustBookingCommit(t, chain, second, 50)

	history := chain.History()
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
	if history[0].Delta != 50 || history[0].SnapshotVersion != 3 {
		t.Fatalf("first revision = %+v, want delta 50 on snapshot 3", history[0])
	}
	if history[1].Delta != -20 {
		t.Fatalf("second revision delta = %d, want -20 against the initial base price", history[1].Delta)
	}
	if history[1].SnapshotVersion != 3 || history[1].PolicyVersion != "policy-3" {
		t.Fatalf("second revision pricing = %+v, want snapshot 3 / policy-3", history[1])
	}
	if got := chain.RemainingChanges(); got != 1 {
		t.Fatalf("remaining changes = %d, want 1", got)
	}
}

func TestRemainingChangesAndLimit(t *testing.T) {
	ledger := newChainSlotLedger("A")
	options := defaultBookingOptions(ledger)
	options.MaxChanges = 2
	chain, err := impl.NewChain(options)
	if err != nil {
		t.Fatalf("NewChain failed: %v", err)
	}
	mustBookingCommit(t, chain, mustBookingHold(t, chain, "B"), 40)
	mustBookingCommit(t, chain, mustBookingHold(t, chain, "C"), 50)
	if got := chain.RemainingChanges(); got != 0 {
		t.Fatalf("remaining changes = %d, want 0", got)
	}
	if _, err := chain.HoldNewSlot("D"); !errors.Is(err, impl.ErrChangeLimitReached) {
		t.Fatalf("hold at limit error = %v, want ErrChangeLimitReached", err)
	}
	if _, err := chain.QuoteReschedule("D"); !errors.Is(err, impl.ErrChangeLimitReached) {
		t.Fatalf("quote at limit error = %v, want ErrChangeLimitReached", err)
	}
}

func TestCancelClosesChain(t *testing.T) {
	chain := mustBookingChain(t, newChainSlotLedger("A"))
	if err := chain.Cancel(); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	if got := chain.Status(); got != impl.StatusClosed {
		t.Fatalf("status after cancel = %q, want %q", got, impl.StatusClosed)
	}
	if _, err := chain.HoldNewSlot("B"); !errors.Is(err, impl.ErrChainClosed) {
		t.Fatalf("hold after cancel error = %v, want ErrChainClosed", err)
	}
	if err := chain.Cancel(); !errors.Is(err, impl.ErrChainClosed) {
		t.Fatalf("second cancel error = %v, want ErrChainClosed", err)
	}
}

func TestSnapshotRestoreKeepsChainState(t *testing.T) {
	ledger := newChainSlotLedger("A")
	chain := mustBookingChain(t, ledger)
	mustBookingCommit(t, chain, mustBookingHold(t, chain, "B"), 40)

	snap := chain.Snapshot()
	if snap.BookingID != "bk-1001" || snap.CurrentSlot != "B" || snap.InitialSlot != "A" {
		t.Fatalf("snapshot identity = %+v", snap)
	}
	if snap.Snapshot.Version != 3 || snap.MaxChanges != 3 || len(snap.Revisions) != 1 {
		t.Fatalf("snapshot payload = %+v, want version 3 max 3 with one revision", snap)
	}

	freshLedger := newChainSlotLedger("A")
	fresh := mustBookingChain(t, freshLedger)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := fresh.CurrentSlot(); got != "B" {
		t.Fatalf("restored current slot = %q, want B", got)
	}
	if got := fresh.RemainingChanges(); got != 2 {
		t.Fatalf("restored remaining changes = %d, want 2", got)
	}
	if got := len(fresh.History()); got != 1 {
		t.Fatalf("restored history length = %d, want 1", got)
	}

	bad := snap
	bad.MaxChanges = 0
	if err := fresh.Restore(bad); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}

func TestHistoryIsReadOnly(t *testing.T) {
	chain := mustBookingChain(t, newChainSlotLedger("A"))
	mustBookingCommit(t, chain, mustBookingHold(t, chain, "B"), 40)

	history := chain.History()
	if len(history) != 1 {
		t.Fatalf("history length = %d, want 1", len(history))
	}
	history[0].Delta = 9999
	history[0].Status = "tampered"

	again := chain.History()
	if ago := again[0]; ago.Delta != 50 || ago.Status != impl.RevisionCommitted {
		t.Fatalf("history was mutated through the returned slice: %+v", ago)
	}
}

func TestUnknownHoldTokensRejected(t *testing.T) {
	chain := mustBookingChain(t, newChainSlotLedger("A"))
	unknown := impl.HoldToken{ID: "hold-99", SlotID: "B"}
	if _, err := chain.CommitSwap(unknown, 40); !errors.Is(err, impl.ErrUnknownHold) {
		t.Fatalf("commit unknown token error = %v, want ErrUnknownHold", err)
	}
	if err := chain.RollbackSwap(unknown); !errors.Is(err, impl.ErrUnknownHold) {
		t.Fatalf("rollback unknown token error = %v, want ErrUnknownHold", err)
	}
	if got := chain.Status(); got != impl.StatusConfirmed {
		t.Fatalf("status after unknown token operations = %q, want %q", got, impl.StatusConfirmed)
	}
}
