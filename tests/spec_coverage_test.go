package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-calendar-10"
)

func specGuard(t *testing.T) *impl.CalendarShareVisibilityGuard {
	t.Helper()
	return impl.NewCalendarShareVisibilityGuard()
}

func specMakeCal(t *testing.T, g *impl.CalendarShareVisibilityGuard, id, owner string) impl.Calendar {
	t.Helper()
	cal, err := g.CreateCalendar(id, owner)
	if err != nil {
		t.Fatalf("CreateCalendar(%q,%q) failed: %v", id, owner, err)
	}
	return cal
}

func specAddEvent(t *testing.T, g *impl.CalendarShareVisibilityGuard, cal string, ev impl.CalendarEvent) {
	t.Helper()
	if _, err := g.AddEvent(cal, ev); err != nil {
		t.Fatalf("AddEvent(%q) failed: %v", cal, err)
	}
}

func specGrant(t *testing.T, g *impl.CalendarShareVisibilityGuard, cal, grantee, role, gran string) impl.ShareGrant {
	t.Helper()
	grant, err := g.GrantShare(cal, grantee, role, gran)
	if err != nil {
		t.Fatalf("GrantShare(%q,%q,%q,%q) failed: %v", cal, grantee, role, gran, err)
	}
	return grant
}

func specIssue(t *testing.T, g *impl.CalendarShareVisibilityGuard, cal, grantee string) impl.VisibilityView {
	t.Helper()
	view, err := g.IssueView(cal, grantee)
	if err != nil {
		t.Fatalf("IssueView(%q,%q) failed: %v", cal, grantee, err)
	}
	return view
}

func specQuery(t *testing.T, g *impl.CalendarShareVisibilityGuard, viewID string) impl.VisibilityResult {
	t.Helper()
	result, err := g.QueryWithVisibility(viewID)
	if err != nil {
		t.Fatalf("QueryWithVisibility(%q) failed: %v", viewID, err)
	}
	return result
}

// TestSpecExpireMirrorsRevoke covers behavior 7: expiry immediately invalidates
// old views, classification reports expired, and a fresh grant + reissue works.
func TestSpecExpireMirrorsRevoke(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "alice")
	specAddEvent(t, g, "cal", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	grant := specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityDetails)
	if grant.Version != 1 || grant.State != impl.GrantActive {
		t.Fatalf("initial grant = %+v, want active version 1", grant)
	}
	view := specIssue(t, g, "cal", "bob")

	expired, err := g.ExpireShare("cal", "bob")
	if err != nil {
		t.Fatalf("ExpireShare failed: %v", err)
	}
	if len(expired) != 1 || expired[0].State != impl.GrantExpired || expired[0].GrantID != grant.GrantID {
		t.Fatalf("expired records = %+v, want the single expired grant", expired)
	}
	if _, err := g.QueryWithVisibility(view.ViewID); !errors.Is(err, impl.ErrViewInvalidated) {
		t.Fatalf("query after expire error = %v, want ErrViewInvalidated", err)
	}
	if _, err := g.CheckVisibility("cal", "bob"); !errors.Is(err, impl.ErrGrantExpired) {
		t.Fatalf("CheckVisibility after expire error = %v, want ErrGrantExpired", err)
	}
	denied, err := g.ExplainDenial("cal", "bob")
	if err != nil {
		t.Fatalf("ExplainDenial after expire failed: %v", err)
	}
	if denied.Code != impl.DenialExpired {
		t.Fatalf("denial code = %q, want %q", denied.Code, impl.DenialExpired)
	}
	if _, err := g.IssueView("cal", "bob"); !errors.Is(err, impl.ErrGrantExpired) {
		t.Fatalf("IssueView after expire error = %v, want ErrGrantExpired", err)
	}
	if _, err := g.ReissueView(view.ViewID); !errors.Is(err, impl.ErrGrantExpired) {
		t.Fatalf("ReissueView after expire error = %v, want ErrGrantExpired", err)
	}

	// A brand-new grant is a new authorization version; reissue bridges to it.
	specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityBusy)
	reissued, err := g.ReissueView(view.ViewID)
	if err != nil {
		t.Fatalf("ReissueView after regrant failed: %v", err)
	}
	if reissued.State != impl.ViewActive || reissued.Granularity != impl.GranularityBusy {
		t.Fatalf("reissued view = %+v, want active busy", reissued)
	}
	result := specQuery(t, g, reissued.ViewID)
	if len(result.Events) != 1 || !result.Events[0].Busy ||
		result.Events[0].Title != "" || result.Events[0].Details != "" {
		t.Fatalf("busy reissued view leaked fields: %+v", result.Events)
	}
}

