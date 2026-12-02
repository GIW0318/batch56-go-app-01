package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-catalog-04"
)

func newCatalogAligner(t *testing.T) *impl.ChannelFullSyncAligner {
	t.Helper()
	aligner := impl.NewChannelFullSyncAligner()
	if err := aligner.RegisterLocalSKU("sku-1", 100); err != nil {
		t.Fatalf("RegisterLocalSKU(sku-1) failed: %v", err)
	}
	if err := aligner.RegisterLocalSKU("sku-2", 200); err != nil {
		t.Fatalf("RegisterLocalSKU(sku-2) failed: %v", err)
	}
	return aligner
}

func beginChannelSync(t *testing.T, aligner *impl.ChannelFullSyncAligner, channelID string) impl.SyncSession {
	t.Helper()
	session, err := aligner.BeginFullSync(channelID)
	if err != nil {
		t.Fatalf("BeginFullSync(%q) failed: %v", channelID, err)
	}
	return session
}

func channelFullItems() []impl.ChannelItem {
	return []impl.ChannelItem{
		{SKUID: "sku-1", Price: 500, Present: true},
		{SKUID: "sku-2", Price: 600, Present: true},
		{SKUID: "sku-9", Price: 900, Present: true},
	}
}

func TestBeginFullSyncPinsGeneration(t *testing.T) {
	aligner := impl.NewChannelFullSyncAligner()
	if err := aligner.RegisterLocalSKU("", 10); !errors.Is(err, impl.ErrInvalidSKU) {
		t.Fatalf("empty sku error = %v, want ErrInvalidSKU", err)
	}
	if err := aligner.RegisterLocalSKU("sku-x", -1); !errors.Is(err, impl.ErrInvalidDelta) {
		t.Fatalf("negative local price error = %v, want ErrInvalidDelta", err)
	}
	if _, err := aligner.BeginFullSync(""); !errors.Is(err, impl.ErrInvalidChannel) {
		t.Fatalf("empty channel error = %v, want ErrInvalidChannel", err)
	}
	session := beginChannelSync(t, aligner, "chan-a")
	if session.State != impl.SessionStarted || session.PinnedGen != 0 || session.ChannelID != "chan-a" {
		t.Fatalf("session = %+v, want started with pinned generation 0", session)
	}
	pinned, err := aligner.SnapshotGeneration(session.SessionID)
	if err != nil || pinned != 0 {
		t.Fatalf("SnapshotGeneration = %d/%v, want 0", pinned, err)
	}
}

