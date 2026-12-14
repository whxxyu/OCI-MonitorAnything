package geoip

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"oci-monitor-anything/internal/protocol"
)

const (
	defaultEndpointBase = "https://ipwho.is/"
	cacheTTL            = 24 * time.Hour
	maxCacheEntries     = 2048
)

// Info holds lightweight GeoIP details for a public IP address.
type Info struct {
	Country     string
	CountryCode string
	City        string
	ISP         string
}

type cacheEntry struct {
	info      Info
	expiresAt time.Time
}

// Resolver performs cached, non-blocking public IP geolocation using pure Go stdlib.
type Resolver struct {
	endpointBase string
	disabled     bool
	client       *http.Client

	mu    sync.RWMutex
	cache map[string]cacheEntry
}

func NewResolver(disabled bool) *Resolver {
	return &Resolver{
		endpointBase: defaultEndpointBase,
		disabled:     disabled,
		client:       &http.Client{Timeout: 2500 * time.Millisecond},
		cache:        make(map[string]cacheEntry),
	}
}

// IsPublicIP reports whether raw parses as a globally routable public IP (excluding loopback, RFC1918, CGNAT, link-local).
func IsPublicIP(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || strings.EqualFold(s, "local") {
		return "", false
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[]")
	ip := net.ParseIP(s)
	if ip == nil {
		return "", false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return "", false
	}
	// Exclude CGNAT 100.64.0.0/10 & RFC 5737 TEST-NET documentation ranges
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return "", false
		}
		if (ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 2) ||
			(ip4[0] == 198 && ip4[1] == 51 && ip4[2] == 100) ||
			(ip4[0] == 203 && ip4[1] == 0 && ip4[2] == 113) {
			return "", false
		}
	}
	return ip.String(), true
}

// Lookup resolves GeoIP info for a public IP with 24h in-memory caching.
func (r *Resolver) Lookup(ctx context.Context, rawIP string) (Info, bool) {
	if r == nil || r.disabled {
		return Info{}, false
	}
	ip, ok := IsPublicIP(rawIP)
	if !ok {
		return Info{}, false
	}

	now := time.Now()
	r.mu.RLock()
	ent, found := r.cache[ip]
	r.mu.RUnlock()
	if found && now.Before(ent.expiresAt) {
		return ent.info, ent.info.Country != "" || ent.info.CountryCode != ""
	}

	reqCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, r.endpointBase+ip, nil)
	if err != nil {
		return Info{}, false
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OCI-MonitorAnything/1.1")

	resp, err := r.client.Do(req)
	if err != nil {
		return Info{}, false
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return Info{}, false
	}

	var parsed struct {
		Success     bool   `json:"success"`
		Country     string `json:"country"`
		CountryCode string `json:"country_code"`
		City        string `json:"city"`
		Connection  struct {
			ISP string `json:"isp"`
		} `json:"connection"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&parsed); err != nil || !parsed.Success {
		return Info{}, false
	}
	info := Info{
		Country:     strings.TrimSpace(parsed.Country),
		CountryCode: strings.ToUpper(strings.TrimSpace(parsed.CountryCode)),
		City:        strings.TrimSpace(parsed.City),
		ISP:         strings.TrimSpace(parsed.Connection.ISP),
	}

	r.mu.Lock()
	if len(r.cache) >= maxCacheEntries {
		for k, v := range r.cache {
			if now.After(v.expiresAt) {
				delete(r.cache, k)
			}
		}
		if len(r.cache) >= maxCacheEntries {
			r.cache = make(map[string]cacheEntry)
		}
	}
	r.cache[ip] = cacheEntry{info: info, expiresAt: now.Add(cacheTTL)}
	r.mu.Unlock()
	return info, info.Country != "" || info.CountryCode != ""
}

// EnrichSSHSessions populates Country, CountryCode, City, and ISP on public SSH session IPs.
func (r *Resolver) EnrichSSHSessions(ctx context.Context, sessions []protocol.SSHSession) []protocol.SSHSession {
	if r == nil || r.disabled || len(sessions) == 0 {
		return sessions
	}
	out := make([]protocol.SSHSession, len(sessions))
	copy(out, sessions)
	for i := range out {
		if out[i].CountryCode != "" {
			continue
		}
		if info, ok := r.Lookup(ctx, out[i].From); ok {
			out[i].Country = info.Country
			out[i].CountryCode = info.CountryCode
			out[i].City = info.City
			out[i].ISP = info.ISP
		}
	}
	return out
}
