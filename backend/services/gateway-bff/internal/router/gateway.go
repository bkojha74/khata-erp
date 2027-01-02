package router

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/payment"
	"github.com/khata-erp/backend/pkg/ratelimit"
	"github.com/khata-erp/backend/pkg/storage"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
)

type RevocationMutator interface {
	SuspendTenant(ctx context.Context, tenantID string, suspended bool) error
	RevokeUserTokens(ctx context.Context, userID string, minVersion int64) error
}

type Config struct {
	Env               string
	TenantURL         string
	IAMURL            string
	InventoryURL      string
	SalesURL          string
	KhatabookURL      string
	ReportingURL      string
	AuditURL          string
	OTPChannel        string
	AllowedOrigins    string
	MaxBodyBytes      int64
	InternalSecret    []byte
	PubSubVerifyToken string
	Limiter           *ratelimit.Limiter
	CacheStore        cache.Store
	MediaStore        storage.MediaStore
	Payment           payment.Provider
}

func NewGatewayHandler(cfg Config, tm *auth.TokenManager, rev auth.RevocationChecker, idemStore idempotency.Store) (http.Handler, error) {
	if cfg.CacheStore == nil {
		cfg.CacheStore = cache.NewMemoryStore()
	}
	if cfg.Limiter == nil {
		cfg.Limiter = ratelimit.NewLimiter(ratelimit.DefaultConfig(cfg.CacheStore))
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = httpx.DefaultMaxBodyBytes
	}
	if cfg.MediaStore == nil {
		cfg.MediaStore = storage.NewMediaStoreFromEnv()
	}
	if cfg.Payment == nil {
		cfg.Payment = payment.NewNoneProvider()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"gateway-bff"}`))
	})
	telemetry.RegisterProbeRoutes(mux, "gateway-bff", func(ctx context.Context) error {
		if cfg.CacheStore != nil {
			return cfg.CacheStore.Ping(ctx)
		}
		return nil
	})

	mux.HandleFunc("POST /internal/v1/events/pubsub", func(w http.ResponseWriter, r *http.Request) {
		verifyTok := cfg.PubSubVerifyToken
		if verifyTok == "" {
			verifyTok = os.Getenv("PUBSUB_VERIFICATION_TOKEN")
		}
		if !auth.AuthorizePubSubPush(r, cfg.InternalSecret, verifyTok) {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"invalid or missing pubsub push credentials"}`, http.StatusUnauthorized)
			return
		}
		evt, err := outbox.DecodePubSubPush(r.Body)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		mut, ok := rev.(RevocationMutator)
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch {
		case evt.EventType == "TENANT_STATUS_CHANGED" || evt.Topic == "tenant.lifecycle":
			var p struct {
				TenantID string `json:"tenant_id"`
				Status   string `json:"status"`
			}
			_ = json.Unmarshal(evt.Payload, &p)
			tid := p.TenantID
			if tid == "" {
				tid = evt.TenantID
			}
			if tid == "" {
				tid = evt.AggregateID
			}
			if tid != "" && p.Status != "" {
				blocked := p.Status == "SUSPENDED" || p.Status == "ARCHIVED"
				if err := mut.SuspendTenant(r.Context(), tid, blocked); err != nil {
					http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
					return
				}
			}
		case evt.EventType == "UserSessionsRevoked" || evt.Topic == "iam.session.revoked":
			var p struct {
				UserID       string `json:"user_id"`
				TokenVersion int64  `json:"token_version"`
			}
			_ = json.Unmarshal(evt.Payload, &p)
			uid := p.UserID
			if uid == "" {
				uid = evt.AggregateID
			}
			if uid != "" && p.TokenVersion > 0 {
				if err := mut.RevokeUserTokens(r.Context(), uid, p.TokenVersion); err != nil {
					http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
					return
				}
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})

	proxyTo := func(rawURL string) (http.Handler, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return nil, err
		}
		rp := &httputil.ReverseProxy{
			Transport: httpx.NewCloudRunTransport(nil),
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(u)
				pr.SetXForwarded()
				if sc, err := tenant.FromContext(pr.In.Context()); err == nil {
					auth.InjectSignedSecurityHeaders(pr.Out.Header, sc, cfg.InternalSecret)
				}
				if tc, ok := telemetry.TraceFromContext(pr.In.Context()); ok && tc.TraceID != "" {
					pr.Out.Header.Set(telemetry.TraceparentHeader, fmt.Sprintf("00-%s-%s-01", tc.TraceID, tc.SpanID))
				}
			},
			ModifyResponse: func(resp *http.Response) error {
				// Prevent duplicate security headers when downstream services also wrap httpx.SecurityHeadersMiddleware.
				for _, hdr := range []string{
					"X-Content-Type-Options",
					"X-Frame-Options",
					"Referrer-Policy",
					"Strict-Transport-Security",
					"Cache-Control",
					"Content-Security-Policy",
				} {
					resp.Header.Del(hdr)
				}
				return nil
			},
		}
		return rp, nil
	}

	tenProxy, err := proxyTo(cfg.TenantURL)
	if err != nil {
		return nil, err
	}
	iamProxy, err := proxyTo(cfg.IAMURL)
	if err != nil {
		return nil, err
	}
	invProxy, err := proxyTo(cfg.InventoryURL)
	if err != nil {
		return nil, err
	}
	salProxy, err := proxyTo(cfg.SalesURL)
	if err != nil {
		return nil, err
	}
	khaProxy, err := proxyTo(cfg.KhatabookURL)
	if err != nil {
		return nil, err
	}
	rptProxy, err := proxyTo(cfg.ReportingURL)
	if err != nil {
		return nil, err
	}
	audProxy, err := proxyTo(cfg.AuditURL)
	if err != nil {
		return nil, err
	}

	authLimit := func(h http.Handler) http.Handler {
		return cfg.Limiter.MiddlewareByIP(ratelimit.DefaultConfig(nil).AuthIPPolicy, h)
	}
	if cfg.Limiter != nil {
		// Use configured AuthIPPolicy via dedicated helper
		authLimit = func(h http.Handler) http.Handler {
			return cfg.Limiter.MiddlewareAuthIP(h)
		}
	}

	requireStaff := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if sc, err := tenant.FromContext(r.Context()); err == nil {
				if strings.EqualFold(sc.RoleName, "CUSTOMER") || strings.EqualFold(sc.TenantID, "marketplace") {
					httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", "customer accounts cannot access ERP tenant endpoints")
					return
				}
			}
			h.ServeHTTP(w, r)
		})
	}
	protect := func(h http.Handler) http.Handler {
		return tm.MiddlewareWithRevocation(rev, requireStaff(cfg.Limiter.MiddlewareByTenant(h)))
	}
	protectIdem := func(h http.Handler) http.Handler {
		return tm.MiddlewareWithRevocation(rev, requireStaff(cfg.Limiter.MiddlewareByTenant(idempotency.Middleware(idemStore, h))))
	}

	// Public auth & tenant resolution endpoints (strict IP rate-limited against brute-force / credential stuffing)
	mux.Handle("POST /api/v1/auth/register", authLimit(handleRegisterUser(cfg)))
	mux.Handle("POST /api/v1/auth/setup-workspace", authLimit(handleSetupWorkspace(cfg, tm)))
	mux.Handle("POST /api/v1/auth/onboard", authLimit(handleOnboardClient(cfg)))
	mux.Handle("POST /api/v1/auth/onboard-media", authLimit(handleMediaUpload(cfg, false)))
	mux.Handle("POST /api/v1/auth/login", authLimit(iamProxy))
	mux.Handle("POST /api/v1/auth/refresh", authLimit(iamProxy))
	mux.Handle("POST /api/v1/auth/logout", tm.MiddlewareWithRevocation(rev, iamProxy))
	mux.Handle("GET /api/v1/media/{key...}", handleMediaServe(cfg))
	mux.Handle("GET /api/v1/tenants/resolve", authLimit(handlePublicTenantResolve(cfg)))

	// Protected IAM, Media & Tenant endpoints
	mux.Handle("POST /api/v1/media/upload", protect(handleMediaUpload(cfg, true)))
	mux.Handle("/api/v1/auth/switch-workspace", protect(iamProxy))
	mux.Handle("/api/v1/auth/mfa/", protect(iamProxy))
	mux.Handle("/api/v1/iam/", protect(iamProxy))
	mux.Handle("/api/v1/tenant/", protect(tenProxy))
	mux.Handle("/api/v1/platform/tenants", protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/internal/v1/tenants"
		r.URL.RawPath = ""
		tenProxy.ServeHTTP(w, r)
	})))
	mux.Handle("/api/v1/platform/tenants/", protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/internal/v1/tenants/" + r.URL.Path[len("/api/v1/platform/tenants/"):]
		r.URL.RawPath = ""
		tenProxy.ServeHTTP(w, r)
	})))
	mux.Handle("/api/v1/platform/config", protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/internal/v1/platform/config"
		r.URL.RawPath = ""
		tenProxy.ServeHTTP(w, r)
	})))

	// Inventory, Suppliers & Purchases
	mux.Handle("/api/v1/inventory/", protect(invProxy))
	mux.Handle("/api/v1/suppliers", protect(invProxy))
	mux.Handle("/api/v1/suppliers/", protect(invProxy))
	mux.Handle("/api/v1/purchases", protectIdem(invProxy))

	// Public storefront discovery & customer order routes
	mux.Handle("GET /api/v1/marketplace/shops", authLimit(handleMarketplaceShops(cfg)))
	mux.Handle("GET /api/v1/marketplace/shops/{tenantCode}/items", authLimit(handleMarketplaceShopItems(cfg)))
	mux.Handle("GET /api/v1/marketplace/payment-config", authLimit(handleMarketplacePaymentConfig(cfg)))
	mux.Handle("GET /api/v1/marketplace/phone-status", authLimit(handleMarketplacePhoneStatus(cfg, tm, rev)))
	mux.Handle("POST /api/v1/marketplace/phone-otp/send", authLimit(handleMarketplaceSendPhoneOTP(cfg, tm, rev)))
	mux.Handle("POST /api/v1/marketplace/phone-otp/verify", authLimit(handleMarketplaceVerifyPhoneOTP(cfg, tm, rev)))
	mux.Handle("POST /api/v1/marketplace/orders", authLimit(handleMarketplacePlaceOrder(cfg, tm, rev)))
	mux.Handle("POST /api/v1/marketplace/payments/verify", authLimit(handleMarketplaceVerifyPayment(cfg, tm, rev)))
	mux.Handle("POST /api/v1/marketplace/payments/failure", authLimit(handleMarketplaceReportPaymentFailure(cfg, tm, rev)))
	mux.Handle("POST /api/v1/marketplace/orders/{orderID}/retry-payment", authLimit(handleMarketplaceRetryPayment(cfg, tm, rev)))
	mux.Handle("GET /api/v1/marketplace/orders", authLimit(handleMarketplaceMyOrders(cfg, tm, rev)))
	mux.Handle("POST /api/v1/webhooks/payments/{provider}", handlePaymentWebhook(cfg))

	// Sales, Returns, Shifts & Offline Conflicts
	mux.Handle("/api/v1/sales", protectIdem(salProxy))
	mux.Handle("/api/v1/sales/", protect(salProxy))
	mux.Handle("/api/v1/orders", protect(salProxy))
	mux.Handle("/api/v1/orders/", protect(salProxy))

	// Khatabook Ledgers
	mux.Handle("/api/v1/khatabook/entries", protectIdem(khaProxy))
	mux.Handle("/api/v1/khatabook/", protect(khaProxy))

	// Reporting & Expenses
	mux.Handle("/api/v1/expenses", protectIdem(rptProxy))
	mux.Handle("/api/v1/reports/", protect(rptProxy))

	// Audit & Notifications
	mux.Handle("/api/v1/audit/", protect(audProxy))
	mux.Handle("/api/v1/notifications", protect(audProxy))
	mux.Handle("/api/v1/notifications/", protect(audProxy))

	// Edge defense stack: Security Headers -> CORS -> Body Limit -> Trace -> Global IP Flood Limiter
	handler := cfg.Limiter.MiddlewarePublicIP(mux)
	handler = telemetry.MetricsMiddleware("gateway-bff", handler)
	handler = telemetry.TraceMiddleware(handler)
	mediaLimit := storage.MaxMediaUploadBytes + (128 << 10)
	handler = httpx.BodyLimitWithOverrides(cfg.MaxBodyBytes, map[string]int64{
		"/api/v1/media/upload":       mediaLimit,
		"/api/v1/auth/onboard-media": mediaLimit,
	}, handler)
	handler = httpx.TrustedCORSMiddlewareWithEnv(cfg.Env, cfg.AllowedOrigins, handler)
	handler = httpx.SecurityHeadersMiddleware(handler)
	return handler, nil
}

