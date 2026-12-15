package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"

	"oci-monitor-anything/internal/alert"
	"oci-monitor-anything/internal/auth"
	"oci-monitor-anything/internal/config"
	"oci-monitor-anything/internal/demo"
	"oci-monitor-anything/internal/geoip"
	"oci-monitor-anything/internal/prober"
	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
	"oci-monitor-anything/internal/telegram"
	"oci-monitor-anything/internal/webhook"
	"oci-monitor-anything/internal/webpush"
	"oci-monitor-anything/internal/webui"
)

var (
	version = "1.1.0"
	commit  = ""
)

func hubVersion() string {
	return strings.TrimPrefix(strings.TrimSpace(version), "v")
}

func hubCommit() string {
	c := strings.TrimSpace(commit)
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

type NodeLiveCache struct {
	Metric     *protocol.MetricSample     `json:"metric,omitempty"`
	SparkCPU   []float64                  `json:"spark_cpu"`
	SparkRAM   []float64                  `json:"spark_ram"`
	SparkNet   []float64                  `json:"spark_net_mbps"`
	Processes  []protocol.ProcessInfo     `json:"processes"`
	Services   []protocol.ServiceInfo     `json:"services"`
	Containers []protocol.ContainerInfo   `json:"containers"`
	Security   *protocol.SecuritySnapshot `json:"security,omitempty"`
	Connected  bool                       `json:"connected"`
}

type AgentConn struct {
	nodeID      string
	conn        *websocket.Conn
	writeMu     sync.Mutex
	pongMu      sync.Mutex
	pongWaiters map[string]chan time.Time
}

func (a *AgentConn) Send(msg protocol.WSMessage) error {
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	_ = a.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return a.conn.WriteJSON(msg)
}

// PingRTT measures live round-trip latency over the active agent WebSocket tunnel.
// Works even when direct TCP :443/:22 ports are firewalled, behind NAT, or behind Cloudflare Tunnel.
func (a *AgentConn) PingRTT(timeout time.Duration) (float64, bool) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	nonce := randomHex(6)
	ch := make(chan time.Time, 1)

	a.pongMu.Lock()
	if a.pongWaiters == nil {
		a.pongWaiters = make(map[string]chan time.Time)
	}
	a.pongWaiters[nonce] = ch
	a.pongMu.Unlock()

	defer func() {
		a.pongMu.Lock()
		delete(a.pongWaiters, nonce)
		a.pongMu.Unlock()
	}()

	start := time.Now()
	a.writeMu.Lock()
	_ = a.conn.SetWriteDeadline(time.Now().Add(timeout))
	err := a.conn.WriteMessage(websocket.PingMessage, []byte(nonce))
	a.writeMu.Unlock()
	if err != nil {
		return 0, false
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case end := <-ch:
		ms := float64(end.Sub(start).Microseconds()) / 1000.0
		if ms < 0.1 {
			ms = 0.1
		}
		return float64(int(ms*10+0.5)) / 10.0, true
	case <-timer.C:
		return 0, false
	}
}

