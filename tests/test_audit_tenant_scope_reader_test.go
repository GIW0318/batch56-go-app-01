package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-audit-03"
)

func mustPlanQuery(t *testing.T, r *impl.AuditTenantScopeReader, planID string, tenants []string, from, to int64, version int) impl.QueryPlan {
	t.Helper()
	plan, err := r.PlanQuery(planID, tenants, from, to, version)
	if err != nil {
		t.Fatalf("PlanQuery(%q) failed: %v", planID, err)
	}
	return plan
}

func mustRunPartition(t *testing.T, r *impl.AuditTenantScopeReader, planID, tenant string) impl.PartitionResult {
	t.Helper()
	res, err := r.RunPartition(planID, tenant)
	if err != nil {
		t.Fatalf("RunPartition(%q, %q) failed: %v", planID, tenant, err)
	}
	return res
}

func mustMerge(t *testing.T, r *impl.AuditTenantScopeReader, planID string, at int64) impl.MergedResult {
	t.Helper()
	res, err := r.MergeResults(planID, at)
	if err != nil {
		t.Fatalf("MergeResults(%q) failed: %v", planID, err)
	}
	return res
}

func TestPlanQueryPinsScopeAndRange(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 3)
	r.GrantAccess("t2", 3)

	plan := mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 100, 200, 3)
	if len(plan.Tenants) != 2 || plan.Tenants[0] != "t1" || plan.Tenants[1] != "t2" {
		t.Fatalf("plan tenants = %v, want [t1 t2]", plan.Tenants)
	}
	if plan.From != 100 || plan.To != 200 || plan.CredentialVersion != 3 {
		t.Fatalf("plan = %+v, want range [100,200) at credential version 3", plan)
	}
	if plan.Status != impl.PlanStatusAccepted {
		t.Fatalf("plan status = %q, want %q", plan.Status, impl.PlanStatusAccepted)
	}
}

func TestPlanQueryRejectsTooManyTenants(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(2)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.GrantAccess("t3", 1)

	if _, err := r.PlanQuery("q1", []string{"t1", "t2", "t3"}, 0, 10, 1); !errors.Is(err, impl.ErrTenantLimitExceeded) {
		t.Fatalf("PlanQuery error = %v, want %v", err, impl.ErrTenantLimitExceeded)
	}
}

func TestPlanQueryFreezesCredentialVersion(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{{Tenant: "t1", Seq: 1, At: 10}})
	plan := mustPlanQuery(t, r, "q1", []string{"t1"}, 0, 100, 1)

	r.GrantAccess("t1", 2)
	if len(plan.Tenants) != 1 || plan.CredentialVersion != 1 {
		t.Fatalf("plan after regrant = %+v, want the accepted version 1 scope", plan)
	}
	res := mustRunPartition(t, r, "q1", "t1")
	if res.Status != impl.PartitionOK || len(res.Entries) != 1 {
		t.Fatalf("partition after regrant = %+v, want ok with one entry", res)
	}
}

func TestUnauthorizedTenantOmittedFromMergedResult(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{{Tenant: "t1", Seq: 1, At: 10}})
	r.AddChainEntries("t2", []impl.ChainEntry{{Tenant: "t2", Seq: 2, At: 20}})

	plan := mustPlanQuery(t, r, "q1", []string{"t1", "t2", "t3"}, 0, 100, 1)
	if len(plan.Tenants) != 2 {
		t.Fatalf("plan tenants = %v, want only the two authorized tenants", plan.Tenants)
	}
	mustRunPartition(t, r, "q1", "t1")
	mustRunPartition(t, r, "q1", "t2")
	merged := mustMerge(t, r, "q1", 30)
	if len(merged.Tenants) != 2 {
		t.Fatalf("merged tenants = %v, want two", merged.Tenants)
	}
	if merged.Completeness != impl.CompletenessPartial {
		t.Fatalf("completeness = %q, want %q", merged.Completeness, impl.CompletenessPartial)
	}
	if len(merged.Entries) != 2 {
		t.Fatalf("merged entries = %d, want 2", len(merged.Entries))
	}
	seen := map[string]bool{}
	for _, e := range merged.Entries {
		seen[e.Tenant] = true
	}
	if !seen["t1"] || !seen["t2"] || len(seen) != 2 {
		t.Fatalf("merged entry tenants = %v, want exactly t1 and t2", seen)
	}
}

