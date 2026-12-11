package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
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
		return
	}
	_ = resp.Body.Close()
}

// NewLogger creates a structured JSON logger suitable for GCP Cloud Logging
// with automatic service metadata.
func NewLogger(serviceName string) *slog.Logger {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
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
