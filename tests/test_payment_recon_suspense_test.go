package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-payment-04"
)

func reconStatement() impl.StatementFile {
	return impl.StatementFile{
		Channel:      "chan-a",
		ClearingDate: "2026-11-30",
		FileDigest:   "digest-0001",
		Lines: []impl.ChannelLine{
			{ChannelTxnID: "c1", AmountMinor: 1000, Currency: "CNY", Status: "success"},
			{ChannelTxnID: "c2", AmountMinor: 500, Currency: "CNY", Status: "success"},
			{ChannelTxnID: "c3", AmountMinor: 300, Currency: "CNY", Status: "success"},
		},
	}
}

func reconInternals() []impl.InternalTxn {
	return []impl.InternalTxn{
		{TxnID: "i1", ChannelTxnID: "c1", AmountMinor: 900, Currency: "CNY", Status: "success"},
		{TxnID: "i2", ChannelTxnID: "c2", AmountMinor: 500, Currency: "CNY", Status: "failed"},
		{TxnID: "i3", ChannelTxnID: "c3", AmountMinor: 300, Currency: "CNY", Status: "success"},
	}
}

func ingestRecon(t *testing.T, ledger *impl.ReconSuspenseLedger, file impl.StatementFile) impl.ReconBatch {
	t.Helper()
	batch, err := ledger.IngestStatement(file)
	if err != nil {
		t.Fatalf("IngestStatement failed: %v", err)
	}
	return batch
}

func matchedRecon(t *testing.T) (*impl.ReconSuspenseLedger, impl.ReconBatch) {
	t.Helper()
	ledger := impl.NewReconSuspenseLedger()
	batch := ingestRecon(t, ledger, reconStatement())
	if _, err := ledger.MatchByChannelTxn(batch.BatchID, reconInternals()); err != nil {
		t.Fatalf("MatchByChannelTxn failed: %v", err)
	}
	return ledger, batch
}

func openItems(t *testing.T, ledger *impl.ReconSuspenseLedger, batchID string) []impl.SuspenseItem {
	t.Helper()
	items, err := ledger.OpenSuspense(batchID)
	if err != nil {
		t.Fatalf("OpenSuspense failed: %v", err)
	}
	return items
}

func TestIngestStatementRejectsInvalidFile(t *testing.T) {
	ledger := impl.NewReconSuspenseLedger()
	if _, err := ledger.IngestStatement(impl.StatementFile{ClearingDate: "2026-11-30", FileDigest: "d", Lines: reconStatement().Lines}); !errors.Is(err, impl.ErrInvalidStatement) {
		t.Fatalf("missing channel error = %v, want ErrInvalidStatement", err)
	}
	if _, err := ledger.IngestStatement(impl.StatementFile{Channel: "chan-a", FileDigest: "d", Lines: reconStatement().Lines}); !errors.Is(err, impl.ErrInvalidStatement) {
		t.Fatalf("missing clearing date error = %v, want ErrInvalidStatement", err)
	}
	if _, err := ledger.IngestStatement(impl.StatementFile{Channel: "chan-a", ClearingDate: "2026-11-30", FileDigest: "d"}); !errors.Is(err, impl.ErrInvalidStatement) {
		t.Fatalf("empty line error = %v, want ErrInvalidStatement", err)
	}
}

func TestIngestStatementCreatesBatch(t *testing.T) {
	ledger := impl.NewReconSuspenseLedger()
	batch := ingestRecon(t, ledger, reconStatement())
	if batch.Channel != "chan-a" || batch.ClearingDate != "2026-11-30" || batch.LineCount != 3 {
		t.Fatalf("batch = %+v, want chan-a with 3 lines", batch)
	}
	if batch.Fingerprint == "" || batch.State != impl.BatchReceived {
		t.Fatalf("batch = %+v, want a fingerprint and received state", batch)
	}
	if ledger.BatchCount() != 1 {
		t.Fatalf("batch count = %d, want 1", ledger.BatchCount())
	}
	if got, ok := ledger.BatchByFingerprint(batch.Fingerprint); !ok || got.BatchID != batch.BatchID {
		t.Fatalf("BatchByFingerprint = %+v/%v, want %q", got, ok, batch.BatchID)
	}
	if _, ok := ledger.BatchByFingerprint("fp-missing"); ok {
		t.Fatalf("unknown fingerprint was found")
	}
}

