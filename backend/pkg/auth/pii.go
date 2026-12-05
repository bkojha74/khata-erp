package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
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

const secretBoxPrefix = "enc:v1:"

// EncryptSecret encrypts sensitive fields at rest (e.g., TOTP MFA seeds) using AES-256-GCM.
func EncryptSecret(key []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(key) == 0 {
		return plaintext, nil
	}
	k := sha256.Sum256(key)
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return secretBoxPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecryptSecret decrypts an AES-256-GCM secret produced by EncryptSecret,
// preserving backwards compatibility for legacy unencrypted values.
func DecryptSecret(key []byte, stored string) (string, error) {
	if stored == "" || !strings.HasPrefix(stored, secretBoxPrefix) {
		return stored, nil
	}
	if len(key) == 0 {
		return "", errors.New("decryption key required")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(stored, secretBoxPrefix))
	if err != nil {
		return "", err
	}
	k := sha256.Sum256(key)
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("malformed ciphertext")
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
