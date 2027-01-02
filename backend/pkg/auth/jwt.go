package auth

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"golang.org/x/crypto/argon2"
)

var (
	ErrInvalidToken     = errors.New("invalid or malformed token")
	ErrExpiredToken     = errors.New("token has expired")
	ErrRevokedSession   = errors.New("session or tenant has been revoked/suspended")
	ErrPermissionDenied = errors.New("permission denied")
)

const (
	HeaderTenantID       = "X-Khata-Tenant-Id"
	HeaderTenantCode     = "X-Khata-Tenant-Code"
	HeaderBranchID       = "X-Khata-Branch-Id"
	HeaderBranchIDs      = "X-Khata-Branch-Ids"
	HeaderActorID        = "X-Khata-Actor-Id"
	HeaderImpersonatorID = "X-Khata-Impersonator-Id"
	HeaderPlatformRole   = "X-Khata-Platform-Role"
	HeaderRoleName       = "X-Khata-Role-Name"
	HeaderPermissions    = "X-Khata-Permissions"
	HeaderTokenVersion   = "X-Khata-Token-Version"
)

// Claims defines the standard verified JWT payload shared across all microservices.
type Claims struct {
	Subject        string   `json:"sub"`
	TenantID       string   `json:"tid"`
	TenantCode     string   `json:"tcode"`
	BranchID       string   `json:"bid"`
	BranchIDs      []string `json:"bids,omitempty"`
	PlatformRole   string   `json:"prole,omitempty"`
	RoleName       string   `json:"role"`
	TokenVersion   int64    `json:"tver,omitempty"`
	Permissions    []string `json:"perms"`
	ImpersonatorID string   `json:"imp,omitempty"`
	IssuedAt       int64    `json:"iat"`
	ExpiresAt      int64    `json:"exp"`
}

// RevocationChecker checks whether a user's token version is revoked or a tenant is suspended.
type RevocationChecker interface {
	IsRevoked(ctx context.Context, tenantID, userID string, tokenVersion int64) (bool, error)
}

// MemoryRevocationChecker is a concurrency-safe RevocationChecker for tests & local dev.
type MemoryRevocationChecker struct {
	mu               sync.RWMutex
	suspendedTenants map[string]bool
	minTokenVersion  map[string]int64
}

func NewMemoryRevocationChecker() *MemoryRevocationChecker {
	return &MemoryRevocationChecker{
		suspendedTenants: make(map[string]bool),
		minTokenVersion:  make(map[string]int64),
	}
}

func (m *MemoryRevocationChecker) SuspendTenant(tenantID string, suspended bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if suspended {
		m.suspendedTenants[tenantID] = true
	} else {
		delete(m.suspendedTenants, tenantID)
	}
}

func (m *MemoryRevocationChecker) RevokeUserTokens(userID string, minVersion int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.minTokenVersion[userID] = minVersion
}

func (m *MemoryRevocationChecker) IsRevoked(_ context.Context, tenantID, userID string, tokenVersion int64) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.suspendedTenants[tenantID] {
		return true, nil
	}
	if minV, ok := m.minTokenVersion[userID]; ok && tokenVersion < minV {
		return true, nil
	}
	return false, nil
}

// CacheRevocationChecker enforces tenant suspension and immediate user token revocation via Redis/cache.Store.
type CacheRevocationChecker struct {
	store    cache.Store
	failOpen bool
}

func NewCacheRevocationChecker(store cache.Store, failOpen bool) *CacheRevocationChecker {
	return &CacheRevocationChecker{store: store, failOpen: failOpen}
}

func (c *CacheRevocationChecker) SuspendTenant(ctx context.Context, tenantID string, suspended bool) error {
	key := "rev:tenant:" + tenantID
	if !suspended {
		return c.store.Delete(ctx, key)
	}
	// Persist suspension without TTL so suspended/archived tenants remain blocked across restarts/days.
	return c.store.Set(ctx, key, []byte("1"), 0)
}

