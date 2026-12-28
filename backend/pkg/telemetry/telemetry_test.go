package telemetry_test

import (
	"context"
	"errors"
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

func TestTelemetry_MetricsReadyzAndTracePropagation(t *testing.T) {
	mux := http.NewServeMux()
	failReady := false
	telemetry.RegisterProbeRoutes(mux, "obs-svc", func(context.Context) error {
		if failReady {
			return errors.New("redis down")
		}
		return nil
	})
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		h := http.Header{}
		telemetry.InjectTraceHeader(r.Context(), h)
		if !strings.HasPrefix(h.Get(telemetry.TraceparentHeader), "00-abcdef") {
			t.Fatalf("expected propagated traceparent, got %q", h.Get(telemetry.TraceparentHeader))
		}
		w.WriteHeader(http.StatusOK)
	})

	wrapped := telemetry.TraceMiddleware(telemetry.MetricsMiddleware("obs-svc", mux))

	reqPing := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqPing.Header.Set("traceparent", "00-abcdef0123456789abcdef0123456789-1111222233334444-01")
	recPing := httptest.NewRecorder()
	wrapped.ServeHTTP(recPing, reqPing)
	if recPing.Code != http.StatusOK {
		t.Fatalf("expected 200 on /ping, got %d", recPing.Code)
	}

	reqReady := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	recReady := httptest.NewRecorder()
	wrapped.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK || !strings.Contains(recReady.Body.String(), `"ready"`) {
		t.Fatalf("expected 200 ready on /readyz, got %d %s", recReady.Code, recReady.Body.String())
	}

	failReady = true
	recUnready := httptest.NewRecorder()
	wrapped.ServeHTTP(recUnready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recUnready.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 unavailable on /readyz when check fails, got %d", recUnready.Code)
	}

	recMetrics := httptest.NewRecorder()
	wrapped.ServeHTTP(recMetrics, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := recMetrics.Body.String()
	if recMetrics.Code != http.StatusOK || !strings.Contains(body, `khata_http_requests_total{service="obs-svc"}`) {
		t.Fatalf("expected Prometheus metrics output, got %d %s", recMetrics.Code, body)
	}
}
