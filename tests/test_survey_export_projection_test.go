package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-survey-10"
)

func newSurveyGuard(t *testing.T, threshold int) *impl.SurveyExportProjectionGuard {
	t.Helper()
	guard := impl.NewExportGuard(threshold)
	if guard == nil {
		t.Fatalf("NewExportGuard(%d) returned nil", threshold)
	}
	return guard
}

func mustApplyPolicy(t *testing.T, guard *impl.SurveyExportProjectionGuard, policy impl.FieldPolicy) {
	t.Helper()
	if err := guard.ApplyFieldPolicy(policy); err != nil {
		t.Fatalf("ApplyFieldPolicy(%+v) failed: %v", policy, err)
	}
}

func basePolicies(t *testing.T, guard *impl.SurveyExportProjectionGuard) {
	t.Helper()
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "phone", Kind: impl.KindBucket, BucketDigits: 3})
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "salary", Kind: impl.KindRange, RangeStep: 5000})
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "region", Kind: impl.KindPlain})
}

func phoneRows() []impl.ExportRow {
	return []impl.ExportRow{
		{Group: "g1", Values: map[string]string{"phone": "13800001234", "salary": "12000", "region": "华东"}},
		{Group: "g1", Values: map[string]string{"phone": "13900005678", "salary": "14999", "region": "华东"}},
		{Group: "g1", Values: map[string]string{"phone": "13700009012", "salary": "6000", "region": "华东"}},
		{Group: "g2", Values: map[string]string{"phone": "13600003456", "salary": "8000", "region": "华南"}},
		{Group: "g2", Values: map[string]string{"phone": "13500007890", "salary": "9000", "region": "华南"}},
	}
}

func mustAcceptExport(t *testing.T, guard *impl.SurveyExportProjectionGuard, req impl.ExportRequest) impl.ExportState {
	t.Helper()
	state, err := guard.RequestExport(req)
	if err != nil {
		t.Fatalf("RequestExport(%q) failed: %v", req.RequestID, err)
	}
	return state
}

func mustGenerateExport(t *testing.T, guard *impl.SurveyExportProjectionGuard, requestID string) impl.ExportState {
	t.Helper()
	state, err := guard.GenerateExport(requestID)
	if err != nil {
		t.Fatalf("GenerateExport(%q) failed: %v", requestID, err)
	}
	return state
}

func TestApplyFieldPolicyRejectsUnknownKindAndEmptyField(t *testing.T) {
	guard := newSurveyGuard(t, 3)
	if err := guard.ApplyFieldPolicy(impl.FieldPolicy{Field: "phone", Kind: "blur"}); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidPolicy", err)
	}
	if err := guard.ApplyFieldPolicy(impl.FieldPolicy{Field: "", Kind: impl.KindPlain}); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("empty field error = %v, want ErrInvalidPolicy", err)
	}
}

func TestApplyFieldPolicyRejectsMissingProjectionParams(t *testing.T) {
	guard := newSurveyGuard(t, 3)
	if err := guard.ApplyFieldPolicy(impl.FieldPolicy{Field: "phone", Kind: impl.KindBucket}); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("bucket without digits error = %v, want ErrInvalidPolicy", err)
	}
	if err := guard.ApplyFieldPolicy(impl.FieldPolicy{Field: "salary", Kind: impl.KindRange}); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("range without step error = %v, want ErrInvalidPolicy", err)
	}
}

func TestRequestExportRejectsFieldWithoutPolicy(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "region", Kind: impl.KindPlain})
	_, err := guard.RequestExport(impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"phone"},
		Rows:      []impl.ExportRow{{Group: "g1", Values: map[string]string{"phone": "13800001234"}}},
	})
	if !errors.Is(err, impl.ErrUnknownPolicyField) {
		t.Fatalf("missing policy error = %v, want ErrUnknownPolicyField", err)
	}
	if got := len(guard.ListExports("")); got != 0 {
		t.Fatalf("export count after rejected request = %d, want 0", got)
	}
}

func TestRequestExportBucketsPhone(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "phone", Kind: impl.KindBucket, BucketDigits: 3})
	req := impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"phone"},
		Rows:      []impl.ExportRow{{Group: "g1", Values: map[string]string{"phone": "13800001234"}}},
	}
	mustAcceptExport(t, guard, req)
	mustGenerateExport(t, guard, "req-1")
	rows, err := guard.ExportRows("req-1")
	if err != nil {
		t.Fatalf("ExportRows failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("row count = %d, want 1", len(rows))
	}
	if got := rows[0].Values["phone"]; got != "138********" {
		t.Fatalf("bucketed phone = %q, want %q", got, "138********")
	}
	for _, row := range rows {
		for _, value := range row.Values {
			if value == "13800001234" {
				t.Fatalf("full phone leaked into export")
			}
		}
	}
}

