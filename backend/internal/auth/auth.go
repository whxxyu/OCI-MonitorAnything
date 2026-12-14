package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"oci-monitor-anything/internal/store"
)

const CookieName = "oci_noc_session"

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func isTrustedProxy(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

type Manager struct {
	username        string
	password        string
	cookieSecure    bool
	redactSessionIP bool
	sessionTTL      time.Duration
	store           *store.Store

	mu       sync.Mutex
	attempts map[string][]time.Time
}

func NewManager(st *store.Store, username, password string, cookieSecure bool) *Manager {
	return &Manager{
		username:     username,
		password:     password,
		cookieSecure: cookieSecure,
		sessionTTL:   7 * 24 * time.Hour,
		store:        st,
		attempts:     make(map[string][]time.Time),
	}
}

func (m *Manager) SetSessionTTL(d time.Duration) {
	if d > 0 {
		m.sessionTTL = d
	}
}

func (m *Manager) SetRedactSessionIP(redact bool) {
	m.redactSessionIP = redact
}

func ClientIP(r *http.Request) string {
	remoteHost := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		remoteHost = host
	}
	remoteIP := net.ParseIP(strings.TrimSpace(remoteHost))

	// Only trust reverse-proxy headers when the direct TCP peer is loopback or private bridge (e.g. Nginx/Caddy/Docker)
	if isTrustedProxy(remoteIP) {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			if ip := net.ParseIP(cf); ip != nil {
				return ip.String()
			}
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for _, p := range parts {
				if ip := net.ParseIP(strings.TrimSpace(p)); ip != nil {
					return ip.String()
				}
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if ip := net.ParseIP(xri); ip != nil {
				return ip.String()
			}
		}
	}
	if remoteIP != nil {
		return remoteIP.String()
	}
	return remoteHost
}

func (m *Manager) CheckRateLimit(ip string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-5 * time.Minute)
	if len(m.attempts) > 4096 {
		for k, list := range m.attempts {
			kept := list[:0]
			for _, ts := range list {
				if ts.After(cutoff) {
					kept = append(kept, ts)
				}
			}
			if len(kept) == 0 {
				delete(m.attempts, k)
			} else {
				m.attempts[k] = kept
			}
		}
	}
	recent := m.attempts[ip][:0]
	for _, ts := range m.attempts[ip] {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	if len(recent) == 0 {
		delete(m.attempts, ip)
		return true
	}
	m.attempts[ip] = recent
	return len(recent) < 12
}

func (m *Manager) RecordFailure(ip string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attempts[ip] = append(m.attempts[ip], time.Now())
}

func (m *Manager) VerifyCredentials(user, pass string) bool {
	uOK := subtle.ConstantTimeCompare([]byte(user), []byte(m.username)) == 1
	pOK := subtle.ConstantTimeCompare([]byte(pass), []byte(m.password)) == 1
	return uOK && pOK
}

func (m *Manager) IssueSession(w http.ResponseWriter, r *http.Request, user string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	exp := time.Now().Add(m.sessionTTL)
	ip := ClientIP(r)
	ua := r.UserAgent()
	if m.redactSessionIP {
		ip = "demo"
		ua = "demo"
	}
	if err := m.store.CreateSession(hashSessionToken(token), user, ip, ua, exp.Unix()); err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		MaxAge:   int(m.sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	return token, nil
}

func (m *Manager) ClearSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		_ = m.store.DeleteSession(hashSessionToken(c.Value))
		_ = m.store.DeleteSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (m *Manager) CurrentUser(r *http.Request) (string, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	if user, ok := m.store.ValidateSession(hashSessionToken(c.Value)); ok {
		return user, true
	}
	// Seamless fallback for pre-existing sessions issued before SHA-256 hashing upgrade
	return m.store.ValidateSession(c.Value)
}