func TestExplainScopeNamesReason(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t3", 2)
	mustPlanQuery(t, r, "q1", []string{"t1", "t2", "t3"}, 0, 10, 1)

	cases := []struct {
		tenant string
		want   string
	}{
		{"t1", impl.ScopeInScope},
		{"t2", impl.ScopeNoGrant},
		{"t3", impl.ScopeCredentialMismatch},
		{"t9", impl.ScopeNotRequested},
	}
	for _, c := range cases {
		got, err := r.ExplainScope("q1", c.tenant)
		if err != nil {
			t.Fatalf("ExplainScope(%q) failed: %v", c.tenant, err)
		}
		if got != c.want {
			t.Fatalf("ExplainScope(%q) = %q, want %q", c.tenant, got, c.want)
		}
	}
}

func TestPartitionFailureRecordsGapOnly(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{{Tenant: "t1", Seq: 1, At: 10}})
	r.FailPartition("t2", "store_timeout")
	mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 0, 100, 1)

	first := mustRunPartition(t, r, "q1", "t1")
	if first.Status != impl.PartitionOK {
		t.Fatalf("t1 status = %q, want ok", first.Status)
	}
	second := mustRunPartition(t, r, "q1", "t2")
	if second.Status != impl.PartitionGap || second.Reason != "store_timeout" {
		t.Fatalf("t2 partition = %+v, want a gap with reason store_timeout", second)
	}
	gaps := r.GetGaps("q1")
	if len(gaps) != 1 || gaps[0].Tenant != "t2" || gaps[0].Reason != "store_timeout" {
		t.Fatalf("gaps = %+v, want one gap for t2", gaps)
	}
}

func TestMergeMarksPartialOnGap(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{{Tenant: "t1", Seq: 1, At: 10}})
	r.FailPartition("t2", "chain_offline")
	mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 0, 100, 1)
	mustRunPartition(t, r, "q1", "t1")
	mustRunPartition(t, r, "q1", "t2")

	merged := mustMerge(t, r, "q1", 50)
	if merged.Completeness != impl.CompletenessPartial {
		t.Fatalf("completeness = %q, want partial", merged.Completeness)
	}
	if len(merged.Entries) != 1 || merged.Entries[0].Tenant != "t1" {
		t.Fatalf("merged entries = %+v, want only t1", merged.Entries)
	}
	if len(merged.Gaps) != 1 || merged.Gaps[0].Tenant != "t2" || merged.Gaps[0].Reason != "chain_offline" {
		t.Fatalf("merged gaps = %+v, want one gap for t2", merged.Gaps)
	}
}

func TestMergeFailsWhenPartitionsIncomplete(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 0, 100, 1)
	mustRunPartition(t, r, "q1", "t1")

	if _, err := r.MergeResults("q1", 10); !errors.Is(err, impl.ErrPartitionsIncomplete) {
		t.Fatalf("MergeResults error = %v, want %v", err, impl.ErrPartitionsIncomplete)
	}
}

func TestMergeOrdersEntriesByChainSeq(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{
		{Tenant: "t1", Seq: 1, At: 10},
		{Tenant: "t1", Seq: 3, At: 30},
	})
	r.AddChainEntries("t2", []impl.ChainEntry{
		{Tenant: "t2", Seq: 2, At: 20},
		{Tenant: "t2", Seq: 4, At: 40},
	})
	mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 0, 100, 1)
	mustRunPartition(t, r, "q1", "t1")
	mustRunPartition(t, r, "q1", "t2")

	merged := mustMerge(t, r, "q1", 50)
	if len(merged.Entries) != 4 {
		t.Fatalf("merged entries = %d, want 4", len(merged.Entries))
	}
	want := []int64{1, 2, 3, 4}
	for i, seq := range want {
		if merged.Entries[i].Seq != seq {
			t.Fatalf("merged seq at %d = %d, want %d (full order %+v)", i, merged.Entries[i].Seq, seq, merged.Entries)
		}
	}
}

