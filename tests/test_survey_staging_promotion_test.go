package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-survey-08"
)

func stageRows(t *testing.T, p *impl.SurveyStagingBatchPromoter, batchID string, version int64, rows []impl.StagedRow, at int64) impl.StagedBatch {
	t.Helper()
	batch, err := p.StageBatch(batchID, version, rows, at)
	if err != nil {
		t.Fatalf("StageBatch(%q, %d) failed: %v", batchID, version, err)
	}
	return batch
}

func goodRow(rowID, respondent string, at int64) impl.StagedRow {
	return impl.StagedRow{RowID: rowID, Respondent: respondent, SubmittedAt: at, Answer: "answer-" + rowID}
}

func TestStageBatchAcceptsRowsAsReceived(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	batch := stageRows(t, p, "b1", 2, []impl.StagedRow{goodRow("r1", "u1", 100)}, 500)
	if batch.State != impl.BatchReceived {
		t.Fatalf("state = %q, want %q", batch.State, impl.BatchReceived)
	}
	if batch.Version != 2 || batch.ReceivedAt != 500 {
		t.Fatalf("batch = %+v, want version 2 received at 500", batch)
	}
	if len(batch.Rows) != 1 || batch.Rows[0].Respondent != "u1" {
		t.Fatalf("rows = %+v, want one row for u1", batch.Rows)
	}
	if got := p.ProductionCount(); got != 0 {
		t.Fatalf("production count = %d, want 0 before promotion", got)
	}
}

func TestStageBatchRejectsDuplicateVersion(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100)}, 10)
	if _, err := p.StageBatch("b1", 1, []impl.StagedRow{goodRow("r9", "u9", 100)}, 11); !errors.Is(err, impl.ErrBatchExists) {
		t.Fatalf("second stage error = %v, want ErrBatchExists", err)
	}
	stageRows(t, p, "b1", 2, []impl.StagedRow{goodRow("r2", "u2", 100)}, 12)
	if got := len(p.ListStaged()); got != 2 {
		t.Fatalf("staged batches = %d, want 2 versions of b1", got)
	}
}

func TestStageBatchRejectsInvalidInput(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	if _, err := p.StageBatch("", 1, []impl.StagedRow{goodRow("r1", "u1", 1)}, 1); !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("empty batch id error = %v, want ErrInvalidBatch", err)
	}
	if _, err := p.StageBatch("b1", 0, []impl.StagedRow{goodRow("r1", "u1", 1)}, 1); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("zero version error = %v, want ErrInvalidVersion", err)
	}
	if _, err := p.StageBatch("b1", 1, nil, 1); !errors.Is(err, impl.ErrEmptyBatch) {
		t.Fatalf("empty rows error = %v, want ErrEmptyBatch", err)
	}
}

func TestValidateStagedMarksCleanBatchPromotable(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100), goodRow("r2", "u2", 200)}, 10)
	batch, err := p.ValidateStaged("b1", 1, 20)
	if err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if batch.State != impl.BatchPromotable {
		t.Fatalf("state = %q, want %q", batch.State, impl.BatchPromotable)
	}
	if batch.ValidatedAt != 20 {
		t.Fatalf("validated at = %d, want 20", batch.ValidatedAt)
	}
	for _, row := range batch.Rows {
		if row.RejectReason != "" {
			t.Fatalf("row %s rejected with %q, want clean", row.RowID, row.RejectReason)
		}
	}
}

func TestValidateStagedRejectsBatchWithBadRow(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	bad := goodRow("r2", "", 200)
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100), bad}, 10)
	batch, err := p.ValidateStaged("b1", 1, 20)
	if err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if batch.State != impl.BatchRejected {
		t.Fatalf("state = %q, want %q", batch.State, impl.BatchRejected)
	}
	reasons := map[string]string{}
	for _, row := range batch.Rows {
		reasons[row.RowID] = row.RejectReason
	}
	if reasons["r1"] != "" {
		t.Fatalf("r1 reason = %q, want empty", reasons["r1"])
	}
	if reasons["r2"] != impl.ReasonMissingRespondent {
		t.Fatalf("r2 reason = %q, want %q", reasons["r2"], impl.ReasonMissingRespondent)
	}
}

