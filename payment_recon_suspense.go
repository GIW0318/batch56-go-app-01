package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidStatement = errors.New("invalid statement file")
	ErrInvalidBatch     = errors.New("invalid batch id")
	ErrBatchNotFound    = errors.New("reconciliation batch not found")
	ErrItemNotFound     = errors.New("suspense item not found")
	ErrItemState        = errors.New("suspense item is not in a writable state")
	ErrItemClosed       = errors.New("suspense item is already closed")
	ErrInvalidOwner     = errors.New("invalid suspense owner")
	ErrVoucherNotFound  = errors.New("adjustment voucher not found")
	ErrVoucherExists    = errors.New("adjustment voucher already registered")
	ErrVoucherMismatch  = errors.New("adjustment voucher does not match the suspense amount")
	ErrVoucherUsed      = errors.New("adjustment voucher is already consumed")
	ErrInvalidPeriod    = errors.New("invalid accounting period")
)

const (
	KindAmountDiff = "amount_diff"
	KindStatusDiff = "status_diff"
	KindOneSided   = "one_sided"

	ItemPending    = "pending"
	ItemAssigned   = "assigned"
	ItemWrittenOff = "written_off"
	ItemLoss       = "loss"

	BatchReceived = "received"
	BatchMatched  = "matched"
	BatchSealed   = "sealed"
)

// ChannelLine is one detail line of a channel statement.
type ChannelLine struct {
	ChannelTxnID string
	AmountMinor  int64
	Currency     string
	Status       string
}

// StatementFile is one channel reconciliation file.
type StatementFile struct {
	Channel      string
	ClearingDate string
	FileDigest   string
	Lines        []ChannelLine
}

// InternalTxn is one internal ledger transaction.
type InternalTxn struct {
	TxnID        string
	ChannelTxnID string
	AmountMinor  int64
	Currency     string
	Status       string
}

// ReconBatch is one accepted channel statement batch.
type ReconBatch struct {
	BatchID      string
	Channel      string
	ClearingDate string
	Fingerprint  string
	Reimports    int
	LineCount    int
	State        string
}

// MatchedPair is one channel line matched to one internal transaction.
type MatchedPair struct {
	ChannelTxnID  string
	InternalTxnID string
}

// ReconDiff is one difference discovered while matching a batch.
type ReconDiff struct {
	ChannelTxnID    string
	InternalTxnID   string
	Kind            string
	AmountDiffMinor int64
	Currency        string
}

// MatchReport is the matching result of one batch.
type MatchReport struct {
	BatchID string
	Matched []MatchedPair
	Diffs   []ReconDiff
}

// SuspenseItem is one booked reconciliation difference.
type SuspenseItem struct {
	ItemID        string
	BatchID       string
	Kind          string
	ChannelTxnID  string
	InternalTxnID string
	AmountMinor   int64
	Currency      string
	Owner         string
	DuePeriod     string
	State         string
}

// Voucher is one adjustment voucher used to write off suspense items.
type Voucher struct {
	VoucherID   string
	AmountMinor int64
	UsedBy      string
}

// WriteOffResult is the accepted write-off of one suspense item.
type WriteOffResult struct {
	ItemID      string
	VoucherID   string
	AmountMinor int64
	State       string
}

// ReconSuspenseLedger ingests channel statements, books typed suspense items
// and writes them off against adjustment vouchers.
type ReconSuspenseLedger struct {
	mu sync.Mutex

	nextBatch int64
	nextItem  int64

	batches      map[string]*ReconBatch
	fingerprints map[string]string
	lines        map[string][]ChannelLine
	diffs        map[string][]ReconDiff

	items     map[string]*SuspenseItem
	itemOrder []string
	itemByKey map[string]string

	vouchers map[string]*Voucher
}

// NewReconSuspenseLedger builds an empty reconciliation suspense ledger.
func NewReconSuspenseLedger() *ReconSuspenseLedger {
	return &ReconSuspenseLedger{
		batches:      make(map[string]*ReconBatch),
		fingerprints: make(map[string]string),
		lines:        make(map[string][]ChannelLine),
		diffs:        make(map[string][]ReconDiff),
		items:        make(map[string]*SuspenseItem),
		itemByKey:    make(map[string]string),
		vouchers:     make(map[string]*Voucher),
	}
}

// statementFingerprint derives the stable batch fingerprint from the channel,
// the clearing date and the file digest.
func statementFingerprint(channel, clearingDate, fileDigest string) string {
	payload := channel + "\x00" + clearingDate + "\x00" + fileDigest
	sum := sha256.Sum256([]byte(payload))
	return "fp-" + hex.EncodeToString(sum[:])
}

