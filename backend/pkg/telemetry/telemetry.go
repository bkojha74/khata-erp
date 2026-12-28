package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/khata-erp/backend/pkg/tenant"
)

const TraceparentHeader = "traceparent"

type traceKey struct{}

// TraceContext holds W3C distributed trace identifiers.
type TraceContext struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
}

// OTLPExporter asynchronously exports W3C spans to an OTLP/HTTP JSON endpoint (/v1/traces).
type OTLPExporter struct {
	endpoint    string
	serviceName string
	client      *http.Client

	mu     sync.Mutex
	buffer []otlpSpan
	stopCh chan struct{}
	doneCh chan struct{}
}

type otlpKeyValue struct {
	Key   string `json:"key"`
	Value struct {
		StringValue string `json:"stringValue,omitempty"`
		IntValue    string `json:"intValue,omitempty"`
	} `json:"value"`
}

type otlpSpan struct {
	TraceID           string         `json:"traceId"`
	SpanID            string         `json:"spanId"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	Name              string         `json:"name"`
	Kind              int            `json:"kind"`
	StartTimeUnixNano string         `json:"startTimeUnixNano"`
	EndTimeUnixNano   string         `json:"endTimeUnixNano"`
	Attributes        []otlpKeyValue `json:"attributes,omitempty"`
	Status            struct {
		Code int `json:"code"`
	} `json:"status"`
}

var (
	tracerMu       sync.RWMutex
	activeExporter *OTLPExporter
)

// InitTracer initializes OTLP/HTTP span export when OTEL_EXPORTER_OTLP_ENDPOINT is configured.
// Always returns a safe shutdown function.
func InitTracer(_ context.Context, serviceName string) func(context.Context) error {
	endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")), "/")
	if endpoint == "" {
		return func(context.Context) error { return nil }
	}
	return InitTracerWithEndpoint(serviceName, endpoint)
}

// InitTracerWithEndpoint registers a background OTLP/HTTP JSON span exporter for the given endpoint.
func InitTracerWithEndpoint(serviceName, endpoint string) func(context.Context) error {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if !strings.HasSuffix(endpoint, "/v1/traces") {
		endpoint += "/v1/traces"
	}
	exp := &OTLPExporter{
		endpoint:    endpoint,
		serviceName: serviceName,
		client:      &http.Client{Timeout: 3 * time.Second},
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}
	tracerMu.Lock()
	activeExporter = exp
	tracerMu.Unlock()

	go exp.loop()

	return func(ctx context.Context) error {
		tracerMu.Lock()
		if activeExporter == exp {
			activeExporter = nil
		}
		tracerMu.Unlock()
		close(exp.stopCh)
		select {
		case <-exp.doneCh:
		case <-ctx.Done():
		}
		return nil
	}
}

func (e *OTLPExporter) record(sp otlpSpan) {
	e.mu.Lock()
	e.buffer = append(e.buffer, sp)
	shouldFlush := len(e.buffer) >= 32
	e.mu.Unlock()
	if shouldFlush {
		e.flush()
	}
}

func (e *OTLPExporter) loop() {
	defer close(e.doneCh)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-e.stopCh:
			e.flush()
			return
		case <-ticker.C:
			e.flush()
		}
	}
}

func (e *OTLPExporter) flush() {
	e.mu.Lock()
	if len(e.buffer) == 0 {
		e.mu.Unlock()
		return
	}
	spans := e.buffer
	e.buffer = nil
	e.mu.Unlock()

	svcAttr := otlpKeyValue{Key: "service.name"}
	svcAttr.Value.StringValue = e.serviceName
	payload := map[string]any{
		"resourceSpans": []map[string]any{
			{
				"resource": map[string]any{
					"attributes": []otlpKeyValue{svcAttr},
				},
				"scopeSpans": []map[string]any{
					{
						"scope": map[string]any{"name": "khata-erp/telemetry"},
						"spans": spans,
					},
				},
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, e.endpoint, bytes.NewReader(raw))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		slog.Warn("otlp span export failed", "service", e.serviceName, "error", err)
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		slog.Warn("otlp span export rejected", "service", e.serviceName, "status", resp.StatusCode)
	}
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// NewLogger creates a structured JSON logger suitable for GCP Cloud Logging
// with automatic service metadata and configurable LOG_LEVEL.
func NewLogger(serviceName string) *slog.Logger {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(os.Getenv("LOG_LEVEL")),
	})
	return slog.New(h).With("service", serviceName)
}

// LoggerWithContext enriches a slog.Logger with trace_id, tenant_id, and actor_id.
func LoggerWithContext(ctx context.Context, base *slog.Logger) *slog.Logger {
	tc, _ := TraceFromContext(ctx)
	attrs := []any{
		slog.String("trace_id", tc.TraceID),
		slog.String("span_id", tc.SpanID),
	}
	if sc, err := tenant.FromContext(ctx); err == nil {
		attrs = append(attrs,
			slog.String("tenant_id", sc.TenantID),
			slog.String("actor_id", sc.ActorID),
		)
		if sc.ImpersonatorID != "" {
			attrs = append(attrs, slog.String("impersonator_id", sc.ImpersonatorID))
		}
	}
	return base.With(attrs...)
}

type statusCapturingWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCapturingWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCapturingWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// TraceMiddleware extracts W3C traceparent or starts a new trace, attaches it to ctx + response header,
// and emits OTLP spans when OTLP export is enabled.
func TraceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now().UTC()
		tc := parseOrCreateTrace(r.Header.Get(TraceparentHeader))
		ctx := context.WithValue(r.Context(), traceKey{}, tc)
		w.Header().Set("X-Trace-Id", tc.TraceID)
		sw := &statusCapturingWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r.WithContext(ctx))

		tracerMu.RLock()
		exp := activeExporter
		tracerMu.RUnlock()
		if exp != nil {
			methodAttr := otlpKeyValue{Key: "http.request.method"}
			methodAttr.Value.StringValue = r.Method
			pathAttr := otlpKeyValue{Key: "url.path"}
			pathAttr.Value.StringValue = r.URL.Path
			statusAttr := otlpKeyValue{Key: "http.response.status_code"}
			statusAttr.Value.IntValue = strconv.Itoa(sw.status)
			sp := otlpSpan{
				TraceID:           tc.TraceID,
				SpanID:            tc.SpanID,
				ParentSpanID:      tc.ParentSpanID,
				Name:              r.Method + " " + r.URL.Path,
				Kind:              2, // SPAN_KIND_SERVER
				StartTimeUnixNano: strconv.FormatInt(start.UnixNano(), 10),
				EndTimeUnixNano:   strconv.FormatInt(time.Now().UTC().UnixNano(), 10),
				Attributes:        []otlpKeyValue{methodAttr, pathAttr, statusAttr},
			}
			if sw.status >= 500 {
				sp.Status.Code = 2
			} else {
				sp.Status.Code = 1
			}
			exp.record(sp)
		}
	})
}

// TraceFromContext returns the active TraceContext from ctx.
func TraceFromContext(ctx context.Context) (TraceContext, bool) {
	tc, ok := ctx.Value(traceKey{}).(TraceContext)
	return tc, ok
}

// InjectTraceHeader propagates W3C traceparent onto outbound HTTP headers when trace context exists.
func InjectTraceHeader(ctx context.Context, h http.Header) {
	if h == nil || h.Get(TraceparentHeader) != "" {
		return
	}
	if tc, ok := TraceFromContext(ctx); ok && tc.TraceID != "" && tc.SpanID != "" {
		h.Set(TraceparentHeader, "00-"+tc.TraceID+"-"+tc.SpanID+"-01")
	}
}

type serviceMetrics struct {
	startedAt   time.Time
	requests    atomic.Int64
	errors5xx   atomic.Int64
	durationSum atomic.Int64 // microseconds
	le50ms      atomic.Int64
	le250ms     atomic.Int64
	le1s        atomic.Int64
	le5s        atomic.Int64
}

var (
	metricsMu       sync.RWMutex
	metricsRegistry = make(map[string]*serviceMetrics)
)

func getServiceMetrics(serviceName string) *serviceMetrics {
	metricsMu.RLock()
	m, ok := metricsRegistry[serviceName]
	metricsMu.RUnlock()
	if ok {
		return m
	}
	metricsMu.Lock()
	defer metricsMu.Unlock()
	if m, ok = metricsRegistry[serviceName]; ok {
		return m
	}
	m = &serviceMetrics{startedAt: time.Now().UTC()}
	metricsRegistry[serviceName] = m
	return m
}

// MetricsMiddleware records Prometheus-compatible request counts, 5xx errors, and latency buckets.
func MetricsMiddleware(serviceName string, next http.Handler) http.Handler {
	m := getServiceMetrics(serviceName)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusCapturingWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)

		elapsed := time.Since(start)
		m.requests.Add(1)
		m.durationSum.Add(elapsed.Microseconds())
		if sw.status >= 500 {
			m.errors5xx.Add(1)
		}
		if elapsed <= 50*time.Millisecond {
			m.le50ms.Add(1)
		}
		if elapsed <= 250*time.Millisecond {
			m.le250ms.Add(1)
		}
		if elapsed <= time.Second {
			m.le1s.Add(1)
		}
		if elapsed <= 5*time.Second {
			m.le5s.Add(1)
		}
	})
}

// MetricsHandler renders Prometheus exposition format (0.0.4) counters and latency histograms.
func MetricsHandler(serviceName string) http.HandlerFunc {
	m := getServiceMetrics(serviceName)
	return func(w http.ResponseWriter, _ *http.Request) {
		total := m.requests.Load()
		errs := m.errors5xx.Load()
		sumSec := float64(m.durationSum.Load()) / 1e6
		uptime := time.Since(m.startedAt).Seconds()

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w,
			"# HELP khata_http_requests_total Total HTTP requests handled\n"+
				"# TYPE khata_http_requests_total counter\n"+
				"khata_http_requests_total{service=%q} %d\n"+
				"# HELP khata_http_request_errors_total Total 5xx HTTP responses\n"+
				"# TYPE khata_http_request_errors_total counter\n"+
				"khata_http_request_errors_total{service=%q} %d\n"+
				"# HELP khata_http_request_duration_seconds HTTP latency histogram\n"+
				"# TYPE khata_http_request_duration_seconds histogram\n"+
				"khata_http_request_duration_seconds_bucket{service=%q,le=\"0.05\"} %d\n"+
				"khata_http_request_duration_seconds_bucket{service=%q,le=\"0.25\"} %d\n"+
				"khata_http_request_duration_seconds_bucket{service=%q,le=\"1\"} %d\n"+
				"khata_http_request_duration_seconds_bucket{service=%q,le=\"5\"} %d\n"+
				"khata_http_request_duration_seconds_bucket{service=%q,le=\"+Inf\"} %d\n"+
				"khata_http_request_duration_seconds_sum{service=%q} %.6f\n"+
				"khata_http_request_duration_seconds_count{service=%q} %d\n"+
				"# HELP khata_process_uptime_seconds Process uptime in seconds\n"+
				"# TYPE khata_process_uptime_seconds gauge\n"+
				"khata_process_uptime_seconds{service=%q} %.2f\n",
			serviceName, total,
			serviceName, errs,
			serviceName, m.le50ms.Load(),
			serviceName, m.le250ms.Load(),
			serviceName, m.le1s.Load(),
			serviceName, m.le5s.Load(),
			serviceName, total,
			serviceName, sumSec,
			serviceName, total,
			serviceName, uptime,
		)
	}
}

// RegisterProbeRoutes exposes /readyz readiness probes and Prometheus /metrics on a service mux.
func RegisterProbeRoutes(mux *http.ServeMux, serviceName string, readyCheck func(context.Context) error) {
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if readyCheck != nil {
			if err := readyCheck(r.Context()); err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = fmt.Fprintf(w, `{"status":"unavailable","service":%q}`, serviceName)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `{"status":"ready","service":%q}`, serviceName)
	})
	mux.HandleFunc("GET /metrics", MetricsHandler(serviceName))
}

func parseOrCreateTrace(header string) TraceContext {
	parts := strings.Split(strings.TrimSpace(header), "-")
	if len(parts) == 4 && len(parts[1]) == 32 && len(parts[2]) == 16 {
		return TraceContext{TraceID: parts[1], SpanID: randomHex(8), ParentSpanID: parts[2]}
	}
	return TraceContext{TraceID: randomHex(16), SpanID: randomHex(8)}
}

func randomHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
