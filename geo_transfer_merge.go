package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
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
	mu        sync.Mutex
	window    int64
	subjects  map[string]*subjectMoves
	moves     map[string]Move
	transfers map[string]*Transfer
	order     []string
	hops      map[string][]Move
	arrivals  map[string][]Arrival
	seq       int
}

// NewGeoTransferMergeLedger builds a ledger with a merge window in time units.
func NewGeoTransferMergeLedger(window int64) (*GeoTransferMergeLedger, error) {
	if window <= 0 {
		return nil, ErrInvalidWindow
	}
	return &GeoTransferMergeLedger{
		window:    window,
		subjects:  make(map[string]*subjectMoves),
		moves:     make(map[string]Move),
		transfers: make(map[string]*Transfer),
		hops:      make(map[string][]Move),
		arrivals:  make(map[string][]Arrival),
	}, nil
}

// RecordMove appends one hop for a subject.
func (l *GeoTransferMergeLedger) RecordMove(moveID, subjectID, fromZone, toZone string, at int64) (Move, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if moveID == "" || subjectID == "" || fromZone == "" || toZone == "" || at <= 0 || fromZone == toZone {
		return Move{}, ErrInvalidMove
	}
	if _, exists := l.moves[moveID]; exists {
		return Move{}, ErrDuplicateMove
	}
	move := Move{
		MoveID:    moveID,
		SubjectID: subjectID,
		FromZone:  fromZone,
		ToZone:    toZone,
		At:        at,
	}
	l.moves[moveID] = move
	entry := l.subjects[subjectID]
	if entry == nil {
		entry = &subjectMoves{}
		l.subjects[subjectID] = entry
	}
	entry.all = append(entry.all, move)
	entry.pending = append(entry.pending, move)
	return move, nil
}

// MergeTransfer folds every pending move of a subject into transfer records.
func (l *GeoTransferMergeLedger) MergeTransfer(subjectID string) ([]Transfer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry := l.subjects[subjectID]
	if entry == nil || len(entry.pending) == 0 {
		return nil, ErrNoPendingMoves
	}

	pending := make([]Move, len(entry.pending))
	copy(pending, entry.pending)
	sort.SliceStable(pending, func(i, j int) bool { return pending[i].At < pending[j].At })
	entry.pending = nil

	var created []Transfer
	chain := []Move{pending[0]}
	flush := func() {
		transfer := l.buildTransfer(subjectID, chain)
		l.transfers[transfer.TransferID] = transfer
		l.order = append(l.order, transfer.TransferID)
		l.hops[transfer.TransferID] = append([]Move(nil), chain...)
		l.arrivals[subjectID] = append(l.arrivals[subjectID], Arrival{
			SubjectID:  subjectID,
			Zone:       transfer.Destination,
			At:         transfer.EndedAt,
			TransferID: transfer.TransferID,
		})
		created = append(created, *transfer)
	}
	for _, move := range pending[1:] {
		prev := chain[len(chain)-1]
		if prev.ToZone == move.FromZone && move.At-prev.At <= l.window {
			chain = append(chain, move)
			continue
		}
		flush()
		chain = []Move{move}
	}
	flush()
	return created, nil
}

// buildTransfer folds one contiguous chain of moves into a single transfer.
// The caller must hold the lock.
func (l *GeoTransferMergeLedger) buildTransfer(subjectID string, chain []Move) *Transfer {
	l.seq++
	transfer := &Transfer{
		TransferID:  fmt.Sprintf("T-%d", l.seq),
		SubjectID:   subjectID,
		Origin:      chain[0].FromZone,
		Destination: chain[len(chain)-1].ToZone,
		StartedAt:   chain[0].At,
		EndedAt:     chain[len(chain)-1].At,
		Status:      TransferMerged,
	}
	for _, hop := range chain[:len(chain)-1] {
		transfer.Waypoints = append(transfer.Waypoints, hop.ToZone)
	}
	return transfer
}

// ListTransfers returns the transfers of one subject in creation order.
func (l *GeoTransferMergeLedger) ListTransfers(subjectID string) []Transfer {
	l.mu.Lock()
	defer l.mu.Unlock()

	var result []Transfer
	for _, id := range l.order {
		transfer := l.transfers[id]
		if transfer.SubjectID == subjectID {
			result = append(result, copyTransfer(transfer))
		}
	}
	return result
}

