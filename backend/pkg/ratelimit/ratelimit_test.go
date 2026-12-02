package ratelimit_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/ratelimit"
	"github.com/khata-erp/backend/pkg/tenant"
)

func TestLimiter_IPAndTenantOfflineBurst(t *testing.T) {
	cfg := ratelimit.DefaultConfig(cache.NewMemoryStore())
	cfg.AuthIPPolicy = ratelimit.Policy{Name: "auth_ip", Limit: 2, Window: time.Minute}
	cfg.TenantPolicy = ratelimit.Policy{Name: "tenant_api", Limit: 1, Window: time.Minute}
	cfg.OfflineSyncBurst = ratelimit.Policy{Name: "offline_sync", Limit: 3, Window: time.Minute}
	lim := ratelimit.NewLimiter(cfg)

	ipHandler := lim.MiddlewareByIP(cfg.AuthIPPolicy, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Spoofed first IP + trusted LB IP: trustProxyHops=1 picks 203.0.113.9
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.Header.Set("X-Forwarded-For", "1.1.1.1, 203.0.113.9")
		rec := httptest.NewRecorder()
		ipHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("req %d expected 200, got %d", i, rec.Code)
		}
	}
	// 3rd request from same real IP (even with spoofed prefix) -> 429
	reqBlocked := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	reqBlocked.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.9")
	recBlocked := httptest.NewRecorder()
	ipHandler.ServeHTTP(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusTooManyRequests || recBlocked.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d", recBlocked.Code)
	}

	// Tenant API limit=1, while OfflineSyncBurst=3 allows offline sync flush
	tenHandler := lim.MiddlewareByTenant(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	ctx := tenant.WithContext(t.Context(), tenant.SecurityContext{TenantID: "ten_1"})
	for i := 0; i < 2; i++ {
		rOff := httptest.NewRequest(http.MethodPost, "/api/v1/sales", nil).WithContext(ctx)
		rOff.Header.Set("X-Offline-Origin", "true")
		wOff := httptest.NewRecorder()
		tenHandler.ServeHTTP(wOff, rOff)
		if wOff.Code != http.StatusOK {
			t.Fatalf("offline sync %d should be allowed by burst bucket, got %d", i, wOff.Code)
		}
	}
}
