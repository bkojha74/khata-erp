package mongoadapter

import (
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
)

func TestRepoEncryption_CustomerAndEntry(t *testing.T) {
	key := []byte("khata-repo-enc-test-key-32bytes!!")
	c, err := auth.NewDataCipher(key, auth.AlgAES256GCM)
	if err != nil {
		t.Fatalf("NewDataCipher error: %v", err)
	}
	r := &Repo{blindKey: key, cipher: c}

	cust := domain.Customer{
		CustomerID: "cust_1",
		TenantID:   "ten_1",
		Name:       "Meena Traders",
		Phone:      "+919988776655",
		GSTIN:      "29AABCU9603R1ZN",
	}
	encC, err := r.encryptCustomer(cust)
	if err != nil {
		t.Fatalf("encryptCustomer error: %v", err)
	}
	if !auth.IsEncrypted(encC.Name) || !auth.IsEncrypted(encC.Phone) || !auth.IsEncrypted(encC.GSTIN) {
		t.Fatalf("expected customer PII encrypted, got %+v", encC)
	}
	if encC.PhoneHash == "" || len(encC.PhoneSearchTokens) == 0 {
		t.Fatalf("expected blind search tokens on encrypted customer")
	}
	if err := r.decryptCustomer(&encC); err != nil {
		t.Fatalf("decryptCustomer error: %v", err)
	}
	if encC.Name != cust.Name || encC.Phone != cust.Phone || encC.GSTIN != cust.GSTIN {
		t.Fatalf("decrypted customer mismatch: %+v", encC)
	}

	entry := domain.KhataEntry{EntryID: "ent_1", Notes: "Paid cash at counter by Ramesh"}
	encE, err := r.encryptEntry(entry)
	if err != nil || !auth.IsEncrypted(encE.Notes) {
		t.Fatalf("expected encrypted entry notes, got %q err=%v", encE.Notes, err)
	}
	if err := r.decryptEntry(&encE); err != nil || encE.Notes != entry.Notes {
		t.Fatalf("decrypted entry mismatch: %q err=%v", encE.Notes, err)
	}
}
