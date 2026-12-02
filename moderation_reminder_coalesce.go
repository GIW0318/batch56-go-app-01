// Package task holds the moderation reminder coalescer.
package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Sentinel errors returned by the reminder coalescer.
var (
	ErrInvalidArgument    = errors.New("moderation: invalid argument")
	ErrCaseNotFound       = errors.New("moderation: case not found")
	ErrCaseExists         = errors.New("moderation: case already registered")
	ErrCaseHandled        = errors.New("moderation: case already handled")
	ErrReminderNotFound   = errors.New("moderation: reminder not found")
	ErrReminderDispatched = errors.New("moderation: reminder already dispatched")
	ErrReminderWithdrawn  = errors.New("moderation: reminder already withdrawn")
	ErrRosterUnset        = errors.New("moderation: duty roster not set")
	ErrInvalidSnapshot    = errors.New("moderation: invalid snapshot")
)

// Case statuses.
const (
	CaseOpen    = "open"
	CaseHandled = "handled"
)

// Reminder statuses.
//
// ReminderNotTriggered is the implicit state of a case whose thresholds have
// never crossed: no Reminder record exists until the first generation. The
// generated-but-not-delivered state keeps the historical wire value
// ReminderPending ("pending"), which is the "已生成" state of the handover
// spec.
const (
	ReminderNotTriggered = "not-triggered"
	ReminderPending      = "pending"
	ReminderDispatched   = "dispatched"
	ReminderWithdrawn    = "withdrawn"
)

// Withdraw reasons.
const (
	// ReasonCaseHandled is registered when handling a case auto-withdraws a
	// reminder that had not been dispatched yet.
	ReasonCaseHandled = "case-handled"
)

const snapshotVersion = 1

// Reminder is the single coalesced reminder of one case. Every case has at
// most one Reminder; each crossed threshold is merged into its Thresholds
// exactly once.
type Reminder struct {
	CaseID        string
	Thresholds    []int
	RosterID      string
	RosterMembers []string
	State         string
	Reason        string
	GeneratedAt   int64
	DispatchedAt  int64
}

// CaseView is the duty view of one case.
type CaseView struct {
	CaseID         string
	Status         string
	Thresholds     []int
	ReminderStatus string
	RosterID       string
	RosterMembers  []string
}

// Roster is a duty roster snapshot.
type Roster struct {
	ID      string
	Members []string
}

// WithdrawResult reports what handling a case did to its reminder.
type WithdrawResult struct {
	CaseID    string
	Withdrawn bool
	Reason    string
	Reminder  Reminder
}

// ModerationReminderCoalesce keeps cases, thresholds and reminders. All
// exported operations are serialized by mu; the reminder roster is a snapshot
// taken at first generation and never changes afterwards.
type ModerationReminderCoalesce struct {
	mu        sync.Mutex
	roster    Roster
	hasRoster bool
	cases     map[string]*caseState
}

type caseState struct {
	id         string
	thresholds []int
	handled    bool
	handledAt  int64
	reminder   *reminderState
}

// reminderState is the coalesced reminder record plus the set of threshold
// values already merged into it. The set is the case+threshold uniqueness
// bookkeeping.
type reminderState struct {
	rem     Reminder
	crossed map[int]struct{}
}

// NewModerationReminderCoalesce returns an empty reminder coalescer.
func NewModerationReminderCoalesce() *ModerationReminderCoalesce {
	return &ModerationReminderCoalesce{cases: make(map[string]*caseState)}
}

func invalidArgument(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidArgument, fmt.Sprintf(format, args...))
}

func validateID(id, label string) error {
	if id == "" {
		return invalidArgument("%s must be non-empty", label)
	}
	return nil
}

