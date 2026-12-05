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
