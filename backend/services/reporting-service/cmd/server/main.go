package main

import (
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/telemetry"
)

func main() {
	logger := telemetry.NewLogger("reporting-service")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"reporting-service"}`))
	})

	addr := ":8086"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	logger.Info("starting reporting-service", "addr", addr)
	if err := http.ListenAndServe(addr, telemetry.TraceMiddleware(mux)); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
