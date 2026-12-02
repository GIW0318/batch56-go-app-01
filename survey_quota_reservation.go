package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrQuotaExists         = errors.New("quota already exists")
	ErrQuotaNotFound       = errors.New("quota not found")
	ErrInvalidQuota        = errors.New("invalid quota id")
	ErrInvalidLimit        = errors.New("limit must be positive")
	ErrInvalidRespondent   = errors.New("invalid respondent id")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrReservationState    = errors.New("reservation is not in the required state")
	ErrQuotaLayerFull      = errors.New("quota layer is full")
	ErrWaitlistHeld        = errors.New("respondent already holds a waitlist position")
)

// Reservation states.
const (
	ReservationReserved = "reserved"
	ReservationUsed     = "used"
	ReservationReleased = "released"
)

// Waitlist entry states.
const (
	WaitQueued   = "queued"
	WaitPromoted = "promoted"
	WaitExpired  = "expired"
)

// Quota layer names reported on a rejection.
const (
	LayerTotal = "total"
	LayerGroup = "group"
)

// QuotaLayerError reports which of the two quota layers rejected an
// admission. It matches ErrQuotaLayerFull with errors.Is.
type QuotaLayerError struct {
	QuotaID string
	Layer   string
}

func (e *QuotaLayerError) Error() string {
	return "quota layer full: " + e.Layer
}

func (e *QuotaLayerError) Is(target error) bool {
	return target == ErrQuotaLayerFull
}

// QuotaState is the accounting view of one survey quota.
type QuotaState struct {
	QuotaID        string
	TotalLimit     int
	TotalUsed      int
	TotalReserved  int
	TotalRemaining int
	WaitlistCount  int
}

// GroupState is the accounting view of one quota group.
type GroupState struct {
	QuotaID   string
	Group     string
	Limit     int
	Used      int
	Reserved  int
	Remaining int
}

// Reservation is one occupied quota position.
type Reservation struct {
	ID           string
	QuotaID      string
	RespondentID string
	Group        string
	State        string
	CreatedAt    int64
	ExpiresAt    int64
}

// WaitEntry is one waitlist position of a respondent.
type WaitEntry struct {
	QuotaID      string
	RespondentID string
	Group        string
	Seq          int64
	State        string
	JoinedAt     int64
}

// QuotaDecision is the business answer to one submission attempt.
type QuotaDecision struct {
	Admitted    bool
	Layer       string
	Reservation Reservation
	WaitlistSeq int64
}

// RejectInfo explains which layer would stop the next submission.
type RejectInfo struct {
	Layer          string
	Group          string
	TotalRemaining int
	GroupRemaining int
}

// ReleaseOutcome reports one release and the waitlist promotion it caused.
type ReleaseOutcome struct {
	Released    bool
	Promoted    WaitEntry
	Reservation Reservation
}

// SurveyQuotaReservationBook keeps total quotas, group quotas, reservations
// and waitlist positions for surveys.
type SurveyQuotaReservationBook struct {
}

// NewSurveyQuotaReservationBook creates a book whose reservations stay valid
// for ttlSeconds after they are taken.
func NewSurveyQuotaReservationBook(ttlSeconds int64) *SurveyQuotaReservationBook {
	return &SurveyQuotaReservationBook{}
}

// OpenQuota creates one survey quota with a positive total limit.
func (b *SurveyQuotaReservationBook) OpenQuota(quotaID string, totalLimit int) (QuotaState, error) {
	return QuotaState{}, errNotImplemented
}

// SetGroupLimit sets the limit of one group inside an opened quota.
func (b *SurveyQuotaReservationBook) SetGroupLimit(quotaID, group string, limit int) error {
	return errNotImplemented
}

// SubmitResponse validates both quota layers and occupies one position.
func (b *SurveyQuotaReservationBook) SubmitResponse(quotaID, respondentID, group string, at int64) (QuotaDecision, error) {
	return QuotaDecision{}, errNotImplemented
}

// ReserveQuota occupies one anonymous position under the same two layers.
func (b *SurveyQuotaReservationBook) ReserveQuota(quotaID, group string, at int64) (Reservation, error) {
	return Reservation{}, errNotImplemented
}

// CompleteResponse turns a reserved position into a used one.
func (b *SurveyQuotaReservationBook) CompleteResponse(reservationID string, at int64) (Reservation, error) {
	return Reservation{}, errNotImplemented
}

// ReleaseReservation returns a reserved position and promotes the waitlist
// head when one is waiting.
func (b *SurveyQuotaReservationBook) ReleaseReservation(reservationID string, at int64) (ReleaseOutcome, error) {
	return ReleaseOutcome{}, errNotImplemented
}

// JoinWaitlist appends a respondent to the waitlist of one quota.
func (b *SurveyQuotaReservationBook) JoinWaitlist(quotaID, respondentID, group string, at int64) (WaitEntry, error) {
	return WaitEntry{}, errNotImplemented
}

// ExpireReservations releases every reservation whose validity elapsed.
func (b *SurveyQuotaReservationBook) ExpireReservations(now int64) (int, error) {
	return 0, errNotImplemented
}

// GetQuotaState returns the accounting view of one quota.
func (b *SurveyQuotaReservationBook) GetQuotaState(quotaID string) (QuotaState, error) {
	return QuotaState{}, errNotImplemented
}

// GetGroupState returns the accounting view of one quota group.
func (b *SurveyQuotaReservationBook) GetGroupState(quotaID, group string) (GroupState, error) {
	return GroupState{}, errNotImplemented
}

// ExplainReject reports which layer would stop the next submission.
func (b *SurveyQuotaReservationBook) ExplainReject(quotaID, group string) (RejectInfo, error) {
	return RejectInfo{}, errNotImplemented
}

// ListReservations lists the occupied and used positions of one quota.
func (b *SurveyQuotaReservationBook) ListReservations(quotaID string) []Reservation {
	return nil
}

// ListWaitlist lists the waitlist of one quota in arrival order.
func (b *SurveyQuotaReservationBook) ListWaitlist(quotaID string) []WaitEntry {
	return nil
}

// Snapshot serializes every quota, reservation and waitlist entry.
func (b *SurveyQuotaReservationBook) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads quotas, reservations and waitlists from a snapshot.
func (b *SurveyQuotaReservationBook) Restore(data []byte) error {
	return errNotImplemented
}
