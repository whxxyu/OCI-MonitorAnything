package geoip

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"oci-monitor-anything/internal/protocol"
)

func TestIsPublicIPFiltering(t *testing.T) {
	priv := []string{"", "local", "127.0.0.1", "10.0.0.5", "192.168.1.10", "172.16.0.9", "100.64.1.2", "169.254.169.254", "203.0.113.10"}
	for _, ip := range priv {
		if _, ok := IsPublicIP(ip); ok {
			t.Fatalf("expected non-public rejection for %q", ip)
		}
	}
	if got, ok := IsPublicIP("1.1.1.1:54321"); !ok || got != "1.1.1.1" {
		t.Fatalf("expected public IP 1.1.1.1, got %q (%v)", got, ok)
	}
}

func TestResolverCacheAndEnrich(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"country":"Indonesia","country_code":"ID","city":"Jakarta","connection":{"isp":"Telkom"}}`))
	}))
	defer srv.Close()

	res := NewResolver(false)
	res.endpointBase = srv.URL + "/"

	sessions := []protocol.SSHSession{
		{User: "ubuntu", TTY: "pts/0", From: "8.8.8.8", LoginTime: "20:00"},
		{User: "root", TTY: "pts/1", From: "127.0.0.1", LoginTime: "20:01"},
	}
	enriched := res.EnrichSSHSessions(context.Background(), sessions)
	if enriched[0].CountryCode != "ID" || enriched[0].City != "Jakarta" || enriched[0].ISP != "Telkom" {
		t.Fatalf("unexpected enriched session: %+v", enriched[0])
	}
	if enriched[1].CountryCode != "" {
		t.Fatalf("private IP should not be enriched: %+v", enriched[1])
	}
	// Second lookup must hit cache (still 1 HTTP call total)
	_ = res.EnrichSSHSessions(context.Background(), sessions)
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 1 cached HTTP hit, got %d", hits)
	}
}
