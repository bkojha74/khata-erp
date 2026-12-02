package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/khata-erp/backend/pkg/tenant"
)

const TraceparentHeader = "traceparent"

type traceKey struct{}

// TraceContext holds W3C distributed trace identifiers.
type TraceContext struct {
	TraceID string
	SpanID  string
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

// TraceMiddleware extracts W3C traceparent or starts a new trace and attaches it to ctx + response header.
func TraceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tc := parseOrCreateTrace(r.Header.Get(TraceparentHeader))
		ctx := context.WithValue(r.Context(), traceKey{}, tc)
		w.Header().Set("X-Trace-Id", tc.TraceID)
		next.ServeHTTP(w, r.WithContext(ctx))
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
		return TraceContext{TraceID: parts[1], SpanID: randomHex(8)}
	}
	return TraceContext{TraceID: randomHex(16), SpanID: randomHex(8)}
}

func randomHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
