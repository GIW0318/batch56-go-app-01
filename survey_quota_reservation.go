package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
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
	mu                 sync.RWMutex
	ttlSeconds         int64
	quotas             map[string]*quotaRecord
	reservations       map[string]*Reservation
	reservationOrder   []string
	nextReservationSeq int64
}

type quotaRecord struct {
	quotaID       string
	totalLimit    int
	totalUsed     int
	totalReserved int
	groups        map[string]*groupRecord
	waitlist      []WaitEntry
	nextWaitSeq   int64
}

type groupRecord struct {
	limit    int
	used     int
	reserved int
}

type reservationBookSnapshot struct {
	TTLSeconds         int64           `json:"ttl_seconds"`
	Quotas             []quotaSnapshot `json:"quotas"`
	ReservationOrder   []string        `json:"reservation_order"`
	Reservations       []Reservation   `json:"reservations"`
	NextReservationSeq int64           `json:"next_reservation_seq"`
}

type quotaSnapshot struct {
	QuotaID       string          `json:"quota_id"`
	TotalLimit    int             `json:"total_limit"`
	TotalUsed     int             `json:"total_used"`
	TotalReserved int             `json:"total_reserved"`
	Groups        []groupSnapshot `json:"groups"`
	Waitlist      []WaitEntry     `json:"waitlist"`
	NextWaitSeq   int64           `json:"next_wait_seq"`
}

type groupSnapshot struct {
	Group    string `json:"group"`
	Limit    int    `json:"limit"`
	Used     int    `json:"used"`
	Reserved int    `json:"reserved"`
}

// NewSurveyQuotaReservationBook creates a book whose reservations stay valid
// for ttlSeconds after they are taken.
func NewSurveyQuotaReservationBook(ttlSeconds int64) *SurveyQuotaReservationBook {
	return &SurveyQuotaReservationBook{
		ttlSeconds:   ttlSeconds,
		quotas:       make(map[string]*quotaRecord),
		reservations: make(map[string]*Reservation),
	}
}

