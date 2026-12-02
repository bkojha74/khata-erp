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
