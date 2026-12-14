package auth

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"oci-monitor-anything/internal/store"
)

func TestClientIPTrustedProxy(t *testing.T) {
	// 1. Direct public peer trying to spoof CF-Connecting-IP / X-Forwarded-For must be ignored
	rPublic := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	rPublic.RemoteAddr = "198.51.100.42:54321"
	rPublic.Header.Set("CF-Connecting-IP", "203.0.113.99")
	rPublic.Header.Set("X-Forwarded-For", "203.0.113.88")
	if got := ClientIP(rPublic); got != "198.51.100.42" {
		t.Fatalf("expected direct public IP 198.51.100.42 (ignore spoofed headers), got %s", got)
	}

	// 2. Trusted loopback reverse proxy (Nginx) honors CF-Connecting-IP
	rLocal := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	rLocal.RemoteAddr = "127.0.0.1:41234"
	rLocal.Header.Set("CF-Connecting-IP", "203.0.113.77")
	if got := ClientIP(rLocal); got != "203.0.113.77" {
		t.Fatalf("expected trusted proxy CF-Connecting-IP 203.0.113.77, got %s", got)
	}

	// 3. Trusted Docker bridge proxy honors X-Forwarded-For
	rDocker := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	rDocker.RemoteAddr = "172.18.0.2:39000"
	rDocker.Header.Set("X-Forwarded-For", "203.0.113.55, 172.18.0.2")
	if got := ClientIP(rDocker); got != "203.0.113.55" {
		t.Fatalf("expected trusted Docker XFF 203.0.113.55, got %s", got)
	}
}

func TestSessionTokenHashedAtRest(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	mgr := NewManager(st, "admin", "secret", false)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:12345"

	rawToken, err := mgr.IssueSession(rec, req, "admin")
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}
	if rawToken == "" || strings.HasPrefix(rawToken, "sha256:") {
		t.Fatalf("unexpected raw cookie token: %q", rawToken)
	}

	// Raw token must NOT be stored in plaintext in SQLite
	if _, ok := st.ValidateSession(rawToken); ok {
		t.Fatal("raw session token was stored in plaintext in SQLite!")
	}
	// Hashed token MUST exist in SQLite
	if user, ok := st.ValidateSession(hashSessionToken(rawToken)); !ok || user != "admin" {
		t.Fatalf("expected hashed session token for admin in SQLite")
	}

	// CurrentUser validates cookie seamlessly
	authedReq := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	authedReq.AddCookie(&http.Cookie{Name: CookieName, Value: rawToken})
	if user, ok := mgr.CurrentUser(authedReq); !ok || user != "admin" {
		t.Fatalf("CurrentUser failed with issued cookie")
	}

	// ClearSession revokes hashed session
	recOut := httptest.NewRecorder()
	mgr.ClearSession(recOut, authedReq)
	if _, ok := mgr.CurrentUser(authedReq); ok {
		t.Fatal("session still valid after ClearSession")
	}
}

func TestPBKDF2PasswordOverrideAndReset(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "auth-pw.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	mgr := NewManager(st, "admin", "env-initial-pass", false)
	if !mgr.VerifyCredentials("admin", "env-initial-pass") {
		t.Fatal("env password should verify before override")
	}
	if mgr.HasPasswordOverride() {
		t.Fatal("expected no password override initially")
	}

	// Reject short password & wrong current password
	if err := mgr.ChangePassword("wrong", "new-strong-password"); err == nil {
		t.Fatal("expected error for wrong current password")
	}
	if err := mgr.ChangePassword("env-initial-pass", "short"); err == nil {
		t.Fatal("expected error for short new password")
	}

	// Valid change stores PBKDF2 hash (not plaintext) and overrides env password
	if err := mgr.ChangePassword("env-initial-pass", "super-secure-2026"); err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	if !mgr.HasPasswordOverride() {
		t.Fatal("expected HasPasswordOverride=true")
	}
	raw, _ := st.GetSetting(PasswordSettingKey)
	if !strings.HasPrefix(raw, "pbkdf2-sha256:") || strings.Contains(raw, "super-secure-2026") {
		t.Fatalf("password hash malformed or plaintext: %q", raw)
	}
	if mgr.VerifyCredentials("admin", "env-initial-pass") {
		t.Fatal("old env password must not verify while override is active")
	}
	if !mgr.VerifyCredentials("admin", "super-secure-2026") {
		t.Fatal("new PBKDF2 password failed verification")
	}

	// CLI --reset-password recovery reverts back to env password
	if err := mgr.ResetPasswordOverride(); err != nil {
		t.Fatalf("ResetPasswordOverride: %v", err)
	}
	if !mgr.VerifyCredentials("admin", "env-initial-pass") {
		t.Fatal("env password must work again after ResetPasswordOverride")
	}
}