// OpenQuota creates one survey quota with a positive total limit.
func (b *SurveyQuotaReservationBook) OpenQuota(quotaID string, totalLimit int) (QuotaState, error) {
	if quotaID == "" {
		return QuotaState{}, ErrInvalidQuota
	}
	if totalLimit <= 0 {
		return QuotaState{}, ErrInvalidLimit
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if _, exists := b.quotas[quotaID]; exists {
		return QuotaState{}, ErrQuotaExists
	}
	b.quotas[quotaID] = &quotaRecord{
		quotaID:    quotaID,
		totalLimit: totalLimit,
		groups:     make(map[string]*groupRecord),
	}
	return b.quotaStateLocked(b.quotas[quotaID]), nil
}

// SetGroupLimit sets the limit of one group inside an opened quota.
func (b *SurveyQuotaReservationBook) SetGroupLimit(quotaID, group string, limit int) error {
	if limit <= 0 {
		return ErrInvalidLimit
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	quota, exists := b.quotas[quotaID]
	if !exists {
		return ErrQuotaNotFound
	}
	groupState := quota.groups[group]
	if groupState == nil {
		groupState = &groupRecord{}
		quota.groups[group] = groupState
	}
	groupState.limit = limit
	return nil
}

// SubmitResponse validates both quota layers and occupies one position.
func (b *SurveyQuotaReservationBook) SubmitResponse(quotaID, respondentID, group string, at int64) (QuotaDecision, error) {
	if respondentID == "" {
		return QuotaDecision{}, ErrInvalidRespondent
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	reservation, err := b.reserveLocked(quotaID, respondentID, group, at)
	if err != nil {
		var layerErr *QuotaLayerError
		if errors.As(err, &layerErr) {
			return QuotaDecision{Admitted: false, Layer: layerErr.Layer}, nil
		}
		return QuotaDecision{}, err
	}
	return QuotaDecision{Admitted: true, Reservation: reservation}, nil
}

// ReserveQuota occupies one anonymous position under the same two layers.
func (b *SurveyQuotaReservationBook) ReserveQuota(quotaID, group string, at int64) (Reservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.reserveLocked(quotaID, "", group, at)
}

// CompleteResponse turns a reserved position into a used one.
func (b *SurveyQuotaReservationBook) CompleteResponse(reservationID string, at int64) (Reservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	reservation, exists := b.reservations[reservationID]
	if !exists {
		return Reservation{}, ErrReservationNotFound
	}
	if reservation.State != ReservationReserved {
		return Reservation{}, ErrReservationState
	}

	quota := b.quotas[reservation.QuotaID]
	group := quota.groups[reservation.Group]
	reservation.State = ReservationUsed
	quota.totalReserved--
	quota.totalUsed++
	if group != nil {
		group.reserved--
		group.used++
	}
	return *reservation, nil
}

// ReleaseReservation returns a reserved position and promotes the waitlist
// head when one is waiting.
func (b *SurveyQuotaReservationBook) ReleaseReservation(reservationID string, at int64) (ReleaseOutcome, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	reservation, exists := b.reservations[reservationID]
	if !exists {
		return ReleaseOutcome{}, ErrReservationNotFound
	}
	if reservation.State == ReservationUsed {
		return ReleaseOutcome{}, ErrReservationState
	}
	if reservation.State == ReservationReleased {
		return ReleaseOutcome{Released: false, Reservation: *reservation}, nil
	}

	quota := b.quotas[reservation.QuotaID]
	b.releaseLocked(quota, reservation)
	promoted := b.promoteHeadLocked(quota, at)
	return ReleaseOutcome{
		Released:    true,
		Promoted:    promoted,
		Reservation: *reservation,
	}, nil
}

// JoinWaitlist appends a respondent to the waitlist of one quota.
func (b *SurveyQuotaReservationBook) JoinWaitlist(quotaID, respondentID, group string, at int64) (WaitEntry, error) {
	if respondentID == "" {
		return WaitEntry{}, ErrInvalidRespondent
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	quota, exists := b.quotas[quotaID]
	if !exists {
		return WaitEntry{}, ErrQuotaNotFound
	}

	for _, candidate := range b.quotas {
		if candidate.quotaID == quotaID {
			continue
		}
		for _, entry := range candidate.waitlist {
			if entry.RespondentID == respondentID && entry.State == WaitQueued {
				return WaitEntry{}, ErrWaitlistHeld
			}
		}
	}
	for _, entry := range quota.waitlist {
		if entry.RespondentID == respondentID {
			return entry, nil
		}
	}

	quota.nextWaitSeq++
	entry := WaitEntry{
		QuotaID:      quotaID,
		RespondentID: respondentID,
		Group:        group,
		Seq:          quota.nextWaitSeq,
		State:        WaitQueued,
		JoinedAt:     at,
	}
	quota.waitlist = append(quota.waitlist, entry)
	return entry, nil
}

// ExpireReservations releases every reservation whose validity elapsed.
func (b *SurveyQuotaReservationBook) ExpireReservations(now int64) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	expired := 0
	for _, reservationID := range b.reservationOrder {
		reservation, exists := b.reservations[reservationID]
		if !exists || reservation.State != ReservationReserved || now < reservation.ExpiresAt {
			continue
		}
		quota := b.quotas[reservation.QuotaID]
		b.releaseLocked(quota, reservation)
		expired++
		b.promoteHeadLocked(quota, now)
	}
	return expired, nil
}

// GetQuotaState returns the accounting view of one quota.
func (b *SurveyQuotaReservationBook) GetQuotaState(quotaID string) (QuotaState, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	quota, exists := b.quotas[quotaID]
	if !exists {
		return QuotaState{}, ErrQuotaNotFound
	}
	return b.quotaStateLocked(quota), nil
}

// GetGroupState returns the accounting view of one quota group.
func (b *SurveyQuotaReservationBook) GetGroupState(quotaID, group string) (GroupState, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	quota, exists := b.quotas[quotaID]
	if !exists {
		return GroupState{}, ErrQuotaNotFound
	}
	return b.groupStateLocked(quota, group), nil
}

// ExplainReject reports which layer would stop the next submission.
func (b *SurveyQuotaReservationBook) ExplainReject(quotaID, group string) (RejectInfo, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	quota, exists := b.quotas[quotaID]
	if !exists {
		return RejectInfo{}, ErrQuotaNotFound
	}

	info := RejectInfo{
		Group:          group,
		TotalRemaining: quotaRemainingLocked(quota),
		GroupRemaining: b.groupRemainingLocked(quota, group),
	}
	if info.TotalRemaining <= 0 {
		info.Layer = LayerTotal
		return info, nil
	}
	if groupState := quota.groups[group]; groupState != nil && groupState.limit > 0 &&
		groupState.limit-groupState.used-groupState.reserved <= 0 {
		info.Layer = LayerGroup
	}
	return info, nil
}

// ListReservations lists the occupied and used positions of one quota.
func (b *SurveyQuotaReservationBook) ListReservations(quotaID string) []Reservation {
	b.mu.RLock()
	defer b.mu.RUnlock()

	var result []Reservation
	for _, reservationID := range b.reservationOrder {
		reservation, exists := b.reservations[reservationID]
		if !exists || reservation.QuotaID != quotaID {
			continue
		}
		if reservation.State != ReservationReserved && reservation.State != ReservationUsed {
			continue
		}
		result = append(result, *reservation)
	}
	return result
}

// ListWaitlist lists the waitlist of one quota in arrival order.
func (b *SurveyQuotaReservationBook) ListWaitlist(quotaID string) []WaitEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()

	quota, exists := b.quotas[quotaID]
	if !exists {
		return nil
	}
	var result []WaitEntry
	for _, entry := range quota.waitlist {
		if entry.State == WaitQueued {
			result = append(result, entry)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Seq < result[j].Seq
	})
	return result
}

// Snapshot serializes every quota, reservation and waitlist entry.
func (b *SurveyQuotaReservationBook) Snapshot() ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	snapshot := reservationBookSnapshot{
		TTLSeconds:         b.ttlSeconds,
		ReservationOrder:   append([]string(nil), b.reservationOrder...),
		NextReservationSeq: b.nextReservationSeq,
	}
	quotaIDs := make([]string, 0, len(b.quotas))
	for quotaID := range b.quotas {
		quotaIDs = append(quotaIDs, quotaID)
	}
	sort.Strings(quotaIDs)
	for _, quotaID := range quotaIDs {
		quota := b.quotas[quotaID]
		entry := quotaSnapshot{
			QuotaID:       quota.quotaID,
			TotalLimit:    quota.totalLimit,
			TotalUsed:     quota.totalUsed,
			TotalReserved: quota.totalReserved,
			Waitlist:      append([]WaitEntry(nil), quota.waitlist...),
			NextWaitSeq:   quota.nextWaitSeq,
		}
		groupNames := make([]string, 0, len(quota.groups))
		for group := range quota.groups {
			groupNames = append(groupNames, group)
		}
		sort.Strings(groupNames)
		for _, group := range groupNames {
			groupState := quota.groups[group]
			entry.Groups = append(entry.Groups, groupSnapshot{
				Group:    group,
				Limit:    groupState.limit,
				Used:     groupState.used,
				Reserved: groupState.reserved,
			})
		}
		snapshot.Quotas = append(snapshot.Quotas, entry)
	}
	for _, reservationID := range b.reservationOrder {
		if reservation, exists := b.reservations[reservationID]; exists {
			snapshot.Reservations = append(snapshot.Reservations, *reservation)
		}
	}
	return json.Marshal(snapshot)
}

// Restore loads quotas, reservations and waitlists from a snapshot.
func (b *SurveyQuotaReservationBook) Restore(data []byte) error {
	var snapshot reservationBookSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("restore survey quota snapshot: %w", err)
	}

	quotas := make(map[string]*quotaRecord, len(snapshot.Quotas))
	for _, savedQuota := range snapshot.Quotas {
		if savedQuota.QuotaID == "" {
			return ErrInvalidQuota
		}
		if savedQuota.TotalLimit <= 0 {
			return ErrInvalidLimit
		}
		if _, exists := quotas[savedQuota.QuotaID]; exists {
			return ErrQuotaExists
		}
		quota := &quotaRecord{
			quotaID:       savedQuota.QuotaID,
			totalLimit:    savedQuota.TotalLimit,
			totalUsed:     savedQuota.TotalUsed,
			totalReserved: savedQuota.TotalReserved,
			groups:        make(map[string]*groupRecord),
			waitlist:      append([]WaitEntry(nil), savedQuota.Waitlist...),
			nextWaitSeq:   savedQuota.NextWaitSeq,
		}
		for _, savedGroup := range savedQuota.Groups {
			quota.groups[savedGroup.Group] = &groupRecord{
				limit:    savedGroup.Limit,
				used:     savedGroup.Used,
				reserved: savedGroup.Reserved,
			}
		}
		for _, entry := range quota.waitlist {
			if entry.Seq > quota.nextWaitSeq {
				quota.nextWaitSeq = entry.Seq
			}
		}
		sort.Slice(quota.waitlist, func(i, j int) bool {
			return quota.waitlist[i].Seq < quota.waitlist[j].Seq
		})
		quotas[savedQuota.QuotaID] = quota
	}

	reservations := make(map[string]*Reservation, len(snapshot.Reservations))
	for i := range snapshot.Reservations {
		reservation := snapshot.Reservations[i]
		if reservation.ID == "" {
			return ErrReservationNotFound
		}
		if _, exists := reservations[reservation.ID]; exists {
			return fmt.Errorf("restore survey quota snapshot: duplicate reservation %q", reservation.ID)
		}
		if _, exists := quotas[reservation.QuotaID]; !exists {
			return ErrQuotaNotFound
		}
		value := reservation
		reservations[reservation.ID] = &value
	}

	order := append([]string(nil), snapshot.ReservationOrder...)
	ordered := make(map[string]bool, len(order))
	for _, reservationID := range order {
		if _, exists := reservations[reservationID]; !exists {
			return ErrReservationNotFound
		}
		ordered[reservationID] = true
	}
	if len(order) != len(reservations) {
		for i := range snapshot.Reservations {
			entry := snapshot.Reservations[i]
			if !ordered[entry.ID] {
				order = append(order, entry.ID)
				ordered[entry.ID] = true
			}
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.ttlSeconds = snapshot.TTLSeconds
	b.quotas = quotas
	b.reservations = reservations
	b.reservationOrder = order
	b.nextReservationSeq = snapshot.NextReservationSeq
	return nil
}

func (b *SurveyQuotaReservationBook) reserveLocked(quotaID, respondentID, group string, at int64) (Reservation, error) {
	quota, exists := b.quotas[quotaID]
	if !exists {
		return Reservation{}, ErrQuotaNotFound
	}
	if quotaRemainingLocked(quota) <= 0 {
		return Reservation{}, &QuotaLayerError{QuotaID: quotaID, Layer: LayerTotal}
	}

	groupState := quota.groups[group]
	if groupState == nil {
		groupState = &groupRecord{}
		quota.groups[group] = groupState
	}
	if groupState.limit > 0 && groupState.limit-groupState.used-groupState.reserved <= 0 {
		return Reservation{}, &QuotaLayerError{QuotaID: quotaID, Layer: LayerGroup}
	}

	b.nextReservationSeq++
	reservation := Reservation{
		ID:           fmt.Sprintf("reservation-%d", b.nextReservationSeq),
		QuotaID:      quotaID,
		RespondentID: respondentID,
		Group:        group,
		State:        ReservationReserved,
		CreatedAt:    at,
		ExpiresAt:    at + b.ttlSeconds,
	}
	quota.totalReserved++
	groupState.reserved++

	value := reservation
	b.reservations[reservation.ID] = &value
	b.reservationOrder = append(b.reservationOrder, reservation.ID)
	return reservation, nil
}

func (b *SurveyQuotaReservationBook) releaseLocked(quota *quotaRecord, reservation *Reservation) {
	reservation.State = ReservationReleased
	quota.totalReserved--
	if group := quota.groups[reservation.Group]; group != nil {
		group.reserved--
	}
}

func (b *SurveyQuotaReservationBook) promoteHeadLocked(quota *quotaRecord, at int64) WaitEntry {
	index := -1
	for i := range quota.waitlist {
		if quota.waitlist[i].State == WaitQueued {
			index = i
			break
		}
	}
	if index < 0 {
		return WaitEntry{}
	}

	head := quota.waitlist[index]
	if quotaRemainingLocked(quota) <= 0 {
		return WaitEntry{}
	}
	groupState := quota.groups[head.Group]
	if groupState != nil && groupState.limit > 0 &&
		groupState.limit-groupState.used-groupState.reserved <= 0 {
		return WaitEntry{}
	}
	if groupState == nil {
		groupState = &groupRecord{}
		quota.groups[head.Group] = groupState
	}

	b.nextReservationSeq++
	reservation := Reservation{
		ID:           fmt.Sprintf("reservation-%d", b.nextReservationSeq),
		QuotaID:      quota.quotaID,
		RespondentID: head.RespondentID,
		Group:        head.Group,
		State:        ReservationReserved,
		CreatedAt:    at,
		ExpiresAt:    at + b.ttlSeconds,
	}
	quota.totalReserved++
	groupState.reserved++
	value := reservation
	b.reservations[reservation.ID] = &value
	b.reservationOrder = append(b.reservationOrder, reservation.ID)

	quota.waitlist[index].State = WaitPromoted
	head.State = WaitPromoted
	return head
}

func quotaRemainingLocked(quota *quotaRecord) int {
	remaining := quota.totalLimit - quota.totalUsed - quota.totalReserved
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (b *SurveyQuotaReservationBook) quotaStateLocked(quota *quotaRecord) QuotaState {
	waitlistCount := 0
	for _, entry := range quota.waitlist {
		if entry.State == WaitQueued {
			waitlistCount++
		}
	}
	return QuotaState{
		QuotaID:        quota.quotaID,
		TotalLimit:     quota.totalLimit,
		TotalUsed:      quota.totalUsed,
		TotalReserved:  quota.totalReserved,
		TotalRemaining: quotaRemainingLocked(quota),
		WaitlistCount:  waitlistCount,
	}
}

func (b *SurveyQuotaReservationBook) groupStateLocked(quota *quotaRecord, group string) GroupState {
	state := GroupState{
		QuotaID:   quota.quotaID,
		Group:     group,
		Remaining: b.groupRemainingLocked(quota, group),
	}
	if groupState := quota.groups[group]; groupState != nil {
		state.Limit = groupState.limit
		state.Used = groupState.used
		state.Reserved = groupState.reserved
	}
	return state
}

func (b *SurveyQuotaReservationBook) groupRemainingLocked(quota *quotaRecord, group string) int {
	groupState := quota.groups[group]
	if groupState == nil || groupState.limit == 0 {
		return quotaRemainingLocked(quota)
	}
	remaining := groupState.limit - groupState.used - groupState.reserved
	if remaining < 0 {
		return 0
	}
	return remaining
}
