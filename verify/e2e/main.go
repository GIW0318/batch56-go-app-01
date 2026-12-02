// Command e2e is the delivery review script for the filevault envelope
// rewrap module. It drives the public API through one real master-key
// rotation and one real retirement, including recycle-bin accounting and
// idempotent per-version rewraps. It exits non-zero if any assertion fails.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"

	impl "gsb/batch56-go-app-filevault-07"
)

var failedChecks int

func check(condition bool, format string, args ...any) {
	if condition {
		fmt.Printf("  PASS: %s\n", fmt.Sprintf(format, args...))
	} else {
		fmt.Printf("  FAIL: %s\n", fmt.Sprintf(format, args...))
		failedChecks++
	}
}

func expectErr(err error, target error, label string) {
	if errors.Is(err, target) {
		fmt.Printf("  PASS: %s -> %v\n", label, target)
		return
	}
	fmt.Printf("  FAIL: %s -> err=%v, want %v\n", label, err, target)
	failedChecks++
}

func must(err error, label string) {
	if err != nil {
		fmt.Printf("  FATAL: %s: %v\n", label, err)
		os.Exit(2)
	}
}

func main() {
	vault := impl.NewFilevaultEnvelopeRewrap()

	fmt.Println("== 0. initial vault state ==")
	check(vault.CurrentMaster() == 1, "CurrentMaster() = 1 (got %d)", vault.CurrentMaster())

	fmt.Println("== 1. three-month-old contract wrapped under master v1 ==")
	contractKey := []byte("contract-data-key-2025-q3")
	oldContractEnv, err := vault.WrapKey("contract-2025-q3", contractKey)
	must(err, "WrapKey(contract)")
	check(oldContractEnv.MasterVersion == 1, "contract envelope MasterVersion = 1 (got %d)", oldContractEnv.MasterVersion)
	check(oldContractEnv.ObjectVersion == 1, "contract envelope ObjectVersion = 1 (got %d)", oldContractEnv.ObjectVersion)
	check(len(oldContractEnv.WrappedKey) > 0 && oldContractEnv.KeyDigest != "", "wrapped material and key digest recorded")
	opened, err := vault.Unwrap(oldContractEnv)
	must(err, "Unwrap(contract before rotation)")
	check(bytes.Equal(opened, contractKey), "Unwrap returns the original contract data key")
	check(vault.VerifyEnvelope(oldContractEnv) == nil, "VerifyEnvelope accepts the fresh v1 envelope")

	fmt.Println("== 2. two old invoices go to the recycle bin while still on v1 ==")
	recycledA, err := vault.WrapKey("recycled-invoice-a", []byte("invoice-key-a"))
	must(err, "WrapKey(recycled-a)")
	recycledB, err := vault.WrapKey("recycled-invoice-b", []byte("invoice-key-b"))
	must(err, "WrapKey(recycled-b)")
	must(vault.RecycleObject("recycled-invoice-a"), "RecycleObject(a)")
	must(vault.RecycleObject("recycled-invoice-b"), "RecycleObject(b)")
	expectErr(vault.RecycleObject("does-not-exist"), impl.ErrObjectNotFound, "RecycleObject(missing)")
	check(vault.CountWrapped(1) == 3, "CountWrapped(1) = 3 with 2 recycled objects (got %d)", vault.CountWrapped(1))

	fmt.Println("== 3. REAL ROTATION: master 1 -> 2 ==")
	must(vault.RotateMaster(2), "RotateMaster(2)")
	check(vault.CurrentMaster() == 2, "CurrentMaster() = 2 after rotation (got %d)", vault.CurrentMaster())
	expectErr(vault.RotateMaster(2), impl.ErrInvalidMasterVersion, "RotateMaster(same version)")
	expectErr(vault.RotateMaster(1), impl.ErrInvalidMasterVersion, "RotateMaster(backwards)")

	fmt.Println("== 4. new upload is wrapped only with the new master v2 ==")
	newUploadKey := []byte("new-upload-data-key-2026-q4")
	newUploadEnv, err := vault.WrapKey("upload-2026-q4", newUploadKey)
	must(err, "WrapKey(new upload)")
	check(newUploadEnv.MasterVersion == 2, "new write MasterVersion = 2 (got %d)", newUploadEnv.MasterVersion)
	_, err = vault.WrapKey("contract-2025-q3", []byte("duplicate"))
	expectErr(err, impl.ErrObjectExists, "WrapKey(same object twice)")
	_, err = vault.WrapKey("", []byte("key"))
	expectErr(err, impl.ErrEmptyObjectID, "WrapKey(empty id)")
	_, err = vault.WrapKey("obj-empty-key", nil)
	expectErr(err, impl.ErrEmptyDataKey, "WrapKey(empty data key)")

	fmt.Println("== 5. old v1 objects (incl. recycled) stay readable before retirement ==")
	opened, err = vault.Unwrap(oldContractEnv)
	must(err, "Unwrap(old contract after rotation)")
	check(bytes.Equal(opened, contractKey), "old contract still opens to its original key")
	opened, err = vault.Unwrap(recycledA)
	must(err, "Unwrap(recycled-a)")
	check(bytes.Equal(opened, []byte("invoice-key-a")), "recycled invoice-a still opens")
	opened, err = vault.Unwrap(recycledB)
	must(err, "Unwrap(recycled-b)")
	check(bytes.Equal(opened, []byte("invoice-key-b")), "recycled invoice-b still opens")
	check(vault.CountWrapped(1) == 3, "CountWrapped(1) = 3 after rotation (got %d)", vault.CountWrapped(1))
	check(vault.CountWrapped(2) == 1, "CountWrapped(2) = 1 (new upload) (got %d)", vault.CountWrapped(2))
	wantStale := []string{"contract-2025-q3", "recycled-invoice-a", "recycled-invoice-b"}
	check(reflect.DeepEqual(vault.ListStale(), wantStale), "ListStale sorted with recycled included: %v", vault.ListStale())

	fmt.Println("== 6. idempotent rewrap of the contract (same expected version twice) ==")
	firstRewrap, err := vault.RewrapObject("contract-2025-q3", 1)
	must(err, "RewrapObject(contract, 1) #1")
	check(firstRewrap.MasterVersion == 2, "rewrapped envelope MasterVersion = 2 (got %d)", firstRewrap.MasterVersion)
	check(firstRewrap.ObjectVersion == 2, "object version advanced 1 -> 2 (got %d)", firstRewrap.ObjectVersion)
	check(firstRewrap.KeyDigest == oldContractEnv.KeyDigest, "KeyDigest unchanged by rewrap (data key preserved)")
	secondRewrap, err := vault.RewrapObject("contract-2025-q3", 1)
	must(err, "RewrapObject(contract, 1) #2 replay")
	check(reflect.DeepEqual(firstRewrap, secondRewrap), "duplicate submission returns the identical envelope value")
	check(bytes.Equal(firstRewrap.WrappedKey, secondRewrap.WrappedKey), "replayed envelope carries the same wrapped material (no second package)")
	opened, err = vault.Unwrap(firstRewrap)
	must(err, "Unwrap(rewrapped contract)")
	check(bytes.Equal(opened, contractKey), "rewrapped envelope opens to the same contract data key")
	check(vault.VerifyEnvelope(firstRewrap) == nil, "VerifyEnvelope accepts rewrapped envelope")
	check(vault.CountWrapped(1) == 2, "CountWrapped(1) = 2 (the two recycled objects) (got %d)", vault.CountWrapped(1))
	check(vault.CountWrapped(2) == 2, "CountWrapped(2) = 2 (upload + contract) (got %d)", vault.CountWrapped(2))
	_, err = vault.RewrapObject("contract-2025-q3", 0)
	expectErr(err, impl.ErrObjectVersionConflict, "RewrapObject(expected 0, behind current 2)")
	_, err = vault.RewrapObject("contract-2025-q3", 3)
	expectErr(err, impl.ErrObjectVersionConflict, "RewrapObject(expected 3, ahead of current 2)")
	_, err = vault.RewrapObject("missing-object", 1)
	expectErr(err, impl.ErrObjectNotFound, "RewrapObject(missing)")

	fmt.Println("== 7. RewrapBatch cap and cross-round leftover on a separate vault ==")
	batchVault := impl.NewFilevaultEnvelopeRewrap()
	for i := 0; i < 6; i++ {
		if _, err := batchVault.WrapKey(fmt.Sprintf("batch-obj-%d", i), []byte("batch-data-key")); err != nil {
			must(err, "WrapKey(batch)")
		}
	}
	must(batchVault.RotateMaster(2), "RotateMaster(batch)")
	n, err := batchVault.RewrapBatch(2)
	must(err, "RewrapBatch(2) round 1")
	check(n == 2, "batch round 1 rewrapped 2 (got %d)", n)
	check(batchVault.CountWrapped(1) == 4, "CountWrapped(1) = 4 after round 1 (got %d)", batchVault.CountWrapped(1))
	n, err = batchVault.RewrapBatch(2)
	must(err, "RewrapBatch(2) round 2")
	check(n == 2, "batch round 2 rewrapped 2 (got %d)", n)
	check(batchVault.CountWrapped(1) == 2, "CountWrapped(1) = 2 after round 2 (got %d)", batchVault.CountWrapped(1))
	n, err = batchVault.RewrapBatch(5)
	must(err, "RewrapBatch(5) round 3")
	check(n == 2, "batch round 3 rewrapped the 2 leftovers (got %d)", n)
	check(batchVault.CountWrapped(1) == 0, "CountWrapped(1) = 0 after all rounds (got %d)", batchVault.CountWrapped(1))
	_, err = batchVault.RewrapBatch(0)
	expectErr(err, impl.ErrInvalidBatchLimit, "RewrapBatch(0)")

	fmt.Println("== 8. retirement gates use the same recycle-aware count ==")
	expectErr(vault.RetireMaster(1), impl.ErrMasterInUse, "RetireMaster(1) while 2 recycled objects still wrapped")
	check(vault.CurrentMaster() == 2, "CurrentMaster stays 2 after rejected retirement")
	check(vault.CountWrapped(1) == 2, "CountWrapped(1) still 2 after rejected retirement (got %d)", vault.CountWrapped(1))
	expectErr(vault.RetireMaster(2), impl.ErrMasterActive, "RetireMaster(current v2)")
	expectErr(vault.RetireMaster(99), impl.ErrMasterNotFound, "RetireMaster(unknown v99)")

	fmt.Println("== 9. purge the recycle-bin objects; only purge removes them from counts ==")
	must(vault.PurgeObject("recycled-invoice-a"), "PurgeObject(a)")
	must(vault.PurgeObject("recycled-invoice-b"), "PurgeObject(b)")
	expectErr(vault.PurgeObject("recycled-invoice-a"), impl.ErrObjectNotFound, "PurgeObject(purged again)")
	check(vault.CountWrapped(1) == 0, "CountWrapped(1) = 0 after purge (got %d)", vault.CountWrapped(1))
	check(len(vault.ListStale()) == 0, "ListStale empty after all active envelopes on v2: %v", vault.ListStale())

	fmt.Println("== 10. REAL RETIREMENT of master v1 and post-retirement read gate ==")
	must(vault.RetireMaster(1), "RetireMaster(1) after count zero")
	_, retiredUnwrapErr := vault.Unwrap(oldContractEnv)
	expectErr(retiredUnwrapErr, impl.ErrMasterRetired, "Unwrap original v1 envelope after retirement")
	opened, err = vault.Unwrap(newUploadEnv)
	must(err, "Unwrap(new upload on v2 after retiring v1)")
	check(bytes.Equal(opened, newUploadKey), "v2 new upload still unwraps after v1 retirement")
	opened, err = vault.Unwrap(firstRewrap)
	must(err, "Unwrap(rewrapped contract on v2 after retiring v1)")
	check(bytes.Equal(opened, contractKey), "rewrapped contract still opens after v1 retirement")

	tampered := firstRewrap
	tampered.WrappedKey = append([]byte(nil), firstRewrap.WrappedKey...)
	tampered.WrappedKey[0] ^= 0xFF
	expectErr(vault.VerifyEnvelope(tampered), impl.ErrEnvelopeInvalid, "VerifyEnvelope detects tampered material")
	unknownVersion := firstRewrap
	unknownVersion.MasterVersion = 42
	expectErr(vault.VerifyEnvelope(unknownVersion), impl.ErrMasterNotFound, "VerifyEnvelope unknown master version")

	fmt.Println()
	if failedChecks == 0 {
		fmt.Println("E2E RESULT: ALL CHECKS PASSED")
		os.Exit(0)
	}
	fmt.Printf("E2E RESULT: %d CHECK(S) FAILED\n", failedChecks)
	os.Exit(1)
}
