package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInvalidCalendar   = errors.New("invalid calendar")
	ErrCalendarExists    = errors.New("calendar already exists")
	ErrCalendarNotFound  = errors.New("calendar not found")
	ErrInvalidEvent      = errors.New("invalid event")
	ErrEventExists       = errors.New("event already exists")
	ErrInvalidGrant      = errors.New("invalid share grant")
	ErrNoGrant           = errors.New("no active share grant")
	ErrGrantRevoked      = errors.New("share grant is revoked")
	ErrGrantExpired      = errors.New("share grant is expired")
	ErrGrantLimit        = errors.New("share grant limit reached")
	ErrViewInvalidated   = errors.New("visibility view is invalidated")
	ErrViewNotFound      = errors.New("visibility view not found")
	ErrSubshareAmplified = errors.New("subshare would amplify the source grant")
)

const (
	// MaxGrantsPerCalendar caps the grant records one calendar may hold.
	MaxGrantsPerCalendar = 64

	RoleViewer = "viewer"
	RoleEditor = "editor"

	GranularityBusy    = "busy"
	GranularityTitle   = "title"
	GranularityDetails = "details"

	GrantActive  = "active"
	GrantRevoked = "revoked"
	GrantExpired = "expired"

	ViewActive      = "active"
	ViewInvalidated = "invalidated"

	DenialNoGrant = "no_grant"
	DenialRevoked = "revoked"
	DenialExpired = "expired"
	DenialAllowed = "allowed"
)

// granularityRank orders visibility levels from narrowest to widest.
var granularityRank = map[string]int{
	GranularityBusy:    1,
	GranularityTitle:   2,
	GranularityDetails: 3,
}

// roleRank orders roles from weakest to strongest.
var roleRank = map[string]int{
	RoleViewer: 1,
	RoleEditor: 2,
}

// Calendar is one shared calendar.
type Calendar struct {
	CalendarID string
	Owner      string
}

// CalendarEvent is one event stored on a calendar.
type CalendarEvent struct {
	EventID string
	Title   string
	Details string
	Busy    bool
}

// ShareGrant is one calendar, role and visibility granularity tuple.
type ShareGrant struct {
	GrantID       string
	CalendarID    string
	Grantee       string
	Role          string
	Granularity   string
	Version       int
	State         string
	DelegatedFrom string
}

// VisibilityView is one issued read view bound to a grant version.
type VisibilityView struct {
	ViewID      string
	CalendarID  string
	Grantee     string
	GrantID     string
	Granularity string
	Version     int
	Fields      []string
	State       string
}

// VisibleEvent is one event after field pruning.
type VisibleEvent struct {
	EventID string
	Title   string
	Details string
	Busy    bool
}

// VisibilityResult is the pruned query result of one view.
type VisibilityResult struct {
	ViewID       string
	CalendarID   string
	Grantee      string
	Granularity  string
	GrantVersion int
	Events       []VisibleEvent
}

// DenialExplanation explains why a grantee has no visibility.
type DenialExplanation struct {
	Code   string
	Reason string
}

// CalendarShareVisibilityGuard owns calendars, grants and issued views.
//
// Every state transition is serialized by mu so that a query always observes
// a complete authorization snapshot: either the state before a concurrent
// change or the state after it. Grant records are append-only facts; a
// re-grant of the same tuple creates a new record with a higher version and
// the view binding check fails for any view pinned to a superseded version.
type CalendarShareVisibilityGuard struct {
	mu sync.Mutex

	calendars map[string]Calendar

	// events maps calendarID -> eventID -> stored event.
	events map[string]map[string]CalendarEvent
	// eventOrder keeps event insertion order per calendar.
	eventOrder map[string][]string

	// grants maps calendarID -> grant records in append order.
	grants map[string][]*ShareGrant
	// grantByID indexes every grant record by its unique GrantID.
	grantByID map[string]*ShareGrant
	// calRev is the per-calendar grant-record revision counter. Each newly
	// created grant record stamps the next revision onto ShareGrant.Version.
	calRev map[string]int

	// views maps ViewID -> issued view.
	views map[string]*VisibilityView

	idSeq uint64
}