func TestValidateStagedFlagsDuplicateRespondentInBatch(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 200), goodRow("r2", "u1", 100)}, 10)
	batch, err := p.ValidateStaged("b1", 1, 20)
	if err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if batch.State != impl.BatchRejected {
		t.Fatalf("state = %q, want %q", batch.State, impl.BatchRejected)
	}
	reasons := map[string]string{}
	for _, row := range batch.Rows {
		reasons[row.RowID] = row.RejectReason
	}
	if reasons["r2"] != "" {
		t.Fatalf("earliest row r2 reason = %q, want empty", reasons["r2"])
	}
	if reasons["r1"] != impl.ReasonDuplicateInBatch {
		t.Fatalf("later row r1 reason = %q, want %q", reasons["r1"], impl.ReasonDuplicateInBatch)
	}
}

func TestPromoteBatchAppliesAllRows(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100), goodRow("r2", "u2", 200)}, 10)
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	promotion, err := p.PromoteBatch("b1", 1, 700)
	if err != nil {
		t.Fatalf("PromoteBatch failed: %v", err)
	}
	if promotion.Promoted != 2 || promotion.Rejected != 0 || promotion.PromotedAt != 700 {
		t.Fatalf("promotion = %+v, want 2 promoted at 700", promotion)
	}
	if got := p.ProductionCount(); got != 2 {
		t.Fatalf("production count = %d, want 2", got)
	}
	response, ok := p.ResponseOf("u1")
	if !ok {
		t.Fatal("ResponseOf(u1) missing after promotion")
	}
	if response.Answer != "answer-r1" || response.SubmittedAt != 100 || response.Source != impl.SourceImport {
		t.Fatalf("response = %+v, want imported answer of r1 at 100", response)
	}
	batch := p.ListStaged()[0]
	if batch.State != impl.BatchPromoted {
		t.Fatalf("batch state = %q, want %q", batch.State, impl.BatchPromoted)
	}
}

func TestPromoteRejectsBatchThatFailedValidation(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100), goodRow("r2", "", 200)}, 10)
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if _, err := p.PromoteBatch("b1", 1, 30); !errors.Is(err, impl.ErrBatchNotPromotable) {
		t.Fatalf("promote error = %v, want ErrBatchNotPromotable", err)
	}
	if got := p.ProductionCount(); got != 0 {
		t.Fatalf("production count = %d, want 0 after failed validation", got)
	}
}

func TestPromoteIsIdempotent(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100), goodRow("r2", "u2", 200)}, 10)
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	first, err := p.PromoteBatch("b1", 1, 700)
	if err != nil {
		t.Fatalf("first PromoteBatch failed: %v", err)
	}
	second, err := p.PromoteBatch("b1", 1, 900)
	if err != nil {
		t.Fatalf("second PromoteBatch failed: %v", err)
	}
	if second.PromotedAt != first.PromotedAt || second.Promoted != first.Promoted || second.Rejected != first.Rejected {
		t.Fatalf("second promotion = %+v, want identical to %+v", second, first)
	}
	if got := p.ProductionCount(); got != 2 {
		t.Fatalf("production count = %d, want 2 after repeated promotion", got)
	}
}

func TestPromoteRejectsRowCollidingWithEarlierOnline(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	if _, err := p.SubmitOnline("u1", 100, "online-answer"); err != nil {
		t.Fatalf("SubmitOnline failed: %v", err)
	}
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 200), goodRow("r2", "u2", 150)}, 10)
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	promotion, err := p.PromoteBatch("b1", 1, 700)
	if err != nil {
		t.Fatalf("PromoteBatch failed: %v", err)
	}
	if promotion.Promoted != 1 || promotion.Rejected != 1 {
		t.Fatalf("promotion = %+v, want 1 promoted and 1 rejected", promotion)
	}
	response, _ := p.ResponseOf("u1")
	if response.Answer != "online-answer" || response.Source != impl.SourceOnline {
		t.Fatalf("online answer = %+v, want untouched online response", response)
	}
	decision, err := p.ResolveCollision("b1", 1, "r1")
	if err != nil {
		t.Fatalf("ResolveCollision(r1) failed: %v", err)
	}
	if decision.Winner != impl.SourceOnline || decision.OnlineSubmittedAt != 100 || decision.StagedSubmittedAt != 200 {
		t.Fatalf("decision = %+v, want online winner at 100 over staged 200", decision)
	}
	if decision.Reason == "" {
		t.Fatal("collision decision carries no reason")
	}
	if _, err := p.ResolveCollision("b1", 1, "r2"); !errors.Is(err, impl.ErrRowNotFound) {
		t.Fatalf("decision for clean row error = %v, want ErrRowNotFound", err)
	}
}

