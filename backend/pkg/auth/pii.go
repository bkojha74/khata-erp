package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

// BlindIndexHMAC computes a deterministic HMAC-SHA256 blind index for exact-match
// lookups on CSFLE-encrypted PII (phone, email, GSTIN).
func BlindIndexHMAC(key []byte, value string) string {
	norm := strings.ToLower(strings.TrimSpace(value))
	if norm == "" {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(norm))
	return hex.EncodeToString(mac.Sum(nil))
}

// PhoneSearchTokens generates HMAC blind tokens for full digits and trailing 4/6/8-digit suffixes
// so POS phone lookup works cleanly without storing plaintext searchable digits.
func PhoneSearchTokens(key []byte, phone string) []string {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if d == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		tok := BlindIndexHMAC(key, s)
		if _, ok := seen[tok]; !ok {
			seen[tok] = struct{}{}
			out = append(out, tok)
		}
	}
	add(d)
	for _, n := range []int{4, 6, 8} {
		if len(d) >= n {
			add(d[len(d)-n:])
		}
	}
	return out
}

// NormalizePhone extracts phone digits while preserving a leading '+' country prefix.
func NormalizePhone(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	hasPlus := strings.HasPrefix(trimmed, "+")
	var b strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if digits == "" {
		return "", ""
	}
	if hasPlus {
		return "+" + digits, digits
	}
	return digits, digits
}

// ValidatePhone validates and normalizes a phone number (8 to 15 digits).
func ValidatePhone(raw string) (string, error) {
	norm, digits := NormalizePhone(raw)
	if len(digits) < 8 || len(digits) > 15 {
		return "", errors.New("valid 8 to 15 digit phone number is required")
	}
	return norm, nil
}

// PhonesMatch reports whether two phone numbers refer to the same number
// (comparing full digits or trailing 10-digit subscriber number when both are >= 10 digits).
func PhonesMatch(a, b string) bool {
	_, da := NormalizePhone(a)
	_, db := NormalizePhone(b)
	if da == "" || db == "" {
		return false
	}
	if da == db {
		return true
	}
	if len(da) >= 10 && len(db) >= 10 && da[len(da)-10:] == db[len(db)-10:] {
		return true
	}
	return false
}

const (
	AlgAES256GCM         = "AES-256-GCM"
	AlgChaCha20Poly1305  = "CHACHA20-POLY1305"
	AlgXChaCha20Poly1305 = "XCHACHA20-POLY1305"

	legacySecretBoxPrefix = "enc:v1:"
	aesGCMBoxPrefix       = "enc:aes-256-gcm:v1:"
	chachaBoxPrefix       = "enc:chacha20-poly1305:v1:"
	xchachaBoxPrefix      = "enc:xchacha20-poly1305:v1:"
)

var ErrUnsupportedEncryptionAlgorithm = errors.New("unsupported data encryption algorithm")

// NormalizeEncryptionAlgorithm validates and canonicalizes a configurable data encryption algorithm name.
// Supported values: AES-256-GCM (default), CHACHA20-POLY1305, XCHACHA20-POLY1305.
func NormalizeEncryptionAlgorithm(alg string) (string, error) {
	norm := strings.ToUpper(strings.TrimSpace(alg))
	norm = strings.ReplaceAll(norm, "_", "-")
	switch norm {
	case "", AlgAES256GCM, "AES256-GCM", "AES256GCM", "AES-GCM":
		return AlgAES256GCM, nil
	case AlgChaCha20Poly1305, "CHACHA20":
		return AlgChaCha20Poly1305, nil
	case AlgXChaCha20Poly1305, "XCHACHA20":
		return AlgXChaCha20Poly1305, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrUnsupportedEncryptionAlgorithm, alg)
	}
}

// IsEncrypted reports whether s carries one of Khata-ERP's versioned field-encryption envelopes.
func IsEncrypted(s string) bool {
	return strings.HasPrefix(s, aesGCMBoxPrefix) ||
		strings.HasPrefix(s, chachaBoxPrefix) ||
		strings.HasPrefix(s, xchachaBoxPrefix) ||
		strings.HasPrefix(s, legacySecretBoxPrefix)
}