func TestRequestExportRangesSalary(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "salary", Kind: impl.KindRange, RangeStep: 5000})
	req := impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"salary"},
		Rows: []impl.ExportRow{
			{Group: "g1", Values: map[string]string{"salary": "12000"}},
			{Group: "g1", Values: map[string]string{"salary": "14999"}},
		},
	}
	mustAcceptExport(t, guard, req)
	mustGenerateExport(t, guard, "req-1")
	rows, err := guard.ExportRows("req-1")
	if err != nil {
		t.Fatalf("ExportRows failed: %v", err)
	}
	if got := rows[0].Values["salary"]; got != "[10000,15000)" {
		t.Fatalf("12000 range = %q, want %q", got, "[10000,15000)")
	}
	note, err := guard.ExplainRedaction("req-1", "salary")
	if err != nil {
		t.Fatalf("ExplainRedaction failed: %v", err)
	}
	if note.Kind != impl.KindRange {
		t.Fatalf("explained kind = %q, want %q", note.Kind, impl.KindRange)
	}
}

func TestRequestExportRejectsNonNumericRangeValue(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "salary", Kind: impl.KindRange, RangeStep: 5000})
	_, err := guard.RequestExport(impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"salary"},
		Rows:      []impl.ExportRow{{Group: "g1", Values: map[string]string{"salary": "n/a"}}},
	})
	if !errors.Is(err, impl.ErrInvalidFieldValue) {
		t.Fatalf("non numeric range error = %v, want ErrInvalidFieldValue", err)
	}
}

func TestRequestExportSuppressesSmallGroupEntirely(t *testing.T) {
	guard := newSurveyGuard(t, 3)
	basePolicies(t, guard)
	state := mustAcceptExport(t, guard, impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"phone", "region"},
		Rows:      phoneRows(),
	})
	if state.Groups != 1 || state.Suppressed != 1 {
		t.Fatalf("groups/suppressed = %d/%d, want 1/1", state.Groups, state.Suppressed)
	}
	mustGenerateExport(t, guard, "req-1")
	rows, err := guard.ExportRows("req-1")
	if err != nil {
		t.Fatalf("ExportRows failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("published group count = %d, want 1", len(rows))
	}
	if rows[0].Group != "g1" || rows[0].Members != 3 {
		t.Fatalf("published row = %+v, want g1 with 3 members", rows[0])
	}
	for _, row := range rows {
		if row.Group == "g2" {
			t.Fatalf("small group g2 leaked into export")
		}
	}
}

func TestSuppressSmallGroupsKeepsThresholdGroup(t *testing.T) {
	rows := []impl.ProjectedRow{
		{Group: "a", Members: 3, Values: map[string]string{}},
		{Group: "b", Members: 2, Values: map[string]string{}},
		{Group: "c", Members: 1, Values: map[string]string{}},
	}
	kept := impl.SuppressSmallGroups(rows, 3)
	if len(kept) != 1 || kept[0].Group != "a" {
		t.Fatalf("threshold 3 kept = %+v, want only group a", kept)
	}
	kept = impl.SuppressSmallGroups(rows, 2)
	if len(kept) != 2 || kept[0].Group != "a" || kept[1].Group != "b" {
		t.Fatalf("threshold 2 kept = %+v, want groups a and b", kept)
	}
}

func TestPolicyFrozenAtRequestTime(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "phone", Kind: impl.KindBucket, BucketDigits: 3})
	req := impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"phone"},
		Rows:      []impl.ExportRow{{Group: "g1", Values: map[string]string{"phone": "13800001234"}}},
	}
	state := mustAcceptExport(t, guard, req)
	mustGenerateExport(t, guard, "req-1")
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "phone", Kind: impl.KindPlain})

	rows, err := guard.ExportRows("req-1")
	if err != nil {
		t.Fatalf("ExportRows failed: %v", err)
	}
	if got := rows[0].Values["phone"]; got != "138********" {
		t.Fatalf("frozen phone = %q, want %q", got, "138********")
	}
	policies, err := guard.GetExportPolicy("req-1")
	if err != nil {
		t.Fatalf("GetExportPolicy failed: %v", err)
	}
	if len(policies) != 1 || policies[0].Kind != impl.KindBucket || policies[0].BucketDigits != 3 {
		t.Fatalf("frozen policy = %+v, want bucket with 3 digits", policies)
	}
	note, err := guard.ExplainRedaction("req-1", "phone")
	if err != nil {
		t.Fatalf("ExplainRedaction failed: %v", err)
	}
	if note.PolicyVersion != state.PolicyVersion || note.Kind != impl.KindBucket {
		t.Fatalf("note = %+v, want version %d and kind bucket", note, state.PolicyVersion)
	}

	guard2 := newSurveyGuard(t, 1)
	mustApplyPolicy(t, guard2, impl.FieldPolicy{Field: "phone", Kind: impl.KindPlain})
	mustAcceptExport(t, guard2, impl.ExportRequest{
		RequestID: "req-2",
		Role:      "analyst",
		Fields:    []string{"phone"},
		Rows:      []impl.ExportRow{{Group: "g1", Values: map[string]string{"phone": "13800001234"}}},
	})
	mustGenerateExport(t, guard2, "req-2")
	fresh, err := guard2.ExportRows("req-2")
	if err != nil {
		t.Fatalf("ExportRows for new policy failed: %v", err)
	}
	if got := fresh[0].Values["phone"]; got != "13800001234" {
		t.Fatalf("new export phone = %q, want plain value", got)
	}
}