type Hub struct {
	cfgMu     sync.RWMutex
	cfg       config.HubConfig
	store     *store.Store
	auth      *auth.Manager
	alerts    *alert.Engine
	prober    *prober.Prober
	tgBot     *telegram.Bot
	webpush   *webpush.Service
	webhooks  *webhook.Dispatcher
	geoip     *geoip.Resolver
	embedFS   fs.FS
	startedAt time.Time

	tgOwnerID int64

	updateMu   sync.RWMutex
	updateInfo updateInfo

	liveMu       sync.RWMutex
	live         map[string]*NodeLiveCache
	agents       map[string]*AgentConn
	pending      map[string]chan protocol.WSMessage
	interconnect protocol.InterconnectSnapshot
	peerHistory  map[string][]float64

	sseMu      sync.Mutex
	sseClients map[chan []byte]struct{}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  8192,
	WriteBufferSize: 8192,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func main() {
	demoMode := flag.Bool("demo", false, "Run in standalone demo mode with realistic anonymized OCI telemetry")
	demoNodes := flag.Int("demo-nodes", 2, "Number of simulated OCI nodes in --demo mode (1..10)")
	showVersion := flag.Bool("version", false, "Print Hub version and exit")
	healthCheck := flag.Bool("healthcheck", false, "Check local Hub /api/healthz endpoint and exit 0 if healthy")
	reset2FA := flag.Bool("reset-2fa", false, "Disable 2FA (TOTP) in the SQLite database for emergency recovery and exit")
	resetPassword := flag.Bool("reset-password", false, "Clear Web UI password override in SQLite so PANEL_PASSWORD env is active again and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("oci-ma-hub v%s\n", hubVersion())
		return
	}
	if *resetPassword {
		cfg := config.LoadHub(false, 2)
		st, err := store.Open(cfg.DBPath)
		if err != nil {
			log.Fatalf("open store: %v", err)
		}
		_ = st.DeleteSetting(auth.PasswordSettingKey)
		_ = st.InsertAudit("cli", "127.0.0.1", "auth.password_reset", "panel", "ok", "password override cleared via --reset-password")
		_ = st.Close()
		fmt.Printf("OK: Web UI password override cleared in %s (PANEL_PASSWORD env is active again)\n", cfg.DBPath)
		return
	}
	if *reset2FA {
		cfg := config.LoadHub(false, 2)
		st, err := store.Open(cfg.DBPath)
		if err != nil {
			log.Fatalf("open store: %v", err)
		}
		_ = st.DeleteSetting("totp_enabled")
		_ = st.DeleteSetting("totp_secret")
		_ = st.DeleteSetting("totp_pending_secret")
		_ = st.InsertAudit("cli", "127.0.0.1", "auth.2fa_reset", "panel", "ok", "2FA disabled via --reset-2fa")
		_ = st.Close()
		fmt.Printf("OK: 2FA (TOTP) disabled in %s\n", cfg.DBPath)
		return
	}
	if *healthCheck {
		cfg := config.LoadHub(false, 2)
		host, port, err := net.SplitHostPort(cfg.Bind)
		if err != nil || port == "" {
			port = "9105"
		}
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
		cl := &http.Client{Timeout: 4 * time.Second}
		resp, err := cl.Get("http://" + net.JoinHostPort(host, port) + "/api/healthz")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		_ = resp.Body.Close()
		return
	}

	cfg := config.LoadHub(*demoMode, *demoNodes)
	if cfg.DemoMode {
		cfg.DBPath = filepath.Join(os.TempDir(), fmt.Sprintf("oci-monitor-anything-demo-%d.db", os.Getpid()))
		defer os.Remove(cfg.DBPath)
		if cfg.PanelPassword == "" {
			cfg.PanelPassword = "demo"
		}
		if cfg.AgentToken == "" {
			cfg.AgentToken = "demo-agent-token"
		}
		if cfg.PortalURL == "" {
			cfg.PortalURL = "http://" + cfg.Bind
		}
		if strings.TrimSpace(os.Getenv("COOKIE_SECURE")) == "" {
			cfg.CookieSecure = strings.HasPrefix(cfg.PortalURL, "https://")
		}
		cfg.TGEnabled = false
	} else {
		if cfg.PanelPassword == "" {
			log.Fatal("PANEL_PASSWORD or PANEL_PASSWORD_FILE must be set")
		}
		if cfg.AgentToken == "" {
			log.Fatal("AGENT_TOKEN is required")
		}
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Load persisted runtime settings overrides (branding, timezone, language, daily digest)
	if v, ok := st.GetSetting("app_name"); ok && strings.TrimSpace(v) != "" {
		cfg.AppName = strings.TrimSpace(v)
	}
	if v, ok := st.GetSetting("timezone"); ok && strings.TrimSpace(v) != "" {
		if tzName, loc, err := resolveTimezone(v); err == nil {
			cfg.Timezone = tzName
			cfg.Location = loc
		}
	}
	dailyHour := cfg.TGDailyHour
	dailyEnabled := cfg.TGDailyHour >= 0
	if v, ok := st.GetSetting("daily_digest_hour"); ok {
		if h, err := strconv.Atoi(v); err == nil && h >= 0 && h <= 23 {
			dailyHour = h
		}
	}
	if v, ok := st.GetSetting("daily_digest_enabled"); ok {
		dailyEnabled = v == "1" || v == "true"
	}
	activeLang := cfg.Lang
	if v, ok := st.GetSetting("app_lang"); ok && (v == "en" || v == "id") {
		activeLang = v
	}

	telegram.Configure(telegram.RuntimeConfig{
		AppName:      cfg.AppName,
		PortalURL:    cfg.PortalURL,
		BotUsername:  cfg.TGBotUsername,
		Lang:         activeLang,
		Location:     cfg.Location,
		DailyHour:    dailyHour,
		DailyEnabled: dailyEnabled,
	})

	if !cfg.DemoMode {
		if defs := prober.DefaultProbes(cfg.PortalURL, cfg.DefaultProbes); len(defs) > 0 {
			if err := st.SeedDefaultProbes(defs); err != nil {
				log.Printf("seed probes warning: %v", err)
			}
		}
	}

	embedFS, _ := webui.DistFS()
	tgClient := telegram.NewClient(cfg.TGBotToken, cfg.TGChatID)
	tgOwnerID, _ := strconv.ParseInt(cfg.TGChatID, 10, 64)
	eng := alert.NewEngine(st, tgClient, cfg.TGEnabled)

	var wpSvc *webpush.Service
	if !cfg.DemoMode {
		if svc, err := webpush.NewService(st, ""); err == nil {
			wpSvc = svc
			eng.SetPushHook(func(title, body, severity, nodeID string) {
				pctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				wpSvc.Broadcast(pctx, webpush.NotificationPayload{
					Title:    title,
					Body:     body,
					Severity: severity,
					NodeID:   nodeID,
					Tag:      fmt.Sprintf("oci-ma-%s-%d", nodeID, time.Now().UnixMilli()),
					URL:      "/?tab=security",
				})
			})
		} else {
			log.Printf("[hub] webpush init warning: %v", err)
		}
	}

	wpDispatcher := webhook.NewDispatcher()
	geoResolver := geoip.NewResolver(cfg.DemoMode)

	hub := &Hub{
		cfg:         cfg,
		store:       st,
		auth:        auth.NewManager(st, cfg.PanelUser, cfg.PanelPassword, cfg.CookieSecure),
		alerts:      eng,
		webpush:     wpSvc,
		webhooks:    wpDispatcher,
		geoip:       geoResolver,
		embedFS:     embedFS,
		startedAt:   time.Now(),
		tgOwnerID:   tgOwnerID,
		live:        make(map[string]*NodeLiveCache),
		agents:      make(map[string]*AgentConn),
		pending:     make(map[string]chan protocol.WSMessage),
		peerHistory: make(map[string][]float64),
		sseClients:  make(map[chan []byte]struct{}),
	}
	if !cfg.DemoMode {
		eng.SetWebhookHook(func(evType, severity, nodeID, source, title, detail string, durationSec int64) {
			wctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			wpDispatcher.Broadcast(wctx, st, webhook.Event{
				Type:        evType,
				Severity:    severity,
				NodeID:      nodeID,
				Source:      source,
				Title:       title,
				Detail:      detail,
				AppName:     hub.runtimeAppName(),
				DurationSec: durationSec,
				TS:          time.Now().Unix(),
			})
		})
	}
	hub.prober = prober.New(st, func(views []protocol.ProbeView) {
		hub.alerts.EvaluateProbes(views)
	})
	hub.tgBot = telegram.NewBot(tgClient, hub, dailyHour, dailyEnabled)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if cfg.DemoMode {
		hub.auth.SetSessionTTL(2 * time.Hour)
		hub.auth.SetRedactSessionIP(true)
		metas := demo.Seed(st, cfg.DemoNodes)
		hub.startDemoTicker(ctx, metas)
		log.Printf("[hub] DEMO MODE active (%d simulated nodes, read-only sandbox) — login: %s / %s", len(metas), cfg.PanelUser, cfg.PanelPassword)
	} else {
		hub.prober.Start(ctx, 60*time.Second)
		if cfg.TGEnabled && tgClient.Configured() {
			hub.tgBot.Start(ctx)
		}
		go hub.runBackgroundLoops(ctx)
	}

	mux := http.NewServeMux()
	// Public endpoints
	mux.HandleFunc("/api/healthz", hub.handleHealthz)
	mux.HandleFunc("/api/config", hub.handleConfig)
	mux.HandleFunc("/api/auth/login", hub.handleLogin)
	mux.HandleFunc("/api/auth/telegram", hub.handleTelegramAuth)
	mux.HandleFunc("/api/auth/logout", hub.handleLogout)
	mux.HandleFunc("/api/auth/me", hub.handleMe)
	mux.HandleFunc("/api/agent/ws", hub.handleAgentWS)

	// Authenticated API endpoints
	mux.HandleFunc("/api/auth/2fa", hub.requireAuth(hub.handle2FAStatus))
	mux.HandleFunc("/api/auth/2fa/setup", hub.requireAuth(hub.handle2FASetup))
	mux.HandleFunc("/api/auth/2fa/enable", hub.requireAuth(hub.handle2FAEnable))
	mux.HandleFunc("/api/auth/2fa/disable", hub.requireAuth(hub.handle2FADisable))
	mux.HandleFunc("/api/auth/password", hub.requireAuth(hub.handleChangePassword))
	mux.HandleFunc("/api/overview", hub.requireAuth(hub.handleOverview))
	mux.HandleFunc("/api/stream", hub.requireAuth(hub.handleSSE))
	mux.HandleFunc("/api/settings", hub.requireAuth(hub.handleSettingsFull))
	mux.HandleFunc("/api/system/backup.db", hub.requireAuth(hub.handleSystemBackup))
	mux.HandleFunc("/api/system/export", hub.requireAuth(hub.handleSystemExport))
	mux.HandleFunc("/api/system/import", hub.requireAuth(hub.handleSystemImport))
	mux.HandleFunc("/api/system/diagnostic", hub.requireAuth(hub.handleSystemDiagnostic))
	mux.HandleFunc("/api/system/update", hub.requireAuth(hub.handleSystemUpdate))
	mux.HandleFunc("/api/push/vapid-key", hub.requireAuth(hub.handlePushVAPIDKey))
	mux.HandleFunc("/api/push/subscribe", hub.requireAuth(hub.handlePushSubscribe))
	mux.HandleFunc("/api/push/unsubscribe", hub.requireAuth(hub.handlePushUnsubscribe))
	mux.HandleFunc("/api/push/test", hub.requireAuth(hub.handlePushTest))
	mux.HandleFunc("/api/webhooks", hub.requireAuth(hub.handleWebhooks))
	mux.HandleFunc("/api/webhooks/", hub.requireAuth(hub.handleWebhookItem))
	mux.HandleFunc("/api/maintenance", hub.requireAuth(hub.handleMaintenance))
	mux.HandleFunc("/api/maintenance/", hub.requireAuth(hub.handleMaintenanceItem))
	mux.HandleFunc("/api/finops", hub.requireAuth(hub.handleFinOps))
	mux.HandleFunc("/api/probes", hub.requireAuth(hub.handleProbes))
	mux.HandleFunc("/api/probes/run", hub.requireAuth(hub.handleProbesRun))
	mux.HandleFunc("/api/probes/", hub.requireAuth(hub.handleProbeItem))
	mux.HandleFunc("/api/alerts", hub.requireAuth(hub.handleAlerts))
	mux.HandleFunc("/api/alerts/clear-resolved", hub.requireAuth(hub.handleClearResolvedAlerts))
	mux.HandleFunc("/api/alerts/test-telegram", hub.requireAuth(hub.handleTestTelegram))
	mux.HandleFunc("/api/alerts/", hub.requireAuth(hub.handleAlertItem))
	mux.HandleFunc("/api/audit", hub.requireAuth(hub.handleAudit))
	mux.HandleFunc("/api/ops/telegram-digest", hub.requireAuth(hub.handleTelegramDigest))
	mux.HandleFunc("/api/ops/sync-all-finops", hub.requireAuth(hub.handleSyncAllFinOps))
	mux.HandleFunc("/api/ops/chart.png", hub.requireAuth(hub.handleChartPNG))
	mux.HandleFunc("/api/ops/agent-command", hub.requireAuth(hub.handleAgentCommand))
	mux.HandleFunc("/api/nodes/", hub.requireAuth(hub.handleNodeSubroutes))

	// SPA Static handler (STATIC_DIR override or embedded dist)
	mux.HandleFunc("/", hub.handleSPA)

	srv := &http.Server{
		Addr:              cfg.Bind,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("[hub] %s v%s listening on http://%s (lang=%s, tz=%s, tg_enabled=%v, demo=%v)",
			cfg.AppName, hubVersion(), cfg.Bind, cfg.Lang, cfg.Timezone, eng.TelegramEnabled(), cfg.DemoMode)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}

func (h *Hub) startDemoTicker(ctx context.Context, metas []protocol.NodeMeta) {
	updateDemo := func(tick int, persistMetric bool) {
		h.liveMu.Lock()
		for i, meta := range metas {
			m, procs, svcs, sec := demo.BuildLiveSample(meta, i, tick)
			c := h.ensureCacheLocked(meta.ID)
			mCopy := m
			c.Metric = &mCopy
			c.Connected = true
			c.SparkCPU = appendRing(c.SparkCPU, m.CPUPct, 40)
			c.SparkRAM = appendRing(c.SparkRAM, m.RAMPct, 40)
			netMbps := (m.NetRxBPS + m.NetTxBPS) * 8.0 / 1_000_000.0
			c.SparkNet = appendRing(c.SparkNet, float64(int(netMbps*100))/100.0, 40)
			c.Processes = procs
			c.Services = svcs
			c.Containers = demo.BuildDemoContainers(i, tick)
			secCopy := sec
			c.Security = &secCopy
			_ = h.store.TouchNode(meta.ID, time.Now().Unix())
			if persistMetric {
				_ = h.store.InsertMetric(mCopy)
			}
		}
		h.interconnect = demo.Interconnect(metas)
		h.liveMu.Unlock()
	}
	// Pre-seed 24 sparkline samples so demo mode immediately renders fluid live waves
	h.liveMu.Lock()
	for t := 0; t < 24; t++ {
		for i, meta := range metas {
			m, _, _, _ := demo.BuildLiveSample(meta, i, t)
			c := h.ensureCacheLocked(meta.ID)
			c.SparkCPU = appendRing(c.SparkCPU, m.CPUPct, 40)
			c.SparkRAM = appendRing(c.SparkRAM, m.RAMPct, 40)
			c.SparkNet = appendRing(c.SparkNet, 1.6, 40)
		}
	}
	h.liveMu.Unlock()
	updateDemo(24, false)
	go func() {
		t := time.NewTicker(6 * time.Second)
		defer t.Stop()
		tick := 25
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				// Persist 1 rolling metric point per minute (every 10 ticks x 6s) so 15m/1h/6h/24h charts never go empty
				updateDemo(tick, tick%10 == 0)
				h.broadcastOverview()
				if tick%50 == 0 {
					_ = h.store.PruneDemoSessions(250)
					_ = h.store.PruneDemoMetrics(25 * 3600)
				}
				tick++
			}
		}
	}()
}

func (h *Hub) recordAudit(actor, ip, action, target, result, detail string) {
	if h.cfg.DemoMode {
		return
	}
	_ = h.store.InsertAudit(actor, ip, action, target, result, detail)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' https://telegram.org; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data: blob:; connect-src 'self'; worker-src 'self'; manifest-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (h *Hub) runBackgroundLoops(ctx context.Context) {
	sseTick := time.NewTicker(5 * time.Second)
	hbTick := time.NewTicker(20 * time.Second)
	rttTick := time.NewTicker(30 * time.Second)
	walTick := time.NewTicker(1 * time.Hour)
	pruneTick := time.NewTicker(6 * time.Hour)
	defer sseTick.Stop()
	defer hbTick.Stop()
	defer rttTick.Stop()
	defer walTick.Stop()
	defer pruneTick.Stop()

	go h.measureInterconnect()
	if !h.updateCheckDisabled() {
		go h.refreshUpdateInfo(ctx, true)
	}
	updateTick := time.NewTicker(updateCheckTTL)
	defer updateTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-sseTick.C:
			h.broadcastOverview()
		case <-rttTick.C:
			go h.measureInterconnect()
		case <-hbTick.C:
			if nodes, err := h.store.ListNodes(); err == nil {
				h.alerts.EvaluateOfflineNodes(nodes)
			}
		case <-walTick.C:
			h.store.Checkpoint()
		case <-pruneTick.C:
			_ = h.store.PruneOldData()
		case <-updateTick.C:
			go h.refreshUpdateInfo(ctx, true)
		}
	}
}

