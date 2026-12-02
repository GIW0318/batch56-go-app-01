package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidRetention   = errors.New("retention must be positive")
	ErrInvalidKeyLimit    = errors.New("key limit must be positive")
	ErrInvalidPlanID      = errors.New("plan id must not be empty")
	ErrInvalidNominalTime = errors.New("nominal time must not be zero")
	ErrInvalidParams      = errors.New("params must not be nil")
	ErrKeyNotFound        = errors.New("occurrence key not found")
	ErrKeyLimitReached    = errors.New("plan reached its occurrence key limit")
	ErrInvalidSnapshot    = errors.New("invalid occurrence key snapshot")
)

const (
	KeyStateUnknown  = "unknown"
	KeyStateComplete = "complete"
	KeyStateExpired  = "expired"

	keyPrefix       = "sok1_"
	snapshotVersion = 1
)

// OccurrenceKeyOptions carries the retention period and the per-plan key cap.
type OccurrenceKeyOptions struct {
	Retention      time.Duration
	MaxKeysPerPlan int
}

// OccurrenceResult is the recorded outcome of one execution of a plan point.
type OccurrenceResult struct {
	Key          string
	PlanID       string
	Nominal      time.Time
	Digest       string
	Source       string
	RunID        string
	Attempt      int
	State        string
	Reused       bool
	PriorExpired bool
	CompletedAt  time.Time
}

// SchedulingOccurrenceKey stores occurrence keys, their run history and the
// retention window that decides whether a resubmission reuses the old result.
type SchedulingOccurrenceKey struct {
	mu        sync.Mutex
	retention time.Duration
	maxKeys   int
	history   map[string][]OccurrenceResult
	planKeys  map[string]map[string]struct{}
	retired   map[string]bool
	nextRun   int64
}

// NewSchedulingOccurrenceKey builds a key store with the given retention and
// per-plan key cap.
func NewSchedulingOccurrenceKey(opts OccurrenceKeyOptions) (*SchedulingOccurrenceKey, error) {
	if opts.Retention <= 0 {
		return nil, ErrInvalidRetention
	}
	if opts.MaxKeysPerPlan <= 0 {
		return nil, ErrInvalidKeyLimit
	}
	return &SchedulingOccurrenceKey{
		retention: opts.Retention,
		maxKeys:   opts.MaxKeysPerPlan,
		history:   make(map[string][]OccurrenceResult),
		planKeys:  make(map[string]map[string]struct{}),
		retired:   make(map[string]bool),
	}, nil
}

// DeriveKey derives the stable occurrence key for a plan point. The key is a
// function of the plan id, the nominal instant and the sorted parameter digest,
// and never carries a random component.
func (s *SchedulingOccurrenceKey) DeriveKey(planID string, nominal time.Time, params map[string]string) (string, error) {
	digest, err := digestParams(params)
	if err != nil {
		return "", err
	}
	return deriveKey(planID, nominal, digest)
}

