package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidOptions    = errors.New("invalid replay options")
	ErrInvalidSession    = errors.New("invalid session id or user id")
	ErrInvalidExpiry     = errors.New("expiry must be positive")
	ErrSessionExists     = errors.New("session already active")
	ErrSessionNotFound   = errors.New("session not found")
	ErrSessionLoggedOut  = errors.New("session is logged out")
	ErrExpiryNotForward  = errors.New("expiry must move forward")
	ErrInvalidKind       = errors.New("invalid operation kind")
	ErrInvalidSequence   = errors.New("invalid operation sequence")
	ErrPendingQueueFull  = errors.New("pending queue is full")
	ErrNotRestoring      = errors.New("recovery is not in progress")
	ErrRestoreInProgress = errors.New("recovery is already in progress")
	ErrRestoreSealed     = errors.New("recovery is already sealed")
	ErrInvalidSnapshot   = errors.New("invalid snapshot")
	ErrStaleGeneration   = errors.New("log generation is not newer than the snapshot")
)

// Operation kinds.
const (
	OpLogin  = "login"
	OpRenew  = "renew"
	OpLogout = "logout"
)

// ReplayOptions bounds the queue that accepts requests during recovery.
type ReplayOptions struct {
	MaxPending int
}

// Operation is one ordered session operation.
type Operation struct {
	Seq        int64
	Generation int64
	Kind       string
	SessionID  string
	UserID     string
	Expiry     int64
}

// SessionView is the derived state of one session.
type SessionView struct {
	SessionID string
	UserID    string
	Expiry    int64
	Valid     bool
	LastSeq   int64
}

// Snapshot is one generational cut of the session state.
type Snapshot struct {
	Generation int64
	Sessions   []SessionView
	Tombstones []string
}

// RestorePlan describes where replay must start.
type RestorePlan struct {
	SnapshotGeneration int64
	ReplayFloor        int64
	SessionCount       int
	TombstoneCount     int
}

// SessionSnapshotReplay derives session state from a snapshot plus an
// ordered operation log.
type SessionSnapshotReplay struct {
	opts ReplayOptions
}

// NewSessionSnapshotReplay builds an empty replay service.
func NewSessionSnapshotReplay(opts ReplayOptions) (*SessionSnapshotReplay, error) {
	return nil, errNotImplemented
}

// Login records and applies one login operation.
func (s *SessionSnapshotReplay) Login(sessionID, userID string, expiry int64) (Operation, error) {
	return Operation{}, errNotImplemented
}

// Renew records and applies one renewal operation.
func (s *SessionSnapshotReplay) Renew(sessionID string, expiry int64) (Operation, error) {
	return Operation{}, errNotImplemented
}

// Logout records one logout operation and its tombstone.
func (s *SessionSnapshotReplay) Logout(sessionID string) (Operation, error) {
	return Operation{}, errNotImplemented
}

// RecordOperation appends one externally built operation.
func (s *SessionSnapshotReplay) RecordOperation(op Operation) (Operation, error) {
	return Operation{}, errNotImplemented
}

// SessionState returns the derived state of one session.
func (s *SessionSnapshotReplay) SessionState(sessionID string) (SessionView, bool) {
	return SessionView{}, false
}

// Sessions lists the currently valid sessions in session id order.
func (s *SessionSnapshotReplay) Sessions() []SessionView {
	return nil
}

// TakeSnapshot captures one generation and advances the generation counter.
func (s *SessionSnapshotReplay) TakeSnapshot() (Snapshot, error) {
	return Snapshot{}, errNotImplemented
}

// RestoreFromSnapshot loads one snapshot and enters recovery.
func (s *SessionSnapshotReplay) RestoreFromSnapshot(snap Snapshot) (RestorePlan, error) {
	return RestorePlan{}, errNotImplemented
}

// ReplayOperations replays a batch of logged operations by sequence.
func (s *SessionSnapshotReplay) ReplayOperations(ops []Operation) (int, error) {
	return 0, errNotImplemented
}

// ApplyTombstone records one logout tombstone directly.
func (s *SessionSnapshotReplay) ApplyTombstone(sessionID string) error {
	return errNotImplemented
}

// VerifyGeneration rejects log generations at or below the replay floor.
func (s *SessionSnapshotReplay) VerifyGeneration(gen int64) error {
	return errNotImplemented
}

// RejectStale filters out operations that the snapshot already contains.
func (s *SessionSnapshotReplay) RejectStale(ops []Operation) ([]Operation, error) {
	return nil, errNotImplemented
}

// SealRestore applies the pending queue once and marks recovery ready.
func (s *SessionSnapshotReplay) SealRestore() (int, error) {
	return 0, errNotImplemented
}

// PendingOps lists the requests queued during recovery.
func (s *SessionSnapshotReplay) PendingOps() []Operation {
	return nil
}

// CurrentGeneration reports the generation assigned to new operations.
func (s *SessionSnapshotReplay) CurrentGeneration() int64 {
	return 0
}
