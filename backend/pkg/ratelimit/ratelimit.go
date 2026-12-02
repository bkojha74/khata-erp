package ratelimit

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/tenant"
)

// Policy defines a rate-limit window and request cap.
type Policy struct {
	Name   string
	Limit  int64
	Window time.Duration
}

// Config configures multi-layer rate limiting for external attacks, credential stuffing, and multi-tenant noisy neighbors.
type Config struct {
	Store            cache.Store
	TrustProxyHops   int // Number of trusted reverse proxies (e.g., 1 for GCP Cloud LB -> Cloud Run)
	PublicIPPolicy   Policy
	AuthIPPolicy     Policy
	TenantPolicy     Policy
	OfflineSyncBurst Policy
	FailOpenOnCache  bool // If Redis is temporarily unreachable, fail open to preserve POS checkout availability
}

func DefaultConfig(store cache.Store) Config {
	return Config{
		Store:            store,
		TrustProxyHops:   1,
		PublicIPPolicy:   Policy{Name: "pub_ip", Limit: 120, Window: time.Minute},
		AuthIPPolicy:     Policy{Name: "auth_ip", Limit: 20, Window: time.Minute},
		TenantPolicy:     Policy{Name: "tenant_api", Limit: 600, Window: time.Minute},
		OfflineSyncBurst: Policy{Name: "offline_sync", Limit: 1500, Window: time.Minute},
		FailOpenOnCache:  true,
	}
}

type Limiter struct {
	cfg Config
}

func NewLimiter(cfg Config) *Limiter {
	if cfg.Store == nil {
		cfg.Store = cache.NewMemoryStore()
	}
	return &Limiter{cfg: cfg}
}

type Decision struct {
	Allowed   bool
	Limit     int64
	Remaining int64
	ResetUnix int64
	RetrySec  int64
}

func (l *Limiter) Check(ctx context.Context, policy Policy, key string) Decision {
	if policy.Limit <= 0 || policy.Window <= 0 {
		return Decision{Allowed: true}
	}
	bucketKey := fmt.Sprintf("rl:%s:%s:%d", policy.Name, key, time.Now().UTC().Unix()/int64(policy.Window.Seconds()))
	count, resetAt, err := l.cfg.Store.IncrWithTTL(ctx, bucketKey, policy.Window)
	if err != nil {
		if l.cfg.FailOpenOnCache {
			return Decision{Allowed: true, Limit: policy.Limit, Remaining: policy.Limit}
		}
		return Decision{Allowed: false, Limit: policy.Limit, RetrySec: 5}
	}
	rem := policy.Limit - count
	if rem < 0 {
		rem = 0
	}
	retry := int64(time.Until(resetAt).Seconds()) + 1
	if retry < 1 {
		retry = 1
	}
	return Decision{
		Allowed:   count <= policy.Limit,
		Limit:     policy.Limit,
		Remaining: rem,
		ResetUnix: resetAt.Unix(),
		RetrySec:  retry,
	}
}

// MiddlewareAuthIP enforces the configured AuthIPPolicy on login/register/resolve routes.
func (l *Limiter) MiddlewareAuthIP(next http.Handler) http.Handler {
	return l.MiddlewareByIP(l.cfg.AuthIPPolicy, next)
}

// MiddlewarePublicIP enforces the configured PublicIPPolicy across the edge gateway.
func (l *Limiter) MiddlewarePublicIP(next http.Handler) http.Handler {
	return l.MiddlewareByIP(l.cfg.PublicIPPolicy, next)
}

// MiddlewareByIP enforces pre-auth IP rate limiting (protects public & auth routes before JWT parsing).
func (l *Limiter) MiddlewareByIP(policy Policy, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		ip := ClientIP(r, l.cfg.TrustProxyHops)
		d := l.Check(r.Context(), policy, ip)
		writeRateHeaders(w, d)
		if !d.Allowed {
			rejectTooMany(w, d)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// MiddlewareByTenant enforces post-auth tenant isolation quotas (with dedicated burst for offline mobile sync).
func (l *Limiter) MiddlewareByTenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, err := tenant.FromContext(r.Context())
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		policy := l.cfg.TenantPolicy
		if idempotency.IsOfflineOrigin(r) {
			policy = l.cfg.OfflineSyncBurst
		}
		d := l.Check(r.Context(), policy, sc.TenantID)
		writeRateHeaders(w, d)
		if !d.Allowed {
			rejectTooMany(w, d)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeRateHeaders(w http.ResponseWriter, d Decision) {
	if d.Limit <= 0 {
		return
	}
	w.Header().Set("X-RateLimit-Limit", strconv.FormatInt(d.Limit, 10))
	w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(d.Remaining, 10))
	if d.ResetUnix > 0 {
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(d.ResetUnix, 10))
	}
}

func rejectTooMany(w http.ResponseWriter, d Decision) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", strconv.FormatInt(d.RetrySec, 10))
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"code":"RATE_LIMIT_EXCEEDED","message":"too many requests, please retry later"}`))
}

// ClientIP extracts the real client IP safely from X-Forwarded-For using trusted proxy hop count.
func ClientIP(r *http.Request, trustProxyHops int) string {
	if trustProxyHops > 0 {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			idx := len(parts) - trustProxyHops
			if idx < 0 {
				idx = 0
			}
			if ip := strings.TrimSpace(parts[idx]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