// validateThresholds validates the threshold contract and returns a defensive
// copy: at least one value, every value positive, strictly ascending and thus
// unique.
func validateThresholds(thresholds []int) ([]int, error) {
	if len(thresholds) == 0 {
		return nil, invalidArgument("thresholds must contain at least one value")
	}
	copied := make([]int, len(thresholds))
	previous := 0
	for index, threshold := range thresholds {
		if threshold <= 0 {
			return nil, invalidArgument("threshold %d must be positive", threshold)
		}
		if index > 0 && threshold <= previous {
			return nil, invalidArgument("thresholds must be strictly ascending and unique: %v", thresholds)
		}
		previous = threshold
		copied[index] = threshold
	}
	return copied, nil
}

// validateRoster validates the roster contract and returns a defensive copy
// with membership uniqueness checked.
func validateRoster(rosterID string, members []string) (Roster, error) {
	if rosterID == "" {
		return Roster{}, invalidArgument("roster id must be non-empty")
	}
	if len(members) == 0 {
		return Roster{}, invalidArgument("roster members must be non-empty")
	}
	copied := make([]string, len(members))
	seen := make(map[string]struct{}, len(members))
	for index, member := range members {
		if member == "" {
			return Roster{}, invalidArgument("roster member at index %d must be non-empty", index)
		}
		if _, duplicate := seen[member]; duplicate {
			return Roster{}, invalidArgument("roster member %q is duplicated", member)
		}
		seen[member] = struct{}{}
		copied[index] = member
	}
	return Roster{ID: rosterID, Members: copied}, nil
}

// view returns a copy of the reminder with independent slice backing arrays so
// callers can never mutate the stored record or observe a half-built list.
func (r *reminderState) view() Reminder {
	view := r.rem
	view.Thresholds = append([]int(nil), r.rem.Thresholds...)
	view.RosterMembers = append([]string(nil), r.rem.RosterMembers...)
	return view
}

func sortedThresholdSet(set map[int]struct{}) []int {
	thresholds := make([]int, 0, len(set))
	for threshold := range set {
		thresholds = append(thresholds, threshold)
	}
	sort.Ints(thresholds)
	return thresholds
}

// SetRoster installs the current duty roster. A later call never rewrites the
// roster snapshot already pinned to an existing reminder.
func (m *ModerationReminderCoalesce) SetRoster(rosterID string, members []string) error {
	roster, err := validateRoster(rosterID, members)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roster = roster
	m.hasRoster = true
	return nil
}

// RosterSnapshot returns a defensive copy of the current duty roster.
func (m *ModerationReminderCoalesce) RosterSnapshot() (Roster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasRoster {
		return Roster{}, ErrRosterUnset
	}
	return Roster{
		ID:      m.roster.ID,
		Members: append([]string(nil), m.roster.Members...),
	}, nil
}

// RegisterCase registers a case with its ordered reminder thresholds.
func (m *ModerationReminderCoalesce) RegisterCase(caseID string, thresholds []int) error {
	if err := validateID(caseID, "case id"); err != nil {
		return err
	}
	normalized, err := validateThresholds(thresholds)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cases == nil {
		m.cases = make(map[string]*caseState)
	}
	if _, exists := m.cases[caseID]; exists {
		return fmt.Errorf("%w: %q", ErrCaseExists, caseID)
	}
	m.cases[caseID] = &caseState{id: caseID, thresholds: normalized}
	return nil
}

// AdjustThresholds replaces the thresholds used by future crossing checks.
// Existing reminders are left untouched: their threshold lists are never
// invalidated or shortened and history is not recomputed.
func (m *ModerationReminderCoalesce) AdjustThresholds(caseID string, thresholds []int) error {
	if err := validateID(caseID, "case id"); err != nil {
		return err
	}
	normalized, err := validateThresholds(thresholds)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	caseState, ok := m.cases[caseID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}
	caseState.thresholds = normalized
	return nil
}

