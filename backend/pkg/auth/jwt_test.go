package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
)

func TestTokenManager_AndRBACMiddleware(t *testing.T) {
	tm := auth.NewTokenManager([]byte("super-secret-test-key"))
	tok, err := tm.Sign(auth.Claims{
		Subject:      "usr_01",
		TenantID:     "ten_01",
		TenantCode:   "sharma-traders-101",
		BranchID:     "br_01",
		BranchIDs:    []string{"br_01"},
		RoleName:     "Cashier",
		TokenVersion: 1,
		Permissions:  []string{"sales:invoice:create"},
		IssuedAt:     time.Now().Unix(),
		ExpiresAt:    time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign failed: %v", err)
	}

	allowedHandler := tm.Middleware(auth.RequirePermission("sales:invoice:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	deniedHandler := tm.Middleware(auth.RequirePermission("inventory:cost:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sales", nil)
	req.Header.Set("Authorization", "Bearer "+tok)

	rec1 := httptest.NewRecorder()
	allowedHandler.ServeHTTP(rec1, req)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 for allowed perm, got %d", rec1.Code)
	}

	rec2 := httptest.NewRecorder()
	deniedHandler.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for denied perm, got %d", rec2.Code)
	}

	// Revocation check
	rev := auth.NewMemoryRevocationChecker()
	rev.RevokeUserTokens("usr_01", 2)
	revokedHandler := tm.MiddlewareWithRevocation(rev, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec3 := httptest.NewRecorder()
	revokedHandler.ServeHTTP(rec3, req)
	if rec3.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked session, got %d", rec3.Code)
	}
}

func TestPBKDF2Hasher_AndOpaqueTokens(t *testing.T) {
	hasher := auth.NewPBKDF2Hasher(10000)
	h, err := hasher.Hash("SecretPass#2026")
	if err != nil {
		t.Fatalf("hash failed: %v", err)
	}
	ok, err := hasher.Verify("SecretPass#2026", h)
	if err != nil || !ok {
		t.Fatalf("expected password verify true, got ok=%v err=%v", ok, err)
	}
	wrong, _ := hasher.Verify("WrongPass", h)
	if wrong {
		t.Fatalf("expected wrong password to fail verification")
	}

	raw, digest, err := auth.GenerateOpaqueToken()
	if err != nil || raw == "" || auth.HashOpaqueToken(raw) != digest {
		t.Fatalf("unexpected opaque token generation result")
	}
}
