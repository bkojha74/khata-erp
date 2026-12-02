package db_test

import (
	"context"
	"errors"
	"testing"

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