func tcpPingMs(addr string) (float64, bool) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return 0, false
	}
	_ = conn.Close()
	ms := float64(time.Since(start).Microseconds()) / 1000.0
	return float64(int(ms*10+0.5)) / 10.0, true
}

// orderNodes keeps the Hub's primary server first, followed by secondary servers in chronological registration order (rowid ASC).
func (h *Hub) orderNodes(nodes []store.StoredNode) []store.StoredNode {
	if len(nodes) <= 1 {
		return nodes
	}
	hubID := strings.TrimSpace(h.cfg.HubNodeID)
	if hubID == "" && !h.cfg.DemoMode {
		if hn, err := os.Hostname(); err == nil {
			hubID = strings.TrimSpace(strings.Split(hn, ".")[0])
		}
	}
	if hubID == "" {
		return nodes
	}
	idx := -1
	for i, n := range nodes {
		if n.ID == hubID {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return nodes
	}
	ordered := make([]store.StoredNode, 0, len(nodes))
	ordered = append(ordered, nodes[idx])
	ordered = append(ordered, nodes[:idx]...)
	ordered = append(ordered, nodes[idx+1:]...)
	return ordered
}

// measureInterconnect dynamically probes Cloudflare, regional OCI API, and every remote peer node (0..N peers).
func (h *Hub) measureInterconnect() {
	rawNodes, _ := h.store.ListNodes()
	nodes := h.orderNodes(rawNodes)

	// Identify Hub's own node (explicit HUB_NODE_ID, or local agent, or first node)
	hubNodeID := h.cfg.HubNodeID
	hubRegion := ""
	if hubNodeID == "" && len(nodes) > 0 {
		hubNodeID = nodes[0].ID
	}
	for _, n := range nodes {
		if n.ID == hubNodeID {
			hubRegion = n.Region
			break
		}
	}
	if hubRegion == "" && len(nodes) > 0 {
		hubRegion = nodes[0].Region
	}

	// Determine OCI regional API host dynamically from Hub region
	ociHost := h.cfg.OCIAPIPingHost
	ociRegion := hubRegion
	if ociHost == "" {
		if hubRegion != "" {
			ociHost = fmt.Sprintf("iaas.%s.oraclecloud.com:443", hubRegion)
		} else {
			ociHost = "iaas.us-ashburn-1.oraclecloud.com:443"
			ociRegion = "us-ashburn-1"
		}
	}

	cfMs, _ := tcpPingMs("1.1.1.1:443")
	ociMs, _ := tcpPingMs(ociHost)

	peers := make([]protocol.PeerLatency, 0)
	for _, n := range nodes {
		if n.ID == hubNodeID {
			continue
		}
		addr := h.cfg.PeerPingTargets[n.ID]
		var rtt float64
		var ok bool
		probeMode := "offline"
		if addr != "" {
			rtt, ok = tcpPingMs(addr)
			if ok {
				probeMode = "tcp"
			}
		} else if strings.TrimSpace(n.PublicIP) != "" {
			addr = net.JoinHostPort(strings.TrimSpace(n.PublicIP), "443")
			rtt, ok = tcpPingMs(addr)
			if ok {
				probeMode = "tcp"
			} else {
				addr22 := net.JoinHostPort(strings.TrimSpace(n.PublicIP), "22")
				if rtt2, ok2 := tcpPingMs(addr22); ok2 {
					addr, rtt, ok, probeMode = addr22, rtt2, true, "tcp"
				}
			}
		}
		// Fallback to live WebSocket Ping/Pong RTT when direct TCP :443/:22 is blocked by firewall/NAT/tunnel
		if !ok {
			h.liveMu.RLock()
			ac := h.agents[n.ID]
			h.liveMu.RUnlock()
			if ac != nil {
				if wsRTT, wsOK := ac.PingRTT(3 * time.Second); wsOK {
					rtt, ok, probeMode, addr = wsRTT, true, "wss", "wss://agent-tunnel"
				}
			}
		}
		h.liveMu.Lock()
		hist := h.peerHistory[n.ID]
		if ok {
			hist = appendRing(hist, rtt, 20)
			h.peerHistory[n.ID] = hist
		}
		histCopy := make([]float64, len(hist))
		copy(histCopy, hist)
		h.liveMu.Unlock()

		peers = append(peers, protocol.PeerLatency{
			NodeID:    n.ID,
			Region:    n.Region,
			Address:   addr,
			RTTMs:     rtt,
			Reachable: ok,
			ProbeMode: probeMode,
			HistoryMs: histCopy,
		})
	}

	ic := protocol.InterconnectSnapshot{
		TS:           time.Now().Unix(),
		HubNodeID:    hubNodeID,
		HubRegion:    hubRegion,
		OCIAPIRegion: ociRegion,
		CloudflareMs: cfMs,
		OCIAPIMs:     ociMs,
		Peers:        peers,
	}
	// Populate backward-compatible fields from first peer
	if len(peers) > 0 {
		ic.IDToSGMs = peers[0].RTTMs
		ic.SGReachable = peers[0].Reachable
		ic.HistorySGMs = peers[0].HistoryMs
	}

	h.liveMu.Lock()
	h.interconnect = ic
	h.liveMu.Unlock()
}

func (h *Hub) requireAuth(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := h.auth.CurrentUser(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r, user)
	}
}

func (h *Hub) handleHealthz(w http.ResponseWriter, r *http.Request) {
	h.liveMu.RLock()
	connected := len(h.agents)
	if h.cfg.DemoMode {
		connected = len(h.live)
	}
	h.liveMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":           "ok",
		"service":          h.runtimeAppName(),
		"version":          hubVersion(),
		"commit":           hubCommit(),
		"connected_agents": connected,
		"demo_mode":        h.cfg.DemoMode,
		"ts":               time.Now().Unix(),
	})
}

func (h *Hub) handleConfig(w http.ResponseWriter, r *http.Request) {
	hr, en := h.tgBot.Schedule()
	upd := h.cachedUpdateInfo()
	writeJSON(w, http.StatusOK, protocol.AppConfigPublic{
		AppName:            h.runtimeAppName(),
		PortalURL:          h.cfg.PortalURL,
		BotUsername:        h.cfg.TGBotUsername,
		DefaultLang:        telegram.GetConfig().Lang,
		Timezone:           h.runtimeTimezone(),
		DailyDigestHour:    hr,
		DailyDigestEnabled: en,
		TelegramConfigured: h.alerts.TelegramConfigured(),
		TelegramEnabled:    h.alerts.TelegramEnabled(),
		DemoMode:           h.cfg.DemoMode,
		Version:            hubVersion(),
		Commit:             hubCommit(),
		LatestVersion:      upd.LatestVersion,
		LatestCommit:       upd.LatestCommit,
		UpdateAvailable:    upd.UpdateAvailable,
		UpdateKind:         upd.UpdateKind,
		PatchCommits:       upd.PatchCommits,
		ReleaseURL:         upd.ReleaseURL,
	})
}

func (h *Hub) handleAgentCommand(w http.ResponseWriter, r *http.Request, user string) {
	wsURL := ""
	if h.cfg.PortalURL != "" {
		wsURL = strings.Replace(strings.Replace(h.cfg.PortalURL, "https://", "wss://", 1), "http://", "ws://", 1) + "/api/agent/ws"
	} else if r.Host != "" {
		scheme := "wss://"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
			scheme = "ws://"
		}
		wsURL = scheme + r.Host + "/api/agent/ws"
	}
	token := h.cfg.AgentToken
	if h.cfg.DemoMode {
		token = "DEMO_TOKEN_REDACTED"
	}
	cmd := fmt.Sprintf("curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh | sudo bash -s -- --mode agent --hub-ws %q --token %q", wsURL, token)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"hub_ws_url": wsURL,
		"command":    cmd,
		"demo_mode":  h.cfg.DemoMode,
	})
}

func (h *Hub) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := h.auth.CurrentUser(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]interface{}{"authenticated": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"authenticated":       true,
		"username":            user,
		"telegram_configured": h.alerts.TelegramConfigured(),
		"telegram_enabled":    h.alerts.TelegramEnabled(),
		"demo_mode":           h.cfg.DemoMode,
	})
}