func TestReimportBatchKeepsCountAndItems(t *testing.T) {
	ledger := impl.NewReconSuspenseLedger()
	batch := ingestRecon(t, ledger, reconStatement())
	for i := 0; i < 3; i++ {
		reimported, err := ledger.ReimportBatch(reconStatement())
		if err != nil {
			t.Fatalf("ReimportBatch %d failed: %v", i, err)
		}
		if reimported.BatchID != batch.BatchID {
			t.Fatalf("reimport batch id = %q, want %q", reimported.BatchID, batch.BatchID)
		}
	}
	if ledger.BatchCount() != 1 {
		t.Fatalf("batch count = %d, want 1", ledger.BatchCount())
	}
	if ledger.ReimportTotal() != 3 {
		t.Fatalf("reimport total = %d, want 3", ledger.ReimportTotal())
	}
	stored, ok := ledger.BatchByFingerprint(batch.Fingerprint)
	if !ok || stored.Reimports != 3 || stored.LineCount != 3 {
		t.Fatalf("stored batch = %+v/%v, want 3 reimports and 3 lines", stored, ok)
	}
}

func TestReimportBatchRejectsUnknownFingerprint(t *testing.T) {
	ledger := impl.NewReconSuspenseLedger()
	if _, err := ledger.ReimportBatch(reconStatement()); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("reimport unknown batch error = %v, want ErrBatchNotFound", err)
	}
	if _, err := ledger.MatchByChannelTxn("batch-missing", reconInternals()); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("match unknown batch error = %v, want ErrBatchNotFound", err)
	}
}

func TestMatchByChannelTxnSeparatesDiffs(t *testing.T) {
	ledger, batch := matchedRecon(t)
	report, err := ledger.MatchByChannelTxn(batch.BatchID, reconInternals())
	if err != nil {
		t.Fatalf("MatchByChannelTxn failed: %v", err)
	}
	if len(report.Matched) != 1 || report.Matched[0].ChannelTxnID != "c3" {
		t.Fatalf("matched = %+v, want only c3", report.Matched)
	}
	if len(report.Diffs) != 2 {
		t.Fatalf("diffs = %+v, want 2 separate diffs", report.Diffs)
	}
	kinds := make(map[string]impl.ReconDiff)
	for _, diff := range report.Diffs {
		kinds[diff.Kind] = diff
	}
	amount, ok := kinds[impl.KindAmountDiff]
	if !ok || amount.ChannelTxnID != "c1" || amount.AmountDiffMinor != 100 {
		t.Fatalf("amount diff = %+v, want c1 with 100 minor units", amount)
	}
	if _, ok := kinds[impl.KindStatusDiff]; !ok {
		t.Fatalf("diffs = %+v, want a status diff", report.Diffs)
	}
	stored, ok := ledger.BatchByFingerprint(batch.Fingerprint)
	if !ok || stored.State != impl.BatchMatched {
		t.Fatalf("batch = %+v/%v, want matched state", stored, ok)
	}
}

func TestOpenSuspenseKeepsTypesSeparate(t *testing.T) {
	ledger, batch := matchedRecon(t)
	items := openItems(t, ledger, batch.BatchID)
	if len(items) != 2 {
		t.Fatalf("items = %+v, want 2", items)
	}
	seen := make(map[string]int)
	for _, item := range items {
		seen[item.Kind]++
		if item.State != impl.ItemPending {
			t.Fatalf("item = %+v, want pending", item)
		}
	}
	if seen[impl.KindAmountDiff] != 1 || seen[impl.KindStatusDiff] != 1 {
		t.Fatalf("kinds = %v, want one amount diff and one status diff", seen)
	}
	again := openItems(t, ledger, batch.BatchID)
	if len(again) != 2 || len(ledger.ItemsOf(batch.BatchID)) != 2 {
		t.Fatalf("second open = %+v and items = %+v, want no duplicates", again, ledger.ItemsOf(batch.BatchID))
	}
}

