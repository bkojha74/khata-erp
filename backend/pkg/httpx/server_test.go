package httpx_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/httpx"
)

func TestHardenedServer_SecurityHeadersAndBodyLimit(t *testing.T) {
	srv := httpx.NewHardenedServer(":0", nil)
	if srv.ReadHeaderTimeout != 5*time.Second || srv.MaxHeaderBytes != 1<<16 {
		t.Fatalf("expected hardened server timeouts and header caps")
	}

	h := httpx.SecurityHeadersMiddleware(httpx.TrustedCORSMiddleware("https://erp.sharma.in",
		httpx.BodyLimitMiddleware(16, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "too large", http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusOK)
		})),
	))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sales", bytes.NewBufferString("01234567890123456789"))
	req.Header.Set("Origin", "https://erp.sharma.in")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized body, got %d", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("Access-Control-Allow-Origin") != "https://erp.sharma.in" {
		t.Fatalf("missing expected security or CORS headers: %+v", rec.Header())
	}
}

func TestTrustedCORSMiddleware_WildcardAndCustomHeaders(t *testing.T) {
	h := httpx.TrustedCORSMiddleware("*", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/sales", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for preflight, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected wildcard CORS origin, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	allowHdr := rec.Header().Get("Access-Control-Allow-Headers")
	if !bytes.Contains([]byte(allowHdr), []byte("X-Tenant-Code")) || !bytes.Contains([]byte(allowHdr), []byte("X-Branch-ID")) {
		t.Fatalf("expected X-Tenant-Code and X-Branch-ID in allowed headers, got %q", allowHdr)
	}
}