func TestExportLookupsRejectUnknownRequest(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	if _, err := guard.GetExportPolicy("missing"); !errors.Is(err, impl.ErrExportNotFound) {
		t.Fatalf("policy lookup error = %v, want ErrExportNotFound", err)
	}
	if _, err := guard.ExportRows("missing"); !errors.Is(err, impl.ErrExportNotFound) {
		t.Fatalf("rows lookup error = %v, want ErrExportNotFound", err)
	}
	if _, err := guard.ExplainRedaction("missing", "phone"); !errors.Is(err, impl.ErrExportNotFound) {
		t.Fatalf("explain lookup error = %v, want ErrExportNotFound", err)
	}
}

func TestRequestAndGenerateAreIdempotent(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	basePolicies(t, guard)
	req := impl.ExportRequest{
		RequestID: "req-1",
		Role:      "viewer",
		Fields:    []string{"phone", "region"},
		Rows:      phoneRows()[:3],
	}
	first := mustAcceptExport(t, guard, req)
	second := mustAcceptExport(t, guard, req)
	if first != second {
		t.Fatalf("repeated request = %+v, want %+v", second, first)
	}
	if got := len(guard.ListExports("")); got != 1 {
		t.Fatalf("export count after duplicate request = %d, want 1", got)
	}
	firstFile := mustGenerateExport(t, guard, "req-1")
	secondFile := mustGenerateExport(t, guard, "req-1")
	if firstFile.FileID == "" || firstFile.FileID != secondFile.FileID {
		t.Fatalf("file ids = %q/%q, want one non-empty id", firstFile.FileID, secondFile.FileID)
	}
	if got := len(guard.ListExports("")); got != 1 {
		t.Fatalf("export count after duplicate generate = %d, want 1", got)
	}

	other := impl.ExportRequest{RequestID: "req-2", Role: "auditor", Fields: []string{"region"}, Rows: phoneRows()[:3]}
	mustAcceptExport(t, guard, other)
	all := guard.ListExports("")
	if len(all) != 2 || all[0].RequestID != "req-1" || all[1].RequestID != "req-2" {
		t.Fatalf("exports = %+v, want req-1 then req-2", all)
	}
	if viewers := guard.ListExports("viewer"); len(viewers) != 1 || viewers[0].RequestID != "req-1" {
		t.Fatalf("viewer exports = %+v, want only req-1", viewers)
	}
}

func TestRoleProjectionOmitsDisallowedField(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "salary", Kind: impl.KindRange, RangeStep: 5000, AllowedRoles: []string{"analyst"}})
	mustApplyPolicy(t, guard, impl.FieldPolicy{Field: "region", Kind: impl.KindPlain})
	mustAcceptExport(t, guard, impl.ExportRequest{
		RequestID: "req-1",
		Role:      "viewer",
		Fields:    []string{"salary", "region"},
		Rows:      []impl.ExportRow{{Group: "g1", Values: map[string]string{"salary": "12000", "region": "华东"}}},
	})
	mustGenerateExport(t, guard, "req-1")
	rows, err := guard.ExportRows("req-1")
	if err != nil {
		t.Fatalf("ExportRows failed: %v", err)
	}
	if _, ok := rows[0].Values["salary"]; ok {
		t.Fatalf("salary visible for viewer: %+v", rows[0].Values)
	}
	if rows[0].Values["region"] != "华东" {
		t.Fatalf("region = %q, want 华东", rows[0].Values["region"])
	}

	mustAcceptExport(t, guard, impl.ExportRequest{
		RequestID: "req-2",
		Role:      "analyst",
		Fields:    []string{"salary"},
		Rows:      []impl.ExportRow{{Group: "g1", Values: map[string]string{"salary": "12000"}}},
	})
	mustGenerateExport(t, guard, "req-2")
	analystRows, err := guard.ExportRows("req-2")
	if err != nil {
		t.Fatalf("ExportRows for analyst failed: %v", err)
	}
	if got := analystRows[0].Values["salary"]; got != "[10000,15000)" {
		t.Fatalf("analyst salary = %q, want %q", got, "[10000,15000)")
	}
}