func TestPromoteLetsEarlierStagedRowReplaceLaterOnline(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	if _, err := p.SubmitOnline("u1", 200, "online-late"); err != nil {
		t.Fatalf("SubmitOnline failed: %v", err)
	}
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100)}, 10)
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if _, err := p.PromoteBatch("b1", 1, 700); err != nil {
		t.Fatalf("PromoteBatch failed: %v", err)
	}
	response, _ := p.ResponseOf("u1")
	if response.Answer != "answer-r1" || response.Source != impl.SourceImport {
		t.Fatalf("response = %+v, want earlier imported answer to win", response)
	}
	decision, err := p.ResolveCollision("b1", 1, "r1")
	if err != nil {
		t.Fatalf("ResolveCollision failed: %v", err)
	}
	if decision.Winner != impl.SourceImport {
		t.Fatalf("winner = %q, want %q", decision.Winner, impl.SourceImport)
	}
}

func TestDiscardStagedKeepsProduction(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	if _, err := p.SubmitOnline("u1", 100, "online-answer"); err != nil {
		t.Fatalf("SubmitOnline failed: %v", err)
	}
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u2", 200)}, 10)
	batch, err := p.DiscardStaged("b1", 1)
	if err != nil {
		t.Fatalf("DiscardStaged failed: %v", err)
	}
	if batch.State != impl.BatchDiscarded {
		t.Fatalf("state = %q, want %q", batch.State, impl.BatchDiscarded)
	}
	if _, ok := p.GetPromotion("b1", 1); ok {
		t.Fatal("discarded batch reported a promotion")
	}
	if got := p.ProductionCount(); got != 1 {
		t.Fatalf("production count = %d, want 1", got)
	}
	if _, err := p.PromoteBatch("b1", 1, 300); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("promote after discard error = %v, want ErrBatchState", err)
	}
}

func TestDiscardRejectsPromotedBatch(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100)}, 10)
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if _, err := p.PromoteBatch("b1", 1, 30); err != nil {
		t.Fatalf("PromoteBatch failed: %v", err)
	}
	if _, err := p.DiscardStaged("b1", 1); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("discard after promotion error = %v, want ErrBatchState", err)
	}
}

func TestStagedRowsExcludedFromProduction(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b1", 1, []impl.StagedRow{
		goodRow("r1", "u1", 100),
		goodRow("r2", "u2", 200),
		goodRow("r3", "u3", 300),
	}, 10)
	if got := p.ProductionCount(); got != 0 {
		t.Fatalf("production count = %d, want 0 while batch stays staged", got)
	}
	if _, ok := p.ResponseOf("u1"); ok {
		t.Fatal("staged respondent leaked into production statistics")
	}
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if got := p.ProductionCount(); got != 0 {
		t.Fatalf("production count = %d, want 0 after validation only", got)
	}
}

func TestListStagedOrdersVersionsAndPromotionLookup(t *testing.T) {
	p := impl.NewSurveyStagingBatchPromoter()
	stageRows(t, p, "b2", 1, []impl.StagedRow{goodRow("r4", "u4", 100)}, 10)
	stageRows(t, p, "b1", 2, []impl.StagedRow{goodRow("r3", "u3", 100)}, 11)
	stageRows(t, p, "b1", 1, []impl.StagedRow{goodRow("r1", "u1", 100)}, 12)
	list := p.ListStaged()
	if len(list) != 3 {
		t.Fatalf("staged batches = %d, want 3", len(list))
	}
	if list[0].BatchID != "b1" || list[0].Version != 1 || list[1].BatchID != "b1" || list[1].Version != 2 || list[2].BatchID != "b2" {
		t.Fatalf("order = %+v, want b1v1, b1v2, b2v1", list)
	}
	if _, ok := p.GetPromotion("b1", 1); ok {
		t.Fatal("promotion reported before PromoteBatch")
	}
	if _, err := p.ValidateStaged("b1", 1, 20); err != nil {
		t.Fatalf("ValidateStaged failed: %v", err)
	}
	if _, err := p.PromoteBatch("b1", 1, 30); err != nil {
		t.Fatalf("PromoteBatch failed: %v", err)
	}
	promotion, ok := p.GetPromotion("b1", 1)
	if !ok || promotion.Version != 1 || promotion.Promoted != 1 {
		t.Fatalf("promotion = %+v, ok = %v, want recorded version 1 promotion", promotion, ok)
	}
	if _, ok := p.GetPromotion("b2", 1); ok {
		t.Fatal("promotion reported for untouched batch")
	}
}
