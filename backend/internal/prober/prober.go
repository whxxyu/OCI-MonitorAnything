package prober

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
)

var cgnatCIDR = func() *net.IPNet {
	_, n, _ := net.ParseCIDR("100.64.0.0/10")
	return n
}()

func allowPrivateProbes() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("PROBER_ALLOW_PRIVATE")))
	return v == "1" || v == "true" || v == "yes"
}

// isBlockedIP prevents SSRF to loopback, RFC1918 private networks, link-local / OCI IMDSv2 (169.254.169.254), and CGNAT.
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if cgnatCIDR != nil && cgnatCIDR.Contains(ip) {
		return true
	}
	return false
}

// ValidateTargetURL checks that a probe URL uses http(s) and does not target private/loopback/cloud-metadata addresses.
func ValidateTargetURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("only http:// and https:// URLs are allowed")
	}
	if u.User != nil {
		return fmt.Errorf("URLs with embedded credentials are not allowed")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return fmt.Errorf("URL host is required")
	}
	if allowPrivateProbes() {
		return nil
	}
	low := strings.ToLower(host)
	if low == "localhost" || strings.HasSuffix(low, ".localhost") || strings.HasSuffix(low, ".internal") || low == "metadata.google.internal" {
		return fmt.Errorf("private/local host %q is blocked by SSRF guard", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return fmt.Errorf("private/metadata IP %s is blocked by SSRF guard", ip.String())
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil // allow creation if DNS is temporarily slow; DialContext will re-verify before connecting
	}
	for _, a := range addrs {
		if isBlockedIP(a.IP) {
			return fmt.Errorf("host %q resolves to blocked private/metadata IP %s", host, a.IP.String())
		}
	}
	return nil
}

type Prober struct {
	store  *store.Store
	client *http.Client
	mu     sync.Mutex
	onDone func([]protocol.ProbeView)
}

func New(st *store.Store, onDone func([]protocol.ProbeView)) *Prober {
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 0,
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if allowPrivateProbes() {
				return dialer.DialContext(ctx, network, addr)
			}
			if ip := net.ParseIP(host); ip != nil {
				if isBlockedIP(ip) {
					return nil, fmt.Errorf("blocked private/metadata IP %s (SSRF guard)", ip.String())
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("dns lookup failed for %s: %w", host, err)
			}
			var safeIP net.IP
			for _, a := range ips {
				if isBlockedIP(a.IP) {
					return nil, fmt.Errorf("blocked resolved private/metadata IP %s for %s (SSRF guard)", a.IP.String(), host)
				}
				if safeIP == nil {
					safeIP = a.IP
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	return &Prober{
		store: st,
		client: &http.Client{
			Transport: tr,
			Timeout:   12 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return http.ErrUseLastResponse
				}
				if err := ValidateTargetURL(req.URL.String()); err != nil {
					return err
				}
				return nil
			},
		},
		onDone: onDone,
	}
}

// DefaultProbes returns initial probes from explicit config, or a single self-health probe when PORTAL_URL is a valid public URL.
func DefaultProbes(portalURL string, configured []protocol.ProbeConfig) []protocol.ProbeConfig {
	if len(configured) > 0 {
		return configured
	}
	if portalURL != "" && len(portalURL) > 8 && ValidateTargetURL(portalURL) == nil {
		return []protocol.ProbeConfig{
			{Name: "OCI-MonitorAnything", URL: strings.TrimRight(portalURL, "/") + "/api/healthz", NodeHint: "", Category: "ops", Enabled: true},
		}
	}
	return nil
}

func (p *Prober) Start(ctx context.Context, interval time.Duration) {
	go func() {
		time.Sleep(3 * time.Second)
		p.RunOnce(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.RunOnce(ctx)
			}
		}
	}()
}

func (p *Prober) RunOnce(ctx context.Context) ([]protocol.ProbeView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	probes, err := p.store.ListProbes()
	if err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, cfg := range probes {
		if !cfg.Enabled {
			continue
		}
		wg.Add(1)
		go func(c protocol.ProbeConfig) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res := p.checkOne(ctx, c)
			_ = p.store.InsertProbeResult(res)
		}(cfg)
	}
	wg.Wait()

	views, err := p.store.ListProbeViews()
	if err == nil && p.onDone != nil {
		p.onDone(views)
	}
	return views, err
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	default:
		return "TLS"
	}
}

func (p *Prober) checkOne(ctx context.Context, cfg protocol.ProbeConfig) protocol.ProbeResult {
	now := time.Now()
	res := protocol.ProbeResult{
		ProbeID: cfg.ID,
		TS:      now.Unix(),
	}
	reqCtx, cancel := context.WithTimeout(ctx, 11*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cfg.URL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 OCI-MonitorAnything/1.0")
	req.Header.Set("Accept", "text/html,application/json,*/*;q=0.8")

	resp, err := p.client.Do(req)
	res.TTFBMs = time.Since(now).Milliseconds()
	if err != nil {
		res.Error = fmt.Sprintf("%v", err)
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	res.StatusCode = resp.StatusCode
	// Consider 2xx, 3xx, 401 (auth-protected), and 404 on webhook-only endpoints healthy
	res.OK = (resp.StatusCode >= 200 && resp.StatusCode < 400) ||
		resp.StatusCode == 401 ||
		(cfg.Category == "webhook" && resp.StatusCode == 404)
	if !res.OK {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	if resp.TLS != nil {
		res.TLSVersion = tlsVersionName(resp.TLS.Version)
		if len(resp.TLS.PeerCertificates) > 0 {
			cert := resp.TLS.PeerCertificates[0]
			days := int(time.Until(cert.NotAfter).Hours() / 24)
			res.SSLDaysLeft = &days
			if cert.Issuer.CommonName != "" {
				res.SSLIssuer = cert.Issuer.CommonName
			} else if len(cert.Issuer.Organization) > 0 {
				res.SSLIssuer = cert.Issuer.Organization[0]
			}
		}
	}
	return res
}