// TestSpecMultiGrantWidestBinding covers behavior 10: with two active grants of
// different granularities the widest wins and the view binds that exact record.
func TestSpecMultiGrantWidestBinding(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "alice")
	specAddEvent(t, g, "cal", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})

	specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityBusy)
	details := specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityDetails)

	checked, err := g.CheckVisibility("cal", "bob")
	if err != nil {
		t.Fatalf("CheckVisibility failed: %v", err)
	}
	if checked.GrantID != details.GrantID || checked.Granularity != impl.GranularityDetails || checked.Version != details.Version {
		t.Fatalf("CheckVisibility = %+v, want widest grant %+v", checked, details)
	}
	view := specIssue(t, g, "cal", "bob")
	if view.GrantID != details.GrantID || view.Version != details.Version || view.Granularity != impl.GranularityDetails {
		t.Fatalf("view = %+v, want binding to details grant %+v", view, details)
	}
	result := specQuery(t, g, view.ViewID)
	if result.GrantVersion != details.Version || result.Events[0].Details != "secret" || result.Events[0].Title != "roadmap" {
		t.Fatalf("widest view result = %+v", result)
	}

	// A later narrower grant must not move the selection away from details.
	specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityTitle)
	if again, err := g.QueryWithVisibility(view.ViewID); err != nil {
		t.Fatalf("widest view should survive a narrower grant: %v", err)
	} else if again.Events[0].Details != "secret" {
		t.Fatalf("widest view lost details after narrower grant: %+v", again.Events[0])
	}

	// A same-granularity stronger role becomes the new selection and pins a new
	// version; the old view must fail version binding instead of refreshing.
	editorDetails := specGrant(t, g, "cal", "bob", impl.RoleEditor, impl.GranularityDetails)
	if _, err := g.QueryWithVisibility(view.ViewID); !errors.Is(err, impl.ErrViewInvalidated) {
		t.Fatalf("old view after wider-role grant error = %v, want ErrViewInvalidated", err)
	}
	newView := specIssue(t, g, "cal", "bob")
	if newView.GrantID != editorDetails.GrantID {
		t.Fatalf("new view binds %s, want %s", newView.GrantID, editorDetails.GrantID)
	}
}

// TestSpecSameTripleRegrantAdvancesVersion covers behavior 3's version rule.
func TestSpecSameTripleRegrantAdvancesVersion(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "alice")
	specAddEvent(t, g, "cal", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})

	first := specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityBusy)
	firstView := specIssue(t, g, "cal", "bob")

	second, err := g.GrantShare("cal", "bob", impl.RoleViewer, impl.GranularityBusy)
	if err != nil {
		t.Fatalf("same-triple regrant failed: %v", err)
	}
	if second.Version != first.Version+1 || second.GrantID == first.GrantID {
		t.Fatalf("regrant = %+v, first = %+v; want higher version and new record", second, first)
	}
	if _, err := g.QueryWithVisibility(firstView.ViewID); !errors.Is(err, impl.ErrViewInvalidated) {
		t.Fatalf("old view after same-triple regrant error = %v, want ErrViewInvalidated", err)
	}
	newView := specIssue(t, g, "cal", "bob")
	if newView.GrantID != second.GrantID || newView.Version != second.Version {
		t.Fatalf("new view = %+v, want binding %+v", newView, second)
	}
	result := specQuery(t, g, newView.ViewID)
	if result.GrantVersion != second.Version || result.Events[0].Title != "" {
		t.Fatalf("regranted busy view result = %+v", result)
	}
}

