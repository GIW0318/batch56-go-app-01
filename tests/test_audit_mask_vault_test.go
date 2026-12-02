package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-audit-04"
)

const salt = "tenant-salt-001"

func mustVault(t *testing.T) *impl.AuditMaskVault {
	t.Helper()
	v, err := impl.NewAuditMaskVault(salt)
	if err != nil {
		t.Fatalf("NewAuditMaskVault: %v", err)
	}
	if v == nil {
		t.Fatalf("NewAuditMaskVault returned nil vault")
	}
	return v
}

func seedEntry(t *testing.T, v *impl.AuditMaskVault) impl.MaskedEntry {
	t.Helper()
	entry, err := v.MaskFields("entry-1", map[string]string{
		"phone": "13812345678",
		"card":  "6217000011111234",
	})
	if err != nil {
		t.Fatalf("MaskFields: %v", err)
	}
	return entry
}

func mustRequest(t *testing.T, v *impl.AuditMaskVault, fields []string) impl.UnmaskRequest {
	t.Helper()
	req, err := v.RequestUnmask("entry-1", fields, "legal-01")
	if err != nil {
		t.Fatalf("RequestUnmask: %v", err)
	}
	return req
}

func mustApprove(t *testing.T, v *impl.AuditMaskVault, requestID string, issuedAt, ttl int64) impl.Credential {
	t.Helper()
	cred, err := v.ApproveUnmask(requestID, issuedAt, ttl)
	if err != nil {
		t.Fatalf("ApproveUnmask: %v", err)
	}
	return cred
}

func mustUnmask(t *testing.T, v *impl.AuditMaskVault, credID, entryID string, at int64) impl.UnmaskResult {
	t.Helper()
	res, err := v.Unmask(credID, entryID, at)
	if err != nil {
		t.Fatalf("Unmask: %v", err)
	}
	return res
}

func TestNewVaultRejectsEmptySalt(t *testing.T) {
	_, err := impl.NewAuditMaskVault("")
	if !errors.Is(err, impl.ErrInvalidSalt) {
		t.Fatalf("empty salt: got %v, want ErrInvalidSalt", err)
	}
}

func TestMaskFieldsMasksPhoneAndSorts(t *testing.T) {
	v := mustVault(t)
	entry := seedEntry(t, v)
	if entry.EntryID != "entry-1" || len(entry.Fields) != 2 {
		t.Fatalf("masked entry = %+v, want entry-1 with two fields", entry)
	}
	if entry.Fields[0].Name != "card" || entry.Fields[1].Name != "phone" {
		t.Fatalf("field order = %v, want card then phone", entry.Fields)
	}
	if entry.Fields[1].Mask != "138****5678" {
		t.Fatalf("phone mask = %q, want 138****5678", entry.Fields[1].Mask)
	}
	if len(entry.Fields[1].Fingerprint) != 64 {
		t.Fatalf("fingerprint length = %d, want 64 hex chars", len(entry.Fields[1].Fingerprint))
	}
}

func TestMaskFieldsRejectsEmptyEntryAndField(t *testing.T) {
	v := mustVault(t)
	if _, err := v.MaskFields("", map[string]string{"phone": "13812345678"}); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("empty entry: got %v, want ErrInvalidEntry", err)
	}
	if _, err := v.MaskFields("entry-2", map[string]string{"": "x"}); !errors.Is(err, impl.ErrInvalidField) {
		t.Fatalf("empty field: got %v, want ErrInvalidField", err)
	}
}

func TestFingerprintIsTenantScoped(t *testing.T) {
	v := mustVault(t)
	a, err := v.FingerprintField("tenant-a", "phone", "13812345678")
	if err != nil {
		t.Fatalf("FingerprintField tenant-a: %v", err)
	}
	b, err := v.FingerprintField("tenant-a", "phone", "13812345678")
	if err != nil {
		t.Fatalf("FingerprintField tenant-a repeat: %v", err)
	}
	c, err := v.FingerprintField("tenant-b", "phone", "13812345678")
	if err != nil {
		t.Fatalf("FingerprintField tenant-b: %v", err)
	}
	if a != b {
		t.Fatalf("same tenant fingerprint differs: %q vs %q", a, b)
	}
	if a == c {
		t.Fatalf("different tenant fingerprint is equal: %q", a)
	}
	if len(a) != 64 {
		t.Fatalf("fingerprint length = %d, want 64", len(a))
	}
}

