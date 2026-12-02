package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
)

var (
	ErrInvalidToken     = errors.New("invalid or malformed token")
	ErrExpiredToken     = errors.New("token has expired")
	ErrPermissionDenied = errors.New("permission denied")
)

// Claims defines the standard verified JWT payload shared across all microservices.
type Claims struct {
	Subject        string   `json:"sub"`
	TenantID       string   `json:"tid"`
	TenantCode     string   `json:"tcode"`
	BranchID       string   `json:"bid"`
	PlatformRole   string   `json:"prole,omitempty"`
	RoleName       string   `json:"role"`
	Permissions    []string `json:"perms"`
	ImpersonatorID string   `json:"imp,omitempty"`
	IssuedAt       int64    `json:"iat"`
	ExpiresAt      int64    `json:"exp"`
}

// TokenManager signs and verifies compact JWT (HS256) tokens.
// Production GCP deployments can swap signing key material with KMS-backed EdDSA/RS256.
type TokenManager struct {
	secret []byte
}

func NewTokenManager(secret []byte) *TokenManager {
	return &TokenManager{secret: secret}
}

func (tm *TokenManager) Sign(c Claims) (string, error) {
	headerJSON := `{"alg":"HS256","typ":"JWT"}`
	payloadJSON, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	headerEnc := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))
	payloadEnc := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signingInput := headerEnc + "." + payloadEnc

	mac := hmac.New(sha256.New, tm.secret)
	mac.Write([]byte(signingInput))
	sigEnc := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sigEnc, nil
}

func (tm *TokenManager) Verify(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrInvalidToken
	}
	signingInput := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, tm.secret)
	mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, expectedSig) {
		return Claims{}, ErrInvalidToken
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var c Claims
	if err := json.Unmarshal(payloadBytes, &c); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if time.Now().Unix() > c.ExpiresAt {
		return Claims{}, ErrExpiredToken
	}
	return c, nil
}

// Middleware verifies the Bearer JWT and populates tenant.SecurityContext.
func (tm *TokenManager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"missing bearer token"}`, http.StatusUnauthorized)
			return
		}
		claims, err := tm.Verify(strings.TrimPrefix(authHeader, "Bearer "))
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"invalid or expired token"}`, http.StatusUnauthorized)
			return
		}

		perms := make(map[string]struct{}, len(claims.Permissions))
		for _, p := range claims.Permissions {
			perms[p] = struct{}{}
		}
		tc, _ := telemetry.TraceFromContext(r.Context())

		sc := tenant.SecurityContext{
			TenantID:       claims.TenantID,
			TenantCode:     claims.TenantCode,
			BranchID:       claims.BranchID,
			ActorID:        claims.Subject,
			ImpersonatorID: claims.ImpersonatorID,
			PlatformRole:   claims.PlatformRole,
			RoleName:       claims.RoleName,
			Permissions:    perms,
			TraceID:        tc.TraceID,
		}
		next.ServeHTTP(w, r.WithContext(tenant.WithContext(r.Context(), sc)))
	})
}

// RequirePermission enforces granular RBAC on HTTP handlers.
func RequirePermission(perm string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, err := tenant.FromContext(r.Context())
		if err != nil || !sc.HasPermission(perm) {
			http.Error(w, `{"code":"FORBIDDEN","message":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