// TestSpecExportSnapshotIsDetached covers behavior 11: a started export keeps
// its pruned snapshot and is immune to later mutation/expiry; every new query
// still judges the current authorization.
func TestSpecExportSnapshotIsDetached(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "alice")
	specAddEvent(t, g, "cal", impl.CalendarEvent{EventID: "ev-1", Title: "roadmap", Details: "secret", Busy: true})
	specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityDetails)
	view := specIssue(t, g, "cal", "bob")

	exportSnapshot := specQuery(t, g, view.ViewID)
	if exportSnapshot.Events[0].Details != "secret" {
		t.Fatalf("export snapshot missing details: %+v", exportSnapshot.Events)
	}
	// Tampering with one delivered result must not touch guard storage or the
	// already-held export snapshot: every query returns a detached copy.
	tampered := specQuery(t, g, view.ViewID)
	tampered.Events[0].Title = "mutated"
	tampered.Events = append(tampered.Events, impl.VisibleEvent{EventID: "intruder"})

	again := specQuery(t, g, view.ViewID)
	if len(again.Events) != 1 || again.Events[0].Title != "roadmap" || again.Events[0].Details != "secret" {
		t.Fatalf("guard state leaked snapshot mutation: %+v", again.Events)
	}
	if exportSnapshot.Events[0].Title != "roadmap" || len(exportSnapshot.Events) != 1 {
		t.Fatalf("held export snapshot was affected by tampering: %+v", exportSnapshot.Events)
	}

	// Expiry stops NEW queries through the old view, but the already-started
	// export snapshot remains usable as the data it captured.
	if _, err := g.ExpireShare("cal", "bob"); err != nil {
		t.Fatalf("ExpireShare failed: %v", err)
	}
	if exportSnapshot.Events[0].Details != "secret" || exportSnapshot.Events[0].Title != "roadmap" {
		t.Fatalf("export snapshot changed after expiry: %+v", exportSnapshot.Events)
	}
	if _, err := g.QueryWithVisibility(view.ViewID); !errors.Is(err, impl.ErrViewInvalidated) {
		t.Fatalf("new query after expiry error = %v, want ErrViewInvalidated", err)
	}
}

// TestSpecViewNotFoundAndDenialCodes covers lookup errors and the allowed code.
func TestSpecViewNotFoundAndDenialCodes(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "alice")
	if _, err := g.QueryWithVisibility("view-does-not-exist"); !errors.Is(err, impl.ErrViewNotFound) {
		t.Fatalf("Query missing view error = %v, want ErrViewNotFound", err)
	}
	if _, err := g.ReissueView("view-does-not-exist"); !errors.Is(err, impl.ErrViewNotFound) {
		t.Fatalf("Reissue missing view error = %v, want ErrViewNotFound", err)
	}
	denied, err := g.ExplainDenial("cal", "bob")
	if err != nil || denied.Code != impl.DenialNoGrant {
		t.Fatalf("ExplainDenial before grant = %+v err=%v", denied, err)
	}
	specGrant(t, g, "cal", "bob", impl.RoleViewer, impl.GranularityBusy)
	allowed, err := g.ExplainDenial("cal", "bob")
	if err != nil || allowed.Code != impl.DenialAllowed {
		t.Fatalf("ExplainDenial after grant = %+v err=%v", allowed, err)
	}
}

// TestSpecSubshareChainNarrowingAndSourceRecord exercises the audit page-3
// scenario across a delegation chain and checks the rejection records source.
func TestSpecSubshareChainNarrowingAndSourceRecord(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "alice")
	specAddEvent(t, g, "cal", impl.CalendarEvent{EventID: "ev-1", Title: "agenda", Details: "body", Busy: true})

	// Alice is a details+editor owner-level collaborator.
	specGrant(t, g, "cal", "alice", impl.RoleEditor, impl.GranularityDetails)

	// Alice delegates to the internal partner at title/viewer (narrowed).
	partner, err := g.RegrantSubshare("cal", "alice", "partner", impl.RoleViewer, impl.GranularityTitle)
	if err != nil {
		t.Fatalf("alice->partner narrowed subshare failed: %v", err)
	}
	if partner.DelegatedFrom != "alice" {
		t.Fatalf("partner DelegatedFrom = %q, want alice", partner.DelegatedFrom)
	}

	// The partner tries to hand the same calendar to an outsourcing vendor at
	// details (wider than the partner's title): must be rejected with source.
	_, err = g.RegrantSubshare("cal", "partner", "vendor", impl.RoleViewer, impl.GranularityDetails)
	if !errors.Is(err, impl.ErrSubshareAmplified) {
		t.Fatalf("chain amplification error = %v, want ErrSubshareAmplified", err)
	}
	if !strings.Contains(err.Error(), "source=partner") {
		t.Fatalf("amplification error must record source partner: %v", err)
	}

	// The partner can only narrow further to busy for the vendor.
	vendor, err := g.RegrantSubshare("cal", "partner", "vendor", impl.RoleViewer, impl.GranularityBusy)
	if err != nil {
		t.Fatalf("partner->vendor busy subshare failed: %v", err)
	}
	if vendor.DelegatedFrom != "partner" || vendor.Granularity != impl.GranularityBusy {
		t.Fatalf("vendor grant = %+v", vendor)
	}
	view := specIssue(t, g, "cal", "vendor")
	result := specQuery(t, g, view.ViewID)
	if result.Events[0].Title != "" || result.Events[0].Details != "" || !result.Events[0].Busy {
		t.Fatalf("vendor busy view leaked: %+v", result.Events[0])
	}
}

