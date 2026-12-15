package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"

	"oci-monitor-anything/internal/oci"
	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/telemetry"
)

var version = "1.1.0"

func appVersion() string {
	return strings.TrimPrefix(strings.TrimSpace(version), "v")
}

// resolveNodeID picks a stable node identifier that survives Docker container recreation:
// 1. Explicit NODE_ID env var
// 2. Host-mounted /host/etc/hostname (when running in Docker)
// 3. OCI IMDSv2 instance displayName (when running inside a container on OCI)
// 4. OS hostname fallback
func resolveNodeID() string {
	if v := strings.TrimSpace(os.Getenv("NODE_ID")); v != "" {
		return v
	}
	if b, err := os.ReadFile("/host/etc/hostname"); err == nil {
		if h := strings.TrimSpace(string(b)); h != "" {
			return h
		}
	}
	_, inDocker := os.Stat("/.dockerenv")
	_, inPodman := os.Stat("/run/.containerenv")
	if inDocker == nil || inPodman == nil {
		req, err := http.NewRequest("GET", "http://169.254.169.254/opc/v2/instance/displayName", nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer Oracle")
			cl := &http.Client{Timeout: 2 * time.Second}
			if resp, err := cl.Do(req); err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					if b, err := io.ReadAll(io.LimitReader(resp.Body, 256)); err == nil {
						if name := strings.TrimSpace(string(b)); name != "" {
							return name
						}
					}
				}
			}
		}
	}
	h, _ := os.Hostname()
	return strings.TrimSpace(h)
}

