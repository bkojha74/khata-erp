package application_test

import (
	"context"
	"testing"

	"github.com/khata-erp/backend/services/tenant-service/internal/application"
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
