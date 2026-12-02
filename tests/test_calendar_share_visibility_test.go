package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch56-go-app-calendar-10"
)

func newGuard(t *testing.T) *impl.CalendarShareVisibilityGuard {
	t.Helper()
	return impl.NewCalendarShareVisibilityGuard()
}

func makeCalendar(t *testing.T, g *impl.CalendarShareVisibilityGuard, calendarID, owner string) impl.Calendar {
	t.Helper()
	cal, err := g.CreateCalendar(calendarID, owner)
	if err != nil {
		t.Fatalf("CreateCalendar(%q, %q) failed: %v", calendarID, owner, err)
	}
	return cal
}

func addEvent(t *testing.T, g *impl.CalendarShareVisibilityGuard, calendarID string, event impl.CalendarEvent) impl.CalendarEvent {
	t.Helper()
	stored, err := g.AddEvent(calendarID, event)
	if err != nil {
		t.Fatalf("AddEvent(%q, %+v) failed: %v", calendarID, event, err)
	}
	return stored
}

func grantShare(t *testing.T, g *impl.CalendarShareVisibilityGuard, calendarID, grantee, role, granularity string) impl.ShareGrant {
	t.Helper()
	grant, err := g.GrantShare(calendarID, grantee, role, granularity)
	if err != nil {
		t.Fatalf("GrantShare(%q, %q, %q, %q) failed: %v", calendarID, grantee, role, granularity, err)
	}
	return grant
}

func issueView(t *testing.T, g *impl.CalendarShareVisibilityGuard, calendarID, grantee string) impl.VisibilityView {
	t.Helper()
	view, err := g.IssueView(calendarID, grantee)
	if err != nil {
		t.Fatalf("IssueView(%q, %q) failed: %v", calendarID, grantee, err)
	}
	return view
}

func queryView(t *testing.T, g *impl.CalendarShareVisibilityGuard, viewID string) impl.VisibilityResult {
	t.Helper()
	result, err := g.QueryWithVisibility(viewID)
	if err != nil {
		t.Fatalf("QueryWithVisibility(%q) failed: %v", viewID, err)
	}
	return result
}

func TestCreateCalendarValidation(t *testing.T) {
	g := newGuard(t)
	if _, err := g.CreateCalendar("", "alice"); !errors.Is(err, impl.ErrInvalidCalendar) {
		t.Fatalf("empty calendar id error = %v, want ErrInvalidCalendar", err)
	}
	if _, err := g.CreateCalendar("cal-1", ""); !errors.Is(err, impl.ErrInvalidCalendar) {
		t.Fatalf("empty owner error = %v, want ErrInvalidCalendar", err)
	}
	cal := makeCalendar(t, g, "cal-1", "alice")
	if cal.CalendarID != "cal-1" || cal.Owner != "alice" {
		t.Fatalf("calendar = %+v", cal)
	}
	if _, err := g.CreateCalendar("cal-1", "alice"); !errors.Is(err, impl.ErrCalendarExists) {
		t.Fatalf("duplicate calendar error = %v, want ErrCalendarExists", err)
	}
}

func TestAddEventValidation(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	event := impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true}
	if _, err := g.AddEvent("missing", event); !errors.Is(err, impl.ErrCalendarNotFound) {
		t.Fatalf("unknown calendar error = %v, want ErrCalendarNotFound", err)
	}
	if _, err := g.AddEvent("cal-1", impl.CalendarEvent{EventID: "", Title: "roadmap"}); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("empty event id error = %v, want ErrInvalidEvent", err)
	}
	if _, err := g.AddEvent("cal-1", impl.CalendarEvent{EventID: "ev-1", Title: ""}); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("empty title error = %v, want ErrInvalidEvent", err)
	}
	stored := addEvent(t, g, "cal-1", event)
	if stored.EventID != "ev-1" || stored.Title != "roadmap" {
		t.Fatalf("stored event = %+v", stored)
	}
	if _, err := g.AddEvent("cal-1", event); !errors.Is(err, impl.ErrEventExists) {
		t.Fatalf("duplicate event error = %v, want ErrEventExists", err)
	}
}

func TestGrantShareValidation(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	if _, err := g.GrantShare("missing", "bob", impl.RoleViewer, impl.GranularityBusy); !errors.Is(err, impl.ErrCalendarNotFound) {
		t.Fatalf("unknown calendar error = %v, want ErrCalendarNotFound", err)
	}
	if _, err := g.GrantShare("cal-1", "", impl.RoleViewer, impl.GranularityBusy); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("empty grantee error = %v, want ErrInvalidGrant", err)
	}
	if _, err := g.GrantShare("cal-1", "bob", "owner", impl.GranularityBusy); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("bad role error = %v, want ErrInvalidGrant", err)
	}
	if _, err := g.GrantShare("cal-1", "bob", impl.RoleViewer, "summary"); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("bad granularity error = %v, want ErrInvalidGrant", err)
	}
}

