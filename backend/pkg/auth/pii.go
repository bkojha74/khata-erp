package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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
