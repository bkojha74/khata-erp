package main

import (
	"context"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/services/sales-service/internal/adapters/clients"
	httpadapter "github.com/khata-erp/backend/services/sales-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/sales-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/sales-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("sales-service")
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	invURL := os.Getenv("INVENTORY_SERVICE_URL")
	if invURL == "" {
		invURL = "http://localhost:8083"
	}
	khaURL := os.Getenv("KHATABOOK_SERVICE_URL")
	if khaURL == "" {
		khaURL = "http://localhost:8085"
	}

	var idemStore idempotency.Store = idempotency.NewMemoryStore()
	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rs := cache.NewRedisStore(cache.RedisConfig{
			Addr:     redisAddr,
			Password: os.Getenv("REDIS_PASSWORD"),
			UseTLS:   os.Getenv("REDIS_TLS") == "true",
		})
		if err := rs.Ping(context.Background()); err == nil {
			idemStore = idempotency.NewCacheStore(rs, 0)
		}
	}

	tm := auth.NewTokenManager(secrets.JWTSecret)
	svc := application.NewService(
		memory.NewRepo(),
		clients.NewHTTPInventoryClient(invURL, secrets.InternalAuthSecret),
		clients.NewHTTPKhatabookClient(khaURL, secrets.InternalAuthSecret),
		db.NewMemorySequenceGenerator(),
		audit.NewMemoryPublisher(),
		outbox.NewMemoryStore(),
	)

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, idemStore, secrets.InternalAuthSecret)

	addr := ":8084"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