func TestCheckVisibilityNoGrantThenRevoked(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	if _, err := g.CheckVisibility("cal-1", "bob"); !errors.Is(err, impl.ErrNoGrant) {
		t.Fatalf("no grant error = %v, want ErrNoGrant", err)
	}
	denied, err := g.ExplainDenial("cal-1", "bob")
	if err != nil {
		t.Fatalf("ExplainDenial without grant failed: %v", err)
	}
	if denied.Code != impl.DenialNoGrant {
		t.Fatalf("denial code = %q, want no_grant", denied.Code)
	}
	grant := grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityBusy)
	if grant.State != impl.GrantActive || grant.Version != 1 {
		t.Fatalf("grant = %+v, want active version 1", grant)
	}
	checked, err := g.CheckVisibility("cal-1", "bob")
	if err != nil {
		t.Fatalf("CheckVisibility failed: %v", err)
	}
	if checked.Grantee != "bob" || checked.Granularity != impl.GranularityBusy {
		t.Fatalf("checked grant = %+v", checked)
	}
	if _, err := g.RevokeShare("cal-1", "bob"); err != nil {
		t.Fatalf("RevokeShare failed: %v", err)
	}
	if _, err := g.CheckVisibility("cal-1", "bob"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("revoked grant error = %v, want ErrGrantRevoked", err)
	}
	revoked, err := g.ExplainDenial("cal-1", "bob")
	if err != nil {
		t.Fatalf("ExplainDenial after revoke failed: %v", err)
	}
	if revoked.Code != impl.DenialRevoked {
		t.Fatalf("denial code after revoke = %q, want revoked", revoked.Code)
	}
}

func TestBusyGranularityHidesTitleAndDetails(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	addEvent(t, g, "cal-1", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityBusy)
	view := issueView(t, g, "cal-1", "bob")
	if len(view.Fields) != 1 || view.Fields[0] != "busy" {
		t.Fatalf("busy view fields = %v, want [busy]", view.Fields)
	}
	result := queryView(t, g, view.ViewID)
	if result.Granularity != impl.GranularityBusy || result.GrantVersion != 1 {
		t.Fatalf("result = %+v, want busy version 1", result)
	}
	if len(result.Events) != 1 {
		t.Fatalf("event count = %d, want 1", len(result.Events))
	}
	event := result.Events[0]
	if event.EventID != "ev-1" || !event.Busy {
		t.Fatalf("visible event = %+v, want ev-1 busy", event)
	}
	if event.Title != "" || event.Details != "" {
		t.Fatalf("busy view leaked title/details: %+v", event)
	}
}

func TestTitleGranularityShowsTitleOnly(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	addEvent(t, g, "cal-1", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityTitle)
	view := issueView(t, g, "cal-1", "bob")
	if len(view.Fields) != 2 || view.Fields[0] != "busy" || view.Fields[1] != "title" {
		t.Fatalf("title view fields = %v, want [busy title]", view.Fields)
	}
	result := queryView(t, g, view.ViewID)
	event := result.Events[0]
	if event.Title != "roadmap" {
		t.Fatalf("title = %q, want roadmap", event.Title)
	}
	if event.Details != "" {
		t.Fatalf("title view leaked details: %q", event.Details)
	}
}

func TestDetailsGranularityShowsAllFields(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	addEvent(t, g, "cal-1", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityDetails)
	view := issueView(t, g, "cal-1", "bob")
	if len(view.Fields) != 3 || view.Fields[2] != "details" {
		t.Fatalf("details view fields = %v, want [busy title details]", view.Fields)
	}
	result := queryView(t, g, view.ViewID)
	event := result.Events[0]
	if event.Title != "roadmap" || event.Details != "secret" {
		t.Fatalf("details view event = %+v, want title and details", event)
	}
}

func TestNewGrantInvalidatesIssuedView(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	addEvent(t, g, "cal-1", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityBusy)
	view := issueView(t, g, "cal-1", "bob")
	updated := grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityDetails)
	if updated.Version != 2 {
		t.Fatalf("grant version after update = %d, want 2", updated.Version)
	}
	if _, err := g.QueryWithVisibility(view.ViewID); !errors.Is(err, impl.ErrViewInvalidated) {
		t.Fatalf("query after grant change error = %v, want ErrViewInvalidated", err)
	}
}

func TestRevokeInvalidatesIssuedView(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	addEvent(t, g, "cal-1", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityDetails)
	view := issueView(t, g, "cal-1", "bob")
	if _, err := g.RevokeShare("cal-1", "bob"); err != nil {
		t.Fatalf("RevokeShare failed: %v", err)
	}
	if _, err := g.QueryWithVisibility(view.ViewID); !errors.Is(err, impl.ErrViewInvalidated) {
		t.Fatalf("query after revoke error = %v, want ErrViewInvalidated", err)
	}
}

