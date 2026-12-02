package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-audit-07"
)

func auditEntry(id string, at int64, operator string, roles []string) impl.AuditEntry {
	return impl.AuditEntry{
		ID:         id,
		At:         at,
		Operator:   operator,
		Action:     "update",
		Target:     "doc-" + id,
		AuthRoles:  roles,
		AuthDigest: impl.RolesDigest(roles),
	}
}

func openReplay(t *testing.T, insp *impl.AuditReplayInspector, from, to int64, mode string) *impl.ReplaySession {
	t.Helper()
	session, err := insp.OpenReplay(from, to, mode, "auditor-1")
	if err != nil {
		t.Fatalf("OpenReplay(%d, %d, %s): %v", from, to, mode, err)
	}
	if session == nil {
		t.Fatalf("OpenReplay(%d, %d, %s) returned nil session", from, to, mode)
	}
	return session
}

func TestOpenReplayRejectsInvalidInputs(t *testing.T) {
	insp := impl.NewAuditReplayInspector(nil)
	if _, err := insp.OpenReplay(20, 10, impl.ModeStrict, "auditor-1"); !errors.Is(err, impl.ErrInvalidInterval) {
		t.Fatalf("reversed interval error = %v, want ErrInvalidInterval", err)
	}
	if _, err := insp.OpenReplay(10, 20, impl.ModeStrict, ""); !errors.Is(err, impl.ErrEmptyOperator) {
		t.Fatalf("empty operator error = %v, want ErrEmptyOperator", err)
	}
	if _, err := insp.OpenReplay(10, 20, "audit", "auditor-1"); !errors.Is(err, impl.ErrInvalidMode) {
		t.Fatalf("unknown mode error = %v, want ErrInvalidMode", err)
	}
}

func TestOpenReplayRejectsOversizedInterval(t *testing.T) {
	entries := make([]impl.AuditEntry, 0, impl.MaxReplayEntries+1)
	for i := 0; i < impl.MaxReplayEntries+1; i++ {
		entries = append(entries, auditEntry("e", int64(i+1), "alice", []string{"ops"}))
	}
	insp := impl.NewAuditReplayInspector(entries)
	if _, err := insp.OpenReplay(0, 1_000_000, impl.ModeStrict, "auditor-1"); !errors.Is(err, impl.ErrIntervalTooLarge) {
		t.Fatalf("oversized interval error = %v, want ErrIntervalTooLarge", err)
	}
}

func TestOpenReplayReturnsAcceptedSession(t *testing.T) {
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		auditEntry("e2", 150, "bob", []string{"ops"}),
		auditEntry("e3", 200, "alice", []string{"ops"}),
		auditEntry("e4", 300, "carol", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 200, impl.ModeStrict)
	if session.State != impl.SessionAccepted {
		t.Fatalf("session state = %q, want %q", session.State, impl.SessionAccepted)
	}
	if session.Total != 3 {
		t.Fatalf("session total = %d, want 3", session.Total)
	}
	if session.Mode != impl.ModeStrict || session.Operator != "auditor-1" {
		t.Fatalf("session mode/operator = %q/%q", session.Mode, session.Operator)
	}
	stored, ok := insp.GetSession(session.ID)
	if !ok || stored.Total != 3 {
		t.Fatalf("GetSession(%q) = %+v, %v", session.ID, stored, ok)
	}
}

func TestStepReplayAdvancesInOrder(t *testing.T) {
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		auditEntry("e2", 150, "bob", []string{"ops"}),
		auditEntry("e3", 200, "alice", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 200, impl.ModeLoose)
	for _, want := range []string{"e1", "e2", "e3"} {
		step, err := insp.StepReplay(session.ID)
		if err != nil {
			t.Fatalf("StepReplay(%s): %v", session.ID, err)
		}
		if step.EntryID != want {
			t.Fatalf("StepReplay returned %q, want %q", step.EntryID, want)
		}
		if !step.Executed {
			t.Fatalf("StepReplay(%s) did not execute", want)
		}
	}
	if _, err := insp.StepReplay(session.ID); !errors.Is(err, impl.ErrReplayComplete) {
		t.Fatalf("StepReplay past the end error = %v, want ErrReplayComplete", err)
	}
}

func TestStepReplayRejectsClosedSession(t *testing.T) {
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 200, impl.ModeLoose)
	if _, err := insp.CloseReplay(session.ID); err != nil {
		t.Fatalf("CloseReplay: %v", err)
	}
	if _, err := insp.StepReplay(session.ID); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("StepReplay on closed session error = %v, want ErrSessionClosed", err)
	}
}