// NewCalendarShareVisibilityGuard returns an empty guard.
func NewCalendarShareVisibilityGuard() *CalendarShareVisibilityGuard {
	return &CalendarShareVisibilityGuard{
		calendars:  make(map[string]Calendar),
		events:     make(map[string]map[string]CalendarEvent),
		eventOrder: make(map[string][]string),
		grants:     make(map[string][]*ShareGrant),
		grantByID:  make(map[string]*ShareGrant),
		calRev:     make(map[string]int),
		views:      make(map[string]*VisibilityView),
	}
}

// nextIDLocked returns a process-unique identifier. The caller must hold mu.
func (g *CalendarShareVisibilityGuard) nextIDLocked(prefix string) string {
	g.idSeq++
	return fmt.Sprintf("%s-%d", prefix, g.idSeq)
}

func validRole(role string) bool {
	_, ok := roleRank[role]
	return ok
}

func validGranularity(granularity string) bool {
	_, ok := granularityRank[granularity]
	return ok
}

// fixedFieldsForGranularity returns the immutable field set of one granularity
// level. The order is part of the contract asserted by callers.
func fixedFieldsForGranularity(granularity string) []string {
	switch granularity {
	case GranularityBusy:
		return []string{"busy"}
	case GranularityTitle:
		return []string{"busy", "title"}
	case GranularityDetails:
		return []string{"busy", "title", "details"}
	default:
		return nil
	}
}

func fieldAllowed(fields []string, field string) bool {
	for _, candidate := range fields {
		if candidate == field {
			return true
		}
	}
	return false
}

// grantWider reports whether candidate outranks current as the effective
// authorization: granularity first, then role, then the newest record version.
func grantWider(candidate, current *ShareGrant) bool {
	candidateGranularity := granularityRank[candidate.Granularity]
	currentGranularity := granularityRank[current.Granularity]
	if candidateGranularity != currentGranularity {
		return candidateGranularity > currentGranularity
	}
	candidateRole := roleRank[candidate.Role]
	currentRole := roleRank[current.Role]
	if candidateRole != currentRole {
		return candidateRole > currentRole
	}
	return candidate.Version > current.Version
}

// widestActiveGrantLocked returns the effective grant for a grantee on a
// calendar: the widest active granularity (with role/version as tie-breakers).
// The caller must hold mu.
func (g *CalendarShareVisibilityGuard) widestActiveGrantLocked(calendarID, grantee string) *ShareGrant {
	var selected *ShareGrant
	for _, grant := range g.grants[calendarID] {
		if grant.Grantee != grantee || grant.State != GrantActive {
			continue
		}
		if selected == nil || grantWider(grant, selected) {
			selected = grant
		}
	}
	return selected
}

// denialErrorLocked classifies why a grantee has no selectable active grant.
// The caller must hold mu.
func (g *CalendarShareVisibilityGuard) denialErrorLocked(calendarID, grantee string) error {
	var newest *ShareGrant
	for _, grant := range g.grants[calendarID] {
		if grant.Grantee == grantee {
			newest = grant
		}
	}
	if newest == nil {
		return ErrNoGrant
	}
	switch newest.State {
	case GrantRevoked:
		return ErrGrantRevoked
	case GrantExpired:
		return ErrGrantExpired
	default:
		return ErrNoGrant
	}
}

// refreshViewsLocked marks every active view of the grantee invalid when its
// bound grant is no longer active or no longer the selected effective version.
// The caller must hold mu.
func (g *CalendarShareVisibilityGuard) refreshViewsLocked(calendarID, grantee string) {
	selected := g.widestActiveGrantLocked(calendarID, grantee)
	for _, view := range g.views {
		if view.CalendarID != calendarID || view.Grantee != grantee {
			continue
		}
		if view.State == ViewInvalidated {
			continue
		}
		bound := g.grantByID[view.GrantID]
		stillBound := bound != nil &&
			bound.State == GrantActive &&
			selected != nil &&
			selected.GrantID == view.GrantID &&
			selected.Version == view.Version &&
			view.Version == bound.Version
		if !stillBound {
			view.State = ViewInvalidated
		}
	}
}

// cloneView returns a value copy of the view with an independent Fields slice.
func cloneView(view *VisibilityView) VisibilityView {
	cloned := *view
	cloned.Fields = append([]string(nil), view.Fields...)
	return cloned
}