func (h *Hub) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	ip := auth.ClientIP(r)
	if !h.auth.CheckRateLimit(ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": telegram.L("Too many login attempts, wait 5 minutes", "Terlalu banyak percobaan masuk, tunggu 5 menit")})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("Invalid request payload", "Permintaan tidak valid")})
		return
	}
	user := strings.TrimSpace(body.Username)
	if !h.auth.VerifyCredentials(user, body.Password) {
		h.auth.RecordFailure(ip)
		h.recordAudit(user, ip, "auth.login", "panel", "failed", "invalid credentials")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": telegram.L("Invalid username or password", "Nama pengguna atau kata sandi tidak sesuai")})
		return
	}
	// Check optional TOTP 2FA when enabled
	if !h.cfg.DemoMode {
		if en, ok := h.store.GetSetting("totp_enabled"); ok && en == "1" {
			if secret, ok := h.store.GetSetting("totp_secret"); ok && secret != "" {
				code := strings.TrimSpace(body.TOTPCode)
				if code == "" {
					writeJSON(w, http.StatusOK, map[string]interface{}{
						"authenticated": false,
						"requires_2fa":  true,
					})
					return
				}
				if !auth.VerifyTOTP(secret, code, time.Now()) {
					h.auth.RecordFailure(ip)
					h.recordAudit(user, ip, "auth.login", "panel", "failed", "invalid 2FA code")
					writeJSON(w, http.StatusUnauthorized, map[string]string{"error": telegram.L("Invalid 6-digit authenticator code", "Kode autentikator 6 digit tidak valid")})
					return
				}
			}
		}
	}
	if _, err := h.auth.IssueSession(w, r, user); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": telegram.L("Failed to create session", "Gagal membuat sesi")})
		return
	}
	h.recordAudit(user, ip, "auth.login", "panel", "ok", "session created")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"authenticated": true,
		"username":      user,
	})
}

func (h *Hub) is2FAEnabled() bool {
	en, ok := h.store.GetSetting("totp_enabled")
	if !ok || en != "1" {
		return false
	}
	sec, ok := h.store.GetSetting("totp_secret")
	return ok && strings.TrimSpace(sec) != ""
}

func (h *Hub) handle2FAStatus(w http.ResponseWriter, r *http.Request, user string) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"enabled":   h.is2FAEnabled(),
		"demo_mode": h.cfg.DemoMode,
	})
}

func (h *Hub) handle2FASetup(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if h.cfg.DemoMode {
		secret, _ := auth.GenerateTOTPSecret()
		appName := h.runtimeAppName()
		uri := auth.OTPAuthURI(appName, user, secret)
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"secret":      secret,
			"otpauth_uri": uri,
			"issuer":      appName,
			"account":     user,
			"demo_mode":   true,
		})
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate secret"})
		return
	}
	if err := h.store.SetSetting("totp_pending_secret", secret); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	appName := h.runtimeAppName()
	uri := auth.OTPAuthURI(appName, user, secret)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"secret":      secret,
		"otpauth_uri": uri,
		"issuer":      appName,
		"account":     user,
	})
}

func (h *Hub) handle2FAEnable(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":      true,
			"enabled": false,
			"message": telegram.L("Demo mode: 2FA verification simulated (not persisted on public demo)", "Mode demo: verifikasi 2FA disimulasikan (tidak dikunci di demo publik)"),
		})
		return
	}
	pending, ok := h.store.GetSetting("totp_pending_secret")
	if !ok || strings.TrimSpace(pending) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("No pending 2FA setup — generate a new QR first", "Belum ada setup 2FA — buat kode QR baru terlebih dahulu")})
		return
	}
	if !auth.VerifyTOTP(pending, body.Code, time.Now()) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": telegram.L("Invalid 6-digit code — check your device clock and try again", "Kode 6 digit tidak sesuai — periksa waktu perangkat Anda dan coba lagi")})
		return
	}
	if err := h.store.SetSetting("totp_secret", pending); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_ = h.store.SetSetting("totp_enabled", "1")
	_ = h.store.DeleteSetting("totp_pending_secret")
	_ = h.store.InsertAudit(user, auth.ClientIP(r), "auth.2fa_enable", "panel", "ok", "TOTP 2FA enabled")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"enabled": true,
		"message": telegram.L("2FA enabled successfully", "2FA berhasil diaktifkan"),
	})
}

func (h *Hub) handle2FADisable(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "enabled": false})
		return
	}
	var body struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if !h.auth.VerifyCredentials(user, body.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": telegram.L("Current password is incorrect", "Kata sandi saat ini tidak sesuai")})
		return
	}
	if secret, ok := h.store.GetSetting("totp_secret"); ok && secret != "" {
		if !auth.VerifyTOTP(secret, body.Code, time.Now()) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": telegram.L("Invalid 6-digit authenticator code", "Kode autentikator 6 digit tidak valid")})
			return
		}
	}
	_ = h.store.DeleteSetting("totp_enabled")
	_ = h.store.DeleteSetting("totp_secret")
	_ = h.store.DeleteSetting("totp_pending_secret")
	_ = h.store.InsertAudit(user, auth.ClientIP(r), "auth.2fa_disable", "panel", "ok", "TOTP 2FA disabled")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"enabled": false,
		"message": telegram.L("2FA disabled", "2FA berhasil dinonaktifkan"),
	})
}

