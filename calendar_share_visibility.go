package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidCalendar   = errors.New("invalid calendar")
	ErrCalendarExists    = errors.New("calendar already exists")
	ErrCalendarNotFound  = errors.New("calendar not found")
	ErrInvalidEvent      = errors.New("invalid event")
	ErrEventExists       = errors.New("event already exists")
	ErrInvalidGrant      = errors.New("invalid share grant")
	ErrNoGrant           = errors.New("no active share grant")
	ErrGrantRevoked      = errors.New("share grant is revoked")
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
type CalendarShareVisibilityGuard struct {
}

// NewCalendarShareVisibilityGuard returns an empty guard.
func NewCalendarShareVisibilityGuard() *CalendarShareVisibilityGuard {
	return &CalendarShareVisibilityGuard{}
}

// CreateCalendar registers one calendar and its owner.
func (g *CalendarShareVisibilityGuard) CreateCalendar(calendarID, owner string) (Calendar, error) {
	return Calendar{}, errNotImplemented
}

// AddEvent stores one event on a calendar.
func (g *CalendarShareVisibilityGuard) AddEvent(calendarID string, event CalendarEvent) (CalendarEvent, error) {
	return CalendarEvent{}, errNotImplemented
}

// GrantShare grants one role and granularity tuple to a grantee.
func (g *CalendarShareVisibilityGuard) GrantShare(calendarID, grantee, role, granularity string) (ShareGrant, error) {
	return ShareGrant{}, errNotImplemented
}

// RevokeShare revokes every active grant of one grantee.
func (g *CalendarShareVisibilityGuard) RevokeShare(calendarID, grantee string) ([]ShareGrant, error) {
	return nil, errNotImplemented
}

// ExpireShare expires every active grant of one grantee.
func (g *CalendarShareVisibilityGuard) ExpireShare(calendarID, grantee string) ([]ShareGrant, error) {
	return nil, errNotImplemented
}

// CheckVisibility returns the widest active grant of one grantee.
func (g *CalendarShareVisibilityGuard) CheckVisibility(calendarID, grantee string) (ShareGrant, error) {
	return ShareGrant{}, errNotImplemented
}

// IssueView signs one visibility view for the current grant version.
func (g *CalendarShareVisibilityGuard) IssueView(calendarID, grantee string) (VisibilityView, error) {
	return VisibilityView{}, errNotImplemented
}

// ReissueView signs a new view from an old one if the grant is still active.
func (g *CalendarShareVisibilityGuard) ReissueView(viewID string) (VisibilityView, error) {
	return VisibilityView{}, errNotImplemented
}

// QueryWithVisibility prunes event fields according to the view.
func (g *CalendarShareVisibilityGuard) QueryWithVisibility(viewID string) (VisibilityResult, error) {
	return VisibilityResult{}, errNotImplemented
}

// RegrantSubshare grants a grantee no wider than the source grant.
func (g *CalendarShareVisibilityGuard) RegrantSubshare(calendarID, fromGrantee, toGrantee, role, granularity string) (ShareGrant, error) {
	return ShareGrant{}, errNotImplemented
}

// ListGrantees lists every grant record of a calendar.
func (g *CalendarShareVisibilityGuard) ListGrantees(calendarID string) ([]ShareGrant, error) {
	return nil, errNotImplemented
}

// ExplainDenial explains why a grantee currently has no visibility.
func (g *CalendarShareVisibilityGuard) ExplainDenial(calendarID, grantee string) (DenialExplanation, error) {
	return DenialExplanation{}, errNotImplemented
}
