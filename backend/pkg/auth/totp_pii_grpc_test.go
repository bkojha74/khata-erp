package auth_test

import (
	"context"
	"net/http"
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
