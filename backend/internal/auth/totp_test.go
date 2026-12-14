package auth

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestComputeTOTP_RFC4226Vectors(t *testing.T) {
	// Official RFC 4226 / RFC 6238 ASCII test secret: "12345678901234567890"
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	want := []string{
		"755224", "287082", "359152", "969429", "338314",
		"254676", "287922", "162583", "399871", "520489",
	}
	for i, w := range want {
		got, err := ComputeTOTP(secret, uint64(i))
		if err != nil {
			t.Fatalf("counter %d error: %v", i, err)
		}
		if got != w {
			t.Fatalf("counter %d: got %s, want %s", i, got, w)
		}
	}
}

func TestVerifyTOTP_WindowAndRejects(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if len(secret) != 32 {
		t.Fatalf("expected 32-char base32 secret, got %d (%s)", len(secret), secret)
	}

	now := time.Unix(1797231000, 0).UTC()
	step := uint64(now.Unix() / 30)
	cur, _ := ComputeTOTP(secret, step)
	prev, _ := ComputeTOTP(secret, step-1)
	next, _ := ComputeTOTP(secret, step+1)
	old, _ := ComputeTOTP(secret, step-3)

	if !VerifyTOTP(secret, cur, now) {
		t.Fatal("expected current code to verify")
	}
	if !VerifyTOTP(secret, cur[:3]+" "+cur[3:], now) {
		t.Fatal("expected spaced code to verify")
	}
	if !VerifyTOTP(secret, prev, now) {
		t.Fatal("expected previous step code (+-30s skew) to verify")
	}
	if !VerifyTOTP(secret, next, now) {
		t.Fatal("expected next step code (+-30s skew) to verify")
	}
	if VerifyTOTP(secret, old, now) {
		t.Fatal("expected expired code (-90s) to fail")
	}
	if VerifyTOTP(secret, "abcdef", now) || VerifyTOTP(secret, "12345", now) {
		t.Fatal("expected malformed codes to fail")
	}

	uri := OTPAuthURI("OCI-MonitorAnything", "admin", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/OCI-MonitorAnything:admin?") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}
}
