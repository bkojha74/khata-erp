package httpadapter_test

import (
	"bytes"
	"encoding/base64"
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

	// 4. Reminder dispatch + notification listing (read-only user blocked; writer allowed)
	scReadOnly := tenant.SecurityContext{
		TenantID:    "ten_1",
		ActorID:     "usr_acct",
		Permissions: map[string]struct{}{"khatabook:entry:read": {}},
	}
	reqRemDenied := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/reminders", bytes.NewBufferString(`{"channel":"WHATSAPP","recipient":"+919876543210","customer_id":"cust_1","message":"Due balance Rs 250"}`))
	auth.InjectSecurityHeaders(reqRemDenied.Header, scReadOnly)
	recRemDenied := httptest.NewRecorder()
	mux.ServeHTTP(recRemDenied, reqRemDenied)
	if recRemDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for read-only reminder send, got %d", recRemDenied.Code)
	}

	scAdmin := tenant.SecurityContext{
		TenantID:    "ten_1",
		ActorID:     "usr_acct",
		Permissions: map[string]struct{}{"khatabook:entry:create": {}, "notifications:read": {}},
	}
	reqRem := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/reminders", bytes.NewBufferString(`{"channel":"WHATSAPP","recipient":"+919876543210","customer_id":"cust_1","message":"Due balance Rs 250"}`))
	auth.InjectSecurityHeaders(reqRem.Header, scAdmin)
	recRem := httptest.NewRecorder()
	mux.ServeHTTP(recRem, reqRem)
	if recRem.Code != http.StatusAccepted {
		t.Fatalf("expected 202 reminder, got %d body=%s", recRem.Code, recRem.Body.String())
	}

	reqListN := httptest.NewRequest(http.MethodGet, "/api/v1/notifications?channel=WHATSAPP", nil)
	auth.InjectSecurityHeaders(reqListN.Header, scAdmin)
	recListN := httptest.NewRecorder()
	mux.ServeHTTP(recListN, reqListN)
	if recListN.Code != http.StatusOK || !bytes.Contains(recListN.Body.Bytes(), []byte(`"WHATSAPP"`)) {
		t.Fatalf("expected notifications list, got %d body=%s", recListN.Code, recListN.Body.String())
	}

	// 5. Pub/Sub consumer appends to tenant chain
	psEvt, _ := json.Marshal(map[string]any{"tenant_id": "ten_1", "topic": "sales.completed", "event_type": "SaleCompleted", "aggregate_id": "inv_99", "txn_id": "txn_99"})
	psEnv, _ := json.Marshal(map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString(psEvt)}})
	reqPS := httptest.NewRequest(http.MethodPost, "/internal/v1/events/pubsub", bytes.NewReader(psEnv))
	recPS := httptest.NewRecorder()
	mux.ServeHTTP(recPS, reqPS)
	if recPS.Code != http.StatusNoContent {
		t.Fatalf("expected 204 from pubsub push, got %d body=%s", recPS.Code, recPS.Body.String())
	}
}
