package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// SurveyBackfillWindowLedger owns survey windows, late registrations and
// frozen statistics versions.
type SurveyBackfillWindowLedger struct {
}

// NewSurveyBackfillWindowLedger builds an empty survey ledger.
func NewSurveyBackfillWindowLedger() *SurveyBackfillWindowLedger {
	return &SurveyBackfillWindowLedger{}
}

// OpenSurvey registers a survey that is still accepting responses.
func (l *SurveyBackfillWindowLedger) OpenSurvey(surveyID string) (SurveyWindow, error) {
	return SurveyWindow{}, errNotImplemented
}

// SubmitResponse records one normal response while intake is open.
func (l *SurveyBackfillWindowLedger) SubmitResponse(surveyID, responseID string, at int64) (Response, error) {
	return Response{}, errNotImplemented
}

// CloseIntake stops accepting responses at the given instant.
func (l *SurveyBackfillWindowLedger) CloseIntake(surveyID string, at int64) (SurveyWindow, error) {
	return SurveyWindow{}, errNotImplemented
}

// OpenBackfill opens the late registration window after intake is closed.
func (l *SurveyBackfillWindowLedger) OpenBackfill(surveyID string, limit int, until int64) (SurveyWindow, error) {
	return SurveyWindow{}, errNotImplemented
}

// BackfillResponse registers one late response with its original submit time.
func (l *SurveyBackfillWindowLedger) BackfillResponse(surveyID, responseID, operatorRole string, originalAt, at int64) (BackfillRecord, error) {
	return BackfillRecord{}, errNotImplemented
}

// FreezeStats freezes the first statistics version at the given instant.
func (l *SurveyBackfillWindowLedger) FreezeStats(surveyID string, at int64) (StatsVersion, error) {
	return StatsVersion{}, errNotImplemented
}

// PublishStats publishes one frozen statistics version.
func (l *SurveyBackfillWindowLedger) PublishStats(surveyID string, version int) (StatsVersion, error) {
	return StatsVersion{}, errNotImplemented
}

// ListBackfills returns accepted late registrations in registration order.
func (l *SurveyBackfillWindowLedger) ListBackfills(surveyID string) []BackfillRecord {
	return nil
}

// RejectedBackfills returns rejected late registrations for audit.
func (l *SurveyBackfillWindowLedger) RejectedBackfills(surveyID string) []BackfillApplication {
	return nil
}

// GetWindow returns the current lifecycle view of one survey.
func (l *SurveyBackfillWindowLedger) GetWindow(surveyID string) (SurveyWindow, error) {
	return SurveyWindow{}, errNotImplemented
}

// ExplainPlacement reports which statistics version one response belongs to.
func (l *SurveyBackfillWindowLedger) ExplainPlacement(surveyID, responseID string) (Placement, error) {
	return Placement{}, errNotImplemented
}

// StatsVersionOf returns one frozen statistics version.
func (l *SurveyBackfillWindowLedger) StatsVersionOf(surveyID string, version int) (StatsVersion, error) {
	return StatsVersion{}, errNotImplemented
}