// SubmitOccurrence submits one plan point at the given wall time. A submission
// whose key is still inside its retention window returns the recorded result.
func (s *SchedulingOccurrenceKey) SubmitOccurrence(planID string, nominal time.Time, params map[string]string, source string, now time.Time) (OccurrenceResult, error) {
	digest, err := digestParams(params)
	if err != nil {
		return OccurrenceResult{}, err
	}
	key, err := deriveKey(planID, nominal, digest)
	if err != nil {
		return OccurrenceResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	history := s.history[key]
	if len(history) > 0 {
		latest := history[len(history)-1]
		if !s.retired[key] && insideRetention(latest.CompletedAt, now, s.retention) {
			latest.Reused = true
			return latest, nil
		}
	}

	if len(history) == 0 {
		plan := s.planKeys[planID]
		if len(plan) >= s.maxKeys {
			return OccurrenceResult{}, ErrKeyLimitReached
		}
		if plan == nil {
			plan = make(map[string]struct{})
			s.planKeys[planID] = plan
		}
		plan[key] = struct{}{}
	}

	priorExpired := false
	if len(history) > 0 {
		latest := history[len(history)-1]
		priorExpired = s.retired[key] || !insideRetention(latest.CompletedAt, now, s.retention)
	}

	attempt := len(history) + 1
	s.nextRun++
	result := OccurrenceResult{
		Key:          key,
		PlanID:       planID,
		Nominal:      nominal,
		Digest:       digest,
		Source:       source,
		RunID:        s.runID(key, s.nextRun, attempt),
		Attempt:      attempt,
		State:        KeyStateComplete,
		PriorExpired: priorExpired,
		CompletedAt:  now,
	}
	s.history[key] = append(history, result)
	s.retired[key] = false
	return result, nil
}

// LookupResult returns the recorded result for an occurrence key.
func (s *SchedulingOccurrenceKey) LookupResult(key string) (OccurrenceResult, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	history := s.history[key]
	if len(history) == 0 {
		return OccurrenceResult{}, false
	}
	return history[len(history)-1], true
}

// RetireKey retires an occurrence key ahead of its natural retention expiry.
func (s *SchedulingOccurrenceKey) RetireKey(key string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.history[key]) == 0 {
		return ErrKeyNotFound
	}
	s.retired[key] = true
	return nil
}

// ReuseOrCreate returns the recorded result when the key is inside its
// retention window, otherwise it records a new attempt under the same key.
func (s *SchedulingOccurrenceKey) ReuseOrCreate(key string, now time.Time) (OccurrenceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	history := s.history[key]
	if len(history) == 0 {
		return OccurrenceResult{}, ErrKeyNotFound
	}
	latest := history[len(history)-1]
	if !s.retired[key] && insideRetention(latest.CompletedAt, now, s.retention) {
		latest.Reused = true
		return latest, nil
	}

	attempt := len(history) + 1
	s.nextRun++
	result := OccurrenceResult{
		Key:          key,
		PlanID:       latest.PlanID,
		Nominal:      latest.Nominal,
		Digest:       latest.Digest,
		Source:       latest.Source,
		RunID:        s.runID(key, s.nextRun, attempt),
		Attempt:      attempt,
		State:        KeyStateComplete,
		PriorExpired: true,
		CompletedAt:  now,
	}
	s.history[key] = append(history, result)
	s.retired[key] = false
	return result, nil
}

// KeyState reports the recorded lifecycle state of an occurrence key.
func (s *SchedulingOccurrenceKey) KeyState(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.history[key]) == 0 {
		return KeyStateUnknown
	}
	if s.retired[key] {
		return KeyStateExpired
	}
	return KeyStateComplete
}

// Retention reports the configured retention period.
func (s *SchedulingOccurrenceKey) Retention() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retention
}

// Occurrences lists every recorded attempt for a plan, oldest first.
func (s *SchedulingOccurrenceKey) Occurrences(planID string) []OccurrenceResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	keys := s.planKeys[planID]
	results := make([]OccurrenceResult, 0)
	for key := range keys {
		results = append(results, s.history[key]...)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].CompletedAt.Equal(results[j].CompletedAt) {
			if results[i].Attempt == results[j].Attempt {
				return results[i].Key < results[j].Key
			}
			return results[i].Attempt < results[j].Attempt
		}
		return results[i].CompletedAt.Before(results[j].CompletedAt)
	})
	return results
}

// Snapshot serialises the store so a restarted process keeps the remaining
// retention of every key.
func (s *SchedulingOccurrenceKey) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := storeSnapshot{
		Version:   snapshotVersion,
		Retention: int64(s.retention),
		MaxKeys:   s.maxKeys,
		NextRun:   s.nextRun,
		Keys:      make(map[string]keySnapshot, len(s.history)),
	}
	for key, history := range s.history {
		attempts := make([]OccurrenceResult, len(history))
		copy(attempts, history)
		snapshot.Keys[key] = keySnapshot{
			Attempts: attempts,
			Retired:  s.retired[key],
		}
	}
	return json.Marshal(snapshot)
}