// incorporateLocked merges one crossed threshold into the case's single
// reminder. The first incorporation creates the reminder and pins the current
// roster as its delivery snapshot. Already-merged thresholds are no-ops and a
// withdrawn reminder is frozen and never resurrected. The caller holds mu.
func (m *ModerationReminderCoalesce) incorporateLocked(caseState *caseState, threshold int, now int64) (*reminderState, error) {
	if caseState.reminder == nil {
		if !m.hasRoster {
			return nil, ErrRosterUnset
		}
		reminder := &reminderState{
			rem: Reminder{
				CaseID:        caseState.id,
				Thresholds:    []int{threshold},
				RosterID:      m.roster.ID,
				RosterMembers: append([]string(nil), m.roster.Members...),
				State:         ReminderPending,
				GeneratedAt:   now,
			},
			crossed: map[int]struct{}{threshold: {}},
		}
		caseState.reminder = reminder
		return reminder, nil
	}

	reminder := caseState.reminder
	if reminder.rem.State == ReminderWithdrawn {
		return reminder, nil
	}
	if _, merged := reminder.crossed[threshold]; merged {
		return reminder, nil
	}
	reminder.crossed[threshold] = struct{}{}
	// Rebuild the public list from the unique set so it is always sorted and
	// contains exactly every threshold merged so far (append-only union).
	reminder.rem.Thresholds = sortedThresholdSet(reminder.crossed)
	return reminder, nil
}

// Tick evaluates the currently configured thresholds of a case at the given
// age in minutes and coalesces every newly crossed threshold into the one
// reminder of the case. It returns the current coalesced reminder (one entry
// when a reminder exists, an empty slice when nothing has crossed yet).
func (m *ModerationReminderCoalesce) Tick(caseID string, ageMinutes int, now int64) ([]Reminder, error) {
	if err := validateID(caseID, "case id"); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	caseState, ok := m.cases[caseID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}
	if caseState.handled {
		return nil, fmt.Errorf("%w: %q", ErrCaseHandled, caseID)
	}

	for _, threshold := range caseState.thresholds {
		if ageMinutes >= threshold {
			if _, err := m.incorporateLocked(caseState, threshold, now); err != nil {
				return nil, err
			}
		}
	}
	if caseState.reminder == nil {
		return []Reminder{}, nil
	}
	return []Reminder{caseState.reminder.view()}, nil
}

