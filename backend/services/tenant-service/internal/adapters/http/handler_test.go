package httpadapter_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/tenant"
	httpadapter "github.com/khata-erp/backend/services/tenant-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/tenant-service/internal/application"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
)

func TestTenantHTTP_OnboardResolveAndRebrand(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-secret"))
	svc := application.NewService(application.NewMemoryRepo())
	mux := http.NewServeMux()
	httpadapter.RegisterRoutes(mux, svc, tm)

	// 1. Non-software-manager rejected with 403 even if platform_role sent in JSON body
	reqForbid := httptest.NewRequest(http.MethodPost, "/internal/v1/tenants", bytes.NewBufferString(`{"platform_role":"SOFTWARE_MANAGER","company_name":"Evil Corp","state_code":"27"}`))
	auth.InjectSecurityHeaders(reqForbid.Header, tenant.SecurityContext{
		TenantID:     "ten_other",
		ActorID:      "usr_1",
		PlatformRole: "NONE",
	})
	recForbid := httptest.NewRecorder()
	mux.ServeHTTP(recForbid, reqForbid)
	if recForbid.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-SOFTWARE_MANAGER header, got %d", recForbid.Code)
	}

	// 2. Software Manager onboards tenant
	reqCreate := httptest.NewRequest(http.MethodPost, "/internal/v1/tenants", bytes.NewBufferString(`{"company_name":"Sharma Traders","state_code":"27"}`))
	auth.InjectSecurityHeaders(reqCreate.Header, tenant.SecurityContext{
		TenantID:     "platform",
		ActorID:      "sm_1",
		PlatformRole: "SOFTWARE_MANAGER",
	})
	recCreate := httptest.NewRecorder()
	mux.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d body=%s", recCreate.Code, recCreate.Body.String())
	}
	var created domain.Tenant
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)

	// 3. Resolve by tenant_code
	reqRes := httptest.NewRequest(http.MethodGet, "/internal/v1/tenants/resolve?code="+created.TenantCode, nil)
	recRes := httptest.NewRecorder()
	mux.ServeHTTP(recRes, reqRes)
	if recRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on resolve, got %d", recRes.Code)
	}

	// 4. Rebrand via PUT /api/v1/tenant/branding
	reqBrand := httptest.NewRequest(http.MethodPut, "/api/v1/tenant/branding", bytes.NewBufferString(`{"primary_hex":"#112233","secondary_hex":"#223344","accent_hex":"#FF9900"}`))
	auth.InjectSecurityHeaders(reqBrand.Header, tenant.SecurityContext{
		TenantID:    created.TenantID,
		ActorID:     "usr_admin",
		Permissions: map[string]struct{}{"tenant:admin:manage": {}},
	})
	recBrand := httptest.NewRecorder()
	mux.ServeHTTP(recBrand, reqBrand)
	if recBrand.Code != http.StatusOK {
		t.Fatalf("expected 200 on rebrand, got %d", recBrand.Code)
	}

	// 5. Non-platform user cannot update platform config or tenant plan
	reqNonPlat := httptest.NewRequest(http.MethodPut, "/internal/v1/platform/config", bytes.NewBufferString(`{"default_max_branches":10}`))
	auth.InjectSecurityHeaders(reqNonPlat.Header, tenant.SecurityContext{
		TenantID:     created.TenantID,
		ActorID:      "usr_admin",
		PlatformRole: "NONE",
	})
	recNonPlat := httptest.NewRecorder()
	mux.ServeHTTP(recNonPlat, reqNonPlat)
	if recNonPlat.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-SOFTWARE_MANAGER on platform config, got %d", recNonPlat.Code)
	}

	// 6. Software Manager sets global branch limit to 3 and updates tenant slab rate
	reqCfg := httptest.NewRequest(http.MethodPut, "/internal/v1/platform/config", bytes.NewBufferString(`{"default_max_branches":3}`))
	auth.InjectSecurityHeaders(reqCfg.Header, tenant.SecurityContext{
		TenantID:     "platform",
		ActorID:      "sm_1",
		PlatformRole: "SOFTWARE_MANAGER",
	})
	recCfg := httptest.NewRecorder()
	mux.ServeHTTP(recCfg, reqCfg)
	if recCfg.Code != http.StatusOK {
		t.Fatalf("expected 200 on platform config update, got %d body=%s", recCfg.Code, recCfg.Body.String())
	}

	reqPlan := httptest.NewRequest(http.MethodPatch, "/internal/v1/tenants/"+created.TenantID+"/plan", bytes.NewBufferString(`{"tier":"PRO","monthly_rate_paise":249900,"max_users":75,"max_skus":25000}`))
	auth.InjectSecurityHeaders(reqPlan.Header, tenant.SecurityContext{
		TenantID:     "platform",
		ActorID:      "sm_1",
		PlatformRole: "SOFTWARE_MANAGER",
	})
	recPlan := httptest.NewRecorder()
	mux.ServeHTTP(recPlan, reqPlan)
	if recPlan.Code != http.StatusOK {
		t.Fatalf("expected 200 on tenant plan update, got %d body=%s", recPlan.Code, recPlan.Body.String())
	}
}