func TestPartitionFiltersByTimeRange(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{
		{Tenant: "t1", Seq: 1, At: 5},
		{Tenant: "t1", Seq: 2, At: 15},
		{Tenant: "t1", Seq: 3, At: 25},
	})
	mustPlanQuery(t, r, "q1", []string{"t1"}, 10, 20, 1)

	res := mustRunPartition(t, r, "q1", "t1")
	if len(res.Entries) != 1 || res.Entries[0].Seq != 2 {
		t.Fatalf("range-filtered entries = %+v, want only seq 2 at time 15", res.Entries)
	}
}

func TestAccessRecordIsIdempotentPerPlanAndTenant(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{{Tenant: "t1", Seq: 1, At: 10}})
	r.AddChainEntries("t2", []impl.ChainEntry{{Tenant: "t2", Seq: 2, At: 20}})
	mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 0, 100, 1)
	mustRunPartition(t, r, "q1", "t1")
	mustRunPartition(t, r, "q1", "t2")

	first := mustMerge(t, r, "q1", 30)
	second := mustMerge(t, r, "q1", 40)
	if first.Completeness != second.Completeness {
		t.Fatalf("replayed merge completeness = %q, want %q", second.Completeness, first.Completeness)
	}
	for _, tenant := range []string{"t1", "t2"} {
		if log := r.AccessLog(tenant); len(log) != 1 {
			t.Fatalf("access log for %q = %+v, want exactly one entry", tenant, log)
		}
	}
}

func TestAccessAppendFailureRollsBackAll(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{{Tenant: "t1", Seq: 1, At: 10}})
	r.AddChainEntries("t2", []impl.ChainEntry{{Tenant: "t2", Seq: 2, At: 20}})
	mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 0, 100, 1)
	mustRunPartition(t, r, "q1", "t1")
	mustRunPartition(t, r, "q1", "t2")
	r.FailAccessAppend("t2", "ledger_down")

	if _, err := r.MergeResults("q1", 30); !errors.Is(err, impl.ErrAccessRecordFailed) {
		t.Fatalf("MergeResults error = %v, want %v", err, impl.ErrAccessRecordFailed)
	}
	if log := r.AccessLog("t1"); len(log) != 0 {
		t.Fatalf("access log for t1 = %+v, want empty after rollback", log)
	}
	if log := r.AccessLog("t2"); len(log) != 0 {
		t.Fatalf("access log for t2 = %+v, want empty", log)
	}
}

func TestCancelPreventsPendingPartitions(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	r.GrantAccess("t2", 1)
	r.AddChainEntries("t1", []impl.ChainEntry{{Tenant: "t1", Seq: 1, At: 10}})
	mustPlanQuery(t, r, "q1", []string{"t1", "t2"}, 0, 100, 1)
	mustRunPartition(t, r, "q1", "t1")

	if err := r.Cancel("q1"); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	if _, err := r.RunPartition("q1", "t2"); !errors.Is(err, impl.ErrPlanCanceled) {
		t.Fatalf("RunPartition after cancel error = %v, want %v", err, impl.ErrPlanCanceled)
	}
	parts := r.ListPartitions("q1")
	if len(parts) != 2 {
		t.Fatalf("partitions = %+v, want two", parts)
	}
	status := map[string]string{}
	for _, p := range parts {
		status[p.Tenant] = p.Status
	}
	if status["t1"] != impl.PartitionOK || status["t2"] != impl.PartitionCanceled {
		t.Fatalf("partition statuses = %v, want t1 ok and t2 canceled", status)
	}
}

func TestDuplicatePlanRejected(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	mustPlanQuery(t, r, "q1", []string{"t1"}, 0, 10, 1)
	if _, err := r.PlanQuery("q1", []string{"t1"}, 0, 20, 1); !errors.Is(err, impl.ErrDuplicatePlan) {
		t.Fatalf("duplicate PlanQuery error = %v, want %v", err, impl.ErrDuplicatePlan)
	}
}

func TestConcurrentRecordAccessWritesOnce(t *testing.T) {
	r := impl.NewAuditTenantScopeReader(5)
	r.GrantAccess("t1", 1)
	mustPlanQuery(t, r, "q1", []string{"t1"}, 0, 10, 1)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.RecordAccess("q1", "t1", 7); err != nil {
				t.Errorf("concurrent RecordAccess failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if log := r.AccessLog("t1"); len(log) != 1 {
		t.Fatalf("access log = %+v, want exactly one entry", log)
	}
}