func TestFingerprintRejectsEmptyInputs(t *testing.T) {
	v := mustVault(t)
	if _, err := v.FingerprintField("tenant-a", "", "13812345678"); !errors.Is(err, impl.ErrInvalidField) {
		t.Fatalf("empty field name: got %v, want ErrInvalidField", err)
	}
	if _, err := v.FingerprintField("tenant-a", "phone", ""); !errors.Is(err, impl.ErrInvalidField) {
		t.Fatalf("empty plaintext: got %v, want ErrInvalidField", err)
	}
}

func TestRequestUnmaskRejectsUnknownField(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	if _, err := v.RequestUnmask("entry-1", []string{"phone", "iban"}, "legal-01"); !errors.Is(err, impl.ErrUnknownField) {
		t.Fatalf("unknown field: got %v, want ErrUnknownField", err)
	}
	if _, err := v.RequestUnmask("entry-1", nil, "legal-01"); !errors.Is(err, impl.ErrNoFields) {
		t.Fatalf("no fields: got %v, want ErrNoFields", err)
	}
}

func TestApproveUnmaskRejectsBadTTL(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone"})
	if _, err := v.ApproveUnmask(req.RequestID, 1000, 0); !errors.Is(err, impl.ErrInvalidTTL) {
		t.Fatalf("zero ttl: got %v, want ErrInvalidTTL", err)
	}
	if _, err := v.ApproveUnmask(req.RequestID, 1000, impl.MaxCredentialTTL+1); !errors.Is(err, impl.ErrInvalidTTL) {
		t.Fatalf("over ttl cap: got %v, want ErrInvalidTTL", err)
	}
}

func TestApproveUnmaskBindsEntryFieldsAndExpiry(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone"})
	cred := mustApprove(t, v, req.RequestID, 2000, 120)
	if cred.EntryID != "entry-1" || cred.PurposeCode != "legal-01" {
		t.Fatalf("credential binding = %+v, want entry-1 and legal-01", cred)
	}
	if len(cred.Fields) != 1 || cred.Fields[0] != "phone" {
		t.Fatalf("credential fields = %v, want [phone]", cred.Fields)
	}
	if cred.ExpiresAt != 2120 || cred.IssuedAt != 2000 {
		t.Fatalf("credential window = %d..%d, want 2000..2120", cred.IssuedAt, cred.ExpiresAt)
	}
	if cred.State != impl.CredentialIssued {
		t.Fatalf("credential state = %q, want issued", cred.State)
	}
	if _, err := v.ApproveUnmask(req.RequestID, 2000, 60); !errors.Is(err, impl.ErrRequestState) {
		t.Fatalf("approve twice: got %v, want ErrRequestState", err)
	}
}

