package tenant_test

import (
	"context"
	"testing"

	"github.com/khata-erp/backend/pkg/tenant"
)

func TestSecurityContext_BranchAndPermissionChecks(t *testing.T) {
	sc := tenant.SecurityContext{
		TenantID:    "ten_01",
		BranchID:    "br_1",
		BranchIDs:   []string{"br_1", "br_2"},
		ActorID:     "usr_1",
		Permissions: map[string]struct{}{"sales:invoice:create": {}},
	}

	if !sc.HasBranchAccess("br_1") || !sc.HasBranchAccess("br_2") {
		t.Fatalf("expected access to br_1 and br_2")
	}
	if sc.HasBranchAccess("br_3") {
		t.Fatalf("expected br_3 access to be denied")
	}
	if !sc.HasPermission("sales:invoice:create") || sc.HasPermission("sales:invoice:void") {
		t.Fatalf("unexpected permission check result")
	}

	ctx := tenant.WithContext(context.Background(), sc)
	br, err := tenant.MustBranchID(ctx)
	if err != nil || br != "br_1" {
		t.Fatalf("expected br_1, got %q err=%v", br, err)
	}
}