func TestOpenSuspenseBooksOneSidedItems(t *testing.T) {
	file := impl.StatementFile{
		Channel:      "chan-b",
		ClearingDate: "2026-11-30",
		FileDigest:   "digest-0002",
		Lines: []impl.ChannelLine{
			{ChannelTxnID: "b1", AmountMinor: 400, Currency: "CNY", Status: "success"},
			{ChannelTxnID: "b2", AmountMinor: 250, Currency: "CNY", Status: "success"},
		},
	}
	internals := []impl.InternalTxn{
		{TxnID: "j1", ChannelTxnID: "b1", AmountMinor: 400, Currency: "CNY", Status: "success"},
		{TxnID: "j9", ChannelTxnID: "b9", AmountMinor: 700, Currency: "CNY", Status: "success"},
	}
	ledger := impl.NewReconSuspenseLedger()
	batch := ingestRecon(t, ledger, file)
	if _, err := ledger.MatchByChannelTxn(batch.BatchID, internals); err != nil {
		t.Fatalf("MatchByChannelTxn failed: %v", err)
	}
	items := openItems(t, ledger, batch.BatchID)
	if len(items) != 2 {
		t.Fatalf("items = %+v, want 2 one-sided items", items)
	}
	channelSide, internalSide := 0, 0
	for _, item := range items {
		if item.Kind != impl.KindOneSided {
			t.Fatalf("item = %+v, want one-sided kind", item)
		}
		if item.InternalTxnID == "" && item.ChannelTxnID == "b2" {
			channelSide++
		}
		if item.ChannelTxnID == "b9" && item.InternalTxnID == "j9" {
			internalSide++
		}
	}
	if channelSide != 1 || internalSide != 1 {
		t.Fatalf("items = %+v, want one channel-side and one internal-side item", items)
	}
}

func TestAssignOwnerRequiresItemAndOwner(t *testing.T) {
	ledger, batch := matchedRecon(t)
	items := openItems(t, ledger, batch.BatchID)
	assigned, err := ledger.AssignOwner(items[0].ItemID, "ops-1", "2026-11")
	if err != nil {
		t.Fatalf("AssignOwner failed: %v", err)
	}
	if assigned.State != impl.ItemAssigned || assigned.Owner != "ops-1" || assigned.DuePeriod != "2026-11" {
		t.Fatalf("assigned item = %+v, want assigned to ops-1 due 2026-11", assigned)
	}
	if _, err := ledger.AssignOwner(items[1].ItemID, "", "2026-11"); !errors.Is(err, impl.ErrInvalidOwner) {
		t.Fatalf("empty owner error = %v, want ErrInvalidOwner", err)
	}
	if _, err := ledger.AssignOwner("item-missing", "ops-1", "2026-11"); !errors.Is(err, impl.ErrItemNotFound) {
		t.Fatalf("unknown item error = %v, want ErrItemNotFound", err)
	}
}

func TestWriteOffRequiresAssignedItemAndVoucher(t *testing.T) {
	ledger, batch := matchedRecon(t)
	items := openItems(t, ledger, batch.BatchID)
	if _, err := ledger.WriteOff(items[0].ItemID, "v-missing"); !errors.Is(err, impl.ErrItemState) {
		t.Fatalf("write-off pending item error = %v, want ErrItemState", err)
	}
	if _, err := ledger.AssignOwner(items[0].ItemID, "ops-1", "2026-11"); err != nil {
		t.Fatalf("AssignOwner failed: %v", err)
	}
	if _, err := ledger.WriteOff(items[0].ItemID, "v-missing"); !errors.Is(err, impl.ErrVoucherNotFound) {
		t.Fatalf("missing voucher error = %v, want ErrVoucherNotFound", err)
	}
	stored, ok := ledger.GetItem(items[0].ItemID)
	if !ok || stored.State != impl.ItemAssigned {
		t.Fatalf("item after rejected write-off = %+v/%v, want assigned", stored, ok)
	}
	if len(ledger.ListOpen()) != 2 {
		t.Fatalf("open items = %d, want 2", len(ledger.ListOpen()))
	}
}

func TestWriteOffRejectsMismatchedVoucher(t *testing.T) {
	ledger, batch := matchedRecon(t)
	items := openItems(t, ledger, batch.BatchID)
	var target impl.SuspenseItem
	for _, item := range items {
		if item.Kind == impl.KindAmountDiff {
			target = item
		}
	}
	if target.ItemID == "" {
		t.Fatalf("no amount diff item in %+v", items)
	}
	if _, err := ledger.AssignOwner(target.ItemID, "ops-1", "2026-11"); err != nil {
		t.Fatalf("AssignOwner failed: %v", err)
	}
	if _, err := ledger.RegisterVoucher("v-large", target.AmountMinor+50); err != nil {
		t.Fatalf("RegisterVoucher failed: %v", err)
	}
	if _, err := ledger.WriteOff(target.ItemID, "v-large"); !errors.Is(err, impl.ErrVoucherMismatch) {
		t.Fatalf("mismatched voucher error = %v, want ErrVoucherMismatch", err)
	}
	stored, ok := ledger.GetItem(target.ItemID)
	if !ok || stored.State != impl.ItemAssigned {
		t.Fatalf("item after mismatch = %+v/%v, want assigned", stored, ok)
	}
}

