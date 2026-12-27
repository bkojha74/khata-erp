package auth_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/tenant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestTOTP_AndBlindIndexPII(t *testing.T) {
	sec, err := auth.GenerateTOTPSecret()
	if err != nil || len(sec) < 16 {
		t.Fatalf("unexpected totp secret: %q err=%v", sec, err)
	}
	now := time.Now().UTC()
	code, err := auth.TOTPCode(sec, now)
	if err != nil || !auth.VerifyTOTP(sec, code, now) {
		t.Fatalf("expected valid TOTP verification for code=%s err=%v", code, err)
	}
	if auth.VerifyTOTP(sec, "000000", now) && code != "000000" {
		t.Fatalf("expected wrong TOTP code to fail")
	}
	uri := auth.BuildOTPAuthURI("KhataERP", "owner@sharma.in", sec)
	if uri == "" {
		t.Fatalf("expected otpauth URI")
	}

	key := []byte("blind-index-32-byte-secret-key!!")
	if auth.BlindIndexHMAC(key, " +919876543210 ") != auth.BlindIndexHMAC(key, "+919876543210") {
		t.Fatalf("expected deterministic normalized blind index")
	}
	toks := auth.PhoneSearchTokens(key, "+91-98765-43210")
	if len(toks) != 4 {
		t.Fatalf("expected 4 suffix/full tokens, got %d", len(toks))
	}

	enc, err := auth.EncryptSecret(key, sec)
	if err != nil || enc == sec || enc == "" {
		t.Fatalf("expected encrypted secret, got %q err=%v", enc, err)
	}
	dec, err := auth.DecryptSecret(key, enc)
	if err != nil || dec != sec {
		t.Fatalf("expected decrypted secret %q, got %q err=%v", sec, dec, err)
	}
	// Backwards compatible with legacy plaintext
	legacy, err := auth.DecryptSecret(key, sec)
	if err != nil || legacy != sec {
		t.Fatalf("expected legacy secret passthrough %q, got %q err=%v", sec, legacy, err)
	}
}

