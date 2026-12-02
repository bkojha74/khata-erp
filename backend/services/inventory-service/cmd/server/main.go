package main

import (
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/telemetry"
)

func main() {
	logger := telemetry.NewLogger("inventory-service")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"inventory-service"}`))
	})

	addr := ":8083"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	logger.Info("starting inventory-service", "addr", addr)
	if err := http.ListenAndServe(addr, telemetry.TraceMiddleware(mux)); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