func TestRunLooseExecutesAllEntries(t *testing.T) {
	broken := auditEntry("e2", 150, "bob", []string{"ops"})
	broken.AuthRoles = []string{"ops", "admin"}
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		broken,
		auditEntry("e3", 200, "carol", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 200, impl.ModeLoose)
	report, err := insp.RunStrict(session.ID)
	if err != nil {
		t.Fatalf("RunStrict(loose): %v", err)
	}
	if report.Executed != 3 || report.Violations != 0 {
		t.Fatalf("loose report = %+v, want 3 executed and 0 violations", report)
	}
}

func TestRunStrictFlagsDigestMismatch(t *testing.T) {
	bad1 := auditEntry("e2", 150, "bob", []string{"ops"})
	bad1.AuthRoles = []string{"ops", "admin"}
	bad2 := auditEntry("e4", 250, "dave", []string{"finance"})
	bad2.AuthDigest = impl.RolesDigest([]string{"finance", "admin"})
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		bad1,
		auditEntry("e3", 200, "carol", []string{"ops"}),
		bad2,
	})
	session := openReplay(t, insp, 100, 300, impl.ModeStrict)
	report, err := insp.RunStrict(session.ID)
	if err != nil {
		t.Fatalf("RunStrict(strict): %v", err)
	}
	if report.Executed != 2 {
		t.Fatalf("executed = %d, want 2", report.Executed)
	}
	if report.Violations != 2 {
		t.Fatalf("violations = %d, want 2", report.Violations)
	}
}

func TestStrictUsesEntrySnapshotNotCurrentRoles(t *testing.T) {
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		auditEntry("e2", 150, "alice", []string{"ops", "auditor"}),
	})
	insp.SetRoles("alice", []string{"guest"})
	session := openReplay(t, insp, 100, 200, impl.ModeStrict)
	report, err := insp.RunStrict(session.ID)
	if err != nil {
		t.Fatalf("RunStrict: %v", err)
	}
	if report.Violations != 0 {
		t.Fatalf("violations = %d, want 0: historical snapshots must not be judged by current roles", report.Violations)
	}
	if report.Executed != 2 {
		t.Fatalf("executed = %d, want 2", report.Executed)
	}
}

func TestListViolationsReportsEntries(t *testing.T) {
	bad1 := auditEntry("e2", 150, "bob", []string{"ops"})
	bad1.AuthRoles = []string{"ops", "admin"}
	bad2 := auditEntry("e3", 200, "carol", []string{"ops"})
	bad2.AuthDigest = impl.RolesDigest([]string{"ops", "admin"})
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		bad1,
		bad2,
	})
	session := openReplay(t, insp, 100, 300, impl.ModeStrict)
	if _, err := insp.RunStrict(session.ID); err != nil {
		t.Fatalf("RunStrict: %v", err)
	}
	violations := insp.ListViolations(session.ID)
	if len(violations) != 2 {
		t.Fatalf("violation count = %d, want 2", len(violations))
	}
	if violations[0].EntryID != "e2" || violations[1].EntryID != "e3" {
		t.Fatalf("violation order = %q, %q; want e2, e3", violations[0].EntryID, violations[1].EntryID)
	}
	for _, v := range violations {
		if v.Reason == "" {
			t.Fatalf("violation for %s has no reason", v.EntryID)
		}
		if v.Operator == "" {
			t.Fatalf("violation for %s has no operator", v.EntryID)
		}
	}
}

func TestListTimelineMarksOutcomes(t *testing.T) {
	bad := auditEntry("e2", 150, "bob", []string{"ops"})
	bad.AuthRoles = []string{"ops", "admin"}
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		bad,
		auditEntry("e3", 200, "carol", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 300, impl.ModeStrict)
	if _, err := insp.RunStrict(session.ID); err != nil {
		t.Fatalf("RunStrict: %v", err)
	}
	timeline := insp.ListTimeline(session.ID)
	if len(timeline) != 3 {
		t.Fatalf("timeline length = %d, want 3", len(timeline))
	}
	wantOutcomes := []string{impl.OutcomeExecuted, impl.OutcomeSkipped, impl.OutcomeExecuted}
	for i, item := range timeline {
		if item.Outcome != wantOutcomes[i] {
			t.Fatalf("timeline[%d] outcome = %q, want %q", i, item.Outcome, wantOutcomes[i])
		}
		if item.EntryID == "" || item.Action == "" {
			t.Fatalf("timeline[%d] is missing entry data: %+v", i, item)
		}
	}
}

