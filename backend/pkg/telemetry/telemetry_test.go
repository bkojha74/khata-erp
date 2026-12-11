package telemetry_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/khata-erp/backend/pkg/telemetry"
)

func TestTraceMiddleware_ExportsOTLPSpanAndPropagatesTraceID(t *testing.T) {
	var mu sync.Mutex
	var received []string

	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, string(raw))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()

	shutdown := telemetry.InitTracerWithEndpoint("test-service", collector.URL)

	handler := telemetry.TraceMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tc, ok := telemetry.TraceFromContext(r.Context())
		if !ok || tc.TraceID == "" {
			t.Fatalf("missing trace context")
		}
		w.WriteHeader(http.StatusCreated)
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sales", nil)
	req.Header.Set("traceparent", "00-0123456789abcdef0123456789abcdef-1111222233334444-01")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Header().Get("X-Trace-Id") != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected X-Trace-Id header: %q", rec.Header().Get("X-Trace-Id"))
	}

	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(received) == 0 || !strings.Contains(received[0], "0123456789abcdef0123456789abcdef") || !strings.Contains(received[0], `"service.name"`) {
		t.Fatalf("expected exported OTLP payload with traceId & service.name, got %v", received)
	}
}
