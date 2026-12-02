package main

import (
	"errors"
	"fmt"
	"os"

	impl "gsb/batch56-go-app-filevault-06"
)

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "QUOTA_FLOW_CHECK_FAILED: "+format+"\n", args...)
	os.Exit(1)
}

func must(err error, action string) {
	if err != nil {
		fail("%s: %v", action, err)
	}
}

func findBatch(report impl.ExpireReport, batchID string) (impl.BatchExpiry, bool) {
	for _, batch := range report.Batches {
		if batch.BatchID == batchID {
			return batch, true
		}
	}
	return impl.BatchExpiry{}, false
}

func operationLabel(operation string) string {
	switch operation {
	case "move_to_trash":
		return "移入回收站（删除）"
	case "restore":
		return "恢复"
	case "purge":
		return "单对象彻底删除"
	case "purge_batch":
		return "批次彻底删除"
	case "expire":
		return "到期清理"
	default:
		return operation
	}
}

func main() {
	ledger, err := impl.NewFilevaultTrashLedger(1000, 100, 5)
	must(err, "NewFilevaultTrashLedger")

	for _, directory := range []string{"/customer/a", "/customer/b", "/customer/c", "/customer/legacy"} {
		must(ledger.CreateDir(directory), "CreateDir "+directory)
	}

	addObject := func(id, parentPath string, size int64) {
		must(ledger.AddObject(id, parentPath, size), "AddObject "+id)
	}
	addObject("cust-a1", "/customer/a", 120)
	addObject("cust-a2", "/customer/a", 80)
	addObject("cust-b1", "/customer/b", 200)
	addObject("cust-b2", "/customer/b", 60)
	addObject("cust-c1", "/customer/c", 300)
	addObject("cust-c2", "/customer/c", 40)
	addObject("shadow-doc", "/customer/legacy", 50)

	if quota := ledger.GetQuota(); quota.Used != 850 || quota.ActiveUsed != 850 || quota.TrashUsed != 0 {
		fail("initial quota = %+v, want 850 active", quota)
	}

	firstBatch, err := ledger.MoveToTrash("B-001", []string{"cust-a1", "cust-a2"}, 1000)
	must(err, "MoveToTrash B-001")
	if firstBatch.ObjectCount != 2 || firstBatch.ExpiresAt != 1100 {
		fail("B-001 receipt = %+v, want count 2 expiry 1100", firstBatch)
	}

	must(ledger.DeleteDir("/customer/a"), "DeleteDir /customer/a")
	restored, err := ledger.Restore("cust-a1")
	must(err, "Restore cust-a1")
	if !restored.RebuiltParent || restored.ShadowPath == "" {
		fail("restore result = %+v, want rebuilt shadow parent", restored)
	}
	if restored.Object.State != "active" || restored.Object.ParentPath != restored.ShadowPath {
		fail("restored object = %+v, want active at shadow path %q", restored.Object, restored.ShadowPath)
	}
	if !ledger.DirExists(restored.ShadowPath) {
		fail("restored shadow directory %q is missing", restored.ShadowPath)
	}

	batchPurge, err := ledger.PurgeBatch("B-001")
	must(err, "PurgeBatch B-001")
	if batchPurge.ReleasedBytes != 80 || batchPurge.Remaining != 0 || batchPurge.AlreadyReleased {
		fail("first B-001 purge = %+v, want 80 bytes and no remaining", batchPurge)
	}
	batchReplay, err := ledger.PurgeBatch("B-001")
	must(err, "PurgeBatch B-001 replay")
	if batchReplay.ReleasedBytes != 0 || !batchReplay.AlreadyReleased {
		fail("replayed B-001 purge = %+v, want zero and already released", batchReplay)
	}

	shadowBatch, err := ledger.MoveToTrash("B-SHADOW", []string{"shadow-doc"}, 1010)
	must(err, "MoveToTrash B-SHADOW")
	if shadowBatch.ExpiresAt != 1110 {
		fail("B-SHADOW expiry = %d, want 1110", shadowBatch.ExpiresAt)
	}
	must(ledger.DeleteDir("/customer/legacy"), "DeleteDir /customer/legacy")
	shadowPath, err := ledger.RebuildParent("shadow-doc")
	must(err, "RebuildParent shadow-doc")
	if shadowPath == "" || !ledger.DirExists(shadowPath) {
		fail("rebuilt shadow path %q is not registered", shadowPath)
	}

	shadowPurge, err := ledger.Purge("shadow-doc")
	must(err, "Purge shadow-doc")
	if shadowPurge.ReleasedBytes != 50 || shadowPurge.AlreadyReleased {
		fail("first shadow purge = %+v, want 50 bytes", shadowPurge)
	}
	if !ledger.DirExists(shadowPath) {
		fail("shadow directory %q was removed by Purge", shadowPath)
	}
	shadowReplay, err := ledger.Purge("shadow-doc")
	must(err, "Purge shadow-doc replay")
	if shadowReplay.ReleasedBytes != 0 || !shadowReplay.AlreadyReleased {
		fail("replayed shadow purge = %+v, want zero and already released", shadowReplay)
	}
	if !ledger.DirExists(shadowPath) {
		fail("shadow directory %q disappeared after repeated Purge", shadowPath)
	}

	_, err = ledger.MoveToTrash("B-002", []string{"cust-b1", "cust-b2"}, 1020)
	must(err, "MoveToTrash B-002")
	_, err = ledger.MoveToTrash("B-003", []string{"cust-c1"}, 1050)
	must(err, "MoveToTrash B-003")
	_, err = ledger.MoveToTrash("B-004", []string{"cust-c2"}, 1200)
	must(err, "MoveToTrash B-004")

	expiryReport, err := ledger.ExpireBatch(1250)
	must(err, "ExpireBatch(1250)")
	if len(expiryReport.Batches) != 2 {
		fail("expiry report batches = %+v, want B-002 and B-003 only", expiryReport.Batches)
	}
	expiredB2, ok := findBatch(expiryReport, "B-002")
	if !ok || expiredB2.Objects != 2 || expiredB2.ReleasedBytes != 260 {
		fail("B-002 expiry row = %+v ok=%v, want 2 objects and 260 bytes", expiredB2, ok)
	}
	expiredB3, ok := findBatch(expiryReport, "B-003")
	if !ok || expiredB3.Objects != 1 || expiredB3.ReleasedBytes != 300 {
		fail("B-003 expiry row = %+v ok=%v, want 1 object and 300 bytes", expiredB3, ok)
	}

	if _, err := ledger.Restore("cust-b1"); !errors.Is(err, impl.ErrBatchExpired) {
		fail("restore expired cust-b1 error = %v, want ErrBatchExpired", err)
	}
	replayedExpiry, err := ledger.ExpireBatch(1250)
	must(err, "ExpireBatch(1250) replay")
	if len(replayedExpiry.Batches) != 0 {
		fail("replayed expiry report = %+v, want no batch", replayedExpiry.Batches)
	}
	b2Replay, err := ledger.PurgeBatch("B-002")
	must(err, "PurgeBatch B-002 after expiry")
	if b2Replay.ReleasedBytes != 0 || !b2Replay.AlreadyReleased {
		fail("B-002 purge after expiry = %+v, want idempotent zero row", b2Replay)
	}

	finalQuota := ledger.GetQuota()
	wantQuota := impl.QuotaState{Total: 1000, Used: 160, ActiveUsed: 120, TrashUsed: 40}
	if finalQuota != wantQuota {
		fail("final quota = %+v, want %+v", finalQuota, wantQuota)
	}
	trash := ledger.ListTrash()
	if len(trash) != 1 || trash[0].ObjectID != "cust-c2" || trash[0].BatchID != "B-004" {
		fail("final trash = %+v, want only B-004/cust-c2", trash)
	}
	futureBatch, err := ledger.BatchState("B-004")
	must(err, "BatchState B-004")
	if futureBatch.State != "open" || futureBatch.ExpiresAt != 1300 {
		fail("B-004 state = %+v, want open expires at 1300", futureBatch)
	}

	flow := ledger.QuotaFlowEntries()
	releasedSum := int64(0)
	operationCounts := make(map[string]int)
	for _, entry := range flow {
		operationCounts[entry.Operation]++
		if entry.AvailableBytes != finalQuota.Total-entry.UsedBytes {
			fail("flow row %d balance is inconsistent: %+v", entry.Sequence, entry)
		}
		if entry.ReleasedBytes > 0 {
			releasedSum += entry.ReleasedBytes
		}
	}
	if releasedSum != 690 {
		fail("sum of positive released flow = %d, want 690", releasedSum)
	}
	for _, operation := range []string{"move_to_trash", "restore", "purge", "purge_batch", "expire"} {
		if operationCounts[operation] == 0 {
			fail("quota flow missing operation %s", operation)
		}
	}

	fmt.Println("# 配额流水：filevault_trash_ledger 事故复核场景")
	fmt.Println()
	fmt.Println("场景口径：`totalQuota=1000`、`retention=100`、`maxBatch=5`；余额列 = `Total - Used`。")
	fmt.Println("删除移入回收站不释放配额；只有单对象 Purge、PurgeBatch 实际清理和 ExpireBatch 到期清理产生释放字节。")
	fmt.Println()
	fmt.Println("| 序号 | 操作 | 批次号 | 对象数 | 释放字节 | 操作后 Used | 当时可用余额 | 幂等重复 |")
	fmt.Println("|---:|---|---|---:|---:|---:|---:|---|")
	for _, entry := range flow {
		idempotent := "否"
		if entry.AlreadyReleased {
			idempotent = "是（0 字节）"
		}
		fmt.Printf("| %d | %s | `%s` | %d | %d | %d | %d | %s |\n",
			entry.Sequence, operationLabel(entry.Operation), entry.BatchID, entry.ObjectCount,
			entry.ReleasedBytes, entry.UsedBytes, entry.AvailableBytes, idempotent)
	}
	fmt.Println()
	fmt.Println("## 账目核对")
	fmt.Println()
	fmt.Printf("- 初始对象占用：850；最终配额：`%+v`。\n", finalQuota)
	fmt.Printf("- 流水正向释放合计：%d = B-001 剩余对象 80 + B-SHADOW 50 + B-002 260 + B-003 300。\n", releasedSum)
	fmt.Println("- 保留占用：`cust-a1` 恢复到影子目录 `/.filevault-shadow/customer/a`，ActiveUsed=120；`cust-c2` 仍在未到期 B-004，TrashUsed=40。")
	fmt.Printf("- 影子目录 `%s` 在 `shadow-doc` 彻底删除并重复 Purge 后仍存在：%v。\n", shadowPath, ledger.DirExists(shadowPath))
	fmt.Println("- ExpireBatch(1250) 仅分列处理 B-002/B-003；B-004 到期时刻 1300，原样保留为 open。")
	fmt.Println("- 重复 Purge、重复 PurgeBatch 和重复 ExpireBatch 均未再次冲账。")
	fmt.Println()
	fmt.Println("ALL_QUOTA_FLOW_CHECKS_PASSED")
}
