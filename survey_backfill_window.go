package task

import (
	"errors"
	"strings"
	"sync"
)

var (
	ErrInvalidSurveyID      = errors.New("invalid survey id")
	ErrSurveyExists         = errors.New("survey already exists")
	ErrSurveyNotFound       = errors.New("survey not found")
	ErrInvalidResponse      = errors.New("invalid response id")
	ErrDuplicateResponse    = errors.New("response already recorded")
	ErrIntakeClosed         = errors.New("intake is closed")
	ErrWindowState          = errors.New("survey state does not allow the operation")
	ErrInvalidLimit         = errors.New("invalid backfill limit")
	ErrInvalidTime          = errors.New("invalid timestamp")
	ErrInvalidRole          = errors.New("operator role is not allowed to backfill")
	ErrBackfillWindowClosed = errors.New("backfill window is closed")
	ErrBackfillLimitReached = errors.New("backfill limit reached")
	ErrVersionNotFound      = errors.New("stats version not found")
	ErrVersionImmutable     = errors.New("stats version is already published")
	ErrResponseNotFound     = errors.New("response not found")
)

// Survey states.
const (
	SurveyIntake = "intake"
	SurveyClosed = "intake_closed"
	SurveyFrozen = "stats_frozen"
)

// Placement markers for one response.
const (
	PlacementCurrent = "current"
	PlacementNext    = "next"
)

// Backfill roles allowed to register a late response.
const (
	RoleBackfillOperator   = "ops"
	RoleBackfillSupervisor = "supervisor"
)

// SurveyWindow is the lifecycle view of one survey and its backfill window.
type SurveyWindow struct {
	SurveyID         string
	State            string
	IntakeClosedAt   int64
	StatsFrozenAt    int64
	BackfillOpen     bool
	BackfillUntil    int64
	BackfillLimit    int
	BackfillUsed     int
	ResponseCount    int
	FrozenVersion    int
	PublishedVersion int
	PendingVersion   int
	PendingBackfills int
}

// Response is one normal submission recorded while intake is open.
type Response struct {
	SurveyID    string
	ResponseID  string
	SubmittedAt int64
}

// BackfillRecord is one accepted late response registration.
type BackfillRecord struct {
	SurveyID            string
	ResponseID          string
	OperatorRole        string
	OriginalSubmittedAt int64
	RegisteredAt        int64
	Backfill            bool
	Placement           string
	Version             int
}

// BackfillApplication keeps a rejected late registration for audit.
type BackfillApplication struct {
	SurveyID            string
	ResponseID          string
	OperatorRole        string
	OriginalSubmittedAt int64
	RequestedAt         int64
	Reason              string
}

// StatsVersion is one frozen snapshot of the survey statistics.
type StatsVersion struct {
	SurveyID      string
	Version       int
	FrozenAt      int64
	Published     bool
	ResponseCount int
	BackfillCount int
}

// Placement explains which statistics version one late response belongs to.
type Placement struct {
	SurveyID   string
	ResponseID string
	Version    int
	Next       bool
	Reason     string
}

// surveyEntry is the internal ledger account for one survey.
type surveyEntry struct {
	state          string
	intakeClosedAt int64
	statsFrozenAt  int64

	responses     map[string]Response
	responseOrder []string

	backfillOpen  bool
	backfillUntil int64
	backfillLimit int
	backfills     []BackfillRecord
	backfillIndex map[string]int
	rejected      []BackfillApplication

	frozenOnce   bool
	versions     map[int]StatsVersion
	nextVersion  int
	pendingCount int
}

// SurveyBackfillWindowLedger owns survey windows, late registrations and
// frozen statistics versions.
type SurveyBackfillWindowLedger struct {
	mu      sync.Mutex
	surveys map[string]*surveyEntry
}

// NewSurveyBackfillWindowLedger builds an empty survey ledger.
func NewSurveyBackfillWindowLedger() *SurveyBackfillWindowLedger {
	return &SurveyBackfillWindowLedger{surveys: make(map[string]*surveyEntry)}
}

