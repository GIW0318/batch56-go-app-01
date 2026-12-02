package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRetention   = errors.New("retention must be positive")
	ErrInvalidKeyLimit    = errors.New("key limit must be positive")
	ErrInvalidPlanID      = errors.New("plan id must not be empty")
	ErrInvalidNominalTime = errors.New("nominal time must not be zero")
	ErrInvalidParams      = errors.New("params must not be nil")
	ErrKeyNotFound        = errors.New("occurrence key not found")
	ErrKeyLimitReached    = errors.New("plan reached its occurrence key limit")
)

const (
	KeyStateUnknown  = "unknown"
	KeyStateComplete = "complete"
	KeyStateExpired  = "expired"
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
}

// NewSchedulingOccurrenceKey builds a key store with the given retention and
// per-plan key cap.
func NewSchedulingOccurrenceKey(opts OccurrenceKeyOptions) (*SchedulingOccurrenceKey, error) {
	return nil, errNotImplemented
}

// DeriveKey derives the stable occurrence key for a plan point. The key is a
// function of the plan id, the nominal instant and the sorted parameter digest,
// and never carries a random component.
func (s *SchedulingOccurrenceKey) DeriveKey(planID string, nominal time.Time, params map[string]string) (string, error) {
	return "", errNotImplemented
}

// SubmitOccurrence submits one plan point at the given wall time. A submission
// whose key is still inside its retention window returns the recorded result.
func (s *SchedulingOccurrenceKey) SubmitOccurrence(planID string, nominal time.Time, params map[string]string, source string, now time.Time) (OccurrenceResult, error) {
	return OccurrenceResult{}, errNotImplemented
}

// LookupResult returns the recorded result for an occurrence key.
func (s *SchedulingOccurrenceKey) LookupResult(key string) (OccurrenceResult, bool) {
	return OccurrenceResult{}, false
}

// RetireKey retires an occurrence key ahead of its natural retention expiry.
func (s *SchedulingOccurrenceKey) RetireKey(key string, now time.Time) error {
	return errNotImplemented
}

// ReuseOrCreate returns the recorded result when the key is inside its
// retention window, otherwise it records a new attempt under the same key.
func (s *SchedulingOccurrenceKey) ReuseOrCreate(key string, now time.Time) (OccurrenceResult, error) {
	return OccurrenceResult{}, errNotImplemented
}

// KeyState reports the recorded lifecycle state of an occurrence key.
func (s *SchedulingOccurrenceKey) KeyState(key string) string {
	return KeyStateUnknown
}

// Retention reports the configured retention period.
func (s *SchedulingOccurrenceKey) Retention() time.Duration {
	return 0
}

// Occurrences lists every recorded attempt for a plan, oldest first.
func (s *SchedulingOccurrenceKey) Occurrences(planID string) []OccurrenceResult {
	return nil
}

// Snapshot serialises the store so a restarted process keeps the remaining
// retention of every key.
func (s *SchedulingOccurrenceKey) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a snapshot produced by Snapshot.
func (s *SchedulingOccurrenceKey) Restore(data []byte) error {
	return errNotImplemented
}
