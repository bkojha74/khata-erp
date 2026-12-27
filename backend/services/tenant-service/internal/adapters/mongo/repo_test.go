package mongoadapter

import (
	"strings"
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
)

func TestRepoEncryption_TenantAndBranch(t *testing.T) {
	key := []byte("tenant-repo-enc-test-key-32bytes!")
	c, err := auth.NewDataCipher(key, auth.AlgXChaCha20Poly1305)
	if err != nil {
		t.Fatalf("NewDataCipher error: %v", err)
	}
	r := &Repo{cipher: c}

	ten := domain.Tenant{
		TenantID:   "ten_1",
		TenantCode: "sharma",
		TaxProfile: domain.TaxProfile{
			GSTIN:      "27AABCU9603R1ZM",
			LegalName:  "Sharma Kirana Pvt Ltd",
			PostalCode: "400001",
		},
		Branding: domain.Branding{
			LogoLightURL: "https://cdn.example.com/ten_1/logo-light.png",
			LogoDarkURL:  "https://cdn.example.com/ten_1/logo-dark.png",
			ShopImageURL: "https://cdn.example.com/ten_1/shop.jpg",
			FaviconURL:   "https://cdn.example.com/ten_1/favicon.ico",
			StampURL:     "https://cdn.example.com/ten_1/stamp.png",
		},
	}
	encT, err := r.encryptTenant(ten)
	if err != nil {
		t.Fatalf("encryptTenant error: %v", err)
	}
	for _, v := range []string{
		encT.TaxProfile.GSTIN, encT.TaxProfile.LegalName, encT.TaxProfile.PostalCode,
		encT.Branding.LogoLightURL, encT.Branding.LogoDarkURL, encT.Branding.ShopImageURL,
		encT.Branding.FaviconURL, encT.Branding.StampURL,
	} {
		if !strings.HasPrefix(v, "enc:xchacha20-poly1305:v1:") {
			t.Fatalf("expected encrypted tenant field, got %q", v)
		}
	}
	if err := r.decryptTenant(&encT); err != nil {
		t.Fatalf("decryptTenant error: %v", err)
	}
	if encT.TaxProfile != ten.TaxProfile || encT.Branding != ten.Branding {
		t.Fatalf("decrypted tenant mismatch: got tax=%+v branding=%+v", encT.TaxProfile, encT.Branding)
	}

	br := domain.Branch{
		BranchID:     "br_1",
		Address:      "Shop 4, Dadar Market",
		ManagerName:  "Suresh Patil",
		ManagerEmail: "suresh@sharma.in",
	}
	encB, err := r.encryptBranch(br)
	if err != nil {
		t.Fatalf("encryptBranch error: %v", err)
	}
	for _, v := range []string{encB.Address, encB.ManagerName, encB.ManagerEmail} {
		if !auth.IsEncrypted(v) {
			t.Fatalf("expected encrypted branch PII, got %q", v)
		}
	}
	if err := r.decryptBranch(&encB); err != nil || encB != br {
		t.Fatalf("decrypted branch mismatch: got %+v want %+v err=%v", encB, br, err)
	}
}
