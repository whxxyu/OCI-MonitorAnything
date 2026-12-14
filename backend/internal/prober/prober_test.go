package prober

import (
	"net"
	"testing"
)

func TestSSRFGuardBlockedTargets(t *testing.T) {
	t.Setenv("PROBER_ALLOW_PRIVATE", "")
	blocked := []string{
		"http://169.254.169.254/opc/v2/instance/",
		"http://127.0.0.1:9105/api/healthz",
		"http://localhost:9105/",
		"http://10.0.0.1/admin",
		"http://172.16.5.4/",
		"http://192.168.1.1/",
		"http://100.64.0.1/",
		"http://[::1]:9105/",
		"https://user:pass@example.com/",
		"file:///etc/passwd",
	}
	for _, u := range blocked {
		if err := ValidateTargetURL(u); err == nil {
			t.Errorf("expected SSRF guard to block %q, but it was allowed", u)
		}
	}

	// Public literal IPs must be allowed
	allowed := []string{
		"https://1.1.1.1/",
		"https://8.8.8.8/",
	}
	for _, u := range allowed {
		if err := ValidateTargetURL(u); err != nil {
			t.Errorf("expected public target %q to be allowed, got error: %v", u, err)
		}
	}
}

func TestIsBlockedIP(t *testing.T) {
	cases := []struct {
		ip      string
		blocked bool
	}{
		{"169.254.169.254", true},
		{"127.0.0.1", true},
		{"10.0.0.5", true},
		{"172.20.0.1", true},
		{"192.168.0.10", true},
		{"100.64.1.2", true},
		{"::1", true},
		{"fe80::1", true},
		{"1.1.1.1", false},
		{"203.0.113.10", false},
	}
	for _, tc := range cases {
		got := isBlockedIP(net.ParseIP(tc.ip))
		if got != tc.blocked {
			t.Errorf("isBlockedIP(%s) = %v, want %v", tc.ip, got, tc.blocked)
		}
	}
}
