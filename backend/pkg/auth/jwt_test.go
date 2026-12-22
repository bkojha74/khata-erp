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

func TestTokenManager_BranchHeaderValidation(t *testing.T) {
	tm := auth.NewTokenManager([]byte("super-secret-test-key"))
	wildTok, err := tm.Sign(auth.Claims{
		Subject:     "usr_cashier",
		TenantID:    "ten_01",
		BranchID:    "br_01",
		BranchIDs:   []string{"*"},
		RoleName:    "CASHIER",
		Permissions: []string{"inventory:item:read"},
		IssuedAt:    time.Now().Unix(),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign failed: %v", err)
	}
	restrictedTok, err := tm.Sign(auth.Claims{
		Subject:     "usr_cashier_2",
		TenantID:    "ten_01",
		BranchID:    "br_01",
		BranchIDs:   []string{"br_01"},
		RoleName:    "CASHIER",
		Permissions: []string{"inventory:item:read"},
		IssuedAt:    time.Now().Unix(),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign failed: %v", err)
	}

	h := tm.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	reqWild := httptest.NewRequest(http.MethodGet, "/api/v1/inventory/items", nil)
	reqWild.Header.Set("Authorization", "Bearer "+wildTok)
	reqWild.Header.Set("X-Branch-ID", "br_02")
	recWild := httptest.NewRecorder()
	h.ServeHTTP(recWild, reqWild)
	if recWild.Code != http.StatusOK {
		t.Fatalf("expected 200 when wildcard user selects br_02 via X-Branch-ID, got %d", recWild.Code)
	}

	reqDenied := httptest.NewRequest(http.MethodGet, "/api/v1/inventory/items", nil)
	reqDenied.Header.Set("Authorization", "Bearer "+restrictedTok)
	reqDenied.Header.Set("X-Branch-ID", "br_02")
	recDenied := httptest.NewRecorder()
	h.ServeHTTP(recDenied, reqDenied)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when restricted user tries unauthorized X-Branch-ID br_02, got %d", recDenied.Code)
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

func TestArgon2idHasher_AndLegacyPBKDF2Verify(t *testing.T) {
	a2 := &auth.Argon2idHasher{MemoryKB: 8 * 1024, Iterations: 1, Parallelism: 1, KeyLen: 32}
	h, err := a2.Hash("SecretPass#2026")
	if err != nil {
		t.Fatalf("argon2id hash failed: %v", err)
	}
	ok, err := a2.Verify("SecretPass#2026", h)
	if err != nil || !ok {
		t.Fatalf("expected argon2id verify true, got ok=%v err=%v", ok, err)
	}
	if wrong, _ := a2.Verify("WrongPass", h); wrong {
		t.Fatalf("expected wrong password to fail argon2id verification")
	}

	legacy, _ := auth.NewPBKDF2Hasher(10000).Hash("LegacyPass#2026")
	if okLegacy, err := a2.Verify("LegacyPass#2026", legacy); err != nil || !okLegacy {
		t.Fatalf("expected argon2id verifier to accept legacy pbkdf2 hashes, got ok=%v err=%v", okLegacy, err)
	}
}
