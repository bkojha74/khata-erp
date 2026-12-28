package router_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/payment"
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

func TestMarketplace_PhoneOTPVerificationRequiredOnFirstPurchase(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-signing-key-32bytes-minimum"))
	secret := []byte("internal-hmac-secret-32chars-ok!")
	rev := auth.NewMemoryRevocationChecker()
	idem := idempotency.NewMemoryStore()

	verifiedPhones := make(map[string]bool)
	smsSentCount := 0

	iamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/phone-status") {
			p := r.URL.Query().Get("phone")
			list := make([]string, 0, len(verifiedPhones))
			for vp := range verifiedPhones {
				list = append(list, vp)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"verified":        verifiedPhones[p],
				"verified_phones": list,
			})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/verify-phone") {
			var body struct {
				Phone string `json:"phone"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			verifiedPhones[body.Phone] = true
			list := make([]string, 0, len(verifiedPhones))
			for vp := range verifiedPhones {
				list = append(list, vp)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"verified":        true,
				"verified_phones": list,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer iamMock.Close()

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

	salMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"order_id": "ord_1", "order_number": "ORD-001"})
	}))
	defer salMock.Close()

	audMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/v1/notifications/send" {
			smsSentCount++
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "DISPATCHED"})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer audMock.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		Env:            "development",
		TenantURL:      tenMock.URL,
		IAMURL:         iamMock.URL,
		InventoryURL:   invMock.URL,
		SalesURL:       salMock.URL,
		KhatabookURL:   tenMock.URL,
		ReportingURL:   tenMock.URL,
		AuditURL:       audMock.URL,
		InternalSecret: secret,
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	custTok, err := tm.Sign(auth.Claims{
		Subject:     "usr_cust1",
		TenantID:    "marketplace",
		TenantCode:  "marketplace",
		RoleName:    "CUSTOMER",
		Permissions: []string{"customer:shop"},
		IssuedAt:    time.Now().Unix(),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	orderPayload := map[string]any{
		"tenant_code":      "kirana-01",
		"customer_name":    "Raj",
		"customer_phone":   "9876543210",
		"delivery_address": "12 MG Road",
		"fulfillment_type": "DELIVERY",
		"payment_method":   "PAY_ON_DELIVERY",
		"items":            []map[string]any{{"item_id": "itm_1", "qty_milli": 1000}},
	}
	doOrder := func(payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/orders", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+custTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		gw.ServeHTTP(rec, req)
		return rec
	}

	// 1. First purchase with unverified phone must be blocked with 403 PHONE_VERIFICATION_REQUIRED.
	rec1 := doOrder(orderPayload)
	if rec1.Code != http.StatusForbidden || !strings.Contains(rec1.Body.String(), "PHONE_VERIFICATION_REQUIRED") {
		t.Fatalf("expected 403 PHONE_VERIFICATION_REQUIRED, got %d body=%s", rec1.Code, rec1.Body.String())
	}

	// 2. Request OTP (receives dev_otp in non-production & dispatches SMS via audit-service).
	sendBody, _ := json.Marshal(map[string]string{"phone": "9876543210"})
	sendReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/phone-otp/send", bytes.NewReader(sendBody))
	sendReq.Header.Set("Authorization", "Bearer "+custTok)
	sendRec := httptest.NewRecorder()
	gw.ServeHTTP(sendRec, sendReq)
	if sendRec.Code != http.StatusOK || smsSentCount != 1 {
		t.Fatalf("expected OTP send 200 & smsSentCount=1, got code=%d sms=%d body=%s", sendRec.Code, smsSentCount, sendRec.Body.String())
	}
	var sentResp struct {
		Sent   bool   `json:"sent"`
		DevOTP string `json:"dev_otp"`
	}
	_ = json.Unmarshal(sendRec.Body.Bytes(), &sentResp)
	if !sentResp.Sent || len(sentResp.DevOTP) != 6 {
		t.Fatalf("expected 6-digit dev_otp in development, got %+v", sentResp)
	}

	// 3. Wrong OTP fails with 401.
	badBody, _ := json.Marshal(map[string]string{"phone": "9876543210", "otp": "000000"})
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/phone-otp/verify", bytes.NewReader(badBody))
	badReq.Header.Set("Authorization", "Bearer "+custTok)
	badRec := httptest.NewRecorder()
	gw.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong OTP, got %d body=%s", badRec.Code, badRec.Body.String())
	}

	// 4. Correct OTP marks phone verified via IAM.
	verBody, _ := json.Marshal(map[string]string{"phone": "9876543210", "otp": sentResp.DevOTP})
	verReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/phone-otp/verify", bytes.NewReader(verBody))
	verReq.Header.Set("Authorization", "Bearer "+custTok)
	verRec := httptest.NewRecorder()
	gw.ServeHTTP(verRec, verReq)
	if verRec.Code != http.StatusOK || !verifiedPhones["9876543210"] {
		t.Fatalf("expected OTP verify 200, got %d body=%s", verRec.Code, verRec.Body.String())
	}

	// 5. Repeat order with verified phone succeeds (201 Created) without OTP again.
	rec2 := doOrder(orderPayload)
	if rec2.Code != http.StatusCreated {
		t.Fatalf("expected verified phone order to succeed (201), got %d body=%s", rec2.Code, rec2.Body.String())
	}

	// 6. Changing to a brand-new unverified phone requires OTP verification again.
	orderPayload["customer_phone"] = "9123456789"
	rec3 := doOrder(orderPayload)
	if rec3.Code != http.StatusForbidden || !strings.Contains(rec3.Body.String(), "PHONE_VERIFICATION_REQUIRED") {
		t.Fatalf("expected new unverified phone to require OTP (403), got %d body=%s", rec3.Code, rec3.Body.String())
	}

	// 7. Production mode must never expose dev_otp in JSON response.
	prodGw, _ := router.NewGatewayHandler(router.Config{
		Env: "production", TenantURL: tenMock.URL, IAMURL: iamMock.URL, InventoryURL: invMock.URL,
		SalesURL: salMock.URL, KhatabookURL: tenMock.URL, ReportingURL: tenMock.URL, AuditURL: audMock.URL,
		InternalSecret: secret,
	}, tm, rev, idem)
	prodSendBody, _ := json.Marshal(map[string]string{"phone": "9123456789"})
	prodReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/phone-otp/send", bytes.NewReader(prodSendBody))
	prodReq.Header.Set("Authorization", "Bearer "+custTok)
	prodRec := httptest.NewRecorder()
	prodGw.ServeHTTP(prodRec, prodReq)
	if prodRec.Code != http.StatusOK || strings.Contains(prodRec.Body.String(), "dev_otp") {
		t.Fatalf("production mode must not expose dev_otp, got %d body=%s", prodRec.Code, prodRec.Body.String())
	}
}

func TestMarketplace_ConfigurablePaymentRazorpayAndCashfree(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-signing-key-32bytes-minimum"))
	secret := []byte("internal-hmac-secret-32chars-ok!")
	rev := auth.NewMemoryRevocationChecker()
	idem := idempotency.NewMemoryStore()

	tenMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"tenant_id": "ten_01", "tenant_code": "kirana-01", "company_name": "Kirana 01", "status": "ACTIVE"})
	}))
	defer tenMock.Close()

	invMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{{
				"item_id": "itm_1", "sku": "RICE", "name": "Basmati Rice", "uom": "kg",
				"selling_price_paise": 10000, "current_stock_milli": 50000,
			}},
		})
	}))
	defer invMock.Close()

	iamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"verified": true, "verified_phones": []string{"9876543210"}})
	}))
	defer iamMock.Close()

	var storedPaymentStatus, storedGatewayOrderID, storedPaymentRef string
	salMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/internal/v1/orders" {
			storedPaymentStatus = "PENDING_ONLINE"
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id": "ord_pay1", "order_number": "ORD-PAY1",
				"customer_user_id": "usr_cust1", "estimated_total_paise": 10000,
				"payment_status": storedPaymentStatus,
			})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/internal/v1/orders/ord_pay1" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id": "ord_pay1", "order_number": "ORD-PAY1",
				"customer_user_id": "usr_cust1", "estimated_total_paise": 10000,
				"gateway_order_id": storedGatewayOrderID, "payment_status": storedPaymentStatus,
			})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/internal/v1/orders/ord_pay1/payment" {
			var b struct {
				PaymentStatus    string `json:"payment_status"`
				GatewayOrderID   string `json:"gateway_order_id"`
				OnlinePaymentRef string `json:"online_payment_ref"`
			}
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b.PaymentStatus != "" {
				storedPaymentStatus = b.PaymentStatus
			}
			if b.GatewayOrderID != "" {
				storedGatewayOrderID = b.GatewayOrderID
			}
			if b.OnlinePaymentRef != "" {
				storedPaymentRef = b.OnlinePaymentRef
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id": "ord_pay1", "order_number": "ORD-PAY1",
				"payment_status": storedPaymentStatus, "gateway_order_id": storedGatewayOrderID,
				"online_payment_ref": storedPaymentRef,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer salMock.Close()

	mockGateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/orders" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "order_RzpTest1", "amount": 10000, "currency": "INR"})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/pg/orders" {
			_ = json.NewEncoder(w).Encode(map[string]any{"order_id": "ord_pay1", "cf_order_id": "cf_1", "payment_session_id": "sess_cf_1"})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/pg/orders/ord_pay1" {
			_ = json.NewEncoder(w).Encode(map[string]any{"order_id": "ord_pay1", "cf_order_id": "cf_1", "order_status": "PAID", "order_amount": 100.0})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockGateway.Close()

	custTok, _ := tm.Sign(auth.Claims{
		Subject: "usr_cust1", TenantID: "marketplace", TenantCode: "marketplace",
		RoleName: "CUSTOMER", Permissions: []string{"customer:shop"},
		IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})

	// Test 1: Razorpay mode via Config
	rzpProv, err := payment.NewProvider(payment.Config{
		Provider: "razorpay", RazorpayKeyID: "rzp_test_1", RazorpayKeySecret: "sec_1",
		RazorpayWebhookSecret: "wh_1", RazorpayAPIBaseURL: mockGateway.URL,
	}, nil)
	if err != nil {
		t.Fatalf("razorpay provider init: %v", err)
	}
	gwRzp, _ := router.NewGatewayHandler(router.Config{
		TenantURL: tenMock.URL, IAMURL: iamMock.URL, InventoryURL: invMock.URL,
		SalesURL: salMock.URL, KhatabookURL: tenMock.URL, ReportingURL: tenMock.URL,
		AuditURL: tenMock.URL, InternalSecret: secret, Payment: rzpProv,
	}, tm, rev, idem)

	cfgReq := httptest.NewRequest(http.MethodGet, "/api/v1/marketplace/payment-config", nil)
	cfgRec := httptest.NewRecorder()
	gwRzp.ServeHTTP(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK || !strings.Contains(cfgRec.Body.String(), `"provider":"razorpay"`) {
		t.Fatalf("expected razorpay payment-config, got %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	ordRaw, _ := json.Marshal(map[string]any{
		"tenant_code": "kirana-01", "customer_name": "Raj", "customer_phone": "9876543210",
		"delivery_address": "12 MG Road", "fulfillment_type": "DELIVERY", "payment_method": "PAY_ONLINE",
		"items": []map[string]any{{"item_id": "itm_1", "qty_milli": 1000}},
	})
	ordReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/orders", bytes.NewReader(ordRaw))
	ordReq.Header.Set("Authorization", "Bearer "+custTok)
	ordRec := httptest.NewRecorder()
	gwRzp.ServeHTTP(ordRec, ordReq)
	if ordRec.Code != http.StatusCreated || !strings.Contains(ordRec.Body.String(), `"gateway_order_id":"order_RzpTest1"`) {
		t.Fatalf("expected Razorpay session in order response, got %d %s", ordRec.Code, ordRec.Body.String())
	}

	mac := hmac.New(sha256.New, []byte("sec_1"))
	mac.Write([]byte("order_RzpTest1|pay_RzpDone"))
	verBody, _ := json.Marshal(map[string]string{
		"order_id": "ord_pay1", "gateway_order_id": "order_RzpTest1",
		"payment_id": "pay_RzpDone", "signature": hex.EncodeToString(mac.Sum(nil)),
	})
	verReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/payments/verify", bytes.NewReader(verBody))
	verReq.Header.Set("Authorization", "Bearer "+custTok)
	verRec := httptest.NewRecorder()
	gwRzp.ServeHTTP(verRec, verReq)
	if verRec.Code != http.StatusOK || storedPaymentStatus != "PAID_ONLINE" || storedPaymentRef != "pay_RzpDone" {
		t.Fatalf("Razorpay verify failed: code=%d status=%s ref=%s body=%s", verRec.Code, storedPaymentStatus, storedPaymentRef, verRec.Body.String())
	}

	// Test 2: Switch to Cashfree purely via Provider Config
	storedPaymentStatus = ""
	storedGatewayOrderID = ""
	storedPaymentRef = ""
	cfProv, err := payment.NewProvider(payment.Config{
		Provider: "cashfree", CashfreeAppID: "cf_id", CashfreeSecretKey: "cf_sec",
		CashfreeWebhookSecret: "cf_wh", CashfreeEnv: "sandbox", CashfreeAPIBaseURL: mockGateway.URL,
	}, nil)
	if err != nil {
		t.Fatalf("cashfree provider init: %v", err)
	}
	gwCf, _ := router.NewGatewayHandler(router.Config{
		TenantURL: tenMock.URL, IAMURL: iamMock.URL, InventoryURL: invMock.URL,
		SalesURL: salMock.URL, KhatabookURL: tenMock.URL, ReportingURL: tenMock.URL,
		AuditURL: tenMock.URL, InternalSecret: secret, Payment: cfProv,
	}, tm, rev, idem)

	ordReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/orders", bytes.NewReader(ordRaw))
	ordReq2.Header.Set("Authorization", "Bearer "+custTok)
	ordRec2 := httptest.NewRecorder()
	gwCf.ServeHTTP(ordRec2, ordReq2)
	if ordRec2.Code != http.StatusCreated || !strings.Contains(ordRec2.Body.String(), `"payment_session_id":"sess_cf_1"`) {
		t.Fatalf("expected Cashfree payment_session_id, got %d %s", ordRec2.Code, ordRec2.Body.String())
	}

	verBody2, _ := json.Marshal(map[string]string{"order_id": "ord_pay1", "gateway_order_id": "ord_pay1"})
	verReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/payments/verify", bytes.NewReader(verBody2))
	verReq2.Header.Set("Authorization", "Bearer "+custTok)
	verRec2 := httptest.NewRecorder()
	gwCf.ServeHTTP(verRec2, verReq2)
	if verRec2.Code != http.StatusOK || storedPaymentStatus != "PAID_ONLINE" || storedPaymentRef != "cf_1" {
		t.Fatalf("Cashfree verify failed: code=%d status=%s ref=%s body=%s", verRec2.Code, storedPaymentStatus, storedPaymentRef, verRec2.Body.String())
	}
}

func TestMarketplace_PaymentFailureTracebackAndRetry(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)
	secret := []byte("internal-secret")

	storedStatus := "PENDING_ONLINE"
	storedGwID := "order_RzpFail"
	storedErrSource := ""
	storedErrReason := ""
	storedErrDesc := ""

	salMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/internal/v1/orders/ord_fail1" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id":              "ord_fail1",
				"order_number":          "ORD-FAIL1",
				"tenant_id":             "ten_shop1",
				"customer_user_id":      "usr_cust1",
				"customer_name":         "Raj",
				"customer_phone":        "9876543210",
				"estimated_total_paise": 10000,
				"payment_method":        "PAY_ONLINE",
				"payment_status":        storedStatus,
				"payment_provider":      "razorpay",
				"gateway_order_id":      storedGwID,
				"status":                "PLACED",
				"payment_attempts":      []any{},
			})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/internal/v1/orders/ord_fail1/payment" {
			var b struct {
				PaymentStatus    string `json:"payment_status"`
				GatewayOrderID   string `json:"gateway_order_id"`
				ErrorSource      string `json:"error_source"`
				ErrorReason      string `json:"error_reason"`
				ErrorDescription string `json:"error_description"`
			}
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b.PaymentStatus != "" {
				storedStatus = b.PaymentStatus
			}
			if b.GatewayOrderID != "" {
				storedGwID = b.GatewayOrderID
			}
			if b.ErrorSource != "" {
				storedErrSource = b.ErrorSource
			}
			if b.ErrorReason != "" {
				storedErrReason = b.ErrorReason
			}
			if b.ErrorDescription != "" {
				storedErrDesc = b.ErrorDescription
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id":               "ord_fail1",
				"order_number":           "ORD-FAIL1",
				"payment_status":         storedStatus,
				"gateway_order_id":       storedGwID,
				"payment_failure_source": storedErrSource,
				"payment_failure_reason": storedErrDesc,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer salMock.Close()

	mockRzp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/orders/order_RzpFail/payments":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":                "pay_fail_bank",
						"status":            "failed",
						"method":            "upi",
						"error_code":        "GATEWAY_ERROR",
						"error_reason":      "issuer_bank_down",
						"error_source":      "bank",
						"error_step":        "payment_authorization",
						"error_description": "Customer bank UPI server is down.",
					},
				},
			})
		case "/v1/orders":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "order_RzpRetry2", "amount": 10000, "currency": "INR"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockRzp.Close()

	rzpProv, err := payment.NewProvider(payment.Config{
		Provider: "razorpay", RazorpayKeyID: "rzp_test_1", RazorpayKeySecret: "sec_1",
		RazorpayWebhookSecret: "wh_1", RazorpayAPIBaseURL: mockRzp.URL,
	}, nil)
	if err != nil {
		t.Fatalf("razorpay provider init: %v", err)
	}
	gw, _ := router.NewGatewayHandler(router.Config{
		TenantURL: salMock.URL, IAMURL: salMock.URL, InventoryURL: salMock.URL,
		SalesURL: salMock.URL, KhatabookURL: salMock.URL, ReportingURL: salMock.URL,
		AuditURL: salMock.URL, InternalSecret: secret, Payment: rzpProv,
	}, tm, rev, idem)

	custTok, _ := tm.Sign(auth.Claims{
		Subject: "usr_cust1", TenantID: "marketplace", TenantCode: "marketplace",
		RoleName: "CUSTOMER", Permissions: []string{"customer:shop"},
		IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})

	// 1) Report client failure -> enriched by gateway FetchLatestFailure
	failRaw, _ := json.Marshal(map[string]string{
		"order_id": "ord_fail1", "gateway_order_id": "order_RzpFail",
		"error_source": "gateway", "error_description": "Generic popup failure",
	})
	failReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/payments/failure", bytes.NewReader(failRaw))
	failReq.Header.Set("Authorization", "Bearer "+custTok)
	failRec := httptest.NewRecorder()
	gw.ServeHTTP(failRec, failReq)
	if failRec.Code != http.StatusOK || storedStatus != "PAYMENT_FAILED" || storedErrSource != "bank" || storedErrReason != "issuer_bank_down" {
		t.Fatalf("failure report mismatch: code=%d status=%s src=%s reason=%s body=%s", failRec.Code, storedStatus, storedErrSource, storedErrReason, failRec.Body.String())
	}

	// 2) Verify payment without signature queries gateway and returns 400 + structured traceback
	verRaw, _ := json.Marshal(map[string]string{"order_id": "ord_fail1", "gateway_order_id": "order_RzpFail"})
	verReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/payments/verify", bytes.NewReader(verRaw))
	verReq.Header.Set("Authorization", "Bearer "+custTok)
	verRec := httptest.NewRecorder()
	gw.ServeHTTP(verRec, verReq)
	if verRec.Code != http.StatusBadRequest || !strings.Contains(verRec.Body.String(), `"failure_source":"bank"`) {
		t.Fatalf("expected 400 with bank failure traceback, got %d %s", verRec.Code, verRec.Body.String())
	}

	// 3) Retry payment issues fresh session and returns order back to PENDING_ONLINE
	retryReq := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/orders/ord_fail1/retry-payment", bytes.NewReader([]byte(`{}`)))
	retryReq.Header.Set("Authorization", "Bearer "+custTok)
	retryRec := httptest.NewRecorder()
	gw.ServeHTTP(retryRec, retryReq)
	if retryRec.Code != http.StatusOK || storedStatus != "PENDING_ONLINE" || storedGwID != "order_RzpRetry2" {
		t.Fatalf("retry payment failed: code=%d status=%s gw=%s body=%s", retryRec.Code, storedStatus, storedGwID, retryRec.Body.String())
	}

	// 4) Webhook payment.failed forwards gateway failure metadata
	whPayload := []byte(`{"event":"payment.failed","payload":{"payment":{"entity":{"id":"pay_wh_fail","order_id":"order_RzpRetry2","method":"upi","error_code":"BAD_REQUEST_ERROR","error_reason":"insufficient_funds","error_source":"customer","error_step":"payment_authorization","error_description":"Insufficient funds in customer UPI account","notes":{"order_id":"ord_fail1"}}}}}`)
	whMac := hmac.New(sha256.New, []byte("wh_1"))
	whMac.Write(whPayload)
	whReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments/razorpay", bytes.NewReader(whPayload))
	whReq.Header.Set("X-Razorpay-Signature", hex.EncodeToString(whMac.Sum(nil)))
	whRec := httptest.NewRecorder()
	gw.ServeHTTP(whRec, whReq)
	if whRec.Code != http.StatusOK || storedStatus != "PAYMENT_FAILED" || storedErrSource != "customer" || storedErrReason != "insufficient_funds" {
		t.Fatalf("webhook failure propagation failed: code=%d status=%s src=%s reason=%s body=%s", whRec.Code, storedStatus, storedErrSource, storedErrReason, whRec.Body.String())
	}
}

func TestGateway_BatchA_PubSubAuthCORSAndInternalSigning(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-secret"))
	memCache := cache.NewMemoryStore()
	rev := auth.NewCacheRevocationChecker(memCache, false)
	idem := idempotency.NewCacheStore(memCache, time.Hour)
	secret := []byte("internal-hmac-secret-32chars-long!")
	dummy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer dummy.Close()

	gw, err := router.NewGatewayHandler(router.Config{
		Env:               "production",
		AllowedOrigins:    "",
		InternalSecret:    secret,
		PubSubVerifyToken: "ps-verify-secret-tok",
		TenantURL:         dummy.URL,
		IAMURL:            dummy.URL,
		InventoryURL:      dummy.URL,
		SalesURL:          dummy.URL,
		KhatabookURL:      dummy.URL,
		ReportingURL:      dummy.URL,
		AuditURL:          dummy.URL,
	}, tm, rev, idem)
	if err != nil {
		t.Fatalf("gateway init: %v", err)
	}

	// 1) Unauthenticated Pub/Sub push must be rejected with 401
	evtRaw, _ := json.Marshal(map[string]any{"tenant_id": "ten_1", "topic": "iam.session.revoked", "event_type": "UserSessionsRevoked"})
	env, _ := json.Marshal(map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString(evtRaw)}})
	unauthReq := httptest.NewRequest(http.MethodPost, "/internal/v1/events/pubsub", bytes.NewReader(env))
	unauthRec := httptest.NewRecorder()
	gw.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated pubsub push, got %d", unauthRec.Code)
	}

	// 2) Valid verification token succeeds with 204
	authReq := httptest.NewRequest(http.MethodPost, "/internal/v1/events/pubsub?token=ps-verify-secret-tok", bytes.NewReader(env))
	authRec := httptest.NewRecorder()
	gw.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 with valid pubsub verification token, got %d", authRec.Code)
	}

	// 3) Production CORS with empty ALLOWED_ORIGINS must NOT emit Access-Control-Allow-Origin: *
	corsReq := httptest.NewRequest(http.MethodOptions, "/api/v1/marketplace/payment-config", nil)
	corsReq.Header.Set("Origin", "https://evil.example")
	corsRec := httptest.NewRecorder()
	gw.ServeHTTP(corsRec, corsReq)
	if got := corsRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty ACAO in production without allowlist, got %q", got)
	}

	// 4) InternalContextMiddlewareWithSigning with internalSecret MUST reject direct external Bearer JWT
	tok, _ := tm.Sign(auth.Claims{
		Subject: "usr_1", TenantID: "ten_1", RoleName: "TENANT_ADMIN", Permissions: []string{"*"},
		IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})
	inner := auth.InternalContextMiddlewareWithSigning(tm, secret, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	directReq := httptest.NewRequest(http.MethodGet, "/internal/v1/orders/ord_1", nil)
	directReq.Header.Set("Authorization", "Bearer "+tok)
	directRec := httptest.NewRecorder()
	inner.ServeHTTP(directRec, directReq)
	if directRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when bypassing internal HMAC signature with raw JWT, got %d", directRec.Code)
	}
}
