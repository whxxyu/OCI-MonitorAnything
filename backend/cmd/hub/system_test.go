package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oci-monitor-anything/internal/alert"
	"oci-monitor-anything/internal/auth"
	"oci-monitor-anything/internal/config"
	"oci-monitor-anything/internal/geoip"
	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
	"oci-monitor-anything/internal/telegram"
	"oci-monitor-anything/internal/webhook"
	"oci-monitor-anything/internal/webpush"
)

func newTestHub(t *testing.T, demoMode bool) *Hub {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "hub-test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.HubConfig{
		AppName:       "OCI-MonitorAnything",
		PanelUser:     "admin",
		PanelPassword: "initial-password",
		Timezone:      "UTC",
		Location:      time.UTC,
		Lang:          "en",
		DemoMode:      demoMode,
	}
	telegram.Configure(telegram.RuntimeConfig{
		AppName:      cfg.AppName,
		Lang:         "en",
		Location:     time.UTC,
		DailyHour:    8,
		DailyEnabled: true,
	})
	tgClient := telegram.NewClient("", "")
	eng := alert.NewEngine(st, tgClient, false)
	var wp *webpush.Service
	if !demoMode {
		wp, _ = webpush.NewService(st, "")
	}
	h := &Hub{
		cfg:         cfg,
		store:       st,
		auth:        auth.NewManager(st, cfg.PanelUser, cfg.PanelPassword, false),
		alerts:      eng,
		webpush:     wp,
		webhooks:    webhook.NewDispatcher(),
		geoip:       geoip.NewResolver(demoMode),
		startedAt:   time.Now().Add(-2 * time.Minute),
		live:        make(map[string]*NodeLiveCache),
		agents:      make(map[string]*AgentConn),
		pending:     make(map[string]chan protocol.WSMessage),
		peerHistory: make(map[string][]float64),
		sseClients:  make(map[chan []byte]struct{}),
	}
	h.tgBot = telegram.NewBot(tgClient, h, 8, true)
	return h
}

func TestIsNewerSemver(t *testing.T) {
	cases := []struct {
		latest, cur string
		want        bool
	}{
		{"1.1.0", "1.0.0", true},
		{"v1.0.10", "1.0.2", true},
		{"2.0.0", "1.9.9", true},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "1.1.0", false},
		{"1.1.0-rc1", "1.0.0", true},
		{"invalid", "1.0.0", false},
	}
	for _, tc := range cases {
		if got := isNewerSemver(tc.latest, tc.cur); got != tc.want {
			t.Errorf("isNewerSemver(%q, %q) = %v, want %v", tc.latest, tc.cur, got, tc.want)
		}
	}
}

func TestDiagnosticZeroLeakSanitization(t *testing.T) {
	h := newTestHub(t, false)
	_ = h.store.UpsertNode(protocol.NodeMeta{
		ID:            "secret-host-prod",
		Name:          "secret-host-prod",
		Region:        "ap-batam-1",
		TenancyOCID:   "ocid1.tenancy.oc1..aaaaaaaasecrettenancy",
		InstanceOCID:  "ocid1.instance.oc1..aaaaaaaasecretinstance",
		PublicIP:      "198.51.100.77",
		Shape:         "VM.Standard.A1.Flex",
		OS:            "Ubuntu 24.04",
		Arch:          "arm64",
		CPUCores:      4,
		RAMTotalBytes: 24 << 30,
		AgentVersion:  "1.0.0",
	}, time.Now().Unix())
	_, _ = h.store.CreateProbe(protocol.ProbeConfig{
		Name:     "Private Portal",
		URL:      "https://private-internal.example.org/secret",
		Category: "app",
		Enabled:  true,
	})

	req := httptest.NewRequest(http.MethodGet, "/api/system/diagnostic", nil)
	rec := httptest.NewRecorder()
	h.handleSystemDiagnostic(rec, req, "admin")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	forbidden := []string{
		"198.51.100.77",
		"ocid1.tenancy",
		"ocid1.instance",
		"secret-host-prod",
		"private-internal.example.org",
		"initial-password",
	}
	for _, bad := range forbidden {
		if strings.Contains(body, bad) {
			t.Fatalf("diagnostic bundle leaked sensitive string %q!\nBody: %s", bad, body)
		}
	}
	if !strings.Contains(body, "ap-batam-1") || !strings.Contains(body, "node-1") {
		t.Fatalf("expected sanitized region/slot info in diagnostic bundle: %s", body)
	}
}