func (h *Hub) handleLogout(w http.ResponseWriter, r *http.Request) {
	if user, ok := h.auth.CurrentUser(r); ok {
		h.recordAudit(user, auth.ClientIP(r), "auth.logout", "panel", "ok", "")
	}
	h.auth.ClearSession(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Hub) handleTelegramAuth(w http.ResponseWriter, r *http.Request) {
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Telegram auth disabled in demo mode"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	ip := auth.ClientIP(r)
	if !h.auth.CheckRateLimit(ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": telegram.L("Too many auth attempts, wait 5 minutes", "Terlalu banyak percobaan autentikasi, tunggu 5 menit")})
		return
	}
	var body struct {
		InitData string `json:"init_data"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("Invalid request payload", "Permintaan tidak valid")})
		return
	}
	uid, tgUser, err := auth.VerifyTelegramInitData(body.InitData, h.cfg.TGBotToken, h.tgOwnerID, 15*time.Minute)
	if err != nil {
		h.auth.RecordFailure(ip)
		_ = h.store.InsertAudit(fmt.Sprintf("tg:%d", uid), ip, "auth.telegram_webapp", "mini-app", "failed", err.Error())
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if _, err := h.auth.IssueSession(w, r, h.cfg.PanelUser); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": telegram.L("Failed to create session", "Gagal membuat sesi")})
		return
	}
	detail := fmt.Sprintf("tg_id=%d", uid)
	if tgUser != "" {
		detail += " @" + tgUser
	}
	_ = h.store.InsertAudit(h.cfg.PanelUser, ip, "auth.telegram_webapp", "mini-app", "ok", detail)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"authenticated":       true,
		"username":            h.cfg.PanelUser,
		"telegram_configured": h.alerts.TelegramConfigured(),
		"telegram_enabled":    h.alerts.TelegramEnabled(),
	})
}

func (h *Hub) handleAgentWS(w http.ResponseWriter, r *http.Request) {
	if h.cfg.DemoMode {
		http.Error(w, "agent connections disabled in demo mode", http.StatusForbidden)
		return
	}
	authHdr := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(authHdr), []byte(h.cfg.AgentToken)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	nodeID := strings.TrimSpace(r.Header.Get("X-Node-ID"))
	if nodeID == "" {
		http.Error(w, "missing X-Node-ID", http.StatusBadRequest)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[hub] ws upgrade failed node=%s: %v", nodeID, err)
		return
	}
	ac := &AgentConn{
		nodeID:      nodeID,
		conn:        conn,
		pongWaiters: make(map[string]chan time.Time),
	}

	conn.SetReadLimit(4 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
		ac.writeMu.Lock()
		defer ac.writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.PongMessage, []byte(appData))
	})
	conn.SetPongHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
		ac.pongMu.Lock()
		ch, ok := ac.pongWaiters[appData]
		if ok {
			delete(ac.pongWaiters, appData)
		}
		ac.pongMu.Unlock()
		if ok {
			select {
			case ch <- time.Now():
			default:
			}
		}
		return nil
	})

	h.liveMu.Lock()
	if old, ok := h.agents[nodeID]; ok {
		_ = old.conn.Close()
	}
	h.agents[nodeID] = ac
	cache := h.ensureCacheLocked(nodeID)
	cache.Connected = true
	h.liveMu.Unlock()

	log.Printf("[hub] agent connected node=%s ip=%s", nodeID, auth.ClientIP(r))

	defer func() {
		conn.Close()
		h.liveMu.Lock()
		if cur, ok := h.agents[nodeID]; ok && cur == ac {
			delete(h.agents, nodeID)
			if c, ok := h.live[nodeID]; ok {
				c.Connected = false
			}
		}
		h.liveMu.Unlock()
		log.Printf("[hub] agent disconnected node=%s", nodeID)
	}()

	for {
		var msg protocol.WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
		now := time.Now().Unix()

		switch msg.Type {
		case "hello":
			var meta protocol.NodeMeta
			if err := json.Unmarshal(msg.Payload, &meta); err == nil {
				meta.ID = nodeID
				_ = h.store.UpsertNode(meta, now)
				go h.measureInterconnect()
			}

		case "telemetry":
			var push protocol.TelemetryPush
			if err := json.Unmarshal(msg.Payload, &push); err != nil {
				continue
			}
			push.Metric.NodeID = nodeID
			if push.Meta != nil {
				push.Meta.ID = nodeID
				_ = h.store.UpsertNode(*push.Meta, now)
			} else {
				_ = h.store.TouchNode(nodeID, now)
			}
			_ = h.store.InsertMetric(push.Metric)

			var secCopy *protocol.SecuritySnapshot
			if push.Security != nil {
				cp := *push.Security
				if len(cp.ActiveSSH) > 0 && h.geoip != nil {
					gctx, gcancel := context.WithTimeout(context.Background(), 3*time.Second)
					cp.ActiveSSH = h.geoip.EnrichSSHSessions(gctx, cp.ActiveSSH)
					gcancel()
				}
				secCopy = &cp
			}

			h.liveMu.Lock()
			c := h.ensureCacheLocked(nodeID)
			mCopy := push.Metric
			c.Metric = &mCopy
			c.Connected = true
			c.SparkCPU = appendRing(c.SparkCPU, push.Metric.CPUPct, 40)
			c.SparkRAM = appendRing(c.SparkRAM, push.Metric.RAMPct, 40)
			netMbps := (push.Metric.NetRxBPS + push.Metric.NetTxBPS) * 8.0 / 1_000_000.0
			c.SparkNet = appendRing(c.SparkNet, float64(int(netMbps*100))/100.0, 40)
			if push.Processes != nil {
				c.Processes = push.Processes
			}
			if push.Services != nil {
				c.Services = push.Services
			}
			containersSynced := push.ContainersSynced || push.Containers != nil
			if containersSynced {
				if push.Containers == nil {
					c.Containers = []protocol.ContainerInfo{}
				} else {
					c.Containers = push.Containers
				}
			}
			if secCopy != nil {
				c.Security = secCopy
			}
			svcsCopy := c.Services
			containersCopy := c.Containers
			h.liveMu.Unlock()

			if secCopy != nil {
				h.alerts.EvaluateSSH(nodeID, secCopy.ActiveSSH)
			}
			h.alerts.EvaluateTelemetry(nodeID, push.Metric, svcsCopy)
			if containersSynced {
				h.alerts.EvaluateContainers(nodeID, containersCopy)
			}

		case "finops":
			var snap protocol.FinOpsSnapshot
			if err := json.Unmarshal(msg.Payload, &snap); err == nil {
				snap.NodeID = nodeID
				_ = h.store.SaveFinOps(snap)
				h.alerts.EvaluateFinOps(snap)
			}

		case "rpc_res":
			h.liveMu.Lock()
			ch, ok := h.pending[msg.ReqID]
			if ok {
				delete(h.pending, msg.ReqID)
			}
			h.liveMu.Unlock()
			if ok {
				select {
				case ch <- msg:
				default:
				}
			}
		}
	}
}

func (h *Hub) ensureCacheLocked(nodeID string) *NodeLiveCache {
	c, ok := h.live[nodeID]
	if !ok {
		c = &NodeLiveCache{
			SparkCPU:   []float64{},
			SparkRAM:   []float64{},
			SparkNet:   []float64{},
			Processes:  []protocol.ProcessInfo{},
			Services:   []protocol.ServiceInfo{},
			Containers: []protocol.ContainerInfo{},
		}
		h.live[nodeID] = c
	}
	return c
}

func appendRing(s []float64, v float64, maxLen int) []float64 {
	s = append(s, v)
	if len(s) > maxLen {
		s = s[len(s)-maxLen:]
	}
	return s
}

func (h *Hub) callAgentRPC(ctx context.Context, nodeID, action string, payload interface{}, timeout time.Duration) (protocol.WSMessage, error) {
	if h.cfg.DemoMode {
		return protocol.WSMessage{}, fmt.Errorf("disabled in demo mode")
	}
	h.liveMu.RLock()
	ac, ok := h.agents[nodeID]
	h.liveMu.RUnlock()
	if !ok {
		return protocol.WSMessage{}, fmt.Errorf("agent %s is not connected", nodeID)
	}
	reqID := randomHex(8)
	ch := make(chan protocol.WSMessage, 1)
	h.liveMu.Lock()
	h.pending[reqID] = ch
	h.liveMu.Unlock()
	defer func() {
		h.liveMu.Lock()
		delete(h.pending, reqID)
		h.liveMu.Unlock()
	}()

	var raw json.RawMessage
	if payload != nil {
		raw, _ = json.Marshal(payload)
	}
	if err := ac.Send(protocol.WSMessage{
		Type:    "rpc_req",
		ReqID:   reqID,
		Action:  action,
		Payload: raw,
	}); err != nil {
		return protocol.WSMessage{}, err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.Error != "" {
			return res, fmt.Errorf("%s", res.Error)
		}
		return res, nil
	case <-timer.C:
		return protocol.WSMessage{}, fmt.Errorf("agent rpc timeout")
	case <-ctx.Done():
		return protocol.WSMessage{}, ctx.Err()
	}
}

type OverviewNode struct {
	store.StoredNode
	Live   *NodeLiveCache           `json:"live"`
	FinOps *protocol.FinOpsSnapshot `json:"finops,omitempty"`
}

func (h *Hub) buildOverview() map[string]interface{} {
	rawNodes, _ := h.store.ListNodes()
	nodes := h.orderNodes(rawNodes)
	finopsMap, _ := h.store.ListFinOps()
	probes, _ := h.store.ListProbeViews()
	alerts, _ := h.store.ListAlerts(25)

	outNodes := make([]OverviewNode, 0, len(nodes))
	onlineCount := 0
	var totalCPU float64
	var totalRAMUsed, totalRAMBytes uint64
	var totalCostMTD float64
	currency := "USD"
	foundCurrency := false

	h.liveMu.RLock()
	for _, n := range nodes {
		cache := h.live[n.ID]
		var liveCopy *NodeLiveCache
		if cache != nil {
			cp := *cache
			liveCopy = &cp
			if cp.Connected {
				n.Status = "online"
			} else if !h.cfg.DemoMode {
				n.Status = "offline"
			}
			if cp.Metric != nil && n.Status == "online" {
				totalCPU += cp.Metric.CPUPct
				totalRAMUsed += cp.Metric.RAMUsed
				totalRAMBytes += cp.Metric.RAMTotal
			}
		}
		if n.Status == "online" {
			onlineCount++
		}
		fo := finopsMap[n.ID]
		if fo != nil {
			h.applyNodeAccountTierOverride(n.ID, fo)
			totalCostMTD += fo.CostMTD
			if !foundCurrency && fo.Currency != "" {
				currency = fo.Currency
				foundCurrency = true
			}
		}
		outNodes = append(outNodes, OverviewNode{
			StoredNode: n,
			Live:       liveCopy,
			FinOps:     fo,
		})
	}
	h.liveMu.RUnlock()

	probesHealthy := 0
	for _, p := range probes {
		if p.Latest != nil && p.Latest.OK {
			probesHealthy++
		}
	}
	activeAlerts := 0
	criticalAlerts := 0
	for _, a := range alerts {
		if a.Status == "active" {
			activeAlerts++
			if a.Severity == "critical" {
				criticalAlerts++
			}
		}
	}
	avgCPU := 0.0
	if onlineCount > 0 {
		avgCPU = float64(int((totalCPU/float64(onlineCount))*10)) / 10.0
	}

	healthScore := 100
	if len(nodes) > 0 && onlineCount < len(nodes) {
		healthScore -= (len(nodes) - onlineCount) * 35
	}
	if totalCostMTD > 0.009 {
		healthScore -= 25
	}
	if len(probes) > 0 && probesHealthy < len(probes) {
		healthScore -= (len(probes) - probesHealthy) * 6
	}
	healthScore -= criticalAlerts * 10
	for _, n := range outNodes {
		if n.FinOps != nil && n.FinOps.IAMConfigured && !n.FinOps.IdleSafe {
			healthScore -= 8
		}
		if n.Live != nil && n.Live.Metric != nil && n.Live.Metric.RAMPct > 85 {
			healthScore -= 5
		}
	}
	if healthScore < 0 {
		healthScore = 0
	}

	recentAudit, _ := h.store.ListAudit(8)
	activeMaint, _ := h.store.ListActiveMaintenanceWindows()
	incMetrics := h.store.ComputeIncidentMetrics()
	h.liveMu.RLock()
	icCopy := h.interconnect
	h.liveMu.RUnlock()

	return map[string]interface{}{
		"ts": time.Now().Unix(),
		"summary": map[string]interface{}{
			"nodes_total":     len(nodes),
			"nodes_online":    onlineCount,
			"fleet_avg_cpu":   avgCPU,
			"fleet_ram_used":  totalRAMUsed,
			"fleet_ram_total": totalRAMBytes,
			"cost_mtd_total":  totalCostMTD,
			"currency":        currency,
			"probes_total":    len(probes),
			"probes_healthy":  probesHealthy,
			"alerts_active":   activeAlerts,
			"alerts_critical": criticalAlerts,
			"health_score":    healthScore,
		},
		"interconnect":     icCopy,
		"nodes":            outNodes,
		"probes":           probes,
		"alerts":           alerts,
		"maintenance":      activeMaint,
		"incident_metrics": incMetrics,
		"recent_audit":     recentAudit,
	}
}

func (h *Hub) handleOverview(w http.ResponseWriter, r *http.Request, user string) {
	writeJSON(w, http.StatusOK, h.buildOverview())
}

func (h *Hub) broadcastOverview() {
	h.sseMu.Lock()
	if len(h.sseClients) == 0 {
		h.sseMu.Unlock()
		return
	}
	clients := make([]chan []byte, 0, len(h.sseClients))
	for ch := range h.sseClients {
		clients = append(clients, ch)
	}
	h.sseMu.Unlock()

	raw, err := json.Marshal(h.buildOverview())
	if err != nil {
		return
	}
	for _, ch := range clients {
		select {
		case ch <- raw:
		default:
		}
	}
}

func (h *Hub) handleSSE(w http.ResponseWriter, r *http.Request, user string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := make(chan []byte, 4)
	h.sseMu.Lock()
	if h.cfg.DemoMode && len(h.sseClients) >= 64 {
		h.sseMu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Demo live stream capacity reached, retry shortly"})
		return
	}
	h.sseClients[ch] = struct{}{}
	h.sseMu.Unlock()
	defer func() {
		h.sseMu.Lock()
		delete(h.sseClients, ch)
		h.sseMu.Unlock()
	}()

	if initRaw, err := json.Marshal(h.buildOverview()); err == nil {
		fmt.Fprintf(w, "event: overview\ndata: %s\n\n", initRaw)
		flusher.Flush()
	}

	hb := time.NewTicker(15 * time.Second)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-ch:
			fmt.Fprintf(w, "event: overview\ndata: %s\n\n", data)
			flusher.Flush()
		case <-hb.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func (h *Hub) applyNodeAccountTierOverride(nodeID string, fo *protocol.FinOpsSnapshot) {
	if fo == nil {
		return
	}
	if v, ok := h.store.GetSetting("node_account_tier:" + nodeID); ok {
		t := strings.ToLower(strings.TrimSpace(v))
		if t == "free" || t == "payg" {
			protocol.ApplyAccountTier(fo, t, "manual")
		}
	}
}

func (h *Hub) handleFinOps(w http.ResponseWriter, r *http.Request, user string) {
	m, err := h.store.ListFinOps()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for id, fo := range m {
		h.applyNodeAccountTierOverride(id, fo)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"snapshots": m})
}

func (h *Hub) handleNodeSubroutes(w http.ResponseWriter, r *http.Request, user string) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 1 && parts[0] != "" && r.Method == http.MethodDelete {
		nodeID := parts[0]
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"ok":        true,
				"simulated": true,
				"node_id":   nodeID,
				"message":   telegram.L("Demo mode: server removal simulated (demo servers stay intact)", "Mode demo: penghapusan server disimulasikan (server demo tetap utuh)"),
			})
			return
		}
		h.liveMu.Lock()
		if ac, ok := h.agents[nodeID]; ok {
			delete(h.agents, nodeID)
			_ = ac.conn.Close()
		}
		delete(h.live, nodeID)
		delete(h.peerHistory, nodeID)
		if len(h.interconnect.Peers) > 0 {
			keptPeers := make([]protocol.PeerLatency, 0, len(h.interconnect.Peers))
			for _, p := range h.interconnect.Peers {
				if p.NodeID != nodeID {
					keptPeers = append(keptPeers, p)
				}
			}
			h.interconnect.Peers = keptPeers
		}
		h.liveMu.Unlock()
		if h.alerts != nil {
			h.alerts.ForgetNode(nodeID)
		}

		deleted, err := h.store.DeleteNode(nodeID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if !deleted {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": telegram.L("Server not found", "Server tidak ditemukan")})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "node.delete", nodeID, "ok", "removed server and history")
		h.broadcastOverview()
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "node_id": nodeID})
		return
	}
	if len(parts) < 2 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "invalid node route"})
		return
	}
	nodeID := parts[0]
	sub := parts[1]

	switch sub {
	case "metrics":
		rng := r.URL.Query().Get("range")
		if rng == "" {
			rng = "1h"
		}
		series, err := h.store.QueryMetrics(nodeID, rng)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"node_id": nodeID,
			"range":   rng,
			"series":  series,
		})

	case "live":
		h.liveMu.RLock()
		c := h.live[nodeID]
		var cp *NodeLiveCache
		if c != nil {
			v := *c
			cp = &v
		}
		h.liveMu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"node_id": nodeID,
			"live":    cp,
		})

	case "logs":
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, protocol.RPCLogsResponse{
				Unit: r.URL.Query().Get("unit"),
				Lines: []string{
					time.Now().Format(time.RFC3339) + " demo systemd[1]: Started service cleanly.",
					time.Now().Format(time.RFC3339) + " demo app[1042]: Health check passed (200 OK).",
				},
			})
			return
		}
		unit := r.URL.Query().Get("unit")
		lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		search := r.URL.Query().Get("search")
		res, err := h.callAgentRPC(r.Context(), nodeID, "get_logs", protocol.RPCLogsRequest{
			Unit: unit, Lines: lines, Search: search,
		}, 12*time.Second)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.Payload)

	case "services":
		if r.Method != http.MethodPost || len(parts) < 4 || parts[3] != "action" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected POST /services/{unit}/action"})
			return
		}
		unit := parts[2]
		var body struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
			return
		}
		ip := auth.ClientIP(r)
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, protocol.RPCServiceActionResponse{
				Unit:   unit,
				Action: body.Action,
				OK:     true,
				Output: fmt.Sprintf("Demo: simulated systemctl %s %s (active/running)", body.Action, unit),
			})
			return
		}
		res, err := h.callAgentRPC(r.Context(), nodeID, "service_action", protocol.RPCServiceActionRequest{
			Unit: unit, Action: body.Action,
		}, 25*time.Second)
		if err != nil {
			_ = h.store.InsertAudit(user, ip, "service."+body.Action, nodeID+"/"+unit, "failed", err.Error())
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, ip, "service."+body.Action, nodeID+"/"+unit, "ok", "executed via agent")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.Payload)

	case "containers":
		// GET /api/nodes/{id}/containers/logs?container=...&lines=100&search=...
		if len(parts) == 3 && parts[2] == "logs" && r.Method == http.MethodGet {
			cname := strings.TrimSpace(r.URL.Query().Get("container"))
			if cname == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "container query param required"})
				return
			}
			if h.cfg.DemoMode {
				nowStr := time.Now().UTC().Format(time.RFC3339)
				writeJSON(w, http.StatusOK, protocol.RPCContainerLogsResponse{
					Container: cname,
					Lines: []string{
						nowStr + " [demo] " + cname + " ready — listening for connections",
						nowStr + " [demo] " + cname + " healthcheck passed (200 OK, 3ms)",
						nowStr + " [demo] " + cname + " memory pressure normal (cgroup v2)",
					},
				})
				return
			}
			lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
			search := r.URL.Query().Get("search")
			res, err := h.callAgentRPC(r.Context(), nodeID, "get_container_logs", protocol.RPCContainerLogsRequest{
				Container: cname, Lines: lines, Search: search,
			}, 12*time.Second)
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(res.Payload)
			return
		}
		// POST /api/nodes/{id}/containers/{name}/action
		if r.Method == http.MethodPost && len(parts) >= 4 && parts[3] == "action" {
			cname := parts[2]
			var body struct {
				Action string `json:"action"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
				return
			}
			ip := auth.ClientIP(r)
			if h.cfg.DemoMode {
				writeJSON(w, http.StatusOK, protocol.RPCContainerActionResponse{
					Container: cname,
					Action:    body.Action,
					OK:        true,
					Output:    fmt.Sprintf("Demo: simulated docker %s %s (healthy/running)", body.Action, cname),
				})
				return
			}
			res, err := h.callAgentRPC(r.Context(), nodeID, "container_action", protocol.RPCContainerActionRequest{
				Container: cname, Action: body.Action,
			}, 25*time.Second)
			if err != nil {
				h.recordAudit(user, ip, "docker."+body.Action, nodeID+"/"+cname, "failed", err.Error())
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
			h.recordAudit(user, ip, "docker."+body.Action, nodeID+"/"+cname, "ok", "executed via docker socket")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(res.Payload)
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid containers route"})

	case "finops":
		if r.Method != http.MethodPost || len(parts) < 3 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid finops route"})
			return
		}
		ip := auth.ClientIP(r)
		switch parts[2] {
		case "refresh":
			if h.cfg.DemoMode {
				fmap, _ := h.store.ListFinOps()
				if snap, ok := fmap[nodeID]; ok && snap != nil {
					cp := *snap
					cp.TS = time.Now().Unix()
					writeJSON(w, http.StatusOK, &cp)
					return
				}
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "demo node not found"})
				return
			}
			res, err := h.callAgentRPC(r.Context(), nodeID, "refresh_finops", nil, 110*time.Second)
			if err != nil {
				_ = h.store.InsertAudit(user, ip, "finops.refresh", nodeID, "failed", err.Error())
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
			_ = h.store.InsertAudit(user, ip, "finops.refresh", nodeID, "ok", "refreshed OCI snapshot")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(res.Payload)

		case "budget":
			var req protocol.RPCUpsertBudgetRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
				return
			}
			res, err := h.UpsertBudget(r.Context(), nodeID, req, user)
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, res)

		case "account-tier":
			var body struct {
				Tier string `json:"tier"` // "auto" | "free" | "payg"
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
				return
			}
			t := strings.ToLower(strings.TrimSpace(body.Tier))
			if t != "auto" && t != "" && t != "free" && t != "payg" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tier must be auto, free, or payg"})
				return
			}
			if t == "" {
				t = "auto"
			}
			if h.cfg.DemoMode {
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"ok":        true,
					"simulated": true,
					"node_id":   nodeID,
					"tier":      t,
					"message":   telegram.L("Demo mode: account tier switch simulated (not persisted on public demo)", "Mode demo: perubahan tipe akun disimulasikan (tidak disimpan di demo publik)"),
				})
				return
			}
			key := "node_account_tier:" + nodeID
			switch t {
			case "auto":
				if err := h.store.DeleteSetting(key); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
					return
				}
			case "free", "payg":
				if err := h.store.SetSetting(key, t); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
					return
				}
			}
			h.recordAudit(user, ip, "finops.account_tier", nodeID, "ok", "tier="+t)
			h.broadcastOverview()
			writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "node_id": nodeID, "tier": t})

		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown finops action"})
		}

	case "ops":
		if len(parts) < 3 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing ops action"})
			return
		}
		ip := auth.ClientIP(r)
		switch parts[2] {
		case "disk-breakdown":
			if h.cfg.DemoMode {
				writeJSON(w, http.StatusOK, protocol.RPCDiskBreakdownResponse{
					NodeID: nodeID,
					TS:     time.Now().Unix(),
					Dirs:   demo.DiskBreakdown(),
				})
				return
			}
			res, err := h.callAgentRPC(r.Context(), nodeID, "disk_breakdown", nil, 25*time.Second)
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(res.Payload)

		case "nginx-reload":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
				return
			}
			if h.cfg.DemoMode {
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"ok":     true,
					"output": "nginx: configuration file /etc/nginx/nginx.conf test is successful\nDemo: simulated nginx reload complete",
				})
				return
			}
			res, err := h.callAgentRPC(r.Context(), nodeID, "nginx_reload", nil, 18*time.Second)
			if err != nil {
				_ = h.store.InsertAudit(user, ip, "ops.nginx_reload", nodeID, "failed", err.Error())
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
			_ = h.store.InsertAudit(user, ip, "ops.nginx_reload", nodeID, "ok", "nginx -t & reload")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(res.Payload)

		case "journal-vacuum":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
				return
			}
			if h.cfg.DemoMode {
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"ok":     true,
					"output": "Demo: vacuuming done, freed 142.0M of archived journals",
				})
				return
			}
			res, err := h.callAgentRPC(r.Context(), nodeID, "journal_vacuum", nil, 20*time.Second)
			if err != nil {
				_ = h.store.InsertAudit(user, ip, "ops.journal_vacuum", nodeID, "failed", err.Error())
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
			_ = h.store.InsertAudit(user, ip, "ops.journal_vacuum", nodeID, "ok", "vacuumed journal to 200M")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(res.Payload)

		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown ops action"})
		}

	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown node subroute"})
	}
}