func validateStatement(file StatementFile) error {
	if file.Channel == "" || file.ClearingDate == "" || file.FileDigest == "" || len(file.Lines) == 0 {
		return ErrInvalidStatement
	}
	return nil
}

// reimportLocked records one re-transmission of an already registered batch.
// The caller must hold l.mu.
func (l *ReconSuspenseLedger) reimportLocked(batchID string) (ReconBatch, error) {
	batch := l.batches[batchID]
	if batch == nil {
		return ReconBatch{}, ErrBatchNotFound
	}
	batch.Reimports++
	return *batch, nil
}

// IngestStatement receives one channel statement and creates or re-imports its
// batch under a stable fingerprint. A repeated fingerprint is idempotent: it
// only accumulates the re-import counter and never duplicates the batch or
// its detail lines.
func (l *ReconSuspenseLedger) IngestStatement(file StatementFile) (ReconBatch, error) {
	if err := validateStatement(file); err != nil {
		return ReconBatch{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	fingerprint := statementFingerprint(file.Channel, file.ClearingDate, file.FileDigest)
	if batchID, exists := l.fingerprints[fingerprint]; exists {
		return l.reimportLocked(batchID)
	}

	l.nextBatch++
	batchID := fmt.Sprintf("batch-%06d", l.nextBatch)
	batch := &ReconBatch{
		BatchID:      batchID,
		Channel:      file.Channel,
		ClearingDate: file.ClearingDate,
		Fingerprint:  fingerprint,
		Reimports:    0,
		LineCount:    len(file.Lines),
		State:        BatchReceived,
	}
	l.batches[batchID] = batch
	l.fingerprints[fingerprint] = batchID
	l.lines[batchID] = append([]ChannelLine(nil), file.Lines...)

	return *batch, nil
}

// ReimportBatch re-imports a statement whose fingerprint is already
// registered. An unknown fingerprint is rejected with ErrBatchNotFound.
func (l *ReconSuspenseLedger) ReimportBatch(file StatementFile) (ReconBatch, error) {
	if err := validateStatement(file); err != nil {
		return ReconBatch{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	fingerprint := statementFingerprint(file.Channel, file.ClearingDate, file.FileDigest)
	batchID, exists := l.fingerprints[fingerprint]
	if !exists {
		return ReconBatch{}, ErrBatchNotFound
	}
	return l.reimportLocked(batchID)
}

// matchStatements pairs channel lines with internal transactions by the
// channel transaction number. Amount and status disagreements are emitted as
// separate typed diffs; records without a counterpart (including same channel
// txn number with a different currency) are one-sided diffs.
func matchStatements(lines []ChannelLine, internal []InternalTxn) MatchReport {
	channelByTxn := make(map[string]ChannelLine, len(lines))
	for _, line := range lines {
		channelByTxn[line.ChannelTxnID] = line
	}
	internalByChannelTxn := make(map[string]InternalTxn, len(internal))
	for _, txn := range internal {
		internalByChannelTxn[txn.ChannelTxnID] = txn
	}

	pairedInternal := make(map[string]bool, len(internal))
	report := MatchReport{
		Matched: make([]MatchedPair, 0),
		Diffs:   make([]ReconDiff, 0),
	}

	for _, line := range lines {
		txn, hasInternal := internalByChannelTxn[line.ChannelTxnID]
		if !hasInternal {
			report.Diffs = append(report.Diffs, ReconDiff{
				ChannelTxnID:    line.ChannelTxnID,
				InternalTxnID:   "",
				Kind:            KindOneSided,
				AmountDiffMinor: line.AmountMinor,
				Currency:        line.Currency,
			})
			continue
		}

		if txn.Currency != line.Currency {
			// Same channel transaction number but different currency cannot be
			// netted into an amount difference; both sides stay one-sided.
			report.Diffs = append(report.Diffs, ReconDiff{
				ChannelTxnID:    line.ChannelTxnID,
				InternalTxnID:   "",
				Kind:            KindOneSided,
				AmountDiffMinor: line.AmountMinor,
				Currency:        line.Currency,
			})
			continue
		}

		pairedInternal[txn.TxnID] = true

		amountEqual := txn.AmountMinor == line.AmountMinor
		statusEqual := txn.Status == line.Status
		if amountEqual && statusEqual {
			report.Matched = append(report.Matched, MatchedPair{
				ChannelTxnID:  line.ChannelTxnID,
				InternalTxnID: txn.TxnID,
			})
			continue
		}

		if !amountEqual {
			amountDiff := line.AmountMinor - txn.AmountMinor
			if amountDiff < 0 {
				amountDiff = -amountDiff
			}
			report.Diffs = append(report.Diffs, ReconDiff{
				ChannelTxnID:    line.ChannelTxnID,
				InternalTxnID:   txn.TxnID,
				Kind:            KindAmountDiff,
				AmountDiffMinor: amountDiff,
				Currency:        line.Currency,
			})
		}

		if !statusEqual {
			report.Diffs = append(report.Diffs, ReconDiff{
				ChannelTxnID:    line.ChannelTxnID,
				InternalTxnID:   txn.TxnID,
				Kind:            KindStatusDiff,
				AmountDiffMinor: 0,
				Currency:        line.Currency,
			})
		}
	}

	for _, txn := range internal {
		if pairedInternal[txn.TxnID] {
			continue
		}
		line, hasChannel := channelByTxn[txn.ChannelTxnID]
		if hasChannel && line.Currency == txn.Currency {
			// Resolved as a match or typed diff while scanning the channel side.
			continue
		}
		report.Diffs = append(report.Diffs, ReconDiff{
			ChannelTxnID:    txn.ChannelTxnID,
			InternalTxnID:   txn.TxnID,
			Kind:            KindOneSided,
			AmountDiffMinor: txn.AmountMinor,
			Currency:        txn.Currency,
		})
	}

	return report
}

// MatchByChannelTxn matches internal transactions against one batch by channel
// transaction number and stores the resulting typed diffs on the batch.
func (l *ReconSuspenseLedger) MatchByChannelTxn(batchID string, internal []InternalTxn) (MatchReport, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	batch, exists := l.batches[batchID]
	if !exists {
		return MatchReport{}, ErrBatchNotFound
	}

	report := matchStatements(l.lines[batchID], internal)
	report.BatchID = batchID
	l.diffs[batchID] = append([]ReconDiff(nil), report.Diffs...)
	batch.State = BatchMatched

	return report, nil
}

// suspenseKey is the stable natural identity of one booked difference: one
// batch, one diff kind and the two transaction numbers.
func suspenseKey(batchID string, diff ReconDiff) string {
	return batchID + "\x00" + diff.Kind + "\x00" + diff.ChannelTxnID + "\x00" + diff.InternalTxnID
}

// OpenSuspense books the diffs of one batch as typed suspense items. Each diff
// maps to exactly one unique item; repeated calls return the original items.
func (l *ReconSuspenseLedger) OpenSuspense(batchID string) ([]SuspenseItem, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.batches[batchID]; !exists {
		return nil, ErrBatchNotFound
	}

	items := make([]SuspenseItem, 0, len(l.diffs[batchID]))
	for _, diff := range l.diffs[batchID] {
		key := suspenseKey(batchID, diff)
		itemID, booked := l.itemByKey[key]
		if !booked {
			l.nextItem++
			itemID = fmt.Sprintf("item-%06d", l.nextItem)
			item := &SuspenseItem{
				ItemID:        itemID,
				BatchID:       batchID,
				Kind:          diff.Kind,
				ChannelTxnID:  diff.ChannelTxnID,
				InternalTxnID: diff.InternalTxnID,
				AmountMinor:   diff.AmountDiffMinor,
				Currency:      diff.Currency,
				State:         ItemPending,
			}
			l.items[itemID] = item
			l.itemOrder = append(l.itemOrder, itemID)
			l.itemByKey[key] = itemID
		}
		items = append(items, *l.items[itemID])
	}

	return items, nil
}

// AssignOwner claims one pending item and records its owner and due period,
// moving it to the assigned state. Already claimed items are returned unchanged.
func (l *ReconSuspenseLedger) AssignOwner(itemID, owner, duePeriod string) (SuspenseItem, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	item, exists := l.items[itemID]
	if !exists {
		return SuspenseItem{}, ErrItemNotFound
	}
	if owner == "" || duePeriod == "" {
		return SuspenseItem{}, ErrInvalidOwner
	}

	switch item.State {
	case ItemPending:
		item.Owner = owner
		item.DuePeriod = duePeriod
		item.State = ItemAssigned
	case ItemAssigned:
		// Claim is a one-time transition; a repeated assignment does not overwrite it.
	case ItemWrittenOff, ItemLoss:
		return SuspenseItem{}, ErrItemClosed
	}

	return *item, nil
}

// RegisterVoucher registers one adjustment voucher with its exact amount.
func (l *ReconSuspenseLedger) RegisterVoucher(voucherID string, amountMinor int64) (Voucher, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.vouchers[voucherID]; exists {
		return Voucher{}, ErrVoucherExists
	}

	voucher := &Voucher{
		VoucherID:   voucherID,
		AmountMinor: amountMinor,
		UsedBy:      "",
	}
	l.vouchers[voucherID] = voucher
	return *voucher, nil
}

// GetVoucher returns one registered adjustment voucher.
func (l *ReconSuspenseLedger) GetVoucher(voucherID string) (Voucher, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	voucher, exists := l.vouchers[voucherID]
	if !exists {
		return Voucher{}, false
	}
	return *voucher, true
}

// WriteOff settles one assigned suspense item against one unused voucher whose
// amount exactly equals the item amount. All validation and the item/voucher
// state transition happen in one critical section, so the operation is atomic
// and linearizable with closing (ExpireToLoss): a request either commits as a
// whole or leaves no booking intermediate state.
func (l *ReconSuspenseLedger) WriteOff(itemID, voucherID string) (WriteOffResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	item, exists := l.items[itemID]
	if !exists {
		return WriteOffResult{}, ErrItemNotFound
	}

	switch item.State {
	case ItemPending:
		return WriteOffResult{}, ErrItemState
	case ItemWrittenOff, ItemLoss:
		return WriteOffResult{}, ErrItemClosed
	}

	voucher, exists := l.vouchers[voucherID]
	if !exists {
		return WriteOffResult{}, ErrVoucherNotFound
	}
	if voucher.UsedBy != "" {
		return WriteOffResult{}, ErrVoucherUsed
	}
	if voucher.AmountMinor != item.AmountMinor {
		return WriteOffResult{}, ErrVoucherMismatch
	}

	// Atomic commit: close the item and consume the voucher together.
	item.State = ItemWrittenOff
	voucher.UsedBy = item.ItemID

	return WriteOffResult{
		ItemID:      item.ItemID,
		VoucherID:   voucher.VoucherID,
		AmountMinor: item.AmountMinor,
		State:       ItemWrittenOff,
	}, nil
}

// ExpireToLoss moves assigned items whose due period equals periodID to profit
// and loss at closing. Converted items remain stored read-only in the loss
// state and can no longer be written off. The scan and transition are atomic
// with respect to concurrent write-offs.
func (l *ReconSuspenseLedger) ExpireToLoss(periodID string) ([]SuspenseItem, error) {
	if periodID == "" {
		return nil, ErrInvalidPeriod
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	expired := make([]SuspenseItem, 0)
	for _, itemID := range l.itemOrder {
		item := l.items[itemID]
		if item.DuePeriod == periodID && item.State == ItemAssigned {
			item.State = ItemLoss
			expired = append(expired, *item)
		}
	}
	return expired, nil
}

// ListOpen lists pending and assigned items sorted by ascending item id.
func (l *ReconSuspenseLedger) ListOpen() []SuspenseItem {
	l.mu.Lock()
	defer l.mu.Unlock()

	open := make([]SuspenseItem, 0)
	for _, itemID := range l.itemOrder {
		item := l.items[itemID]
		if item.State == ItemPending || item.State == ItemAssigned {
			open = append(open, *item)
		}
	}
	sort.Slice(open, func(i, j int) bool {
		return open[i].ItemID < open[j].ItemID
	})
	return open
}

// GetItem returns one suspense item by id.
func (l *ReconSuspenseLedger) GetItem(itemID string) (SuspenseItem, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	item, exists := l.items[itemID]
	if !exists {
		return SuspenseItem{}, false
	}
	return *item, true
}

// BatchCount counts the registered statement batches.
func (l *ReconSuspenseLedger) BatchCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.batches)
}

// ReimportTotal counts the re-imports across all batches.
func (l *ReconSuspenseLedger) ReimportTotal() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	total := 0
	for _, batch := range l.batches {
		total += batch.Reimports
	}
	return total
}

// BatchByFingerprint returns the batch registered under one fingerprint.
func (l *ReconSuspenseLedger) BatchByFingerprint(fingerprint string) (ReconBatch, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	batchID, exists := l.fingerprints[fingerprint]
	if !exists {
		return ReconBatch{}, false
	}
	return *l.batches[batchID], true
}

// ItemsOf lists the suspense items of one batch in opening order.
func (l *ReconSuspenseLedger) ItemsOf(batchID string) []SuspenseItem {
	l.mu.Lock()
	defer l.mu.Unlock()

	items := make([]SuspenseItem, 0)
	for _, itemID := range l.itemOrder {
		item := l.items[itemID]
		if item.BatchID == batchID {
			items = append(items, *item)
		}
	}
	return items
}
