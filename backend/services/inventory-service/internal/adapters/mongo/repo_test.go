package mongoadapter

import (
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/inventory-service/internal/domain"
)

func TestRepoEncryption_Supplier(t *testing.T) {
	key := []byte("inv-repo-enc-test-key-32bytes!!!")
	c, err := auth.NewDataCipher(key, auth.AlgChaCha20Poly1305)
	if err != nil {
		t.Fatalf("NewDataCipher error: %v", err)
	}
	sup := domain.Supplier{
		SupplierID: "sup_1",
		TenantID:   "ten_1",
		Name:       "Bharat Distributors",
		Phone:      "+919112233445",
		GSTIN:      "27BBBCU9603R1ZP",
	}
	if err := c.EncryptFields(&sup.Name, &sup.Phone, &sup.GSTIN); err != nil {
		t.Fatalf("EncryptFields error: %v", err)
	}
	if !auth.IsEncrypted(sup.Name) || !auth.IsEncrypted(sup.Phone) || !auth.IsEncrypted(sup.GSTIN) {
		t.Fatalf("expected supplier PII encrypted: %+v", sup)
	}
	if err := c.DecryptFields(&sup.Name, &sup.Phone, &sup.GSTIN); err != nil {
		t.Fatalf("DecryptFields error: %v", err)
	}
	if sup.Name != "Bharat Distributors" || sup.Phone != "+919112233445" || sup.GSTIN != "27BBBCU9603R1ZP" {
		t.Fatalf("decrypted supplier mismatch: %+v", sup)
	}
}