func (c *CacheRevocationChecker) RevokeUserTokens(ctx context.Context, userID string, minVersion int64) error {
	return c.store.Set(ctx, "rev:user:"+userID, []byte(strconv.FormatInt(minVersion, 10)), 24*time.Hour)
}

func (c *CacheRevocationChecker) IsRevoked(ctx context.Context, tenantID, userID string, tokenVersion int64) (bool, error) {
	if _, err := c.store.Get(ctx, "rev:tenant:"+tenantID); err == nil {
		return true, nil
	} else if !errors.Is(err, cache.ErrCacheMiss) && !c.failOpen {
		return true, err
	}

	raw, err := c.store.Get(ctx, "rev:user:"+userID)
	if err == nil {
		if minV, pErr := strconv.ParseInt(string(raw), 10, 64); pErr == nil && tokenVersion < minV {
			return true, nil
		}
	} else if !errors.Is(err, cache.ErrCacheMiss) && !c.failOpen {
		return true, err
	}
	return false, nil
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
	if len(tm.secret) == 0 {
		return "", errors.New("token signing key not configured")
	}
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
	if len(tm.secret) == 0 {
		return Claims{}, ErrInvalidToken
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrInvalidToken
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var hdr struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil || hdr.Alg != "HS256" || (hdr.Typ != "" && !strings.EqualFold(hdr.Typ, "JWT")) {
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
	return tm.MiddlewareWithRevocation(nil, next)
}

// MiddlewareWithRevocation verifies the Bearer JWT and optionally validates session/tenant status.
func (tm *TokenManager) MiddlewareWithRevocation(rev RevocationChecker, next http.Handler) http.Handler {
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
		if claims.TenantID == "setup" || claims.RoleName == "PENDING_SETUP" {
			http.Error(w, `{"code":"FORBIDDEN","message":"workspace setup required"}`, http.StatusForbidden)
			return
		}
		if rev != nil {
			revoked, rErr := rev.IsRevoked(r.Context(), claims.TenantID, claims.Subject, claims.TokenVersion)
			if rErr != nil || revoked {
				http.Error(w, `{"code":"SESSION_REVOKED","message":"session revoked or tenant suspended"}`, http.StatusUnauthorized)
				return
			}
		}

		sc := claims.ToSecurityContext(r.Context())
		if reqBranch := strings.TrimSpace(r.Header.Get("X-Branch-ID")); reqBranch != "" && reqBranch != "*" && reqBranch != "default" && reqBranch != sc.BranchID {
			if !sc.HasBranchAccess(reqBranch) {
				http.Error(w, `{"code":"FORBIDDEN","message":"branch access denied"}`, http.StatusForbidden)
				return
			}
			sc.BranchID = reqBranch
		}
		next.ServeHTTP(w, r.WithContext(tenant.WithContext(r.Context(), sc)))
	})
}