// TestSpecGrantLimitIncludesSubshareRecords verifies the hard cap counts every
// authorization record, including delegated sub-shares.
func TestSpecGrantLimitIncludesSubshareRecords(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "alice")
	for i := 0; i < impl.MaxGrantsPerCalendar; i++ {
		specGrant(t, g, "cal", fmt.Sprintf("user-%03d", i), impl.RoleViewer, impl.GranularityBusy)
	}
	// user-000 holds an active busy grant, so the source check passes; the cap
	// must still reject the additional sub-share record.
	_, err := g.RegrantSubshare("cal", "user-000", "outsider", impl.RoleViewer, impl.GranularityBusy)
	if !errors.Is(err, impl.ErrGrantLimit) {
		t.Fatalf("subshare over cap error = %v, want ErrGrantLimit", err)
	}
	if _, err := g.GrantShare("cal", "user-over", impl.RoleViewer, impl.GranularityBusy); !errors.Is(err, impl.ErrGrantLimit) {
		t.Fatalf("direct grant over cap error = %v, want ErrGrantLimit", err)
	}
	records, err := g.ListGrantees("cal")
	if err != nil {
		t.Fatalf("ListGrantees failed: %v", err)
	}
	if len(records) != impl.MaxGrantsPerCalendar {
		t.Fatalf("record count = %d, want %d", len(records), impl.MaxGrantsPerCalendar)
	}
}

// TestSpecAuditThreePagesRegression replays the three audit findings end to end.
func TestSpecAuditThreePagesRegression(t *testing.T) {
	g := specGuard(t)
	specMakeCal(t, g, "cal", "owner")
	specAddEvent(t, g, "cal", impl.CalendarEvent{EventID: "ev-1", Title: "Q3 roadmap", Details: "agenda body confidential", Busy: true})

	// Page 1: busy-only partner must never read agenda/body.
	specGrant(t, g, "cal", "partner", impl.RoleViewer, impl.GranularityBusy)
	page1 := specIssue(t, g, "cal", "partner")
	r1 := specQuery(t, g, page1.ViewID)
	if r1.Events[0].Title != "" || r1.Events[0].Details != "" {
		t.Fatalf("page1越权: busy view leaked agenda: %+v", r1.Events[0])
	}

	// Page 2: revoke; the previously open page refresh must fail, not render.
	if revoked, err := g.RevokeShare("cal", "partner"); err != nil || len(revoked) != 1 {
		t.Fatalf("RevokeShare = %+v, %v", revoked, err)
	}
	for refresh := 0; refresh < 3; refresh++ {
		if _, err := g.QueryWithVisibility(page1.ViewID); !errors.Is(err, impl.ErrViewInvalidated) {
			t.Fatalf("page2 refresh %d error = %v, want ErrViewInvalidated", refresh, err)
		}
	}
	if _, err := g.IssueView("cal", "partner"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("page2 re-sign after revoke error = %v, want ErrGrantRevoked", err)
	}

	// Page 3: a fresh title grant to the partner must not let the partner
	// amplify a sub-share to details for the outsourcing vendor.
	specGrant(t, g, "cal", "partner", impl.RoleViewer, impl.GranularityTitle)
	if _, err := g.RegrantSubshare("cal", "partner", "vendor", impl.RoleViewer, impl.GranularityDetails); !errors.Is(err, impl.ErrSubshareAmplified) {
		t.Fatalf("page3 amplification error = %v, want ErrSubshareAmplified", err)
	}
}

