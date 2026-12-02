package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-catalog-05"
)

func mustRegister(t *testing.T, a *impl.SKULifecycleArchive, skuID, code string) impl.SKU {
	t.Helper()
	sku, err := a.RegisterSKU(skuID, code)
	if err != nil {
		t.Fatalf("RegisterSKU(%q, %q) failed: %v", skuID, code, err)
	}
	return sku
}

func mustOnSale(t *testing.T, a *impl.SKULifecycleArchive, skuID, code string) impl.SKU {
	t.Helper()
	mustRegister(t, a, skuID, code)
	if _, err := a.Transition(skuID, impl.SKUPendingReview, "ops"); err != nil {
		t.Fatalf("Transition(%q, pending_review) failed: %v", skuID, err)
	}
	sku, err := a.Transition(skuID, impl.SKUOnSale, "ops")
	if err != nil {
		t.Fatalf("Transition(%q, on_sale) failed: %v", skuID, err)
	}
	return sku
}

func mustSuspended(t *testing.T, a *impl.SKULifecycleArchive, skuID, code string) impl.SKU {
	t.Helper()
	mustOnSale(t, a, skuID, code)
	sku, err := a.Suspend(skuID, "inventory review")
	if err != nil {
		t.Fatalf("Suspend(%q) failed: %v", skuID, err)
	}
	return sku
}

func mustClearInputs(t *testing.T, a *impl.SKULifecycleArchive, skuID string) impl.SKU {
	t.Helper()
	sku, err := a.SetArchiveInputs(skuID, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("SetArchiveInputs(%q) failed: %v", skuID, err)
	}
	return sku
}

func TestRegisterSKUValidatesInput(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	if _, err := a.RegisterSKU(" ", "c1"); !errors.Is(err, impl.ErrInvalidSKU) {
		t.Fatalf("RegisterSKU with blank sku error = %v, want ErrInvalidSKU", err)
	}
	if _, err := a.RegisterSKU("s1", ""); !errors.Is(err, impl.ErrInvalidCode) {
		t.Fatalf("RegisterSKU with blank code error = %v, want ErrInvalidCode", err)
	}
	mustRegister(t, a, "s1", "c1")
	if _, err := a.RegisterSKU("s1", "c2"); !errors.Is(err, impl.ErrSKUExists) {
		t.Fatalf("duplicate sku error = %v, want ErrSKUExists", err)
	}
	if _, err := a.RegisterSKU("s2", "c1"); !errors.Is(err, impl.ErrCodeInUse) {
		t.Fatalf("duplicate code error = %v, want ErrCodeInUse", err)
	}
}

func TestRegisterSKUStartsAsDraft(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	sku := mustRegister(t, a, "s1", "c1")
	if sku.SKUID != "s1" || sku.Code != "c1" || sku.State != impl.SKUDraft {
		t.Fatalf("registered sku = %+v, want s1/c1 draft", sku)
	}
	if sku.OpenOrders != 0 || sku.ActiveChannels != 0 || sku.SellableStock != 0 {
		t.Fatalf("new sku inputs = %+v, want all zero", sku)
	}
}

func TestGetSKUReturnsCopy(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustRegister(t, a, "s1", "c1")
	sku, err := a.GetSKU("s1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	sku.State = impl.SKUArchived
	again, err := a.GetSKU("s1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	if again.State != impl.SKUDraft {
		t.Fatalf("GetSKU exposed internal state: %q", again.State)
	}
	if _, err := a.GetSKU("missing"); !errors.Is(err, impl.ErrSKUNotFound) {
		t.Fatalf("GetSKU on missing sku error = %v, want ErrSKUNotFound", err)
	}
}

func TestTransitionFollowsLadder(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustRegister(t, a, "s1", "c1")
	pending, err := a.Transition("s1", impl.SKUPendingReview, "ops")
	if err != nil {
		t.Fatalf("Transition to pending_review failed: %v", err)
	}
	if pending.State != impl.SKUPendingReview {
		t.Fatalf("state after review move = %q, want pending_review", pending.State)
	}
	onSale, err := a.Transition("s1", impl.SKUOnSale, "ops")
	if err != nil {
		t.Fatalf("Transition to on_sale failed: %v", err)
	}
	if onSale.State != impl.SKUOnSale {
		t.Fatalf("state after approval = %q, want on_sale", onSale.State)
	}
}

func TestTransitionRejectsIllegalJump(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustRegister(t, a, "s1", "c1")
	if _, err := a.Transition("s1", impl.SKUOnSale, "ops"); !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("draft to on_sale error = %v, want ErrIllegalTransition", err)
	}
	if _, err := a.Transition("s1", impl.SKUArchived, "ops"); !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("draft to archived error = %v, want ErrIllegalTransition", err)
	}
	sku, err := a.GetSKU("s1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	if sku.State != impl.SKUDraft {
		t.Fatalf("state after rejected moves = %q, want draft", sku.State)
	}
}