// GenerateReminder generates or coalesces the reminder for one explicit
// threshold. It is the single-threshold entry point used by Tick and by
// callers that feed crossings one threshold at a time.
func (m *ModerationReminderCoalesce) GenerateReminder(caseID string, threshold int, now int64) (Reminder, error) {
	if err := validateID(caseID, "case id"); err != nil {
		return Reminder{}, err
	}
	if threshold <= 0 {
		return Reminder{}, invalidArgument("threshold %d must be positive", threshold)
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	caseState, ok := m.cases[caseID]
	if !ok {
		return Reminder{}, fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}
	if caseState.handled {
		return Reminder{}, fmt.Errorf("%w: %q", ErrCaseHandled, caseID)
	}
	reminder, err := m.incorporateLocked(caseState, threshold, now)
	if err != nil {
		return Reminder{}, err
	}
	return reminder.view(), nil
}

// Coalesce returns the coalesced reminder of a case.
func (m *ModerationReminderCoalesce) Coalesce(caseID string) (Reminder, error) {
	return m.ReminderState(caseID)
}

// Withdraw withdraws the pending reminder of a case and records the reason.
// A withdrawn reminder cannot be dispatched; a dispatched reminder cannot be
// withdrawn.
func (m *ModerationReminderCoalesce) Withdraw(caseID, reason string) (Reminder, error) {
	if err := validateID(caseID, "case id"); err != nil {
		return Reminder{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	caseState, ok := m.cases[caseID]
	if !ok {
		return Reminder{}, fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}
	if caseState.reminder == nil {
		return Reminder{}, fmt.Errorf("%w: case %q has no reminder", ErrReminderNotFound, caseID)
	}

	reminder := caseState.reminder
	switch reminder.rem.State {
	case ReminderPending:
		reminder.rem.State = ReminderWithdrawn
		reminder.rem.Reason = reason
		return reminder.view(), nil
	case ReminderWithdrawn:
		return Reminder{}, fmt.Errorf("%w: %q", ErrReminderWithdrawn, caseID)
	case ReminderDispatched:
		return Reminder{}, fmt.Errorf("%w: %q", ErrReminderDispatched, caseID)
	default:
		return Reminder{}, fmt.Errorf("moderation: unknown reminder state %q", reminder.rem.State)
	}
}

// HandleCase marks a case handled. If its reminder is still pending, the
// reminder is auto-withdrawn with reason case-handled in the same critical
// section. A reminder already dispatched is left delivered: handling only
// records the case result and never recalls or re-notifies.
func (m *ModerationReminderCoalesce) HandleCase(caseID string, now int64) (WithdrawResult, error) {
	if err := validateID(caseID, "case id"); err != nil {
		return WithdrawResult{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	caseState, ok := m.cases[caseID]
	if !ok {
		return WithdrawResult{}, fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}
	if caseState.handled {
		return WithdrawResult{}, fmt.Errorf("%w: %q", ErrCaseHandled, caseID)
	}

	caseState.handled = true
	caseState.handledAt = now

	result := WithdrawResult{CaseID: caseID}
	if caseState.reminder != nil {
		if caseState.reminder.rem.State == ReminderPending {
			caseState.reminder.rem.State = ReminderWithdrawn
			caseState.reminder.rem.Reason = ReasonCaseHandled
			result.Withdrawn = true
			result.Reason = ReasonCaseHandled
		}
		result.Reminder = caseState.reminder.view()
	} else {
		result.Reminder = Reminder{CaseID: caseID}
	}
	return result, nil
}

// Dispatch delivers the pending reminder to its pinned roster snapshot.
// Delivery is one-shot: dispatching a dispatched reminder reports
// ErrReminderDispatched and dispatching a withdrawn one reports
// ErrReminderWithdrawn.
func (m *ModerationReminderCoalesce) Dispatch(caseID string, now int64) (Reminder, error) {
	if err := validateID(caseID, "case id"); err != nil {
		return Reminder{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	caseState, ok := m.cases[caseID]
	if !ok {
		return Reminder{}, fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}
	if caseState.reminder == nil {
		return Reminder{}, fmt.Errorf("%w: case %q has no reminder", ErrReminderNotFound, caseID)
	}

	reminder := caseState.reminder
	switch reminder.rem.State {
	case ReminderPending:
		reminder.rem.State = ReminderDispatched
		reminder.rem.DispatchedAt = now
		return reminder.view(), nil
	case ReminderDispatched:
		return Reminder{}, fmt.Errorf("%w: %q", ErrReminderDispatched, caseID)
	case ReminderWithdrawn:
		return Reminder{}, fmt.Errorf("%w: %q", ErrReminderWithdrawn, caseID)
	default:
		return Reminder{}, fmt.Errorf("moderation: unknown reminder state %q", reminder.rem.State)
	}
}

// ReminderState returns the reminder of a case, including its status, merged
// threshold list, pinned roster snapshot and withdrawal reason.
func (m *ModerationReminderCoalesce) ReminderState(caseID string) (Reminder, error) {
	if err := validateID(caseID, "case id"); err != nil {
		return Reminder{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	caseState, ok := m.cases[caseID]
	if !ok {
		return Reminder{}, fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}
	if caseState.reminder == nil {
		return Reminder{}, fmt.Errorf("%w: case %q has no reminder", ErrReminderNotFound, caseID)
	}
	return caseState.reminder.view(), nil
}

// CaseState returns the duty view of a case. The roster fields come from the
// same pinned reminder snapshot as ReminderState when a reminder exists, so
// both reads always report the identical roster.
func (m *ModerationReminderCoalesce) CaseState(caseID string) (CaseView, error) {
	if err := validateID(caseID, "case id"); err != nil {
		return CaseView{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	caseState, ok := m.cases[caseID]
	if !ok {
		return CaseView{}, fmt.Errorf("%w: %q", ErrCaseNotFound, caseID)
	}

	view := CaseView{
		CaseID:         caseState.id,
		Status:         CaseOpen,
		Thresholds:     append([]int(nil), caseState.thresholds...),
		ReminderStatus: ReminderNotTriggered,
	}
	if caseState.handled {
		view.Status = CaseHandled
	}
	switch {
	case caseState.reminder != nil:
		view.ReminderStatus = caseState.reminder.rem.State
		view.RosterID = caseState.reminder.rem.RosterID
		view.RosterMembers = append([]string(nil), caseState.reminder.rem.RosterMembers...)
	case m.hasRoster:
		view.RosterID = m.roster.ID
		view.RosterMembers = append([]string(nil), m.roster.Members...)
	}
	return view, nil
}

// snapshotFile is the versioned serialized representation of the coalescer.
type snapshotFile struct {
	Version   int                `json:"version"`
	HasRoster bool               `json:"has_roster"`
	Roster    rosterSnapshot     `json:"roster"`
	Cases     []caseSnapshotFile `json:"cases"`
}

type rosterSnapshot struct {
	ID      string   `json:"id"`
	Members []string `json:"members"`
}

type caseSnapshotFile struct {
	CaseID     string            `json:"case_id"`
	Thresholds []int             `json:"thresholds"`
	Handled    bool              `json:"handled"`
	HandledAt  int64             `json:"handled_at"`
	Reminder   *reminderSnapshot `json:"reminder,omitempty"`
}

type reminderSnapshot struct {
	CaseID        string   `json:"case_id"`
	Thresholds    []int    `json:"thresholds"`
	RosterID      string   `json:"roster_id"`
	RosterMembers []string `json:"roster_members"`
	State         string   `json:"state"`
	Reason        string   `json:"reason"`
	GeneratedAt   int64    `json:"generated_at"`
	DispatchedAt  int64    `json:"dispatched_at"`
}

// Snapshot serializes the complete coalescer state: roster, every case with
// its thresholds and handling result, and every reminder with its merged
// thresholds and pinned roster.
func (m *ModerationReminderCoalesce) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	file := snapshotFile{
		Version:   snapshotVersion,
		HasRoster: m.hasRoster,
		Roster: rosterSnapshot{
			ID:      m.roster.ID,
			Members: append([]string(nil), m.roster.Members...),
		},
		Cases: make([]caseSnapshotFile, 0, len(m.cases)),
	}
	for _, caseState := range m.cases {
		item := caseSnapshotFile{
			CaseID:     caseState.id,
			Thresholds: append([]int(nil), caseState.thresholds...),
			Handled:    caseState.handled,
			HandledAt:  caseState.handledAt,
		}
		if caseState.reminder != nil {
			reminder := caseState.reminder.rem
			item.Reminder = &reminderSnapshot{
				CaseID:        reminder.CaseID,
				Thresholds:    append([]int(nil), reminder.Thresholds...),
				RosterID:      reminder.RosterID,
				RosterMembers: append([]string(nil), reminder.RosterMembers...),
				State:         reminder.State,
				Reason:        reminder.Reason,
				GeneratedAt:   reminder.GeneratedAt,
				DispatchedAt:  reminder.DispatchedAt,
			}
		}
		file.Cases = append(file.Cases, item)
	}

	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	return data, nil
}

// Restore replaces the coalescer state with a previously serialized snapshot.
// The payload is fully parsed and validated before the live state is swapped,
// so a corrupt snapshot leaves the receiver untouched.
func (m *ModerationReminderCoalesce) Restore(data []byte) error {
	var file snapshotFile
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	if file.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidSnapshot, file.Version)
	}

	var roster Roster
	if file.HasRoster {
		validated, err := validateRoster(file.Roster.ID, file.Roster.Members)
		if err != nil {
			return fmt.Errorf("%w: roster: %v", ErrInvalidSnapshot, err)
		}
		roster = validated
	}

	cases := make(map[string]*caseState, len(file.Cases))
	for _, item := range file.Cases {
		if item.CaseID == "" {
			return fmt.Errorf("%w: case with empty id", ErrInvalidSnapshot)
		}
		thresholds, err := validateThresholds(item.Thresholds)
		if err != nil {
			return fmt.Errorf("%w: case %q thresholds: %v", ErrInvalidSnapshot, item.CaseID, err)
		}
		if _, duplicate := cases[item.CaseID]; duplicate {
			return fmt.Errorf("%w: duplicate case %q", ErrInvalidSnapshot, item.CaseID)
		}
		restored := &caseState{
			id:         item.CaseID,
			thresholds: thresholds,
			handled:    item.Handled,
			handledAt:  item.HandledAt,
		}
		if item.Reminder != nil {
			reminder, err := restoreReminder(item.Reminder, item.CaseID)
			if err != nil {
				return err
			}
			restored.reminder = reminder
		}
		cases[item.CaseID] = restored
	}

	m.mu.Lock()
	m.roster = roster
	m.hasRoster = file.HasRoster
	m.cases = cases
	m.mu.Unlock()
	return nil
}

func restoreReminder(in *reminderSnapshot, caseID string) (*reminderState, error) {
	if in.CaseID != caseID {
		return nil, fmt.Errorf("%w: reminder case id %q does not match case %q", ErrInvalidSnapshot, in.CaseID, caseID)
	}
	if in.RosterID == "" {
		return nil, fmt.Errorf("%w: reminder %q is missing its roster id", ErrInvalidSnapshot, caseID)
	}
	if len(in.RosterMembers) == 0 {
		return nil, fmt.Errorf("%w: reminder %q is missing its roster snapshot members", ErrInvalidSnapshot, caseID)
	}
	members := make([]string, len(in.RosterMembers))
	seenMembers := make(map[string]struct{}, len(in.RosterMembers))
	for index, member := range in.RosterMembers {
		if member == "" {
			return nil, fmt.Errorf("%w: reminder %q has an empty roster member", ErrInvalidSnapshot, caseID)
		}
		if _, duplicate := seenMembers[member]; duplicate {
			return nil, fmt.Errorf("%w: reminder %q has duplicated roster member %q", ErrInvalidSnapshot, caseID, member)
		}
		seenMembers[member] = struct{}{}
		members[index] = member
	}
	if len(in.Thresholds) == 0 {
		return nil, fmt.Errorf("%w: reminder %q has no thresholds", ErrInvalidSnapshot, caseID)
	}
	thresholds := make([]int, len(in.Thresholds))
	crossed := make(map[int]struct{}, len(in.Thresholds))
	previous := 0
	for index, threshold := range in.Thresholds {
		if threshold <= 0 {
			return nil, fmt.Errorf("%w: reminder %q has non-positive threshold %d", ErrInvalidSnapshot, caseID, threshold)
		}
		if index > 0 && threshold <= previous {
			return nil, fmt.Errorf("%w: reminder %q thresholds are not strictly ascending", ErrInvalidSnapshot, caseID)
		}
		previous = threshold
		thresholds[index] = threshold
		crossed[threshold] = struct{}{}
	}
	switch in.State {
	case ReminderPending, ReminderDispatched, ReminderWithdrawn:
	default:
		return nil, fmt.Errorf("%w: reminder %q has unknown state %q", ErrInvalidSnapshot, caseID, in.State)
	}
	if in.GeneratedAt < 0 {
		return nil, fmt.Errorf("%w: reminder %q has negative generated-at", ErrInvalidSnapshot, caseID)
	}
	if in.State == ReminderDispatched && in.DispatchedAt <= 0 {
		return nil, fmt.Errorf("%w: dispatched reminder %q is missing dispatched-at", ErrInvalidSnapshot, caseID)
	}
	return &reminderState{
		rem: Reminder{
			CaseID:        in.CaseID,
			Thresholds:    thresholds,
			RosterID:      in.RosterID,
			RosterMembers: members,
			State:         in.State,
			Reason:        in.Reason,
			GeneratedAt:   in.GeneratedAt,
			DispatchedAt:  in.DispatchedAt,
		},
		crossed: crossed,
	}, nil
}