func TestDownloadRequiresReadyExportAndExpiryPropagates(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	basePolicies(t, guard)
	mustAcceptExport(t, guard, impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"phone"},
		Rows:      phoneRows()[:3],
	})
	if _, err := guard.IssueDownload("req-1"); !errors.Is(err, impl.ErrExportState) {
		t.Fatalf("issue before generate error = %v, want ErrExportState", err)
	}
	mustGenerateExport(t, guard, "req-1")
	credential, err := guard.IssueDownload("req-1")
	if err != nil {
		t.Fatalf("IssueDownload failed: %v", err)
	}
	if credential.Token == "" || credential.Status != impl.CredentialIssued {
		t.Fatalf("credential = %+v, want issued token", credential)
	}
	if err := guard.ExpireExport("req-1"); err != nil {
		t.Fatalf("ExpireExport failed: %v", err)
	}
	if _, err := guard.IssueDownload("req-1"); !errors.Is(err, impl.ErrExportExpired) {
		t.Fatalf("issue on expired export error = %v, want ErrExportExpired", err)
	}
	if _, err := guard.RedeemDownload(credential.Token); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("redeem after expiry error = %v, want ErrCredentialRevoked", err)
	}
}

func TestDownloadCredentialIsOneTime(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	basePolicies(t, guard)
	mustAcceptExport(t, guard, impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"phone"},
		Rows:      phoneRows()[:3],
	})
	state := mustGenerateExport(t, guard, "req-1")
	credential, err := guard.IssueDownload("req-1")
	if err != nil {
		t.Fatalf("IssueDownload failed: %v", err)
	}
	file, err := guard.RedeemDownload(credential.Token)
	if err != nil {
		t.Fatalf("RedeemDownload failed: %v", err)
	}
	if file.RequestID != "req-1" || file.FileID != state.FileID || len(file.Rows) != 1 {
		t.Fatalf("file = %+v, want req-1 file %q with one group", file, state.FileID)
	}
	if _, err := guard.RedeemDownload(credential.Token); !errors.Is(err, impl.ErrCredentialUsed) {
		t.Fatalf("second redeem error = %v, want ErrCredentialUsed", err)
	}
	if err := guard.RevokeDownload(credential.Token); !errors.Is(err, impl.ErrCredentialUsed) {
		t.Fatalf("revoke used credential error = %v, want ErrCredentialUsed", err)
	}

	second, err := guard.IssueDownload("req-1")
	if err != nil {
		t.Fatalf("second IssueDownload failed: %v", err)
	}
	if second.Token == credential.Token {
		t.Fatalf("second credential reused token %q", second.Token)
	}
	if err := guard.RevokeDownload(second.Token); err != nil {
		t.Fatalf("RevokeDownload failed: %v", err)
	}
	if _, err := guard.RedeemDownload(second.Token); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("redeem revoked credential error = %v, want ErrCredentialRevoked", err)
	}
	if _, err := guard.RedeemDownload("no-such-token"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("redeem unknown token error = %v, want ErrCredentialNotFound", err)
	}
}

func TestConcurrentGenerateProducesSingleFile(t *testing.T) {
	guard := newSurveyGuard(t, 1)
	basePolicies(t, guard)
	mustAcceptExport(t, guard, impl.ExportRequest{
		RequestID: "req-1",
		Role:      "analyst",
		Fields:    []string{"phone"},
		Rows:      phoneRows()[:3],
	})
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	fileIDs := make(map[string]int)
	errs := make([]error, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state, err := guard.GenerateExport("req-1")
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			fileIDs[state.FileID]++
		}()
	}
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent GenerateExport errors: %v", errs)
	}
	if len(fileIDs) != 1 {
		t.Fatalf("distinct file ids = %v, want exactly 1", fileIDs)
	}
	for id, count := range fileIDs {
		if id == "" || count != workers {
			t.Fatalf("file id %q seen %d times, want non-empty id seen %d times", id, count, workers)
		}
	}
	if got := len(guard.ListExports("")); got != 1 {
		t.Fatalf("export count = %d, want 1", got)
	}
}
