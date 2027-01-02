package main

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/payment"
	"github.com/khata-erp/backend/pkg/ratelimit"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/services/gateway-bff/internal/router"
)

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func main() {
	logger := telemetry.NewLogger("gateway-bff")
	shutdownOTel := telemetry.InitTracer(context.Background(), "gateway-bff")
	defer func() { _ = shutdownOTel(context.Background()) }()
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	tm := auth.NewTokenManager(secrets.JWTSecret)

	// Use GCP Memorystore Redis when REDIS_ADDR is configured; otherwise fall back to local MemoryStore.
	var cacheStore cache.Store
	var rev auth.RevocationChecker
	var idemStore idempotency.Store

	failOpen := secrets.Env != "production" && secrets.Env != "prod"
	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rs := cache.NewRedisStore(cache.NewRedisConfigFromEnv())
		if err := rs.Ping(context.Background()); err != nil {
			if !failOpen {
				logger.Error("redis ping failed in production; refusing to boot without distributed revocation", "addr", redisAddr, "error", err)
				os.Exit(1)
			}
			logger.Warn("redis ping failed, falling back to in-memory cache", "error", err)
			cacheStore = cache.NewMemoryStore()
			rev = auth.NewMemoryRevocationChecker()
			idemStore = idempotency.NewMemoryStore()
		} else {
			logger.Info("connected to distributed Redis cache", "addr", redisAddr)
			cacheStore = rs
			rev = auth.NewCacheRevocationChecker(rs, failOpen)
			idemStore = idempotency.NewCacheStore(rs, 0)
		}
	} else {
		tenHost := strings.ToLower(os.Getenv("TENANT_SERVICE_URL"))
		if !failOpen && (os.Getenv("REQUIRE_REDIS") == "true" || (tenHost != "" && !strings.Contains(tenHost, "127.0.0.1") && !strings.Contains(tenHost, "localhost"))) {
			logger.Error("REDIS_ADDR is required in non-local production gateway-bff deployments; refusing to boot without distributed revocation")
			os.Exit(1)
		}
		cacheStore = cache.NewMemoryStore()
		rev = auth.NewMemoryRevocationChecker()
		idemStore = idempotency.NewMemoryStore()
	}

	rlCfg := ratelimit.DefaultConfig(cacheStore)
	if hops, err := strconv.Atoi(os.Getenv("TRUST_PROXY_HOPS")); err == nil && hops >= 0 {
		rlCfg.TrustProxyHops = hops
	}

	payProvider, err := payment.NewProviderFromEnv()
	if err != nil {
		logger.Error("payment configuration error", "error", err)
		os.Exit(1)
	}

	handler, err := router.NewGatewayHandler(router.Config{
		Env:               secrets.Env,
		TenantURL:         envOr("TENANT_SERVICE_URL", "http://localhost:8081"),
		IAMURL:            envOr("IAM_SERVICE_URL", "http://localhost:8082"),
		InventoryURL:      envOr("INVENTORY_SERVICE_URL", "http://localhost:8083"),
		SalesURL:          envOr("SALES_SERVICE_URL", "http://localhost:8084"),
		KhatabookURL:      envOr("KHATABOOK_SERVICE_URL", "http://localhost:8085"),
		ReportingURL:      envOr("REPORTING_SERVICE_URL", "http://localhost:8086"),
		AuditURL:          envOr("AUDIT_SERVICE_URL", "http://localhost:8087"),
		OTPChannel:        envOr("OTP_DELIVERY_CHANNEL", "SMS"),
		AllowedOrigins:    os.Getenv("ALLOWED_ORIGINS"),
		InternalSecret:    secrets.InternalAuthSecret,
		PubSubVerifyToken: os.Getenv("PUBSUB_VERIFICATION_TOKEN"),
		Limiter:           ratelimit.NewLimiter(rlCfg),
		CacheStore:        cacheStore,
		Payment:           payProvider,
	}, tm, rev, idemStore)
	if err != nil {
		logger.Error("failed to initialize gateway router", "error", err)
		os.Exit(1)
	}

	addr := ":" + envOr("PORT", "8080")
	srv := httpx.NewHardenedServer(addr, handler)
	if err := httpx.RunWithGracefulShutdown(srv, logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