func TestWriteOffCompletesItem(t *testing.T) {
	ledger, batch := matchedRecon(t)
	items := openItems(t, ledger, batch.BatchID)
	var target impl.SuspenseItem
	for _, item := range items {
		if item.Kind == impl.KindAmountDiff {
			target = item
		}
	}
	if _, err := ledger.AssignOwner(target.ItemID, "ops-1", "2026-11"); err != nil {
		t.Fatalf("AssignOwner failed: %v", err)
	}
	if _, err := ledger.RegisterVoucher("v-exact", target.AmountMinor); err != nil {
		t.Fatalf("RegisterVoucher failed: %v", err)
	}
	result, err := ledger.WriteOff(target.ItemID, "v-exact")
	if err != nil {
		t.Fatalf("WriteOff failed: %v", err)
	}
	if result.State != impl.ItemWrittenOff || result.VoucherID != "v-exact" || result.AmountMinor != target.AmountMinor {
		t.Fatalf("result = %+v, want written off by v-exact", result)
	}
	for _, open := range ledger.ListOpen() {
		if open.ItemID == target.ItemID {
			t.Fatalf("written-off item still open: %+v", open)
		}
	}
}

func TestWriteOffIsSingleUse(t *testing.T) {
	file := impl.StatementFile{
		Channel:      "chan-c",
		ClearingDate: "2026-11-30",
		FileDigest:   "digest-0003",
		Lines: []impl.ChannelLine{
			{ChannelTxnID: "d1", AmountMinor: 1000, Currency: "CNY", Status: "success"},
			{ChannelTxnID: "d2", AmountMinor: 800, Currency: "CNY", Status: "success"},
		},
	}
	internals := []impl.InternalTxn{
		{TxnID: "k1", ChannelTxnID: "d1", AmountMinor: 900, Currency: "CNY", Status: "success"},
		{TxnID: "k2", ChannelTxnID: "d2", AmountMinor: 700, Currency: "CNY", Status: "success"},
	}
	ledger := impl.NewReconSuspenseLedger()
	batch := ingestRecon(t, ledger, file)
	if _, err := ledger.MatchByChannelTxn(batch.BatchID, internals); err != nil {
		t.Fatalf("MatchByChannelTxn failed: %v", err)
	}
	items := openItems(t, ledger, batch.BatchID)
	if len(items) != 2 {
		t.Fatalf("items = %+v, want 2 amount diffs", items)
	}
	for _, item := range items {
		if _, err := ledger.AssignOwner(item.ItemID, "ops-2", "2026-11"); err != nil {
			t.Fatalf("AssignOwner failed: %v", err)
		}
	}
	if _, err := ledger.RegisterVoucher("v-one", 100); err != nil {
		t.Fatalf("RegisterVoucher failed: %v", err)
	}
	if _, err := ledger.WriteOff(items[0].ItemID, "v-one"); err != nil {
		t.Fatalf("first WriteOff failed: %v", err)
	}
	if _, err := ledger.WriteOff(items[0].ItemID, "v-one"); !errors.Is(err, impl.ErrItemClosed) {
		t.Fatalf("second write-off error = %v, want ErrItemClosed", err)
	}
	if _, err := ledger.WriteOff(items[1].ItemID, "v-one"); !errors.Is(err, impl.ErrVoucherUsed) {
		t.Fatalf("voucher reuse error = %v, want ErrVoucherUsed", err)
	}
}

