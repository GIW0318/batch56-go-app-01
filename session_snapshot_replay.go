package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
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

const (
	OpLogin  = "login"
	OpRenew  = "renew"
	OpLogout = "logout"
)

type ReplayOptions struct {
	MaxPending int
}

type Operation struct {
	Seq        int64
	Generation int64
	Kind       string
	SessionID  string
	UserID     string
	Expiry     int64
}

type SessionView struct {
	SessionID string
	UserID    string
	Expiry    int64
	Valid     bool
	LastSeq   int64
}

type Snapshot struct {
	Generation int64
	Sessions   []SessionView
	Tombstones []string
}

type RestorePlan struct {
	SnapshotGeneration int64
	ReplayFloor        int64
	SessionCount       int
	TombstoneCount     int
}

type SessionSnapshotReplay struct {
	mu               sync.RWMutex
	opts             ReplayOptions
	seq              int64
	generation       int64
	lastSnapshotGen  int64
	replayFloor      int64
	sessions         map[string]SessionView
	tombstones       map[string]struct{}
	appliedSequences map[int64]struct{}
	operationLog     []Operation
	restoring        bool
	sealed           bool
	pending          []Operation
}

func NewSessionSnapshotReplay(opts ReplayOptions) (*SessionSnapshotReplay, error) {
	if opts.MaxPending <= 0 {
		return nil, ErrInvalidOptions
	}

	return &SessionSnapshotReplay{
		opts:             opts,
		lastSnapshotGen:  -1,
		replayFloor:      -1,
		sessions:         make(map[string]SessionView),
		tombstones:       make(map[string]struct{}),
		appliedSequences: make(map[int64]struct{}),
	}, nil
}