// OpenSurvey registers a survey that is still accepting responses.
func (l *SurveyBackfillWindowLedger) OpenSurvey(surveyID string) (SurveyWindow, error) {
	if strings.TrimSpace(surveyID) == "" {
		return SurveyWindow{}, ErrInvalidSurveyID
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.surveys[surveyID]; ok {
		return SurveyWindow{}, ErrSurveyExists
	}
	l.surveys[surveyID] = &surveyEntry{
		state:         SurveyIntake,
		responses:     make(map[string]Response),
		backfillIndex: make(map[string]int),
		versions:      make(map[int]StatsVersion),
		nextVersion:   1,
	}
	return l.surveys[surveyID].window(surveyID), nil
}

// SubmitResponse records one normal response while intake is open.
func (l *SurveyBackfillWindowLedger) SubmitResponse(surveyID, responseID string, at int64) (Response, error) {
	if strings.TrimSpace(responseID) == "" {
		return Response{}, ErrInvalidResponse
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return Response{}, ErrSurveyNotFound
	}
	if entry.state != SurveyIntake {
		return Response{}, ErrIntakeClosed
	}
	if _, exists := entry.responses[responseID]; exists {
		return Response{}, ErrDuplicateResponse
	}
	response := Response{
		SurveyID:    surveyID,
		ResponseID:  responseID,
		SubmittedAt: at,
	}
	entry.responses[responseID] = response
	entry.responseOrder = append(entry.responseOrder, responseID)
	return response, nil
}

// CloseIntake stops accepting responses at the given instant.
func (l *SurveyBackfillWindowLedger) CloseIntake(surveyID string, at int64) (SurveyWindow, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return SurveyWindow{}, ErrSurveyNotFound
	}
	if entry.state != SurveyIntake {
		return SurveyWindow{}, ErrWindowState
	}
	entry.state = SurveyClosed
	entry.intakeClosedAt = at
	return entry.window(surveyID), nil
}

// OpenBackfill opens the late registration window after intake is closed.
func (l *SurveyBackfillWindowLedger) OpenBackfill(surveyID string, limit int, until int64) (SurveyWindow, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return SurveyWindow{}, ErrSurveyNotFound
	}
	if entry.state != SurveyClosed || entry.backfillOpen {
		return SurveyWindow{}, ErrWindowState
	}
	if limit <= 0 {
		return SurveyWindow{}, ErrInvalidLimit
	}
	if until <= entry.intakeClosedAt {
		return SurveyWindow{}, ErrInvalidTime
	}
	entry.backfillOpen = true
	entry.backfillLimit = limit
	entry.backfillUntil = until
	return entry.window(surveyID), nil
}

// BackfillResponse registers one late response with its original submit time.
func (l *SurveyBackfillWindowLedger) BackfillResponse(surveyID, responseID, operatorRole string, originalAt, at int64) (BackfillRecord, error) {
	if strings.TrimSpace(responseID) == "" {
		return BackfillRecord{}, ErrInvalidResponse
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return BackfillRecord{}, ErrSurveyNotFound
	}
	// Idempotent: a response already registered as a backfill returns the
	// first record without consuming quota again.
	if index, exists := entry.backfillIndex[responseID]; exists {
		return entry.backfills[index], nil
	}
	if !entry.backfillOpen || at > entry.backfillUntil {
		return BackfillRecord{}, ErrBackfillWindowClosed
	}
	if operatorRole != RoleBackfillOperator && operatorRole != RoleBackfillSupervisor {
		return BackfillRecord{}, ErrInvalidRole
	}
	if originalAt <= 0 || originalAt > at {
		return BackfillRecord{}, ErrInvalidTime
	}
	if len(entry.backfills) >= entry.backfillLimit {
		application := BackfillApplication{
			SurveyID:            surveyID,
			ResponseID:          responseID,
			OperatorRole:        operatorRole,
			OriginalSubmittedAt: originalAt,
			RequestedAt:         at,
			Reason:              ErrBackfillLimitReached.Error(),
		}
		entry.rejected = append(entry.rejected, application)
		return BackfillRecord{}, ErrBackfillLimitReached
	}
	placement := PlacementCurrent
	version := 0
	if entry.state == SurveyFrozen {
		placement = PlacementNext
		version = entry.nextVersion
		entry.pendingCount++
	}
	record := BackfillRecord{
		SurveyID:            surveyID,
		ResponseID:          responseID,
		OperatorRole:        operatorRole,
		OriginalSubmittedAt: originalAt,
		RegisteredAt:        at,
		Backfill:            true,
		Placement:           placement,
		Version:             version,
	}
	entry.backfillIndex[responseID] = len(entry.backfills)
	entry.backfills = append(entry.backfills, record)
	return record, nil
}