// handlePublicTenantResolve returns only non-sensitive branding & discovery fields on the public resolve endpoint.
func handlePublicTenantResolve(cfg Config) http.HandlerFunc {
	client := httpx.NewCloudRunClient(6 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		tenBase := strings.TrimRight(cfg.TenantURL, "/")
		qs := url.Values{}
		if code := strings.TrimSpace(r.URL.Query().Get("code")); code != "" {
			qs.Set("code", code)
		}
		if dom := strings.TrimSpace(r.URL.Query().Get("domain")); dom != "" {
			qs.Set("domain", dom)
		}
		target := tenBase + "/internal/v1/tenants/resolve?" + qs.Encode()
		code, body, err := callServiceJSON(r.Context(), client, http.MethodGet, target, nil, nil, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, body, err)
			return
		}
		var full map[string]any
		if uErr := json.Unmarshal(body, &full); uErr != nil {
			httpx.WriteJSONError(w, http.StatusBadGateway, "BAD_GATEWAY", "invalid tenant response")
			return
		}
		sanitized := map[string]any{
			"tenant_id":    full["tenant_id"],
			"tenant_code":  full["tenant_code"],
			"company_name": full["company_name"],
			"legal_name":   full["legal_name"],
			"status":       full["status"],
			"postal_code":  full["postal_code"],
			"city":         full["city"],
			"state_code":   full["state_code"],
			"branding":     full["branding"],
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(sanitized)
	}
}
