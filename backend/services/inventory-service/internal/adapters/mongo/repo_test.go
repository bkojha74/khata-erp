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

	item := domain.Item{ItemID: "itm_1", TenantID: "ten_1", ImageURL: "https://cdn.example.com/ten_1/item.png"}
	if err := c.EncryptFields(&item.ImageURL); err != nil {
		t.Fatalf("EncryptFields item.ImageURL error: %v", err)
	}
	if !auth.IsEncrypted(item.ImageURL) {
		t.Fatalf("expected item.ImageURL encrypted, got %q", item.ImageURL)
	}
	if err := c.DecryptFields(&item.ImageURL); err != nil || item.ImageURL != "https://cdn.example.com/ten_1/item.png" {
		t.Fatalf("decrypted item.ImageURL mismatch: %q err=%v", item.ImageURL, err)
	}
}

func TestMongoSanitizers(t *testing.T) {
	if got, ok := sanitizeSafeID("  01JTESTULID1234567890ABCD  "); !ok || got != "01JTESTULID1234567890ABCD" {
		t.Fatalf("expected valid ULID to pass, got %q ok=%v", got, ok)
	}
	if got, ok := sanitizeSafeID("itm_1-alpha"); !ok || got != "itm_1-alpha" {
		t.Fatalf("expected alphanumeric/underscore/hyphen ID to pass, got %q ok=%v", got, ok)
	}
	for _, bad := range []string{"", `{"$ne":null}`, "foo.bar", "id with spaces", "bad$id"} {
		if got, ok := sanitizeSafeID(bad); ok {
			t.Fatalf("expected unsafe ID %q to be rejected, got %q", bad, got)
		}
	}
	if st, ok := sanitizeTransferStatus(" in_transit "); !ok || st != domain.TransferInTransit {
		t.Fatalf("expected IN_TRANSIT status, got %q ok=%v", st, ok)
	}
	if _, ok := sanitizeTransferStatus(`{"$gt":""}`); ok {
		t.Fatalf("expected unsafe transfer status to be rejected")
	}
}
