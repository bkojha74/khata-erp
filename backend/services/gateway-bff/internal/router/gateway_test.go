package router_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/ratelimit"
	"github.com/khata-erp/backend/services/gateway-bff/internal/router"
)

func TestGateway_AuthIdempotencyRevocationAndRateLimit(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)

	rlCfg := ratelimit.DefaultConfig(memCache)
	rlCfg.AuthIPPolicy = ratelimit.Policy{Name: "auth_ip", Limit: 2, Window: time.Minute}
	rlCfg.TenantPolicy = ratelimit.Policy{Name: "tenant_api", Limit: 2, Window: time.Minute}
	rlCfg.PublicIPPolicy = ratelimit.Policy{Name: "pub_ip", Limit: 20, Window: time.Minute}

	salesCalls := 0
	salesMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		salesCalls++
		if r.Header.Get(auth.HeaderTenantID) != "ten_01" {
			t.Fatalf("missing injected tenant header, got %q", r.Header.Get(auth.HeaderTenantID))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"invoice_number": "INV/26-27/000001"})
	}))
	defer salesMock.Close()

	dummy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer dummy.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		TenantURL:    dummy.URL,
		IAMURL:       dummy.URL,
		InventoryURL: dummy.URL,
		SalesURL:     salesMock.URL,
		KhatabookURL: dummy.URL,
		ReportingURL: dummy.URL,
		AuditURL:     dummy.URL,
		Limiter:      ratelimit.NewLimiter(rlCfg),
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	tok, _ := tm.Sign(auth.Claims{
		Subject:      "usr_1",
		TenantID:     "ten_01",
		BranchID:     "br_1",
		RoleName:     "CASHIER",
		TokenVersion: 1,
		Permissions:  []string{"sales:invoice:create"},
		IssuedAt:     1,
		ExpiresAt:    9999999999,
	})

	// 1) First sale POST routes to sales-service with security headers
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/sales", bytes.NewBufferString(`{"lines":[]}`))
	req1.Header.Set("Authorization", "Bearer "+tok)
	req1.Header.Set("Idempotency-Key", "idem-1")
	rec1 := httptest.NewRecorder()
	gw.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusCreated || salesCalls != 1 {
		t.Fatalf("expected 201 and 1 call, got code=%d calls=%d", rec1.Code, salesCalls)
	}
	if rec1.Header().Get("X-Content-Type-Options") != "nosniff" || rec1.Header().Get("X-RateLimit-Limit") == "" {
		t.Fatalf("missing security or rate-limit headers: %+v", rec1.Header())
	}

	// 2) Replay same Idempotency-Key returns cached response from Redis/CacheStore without hitting downstream
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/sales", bytes.NewBufferString(`{"lines":[]}`))
	req2.Header.Set("Authorization", "Bearer "+tok)
	req2.Header.Set("Idempotency-Key", "idem-1")
	rec2 := httptest.NewRecorder()
	gw.ServeHTTP(rec2, req2)
	if rec2.Header().Get("X-Idempotent-Replay") != "true" || salesCalls != 1 {
		t.Fatalf("expected idempotent replay without second downstream call, calls=%d", salesCalls)
	}

	// 3) 3rd request hits tenant_api limit (Limit=2) -> 429
	reqRL := httptest.NewRequest(http.MethodPost, "/api/v1/sales", bytes.NewBufferString(`{"lines":[]}`))
	reqRL.Header.Set("Authorization", "Bearer "+tok)
	reqRL.Header.Set("Idempotency-Key", "idem-2")
	recRL := httptest.NewRecorder()
	gw.ServeHTTP(recRL, reqRL)
	if recRL.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd tenant request, got %d", recRL.Code)
	}

	// 4) Auth brute-force protection: 3rd login from same IP -> 429
	for i := 0; i < 3; i++ {
		rLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{}`))
		rLogin.RemoteAddr = "198.51.100.77:54321"
		wLogin := httptest.NewRecorder()
		gw.ServeHTTP(wLogin, rLogin)
		if i < 2 && wLogin.Code != http.StatusOK {
			t.Fatalf("login %d expected 200, got %d", i, wLogin.Code)
		}
		if i == 2 && wLogin.Code != http.StatusTooManyRequests {
			t.Fatalf("3rd login expected 429, got %d", wLogin.Code)
		}
	}

	// 5) Cache-backed revocation -> immediate 401
	_ = rev.RevokeUserTokens(t.Context(), "usr_1", 2)
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/sales", bytes.NewBufferString(`{"lines":[]}`))
	req3.Header.Set("Authorization", "Bearer "+tok)
	req3.Header.Set("Idempotency-Key", "idem-3")
	rec3 := httptest.NewRecorder()
	gw.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after cache revocation, got %d", rec3.Code)
	}
}

func TestGateway_PubSubRevocationSync(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)
	dummy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer dummy.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		TenantURL: dummy.URL, IAMURL: dummy.URL, InventoryURL: dummy.URL,
		SalesURL: dummy.URL, KhatabookURL: dummy.URL, ReportingURL: dummy.URL, AuditURL: dummy.URL,
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	tok, _ := tm.Sign(auth.Claims{
		Subject: "usr_ps", TenantID: "ten_ps", BranchID: "br_1", RoleName: "CASHIER",
		TokenVersion: 1, Permissions: []string{"sales:invoice:create"}, IssuedAt: 1, ExpiresAt: 9999999999,
	})

	evtRaw, _ := json.Marshal(map[string]any{
		"tenant_id": "ten_ps", "topic": "iam.session.revoked", "event_type": "UserSessionsRevoked", "aggregate_id": "usr_ps",
		"payload": map[string]any{"user_id": "usr_ps", "token_version": 2},
	})
	env, _ := json.Marshal(map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString(evtRaw)}})
	reqPS := httptest.NewRequest(http.MethodPost, "/internal/v1/events/pubsub", bytes.NewReader(env))
	recPS := httptest.NewRecorder()
	gw.ServeHTTP(recPS, reqPS)
	if recPS.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d body=%s", recPS.Code, recPS.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/sales", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after pubsub revocation sync, got %d", rec.Code)
	}
}

func TestGateway_SelfServeOnboardClient(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)
	secret := []byte("hmac-internal-secret-32chars-min")

	iamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/register":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"user_id": "usr_new"})
		case "/api/v1/iam/members":
			if !auth.VerifySignedSecurityHeaders(r.Header, secret, time.Now().UTC()) {
				t.Fatalf("expected signed internal headers on member link")
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"role_name": "TENANT_ADMIN"})
		case "/api/v1/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "tok_new",
				"refresh_token": "ref_new",
				"active_workspace": map[string]any{
					"tenant_id":   "ten_new",
					"tenant_code": "gupta-mart-01",
					"user_id":     "usr_new",
					"role_name":   "TENANT_ADMIN",
					"branch_ids":  []string{"*"},
				},
			})
		}
	}))
	defer iamMock.Close()

	tenMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !auth.VerifySignedSecurityHeaders(r.Header, secret, time.Now().UTC()) || r.Header.Get(auth.HeaderPlatformRole) != "SOFTWARE_MANAGER" {
			t.Fatalf("expected signed SOFTWARE_MANAGER headers on tenant create")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tenant_id":    "ten_new",
			"tenant_code":  "gupta-mart-01",
			"company_name": "Gupta Mart",
		})
	}))
	defer tenMock.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		TenantURL: tenMock.URL, IAMURL: iamMock.URL, InventoryURL: tenMock.URL,
		SalesURL: tenMock.URL, KhatabookURL: tenMock.URL, ReportingURL: tenMock.URL, AuditURL: tenMock.URL,
		InternalSecret: secret,
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/onboard", bytes.NewBufferString(`{"email":"new@gupta.in","phone":"9811100001","password":"StrongPass#1","company_name":"Gupta Mart","state_code":"27"}`))
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on onboard, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("gupta-mart-01")) || !bytes.Contains(rec.Body.Bytes(), []byte("tok_new")) {
		t.Fatalf("unexpected onboard response: %s", rec.Body.String())
	}
}

func TestGateway_PropagatesRequestedBranchHeaderSigned(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)
	secret := []byte("internal-hmac-secret-32bytes-min")

	var gotBranch string
	invInner := auth.InternalContextMiddlewareWithSigning(tm, secret, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBranch = r.Header.Get(auth.HeaderBranchID)
		if !auth.VerifySignedSecurityHeaders(r.Header, secret, time.Now().UTC()) {
			t.Fatalf("expected valid signed internal headers")
		}
		w.WriteHeader(http.StatusOK)
	}))
	invSrv := httptest.NewServer(invInner)
	defer invSrv.Close()

	dummy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer dummy.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		TenantURL: dummy.URL, IAMURL: dummy.URL, InventoryURL: invSrv.URL,
		SalesURL: dummy.URL, KhatabookURL: dummy.URL, ReportingURL: dummy.URL, AuditURL: dummy.URL,
		InternalSecret: secret,
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	tok, _ := tm.Sign(auth.Claims{
		Subject:     "usr_1",
		TenantID:    "ten_01",
		BranchID:    "default",
		BranchIDs:   []string{"*"},
		RoleName:    "TENANT_ADMIN",
		Permissions: []string{"inventory:item:read"},
		IssuedAt:    time.Now().Unix(),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/inventory/items", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Branch-ID", "br_koramangala")
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotBranch != "br_koramangala" {
		t.Fatalf("expected 200 and branch br_koramangala, got code=%d branch=%q", rec.Code, gotBranch)
	}
}

func TestGateway_SelfRegisterWithTenantCreatesPendingMembership(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)
	secret := []byte("hmac-internal-secret-32chars-min")

	var gotMemberStatus string
	iamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/register":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"user_id": "usr_reg_1"})
		case "/api/v1/iam/members":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotMemberStatus, _ = body["status"].(string)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"user_id": "usr_reg_1", "status": gotMemberStatus})
		}
	}))
	defer iamMock.Close()

	tenMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/internal/v1/tenants/resolve" && r.URL.Query().Get("code") == "gupta-mart-01" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tenant_id":    "ten_01",
				"tenant_code":  "gupta-mart-01",
				"company_name": "Gupta Mart",
			})
			return
		}
		http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
	}))
	defer tenMock.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		TenantURL: tenMock.URL, IAMURL: iamMock.URL, InventoryURL: tenMock.URL,
		SalesURL: tenMock.URL, KhatabookURL: tenMock.URL, ReportingURL: tenMock.URL, AuditURL: tenMock.URL,
		InternalSecret: secret,
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(`{"email":"cashier@gupta.in","phone":"9988776655","password":"StrongPass#1","tenant_code":"gupta-mart-01"}`))
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || gotMemberStatus != "PENDING" {
		t.Fatalf("expected 201 + PENDING membership, got code=%d status=%q body=%s", rec.Code, gotMemberStatus, rec.Body.String())
	}

	// Setup-workspace endpoint validates short-lived setup token and allows join request
	setupTok, _ := tm.Sign(auth.Claims{
		Subject:   "usr_reg_1",
		TenantID:  "setup",
		RoleName:  "PENDING_SETUP",
		IssuedAt:  time.Now().Unix(),
		ExpiresAt: time.Now().Add(5 * time.Minute).Unix(),
	})
	setupReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup-workspace", bytes.NewBufferString(`{"action":"join","tenant_code":"gupta-mart-01"}`))
	setupReq.Header.Set("Authorization", "Bearer "+setupTok)
	setupRec := httptest.NewRecorder()
	gw.ServeHTTP(setupRec, setupReq)
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on setup-workspace join, got %d body=%s", setupRec.Code, setupRec.Body.String())
	}
}

func TestGateway_MarketplaceShopItemsStripsWACCost(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)
	secret := []byte("hmac-internal-secret-32chars-min")

	tenMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tenant_id": "ten_01", "tenant_code": "kirana-01", "company_name": "Kirana 01", "status": "ACTIVE",
		})
	}))
	defer tenMock.Close()

	invMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{{
				"item_id": "itm_1", "sku": "RICE", "name": "Basmati Rice", "uom": "kg",
				"selling_price_paise": 10000, "wac_cost_paise": 6500, "current_stock_milli": 50000,
			}},
		})
	}))
	defer invMock.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		TenantURL: tenMock.URL, IAMURL: tenMock.URL, InventoryURL: invMock.URL,
		SalesURL: tenMock.URL, KhatabookURL: tenMock.URL, ReportingURL: tenMock.URL, AuditURL: tenMock.URL,
		InternalSecret: secret,
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/marketplace/shops/kirana-01/items", nil)
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("wac_cost_paise")) || !bytes.Contains(rec.Body.Bytes(), []byte("Basmati Rice")) {
		t.Fatalf("expected wholesale wac_cost_paise stripped from public catalog, got %s", rec.Body.String())
	}
}
