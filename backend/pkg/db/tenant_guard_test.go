package db_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/tenant"
)

func TestNewScopedFilter_RejectsMissingTenant(t *testing.T) {
	_, err := db.NewScopedFilter(context.Background(), map[string]any{"sku": "ABC"})
	if !errors.Is(err, db.ErrUnscopedQuery) {
		t.Fatalf("expected ErrUnscopedQuery, got %v", err)
	}
}

func TestNewScopedFilter_EnforcesTenantID(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{TenantID: "ten_99"})
	f, err := db.NewScopedFilter(ctx, map[string]any{"tenant_id": "ten_evil", "sku": "ABC"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f.Criteria["tenant_id"] != "ten_99" {
		t.Fatalf("expected verified tenant_id to override caller criteria, got %v", f.Criteria["tenant_id"])
	}
}

func TestNewBranchScopedFilter_AndSequences(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID:  "ten_99",
		BranchID:  "br_1",
		BranchIDs: []string{"br_1"},
	})
	if _, err := db.NewBranchScopedFilter(ctx, "br_2", nil); !errors.Is(err, db.ErrCrossBranchAccess) {
		t.Fatalf("expected ErrCrossBranchAccess, got %v", err)
	}
	bf, err := db.NewBranchScopedFilter(ctx, "", map[string]any{"status": "OPEN"})
	if err != nil || bf.BranchID != "br_1" || bf.Criteria["branch_id"] != "br_1" {
		t.Fatalf("unexpected branch scoped filter: %+v err=%v", bf, err)
	}

	seq := db.NewMemorySequenceGenerator()
	fy := db.FiscalYearIndia(time.Date(2026, time.December, 2, 0, 0, 0, 0, time.UTC))
	if fy != "26-27" {
		t.Fatalf("expected fiscal year 26-27, got %s", fy)
	}
	n1, _ := seq.NextDocNumber(ctx, "ten_99", "INV", fy)
	n2, _ := seq.NextDocNumber(ctx, "ten_99", "INV", fy)
	if n1 != "INV/26-27/000001" || n2 != "INV/26-27/000002" {
		t.Fatalf("unexpected sequence numbers: %s, %s", n1, n2)
	}
}

func TestBuildAutoEncryptionOptions(t *testing.T) {
	if _, err := db.BuildAutoEncryptionOptions(db.AtlasPSCConfig{
		CSFLEEnabled:     true,
		CSFLEKMSProvider: "local",
	}); err == nil {
		t.Fatalf("expected error for invalid local CMK")
	}
	rawKey := make([]byte, 96)
	ae, err := db.BuildAutoEncryptionOptions(db.AtlasPSCConfig{
		CSFLEEnabled:           true,
		CSFLEKMSProvider:       "local",
		CSFLEMasterKeyB64:      base64.StdEncoding.EncodeToString(rawKey),
		CSFLEKeyVaultNamespace: "encryption.__khataVault",
	})
	if err != nil || ae.KeyVaultNamespace != "encryption.__khataVault" {
		t.Fatalf("unexpected auto encryption opts: %+v err=%v", ae, err)
	}
	gcpAE, err := db.BuildAutoEncryptionOptions(db.AtlasPSCConfig{
		CSFLEEnabled:     true,
		CSFLEKMSProvider: "gcp",
	})
	if err != nil || !strings.Contains(gcpAE.KeyVaultNamespace, "encryption") {
		t.Fatalf("unexpected gcp csfle opts: %+v err=%v", gcpAE, err)
	}
}
