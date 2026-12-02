package main

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
)

func main() {
	logger := telemetry.NewLogger("gateway-bff")
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = "dev-only-replace-with-gcp-secret-manager"
	}
	tm := auth.NewTokenManager([]byte(secret))
	idemStore := idempotency.NewMemoryStore()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"gateway-bff"}`))
	})

	// Example protected, tenant-scoped, RBAC-enforced, idempotent route
	protected := tm.Middleware(idempotency.Middleware(idemStore,
		auth.RequirePermission("sales:invoice:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sc, _ := tenant.FromContext(r.Context())
			telemetry.LoggerWithContext(r.Context(), logger).Info("gateway routed sale request")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":    "routed_to_sales_service",
				"tenant_id": sc.TenantID,
				"trace_id":  sc.TraceID,
			})
		})),
	))
	mux.Handle("POST /api/v1/sales", protected)

	addr := ":8080"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	logger.Info("starting gateway-bff", "addr", addr)
	if err := http.ListenAndServe(addr, telemetry.TraceMiddleware(mux)); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