// appendGrantLocked records one new grant and stamps it with the next calendar
// revision. The caller must hold mu and has already validated inputs.
func (g *CalendarShareVisibilityGuard) appendGrantLocked(calendarID, grantee, role, granularity, delegatedFrom string) (*ShareGrant, error) {
	if len(g.grants[calendarID]) >= MaxGrantsPerCalendar {
		return nil, fmt.Errorf("%w: calendar %q already holds %d records", ErrGrantLimit, calendarID, MaxGrantsPerCalendar)
	}
	g.calRev[calendarID]++
	grant := &ShareGrant{
		GrantID:       g.nextIDLocked("grant"),
		CalendarID:    calendarID,
		Grantee:       grantee,
		Role:          role,
		Granularity:   granularity,
		Version:       g.calRev[calendarID],
		State:         GrantActive,
		DelegatedFrom: delegatedFrom,
	}
	g.grants[calendarID] = append(g.grants[calendarID], grant)
	g.grantByID[grant.GrantID] = grant
	return grant, nil
}

// CreateCalendar registers one calendar and its owner.
func (g *CalendarShareVisibilityGuard) CreateCalendar(calendarID, owner string) (Calendar, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if calendarID == "" || owner == "" {
		return Calendar{}, ErrInvalidCalendar
	}
	if _, exists := g.calendars[calendarID]; exists {
		return Calendar{}, fmt.Errorf("%w: %q", ErrCalendarExists, calendarID)
	}
	calendar := Calendar{CalendarID: calendarID, Owner: owner}
	g.calendars[calendarID] = calendar
	if g.events[calendarID] == nil {
		g.events[calendarID] = make(map[string]CalendarEvent)
	}
	if g.eventOrder[calendarID] == nil {
		g.eventOrder[calendarID] = make([]string, 0)
	}
	if g.grants[calendarID] == nil {
		g.grants[calendarID] = make([]*ShareGrant, 0)
	}
	if _, ok := g.calRev[calendarID]; !ok {
		g.calRev[calendarID] = 0
	}
	return calendar, nil
}

// AddEvent stores one event on a calendar.
func (g *CalendarShareVisibilityGuard) AddEvent(calendarID string, event CalendarEvent) (CalendarEvent, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return CalendarEvent{}, ErrCalendarNotFound
	}
	if event.EventID == "" || event.Title == "" {
		return CalendarEvent{}, ErrInvalidEvent
	}
	store := g.events[calendarID]
	if store == nil {
		store = make(map[string]CalendarEvent)
		g.events[calendarID] = store
	}
	if _, duplicate := store[event.EventID]; duplicate {
		return CalendarEvent{}, fmt.Errorf("%w: event %q", ErrEventExists, event.EventID)
	}
	stored := event
	store[event.EventID] = stored
	g.eventOrder[calendarID] = append(g.eventOrder[calendarID], event.EventID)
	return stored, nil
}

// GrantShare grants one role and granularity tuple to a grantee. Every call
// appends an independent grant record carrying its own version; granting the
// same tuple again advances that tuple's effective version.
func (g *CalendarShareVisibilityGuard) GrantShare(calendarID, grantee, role, granularity string) (ShareGrant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return ShareGrant{}, ErrCalendarNotFound
	}
	if grantee == "" {
		return ShareGrant{}, ErrInvalidGrant
	}
	if !validRole(role) {
		return ShareGrant{}, fmt.Errorf("%w: role %q is not one of %v", ErrInvalidGrant, role, []string{RoleViewer, RoleEditor})
	}
	if !validGranularity(granularity) {
		return ShareGrant{}, fmt.Errorf("%w: granularity %q is not one of %v", ErrInvalidGrant, granularity, []string{GranularityBusy, GranularityTitle, GranularityDetails})
	}
	grant, err := g.appendGrantLocked(calendarID, grantee, role, granularity, "")
	if err != nil {
		return ShareGrant{}, err
	}
	g.refreshViewsLocked(calendarID, grantee)
	return *grant, nil
}

// RevokeShare revokes every active grant of one grantee on the calendar.
// Records already revoked or expired are not touched; other grantees' grants
// and views are unaffected.
func (g *CalendarShareVisibilityGuard) RevokeShare(calendarID, grantee string) ([]ShareGrant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return nil, ErrCalendarNotFound
	}
	revoked := make([]ShareGrant, 0)
	for _, grant := range g.grants[calendarID] {
		if grant.Grantee == grantee && grant.State == GrantActive {
			grant.State = GrantRevoked
			revoked = append(revoked, *grant)
		}
	}
	g.refreshViewsLocked(calendarID, grantee)
	return revoked, nil
}