func main() {
	checkOCI := flag.Bool("check-oci", false, "Run OCI IMDSv2 & IAM preflight diagnostics and exit")
	setupBudget := flag.Bool("setup-budget", false, "Create or update OCI budget alert guard and exit")
	budgetAmount := flag.Float64("amount", oci.DefaultBudgetAmount, "Budget threshold amount (used with --setup-budget)")
	budgetEmail := flag.String("email", "", "Recipient email(s) comma-separated (auto-detects OCI IAM email if empty)")
	budgetType := flag.String("type", "ACTUAL", "Budget alert rule type: ACTUAL or FORECAST")
	budgetName := flag.String("name", oci.DefaultBudgetName, "Budget display name")
	showVersion := flag.Bool("version", false, "Print agent version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("oci-ma-agent v%s\n", appVersion())
		return
	}

	nodeID := resolveNodeID()

	if *checkOCI {
		fin := oci.NewCollector(nodeID)
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		results := fin.RunPreflightCheck(ctx)
		allOK := true
		fmt.Printf("OCI-MonitorAnything Preflight Check (node=%s)\n", nodeID)
		fmt.Println("------------------------------------------------------------")
		for _, r := range results {
			mark := "PASS"
			if !r.OK {
				mark = "FAIL"
				if !strings.Contains(r.Detail, "optional") {
					allOK = false
				}
			}
			fmt.Printf("[%s] %-40s %s\n", mark, r.Name, r.Detail)
		}
		if !allOK {
			os.Exit(1)
		}
		return
	}

	if *setupBudget {
		fin := oci.NewCollector(nodeID)
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := fin.UpsertBudget(ctx, protocol.RPCUpsertBudgetRequest{
			Name:     *budgetName,
			Amount:   *budgetAmount,
			Email:    *budgetEmail,
			RuleType: *budgetType,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("OK: %s\n", res.Message)
		return
	}

	hubURL := strings.TrimSpace(os.Getenv("HUB_WS_URL"))
	if hubURL == "" {
		hubURL = "ws://127.0.0.1:9105/api/agent/ws"
	}
	token := strings.TrimSpace(os.Getenv("AGENT_TOKEN"))
	if token == "" {
		log.Fatal("AGENT_TOKEN is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tel := telemetry.NewCollector(nodeID)
	fin := oci.NewCollector(nodeID)

	// Warm up CPU/Net/Disk delta baselines before first send
	_ = tel.CollectMetric()
	_ = tel.CollectTopProcesses(15, 1)
	time.Sleep(800 * time.Millisecond)

	meta := tel.CollectMeta(appVersion())
	log.Printf("[agent] starting node=%s region=%s hub=%s", nodeID, meta.Region, hubURL)

	var (
		finMu        sync.RWMutex
		lastFinOps   *protocol.FinOpsSnapshot
		finopsNotify = make(chan protocol.FinOpsSnapshot, 4)
	)

	finopsInterval := 15 * time.Minute
	if rawInt := strings.TrimSpace(os.Getenv("FINOPS_INTERVAL_MIN")); rawInt != "" {
		if mins, err := strconv.Atoi(rawInt); err == nil && mins >= 5 && mins <= 1440 {
			finopsInterval = time.Duration(mins) * time.Minute
		}
	}

	// Background OCI FinOps loop (startup + FINOPS_INTERVAL_MIN, default 15m)
	go func() {
		runCollect := func() {
			log.Printf("[agent] collecting OCI FinOps snapshot...")
			snap := fin.Collect(ctx)
			finMu.Lock()
			lastFinOps = &snap
			finMu.Unlock()
			select {
			case finopsNotify <- snap:
			default:
			}
			log.Printf("[agent] OCI FinOps collected status=%s tier=%s(%s) cost_mtd=%.2f %s errors=%d",
				snap.Status, snap.Account, snap.AccountSource, snap.CostMTD, snap.Currency, len(snap.Errors))
		}
		runCollect()
		t := time.NewTicker(finopsInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				runCollect()
			}
		}
	}()

	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		sessStart := time.Now()
		err := runSession(ctx, hubURL, nodeID, token, &meta, tel, fin, &finMu, &lastFinOps, finopsNotify)
		if ctx.Err() != nil {
			return
		}
		// Reset reconnect backoff after any healthy session so restarts reconnect in 2s
		if time.Since(sessStart) >= 30*time.Second {
			backoff = 2 * time.Second
		}
		log.Printf("[agent] disconnected: %v — reconnecting in %s", err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 20*time.Second {
			backoff = backoff * 2
			if backoff > 20*time.Second {
				backoff = 20 * time.Second
			}
		}
	}
}

func runSession(
	ctx context.Context,
	hubURL, nodeID, token string,
	meta *protocol.NodeMeta,
	tel *telemetry.Collector,
	fin *oci.Collector,
	finMu *sync.RWMutex,
	lastFinOps **protocol.FinOpsSnapshot,
	finopsNotify chan protocol.FinOpsSnapshot,
) error {
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+token)
	hdr.Set("X-Node-ID", nodeID)
	hdr.Set("User-Agent", "Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 OCI-NOC-Agent/"+appVersion())

	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
	}
	conn, resp, err := dialer.DialContext(ctx, hubURL, hdr)
	if err != nil {
		if resp != nil {
			log.Printf("[agent] dial HTTP status=%d", resp.StatusCode)
		}
		return err
	}
	defer conn.Close()
	log.Printf("[agent] connected to hub %s", hubURL)

	var writeMu sync.Mutex
	sendJSON := func(msg protocol.WSMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return conn.WriteJSON(msg)
	}

	conn.SetReadLimit(2 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.PongMessage, []byte(appData))
	})
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	// Send initial hello + metadata
	*meta = tel.CollectMeta(appVersion())
	metaBytes, _ := json.Marshal(meta)
	if err := sendJSON(protocol.WSMessage{Type: "hello", Payload: metaBytes}); err != nil {
		return err
	}

	// Send cached FinOps immediately if already ready
	finMu.RLock()
	cached := *lastFinOps
	finMu.RUnlock()
	if cached != nil {
		b, _ := json.Marshal(cached)
		_ = sendJSON(protocol.WSMessage{Type: "finops", Payload: b})
	}

	sessCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	errCh := make(chan error, 2)

	// Reader goroutine (handles RPC requests from Hub)
	go func() {
		for {
			var msg protocol.WSMessage
			if err := conn.ReadJSON(&msg); err != nil {
				errCh <- err
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			if msg.Type == "rpc_req" {
				go handleRPC(sessCtx, msg, tel, fin, finMu, lastFinOps, sendJSON)
			}
		}
	}()

	// Writer loop (telemetry every 3s, services every 9s, security every 30s, ping every 20s)
	telTicker := time.NewTicker(3 * time.Second)
	pingTicker := time.NewTicker(20 * time.Second)
	defer telTicker.Stop()
	defer pingTicker.Stop()

	tick := 0
	sendTelemetry := func() error {
		m := tel.CollectMetric()
		push := protocol.TelemetryPush{
			Metric:    m,
			Processes: tel.CollectTopProcesses(15, m.RAMTotal),
		}
		if tick%3 == 0 {
			push.Services = tel.CollectServices(sessCtx)
			if containers := tel.CollectContainers(sessCtx); containers != nil {
				push.Containers = containers
				push.ContainersSynced = true
			}
		}
		if tick%10 == 0 {
			sec := tel.CollectSecurity(sessCtx)
			push.Security = &sec
		}
		if tick%100 == 0 {
			*meta = tel.CollectMeta(appVersion())
			push.Meta = meta
		}
		tick++
		b, _ := json.Marshal(push)
		return sendJSON(protocol.WSMessage{Type: "telemetry", Payload: b})
	}

	// Push first sample immediately
	if err := sendTelemetry(); err != nil {
		return err
	}

	for {
		select {
		case <-sessCtx.Done():
			return sessCtx.Err()
		case err := <-errCh:
			return err
		case snap := <-finopsNotify:
			b, _ := json.Marshal(snap)
			if err := sendJSON(protocol.WSMessage{Type: "finops", Payload: b}); err != nil {
				return err
			}
		case <-telTicker.C:
			if err := sendTelemetry(); err != nil {
				return err
			}
		case <-pingTicker.C:
			writeMu.Lock()
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			err := conn.WriteMessage(websocket.PingMessage, []byte("hb"))
			writeMu.Unlock()
			if err != nil {
				return err
			}
		}
	}
}

