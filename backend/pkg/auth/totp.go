package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// GenerateTOTPSecret creates a random Base32-encoded 160-bit RFC 6238 secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// BuildOTPAuthURI creates an authenticator-app QR provisioning URI.
func BuildOTPAuthURI(issuer, account, secretBase32 string) string {
	return fmt.Sprintf(
		"otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=30",
		url.PathEscape(issuer),
		url.PathEscape(account),
		url.QueryEscape(secretBase32),
		url.QueryEscape(issuer),
	)
}

// TOTPCode computes the 6-digit RFC 6238 code at timestamp t.
func TOTPCode(secretBase32 string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secretBase32)))
	if err != nil {
		return "", err
	}
	counter := uint64(t.UTC().Unix() / 30)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	codeInt := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", codeInt%1000000), nil
}

// VerifyTOTP checks a 6-digit TOTP code allowing ±1 30s clock-skew step.
func VerifyTOTP(secretBase32, code string, now time.Time) bool {
	ok, _ := VerifyTOTPWithStep(secretBase32, code, now)
	return ok
}

// VerifyTOTPWithStep verifies a 6-digit TOTP code and returns the matched 30-second time step.
func VerifyTOTPWithStep(secretBase32, code string, now time.Time) (bool, int64) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false, 0
	}
	for _, delta := range []time.Duration{-30 * time.Second, 0, 30 * time.Second} {
		ts := now.Add(delta)
		expected, err := TOTPCode(secretBase32, ts)
		if err != nil {
			return false, 0
		}
		if subtle.ConstantTimeCompare([]byte(code), []byte(expected)) == 1 {
			return true, ts.UTC().Unix() / 30
		}
	}
	return false, 0
}