// DataCipher provides configurable application-layer authenticated encryption for sensitive DB fields.
// Newly written ciphertexts embed their algorithm identifier so decryption supports mixed algorithms
// across live configuration changes, key rotation fallbacks, and legacy unencrypted records.
type DataCipher struct {
	alg  string
	keys [][]byte
}

// NewDataCipher constructs a DataCipher configured for the given algorithm (defaulting to AES-256-GCM).
func NewDataCipher(key []byte, algorithm string, fallbackKeys ...[]byte) (*DataCipher, error) {
	normAlg, err := NormalizeEncryptionAlgorithm(algorithm)
	if err != nil {
		return nil, err
	}
	var keys [][]byte
	if len(key) > 0 {
		kCopy := make([]byte, len(key))
		copy(kCopy, key)
		keys = append(keys, kCopy)
	}
	for _, fk := range fallbackKeys {
		if len(fk) == 0 {
			continue
		}
		dup := false
		for _, existing := range keys {
			if string(existing) == string(fk) {
				dup = true
				break
			}
		}
		if !dup {
			kCopy := make([]byte, len(fk))
			copy(kCopy, fk)
			keys = append(keys, kCopy)
		}
	}
	return &DataCipher{alg: normAlg, keys: keys}, nil
}

// NewDataCipherFromSecrets constructs a DataCipher from loaded RuntimeSecrets.
func NewDataCipherFromSecrets(sec RuntimeSecrets) (*DataCipher, error) {
	primary := sec.DataEncryptionKey
	if len(primary) == 0 {
		primary = sec.BlindIndexKey
	}
	return NewDataCipher(primary, sec.DataEncryptionAlgorithm, sec.BlindIndexKey)
}

// NewDataCipherFromEnv constructs a DataCipher directly from environment variables.
func NewDataCipherFromEnv() (*DataCipher, error) {
	sec, err := LoadRuntimeSecrets()
	if err != nil {
		return nil, err
	}
	return NewDataCipherFromSecrets(sec)
}

func (c *DataCipher) Algorithm() string {
	if c == nil || c.alg == "" {
		return AlgAES256GCM
	}
	return c.alg
}

func (c *DataCipher) Enabled() bool {
	return c != nil && len(c.keys) > 0
}

func deriveFieldKey(rawKey []byte, algTag string) [32]byte {
	if algTag == "legacy-v1" {
		return sha256.Sum256(rawKey)
	}
	mac := hmac.New(sha256.New, rawKey)
	mac.Write([]byte("khata-field-enc:"))
	mac.Write([]byte(algTag))
	var out [32]byte
	copy(out[:], mac.Sum(nil))
	return out
}

func newAEAD(alg string, rawKey []byte, legacy bool) (cipher.AEAD, string, error) {
	tag := alg
	if legacy {
		tag = "legacy-v1"
	}
	k := deriveFieldKey(rawKey, tag)
	switch alg {
	case AlgAES256GCM:
		block, err := aes.NewCipher(k[:])
		if err != nil {
			return nil, "", err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, "", err
		}
		if legacy {
			return aead, legacySecretBoxPrefix, nil
		}
		return aead, aesGCMBoxPrefix, nil
	case AlgChaCha20Poly1305:
		aead, err := chacha20poly1305.New(k[:])
		if err != nil {
			return nil, "", err
		}
		return aead, chachaBoxPrefix, nil
	case AlgXChaCha20Poly1305:
		aead, err := chacha20poly1305.NewX(k[:])
		if err != nil {
			return nil, "", err
		}
		return aead, xchachaBoxPrefix, nil
	default:
		return nil, "", fmt.Errorf("%w: %q", ErrUnsupportedEncryptionAlgorithm, alg)
	}
}