func (s *SessionSnapshotReplay) Login(sessionID, userID string, expiry int64) (Operation, error) {
	if isBlank(sessionID) || isBlank(userID) {
		return Operation{}, ErrInvalidSession
	}
	if expiry <= 0 {
		return Operation{}, ErrInvalidExpiry
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.restoring {
		return s.enqueueLocked(OpLogin, sessionID, userID, expiry)
	}

	return s.applyNewOperationLocked(OpLogin, sessionID, userID, expiry)
}

func (s *SessionSnapshotReplay) Renew(sessionID string, expiry int64) (Operation, error) {
	if isBlank(sessionID) {
		return Operation{}, ErrInvalidSession
	}
	if expiry <= 0 {
		return Operation{}, ErrInvalidExpiry
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.restoring {
		return s.enqueueLocked(OpRenew, sessionID, "", expiry)
	}

	return s.applyNewOperationLocked(OpRenew, sessionID, "", expiry)
}

func (s *SessionSnapshotReplay) Logout(sessionID string) (Operation, error) {
	if isBlank(sessionID) {
		return Operation{}, ErrInvalidSession
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.restoring {
		return s.enqueueLocked(OpLogout, sessionID, "", 0)
	}

	return s.applyNewOperationLocked(OpLogout, sessionID, "", 0)
}

func (s *SessionSnapshotReplay) RecordOperation(op Operation) (Operation, error) {
	if !validKind(op.Kind) {
		return Operation{}, ErrInvalidKind
	}
	if op.Seq <= 0 {
		return Operation{}, ErrInvalidSequence
	}
	if op.Generation < 0 {
		return Operation{}, ErrStaleGeneration
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	recorded := op
	s.operationLog = append(s.operationLog, recorded)
	return recorded, nil
}

func (s *SessionSnapshotReplay) SessionState(sessionID string) (SessionView, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	view, ok := s.sessions[sessionID]
	if !ok {
		return SessionView{}, false
	}
	return view, true
}

func (s *SessionSnapshotReplay) Sessions() []SessionView {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sessionIDs := make([]string, 0, len(s.sessions))
	for sessionID, view := range s.sessions {
		if view.Valid {
			sessionIDs = append(sessionIDs, sessionID)
		}
	}
	sort.Strings(sessionIDs)

	sessions := make([]SessionView, 0, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		sessions = append(sessions, s.sessions[sessionID])
	}
	return sessions
}

func (s *SessionSnapshotReplay) TakeSnapshot() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := Snapshot{
		Generation: s.generation,
		Sessions:   make([]SessionView, 0),
		Tombstones: make([]string, 0),
	}

	for _, view := range s.sessions {
		if view.Valid {
			snapshot.Sessions = append(snapshot.Sessions, view)
		}
	}
	sort.Slice(snapshot.Sessions, func(i, j int) bool {
		return snapshot.Sessions[i].SessionID < snapshot.Sessions[j].SessionID
	})

	for sessionID := range s.tombstones {
		snapshot.Tombstones = append(snapshot.Tombstones, sessionID)
	}
	sort.Strings(snapshot.Tombstones)

	s.lastSnapshotGen = snapshot.Generation
	s.generation++
	return snapshot, nil
}

func (s *SessionSnapshotReplay) RestoreFromSnapshot(snap Snapshot) (RestorePlan, error) {
	if snap.Generation < 0 || (len(snap.Sessions) == 0 && len(snap.Tombstones) == 0) {
		return RestorePlan{}, ErrInvalidSnapshot
	}
	for _, view := range snap.Sessions {
		if isBlank(view.SessionID) {
			return RestorePlan{}, ErrInvalidSnapshot
		}
	}
	for _, sessionID := range snap.Tombstones {
		if isBlank(sessionID) {
			return RestorePlan{}, ErrInvalidSnapshot
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.restoring {
		return RestorePlan{}, ErrRestoreInProgress
	}

	sessions := make(map[string]SessionView, len(snap.Sessions))
	for _, view := range snap.Sessions {
		sessions[view.SessionID] = SessionView{
			SessionID: view.SessionID,
			UserID:    view.UserID,
			Expiry:    view.Expiry,
			Valid:     true,
			LastSeq:   view.LastSeq,
		}
	}

	tombstones := make(map[string]struct{}, len(snap.Tombstones))
	for _, sessionID := range snap.Tombstones {
		tombstones[sessionID] = struct{}{}
	}
	for sessionID := range tombstones {
		view := sessions[sessionID]
		view.SessionID = sessionID
		view.Valid = false
		sessions[sessionID] = view
	}

	nextSeq := s.seq
	for _, view := range sessions {
		if view.LastSeq > nextSeq {
			nextSeq = view.LastSeq
		}
	}

	s.sessions = sessions
	s.tombstones = tombstones
	s.appliedSequences = make(map[int64]struct{})
	s.pending = nil
	s.restoring = true
	s.sealed = false
	s.lastSnapshotGen = snap.Generation
	s.replayFloor = snap.Generation
	if snap.Generation+1 > s.generation {
		s.generation = snap.Generation + 1
	}
	s.seq = nextSeq

	return RestorePlan{
		SnapshotGeneration: snap.Generation,
		ReplayFloor:        snap.Generation,
		SessionCount:       len(snap.Sessions),
		TombstoneCount:     len(snap.Tombstones),
	}, nil
}

func (s *SessionSnapshotReplay) ReplayOperations(ops []Operation) (int, error) {
	ordered := append([]Operation(nil), ops...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Seq < ordered[j].Seq
	})

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.restoring {
		return 0, ErrNotRestoring
	}

	applied := 0
	for _, op := range ordered {
		if op.Generation <= s.replayFloor {
			continue
		}
		if op.Seq <= 0 {
			return applied, ErrInvalidSequence
		}
		if _, seen := s.appliedSequences[op.Seq]; seen {
			continue
		}

		changed, err := applyOperationToState(op, s.sessions, s.tombstones, true)
		if err != nil {
			return applied, err
		}
		s.appliedSequences[op.Seq] = struct{}{}
		if op.Seq > s.seq {
			s.seq = op.Seq
		}
		if changed {
			applied++
		}
	}

	return applied, nil
}

func (s *SessionSnapshotReplay) ApplyTombstone(sessionID string) error {
	if isBlank(sessionID) {
		return ErrInvalidSession
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.tombstones[sessionID] = struct{}{}
	view := s.sessions[sessionID]
	view.SessionID = sessionID
	view.Valid = false
	s.sessions[sessionID] = view
	return nil
}

func (s *SessionSnapshotReplay) VerifyGeneration(gen int64) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	floor := s.lastSnapshotGen
	if s.restoring || s.sealed {
		floor = s.replayFloor
	}
	if gen <= floor {
		return ErrStaleGeneration
	}
	return nil
}

func (s *SessionSnapshotReplay) RejectStale(ops []Operation) ([]Operation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	floor := s.lastSnapshotGen
	if s.restoring || s.sealed {
		floor = s.replayFloor
	}
	kept := make([]Operation, 0, len(ops))
	for _, op := range ops {
		if op.Generation > floor {
			kept = append(kept, op)
		}
	}
	return kept, nil
}

func (s *SessionSnapshotReplay) SealRestore() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sealed {
		return 0, ErrRestoreSealed
	}
	if !s.restoring {
		return 0, ErrNotRestoring
	}

	queued := append([]Operation(nil), s.pending...)
	sort.SliceStable(queued, func(i, j int) bool {
		return queued[i].Seq < queued[j].Seq
	})
	nextSessions := cloneSessionViews(s.sessions)
	nextTombstones := cloneStringSet(s.tombstones)

	processed := 0
	for _, op := range queued {
		if _, seen := s.appliedSequences[op.Seq]; seen {
			processed++
			continue
		}
		if _, err := applyOperationToState(op, nextSessions, nextTombstones, true); err != nil {
			return processed, err
		}
		processed++
	}

	s.sessions = nextSessions
	s.tombstones = nextTombstones
	for _, op := range queued {
		s.appliedSequences[op.Seq] = struct{}{}
		if op.Seq > s.seq {
			s.seq = op.Seq
		}
	}

	s.pending = nil
	s.restoring = false
	s.sealed = true
	return processed, nil
}

func (s *SessionSnapshotReplay) PendingOps() []Operation {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return append([]Operation(nil), s.pending...)
}

func (s *SessionSnapshotReplay) CurrentGeneration() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.generation
}

func (s *SessionSnapshotReplay) applyNewOperationLocked(kind, sessionID, userID string, expiry int64) (Operation, error) {
	drySessions := cloneSessionViews(s.sessions)
	dryTombstones := cloneStringSet(s.tombstones)
	candidate := Operation{
		Seq:        s.seq + 1,
		Generation: s.generation,
		Kind:       kind,
		SessionID:  sessionID,
		UserID:     userID,
		Expiry:     expiry,
	}
	if _, err := applyOperationToState(candidate, drySessions, dryTombstones, false); err != nil {
		return Operation{}, err
	}

	s.seq++
	op := candidate
	op.Seq = s.seq
	if _, err := applyOperationToState(op, s.sessions, s.tombstones, false); err != nil {
		return Operation{}, err
	}
	s.appliedSequences[op.Seq] = struct{}{}
	s.operationLog = append(s.operationLog, op)
	return op, nil
}

func (s *SessionSnapshotReplay) enqueueLocked(kind, sessionID, userID string, expiry int64) (Operation, error) {
	if len(s.pending) >= s.opts.MaxPending {
		return Operation{}, ErrPendingQueueFull
	}

	projectedSessions := cloneSessionViews(s.sessions)
	projectedTombstones := cloneStringSet(s.tombstones)
	for _, pendingOp := range s.pending {
		if _, err := applyOperationToState(pendingOp, projectedSessions, projectedTombstones, false); err != nil {
			return Operation{}, err
		}
	}

	candidate := Operation{
		Seq:        s.seq + 1,
		Generation: s.generation,
		Kind:       kind,
		SessionID:  sessionID,
		UserID:     userID,
		Expiry:     expiry,
	}
	if _, err := applyOperationToState(candidate, projectedSessions, projectedTombstones, false); err != nil {
		return Operation{}, err
	}

	s.seq++
	op := candidate
	op.Seq = s.seq
	s.pending = append(s.pending, op)
	s.operationLog = append(s.operationLog, op)
	return op, nil
}

func applyOperationToState(op Operation, sessions map[string]SessionView, tombstones map[string]struct{}, replay bool) (bool, error) {
	if op.Seq <= 0 {
		return false, ErrInvalidSequence
	}

	switch op.Kind {
	case OpLogin:
		if isBlank(op.SessionID) || isBlank(op.UserID) {
			return false, ErrInvalidSession
		}
		if op.Expiry <= 0 {
			return false, ErrInvalidExpiry
		}
		if _, tombstoned := tombstones[op.SessionID]; tombstoned {
			if replay {
				return false, nil
			}
			return false, ErrSessionLoggedOut
		}
		if current, exists := sessions[op.SessionID]; exists && current.Valid {
			return false, ErrSessionExists
		}
		sessions[op.SessionID] = SessionView{
			SessionID: op.SessionID,
			UserID:    op.UserID,
			Expiry:    op.Expiry,
			Valid:     true,
			LastSeq:   op.Seq,
		}
		return true, nil

	case OpRenew:
		if isBlank(op.SessionID) {
			return false, ErrInvalidSession
		}
		if op.Expiry <= 0 {
			return false, ErrInvalidExpiry
		}
		current, exists := sessions[op.SessionID]
		if !exists {
			return false, ErrSessionNotFound
		}
		if _, tombstoned := tombstones[op.SessionID]; tombstoned || !current.Valid {
			return false, ErrSessionLoggedOut
		}
		if op.Expiry <= current.Expiry {
			return false, ErrExpiryNotForward
		}
		current.Expiry = op.Expiry
		current.LastSeq = op.Seq
		sessions[op.SessionID] = current
		return true, nil

	case OpLogout:
		if isBlank(op.SessionID) {
			return false, ErrInvalidSession
		}
		if _, tombstoned := tombstones[op.SessionID]; tombstoned {
			if replay {
				return false, nil
			}
			return false, ErrSessionLoggedOut
		}
		current, exists := sessions[op.SessionID]
		if !exists && !replay {
			return false, ErrSessionNotFound
		}
		tombstones[op.SessionID] = struct{}{}
		if !exists {
			current = SessionView{SessionID: op.SessionID}
		}
		current.SessionID = op.SessionID
		current.Valid = false
		current.LastSeq = op.Seq
		sessions[op.SessionID] = current
		return true, nil

	default:
		return false, ErrInvalidKind
	}
}

func cloneSessionViews(source map[string]SessionView) map[string]SessionView {
	cloned := make(map[string]SessionView, len(source))
	for sessionID, view := range source {
		cloned[sessionID] = view
	}
	return cloned
}

func cloneStringSet(source map[string]struct{}) map[string]struct{} {
	cloned := make(map[string]struct{}, len(source))
	for value := range source {
		cloned[value] = struct{}{}
	}
	return cloned
}

func validKind(kind string) bool {
	return kind == OpLogin || kind == OpRenew || kind == OpLogout
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}