/* ===========================
   telegram.Backend Implementation
   =========================== */

func (h *Hub) Snapshot() telegram.FleetSnapshot {
	ov := h.buildOverview()
	sum := ov["summary"].(map[string]interface{})
	rawNodes := ov["nodes"].([]OverviewNode)
	nodes := make([]telegram.NodeState, 0, len(rawNodes))
	for _, n := range rawNodes {
		var live *telegram.NodeLive
		if n.Live != nil {
			live = &telegram.NodeLive{
				Metric:    n.Live.Metric,
				SparkCPU:  n.Live.SparkCPU,
				SparkRAM:  n.Live.SparkRAM,
				Processes: n.Live.Processes,
				Services:  n.Live.Services,
				Security:  n.Live.Security,
				Connected: n.Live.Connected,
			}
		}
		nodes = append(nodes, telegram.NodeState{
			Meta:   n.StoredNode,
			Live:   live,
			FinOps: n.FinOps,
		})
	}
	return telegram.FleetSnapshot{
		TS: ov["ts"].(int64),
		Summary: telegram.FleetSummary{
			NodesTotal:     sum["nodes_total"].(int),
			NodesOnline:    sum["nodes_online"].(int),
			FleetAvgCPU:    sum["fleet_avg_cpu"].(float64),
			FleetRAMUsed:   sum["fleet_ram_used"].(uint64),
			FleetRAMTotal:  sum["fleet_ram_total"].(uint64),
			CostMTDTotal:   sum["cost_mtd_total"].(float64),
			Currency:       sum["currency"].(string),
			ProbesTotal:    sum["probes_total"].(int),
			ProbesHealthy:  sum["probes_healthy"].(int),
			AlertsActive:   sum["alerts_active"].(int),
			AlertsCritical: sum["alerts_critical"].(int),
			HealthScore:    sum["health_score"].(int),
		},
		Interconnect: ov["interconnect"].(protocol.InterconnectSnapshot),
		Nodes:        nodes,
		Probes:       ov["probes"].([]protocol.ProbeView),
		Alerts:       ov["alerts"].([]protocol.AlertRecord),
		RecentAudit:  ov["recent_audit"].([]protocol.AuditRecord),
	}
}