// Restore loads a snapshot produced by Snapshot.
func (s *SchedulingOccurrenceKey) Restore(data []byte) error {
	var snapshot storeSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidSnapshot, snapshot.Version)
	}
	if snapshot.Retention <= 0 {
		return fmt.Errorf("%w: invalid retention", ErrInvalidSnapshot)
	}
	if snapshot.MaxKeys <= 0 {
		return fmt.Errorf("%w: invalid key limit", ErrInvalidSnapshot)
	}

	history := make(map[string][]OccurrenceResult, len(snapshot.Keys))
	planKeys := make(map[string]map[string]struct{})
	retired := make(map[string]bool, len(snapshot.Keys))
	for key, entry := range snapshot.Keys {
		if key == "" || len(entry.Attempts) == 0 {
			return fmt.Errorf("%w: empty occurrence key", ErrInvalidSnapshot)
		}
		planID := entry.Attempts[0].PlanID
		for _, attempt := range entry.Attempts {
			if attempt.Key != key || attempt.PlanID != planID || attempt.PlanID == "" || attempt.Nominal.IsZero() ||
				attempt.Attempt <= 0 || attempt.RunID == "" {
				return fmt.Errorf("%w: malformed attempt for key %q", ErrInvalidSnapshot, key)
			}
		}
		attempts := make([]OccurrenceResult, len(entry.Attempts))
		copy(attempts, entry.Attempts)
		history[key] = attempts
		plan := planKeys[planID]
		if plan == nil {
			plan = make(map[string]struct{})
			planKeys[planID] = plan
		}
		plan[key] = struct{}{}
		retired[key] = entry.Retired
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.retention = time.Duration(snapshot.Retention)
	s.maxKeys = snapshot.MaxKeys
	s.nextRun = snapshot.NextRun
	s.history = history
	s.planKeys = planKeys
	s.retired = retired
	return nil
}

type keySnapshot struct {
	Attempts []OccurrenceResult `json:"attempts"`
	Retired  bool               `json:"retired"`
}

type storeSnapshot struct {
	Version   int                    `json:"version"`
	Retention int64                  `json:"retention"`
	MaxKeys   int                    `json:"max_keys"`
	NextRun   int64                  `json:"next_run"`
	Keys      map[string]keySnapshot `json:"keys"`
}

func digestParams(params map[string]string) (string, error) {
	if params == nil {
		return "", ErrInvalidParams
	}
	names := make([]string, 0, len(params))
	for name := range params {
		names = append(names, name)
	}
	sort.Strings(names)

	h := sha256.New()
	for _, name := range names {
		writeFrame(h, name)
		writeFrame(h, params[name])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func deriveKey(planID string, nominal time.Time, digest string) (string, error) {
	if planID == "" {
		return "", ErrInvalidPlanID
	}
	if nominal.IsZero() {
		return "", ErrInvalidNominalTime
	}

	h := sha256.New()
	writeFrame(h, planID)
	var nominalBytes [8]byte
	binary.BigEndian.PutUint64(nominalBytes[:], uint64(nominal.UTC().UnixNano()))
	h.Write(nominalBytes[:])
	writeFrame(h, digest)
	return keyPrefix + hex.EncodeToString(h.Sum(nil)), nil
}

func writeFrame(h interface{ Write([]byte) (int, error) }, value string) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	_, _ = h.Write(size[:])
	_, _ = h.Write([]byte(value))
}

func insideRetention(completedAt, now time.Time, retention time.Duration) bool {
	return now.Before(completedAt.Add(retention))
}

func (s *SchedulingOccurrenceKey) runID(key string, sequence int64, attempt int) string {
	suffix := key
	if len(suffix) > 12 {
		suffix = suffix[len(suffix)-12:]
	}
	return fmt.Sprintf("RUN-%06d-%s-A%d", sequence, suffix, attempt)
}
