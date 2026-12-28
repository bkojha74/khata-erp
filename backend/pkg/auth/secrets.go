package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/tenant"
)

const (
	HeaderInternalTS  = "X-Khata-Internal-Ts"
	HeaderInternalSig = "X-Khata-Internal-Sig"

	devFallbackJWT      = "dev-only-replace-with-gcp-secret-manager"
	devFallbackInternal = "dev-only-internal-hmac-secret-replace-in-prod"
	devFallbackBlind    = "dev-only-blind-index-key-replace-in-prod"
	devFallbackDataKey  = "dev-only-data-encryption-key-replace-in-prod"
	minProdSecretLen    = 32
	internalSigMaxSkew  = 5 * time.Minute
)

var (
	ErrMissingProdSecret = errors.New("required production security secret is missing or using dev fallback")
	ErrWeakProdSecret    = errors.New("production security secret must be at least 32 characters")
)

type RuntimeSecrets struct {
	Env                     string
	JWTSecret               []byte
	InternalAuthSecret      []byte
	BlindIndexKey           []byte
	DataEncryptionKey       []byte
	DataEncryptionAlgorithm string
}

// LoadRuntimeSecrets loads cryptographic keys from environment variables and fails fast
// when ENV=production if any key is missing, weak (<32 bytes), or still set to a dev default,
// or if DATA_ENCRYPTION_ALGORITHM specifies an unsupported cipher.
func LoadRuntimeSecrets() (RuntimeSecrets, error) {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("ENV")))
	if env == "" {
		env = "development"
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	internalSecret := os.Getenv("INTERNAL_AUTH_SECRET")
	blindKey := os.Getenv("HMAC_BLIND_INDEX_KEY")
	dataKey := os.Getenv("DATA_ENCRYPTION_KEY")
	alg, err := NormalizeEncryptionAlgorithm(os.Getenv("DATA_ENCRYPTION_ALGORITHM"))
	if err != nil {
		return RuntimeSecrets{}, err
	}

	if env == "production" || env == "prod" {
		if err := validateProdSecret("JWT_SECRET", jwtSecret, devFallbackJWT); err != nil {
			return RuntimeSecrets{}, err
		}
		if err := validateProdSecret("INTERNAL_AUTH_SECRET", internalSecret, devFallbackInternal); err != nil {
			return RuntimeSecrets{}, err
		}
		if err := validateProdSecret("HMAC_BLIND_INDEX_KEY", blindKey, devFallbackBlind); err != nil {
			return RuntimeSecrets{}, err
		}
		if dataKey != "" {
			if err := validateProdSecret("DATA_ENCRYPTION_KEY", dataKey, devFallbackDataKey); err != nil {
				return RuntimeSecrets{}, err
			}
		} else {
			dataKey = blindKey
		}
	} else {
		if jwtSecret == "" {
			jwtSecret = devFallbackJWT
		}
		if internalSecret == "" {
			internalSecret = devFallbackInternal
		}
		if blindKey == "" {
			blindKey = devFallbackBlind
		}
		if dataKey == "" {
			if blindKey != "" {
				dataKey = blindKey
			} else {
				dataKey = devFallbackDataKey
			}
		}
	}

	return RuntimeSecrets{
		Env:                     env,
		JWTSecret:               []byte(jwtSecret),
		InternalAuthSecret:      []byte(internalSecret),
		BlindIndexKey:           []byte(blindKey),
		DataEncryptionKey:       []byte(dataKey),
		DataEncryptionAlgorithm: alg,
	}, nil
}

func validateProdSecret(name, val, devDefault string) error {
	if val == "" || val == devDefault {
		return fmt.Errorf("%w: %s", ErrMissingProdSecret, name)
	}
	if len(val) < minProdSecretLen {
		return fmt.Errorf("%w: %s", ErrWeakProdSecret, name)
	}
	return nil
}

// InjectSignedSecurityHeaders writes SecurityContext headers and signs them with HMAC-SHA256.
func InjectSignedSecurityHeaders(h http.Header, sc tenant.SecurityContext, internalSecret []byte) {
	InjectSecurityHeaders(h, sc)
	if len(internalSecret) == 0 {
		return
	}
	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	h.Set(HeaderInternalTS, ts)
	h.Set(HeaderInternalSig, signInternalHeaders(h, ts, internalSecret))
}

// VerifySignedSecurityHeaders verifies the HMAC-SHA256 signature and timestamp replay window.
// Fails closed when internalSecret is empty.
func VerifySignedSecurityHeaders(h http.Header, internalSecret []byte, now time.Time) bool {
	if len(internalSecret) == 0 {
		return false
	}
	tsStr := h.Get(HeaderInternalTS)
	sigHex := h.Get(HeaderInternalSig)
	if tsStr == "" || sigHex == "" {
		return false
	}
	tsSec, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return false
	}
	skew := now.UTC().Sub(time.Unix(tsSec, 0).UTC())
	if skew < -internalSigMaxSkew || skew > internalSigMaxSkew {
		return false
	}
	gotSig, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	expectedHex := signInternalHeaders(h, tsStr, internalSecret)
	expectedSig, _ := hex.DecodeString(expectedHex)
	return hmac.Equal(gotSig, expectedSig)
}

// AuthorizePubSubPush authenticates Pub/Sub push notifications using signed internal headers
// or a configured verification token (?token=... or Authorization: Bearer <token>).
// Only allows unsigned requests in unit test harnesses where both internalSecret and verificationToken are empty.
func AuthorizePubSubPush(r *http.Request, internalSecret []byte, verificationToken string) bool {
	tok := strings.TrimSpace(verificationToken)
	if len(internalSecret) == 0 && tok == "" {
		return true
	}
	if len(internalSecret) > 0 && VerifySignedSecurityHeaders(r.Header, internalSecret, time.Now().UTC()) {
		return true
	}
	if tok != "" {
		presented := strings.TrimSpace(r.URL.Query().Get("token"))
		if presented == "" {
			rawAuth := strings.TrimSpace(r.Header.Get("Authorization"))
			if len(rawAuth) > 7 && strings.EqualFold(rawAuth[:7], "Bearer ") {
				presented = strings.TrimSpace(rawAuth[7:])
			}
		}
		if presented != "" && hmac.Equal([]byte(presented), []byte(tok)) {
			return true
		}
	}
	return false
}

func signInternalHeaders(h http.Header, ts string, secret []byte) string {
	payload := strings.Join([]string{
		ts,
		h.Get(HeaderTenantID),
		h.Get(HeaderTenantCode),
		h.Get(HeaderBranchID),
		h.Get(HeaderBranchIDs),
		h.Get(HeaderActorID),
		h.Get(HeaderImpersonatorID),
		h.Get(HeaderPlatformRole),
		h.Get(HeaderRoleName),
		h.Get(HeaderTokenVersion),
		h.Get(HeaderPermissions),
	}, "|")
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}
