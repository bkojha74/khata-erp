package main

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/services/iam-service/internal/domain"
)

func main() {
	logger := telemetry.NewLogger("iam-service")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"iam-service"}`))
	})
	mux.HandleFunc("GET /internal/v1/roles/templates", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(domain.BuiltInRoles)
	})

	addr := ":8082"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	logger.Info("starting iam-service", "addr", addr)
	if err := http.ListenAndServe(addr, telemetry.TraceMiddleware(mux)); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