func TestDataCipher_ConfigurableAlgorithmsAndKeyRotation(t *testing.T) {
	primaryKey := []byte("primary-data-encryption-key-32b!!")
	oldKey := []byte("legacy-blind-index-key-32bytes!!")

	algs := []struct {
		input  string
		canon  string
		prefix string
	}{
		{"", auth.AlgAES256GCM, "enc:aes-256-gcm:v1:"},
		{"aes_256_gcm", auth.AlgAES256GCM, "enc:aes-256-gcm:v1:"},
		{"CHACHA20-POLY1305", auth.AlgChaCha20Poly1305, "enc:chacha20-poly1305:v1:"},
		{"xchacha20", auth.AlgXChaCha20Poly1305, "enc:xchacha20-poly1305:v1:"},
	}

	ciphertexts := make([]string, 0, len(algs))
	secretVal := "+91-9876543210|27AABCU9603R1ZM"
	for _, tc := range algs {
		c, err := auth.NewDataCipher(oldKey, tc.input)
		if err != nil {
			t.Fatalf("NewDataCipher(%q) error = %v", tc.input, err)
		}
		if c.Algorithm() != tc.canon {
			t.Fatalf("Algorithm() = %q, want %q", c.Algorithm(), tc.canon)
		}
		enc, err := c.EncryptString(secretVal)
		if err != nil {
			t.Fatalf("EncryptString(%s) error = %v", tc.canon, err)
		}
		if !strings.HasPrefix(enc, tc.prefix) {
			t.Fatalf("expected prefix %q for %s, got %q", tc.prefix, tc.canon, enc)
		}
		if strings.Contains(enc, "9876543210") {
			t.Fatalf("ciphertext leaked plaintext digits: %q", enc)
		}
		// Idempotent: encrypting already-encrypted value must not double-encrypt.
		encAgain, err := c.EncryptString(enc)
		if err != nil || encAgain != enc {
			t.Fatalf("expected idempotent EncryptString, got %q err=%v", encAgain, err)
		}
		ciphertexts = append(ciphertexts, enc)
	}

	// Switch active algorithm to XChaCha20-Poly1305 and primaryKey with oldKey as fallback:
	// all prior ciphertexts (encrypted across AES-GCM, ChaCha20, XChaCha20 under oldKey) must decrypt.
	rotated, err := auth.NewDataCipher(primaryKey, auth.AlgXChaCha20Poly1305, oldKey)
	if err != nil {
		t.Fatalf("rotated NewDataCipher error = %v", err)
	}
	for i, ct := range ciphertexts {
		plain, err := rotated.DecryptString(ct)
		if err != nil || plain != secretVal {
			t.Fatalf("rotated.DecryptString(ct[%d]) = %q, err=%v", i, plain, err)
		}
	}

	// Unsupported algorithm must fail validation.
	if _, err := auth.NewDataCipher(primaryKey, "ROT13"); err == nil {
		t.Fatalf("expected error for unsupported algorithm ROT13")
	}

	// Wrong key must reject ciphertext cleanly.
	wrongKeyCipher, _ := auth.NewDataCipher([]byte("completely-different-wrong-key-32b"), auth.AlgAES256GCM)
	if _, err := wrongKeyCipher.DecryptString(ciphertexts[0]); err == nil {
		t.Fatalf("expected decryption error with wrong key")
	}

	// Struct fields and arbitrary JSON payloads round-trip cleanly.
	a, b := "Alice Sharma", "alice@sharma.in"
	if err := rotated.EncryptFields(&a, &b); err != nil {
		t.Fatalf("EncryptFields error = %v", err)
	}
	if a == "Alice Sharma" || b == "alice@sharma.in" {
		t.Fatalf("expected encrypted fields")
	}
	if err := rotated.DecryptFields(&a, &b); err != nil || a != "Alice Sharma" || b != "alice@sharma.in" {
		t.Fatalf("DecryptFields mismatch: a=%q b=%q err=%v", a, b, err)
	}

	payload := map[string]any{"email": "alice@sharma.in", "amount": float64(500)}
	encPayload, err := rotated.EncryptAny(payload)
	if err != nil {
		t.Fatalf("EncryptAny error = %v", err)
	}
	if s, ok := encPayload.(string); !ok || !auth.IsEncrypted(s) {
		t.Fatalf("expected encrypted payload string, got %#v", encPayload)
	}
	decPayload, err := rotated.DecryptAny(encPayload)
	if err != nil {
		t.Fatalf("DecryptAny error = %v", err)
	}
	m, ok := decPayload.(map[string]any)
	if !ok || m["email"] != "alice@sharma.in" || m["amount"] != float64(500) {
		t.Fatalf("unexpected decrypted payload: %#v", decPayload)
	}

	// Env-configurable EncryptSecret & LoadRuntimeSecrets check.
	t.Setenv("ENV", "development")
	t.Setenv("DATA_ENCRYPTION_ALGORITHM", "CHACHA20-POLY1305")
	t.Setenv("DATA_ENCRYPTION_KEY", "env-configured-32-byte-secret-ok!")
	sec, err := auth.LoadRuntimeSecrets()
	if err != nil || sec.DataEncryptionAlgorithm != auth.AlgChaCha20Poly1305 {
		t.Fatalf("LoadRuntimeSecrets failed: sec=%+v err=%v", sec, err)
	}
	envCipher, err := auth.NewDataCipherFromSecrets(sec)
	if err != nil || envCipher.Algorithm() != auth.AlgChaCha20Poly1305 {
		t.Fatalf("NewDataCipherFromSecrets mismatch: %v", err)
	}
	es, err := auth.EncryptSecret(primaryKey, "TOTPMFASECRET123")
	if err != nil || !strings.HasPrefix(es, "enc:chacha20-poly1305:v1:") {
		t.Fatalf("expected chacha20 prefix from EncryptSecret env config, got %q err=%v", es, err)
	}
	ds, err := auth.DecryptSecret(primaryKey, es)
	if err != nil || ds != "TOTPMFASECRET123" {
		t.Fatalf("DecryptSecret failed: ds=%q err=%v", ds, err)
	}
}

func TestGRPCInterceptor_VerifiesSignedMetadata(t *testing.T) {
	secret := []byte("grpc-internal-hmac-32-chars-ok!!")
	interceptor := auth.UnaryServerAuthInterceptor(secret)

	outCtx := auth.InjectSignedGRPCMetadata(context.Background(), tenant.SecurityContext{
		TenantID:    "ten_1",
		BranchID:    "br_1",
		ActorID:     "usr_1",
		Permissions: map[string]struct{}{"inventory:item:read": {}},
	}, secret)

	// Convert outgoing metadata to incoming metadata as gRPC transport does
	md, _ := metadata.FromOutgoingContext(outCtx)
	inCtx := metadata.NewIncomingContext(context.Background(), md)

	_, err := interceptor(inCtx, nil, &grpc.UnaryServerInfo{}, func(ctx context.Context, _ any) (any, error) {
		sc, err := tenant.FromContext(ctx)
		if err != nil || sc.TenantID != "ten_1" {
			t.Fatalf("expected ten_1 in context, got %+v err=%v", sc, err)
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("expected valid signed gRPC metadata to pass, got %v", err)
	}

	// Forged metadata without signature must fail Unauthenticated
	forgedCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(
		"x-khata-tenant-id", "ten_evil",
		"x-khata-internal-ts", "1700000000",
		"x-khata-internal-sig", "deadbeef",
	))
	_, err = interceptor(forgedCtx, nil, &grpc.UnaryServerInfo{}, func(_ context.Context, _ any) (any, error) {
		return nil, nil
	})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected Unauthenticated for forged gRPC metadata, got %v", err)
	}
	_ = http.MethodGet
}