func (c Claims) ToSecurityContext(ctx context.Context) tenant.SecurityContext {
	perms := make(map[string]struct{}, len(c.Permissions))
	for _, p := range c.Permissions {
		perms[p] = struct{}{}
	}
	tc, _ := telemetry.TraceFromContext(ctx)
	return tenant.SecurityContext{
		TenantID:       c.TenantID,
		TenantCode:     c.TenantCode,
		BranchID:       c.BranchID,
		BranchIDs:      c.BranchIDs,
		ActorID:        c.Subject,
		ImpersonatorID: c.ImpersonatorID,
		PlatformRole:   c.PlatformRole,
		RoleName:       c.RoleName,
		TokenVersion:   c.TokenVersion,
		Permissions:    perms,
		TraceID:        tc.TraceID,
	}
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

// RequireAnyPermission enforces that the actor holds at least one of the listed permissions.
func RequireAnyPermission(perms []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, err := tenant.FromContext(r.Context())
		if err != nil {
			http.Error(w, `{"code":"FORBIDDEN","message":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		for _, p := range perms {
			if sc.HasPermission(p) {
				next.ServeHTTP(w, r)
				return
			}
		}
		http.Error(w, `{"code":"FORBIDDEN","message":"insufficient permissions"}`, http.StatusForbidden)
	})
}

// RequireAuthenticated enforces that an authenticated tenant security context is present.
func RequireAuthenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, err := tenant.FromContext(r.Context())
		if err != nil || sc.TenantID == "" {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"authentication required"}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequirePlatformRole restricts platform-only endpoints (e.g., onboarding tenants).
func RequirePlatformRole(role string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, err := tenant.FromContext(r.Context())
		if err != nil || sc.PlatformRole != role {
			http.Error(w, `{"code":"FORBIDDEN","message":"platform role required"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// InjectSecurityHeaders writes verified SecurityContext headers onto outbound internal requests.
func InjectSecurityHeaders(h http.Header, sc tenant.SecurityContext) {
	h.Set(HeaderTenantID, sc.TenantID)
	h.Set(HeaderTenantCode, sc.TenantCode)
	h.Set(HeaderBranchID, sc.BranchID)
	if len(sc.BranchIDs) > 0 {
		h.Set(HeaderBranchIDs, strings.Join(sc.BranchIDs, ","))
	}
	h.Set(HeaderActorID, sc.ActorID)
	h.Set(HeaderImpersonatorID, sc.ImpersonatorID)
	h.Set(HeaderPlatformRole, sc.PlatformRole)
	h.Set(HeaderRoleName, sc.RoleName)
	h.Set(HeaderTokenVersion, strconv.FormatInt(sc.TokenVersion, 10))
	if len(sc.Permissions) > 0 {
		perms := make([]string, 0, len(sc.Permissions))
		for p := range sc.Permissions {
			perms = append(perms, p)
		}
		slices.Sort(perms)
		h.Set(HeaderPermissions, strings.Join(perms, ","))
	}
}

// InternalContextMiddleware extracts SecurityContext propagated by Gateway BFF (or Bearer JWT).
func InternalContextMiddleware(tm *TokenManager, next http.Handler) http.Handler {
	return InternalContextMiddlewareWithSigning(tm, nil, next)
}

// InternalContextMiddlewareWithSigning enforces HMAC-SHA256 verification on X-Khata-* headers when internalSecret is configured.
func InternalContextMiddlewareWithSigning(tm *TokenManager, internalSecret []byte, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// When internalSecret is configured (all live services), fail closed: do NOT accept raw client Bearer JWTs
		// directly on internal service ports (all external requests must pass through gateway-bff).
		if len(internalSecret) > 0 {
			tid := r.Header.Get(HeaderTenantID)
			if tid == "" || !VerifySignedSecurityHeaders(r.Header, internalSecret, time.Now().UTC()) {
				http.Error(w, `{"code":"INVALID_INTERNAL_SIGNATURE","message":"invalid or missing internal service signature"}`, http.StatusUnauthorized)
				return
			}
		} else {
			if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") && tm != nil && r.Header.Get(HeaderTenantID) == "" {
				tm.Middleware(next).ServeHTTP(w, r)
				return
			}
		}
		tid := r.Header.Get(HeaderTenantID)
		if tid == "" {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"missing verified tenant context"}`, http.StatusUnauthorized)
			return
		}
		perms := make(map[string]struct{})
		for _, p := range strings.Split(r.Header.Get(HeaderPermissions), ",") {
			if p = strings.TrimSpace(p); p != "" {
				perms[p] = struct{}{}
			}
		}
		var branchIDs []string
		for _, b := range strings.Split(r.Header.Get(HeaderBranchIDs), ",") {
			if b = strings.TrimSpace(b); b != "" {
				branchIDs = append(branchIDs, b)
			}
		}
		tver, _ := strconv.ParseInt(r.Header.Get(HeaderTokenVersion), 10, 64)
		tc, _ := telemetry.TraceFromContext(r.Context())
		sc := tenant.SecurityContext{
			TenantID:       tid,
			TenantCode:     r.Header.Get(HeaderTenantCode),
			BranchID:       r.Header.Get(HeaderBranchID),
			BranchIDs:      branchIDs,
			ActorID:        r.Header.Get(HeaderActorID),
			ImpersonatorID: r.Header.Get(HeaderImpersonatorID),
			PlatformRole:   r.Header.Get(HeaderPlatformRole),
			RoleName:       r.Header.Get(HeaderRoleName),
			TokenVersion:   tver,
			Permissions:    perms,
			TraceID:        tc.TraceID,
		}
		next.ServeHTTP(w, r.WithContext(tenant.WithContext(r.Context(), sc)))
	})
}

// PasswordHasher abstracts password hashing (Argon2id recommended default; PBKDF2 backwards-compatible).
type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encodedHash string) (bool, error)
}

// Argon2idHasher implements PHC-formatted Argon2id password hashing and supports verifying legacy PBKDF2 hashes.
type Argon2idHasher struct {
	MemoryKB    uint32
	Iterations  uint32
	Parallelism uint8
	KeyLen      uint32
}

func NewArgon2idHasher() *Argon2idHasher {
	return &Argon2idHasher{
		MemoryKB:    64 * 1024,
		Iterations:  3,
		Parallelism: 2,
		KeyLen:      32,
	}
}

const maxPasswordBytes = 256

func (h *Argon2idHasher) Hash(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	if len(password) > maxPasswordBytes {
		return "", errors.New("password must be at most 256 characters")
	}
	mem := h.MemoryKB
	if mem == 0 {
		mem = 64 * 1024
	}
	iters := h.Iterations
	if iters == 0 {
		iters = 3
	}
	par := h.Parallelism
	if par == 0 {
		par = 2
	}
	klen := h.KeyLen
	if klen == 0 {
		klen = 32
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk := argon2.IDKey([]byte(password), salt, iters, mem, par, klen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		mem,
		iters,
		par,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

func (h *Argon2idHasher) Verify(password, encodedHash string) (bool, error) {
	if len(password) == 0 || len(password) > maxPasswordBytes {
		return false, nil
	}
	if strings.HasPrefix(encodedHash, "pbkdf2-sha256$") {
		return (&PBKDF2Hasher{}).Verify(password, encodedHash)
	}
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("unsupported hash format")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unsupported argon2 version")
	}
	var mem, iters uint32
	var par uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iters, &par); err != nil || mem == 0 || iters == 0 || par == 0 {
		return false, errors.New("invalid argon2 parameters")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}
	dk := argon2.IDKey([]byte(password), salt, iters, mem, par, uint32(len(expected)))
	return subtle.ConstantTimeCompare(dk, expected) == 1, nil
}

type PBKDF2Hasher struct {
	Iterations int
}

func NewPBKDF2Hasher(iterations int) *PBKDF2Hasher {
	if iterations <= 0 {
		iterations = 310000
	}
	return &PBKDF2Hasher{Iterations: iterations}
}

func (h *PBKDF2Hasher) Hash(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	if len(password) > maxPasswordBytes {
		return "", errors.New("password must be at most 256 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, h.Iterations, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s",
		h.Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

func (h *PBKDF2Hasher) Verify(password, encodedHash string) (bool, error) {
	if len(password) == 0 || len(password) > maxPasswordBytes {
		return false, nil
	}
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false, errors.New("unsupported hash format")
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters <= 0 {
		return false, errors.New("invalid iteration count")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false, err
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false, err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, iters, len(expected))
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(dk, expected) == 1, nil
}

// GenerateOpaqueToken creates a cryptographically random refresh token and its SHA-256 hex digest.
func GenerateOpaqueToken() (raw string, hashHex string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashOpaqueToken(raw), nil
}

func HashOpaqueToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
