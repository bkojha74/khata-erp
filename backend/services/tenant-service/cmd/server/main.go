package main

import (
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	httpadapter "github.com/khata-erp/backend/services/tenant-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/tenant-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("tenant-service")
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	tm := auth.NewTokenManager(secrets.JWTSecret)
	svc := application.NewServiceWithEvents(
		application.NewMemoryRepo(),
		audit.NewMemoryPublisher(),
		outbox.NewMemoryStore(),
	)

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, secrets.InternalAuthSecret)

	addr := ":8081"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