func TestBlockTransitionExplainsIllegalMove(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustRegister(t, a, "s1", "c1")
	blocked, err := a.BlockTransition("s1", impl.SKUArchived)
	if !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("BlockTransition to archived error = %v, want ErrIllegalTransition", err)
	}
	if blocked.Allowed || blocked.Reason == "" {
		t.Fatalf("blocked transition = %+v, want not allowed with reason", blocked)
	}
	allowed, err := a.BlockTransition("s1", impl.SKUPendingReview)
	if err != nil {
		t.Fatalf("BlockTransition to pending_review failed: %v", err)
	}
	if !allowed.Allowed {
		t.Fatalf("allowed transition = %+v, want allowed", allowed)
	}
	sku, err := a.GetSKU("s1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	if sku.State != impl.SKUDraft {
		t.Fatalf("BlockTransition changed state to %q", sku.State)
	}
	if _, err := a.BlockTransition("missing", impl.SKUPendingReview); !errors.Is(err, impl.ErrSKUNotFound) {
		t.Fatalf("BlockTransition on missing sku error = %v, want ErrSKUNotFound", err)
	}
}

func TestSuspendAndResumeKeepCode(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustOnSale(t, a, "s1", "c1")
	suspended, err := a.Suspend("s1", "quality hold")
	if err != nil {
		t.Fatalf("Suspend failed: %v", err)
	}
	if suspended.State != impl.SKUSuspended || suspended.Code != "c1" {
		t.Fatalf("suspended sku = %+v, want suspended with code c1", suspended)
	}
	resumed, err := a.Resume("s1")
	if err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if resumed.State != impl.SKUOnSale || resumed.Code != "c1" {
		t.Fatalf("resumed sku = %+v, want on_sale with code c1", resumed)
	}
	if _, err := a.Resume("s1"); !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("Resume on on_sale sku error = %v, want ErrIllegalTransition", err)
	}
}

func TestPrecheckArchiveListsAllBlockers(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustSuspended(t, a, "s1", "c1")
	if _, err := a.SetArchiveInputs("s1", 2, 1, 0, 5); err != nil {
		t.Fatalf("SetArchiveInputs failed: %v", err)
	}
	check, err := a.PrecheckArchive("s1")
	if err != nil {
		t.Fatalf("PrecheckArchive failed: %v", err)
	}
	if !check.Blocked || len(check.Blockers) != 3 {
		t.Fatalf("archive check = %+v, want blocked with three blockers", check)
	}
	kinds := map[string]int{}
	for _, blocker := range check.Blockers {
		kinds[blocker.Kind] = blocker.Count
	}
	if kinds[impl.BlockerOpenOrders] != 2 || kinds[impl.BlockerActiveChannels] != 1 || kinds[impl.BlockerSellableStock] != 5 {
		t.Fatalf("blocker details = %+v, want open 2 channel 1 stock 5", kinds)
	}
}

func TestPrecheckArchivePassesWhenClear(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustSuspended(t, a, "s1", "c1")
	mustClearInputs(t, a, "s1")
	check, err := a.PrecheckArchive("s1")
	if err != nil {
		t.Fatalf("PrecheckArchive failed: %v", err)
	}
	if check.Blocked || len(check.Blockers) != 0 {
		t.Fatalf("clear archive check = %+v, want unblocked with no blockers", check)
	}
}

func TestArchiveRefusedWithOpenOrders(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustSuspended(t, a, "s1", "c1")
	if _, err := a.SetArchiveInputs("s1", 1, 0, 0, 0); err != nil {
		t.Fatalf("SetArchiveInputs failed: %v", err)
	}
	if _, err := a.Archive("s1", "ops", 500); !errors.Is(err, impl.ErrArchiveBlocked) {
		t.Fatalf("Archive with open orders error = %v, want ErrArchiveBlocked", err)
	}
	sku, err := a.GetSKU("s1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	if sku.State != impl.SKUSuspended {
		t.Fatalf("state after blocked archive = %q, want suspended", sku.State)
	}
	check, err := a.PrecheckArchive("s1")
	if err != nil {
		t.Fatalf("PrecheckArchive failed: %v", err)
	}
	if len(check.Blockers) != 1 || check.Blockers[0].Kind != impl.BlockerOpenOrders {
		t.Fatalf("blockers after refusal = %+v, want open_orders", check.Blockers)
	}
}

