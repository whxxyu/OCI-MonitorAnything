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

const (
	totpPeriod = 30
	totpDigits = 6
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret generates a 160-bit cryptographically random Base32 TOTP secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(buf), nil
}

// NormalizeTOTPSecret uppercases and strips whitespace/hyphens/padding from a Base32 secret.
func NormalizeTOTPSecret(secret string) string {
	s := strings.ToUpper(strings.TrimSpace(secret))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.TrimRight(s, "=")
	return s
}

// ComputeTOTP computes an RFC 6238 / RFC 4226 6-digit HMAC-SHA1 TOTP code for a given time step counter.
func ComputeTOTP(secret string, counter uint64) (string, error) {
	key, err := base32NoPad.DecodeString(NormalizeTOTPSecret(secret))
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("invalid totp secret")
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", code%1_000_000), nil
}

// VerifyTOTP validates a 6-digit TOTP code against the given secret with +-1 step (+-30s) clock skew tolerance.
func VerifyTOTP(secret, code string, now time.Time) bool {
	clean := strings.TrimSpace(code)
	clean = strings.ReplaceAll(clean, " ", "")
	clean = strings.ReplaceAll(clean, "-", "")
	if len(clean) != totpDigits {
		return false
	}
	for i := 0; i < len(clean); i++ {
		if clean[i] < '0' || clean[i] > '9' {
			return false
		}
	}
	step := now.UTC().Unix() / totpPeriod
	for delta := int64(-1); delta <= 1; delta++ {
		c := step + delta
		if c < 0 {
			continue
		}
		expected, err := ComputeTOTP(secret, uint64(c))
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(clean), []byte(expected)) == 1 {
			return true
		}
	}
	return false
}

// OTPAuthURI builds a standard otpauth://totp URI compatible with Google Authenticator, Authy, Bitwarden, and Apple Passwords.
func OTPAuthURI(issuer, account, secret string) string {
	iss := strings.TrimSpace(issuer)
	if iss == "" {
		iss = "OCI-MonitorAnything"
	}
	acc := strings.TrimSpace(account)
	if acc == "" {
		acc = "admin"
	}
	sec := NormalizeTOTPSecret(secret)
	label := url.PathEscape(iss + ":" + acc)
	q := url.Values{}
	q.Set("secret", sec)
	q.Set("issuer", iss)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}