// ExpireShare expires every active grant of one grantee on the calendar. It
// follows the same immediate invalidation rules as RevokeShare.
func (g *CalendarShareVisibilityGuard) ExpireShare(calendarID, grantee string) ([]ShareGrant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return nil, ErrCalendarNotFound
	}
	expired := make([]ShareGrant, 0)
	for _, grant := range g.grants[calendarID] {
		if grant.Grantee == grantee && grant.State == GrantActive {
			grant.State = GrantExpired
			expired = append(expired, *grant)
		}
	}
	g.refreshViewsLocked(calendarID, grantee)
	return expired, nil
}

// CheckVisibility returns the widest active grant of one grantee. When the
// grantee has records but none active it returns the matching revocation or
// expiry error; a grantee without any record returns ErrNoGrant.
func (g *CalendarShareVisibilityGuard) CheckVisibility(calendarID, grantee string) (ShareGrant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return ShareGrant{}, ErrCalendarNotFound
	}
	selected := g.widestActiveGrantLocked(calendarID, grantee)
	if selected == nil {
		return ShareGrant{}, g.denialErrorLocked(calendarID, grantee)
	}
	return *selected, nil
}

// issueViewLocked signs a view bound to the currently selected grant version.
// The caller must hold mu.
func (g *CalendarShareVisibilityGuard) issueViewLocked(calendarID, grantee string) (VisibilityView, error) {
	if _, ok := g.calendars[calendarID]; !ok {
		return VisibilityView{}, ErrCalendarNotFound
	}
	selected := g.widestActiveGrantLocked(calendarID, grantee)
	if selected == nil {
		return VisibilityView{}, g.denialErrorLocked(calendarID, grantee)
	}
	view := &VisibilityView{
		ViewID:      g.nextIDLocked("view"),
		CalendarID:  calendarID,
		Grantee:     grantee,
		GrantID:     selected.GrantID,
		Granularity: selected.Granularity,
		Version:     selected.Version,
		Fields:      fixedFieldsForGranularity(selected.Granularity),
		State:       ViewActive,
	}
	g.views[view.ViewID] = view
	return cloneView(view), nil
}

// IssueView signs one visibility view for the current grant version. The
// view's field set is fixed for the lifetime of that bound version.
func (g *CalendarShareVisibilityGuard) IssueView(calendarID, grantee string) (VisibilityView, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.issueViewLocked(calendarID, grantee)
}

// ReissueView signs a fresh view for the same calendar/grantee derived from an
// old view, binding the current effective grant version. It is rejected when
// the source grantee has no active grant (revoked, expired or missing).
func (g *CalendarShareVisibilityGuard) ReissueView(viewID string) (VisibilityView, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	old, ok := g.views[viewID]
	if !ok {
		return VisibilityView{}, ErrViewNotFound
	}
	// The old view is superseded by the reissued one regardless of its state.
	old.State = ViewInvalidated
	return g.issueViewLocked(old.CalendarID, old.Grantee)
}

// QueryWithVisibility prunes event fields according to the fixed field set of
// the view's bound grant version. A view whose bound version is no longer the
// current active authorization is invalidated and rejected. The returned
// result is a detached snapshot: later grant changes never mutate it.
func (g *CalendarShareVisibilityGuard) QueryWithVisibility(viewID string) (VisibilityResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	view, ok := g.views[viewID]
	if !ok {
		return VisibilityResult{}, ErrViewNotFound
	}
	if view.State != ViewActive {
		return VisibilityResult{}, ErrViewInvalidated
	}
	bound := g.grantByID[view.GrantID]
	if bound == nil || bound.State != GrantActive || bound.Version != view.Version {
		view.State = ViewInvalidated
		return VisibilityResult{}, ErrViewInvalidated
	}
	selected := g.widestActiveGrantLocked(view.CalendarID, view.Grantee)
	if selected == nil || selected.GrantID != view.GrantID || selected.Version != view.Version {
		view.State = ViewInvalidated
		return VisibilityResult{}, ErrViewInvalidated
	}

	eventIDs := g.eventOrder[view.CalendarID]
	events := make([]VisibleEvent, 0, len(eventIDs))
	for _, eventID := range eventIDs {
		event := g.events[view.CalendarID][eventID]
		visible := VisibleEvent{EventID: event.EventID}
		// Projection is driven solely by the view's fixed field set, never by
		// a caller-supplied override or the current grant's wider granularity.
		if fieldAllowed(view.Fields, "busy") {
			visible.Busy = event.Busy
		}
		if fieldAllowed(view.Fields, "title") {
			visible.Title = event.Title
		}
		if fieldAllowed(view.Fields, "details") {
			visible.Details = event.Details
		}
		events = append(events, visible)
	}

	return VisibilityResult{
		ViewID:       view.ViewID,
		CalendarID:   view.CalendarID,
		Grantee:      view.Grantee,
		Granularity:  view.Granularity,
		GrantVersion: view.Version,
		Events:       events,
	}, nil
}

