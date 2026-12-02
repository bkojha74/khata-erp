package main

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/services/tenant-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("tenant-service")
	svc := application.NewService(application.NewMemoryRepo())

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"tenant-service"}`))
	})
	mux.HandleFunc("POST /internal/v1/tenants", func(w http.ResponseWriter, r *http.Request) {
		var req application.OnboardInput
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		t, err := svc.OnboardClient(r.Context(), req)
		if err != nil {
			http.Error(w, `{"code":"FORBIDDEN","message":"`+err.Error()+`"}`, http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(t)
	})

	addr := ":8081"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	logger.Info("starting tenant-service", "addr", addr)
	if err := http.ListenAndServe(addr, telemetry.TraceMiddleware(mux)); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