// EncryptString encrypts plaintext using the cipher's configured algorithm.
// Empty strings, disabled ciphers, and already-encrypted envelopes are returned untouched.
func (c *DataCipher) EncryptString(plaintext string) (string, error) {
	if plaintext == "" || !c.Enabled() || IsEncrypted(plaintext) {
		return plaintext, nil
	}
	aead, prefix, err := newAEAD(c.Algorithm(), c.keys[0], false)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecryptString decrypts any supported field-encryption envelope (AES-256-GCM, ChaCha20-Poly1305,
// XChaCha20-Poly1305, or legacy enc:v1:), passing through unencrypted legacy plaintext strings.
func (c *DataCipher) DecryptString(stored string) (string, error) {
	if stored == "" || !IsEncrypted(stored) {
		return stored, nil
	}
	if !c.Enabled() {
		return "", errors.New("decryption key required")
	}

	var alg string
	var prefix string
	var legacy bool
	switch {
	case strings.HasPrefix(stored, aesGCMBoxPrefix):
		alg, prefix = AlgAES256GCM, aesGCMBoxPrefix
	case strings.HasPrefix(stored, chachaBoxPrefix):
		alg, prefix = AlgChaCha20Poly1305, chachaBoxPrefix
	case strings.HasPrefix(stored, xchachaBoxPrefix):
		alg, prefix = AlgXChaCha20Poly1305, xchachaBoxPrefix
	case strings.HasPrefix(stored, legacySecretBoxPrefix):
		alg, prefix, legacy = AlgAES256GCM, legacySecretBoxPrefix, true
	default:
		return stored, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil {
		return "", err
	}

	var lastErr error
	for _, key := range c.keys {
		aead, _, err := newAEAD(alg, key, legacy)
		if err != nil {
			lastErr = err
			continue
		}
		ns := aead.NonceSize()
		if len(raw) < ns {
			return "", errors.New("malformed ciphertext")
		}
		plain, err := aead.Open(nil, raw[:ns], raw[ns:], nil)
		if err == nil {
			return string(plain), nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("decryption failed")
	}
	return "", lastErr
}

// EncryptFields encrypts every non-nil string field pointer in-place using EncryptString.
func (c *DataCipher) EncryptFields(fields ...*string) error {
	if !c.Enabled() {
		return nil
	}
	for _, f := range fields {
		if f == nil || *f == "" {
			continue
		}
		enc, err := c.EncryptString(*f)
		if err != nil {
			return err
		}
		*f = enc
	}
	return nil
}

// DecryptFields decrypts every non-nil string field pointer in-place using DecryptString.
func (c *DataCipher) DecryptFields(fields ...*string) error {
	if !c.Enabled() {
		return nil
	}
	for _, f := range fields {
		if f == nil || *f == "" || !IsEncrypted(*f) {
			continue
		}
		dec, err := c.DecryptString(*f)
		if err != nil {
			return err
		}
		*f = dec
	}
	return nil
}

// EncryptAny JSON-serializes and encrypts arbitrary structured values (such as audit BeforeState/AfterState).
func (c *DataCipher) EncryptAny(v any) (any, error) {
	if v == nil || !c.Enabled() {
		return v, nil
	}
	if s, ok := v.(string); ok && IsEncrypted(s) {
		return s, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return c.EncryptString(string(raw))
}

// DecryptAny decrypts and unmarshals values encrypted with EncryptAny, leaving legacy plaintext untouched.
func (c *DataCipher) DecryptAny(v any) (any, error) {
	s, ok := v.(string)
	if !ok || !IsEncrypted(s) {
		return v, nil
	}
	dec, err := c.DecryptString(s)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal([]byte(dec), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// EncryptSecret encrypts sensitive fields at rest (e.g., TOTP MFA seeds) using the
// algorithm configured via DATA_ENCRYPTION_ALGORITHM (default AES-256-GCM).
func EncryptSecret(key []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(key) == 0 {
		return plaintext, nil
	}
	c, err := NewDataCipher(key, os.Getenv("DATA_ENCRYPTION_ALGORITHM"))
	if err != nil {
		return "", err
	}
	return c.EncryptString(plaintext)
}

// DecryptSecret decrypts secrets produced by EncryptSecret or DataCipher,
// preserving backwards compatibility for legacy unencrypted values and legacy enc:v1: blobs.
func DecryptSecret(key []byte, stored string) (string, error) {
	if stored == "" || !IsEncrypted(stored) {
		return stored, nil
	}
	c, err := NewDataCipher(key, AlgAES256GCM)
	if err != nil {
		return "", err
	}
	return c.DecryptString(stored)
}