func (h *Hub) QueryMetrics(nodeID, rangeStr string) ([]protocol.MetricSample, error) {
	return h.store.QueryMetrics(nodeID, rangeStr)
}

func (h *Hub) DiskBreakdown(ctx context.Context, nodeID string) ([]protocol.DiskDirEntry, error) {
	if h.cfg.DemoMode {
		return demo.DiskBreakdown(), nil
	}
	res, err := h.callAgentRPC(ctx, nodeID, "disk_breakdown", nil, 20*time.Second)
	if err != nil {
		return nil, err
	}
	var out protocol.RPCDiskBreakdownResponse
	if err := json.Unmarshal(res.Payload, &out); err != nil {
		return nil, err
	}
	return out.Dirs, nil
}

func (h *Hub) GetAlert(alertID int64) (*protocol.AlertRecord, error) {
	return h.store.GetAlertByID(alertID)
}

func (h *Hub) AckAlert(alertID int64, actor string) error {
	if err := h.store.AcknowledgeAlert(alertID); err != nil {
		return err
	}
	_ = h.store.InsertAudit(actor, "bot-api", "alert.ack", fmt.Sprintf("alert#%d", alertID), "ok", "acknowledged")
	h.broadcastOverview()
	return nil
}

func (h *Hub) RestartService(ctx context.Context, nodeID, unit, actor string) (string, error) {
	res, err := h.callAgentRPC(ctx, nodeID, "service_action", protocol.RPCServiceActionRequest{
		Unit: unit, Action: "restart",
	}, 25*time.Second)
	if err != nil {
		_ = h.store.InsertAudit(actor, "bot-api", "service.restart", nodeID+"/"+unit, "failed", err.Error())
		return "", err
	}
	var out protocol.RPCServiceActionResponse
	_ = json.Unmarshal(res.Payload, &out)
	state := "active"
	if out.Service != nil && out.Service.ActiveState != "" {
		state = out.Service.ActiveState
	}
	_ = h.store.InsertAudit(actor, "bot-api", "service.restart", nodeID+"/"+unit, "ok", "restarted via telegram alert")
	return fmt.Sprintf("%s (%s) → %s", unit, nodeID, state), nil
}

func (h *Hub) RunProbes(ctx context.Context, actor string) ([]protocol.ProbeView, error) {
	views, err := h.prober.RunOnce(ctx)
	res := "ok"
	if err != nil {
		res = "failed"
	}
	_ = h.store.InsertAudit(actor, "bot-api", "probes.sweep", "fleet", res, fmt.Sprintf("%d probes", len(views)))
	return views, err
}

func (h *Hub) SyncAllFinOps(ctx context.Context, actor string) map[string]string {
	if h.cfg.DemoMode {
		results := make(map[string]string)
		fmap, _ := h.store.ListFinOps()
		for id, snap := range fmap {
			if snap != nil {
				results[id] = "ok"
			}
		}
		return results
	}
	h.liveMu.RLock()
	ids := make([]string, 0, len(h.agents))
	for id := range h.agents {
		ids = append(ids, id)
	}
	h.liveMu.RUnlock()

	results := make(map[string]string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(nodeID string) {
			defer wg.Done()
			_, err := h.callAgentRPC(ctx, nodeID, "refresh_finops", nil, 110*time.Second)
			mu.Lock()
			if err != nil {
				results[nodeID] = "error: " + err.Error()
			} else {
				results[nodeID] = "ok"
			}
			mu.Unlock()
		}(id)
	}
	wg.Wait()
	_ = h.store.InsertAudit(actor, "bot-api", "ops.sync_all_finops", "fleet", "ok", fmt.Sprintf("%d nodes synced", len(ids)))
	return results
}

func (h *Hub) UpsertBudget(ctx context.Context, nodeID string, req protocol.RPCUpsertBudgetRequest, actor string) (protocol.RPCUpsertBudgetResponse, error) {
	if h.cfg.DemoMode {
		amt := req.Amount
		if amt <= 0 {
			amt = 0.01
		}
		return protocol.RPCUpsertBudgetResponse{
			OK:      true,
			Message: telegram.L(fmt.Sprintf("Demo mode: budget update ($%.2f) simulated (not persisted on public demo)", amt), fmt.Sprintf("Mode demo: pembaruan budget ($%.2f) disimulasikan (tidak disimpan di demo publik)", amt)),
		}, nil
	}
	res, err := h.callAgentRPC(ctx, nodeID, "upsert_budget", req, 45*time.Second)
	if err != nil {
		_ = h.store.InsertAudit(actor, "panel", "finops.budget", nodeID, "failed", err.Error())
		return protocol.RPCUpsertBudgetResponse{}, err
	}
	var out protocol.RPCUpsertBudgetResponse
	_ = json.Unmarshal(res.Payload, &out)
	_ = h.store.InsertAudit(actor, "panel", "finops.budget", nodeID, "ok", fmt.Sprintf("amount=%.2f email=%s", req.Amount, req.Email))
	return out, nil
}

func (h *Hub) NginxReload(ctx context.Context, nodeID, actor string) (string, error) {
	res, err := h.callAgentRPC(ctx, nodeID, "nginx_reload", nil, 18*time.Second)
	if err != nil {
		_ = h.store.InsertAudit(actor, "bot-api", "ops.nginx_reload", nodeID, "failed", err.Error())
		return "", err
	}
	var out struct {
		Output string `json:"output"`
	}
	_ = json.Unmarshal(res.Payload, &out)
	_ = h.store.InsertAudit(actor, "bot-api", "ops.nginx_reload", nodeID, "ok", "nginx -t & reload")
	return strings.TrimSpace(out.Output), nil
}

func (h *Hub) JournalVacuum(ctx context.Context, nodeID, actor string) (string, error) {
	res, err := h.callAgentRPC(ctx, nodeID, "journal_vacuum", nil, 20*time.Second)
	if err != nil {
		_ = h.store.InsertAudit(actor, "bot-api", "ops.journal_vacuum", nodeID, "failed", err.Error())
		return "", err
	}
	var out struct {
		Output string `json:"output"`
	}
	_ = json.Unmarshal(res.Payload, &out)
	_ = h.store.InsertAudit(actor, "bot-api", "ops.journal_vacuum", nodeID, "ok", "vacuumed journal to 200M")
	return strings.TrimSpace(out.Output), nil
}

