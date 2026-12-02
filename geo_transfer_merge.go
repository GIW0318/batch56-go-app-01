package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidWindow     = errors.New("merge window must be positive")
	ErrInvalidMove       = errors.New("invalid move record")
	ErrDuplicateMove     = errors.New("duplicate move id")
	ErrTransferNotFound  = errors.New("transfer not found")
	ErrTransferClosed    = errors.New("transfer is already closed")
	ErrInvalidSplitPoint = errors.New("split point outside the transfer range")
	ErrNoPendingMoves    = errors.New("no pending moves for the subject")
	ErrInvalidEvidence   = errors.New("invalid evidence record")
)

// Transfer status values.
const (
	TransferInProgress = "in-progress"
	TransferMerged     = "merged"
	TransferClosed     = "closed"
	TransferSplit      = "split"
)

// Move is one reported hop of a subject between two zones.
type Move struct {
	MoveID    string
	SubjectID string
	FromZone  string
	ToZone    string
	At        int64
}

// Transfer is one merged record covering a chain of contiguous moves.
type Transfer struct {
	TransferID  string
	SubjectID   string
	Origin      string
	Destination string
	Waypoints   []string
	StartedAt   int64
	EndedAt     int64
	Status      string
	ParentID    string
	Evidence    []string
}

// Arrival is one arrival event produced for a transfer destination.
type Arrival struct {
	SubjectID  string
	Zone       string
	At         int64
	TransferID string
}

// TransferPath describes the merged route of one transfer.
type TransferPath struct {
	TransferID  string
	Origin      string
	Destination string
	Waypoints   []string
	Segments    int
	StartedAt   int64
	EndedAt     int64
}

type subjectMoves struct {
	all     []Move
	pending []Move
}

// GeoTransferMergeLedger merges contiguous cross-zone moves into transfers.
type GeoTransferMergeLedger struct {
	window    int64
	subjects  map[string]*subjectMoves
	moves     map[string]Move
	transfers map[string]*Transfer
	order     []string
	hops      map[string][]Move
	seq       int
}

// NewGeoTransferMergeLedger builds a ledger with a merge window in time units.
func NewGeoTransferMergeLedger(window int64) (*GeoTransferMergeLedger, error) {
	return nil, errNotImplemented
}

// RecordMove appends one hop for a subject.
func (l *GeoTransferMergeLedger) RecordMove(moveID, subjectID, fromZone, toZone string, at int64) (Move, error) {
	return Move{}, errNotImplemented
}

// MergeTransfer folds every pending move of a subject into transfer records.
func (l *GeoTransferMergeLedger) MergeTransfer(subjectID string) ([]Transfer, error) {
	return nil, errNotImplemented
}

// ListTransfers returns the transfers of one subject in creation order.
func (l *GeoTransferMergeLedger) ListTransfers(subjectID string) []Transfer {
	return nil
}

// Arrivals returns the arrival events of one subject.
func (l *GeoTransferMergeLedger) Arrivals(subjectID string) []Arrival {
	return nil
}

// SplitTransfer splits one merged transfer into two child transfers.
func (l *GeoTransferMergeLedger) SplitTransfer(transferID string, at int64) ([]Transfer, error) {
	return nil, errNotImplemented
}

// ExplainPath describes origin, waypoints, destination and segment count.
func (l *GeoTransferMergeLedger) ExplainPath(transferID string) (TransferPath, error) {
	return TransferPath{}, errNotImplemented
}

// CloseTransfer closes one merged transfer.
func (l *GeoTransferMergeLedger) CloseTransfer(transferID string) (Transfer, error) {
	return Transfer{}, errNotImplemented
}

// GetTransferState returns one transfer copy.
func (l *GeoTransferMergeLedger) GetTransferState(transferID string) (Transfer, error) {
	return Transfer{}, errNotImplemented
}

// ReplayEvidence appends one evidence identifier without touching the times.
func (l *GeoTransferMergeLedger) ReplayEvidence(transferID, evidenceID string, at int64) (Transfer, error) {
	return Transfer{}, errNotImplemented
}

// MoveCount returns how many hops were recorded for one subject.
func (l *GeoTransferMergeLedger) MoveCount(subjectID string) int {
	return 0
}
