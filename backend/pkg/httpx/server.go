package httpx

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const DefaultMaxBodyBytes int64 = 1 << 20 // 1 MB JSON request cap

// WriteJSONError writes a properly JSON-escaped error response without raw string concatenation.
func WriteJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := map[string]string{"code": code}
	if strings.TrimSpace(message) != "" {
		body["message"] = message
	}
	_ = json.NewEncoder(w).Encode(body)
}

// NewHardenedServer configures strict HTTP timeouts and header caps to mitigate Slowloris/resource exhaustion.
func NewHardenedServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16, // 64 KB
	}
}

// RunWithGracefulShutdown starts srv and drains in-flight requests cleanly on SIGINT/SIGTERM (Cloud Run / K8s ready).
func RunWithGracefulShutdown(srv *http.Server, logger *slog.Logger) error {
	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting hardened http server", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case sig := <-stop:
		logger.Info("shutting down gracefully", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
}

// BodyLimitMiddleware caps incoming request bodies to prevent memory exhaustion DoS.
func BodyLimitMiddleware(maxBytes int64, next http.Handler) http.Handler {
	return BodyLimitWithOverrides(maxBytes, nil, next)
}

// BodyLimitWithOverrides enforces a default JSON body limit while allowing specific path prefixes (such as image uploads) a separate cap.
func BodyLimitWithOverrides(defaultMaxBytes int64, prefixLimits map[string]int64, next http.Handler) http.Handler {
	if defaultMaxBytes <= 0 {
		defaultMaxBytes = DefaultMaxBodyBytes
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := defaultMaxBytes
		for prefix, custom := range prefixLimits {
			if strings.HasPrefix(r.URL.Path, prefix) && custom > 0 {
				limit = custom
				break
			}
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

// SecurityHeadersMiddleware attaches defensive HTTP security headers on API responses.
func SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		if strings.HasPrefix(r.URL.Path, "/api/v1/media/") && r.Method == http.MethodGet {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
			h.Set("Content-Security-Policy", "sandbox")
		} else {
			h.Set("Cache-Control", "no-store")
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		}
		next.ServeHTTP(w, r)
	})
}

// TrustedCORSMiddleware enforces an origin allowlist when configured (falls back to * only in non-production when unset).
func TrustedCORSMiddleware(allowedOriginsCSV string, next http.Handler) http.Handler {
	return TrustedCORSMiddlewareWithEnv("", allowedOriginsCSV, next)
}

// TrustedCORSMiddlewareWithEnv enforces an explicit origin allowlist in production (never falling back to wildcard * when empty).
func TrustedCORSMiddlewareWithEnv(env, allowedOriginsCSV string, next http.Handler) http.Handler {
	allowed := make(map[string]struct{})
	allowAll := false
	for _, o := range strings.Split(allowedOriginsCSV, ",") {
		if o = strings.TrimSpace(o); o != "" {
			if o == "*" {
				allowAll = true
			}
			allowed[o] = struct{}{}
		}
	}
	e := strings.ToLower(strings.TrimSpace(env))
	isLocalDev := e == "" || e == "development" || e == "dev" || e == "local" || e == "test"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowAll && isLocalDev {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if len(allowed) == 0 && isLocalDev {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if _, ok := allowed[origin]; ok && origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Offline-Origin, X-Tenant-Code, X-Branch-ID, traceparent")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