func TestConfigExportImportSSRFAndDemoImmutability(t *testing.T) {
	h := newTestHub(t, false)
	// Export config
	recExp := httptest.NewRecorder()
	h.handleSystemExport(recExp, httptest.NewRequest(http.MethodGet, "/api/system/export", nil), "admin")
	if recExp.Code != http.StatusOK {
		t.Fatalf("export failed: %d", recExp.Code)
	}
	if strings.Contains(recExp.Body.String(), "initial-password") {
		t.Fatal("export leaked panel password")
	}

	// Import with 1 valid public URL + 1 SSRF localhost URL -> SSRF must be rejected!
	impPayload := map[string]interface{}{
		"schema_version": 1,
		"settings": map[string]interface{}{
			"app_name":       "MyOCI-NOC",
			"default_lang":   "id",
			"timezone":       "Asia/Jakarta",
			"alert_ram_warn": 88,
			"alert_ram_crit": 94,
			"alert_ssl_days": 21,
		},
		"probes": []map[string]interface{}{
			{"name": "Local Metadata SSRF", "url": "http://169.254.169.254/opc/v2/instance/", "category": "app"},
			{"name": "Loopback SSRF", "url": "http://127.0.0.1:9105/api/healthz", "category": "app"},
		},
	}
	raw, _ := json.Marshal(impPayload)
	recImp := httptest.NewRecorder()
	h.handleSystemImport(recImp, httptest.NewRequest(http.MethodPost, "/api/system/import", bytes.NewReader(raw)), "admin")
	if recImp.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", recImp.Code, recImp.Body.String())
	}
	var impRes struct {
		ImportedProbes int `json:"imported_probes"`
		RejectedProbes int `json:"rejected_probes"`
	}
	_ = json.Unmarshal(recImp.Body.Bytes(), &impRes)
	if impRes.ImportedProbes != 0 || impRes.RejectedProbes != 2 {
		t.Fatalf("expected 0 imported / 2 SSRF rejected, got %+v", impRes)
	}
	if h.runtimeAppName() != "MyOCI-NOC" {
		t.Fatalf("expected app_name updated to MyOCI-NOC, got %s", h.runtimeAppName())
	}
	if th := h.alerts.Thresholds(); th.RAMWarn != 88 || th.SSLDays != 21 {
		t.Fatalf("thresholds not updated: %+v", th)
	}

	// Demo mode immutability checks: backup 403, settings & password simulated with zero DB mutation
	dh := newTestHub(t, true)
	recBak := httptest.NewRecorder()
	dh.handleSystemBackup(recBak, httptest.NewRequest(http.MethodGet, "/api/system/backup.db", nil), "admin")
	if recBak.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for backup in demo mode, got %d", recBak.Code)
	}
	pwReq := httptest.NewRequest(http.MethodPost, "/api/auth/password", strings.NewReader(`{"current_password":"demo","new_password":"hacked-password-123"}`))
	recPw := httptest.NewRecorder()
	dh.handleChangePassword(recPw, pwReq, "admin")
	if recPw.Code != http.StatusOK || dh.auth.HasPasswordOverride() {
		t.Fatalf("demo mode must simulate password change without DB write: code=%d override=%v", recPw.Code, dh.auth.HasPasswordOverride())
	}
	setReq := httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(`{"app_name":"HackedDemo"}`))
	recSet := httptest.NewRecorder()
	dh.handleSettingsFull(recSet, setReq, "admin")
	if recSet.Code != http.StatusOK || dh.runtimeAppName() != "OCI-MonitorAnything" {
		t.Fatalf("demo mode mutated app_name: %s", dh.runtimeAppName())
	}
}

func TestHotSQLiteBackup(t *testing.T) {
	h := newTestHub(t, false)
	rec := httptest.NewRecorder()
	h.handleSystemBackup(rec, httptest.NewRequest(http.MethodGet, "/api/system/backup.db", nil), "admin")
	if rec.Code != http.StatusOK {
		t.Fatalf("backup failed: %d %s", rec.Code, rec.Body.String())
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("SQLite format 3\x00")) {
		t.Fatalf("backup response is not a valid SQLite 3 database header")
	}
}