func TestExpireToLossFreezesItem(t *testing.T) {
	ledger, batch := matchedRecon(t)
	items := openItems(t, ledger, batch.BatchID)
	if len(items) != 2 {
		t.Fatalf("items = %+v, want 2", items)
	}
	if _, err := ledger.AssignOwner(items[0].ItemID, "ops-1", "2026-11"); err != nil {
		t.Fatalf("AssignOwner(first) failed: %v", err)
	}
	if _, err := ledger.AssignOwner(items[1].ItemID, "ops-1", "2026-12"); err != nil {
		t.Fatalf("AssignOwner(second) failed: %v", err)
	}
	expired, err := ledger.ExpireToLoss("2026-11")
	if err != nil {
		t.Fatalf("ExpireToLoss failed: %v", err)
	}
	if len(expired) != 1 || expired[0].ItemID != items[0].ItemID || expired[0].State != impl.ItemLoss {
		t.Fatalf("expired = %+v, want only %q converted to loss", expired, items[0].ItemID)
	}
	stored, ok := ledger.GetItem(items[0].ItemID)
	if !ok || stored.State != impl.ItemLoss {
		t.Fatalf("stored item = %+v/%v, want loss", stored, ok)
	}
	if _, err := ledger.RegisterVoucher("v-late", stored.AmountMinor); err != nil {
		t.Fatalf("RegisterVoucher failed: %v", err)
	}
	if _, err := ledger.WriteOff(items[0].ItemID, "v-late"); !errors.Is(err, impl.ErrItemClosed) {
		t.Fatalf("write-off after loss error = %v, want ErrItemClosed", err)
	}
	open := ledger.ListOpen()
	if len(open) != 1 || open[0].ItemID != items[1].ItemID {
		t.Fatalf("open items = %+v, want only %q", open, items[1].ItemID)
	}
}

func TestListOpenAndGetItem(t *testing.T) {
	ledger, batch := matchedRecon(t)
	items := openItems(t, ledger, batch.BatchID)
	for _, item := range items {
		if _, err := ledger.AssignOwner(item.ItemID, "ops-3", "2026-12"); err != nil {
			t.Fatalf("AssignOwner failed: %v", err)
		}
	}
	open := ledger.ListOpen()
	if len(open) != 2 {
		t.Fatalf("open items = %+v, want 2", open)
	}
	if open[0].ItemID >= open[1].ItemID {
		t.Fatalf("open order = %q then %q, want ascending item ids", open[0].ItemID, open[1].ItemID)
	}
	first, ok := ledger.GetItem(open[0].ItemID)
	if !ok || first.ItemID != open[0].ItemID || first.State != impl.ItemAssigned {
		t.Fatalf("GetItem = %+v/%v, want %q assigned", first, ok, open[0].ItemID)
	}
	if _, ok := ledger.GetItem("item-missing"); ok {
		t.Fatalf("unknown item was found")
	}
	sameBatch := ledger.ItemsOf(batch.BatchID)
	if len(sameBatch) != 2 || sameBatch[0].ItemID != items[0].ItemID || sameBatch[1].ItemID != items[1].ItemID {
		t.Fatalf("ItemsOf = %+v, want opening order", sameBatch)
	}
}

func TestConcurrentIngestKeepsOneBatch(t *testing.T) {
	file := impl.StatementFile{
		Channel:      "chan-d",
		ClearingDate: "2026-11-30",
		FileDigest:   "digest-0004",
		Lines: []impl.ChannelLine{
			{ChannelTxnID: "e1", AmountMinor: 1000, Currency: "CNY", Status: "success"},
		},
	}
	ledger := impl.NewReconSuspenseLedger()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	batches := make(chan impl.ReconBatch, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			batch, err := ledger.IngestStatement(file)
			if err != nil {
				errs <- err
				return
			}
			batches <- batch
		}()
	}
	wg.Wait()
	close(errs)
	close(batches)
	for err := range errs {
		t.Fatalf("concurrent IngestStatement failed: %v", err)
	}
	if ledger.BatchCount() != 1 {
		t.Fatalf("batch count = %d, want 1", ledger.BatchCount())
	}
	if ledger.ReimportTotal() != 7 {
		t.Fatalf("reimport total = %d, want 7", ledger.ReimportTotal())
	}
	var batch impl.ReconBatch
	for ingested := range batches {
		batch = ingested
	}
	stored, ok := ledger.BatchByFingerprint(batch.Fingerprint)
	if !ok || stored.BatchID != batch.BatchID {
		t.Fatalf("batch by fingerprint = %+v/%v, want %q", stored, ok, batch.BatchID)
	}
	internals := []impl.InternalTxn{{TxnID: "m1", ChannelTxnID: "e1", AmountMinor: 900, Currency: "CNY", Status: "success"}}
	if _, err := ledger.MatchByChannelTxn(batch.BatchID, internals); err != nil {
		t.Fatalf("MatchByChannelTxn failed: %v", err)
	}
	if items := openItems(t, ledger, batch.BatchID); len(items) != 1 {
		t.Fatalf("items = %+v, want exactly 1 after concurrent re-imports", items)
	}
}
