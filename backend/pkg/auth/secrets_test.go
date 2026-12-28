package auth_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/tenant"
)

func TestLoadRuntimeSecrets_FailFastInProduction(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("INTERNAL_AUTH_SECRET", "")
	if _, err := auth.LoadRuntimeSecrets(); !errors.Is(err, auth.ErrMissingProdSecret) {
		t.Fatalf("expected ErrMissingProdSecret, got %v", err)
	}

	t.Setenv("JWT_SECRET", "too-short")
	t.Setenv("INTERNAL_AUTH_SECRET", "12345678901234567890123456789012")
	if _, err := auth.LoadRuntimeSecrets(); !errors.Is(err, auth.ErrWeakProdSecret) {
		t.Fatalf("expected ErrWeakProdSecret, got %v", err)
	}

	t.Setenv("JWT_SECRET", "prod-jwt-secret-with-at-least-32-chars!!")
	t.Setenv("INTERNAL_AUTH_SECRET", "prod-internal-hmac-secret-32-chars-ok!!")
	t.Setenv("HMAC_BLIND_INDEX_KEY", "")
	if _, err := auth.LoadRuntimeSecrets(); !errors.Is(err, auth.ErrMissingProdSecret) {
		t.Fatalf("expected ErrMissingProdSecret when HMAC_BLIND_INDEX_KEY missing in production, got %v", err)
	}

	t.Setenv("HMAC_BLIND_INDEX_KEY", "prod-blind-index-secret-32-chars-ok!!")
	sec, err := auth.LoadRuntimeSecrets()
	if err != nil || sec.Env != "production" || len(sec.DataEncryptionKey) < 32 {
		t.Fatalf("expected valid production secrets with encryption key, got err=%v", err)
	}
}

func TestSignedInternalHeaders_VerifyAndRejectTamper(t *testing.T) {
	secret := []byte("internal-hmac-signing-secret-32chars!")
	tm := auth.NewTokenManager([]byte("jwt-secret"))
	h := http.Header{}
	auth.InjectSignedSecurityHeaders(h, tenant.SecurityContext{
		TenantID:    "ten_1",
		BranchID:    "br_1",
		ActorID:     "usr_1",
		Permissions: map[string]struct{}{"inventory:item:read": {}, "sales:invoice:create": {}},
	}, secret)

	if !auth.VerifySignedSecurityHeaders(h, secret, time.Now().UTC()) {
		t.Fatalf("expected valid internal header signature")
	}
	if auth.VerifySignedSecurityHeaders(h, nil, time.Now().UTC()) {
		t.Fatalf("expected VerifySignedSecurityHeaders to fail closed with empty secret")
	}

	// Tamper tenant_id -> middleware must return 401
	protected := auth.InternalContextMiddlewareWithSigning(tm, secret, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	reqValid := httptest.NewRequest(http.MethodGet, "/internal/v1/test", nil)
	reqValid.Header = h.Clone()
	recValid := httptest.NewRecorder()
	protected.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusOK {
		t.Fatalf("expected 200 for signed headers, got %d", recValid.Code)
	}

	reqTamper := httptest.NewRequest(http.MethodGet, "/internal/v1/test", nil)
	reqTamper.Header = h.Clone()
	reqTamper.Header.Set(auth.HeaderTenantID, "ten_evil")
	recTamper := httptest.NewRecorder()
	protected.ServeHTTP(recTamper, reqTamper)
	if recTamper.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered internal headers, got %d", recTamper.Code)
	}
}
