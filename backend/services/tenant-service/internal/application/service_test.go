package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/tenant-service/internal/application"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
)

func TestOnboardClient_AllowsDuplicateCompanyNames(t *testing.T) {
	svc := application.NewService(application.NewMemoryRepo())

	t1, err := svc.OnboardClient(context.Background(), application.OnboardInput{
		PlatformRole: "SOFTWARE_MANAGER",
		CompanyName:  "Sharma Traders",
		StateCode:    "27",
	})
	if err != nil {
		t.Fatalf("failed onboarding first client: %v", err)
	}

	t2, err := svc.OnboardClient(context.Background(), application.OnboardInput{
		PlatformRole: "SOFTWARE_MANAGER",
		CompanyName:  "Sharma Traders",
		StateCode:    "29",
	})
	if err != nil {
		t.Fatalf("failed onboarding second client with identical name: %v", err)
	}

	if t1.TenantID == t2.TenantID || t1.TenantCode == t2.TenantCode {
		t.Fatalf("expected unique TenantID and TenantCode for same-name clients")
	}
}

func TestTenantLifecycle_BrandingStatusAndQuotas(t *testing.T) {
	aud := audit.NewMemoryPublisher()
	ob := outbox.NewMemoryStore()
	svc := application.NewServiceWithEvents(application.NewMemoryRepo(), aud, ob)

	mgrCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID:     "platform",
		ActorID:      "sm_1",
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "SOFTWARE_MANAGER",
	})

	created, err := svc.OnboardClient(mgrCtx, application.OnboardInput{
		CompanyName:  "Gupta Kirana",
		CustomDomain: "erp.guptakirana.in",
		StateCode:    "27",
		GSTRegime:    "COMPOSITION",
	})
	if err != nil {
		t.Fatalf("onboard failed: %v", err)
	}
	if created.TaxProfile.GSTRegime != "COMPOSITION" || created.TaxProfile.GSTEnabled {
		t.Fatalf("expected composition regime with gst_enabled=false, got %+v", created.TaxProfile)
	}

	resolved, err := svc.Resolve(context.Background(), "", "erp.guptakirana.in")
	if err != nil || resolved.TenantID != created.TenantID {
		t.Fatalf("domain resolve failed: %+v err=%v", resolved, err)
	}

	if _, err := svc.UpdateStatus(mgrCtx, created.TenantID, domain.StatusSuspended); err != nil {
		t.Fatalf("suspend failed: %v", err)
	}
	if err := svc.CheckQuota(context.Background(), created.TenantID, "users", 25); !errors.Is(err, application.ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got %v", err)
	}
	if len(ob.All()) < 2 {
		t.Fatalf("expected outbox events for onboard + suspend, got %d", len(ob.All()))
	}
}

func TestCreateBranch_AllowsMultiBranchAndDerivesCode(t *testing.T) {
	svc := application.NewService(application.NewMemoryRepo())
	mgrCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID:     "platform",
		ActorID:      "sm_1",
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "SOFTWARE_MANAGER",
	})
	created, err := svc.OnboardClient(mgrCtx, application.OnboardInput{
		CompanyName: "Branch Mart",
		StateCode:   "27",
	})
	if err != nil {
		t.Fatalf("onboard failed: %v", err)
	}
	br, err := svc.CreateBranch(context.Background(), created.TenantID, application.CreateBranchInput{
		Name:      "Warehouse Branch",
		StateCode: "27",
	})
	if err != nil {
		t.Fatalf("expected second branch creation to succeed, got %v", err)
	}
	if br.Code != "WAREHOUSE-BRANCH" || br.IsDefault {
		t.Fatalf("unexpected branch attributes: %+v", br)
	}
	all, err := svc.ListBranches(context.Background(), created.TenantID)
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 branches, got %d err=%v", len(all), err)
	}

	// Platform admin reduces global branch limit to 2 -> 3rd branch must be rejected for all tenants.
	if _, err := svc.UpdatePlatformConfig(mgrCtx, application.UpdatePlatformConfigInput{DefaultMaxBranches: 2}); err != nil {
		t.Fatalf("update platform config failed: %v", err)
	}
	if _, err := svc.CreateBranch(context.Background(), created.TenantID, application.CreateBranchInput{Name: "Koramangala Branch"}); !errors.Is(err, application.ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded when global limit reached, got %v", err)
	}

	// Platform admin updates slab rate for tenant.
	updated, err := svc.UpdateTenantPlan(mgrCtx, created.TenantID, application.UpdatePlanInput{
		Tier:                 "PRO",
		SlabLabel:            "Pro Custom",
		MonthlyRatePaise:     199900,
		ExtraBranchRatePaise: 29900,
		MaxUsers:             50,
		MaxSKUs:              15000,
	})
	if err != nil {
		t.Fatalf("update tenant plan failed: %v", err)
	}
	if updated.Plan.Tier != "PRO" || updated.Plan.MonthlyRatePaise != 199900 {
		t.Fatalf("unexpected plan update: %+v", updated.Plan)
	}

	// Assign & reassign manager on branch
	managed, err := svc.UpdateBranchManager(context.Background(), created.TenantID, br.BranchID, application.UpdateBranchManagerInput{
		ManagerUserID: "usr_mgr_1",
		ManagerName:   "Ravi Sharma",
		ManagerEmail:  "ravi@branchmart.in",
	})
	if err != nil || managed.ManagerUserID != "usr_mgr_1" || managed.ManagerName != "Ravi Sharma" {
		t.Fatalf("update branch manager failed: %+v err=%v", managed, err)
	}
}

func TestTenant_ListMarketplaceShopsLocalitySorting(t *testing.T) {
	svc := application.NewService(application.NewMemoryRepo())
	mgrCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "platform", ActorID: "sm_1", PlatformRole: "SOFTWARE_MANAGER", RoleName: "SOFTWARE_MANAGER",
	})
	_, _ = svc.OnboardClient(mgrCtx, application.OnboardInput{CompanyName: "Far Shop", StateCode: "29", PostalCode: "560001"})
	_, _ = svc.OnboardClient(mgrCtx, application.OnboardInput{CompanyName: "Same District Store", StateCode: "27", PostalCode: "400050"})
	_, _ = svc.OnboardClient(mgrCtx, application.OnboardInput{CompanyName: "Exact PIN Kirana", StateCode: "27", PostalCode: "400001"})

	shops, err := svc.ListMarketplaceShops(context.Background(), "400001", "")
	if err != nil || len(shops) != 3 {
		t.Fatalf("expected 3 shops, got %d err=%v", len(shops), err)
	}
	if shops[0].CompanyName != "Exact PIN Kirana" || shops[0].LocalityMatch != "EXACT_PIN" {
		t.Fatalf("expected Exact PIN Kirana first, got %+v", shops[0])
	}
	if shops[1].CompanyName != "Same District Store" || shops[1].LocalityMatch != "SAME_PIN_PREFIX" {
		t.Fatalf("expected Same District Store second, got %+v", shops[1])
	}
}