func TestSecondBeginIsRejected(t *testing.T) {
	aligner := newCatalogAligner(t)
	beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.BeginFullSync("chan-a"); !errors.Is(err, impl.ErrSyncInProgress) {
		t.Fatalf("second begin error = %v, want ErrSyncInProgress", err)
	}
	if _, err := aligner.SnapshotGeneration("session-missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestQueueDeltaDuringSync(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	first, err := aligner.QueueDelta("chan-a", "sku-1", 700)
	if err != nil {
		t.Fatalf("first QueueDelta failed: %v", err)
	}
	second, err := aligner.QueueDelta("chan-a", "sku-1", 800)
	if err != nil {
		t.Fatalf("second QueueDelta failed: %v", err)
	}
	if first.Seq >= second.Seq {
		t.Fatalf("delta seq = %d then %d, want increasing", first.Seq, second.Seq)
	}
	if first.Gen <= session.PinnedGen || second.Gen <= first.Gen {
		t.Fatalf("delta generations = %d/%d, want newer than pinned %d", first.Gen, second.Gen, session.PinnedGen)
	}
	if first.Applied || second.Applied {
		t.Fatalf("queued deltas = %+v/%+v, want not applied yet", first, second)
	}
	if _, ok := aligner.ChannelPrice("chan-a", "sku-1"); ok {
		t.Fatalf("channel price changed before the baseline was committed")
	}
}

func TestQueueDeltaRejectsInvalidEntry(t *testing.T) {
	aligner := newCatalogAligner(t)
	beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.QueueDelta("", "sku-1", 10); !errors.Is(err, impl.ErrInvalidChannel) {
		t.Fatalf("empty channel delta error = %v, want ErrInvalidChannel", err)
	}
	if _, err := aligner.QueueDelta("chan-a", "", 10); !errors.Is(err, impl.ErrInvalidSKU) {
		t.Fatalf("empty sku delta error = %v, want ErrInvalidSKU", err)
	}
	if _, err := aligner.QueueDelta("chan-a", "sku-1", -5); !errors.Is(err, impl.ErrInvalidDelta) {
		t.Fatalf("negative delta error = %v, want ErrInvalidDelta", err)
	}
}

func TestApplyFullResultStagesBaseline(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	result, err := aligner.ApplyFullResult(session.SessionID, channelFullItems())
	if err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if result.PinnedGen != 0 || len(result.Applied) != 3 || len(result.Extras) != 1 || result.Extras[0] != "sku-9" {
		t.Fatalf("result = %+v, want pinned 0, 3 applied and extra sku-9", result)
	}
	if state, err := aligner.SessionState(session.SessionID); err != nil || state != impl.SessionBaseline {
		t.Fatalf("session state = %q/%v, want baseline_applied", state, err)
	}
	if _, ok := aligner.ChannelPrice("chan-a", "sku-1"); ok {
		t.Fatalf("baseline price visible before completion")
	}
}

func TestCompleteSyncCommitsBaseline(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	completed, err := aligner.CompleteSync(session.SessionID)
	if err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	if completed.State != impl.SessionCompleted || completed.Cursor <= 0 {
		t.Fatalf("completed session = %+v, want completed with a cursor", completed)
	}
	price, ok := aligner.ChannelPrice("chan-a", "sku-1")
	if !ok || price != 500 {
		t.Fatalf("channel price = %d/%v, want 500 applied", price, ok)
	}
	price, ok = aligner.ChannelPrice("chan-a", "sku-2")
	if !ok || price != 600 {
		t.Fatalf("second channel price = %d/%v, want 600 applied", price, ok)
	}
}

func TestExtraSKUIsPendingNotDeleted(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if _, err := aligner.CompleteSync(session.SessionID); err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	pending := aligner.ListPending("chan-a")
	if len(pending) != 1 || pending[0].SKUID != "sku-9" || pending[0].State != impl.PendingPending {
		t.Fatalf("pending = %+v, want only sku-9 pending", pending)
	}
	same, err := aligner.MarkExtra("chan-a", "sku-9")
	if err != nil {
		t.Fatalf("MarkExtra failed: %v", err)
	}
	if same.Seq != pending[0].Seq {
		t.Fatalf("MarkExtra seq = %d, want unchanged %d", same.Seq, pending[0].Seq)
	}
	if len(aligner.ListPending("chan-a")) != 1 {
		t.Fatalf("pending count changed after duplicate MarkExtra")
	}
}

func TestResolvePendingKeep(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if _, err := aligner.CompleteSync(session.SessionID); err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	resolved, err := aligner.ResolvePending("chan-a", "sku-9", true)
	if err != nil {
		t.Fatalf("ResolvePending failed: %v", err)
	}
	if resolved.State != impl.PendingKept {
		t.Fatalf("resolved = %+v, want kept", resolved)
	}
	if len(aligner.ListPending("chan-a")) != 0 {
		t.Fatalf("pending list = %+v, want empty", aligner.ListPending("chan-a"))
	}
}

func TestResolvePendingDeleteAndUnknown(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if _, err := aligner.CompleteSync(session.SessionID); err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	resolved, err := aligner.ResolvePending("chan-a", "sku-9", false)
	if err != nil {
		t.Fatalf("ResolvePending failed: %v", err)
	}
	if resolved.State != impl.PendingDeleted {
		t.Fatalf("resolved = %+v, want confirmed_delete", resolved)
	}
	if _, err := aligner.ResolvePending("chan-a", "sku-404", true); !errors.Is(err, impl.ErrPendingNotFound) {
		t.Fatalf("unknown pending error = %v, want ErrPendingNotFound", err)
	}
}

func TestDeltaReplayedAfterCompletion(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.QueueDelta("chan-a", "sku-1", 700); err != nil {
		t.Fatalf("QueueDelta failed: %v", err)
	}
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if _, err := aligner.CompleteSync(session.SessionID); err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	applied, err := aligner.ApplyDeltaAfter(session.SessionID)
	if err != nil {
		t.Fatalf("ApplyDeltaAfter failed: %v", err)
	}
	if len(applied) != 1 || applied[0].Price != 700 || !applied[0].Applied {
		t.Fatalf("applied = %+v, want one applied delta at 700", applied)
	}
	price, ok := aligner.ChannelPrice("chan-a", "sku-1")
	if !ok || price != 700 {
		t.Fatalf("channel price = %d/%v, want replayed 700", price, ok)
	}
}

func TestOldDeltaIsNotReplayed(t *testing.T) {
	aligner := newCatalogAligner(t)
	if _, err := aligner.QueueDelta("chan-a", "sku-1", 300); err != nil {
		t.Fatalf("pre-sync QueueDelta failed: %v", err)
	}
	session := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if _, err := aligner.CompleteSync(session.SessionID); err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	applied, err := aligner.ApplyDeltaAfter(session.SessionID)
	if err != nil {
		t.Fatalf("ApplyDeltaAfter failed: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("applied = %+v, want no deltas older than the pinned generation", applied)
	}
	price, ok := aligner.ChannelPrice("chan-a", "sku-1")
	if !ok || price != 500 {
		t.Fatalf("channel price = %d/%v, want baseline 500", price, ok)
	}
}

func TestApplyDeltaAfterIsIdempotent(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.QueueDelta("chan-a", "sku-1", 700); err != nil {
		t.Fatalf("QueueDelta failed: %v", err)
	}
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if _, err := aligner.ApplyDeltaAfter(session.SessionID); !errors.Is(err, impl.ErrSyncState) {
		t.Fatalf("replay before completion error = %v, want ErrSyncState", err)
	}
	if _, err := aligner.CompleteSync(session.SessionID); err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	if _, err := aligner.ApplyDeltaAfter(session.SessionID); err != nil {
		t.Fatalf("first ApplyDeltaAfter failed: %v", err)
	}
	second, err := aligner.ApplyDeltaAfter(session.SessionID)
	if err != nil {
		t.Fatalf("second ApplyDeltaAfter failed: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("second replay = %+v, want no re-applied deltas", second)
	}
	price, ok := aligner.ChannelPrice("chan-a", "sku-1")
	if !ok || price != 700 {
		t.Fatalf("channel price = %d/%v, want 700", price, ok)
	}
}

func TestAckChannelAdvancesCursor(t *testing.T) {
	aligner := newCatalogAligner(t)
	first := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.ApplyFullResult(first.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	completed, err := aligner.CompleteSync(first.SessionID)
	if err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	if err := aligner.AckChannel("chan-a", completed.Cursor); err != nil {
		t.Fatalf("AckChannel failed: %v", err)
	}
	if cursor, err := aligner.ChannelCursor("chan-a"); err != nil || cursor != completed.Cursor {
		t.Fatalf("channel cursor = %d/%v, want %d", cursor, err, completed.Cursor)
	}
	second := beginChannelSync(t, aligner, "chan-a")
	if _, err := aligner.ApplyFullResult(second.SessionID, channelFullItems()); err != nil {
		t.Fatalf("second ApplyFullResult failed: %v", err)
	}
	secondDone, err := aligner.CompleteSync(second.SessionID)
	if err != nil {
		t.Fatalf("second CompleteSync failed: %v", err)
	}
	if err := aligner.AckChannel("chan-a", secondDone.Cursor); err != nil {
		t.Fatalf("second AckChannel failed: %v", err)
	}
	if err := aligner.AckChannel("chan-a", secondDone.Cursor); err != nil {
		t.Fatalf("idempotent AckChannel failed: %v", err)
	}
	if err := aligner.AckChannel("chan-a", completed.Cursor); !errors.Is(err, impl.ErrCursorRegression) {
		t.Fatalf("regressed cursor error = %v, want ErrCursorRegression", err)
	}
	if state, err := aligner.SessionState(second.SessionID); err != nil || state != impl.SessionAcked {
		t.Fatalf("session state = %q/%v, want acked", state, err)
	}
}

func TestAbortSyncKeepsChannelState(t *testing.T) {
	aligner := newCatalogAligner(t)
	if _, err := aligner.QueueDelta("chan-a", "sku-1", 300); err != nil {
		t.Fatalf("pre-sync QueueDelta failed: %v", err)
	}
	session := beginChannelSync(t, aligner, "chan-a")
	baseline := []impl.ChannelItem{{SKUID: "sku-1", Price: 900, Present: true}}
	if _, err := aligner.ApplyFullResult(session.SessionID, baseline); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if err := aligner.AbortSync(session.SessionID); err != nil {
		t.Fatalf("AbortSync failed: %v", err)
	}
	price, ok := aligner.ChannelPrice("chan-a", "sku-1")
	if !ok || price != 300 {
		t.Fatalf("channel price after abort = %d/%v, want 300", price, ok)
	}
	if state, err := aligner.SessionState(session.SessionID); err != nil || state != impl.SessionAborted {
		t.Fatalf("session state = %q/%v, want aborted", state, err)
	}
	next := beginChannelSync(t, aligner, "chan-a")
	if next.State != impl.SessionStarted {
		t.Fatalf("next session = %+v, want started", next)
	}
}

func TestConcurrentDeltasReplayInSeqOrder(t *testing.T) {
	aligner := newCatalogAligner(t)
	session := beginChannelSync(t, aligner, "chan-a")
	const workers = 8
	var wg sync.WaitGroup
	entries := make(chan impl.DeltaEntry, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			entry, err := aligner.QueueDelta("chan-a", "sku-1", int64(1000+index))
			if err != nil {
				errs <- err
				return
			}
			entries <- entry
		}(i)
	}
	wg.Wait()
	close(entries)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent QueueDelta failed: %v", err)
	}
	bySeq := make(map[int64]int64)
	for entry := range entries {
		if entry.ChannelID != "chan-a" {
			t.Fatalf("delta channel = %q, want chan-a", entry.ChannelID)
		}
		if _, exists := bySeq[entry.Seq]; exists {
			t.Fatalf("duplicate delta seq %d", entry.Seq)
		}
		bySeq[entry.Seq] = entry.Price
	}
	if len(bySeq) != workers {
		t.Fatalf("unique delta seq = %d, want %d", len(bySeq), workers)
	}
	var maxSeq int64
	var wantPrice int64
	for seq, price := range bySeq {
		if seq > maxSeq {
			maxSeq = seq
			wantPrice = price
		}
	}
	if _, err := aligner.ApplyFullResult(session.SessionID, channelFullItems()); err != nil {
		t.Fatalf("ApplyFullResult failed: %v", err)
	}
	if _, err := aligner.CompleteSync(session.SessionID); err != nil {
		t.Fatalf("CompleteSync failed: %v", err)
	}
	applied, err := aligner.ApplyDeltaAfter(session.SessionID)
	if err != nil {
		t.Fatalf("ApplyDeltaAfter failed: %v", err)
	}
	if len(applied) != workers {
		t.Fatalf("applied = %d, want %d", len(applied), workers)
	}
	price, ok := aligner.ChannelPrice("chan-a", "sku-1")
	if !ok || price != wantPrice {
		t.Fatalf("channel price = %d/%v, want %d from max seq", price, ok, wantPrice)
	}
}