// FreezeStats freezes the first statistics version at the given instant.
func (l *SurveyBackfillWindowLedger) FreezeStats(surveyID string, at int64) (StatsVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return StatsVersion{}, ErrSurveyNotFound
	}
	if entry.state != SurveyClosed || entry.frozenOnce {
		return StatsVersion{}, ErrWindowState
	}
	version := StatsVersion{
		SurveyID:      surveyID,
		Version:       1,
		FrozenAt:      at,
		Published:     false,
		ResponseCount: len(entry.responses),
		BackfillCount: len(entry.backfills),
	}
	entry.versions[1] = version
	entry.frozenOnce = true
	entry.state = SurveyFrozen
	entry.statsFrozenAt = at
	entry.nextVersion = 2
	return version, nil
}

// PublishStats publishes one frozen statistics version.
func (l *SurveyBackfillWindowLedger) PublishStats(surveyID string, version int) (StatsVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return StatsVersion{}, ErrSurveyNotFound
	}
	snapshot, ok := entry.versions[version]
	if !ok {
		return StatsVersion{}, ErrVersionNotFound
	}
	if snapshot.Published {
		return StatsVersion{}, ErrVersionImmutable
	}
	snapshot.Published = true
	entry.versions[version] = snapshot
	return snapshot, nil
}

// ListBackfills returns accepted late registrations in registration order.
func (l *SurveyBackfillWindowLedger) ListBackfills(surveyID string) []BackfillRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return []BackfillRecord{}
	}
	records := make([]BackfillRecord, len(entry.backfills))
	copy(records, entry.backfills)
	return records
}

// RejectedBackfills returns rejected late registrations for audit.
func (l *SurveyBackfillWindowLedger) RejectedBackfills(surveyID string) []BackfillApplication {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return []BackfillApplication{}
	}
	applications := make([]BackfillApplication, len(entry.rejected))
	copy(applications, entry.rejected)
	return applications
}

// GetWindow returns the current lifecycle view of one survey.
func (l *SurveyBackfillWindowLedger) GetWindow(surveyID string) (SurveyWindow, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return SurveyWindow{}, ErrSurveyNotFound
	}
	return entry.window(surveyID), nil
}

// ExplainPlacement reports which statistics version one response belongs to.
func (l *SurveyBackfillWindowLedger) ExplainPlacement(surveyID, responseID string) (Placement, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return Placement{}, ErrSurveyNotFound
	}
	if index, exists := entry.backfillIndex[responseID]; exists {
		record := entry.backfills[index]
		return Placement{
			SurveyID:   surveyID,
			ResponseID: responseID,
			Version:    record.Version,
			Next:       record.Placement == PlacementNext,
			Reason:     "backfill registered " + record.Placement + " stats version",
		}, nil
	}
	if _, exists := entry.responses[responseID]; exists {
		return Placement{
			SurveyID:   surveyID,
			ResponseID: responseID,
			Version:    0,
			Next:       false,
			Reason:     "normal response counted in the current frozen stats",
		}, nil
	}
	return Placement{}, ErrResponseNotFound
}

// StatsVersionOf returns one frozen statistics version.
func (l *SurveyBackfillWindowLedger) StatsVersionOf(surveyID string, version int) (StatsVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.surveys[surveyID]
	if !ok {
		return StatsVersion{}, ErrSurveyNotFound
	}
	snapshot, ok := entry.versions[version]
	if !ok {
		return StatsVersion{}, ErrVersionNotFound
	}
	return snapshot, nil
}

// window builds a detached lifecycle view of the survey entry.
func (e *surveyEntry) window(surveyID string) SurveyWindow {
	frozenVersion := 0
	publishedVersion := 0
	for version, snapshot := range e.versions {
		if version > frozenVersion {
			frozenVersion = version
		}
		if snapshot.Published && version > publishedVersion {
			publishedVersion = version
		}
	}
	return SurveyWindow{
		SurveyID:         surveyID,
		State:            e.state,
		IntakeClosedAt:   e.intakeClosedAt,
		StatsFrozenAt:    e.statsFrozenAt,
		BackfillOpen:     e.backfillOpen,
		BackfillUntil:    e.backfillUntil,
		BackfillLimit:    e.backfillLimit,
		BackfillUsed:     len(e.backfills),
		ResponseCount:    len(e.responses),
		FrozenVersion:    frozenVersion,
		PublishedVersion: publishedVersion,
		PendingVersion:   e.nextVersion,
		PendingBackfills: e.pendingCount,
	}
}