func TestArchiveRequiresSuspendedState(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustOnSale(t, a, "s1", "c1")
	mustClearInputs(t, a, "s1")
	if _, err := a.Archive("s1", "ops", 500); !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("Archive from on_sale error = %v, want ErrIllegalTransition", err)
	}
	sku, err := a.GetSKU("s1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	if sku.State != impl.SKUOnSale {
		t.Fatalf("state after rejected archive = %q, want on_sale", sku.State)
	}
}

func TestArchiveSealsCodeAsTombstone(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustSuspended(t, a, "s1", "c1")
	mustClearInputs(t, a, "s1")
	record, err := a.Archive("s1", "ops-9", 500)
	if err != nil {
		t.Fatalf("Archive failed: %v", err)
	}
	if record.SKUID != "s1" || record.Code != "c1" || record.Operator != "ops-9" || record.ArchivedAt != 500 {
		t.Fatalf("archive record = %+v, want s1/c1/ops-9/500", record)
	}
	if !record.Tombstone {
		t.Fatalf("archive record tombstone flag = false, want true")
	}
	resolution, err := a.ResolveCode("c1")
	if err != nil {
		t.Fatalf("ResolveCode failed: %v", err)
	}
	if !resolution.Found || !resolution.Tombstone || resolution.SKUID != "s1" {
		t.Fatalf("code resolution = %+v, want tombstone s1", resolution)
	}
	if _, err := a.RegisterSKU("s2", "c1"); !errors.Is(err, impl.ErrCodeTombstoned) {
		t.Fatalf("RegisterSKU with tombstoned code error = %v, want ErrCodeTombstoned", err)
	}
	if got := len(a.ListArchived()); got != 1 {
		t.Fatalf("archive list length = %d, want 1", got)
	}
}

func TestArchivedIsTerminal(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustSuspended(t, a, "s1", "c1")
	mustClearInputs(t, a, "s1")
	if _, err := a.Archive("s1", "ops", 500); err != nil {
		t.Fatalf("Archive failed: %v", err)
	}
	if _, err := a.Transition("s1", impl.SKUOnSale, "ops"); !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("Transition from archived error = %v, want ErrIllegalTransition", err)
	}
	if _, err := a.Resume("s1"); !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("Resume archived error = %v, want ErrIllegalTransition", err)
	}
	if _, err := a.Archive("s1", "ops", 600); !errors.Is(err, impl.ErrIllegalTransition) {
		t.Fatalf("second Archive error = %v, want ErrIllegalTransition", err)
	}
	sku, err := a.GetSKU("s1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	if sku.State != impl.SKUArchived {
		t.Fatalf("final state = %q, want archived", sku.State)
	}
}

func TestListArchivedOrderAndCopies(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustSuspended(t, a, "s1", "c1")
	mustSuspended(t, a, "s2", "c2")
	mustClearInputs(t, a, "s1")
	mustClearInputs(t, a, "s2")
	if _, err := a.Archive("s1", "ops", 500); err != nil {
		t.Fatalf("Archive(s1) failed: %v", err)
	}
	if _, err := a.Archive("s2", "ops", 510); err != nil {
		t.Fatalf("Archive(s2) failed: %v", err)
	}
	list := a.ListArchived()
	if len(list) != 2 || list[0].SKUID != "s1" || list[1].SKUID != "s2" {
		t.Fatalf("archive list = %+v, want s1 then s2", list)
	}
	list[0].Code = "tampered"
	again := a.ListArchived()
	if again[0].Code != "c1" {
		t.Fatalf("ListArchived exposed internal record: %q", again[0].Code)
	}
}

func TestSetArchiveInputsValidates(t *testing.T) {
	a := impl.NewSKULifecycleArchive()
	mustRegister(t, a, "s1", "c1")
	if _, err := a.SetArchiveInputs("s1", -1, 0, 0, 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative open orders error = %v, want ErrInvalidInput", err)
	}
	if _, err := a.SetArchiveInputs("s1", 0, 0, 0, -2); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative stock error = %v, want ErrInvalidInput", err)
	}
	if _, err := a.SetArchiveInputs("missing", 0, 0, 0, 0); !errors.Is(err, impl.ErrSKUNotFound) {
		t.Fatalf("missing sku error = %v, want ErrSKUNotFound", err)
	}
	sku, err := a.SetArchiveInputs("s1", 3, 2, 0, 7)
	if err != nil {
		t.Fatalf("SetArchiveInputs failed: %v", err)
	}
	if sku.OpenOrders != 3 || sku.ActiveChannels != 2 || sku.SellableStock != 7 {
		t.Fatalf("updated sku = %+v, want open 3 channels 2 stock 7", sku)
	}
}