func TestReissueAfterRevokeIsRejected(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityDetails)
	view := issueView(t, g, "cal-1", "bob")
	if _, err := g.RevokeShare("cal-1", "bob"); err != nil {
		t.Fatalf("RevokeShare failed: %v", err)
	}
	if _, err := g.ReissueView(view.ViewID); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("reissue after revoke error = %v, want ErrGrantRevoked", err)
	}
}

func TestReissueAfterRegrantSucceeds(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	addEvent(t, g, "cal-1", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityBusy)
	old := issueView(t, g, "cal-1", "bob")
	if _, err := g.RevokeShare("cal-1", "bob"); err != nil {
		t.Fatalf("RevokeShare failed: %v", err)
	}
	grantShare(t, g, "cal-1", "bob", impl.RoleViewer, impl.GranularityDetails)
	reissued, err := g.ReissueView(old.ViewID)
	if err != nil {
		t.Fatalf("ReissueView after regrant failed: %v", err)
	}
	if reissued.Granularity != impl.GranularityDetails || reissued.State != impl.ViewActive {
		t.Fatalf("reissued view = %+v, want active details view", reissued)
	}
	result := queryView(t, g, reissued.ViewID)
	if result.Events[0].Details != "secret" {
		t.Fatalf("reissued view did not expose details: %+v", result.Events[0])
	}
}

func TestSubshareGranularityAmplificationRejected(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	addEvent(t, g, "cal-1", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grantShare(t, g, "cal-1", "alice", impl.RoleViewer, impl.GranularityTitle)
	if _, err := g.RegrantSubshare("cal-1", "alice", "bob", impl.RoleViewer, impl.GranularityDetails); !errors.Is(err, impl.ErrSubshareAmplified) {
		t.Fatalf("granularity amplification error = %v, want ErrSubshareAmplified", err)
	}
	narrowed, err := g.RegrantSubshare("cal-1", "alice", "bob", impl.RoleViewer, impl.GranularityBusy)
	if err != nil {
		t.Fatalf("narrowed subshare failed: %v", err)
	}
	if narrowed.Granularity != impl.GranularityBusy || narrowed.DelegatedFrom != "alice" {
		t.Fatalf("subshare grant = %+v, want busy delegated from alice", narrowed)
	}
	view := issueView(t, g, "cal-1", "bob")
	result := queryView(t, g, view.ViewID)
	if result.Events[0].Title != "" || result.Events[0].Details != "" {
		t.Fatalf("subshare view leaked fields: %+v", result.Events[0])
	}
}

func TestSubshareRoleAmplificationRejected(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	grantShare(t, g, "cal-1", "alice", impl.RoleViewer, impl.GranularityDetails)
	if _, err := g.RegrantSubshare("cal-1", "alice", "bob", impl.RoleEditor, impl.GranularityDetails); !errors.Is(err, impl.ErrSubshareAmplified) {
		t.Fatalf("role amplification error = %v, want ErrSubshareAmplified", err)
	}
	narrowed, err := g.RegrantSubshare("cal-1", "alice", "bob", impl.RoleViewer, impl.GranularityTitle)
	if err != nil {
		t.Fatalf("narrowed role subshare failed: %v", err)
	}
	if narrowed.Role != impl.RoleViewer || narrowed.Granularity != impl.GranularityTitle {
		t.Fatalf("subshare grant = %+v, want viewer title", narrowed)
	}
}

func TestSubshareRequiresActiveSourceGrant(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	if _, err := g.RegrantSubshare("cal-1", "alice", "bob", impl.RoleViewer, impl.GranularityBusy); !errors.Is(err, impl.ErrNoGrant) {
		t.Fatalf("subshare without source error = %v, want ErrNoGrant", err)
	}
	grantShare(t, g, "cal-1", "alice", impl.RoleViewer, impl.GranularityDetails)
	if _, err := g.RevokeShare("cal-1", "alice"); err != nil {
		t.Fatalf("RevokeShare failed: %v", err)
	}
	if _, err := g.RegrantSubshare("cal-1", "alice", "bob", impl.RoleViewer, impl.GranularityBusy); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("subshare from revoked source error = %v, want ErrGrantRevoked", err)
	}
}

func TestGrantLimitPerCalendar(t *testing.T) {
	g := newGuard(t)
	makeCalendar(t, g, "cal-1", "alice")
	for i := 0; i < impl.MaxGrantsPerCalendar; i++ {
		grantee := fmt.Sprintf("user-%03d", i)
		if _, err := g.GrantShare("cal-1", grantee, impl.RoleViewer, impl.GranularityBusy); err != nil {
			t.Fatalf("grant %d failed: %v", i, err)
		}
	}
	if _, err := g.GrantShare("cal-1", "user-over", impl.RoleViewer, impl.GranularityBusy); !errors.Is(err, impl.ErrGrantLimit) {
		t.Fatalf("over-limit grant error = %v, want ErrGrantLimit", err)
	}
}
