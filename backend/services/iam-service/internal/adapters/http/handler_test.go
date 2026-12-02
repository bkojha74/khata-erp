package httpadapter_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/tenant"
	httpadapter "github.com/khata-erp/backend/services/iam-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/iam-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/iam-service/internal/application"
)

func TestIAMHTTP_RegisterMemberLoginAndRoles(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-secret"))
	svc := application.NewService(memory.NewRepo(), auth.NewPBKDF2Hasher(10000), tm, auth.NewMemoryRevocationChecker(), audit.NewMemoryPublisher())
	mux := http.NewServeMux()
	httpadapter.RegisterRoutes(mux, svc, tm)

	// 1. Register user
	reqReg := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(`{"email":"cashier@sharma.in","phone":"9911223344","password":"StrongPassword#1"}`))
	recReg := httptest.NewRecorder()
	mux.ServeHTTP(recReg, reqReg)
	if recReg.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d", recReg.Code)
	}
	var regResp struct {
		UserID string `json:"user_id"`
	}
	_ = json.Unmarshal(recReg.Body.Bytes(), &regResp)

	// 2. Assign membership
	reqMem := httptest.NewRequest(http.MethodPost, "/api/v1/iam/members", bytes.NewBufferString(`{"user_id":"`+regResp.UserID+`","company_name":"Sharma Traders","role_name":"CASHIER"}`))
	auth.InjectSecurityHeaders(reqMem.Header, tenant.SecurityContext{
		TenantID:    "ten_1",
		TenantCode:  "sharma-101",
		ActorID:     "usr_admin",
		Permissions: map[string]struct{}{"*": {}},
	})
	recMem := httptest.NewRecorder()
	mux.ServeHTTP(recMem, reqMem)
	if recMem.Code != http.StatusCreated {
		t.Fatalf("expected 201 on add member, got %d body=%s", recMem.Code, recMem.Body.String())
	}

	// 3. Login returns JWT
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"identifier":"cashier@sharma.in","password":"StrongPassword#1","device_id":"d1"}`))
	recLogin := httptest.NewRecorder()
	mux.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d body=%s", recLogin.Code, recLogin.Body.String())
	}
	var loginResp application.LoginResult
	_ = json.Unmarshal(recLogin.Body.Bytes(), &loginResp)
	if loginResp.AccessToken == "" {
		t.Fatalf("expected non-empty access token")
	}

	// 4. Cashier cannot create custom role (403)
	reqRole := httptest.NewRequest(http.MethodPost, "/api/v1/iam/roles", bytes.NewBufferString(`{"name":"CUSTOM","permissions":["*"]}`))
	reqRole.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	recRole := httptest.NewRecorder()
	mux.ServeHTTP(recRole, reqRole)
	if recRole.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cashier creating role, got %d", recRole.Code)
	}
}
