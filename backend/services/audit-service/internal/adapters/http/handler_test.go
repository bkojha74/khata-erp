package httpadapter_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/tenant"
	httpadapter "github.com/khata-erp/backend/services/audit-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/audit-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
)

func TestAuditHTTP_EndpointsAndRBAC(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-secret"))
	svc := application.NewService(memory.NewRepo(), application.NewMemoryNotificationSender())
	mux := http.NewServeMux()
	httpadapter.RegisterRoutes(mux, svc, tm)

	// 1. Ingest audit event via internal endpoint
	reqIngest := httptest.NewRequest(http.MethodPost, "/internal/v1/audit/events", bytes.NewBufferString(`{"tenant_id":"ten_1","actor_id":"usr_1","role_name":"TENANT_ADMIN","action":"ITEM_CREATED","entity_type":"item","entity_id":"itm_1","trace_id":"tr_1"}`))
	recIngest := httptest.NewRecorder()
	mux.ServeHTTP(recIngest, reqIngest)
	if recIngest.Code != http.StatusCreated {
		t.Fatalf("expected 201 on ingest, got %d body=%s", recIngest.Code, recIngest.Body.String())
	}

	// 2. Cashier without audit:log:read gets 403
	reqDenied := httptest.NewRequest(http.MethodGet, "/api/v1/audit/events", nil)
	auth.InjectSecurityHeaders(reqDenied.Header, tenant.SecurityContext{
		TenantID:    "ten_1",
		ActorID:     "usr_cash",
		Permissions: map[string]struct{}{"sales:invoice:create": {}},
	})
	recDenied := httptest.NewRecorder()
	mux.ServeHTTP(recDenied, reqDenied)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", recDenied.Code)
	}

	// 3. Auditor with audit:log:read verifies valid chain
	reqVerify := httptest.NewRequest(http.MethodGet, "/api/v1/audit/verify", nil)
	auth.InjectSecurityHeaders(reqVerify.Header, tenant.SecurityContext{
		TenantID:    "ten_1",
		ActorID:     "usr_acct",
		Permissions: map[string]struct{}{"audit:log:read": {}},
	})
	recVerify := httptest.NewRecorder()
	mux.ServeHTTP(recVerify, reqVerify)
	if recVerify.Code != http.StatusOK {
		t.Fatalf("expected 200 on verify, got %d", recVerify.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(recVerify.Body.Bytes(), &body)
	if body["valid"] != true {
		t.Fatalf("expected valid=true, got %+v", body)
	}
}