func handleRPC(
	ctx context.Context,
	msg protocol.WSMessage,
	tel *telemetry.Collector,
	fin *oci.Collector,
	finMu *sync.RWMutex,
	lastFinOps **protocol.FinOpsSnapshot,
	sendJSON func(protocol.WSMessage) error,
) {
	reply := func(payload interface{}, err error) {
		res := protocol.WSMessage{Type: "rpc_res", ReqID: msg.ReqID, Action: msg.Action}
		if err != nil {
			res.Error = err.Error()
		} else if payload != nil {
			b, _ := json.Marshal(payload)
			res.Payload = b
		}
		_ = sendJSON(res)
	}

	switch msg.Action {
	case "get_logs":
		var req protocol.RPCLogsRequest
		if err := json.Unmarshal(msg.Payload, &req); err != nil {
			reply(nil, err)
			return
		}
		out, err := tel.GetUnitLogs(ctx, req)
		reply(out, err)

	case "service_action":
		var req protocol.RPCServiceActionRequest
		if err := json.Unmarshal(msg.Payload, &req); err != nil {
			reply(nil, err)
			return
		}
		out, err := tel.ControlService(ctx, req)
		reply(out, err)

	case "get_container_logs":
		var req protocol.RPCContainerLogsRequest
		if err := json.Unmarshal(msg.Payload, &req); err != nil {
			reply(nil, err)
			return
		}
		out, err := tel.GetContainerLogs(ctx, req)
		reply(out, err)

	case "container_action":
		var req protocol.RPCContainerActionRequest
		if err := json.Unmarshal(msg.Payload, &req); err != nil {
			reply(nil, err)
			return
		}
		out, err := tel.ControlContainer(ctx, req)
		reply(out, err)

	case "refresh_finops":
		snap := fin.Collect(ctx)
		finMu.Lock()
		*lastFinOps = &snap
		finMu.Unlock()
		b, _ := json.Marshal(snap)
		_ = sendJSON(protocol.WSMessage{Type: "finops", Payload: b})
		reply(snap, nil)

	case "upsert_budget":
		var req protocol.RPCUpsertBudgetRequest
		if err := json.Unmarshal(msg.Payload, &req); err != nil {
			reply(nil, err)
			return
		}
		res, err := fin.UpsertBudget(ctx, req)
		if err == nil {
			// Immediately re-collect and push updated FinOps snapshot
			go func() {
				rctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				snap := fin.Collect(rctx)
				finMu.Lock()
				*lastFinOps = &snap
				finMu.Unlock()
				b, _ := json.Marshal(snap)
				_ = sendJSON(protocol.WSMessage{Type: "finops", Payload: b})
			}()
		}
		reply(res, err)

	case "disk_breakdown":
		out, err := tel.DiskBreakdown(ctx)
		reply(out, err)

	case "nginx_reload":
		out := tel.NginxTestAndReload(ctx)
		if !out.OK {
			reply(out, fmt.Errorf("%s", out.Output))
			return
		}
		reply(out, nil)

	case "journal_vacuum":
		out := tel.JournalVacuum(ctx)
		if !out.OK {
			reply(out, fmt.Errorf("%s", out.Output))
			return
		}
		reply(out, nil)

	default:
		reply(nil, os.ErrInvalid)
	}
}