// Arrivals returns the arrival events of one subject.
func (l *GeoTransferMergeLedger) Arrivals(subjectID string) []Arrival {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]Arrival(nil), l.arrivals[subjectID]...)
}

// SplitTransfer splits one merged transfer into two child transfers.
func (l *GeoTransferMergeLedger) SplitTransfer(transferID string, at int64) ([]Transfer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	parent, ok := l.transfers[transferID]
	if !ok {
		return nil, ErrTransferNotFound
	}
	if parent.Status == TransferClosed {
		return nil, ErrTransferClosed
	}
	if at <= parent.StartedAt || at >= parent.EndedAt {
		return nil, ErrInvalidSplitPoint
	}
	hops := l.hops[transferID]
	var left, right []Move
	for _, hop := range hops {
		if hop.At <= at {
			left = append(left, hop)
		} else {
			right = append(right, hop)
		}
	}
	if len(left) == 0 || len(right) == 0 {
		return nil, ErrInvalidSplitPoint
	}

	parent.Status = TransferSplit
	children := make([]Transfer, 0, 2)
	for _, group := range [][]Move{left, right} {
		child := l.buildTransfer(parent.SubjectID, group)
		child.ParentID = parent.TransferID
		l.transfers[child.TransferID] = child
		l.order = append(l.order, child.TransferID)
		l.hops[child.TransferID] = append([]Move(nil), group...)
		children = append(children, *child)
	}
	return children, nil
}

// ExplainPath describes origin, waypoints, destination and segment count.
func (l *GeoTransferMergeLedger) ExplainPath(transferID string) (TransferPath, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	transfer, ok := l.transfers[transferID]
	if !ok {
		return TransferPath{}, ErrTransferNotFound
	}
	segments := len(l.hops[transferID])
	if segments == 0 {
		segments = len(transfer.Waypoints) + 1
	}
	return TransferPath{
		TransferID:  transfer.TransferID,
		Origin:      transfer.Origin,
		Destination: transfer.Destination,
		Waypoints:   append([]string(nil), transfer.Waypoints...),
		Segments:    segments,
		StartedAt:   transfer.StartedAt,
		EndedAt:     transfer.EndedAt,
	}, nil
}

// CloseTransfer closes one merged transfer.
func (l *GeoTransferMergeLedger) CloseTransfer(transferID string) (Transfer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	transfer, ok := l.transfers[transferID]
	if !ok {
		return Transfer{}, ErrTransferNotFound
	}
	if transfer.Status != TransferMerged {
		return Transfer{}, ErrTransferClosed
	}
	transfer.Status = TransferClosed
	return copyTransfer(transfer), nil
}

// GetTransferState returns one transfer copy.
func (l *GeoTransferMergeLedger) GetTransferState(transferID string) (Transfer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	transfer, ok := l.transfers[transferID]
	if !ok {
		return Transfer{}, ErrTransferNotFound
	}
	return copyTransfer(transfer), nil
}

// ReplayEvidence appends one evidence identifier without touching the times.
func (l *GeoTransferMergeLedger) ReplayEvidence(transferID, evidenceID string, at int64) (Transfer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if evidenceID == "" {
		return Transfer{}, ErrInvalidEvidence
	}
	transfer, ok := l.transfers[transferID]
	if !ok {
		return Transfer{}, ErrTransferNotFound
	}
	for _, existing := range transfer.Evidence {
		if existing == evidenceID {
			return copyTransfer(transfer), nil
		}
	}
	transfer.Evidence = append(transfer.Evidence, evidenceID)
	return copyTransfer(transfer), nil
}

// MoveCount returns how many hops were recorded for one subject.
func (l *GeoTransferMergeLedger) MoveCount(subjectID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry := l.subjects[subjectID]
	if entry == nil {
		return 0
	}
	return len(entry.all)
}

// copyTransfer returns a deep copy of one transfer record.
func copyTransfer(transfer *Transfer) Transfer {
	dup := *transfer
	dup.Waypoints = append([]string(nil), transfer.Waypoints...)
	dup.Evidence = append([]string(nil), transfer.Evidence...)
	return dup
}