func TestReplayKeepsBusinessChainReadOnly(t *testing.T) {
	bad := auditEntry("e2", 150, "bob", []string{"ops"})
	bad.AuthRoles = []string{"ops", "admin"}
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		bad,
		auditEntry("e3", 200, "carol", []string{"ops"}),
	})
	before := insp.BusinessChain()
	if len(before) != 3 {
		t.Fatalf("initial chain length = %d, want 3", len(before))
	}
	session := openReplay(t, insp, 100, 300, impl.ModeStrict)
	if _, err := insp.RunStrict(session.ID); err != nil {
		t.Fatalf("RunStrict: %v", err)
	}
	after := insp.BusinessChain()
	if len(after) != 3 {
		t.Fatalf("chain length after replay = %d, want 3", len(after))
	}
	for i, entry := range after {
		if entry.ID != before[i].ID || entry.Action != before[i].Action {
			t.Fatalf("chain entry %d changed during replay: %+v", i, entry)
		}
		if entry.Action == "replay_settlement" {
			t.Fatalf("replay wrote a settlement before the session was closed")
		}
	}
}

func TestCloseReplayAppendsOneSettlement(t *testing.T) {
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		auditEntry("e2", 150, "bob", []string{"ops"}),
		auditEntry("e3", 200, "carol", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 200, impl.ModeStrict)
	if _, err := insp.RunStrict(session.ID); err != nil {
		t.Fatalf("RunStrict: %v", err)
	}
	settlement, err := insp.CloseReplay(session.ID)
	if err != nil {
		t.Fatalf("CloseReplay: %v", err)
	}
	if settlement.Total != 3 || settlement.Executed != 3 || settlement.Violations != 0 {
		t.Fatalf("settlement counts = %+v, want total 3 executed 3 violations 0", settlement)
	}
	if settlement.Mode != impl.ModeStrict {
		t.Fatalf("settlement mode = %q, want %q", settlement.Mode, impl.ModeStrict)
	}
	chain := insp.BusinessChain()
	if len(chain) != 4 {
		t.Fatalf("chain length after close = %d, want 4", len(chain))
	}
	if chain[3].Action != "replay_settlement" || chain[3].Target != session.ID {
		t.Fatalf("last chain entry = %+v, want one replay_settlement for %s", chain[3], session.ID)
	}
	stored, ok := insp.GetSession(session.ID)
	if !ok || stored.State != impl.SessionSettled {
		t.Fatalf("closed session = %+v, %v; want state %q", stored, ok, impl.SessionSettled)
	}
}

func TestCloseReplayUnknownSession(t *testing.T) {
	insp := impl.NewAuditReplayInspector(nil)
	if _, err := insp.CloseReplay("missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("CloseReplay(unknown) error = %v, want ErrSessionNotFound", err)
	}
	if _, ok := insp.GetSession("missing"); ok {
		t.Fatalf("GetSession(unknown) reported a session")
	}
}

func TestAbortReplayStopsSession(t *testing.T) {
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		auditEntry("e2", 150, "bob", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 200, impl.ModeLoose)
	if _, err := insp.StepReplay(session.ID); err != nil {
		t.Fatalf("StepReplay: %v", err)
	}
	if _, err := insp.AbortReplay(session.ID); err != nil {
		t.Fatalf("AbortReplay: %v", err)
	}
	stored, ok := insp.GetSession(session.ID)
	if !ok || stored.State != impl.SessionAborted {
		t.Fatalf("aborted session = %+v, %v; want state %q", stored, ok, impl.SessionAborted)
	}
	if _, err := insp.StepReplay(session.ID); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("StepReplay after abort error = %v, want ErrSessionClosed", err)
	}
}

func TestRunStrictTwiceDoesNotReexecute(t *testing.T) {
	insp := impl.NewAuditReplayInspector([]impl.AuditEntry{
		auditEntry("e1", 100, "alice", []string{"ops"}),
		auditEntry("e2", 150, "bob", []string{"ops"}),
		auditEntry("e3", 200, "carol", []string{"ops"}),
	})
	session := openReplay(t, insp, 100, 200, impl.ModeStrict)
	first, err := insp.RunStrict(session.ID)
	if err != nil {
		t.Fatalf("first RunStrict: %v", err)
	}
	if first.Executed != 3 {
		t.Fatalf("first report executed = %d, want 3", first.Executed)
	}
	second, err := insp.RunStrict(session.ID)
	if err != nil {
		t.Fatalf("second RunStrict: %v", err)
	}
	if second.Executed != 0 {
		t.Fatalf("second report executed = %d, want 0", second.Executed)
	}
	if second.Violations != 0 {
		t.Fatalf("second report violations = %d, want 0", second.Violations)
	}
}