func (h *Hub) SetLanguage(lang, actor string) string {
	norm := telegram.SetLanguage(lang)
	_ = h.store.SetSetting("app_lang", norm)
	_ = h.store.InsertAudit(actor, "bot-api", "settings.language", "telegram", "ok", "lang="+norm)
	return norm
}

func (h *Hub) SetDailySchedule(hour int, enabled bool, actor string) {
	if hour >= 0 && hour <= 23 {
		_ = h.store.SetSetting("daily_digest_hour", strconv.Itoa(hour))
	}
	if enabled {
		_ = h.store.SetSetting("daily_digest_enabled", "1")
	} else {
		_ = h.store.SetSetting("daily_digest_enabled", "0")
	}
	if h.tgBot != nil {
		h.tgBot.UpdateSchedule(hour, enabled)
	} else {
		telegram.SetDailySchedule(hour, enabled)
	}
	_ = h.store.InsertAudit(actor, "bot-api", "settings.daily_digest", "telegram", "ok", fmt.Sprintf("hour=%02d enabled=%v", hour, enabled))
}

func (h *Hub) LogAudit(actor, ip, action, target, result, detail string) {
	h.recordAudit(actor, ip, action, target, result, detail)
}

func (h *Hub) handleChartPNG(w http.ResponseWriter, r *http.Request, user string) {
	rng := r.URL.Query().Get("range")
	if rng == "" {
		rng = "1h"
	}
	pngBytes, _, err := h.tgBot.BuildChart(rng)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngBytes)
}

func (h *Hub) handleTelegramDigest(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	mode := r.URL.Query().Get("mode")
	if h.cfg.DemoMode {
		if mode == "daily" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "simulated": true, "message": telegram.L("Demo: Daily Free-Tier Report simulated (configure TG_BOT_TOKEN on your own server for live delivery)", "Demo: Laporan Harian Always Free disimulasikan (isi TG_BOT_TOKEN di server Anda untuk pengiriman langsung)")})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "simulated": true, "message": telegram.L("Demo: Visual Telegram digest simulated (configure TG_BOT_TOKEN on your own server for live delivery)", "Demo: Laporan visual Telegram disimulasikan (isi TG_BOT_TOKEN di server Anda untuk pengiriman langsung)")})
		return
	}
	if mode == "daily" {
		if err := h.tgBot.SendDailyBriefing(r.Context(), false); err != nil {
			_ = h.store.InsertAudit(user, auth.ClientIP(r), "ops.daily_briefing", "telegram", "failed", err.Error())
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		_ = h.store.InsertAudit(user, auth.ClientIP(r), "ops.daily_briefing", "telegram", "ok", "daily report sent")
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "message": telegram.L("Daily report delivered to Telegram", "Laporan harian berhasil dikirim ke Telegram")})
		return
	}
	rng := r.URL.Query().Get("range")
	if rng == "" {
		rng = "1h"
	}
	if err := h.tgBot.SendVisualDigest(r.Context(), rng, "", false); err != nil {
		_ = h.store.InsertAudit(user, auth.ClientIP(r), "ops.telegram_digest", "telegram", "failed", err.Error())
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	_ = h.store.InsertAudit(user, auth.ClientIP(r), "ops.telegram_digest", "telegram", "ok", "visual digest sent ("+rng+")")
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "message": telegram.L("Visual digest delivered to Telegram", "Laporan visual server berhasil dikirim ke Telegram")})
}

func (h *Hub) handleSyncAllFinOps(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	results := h.SyncAllFinOps(r.Context(), user)
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "results": results})
}

func (h *Hub) handleProbes(w http.ResponseWriter, r *http.Request, user string) {
	switch r.Method {
	case http.MethodGet:
		views, err := h.store.ListProbeViews()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"probes": views})

	case http.MethodPost:
		var req protocol.ProbeConfig
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.URL = strings.TrimSpace(req.URL)
		if req.Name == "" || (!strings.HasPrefix(req.URL, "https://") && !strings.HasPrefix(req.URL, "http://")) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": telegram.L("Valid name and http(s) URL required", "Nama dan URL http(s) yang valid wajib diisi")})
			return
		}
		if err := prober.ValidateTargetURL(req.URL); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if req.Category == "" {
			req.Category = "app"
		}
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusCreated, map[string]interface{}{
				"id":        999,
				"simulated": true,
				"message":   telegram.L("Demo mode: endpoint creation simulated (not persisted on public demo)", "Mode demo: penambahan endpoint disimulasikan (tidak disimpan di demo publik)"),
			})
			return
		}
		id, err := h.store.CreateProbe(req)
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "probe.create", req.URL, "ok", req.Name)
		go h.prober.RunOnce(context.Background())
		writeJSON(w, http.StatusCreated, map[string]interface{}{"id": id})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (h *Hub) handleProbesRun(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if h.cfg.DemoMode {
		views, _ := h.store.ListProbeViews()
		writeJSON(w, http.StatusOK, map[string]interface{}{"probes": views})
		return
	}
	views, err := h.prober.RunOnce(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"probes": views})
}

func (h *Hub) handleProbeItem(w http.ResponseWriter, r *http.Request, user string) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/probes/")
	id, err := strconv.ParseInt(strings.Trim(idStr, "/"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	if r.Method == http.MethodDelete {
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"ok":        true,
				"simulated": true,
				"message":   telegram.L("Demo mode: endpoint deletion simulated (demo endpoints stay intact)", "Mode demo: penghapusan endpoint disimulasikan (endpoint demo tetap utuh)"),
			})
			return
		}
		if err := h.store.DeleteProbe(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "probe.delete", fmt.Sprintf("probe#%d", id), "ok", "")
		h.broadcastOverview()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
}

func (h *Hub) handleAlerts(w http.ResponseWriter, r *http.Request, user string) {
	alerts, err := h.store.ListAlerts(150)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	maint, _ := h.store.ListActiveMaintenanceWindows()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"alerts":              alerts,
		"maintenance":         maint,
		"incident_metrics":    h.store.ComputeIncidentMetrics(),
		"telegram_configured": h.alerts.TelegramConfigured(),
		"telegram_enabled":    h.alerts.TelegramEnabled(),
	})
}

func (h *Hub) handleClearResolvedAlerts(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"cleared":   0,
			"simulated": true,
			"message":   telegram.L("Demo mode: clear resolved alerts simulated (demo state stays intact)", "Mode demo: pembersihan alert teratasi disimulasikan (data demo tetap utuh)"),
		})
		return
	}
	cleared, err := h.store.ClearResolvedAlerts()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if cleared > 0 {
		h.recordAudit(user, auth.ClientIP(r), "alert.clear_resolved", fmt.Sprintf("%d alerts", cleared), "ok", "")
		h.broadcastOverview()
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "cleared": cleared})
}

func (h *Hub) handleAlertItem(w http.ResponseWriter, r *http.Request, user string) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/alerts/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 2 && parts[1] == "ack" && r.Method == http.MethodPost {
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
			return
		}
		if h.cfg.DemoMode {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"ok":        true,
				"simulated": true,
				"message":   telegram.L("Demo mode: alert acknowledgement simulated (not persisted on public demo)", "Mode demo: konfirmasi alert disimulasikan (tidak disimpan di demo publik)"),
			})
			return
		}
		if err := h.store.AcknowledgeAlert(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		h.recordAudit(user, auth.ClientIP(r), "alert.ack", fmt.Sprintf("alert#%d", id), "ok", "")
		h.broadcastOverview()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
}

func (h *Hub) handleTestTelegram(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if h.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":        true,
			"simulated": true,
			"message":   telegram.L("Demo: Telegram test alert simulated", "Demo: Uji notifikasi Telegram disimulasikan"),
		})
		return
	}
	card := telegram.FormatTestCard(user, h.Snapshot())
	if err := h.alerts.SendTelegramHTML(card, telegram.AlertKeyboard(0, true, "")); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	_ = h.store.InsertAudit(user, auth.ClientIP(r), "alert.test_telegram", "telegram", "ok", "channel verified")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Hub) handleAudit(w http.ResponseWriter, r *http.Request, user string) {
	logs, err := h.store.ListAudit(150)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"audit": logs})
}

func (h *Hub) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	if clean == "/" {
		clean = "/index.html"
	}

	// 1. Prefer explicit STATIC_DIR on disk when configured and present
	if h.cfg.StaticDir != "" {
		full := filepath.Join(h.cfg.StaticDir, filepath.FromSlash(clean))
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			if strings.HasPrefix(clean, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			if clean == "/manifest.webmanifest" {
				w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
			} else if clean == "/sw.js" {
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
				w.Header().Set("Service-Worker-Allowed", "/")
			}
			http.ServeFile(w, r, full)
			return
		}
		indexPath := filepath.Join(h.cfg.StaticDir, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, indexPath)
			return
		}
	}

	// 2. Fallback to embedded frontend bundle (single-binary distribution!)
	if h.embedFS != nil {
		rel := strings.TrimPrefix(clean, "/")
		if f, err := h.embedFS.Open(rel); err == nil {
			st, _ := f.Stat()
			f.Close()
			if st != nil && !st.IsDir() {
				if strings.HasPrefix(clean, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				if clean == "/manifest.webmanifest" {
					w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
				} else if clean == "/sw.js" {
					w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
					w.Header().Set("Service-Worker-Allowed", "/")
				}
				http.FileServer(http.FS(h.embedFS)).ServeHTTP(w, r)
				return
			}
		}
		if b, err := fs.ReadFile(h.embedFS, "index.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
			return
		}
	}

	http.Error(w, "Frontend bundle not built yet — run frontend build or copy dist/", http.StatusServiceUnavailable)
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