// TestSpecConcurrentGrantQueryRace hammers grants, views and listings under the
// race detector. Every successful query must respect the view's fixed field
// boundary; invalidation under concurrency is an expected outcome.
func TestSpecConcurrentGrantQueryRace(t *testing.T) {
	g := specGuard(t)
	const cal = "cal-conc"
	specMakeCal(t, g, cal, "owner")
	for i := 0; i < 5; i++ {
		specAddEvent(t, g, cal, impl.CalendarEvent{
			EventID: fmt.Sprintf("ev-%d", i), Title: fmt.Sprintf("title-%d", i),
			Details: "confidential", Busy: true,
		})
	}
	granularities := []string{impl.GranularityBusy, impl.GranularityTitle, impl.GranularityDetails}

	var wg sync.WaitGroup
	for w := 0; w < 6; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			// Bounded writes keep the hard per-calendar record cap respected.
			for i := 0; i < 9; i++ {
				gran := granularities[(worker+i)%len(granularities)]
				if _, err := g.GrantShare(cal, "bob", impl.RoleViewer, gran); err != nil &&
					!errors.Is(err, impl.ErrGrantLimit) {
					t.Errorf("concurrent GrantShare: %v", err)
					return
				}
			}
		}(w)
	}
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				view, err := g.IssueView(cal, "bob")
				if err != nil {
					if errors.Is(err, impl.ErrNoGrant) || errors.Is(err, impl.ErrGrantRevoked) || errors.Is(err, impl.ErrGrantExpired) || errors.Is(err, impl.ErrGrantLimit) {
						continue
					}
					t.Errorf("concurrent IssueView: %v", err)
					return
				}
				result, err := g.QueryWithVisibility(view.ViewID)
				if err != nil {
					if errors.Is(err, impl.ErrViewInvalidated) {
						continue
					}
					t.Errorf("concurrent Query: %v", err)
					return
				}
				for _, event := range result.Events {
					switch result.Granularity {
					case impl.GranularityBusy:
						if event.Title != "" || event.Details != "" {
							t.Errorf("busy boundary leak: %+v", event)
						}
					case impl.GranularityTitle:
						if event.Details != "" {
							t.Errorf("title boundary leak: %+v", event)
						}
					}
				}
			}
		}()
	}
	for l := 0; l < 4; l++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				records, err := g.ListGrantees(cal)
				if err != nil {
					t.Errorf("concurrent ListGrantees: %v", err)
					return
				}
				seen := make(map[string]bool, len(records))
				for _, record := range records {
					if seen[record.GrantID] {
						t.Errorf("duplicate GrantID %q in listing", record.GrantID)
					}
					seen[record.GrantID] = true
				}
				if _, err := g.CheckVisibility(cal, "bob"); err != nil &&
					!errors.Is(err, impl.ErrNoGrant) && !errors.Is(err, impl.ErrGrantRevoked) && !errors.Is(err, impl.ErrGrantExpired) {
					t.Errorf("concurrent CheckVisibility: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()

	view := specIssue(t, g, cal, "bob")
	if view.Granularity != impl.GranularityDetails || len(view.Fields) != 3 {
		t.Fatalf("final view = %+v, want active details", view)
	}
	result := specQuery(t, g, view.ViewID)
	if len(result.Events) != 5 || result.Events[0].Details != "confidential" {
		t.Fatalf("final result = %+v, want all 5 events with details", result)
	}
}

// TestSpecConcurrentRevokeIsolation verifies that revoking one grantee under
// concurrency never affects another grantee's stable view (behavior 6/12).
func TestSpecConcurrentRevokeIsolation(t *testing.T) {
	g := specGuard(t)
	const cal = "cal-iso"
	specMakeCal(t, g, cal, "owner")
	specAddEvent(t, g, cal, impl.CalendarEvent{EventID: "ev-1", Title: "carol agenda", Details: "carol body", Busy: false})

	carolGrant := specGrant(t, g, cal, "carol", impl.RoleViewer, impl.GranularityDetails)
	carolView := specIssue(t, g, cal, "carol")
	if carolView.GrantID != carolGrant.GrantID {
		t.Fatalf("carol view binding mismatch")
	}
	specGrant(t, g, cal, "bob", impl.RoleViewer, impl.GranularityBusy)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		granularities := []string{impl.GranularityBusy, impl.GranularityTitle, impl.GranularityDetails}
		for i := 0; i < 24; i++ {
			if _, err := g.GrantShare(cal, "bob", impl.RoleViewer, granularities[i%3]); err != nil &&
				!errors.Is(err, impl.ErrGrantLimit) {
				t.Errorf("bob churn grant: %v", err)
				return
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 80; i++ {
			if _, err := g.RevokeShare(cal, "bob"); err != nil {
				t.Errorf("concurrent RevokeShare bob: %v", err)
				return
			}
		}
	}()
	for q := 0; q < 4; q++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 250; i++ {
				result, err := g.QueryWithVisibility(carolView.ViewID)
				if err != nil {
					t.Errorf("carol view affected by bob revoke churn: %v", err)
					return
				}
				if result.Granularity != impl.GranularityDetails || len(result.Events) != 1 ||
					result.Events[0].Title != "carol agenda" || result.Events[0].Details != "carol body" {
					t.Errorf("carol result changed: %+v", result)
					return
				}
			}
		}()
	}
	wg.Wait()
}