// RegrantSubshare grants a sub-share to toGrantee that is never wider than the
// source grantee's effective active grant: target granularity and role must
// each be at or below the source level. Amplification is rejected and the
// source identity is recorded on the returned error.
func (g *CalendarShareVisibilityGuard) RegrantSubshare(calendarID, fromGrantee, toGrantee, role, granularity string) (ShareGrant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return ShareGrant{}, ErrCalendarNotFound
	}
	if toGrantee == "" {
		return ShareGrant{}, ErrInvalidGrant
	}
	if !validRole(role) {
		return ShareGrant{}, fmt.Errorf("%w: target role %q is invalid", ErrInvalidGrant, role)
	}
	if !validGranularity(granularity) {
		return ShareGrant{}, fmt.Errorf("%w: target granularity %q is invalid", ErrInvalidGrant, granularity)
	}

	source := g.widestActiveGrantLocked(calendarID, fromGrantee)
	if source == nil {
		return ShareGrant{}, g.denialErrorLocked(calendarID, fromGrantee)
	}

	if granularityRank[granularity] > granularityRank[source.Granularity] ||
		roleRank[role] > roleRank[source.Role] {
		return ShareGrant{}, fmt.Errorf(
			"%w: source=%s sourceGrant=%s sourceRole=%s sourceGranularity=%s version=%d; targetRole=%s targetGranularity=%s",
			ErrSubshareAmplified,
			fromGrantee, source.GrantID, source.Role, source.Granularity, source.Version,
			role, granularity,
		)
	}

	grant, err := g.appendGrantLocked(calendarID, toGrantee, role, granularity, fromGrantee)
	if err != nil {
		return ShareGrant{}, err
	}
	g.refreshViewsLocked(calendarID, toGrantee)
	return *grant, nil
}

// ListGrantees lists every grant record of a calendar in append order,
// including revoked, expired and delegated records.
func (g *CalendarShareVisibilityGuard) ListGrantees(calendarID string) ([]ShareGrant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return nil, ErrCalendarNotFound
	}
	records := g.grants[calendarID]
	result := make([]ShareGrant, 0, len(records))
	for _, grant := range records {
		result = append(result, *grant)
	}
	return result, nil
}

// ExplainDenial explains why a grantee currently has no visibility. It is a
// diagnostic API and returns a classified code with a nil error for the
// normal no-access states.
func (g *CalendarShareVisibilityGuard) ExplainDenial(calendarID, grantee string) (DenialExplanation, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.calendars[calendarID]; !ok {
		return DenialExplanation{
			Code:   DenialNoGrant,
			Reason: fmt.Sprintf("calendar %q does not exist", calendarID),
		}, nil
	}
	if selected := g.widestActiveGrantLocked(calendarID, grantee); selected != nil {
		return DenialExplanation{
			Code: DenialAllowed,
			Reason: fmt.Sprintf("active grant %s for %s role=%s granularity=%s version=%d",
				selected.GrantID, grantee, selected.Role, selected.Granularity, selected.Version),
		}, nil
	}

	switch {
	case errors.Is(g.denialErrorLocked(calendarID, grantee), ErrGrantRevoked):
		return DenialExplanation{
			Code:   DenialRevoked,
			Reason: fmt.Sprintf("grantee %q has only revoked grants on calendar %q", grantee, calendarID),
		}, nil
	case errors.Is(g.denialErrorLocked(calendarID, grantee), ErrGrantExpired):
		return DenialExplanation{
			Code:   DenialExpired,
			Reason: fmt.Sprintf("grantee %q has only expired grants on calendar %q", grantee, calendarID),
		}, nil
	default:
		return DenialExplanation{
			Code:   DenialNoGrant,
			Reason: fmt.Sprintf("grantee %q has no grant record on calendar %q", grantee, calendarID),
		}, nil
	}
}
