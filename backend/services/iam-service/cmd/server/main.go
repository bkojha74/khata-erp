package main

import (
	"context"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	httpadapter "github.com/khata-erp/backend/services/iam-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/iam-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/iam-service/internal/application"
)

type cacheRevokerAdapter struct {
	c *auth.CacheRevocationChecker
}

func (a cacheRevokerAdapter) RevokeUserTokens(userID string, minVersion int64) {
	_ = a.c.RevokeUserTokens(context.Background(), userID, minVersion)
}

func main() {
	logger := telemetry.NewLogger("iam-service")
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	tm := auth.NewTokenManager(secrets.JWTSecret)

	var rev application.SessionRevoker = auth.NewMemoryRevocationChecker()
	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rs := cache.NewRedisStore(cache.RedisConfig{
			Addr:     redisAddr,
			Password: os.Getenv("REDIS_PASSWORD"),
			UseTLS:   os.Getenv("REDIS_TLS") == "true",
		})
		if err := rs.Ping(context.Background()); err == nil {
			rev = cacheRevokerAdapter{c: auth.NewCacheRevocationChecker(rs, true)}
		}
	}

	svc := application.NewService(
		memory.NewRepo(),
		auth.NewPBKDF2Hasher(0),
		tm,
		rev,
		audit.NewMemoryPublisher(),
	)

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, secrets.InternalAuthSecret)

	addr := ":8082"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