func TestUnmaskReturnsValuesAndAccessRecord(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone", "card"})
	cred := mustApprove(t, v, req.RequestID, 3000, 60)
	res := mustUnmask(t, v, cred.CredentialID, "entry-1", 3010)
	if res.Values["phone"] != "13812345678" || res.Values["card"] != "6217000011111234" {
		t.Fatalf("unmasked values = %v, want original plaintext", res.Values)
	}
	if res.AccessNo != 1 {
		t.Fatalf("access no = %d, want 1", res.AccessNo)
	}
	records, err := v.AuditAccess("entry-1")
	if err != nil {
		t.Fatalf("AuditAccess: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("access records = %d, want 1", len(records))
	}
	if records[0].PurposeCode != "legal-01" || len(records[0].Fields) != 2 {
		t.Fatalf("access record = %+v, want purpose legal-01 with two fields", records[0])
	}
	state, err := v.CredentialState(cred.CredentialID, 3010)
	if err != nil {
		t.Fatalf("CredentialState: %v", err)
	}
	if state != impl.CredentialUsed {
		t.Fatalf("credential state = %q, want used", state)
	}
}

func TestUnmaskRejectsExpiredCredential(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone"})
	cred := mustApprove(t, v, req.RequestID, 4000, 30)
	if _, err := v.Unmask(cred.CredentialID, "entry-1", 4030); !errors.Is(err, impl.ErrCredentialExpired) {
		t.Fatalf("unmask at expiry: got %v, want ErrCredentialExpired", err)
	}
	records, err := v.AuditAccess("entry-1")
	if err != nil {
		t.Fatalf("AuditAccess: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("access records after expired attempt = %d, want 0", len(records))
	}
	fields, err := v.ListMasked("entry-1")
	if err != nil {
		t.Fatalf("ListMasked: %v", err)
	}
	if len(fields) != 1 || fields[0].Mask != "138****5678" {
		t.Fatalf("masked fields after expired attempt = %+v, want masked phone", fields)
	}
}

func TestUnmaskRejectsEntryMismatch(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	if _, err := v.MaskFields("entry-2", map[string]string{"phone": "13900000000"}); err != nil {
		t.Fatalf("MaskFields entry-2: %v", err)
	}
	req := mustRequest(t, v, []string{"phone"})
	cred := mustApprove(t, v, req.RequestID, 5000, 60)
	if _, err := v.Unmask(cred.CredentialID, "entry-2", 5010); !errors.Is(err, impl.ErrCredentialEntryMismatch) {
		t.Fatalf("unmask on wrong entry: got %v, want ErrCredentialEntryMismatch", err)
	}
	if _, err := v.Unmask(cred.CredentialID, "entry-1", 5010); err != nil {
		t.Fatalf("unmask on bound entry after mismatch should succeed: %v", err)
	}
}

func TestUnmaskRejectsSecondUse(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone"})
	cred := mustApprove(t, v, req.RequestID, 6000, 60)
	mustUnmask(t, v, cred.CredentialID, "entry-1", 6010)
	if _, err := v.Unmask(cred.CredentialID, "entry-1", 6011); !errors.Is(err, impl.ErrCredentialUsed) {
		t.Fatalf("second unmask: got %v, want ErrCredentialUsed", err)
	}
}

func TestRevokeUnmaskBlocksUse(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone"})
	cred := mustApprove(t, v, req.RequestID, 7000, 60)
	if err := v.RevokeUnmask(cred.CredentialID, 7010); err != nil {
		t.Fatalf("RevokeUnmask: %v", err)
	}
	if _, err := v.Unmask(cred.CredentialID, "entry-1", 7011); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("unmask after revoke: got %v, want ErrCredentialRevoked", err)
	}
	if err := v.RevokeUnmask(cred.CredentialID, 7012); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("second revoke: got %v, want ErrCredentialRevoked", err)
	}
	state, err := v.CredentialState(cred.CredentialID, 7012)
	if err != nil {
		t.Fatalf("CredentialState: %v", err)
	}
	if state != impl.CredentialRevoked {
		t.Fatalf("credential state = %q, want revoked", state)
	}
}

func TestConcurrentUnmaskSucceedsOnce(t *testing.T) {
	v := mustVault(t)
	seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone"})
	cred := mustApprove(t, v, req.RequestID, 8000, 60)
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	usedErrs := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := v.Unmask(cred.CredentialID, "entry-1", 8010)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrCredentialUsed):
				usedErrs++
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("concurrent unmask successes = %d, want 1", success)
	}
	if usedErrs != workers-1 {
		t.Fatalf("concurrent unmask used errors = %d, want %d", usedErrs, workers-1)
	}
	records, err := v.AuditAccess("entry-1")
	if err != nil {
		t.Fatalf("AuditAccess: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("access records = %d, want 1", len(records))
	}
}

func TestRemaskKeepsMaskedSetAndFingerprint(t *testing.T) {
	v := mustVault(t)
	original := seedEntry(t, v)
	req := mustRequest(t, v, []string{"phone"})
	cred := mustApprove(t, v, req.RequestID, 9000, 60)
	mustUnmask(t, v, cred.CredentialID, "entry-1", 9010)
	remasked, err := v.Remask("entry-1")
	if err != nil {
		t.Fatalf("Remask: %v", err)
	}
	if len(remasked.Fields) != len(original.Fields) {
		t.Fatalf("remasked fields = %d, want %d", len(remasked.Fields), len(original.Fields))
	}
	for i := range original.Fields {
		if remasked.Fields[i].Name != original.Fields[i].Name {
			t.Fatalf("remasked field %d name = %q, want %q", i, remasked.Fields[i].Name, original.Fields[i].Name)
		}
		if remasked.Fields[i].Mask != original.Fields[i].Mask {
			t.Fatalf("remasked field %q mask = %q, want %q", remasked.Fields[i].Name, remasked.Fields[i].Mask, original.Fields[i].Mask)
		}
		if remasked.Fields[i].Fingerprint != original.Fields[i].Fingerprint {
			t.Fatalf("remasked field %q fingerprint changed", remasked.Fields[i].Name)
		}
	}
	listed, err := v.ListMasked("entry-1")
	if err != nil {
		t.Fatalf("ListMasked: %v", err)
	}
	if len(listed) != len(original.Fields) || listed[1].Mask != "138****5678" {
		t.Fatalf("ListMasked after remask = %+v, want original masked set", listed)
	}
}
