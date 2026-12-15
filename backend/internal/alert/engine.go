package alert

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
	"oci-monitor-anything/internal/telegram"
)

// Thresholds holds configurable alert trigger levels (persisted in SQLite settings).
type Thresholds struct {
	RAMWarn  float64 `json:"alert_ram_warn"`
	RAMCrit  float64 `json:"alert_ram_crit"`
	DiskWarn float64 `json:"alert_disk_warn"`
	DiskCrit float64 `json:"alert_disk_crit"`
	SSLDays  int     `json:"alert_ssl_days"`
}

func DefaultThresholds() Thresholds {
	return Thresholds{
		RAMWarn:  90,
		RAMCrit:  95,
		DiskWarn: 85,
		DiskCrit: 93,
		SSLDays:  14,
	}
}

func NormalizeThresholds(t Thresholds) Thresholds {
	def := DefaultThresholds()
	if t.RAMWarn <= 0 {
		t.RAMWarn = def.RAMWarn
	}
	if t.RAMCrit <= 0 {
		t.RAMCrit = def.RAMCrit
	}
	if t.DiskWarn <= 0 {
		t.DiskWarn = def.DiskWarn
	}
	if t.DiskCrit <= 0 {
		t.DiskCrit = def.DiskCrit
	}
	if t.SSLDays <= 0 {
		t.SSLDays = def.SSLDays
	}
	if t.RAMWarn < 50 {
		t.RAMWarn = 50
	} else if t.RAMWarn > 95 {
		t.RAMWarn = 95
	}
	if t.RAMCrit < t.RAMWarn+2 {
		t.RAMCrit = t.RAMWarn + 2
	}
	if t.RAMCrit > 99 {
		t.RAMCrit = 99
	}
	if t.DiskWarn < 50 {
		t.DiskWarn = 50
	} else if t.DiskWarn > 95 {
		t.DiskWarn = 95
	}
	if t.DiskCrit < t.DiskWarn+2 {
		t.DiskCrit = t.DiskWarn + 2
	}
	if t.DiskCrit > 99 {
		t.DiskCrit = 99
	}
	if t.SSLDays < 3 {
		t.SSLDays = 3
	} else if t.SSLDays > 60 {
		t.SSLDays = 60
	}
	return t
}

type Engine struct {
	store     *store.Store
	tg        *telegram.Client
	tgEnabled bool

	mu               sync.Mutex
	thresholds       Thresholds
	sshAlertEnabled  bool
	onPushAlert      func(title, body, severity, nodeID string)
	onWebhookEvent   func(evType, severity, nodeID, source, title, detail string, durationSec int64)
	svcDownSince     map[string]time.Time
	dockerWasRunning map[string]bool
	dockerDownSince  map[string]time.Time
	sshInitialized   map[string]bool
	sshActiveKeys    map[string]map[string]protocol.SSHSession
	sshLastNotified  map[string]time.Time
}

const sshNotifyCooldown = 10 * time.Minute

func NewEngine(st *store.Store, tgClient *telegram.Client, tgEnabled bool) *Engine {
	e := &Engine{
		store:            st,
		tg:               tgClient,
		tgEnabled:        tgEnabled && tgClient != nil && tgClient.Configured(),
		thresholds:       DefaultThresholds(),
		sshAlertEnabled:  true,
		svcDownSince:     make(map[string]time.Time),
		dockerWasRunning: make(map[string]bool),
		dockerDownSince:  make(map[string]time.Time),
		sshInitialized:   make(map[string]bool),
		sshActiveKeys:    make(map[string]map[string]protocol.SSHSession),
		sshLastNotified:  make(map[string]time.Time),
	}
	e.LoadThresholdsFromStore()
	return e
}

func (e *Engine) Thresholds() Thresholds {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.thresholds
}

// ForgetNode purges all in-memory alert tracking state for a deleted server
// so re-adding a node with the same ID starts from a clean baseline.
func (e *Engine) ForgetNode(nodeID string) {
	if nodeID == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.sshInitialized, nodeID)
	delete(e.sshActiveKeys, nodeID)
	svcPrefix := "svc_down:" + nodeID + ":"
	for k := range e.svcDownSince {
		if strings.HasPrefix(k, svcPrefix) {
			delete(e.svcDownSince, k)
		}
	}
	dkPrefix := "docker_down:" + nodeID + ":"
	for k := range e.dockerWasRunning {
		if strings.HasPrefix(k, dkPrefix) {
			delete(e.dockerWasRunning, k)
		}
	}
	for k := range e.dockerDownSince {
		if strings.HasPrefix(k, dkPrefix) {
			delete(e.dockerDownSince, k)
		}
	}
	sshPrefix := "ssh_login:" + nodeID + ":"
	for k := range e.sshLastNotified {
		if strings.HasPrefix(k, sshPrefix) {
			delete(e.sshLastNotified, k)
		}
	}
}

func (e *Engine) SetThresholds(t Thresholds) Thresholds {
	norm := NormalizeThresholds(t)
	e.mu.Lock()
	e.thresholds = norm
	e.mu.Unlock()
	return norm
}

func (e *Engine) LoadThresholdsFromStore() Thresholds {
	t := DefaultThresholds()
	if e.store != nil {
		if v, ok := e.store.GetSetting("alert_ram_warn"); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				t.RAMWarn = f
			}
		}
		if v, ok := e.store.GetSetting("alert_ram_crit"); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				t.RAMCrit = f
			}
		}
		if v, ok := e.store.GetSetting("alert_disk_warn"); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				t.DiskWarn = f
			}
		}
		if v, ok := e.store.GetSetting("alert_disk_crit"); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				t.DiskCrit = f
			}
		}
		if v, ok := e.store.GetSetting("alert_ssl_days"); ok {
			if n, err := strconv.Atoi(v); err == nil {
				t.SSLDays = n
			}
		}
		if v, ok := e.store.GetSetting("alert_ssh_login"); ok {
			e.SetSSHAlertEnabled(v == "1" || v == "true")
		}
	}
	return e.SetThresholds(t)
}

func (e *Engine) SSHAlertEnabled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sshAlertEnabled
}

func (e *Engine) SetSSHAlertEnabled(enabled bool) {
	e.mu.Lock()
	e.sshAlertEnabled = enabled
	e.mu.Unlock()
}

// SetPushHook attaches an optional asynchronous callback (e.g., Web Push) fired on new critical/warning alerts.
func (e *Engine) SetPushHook(fn func(title, body, severity, nodeID string)) {
	e.mu.Lock()
	e.onPushAlert = fn
	e.mu.Unlock()
}

// SetWebhookHook attaches an optional asynchronous callback fired on new alerts and recoveries.
func (e *Engine) SetWebhookHook(fn func(evType, severity, nodeID, source, title, detail string, durationSec int64)) {
	e.mu.Lock()
	e.onWebhookEvent = fn
	e.mu.Unlock()
}

func (e *Engine) TelegramConfigured() bool {
	return e.tg != nil && e.tg.Configured()
}

func (e *Engine) TelegramEnabled() bool {
	return e.tgEnabled
}

func (e *Engine) SendTelegramHTML(richHTML string, markup *telegram.InlineKeyboardMarkup) error {
	_, err := e.sendTelegramHTMLWithID(richHTML, markup)
	return err
}

func (e *Engine) sendTelegramHTMLWithID(richHTML string, markup *telegram.InlineKeyboardMarkup) (int64, error) {
	if !e.TelegramConfigured() {
		return 0, fmt.Errorf("telegram not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if msgID, err := e.tg.SendRichMessage(ctx, "", richHTML, nil, markup, false); err == nil {
		return msgID, nil
	}
	return e.tg.SendMessage(ctx, "", richHTML, markup, false)
}

func (e *Engine) trigger(ruleKey, severity, nodeID, source, title, detail string) {
	e.triggerWithAction(ruleKey, severity, nodeID, source, title, detail, "")
}

func (e *Engine) triggerWithAction(ruleKey, severity, nodeID, source, title, detail, restartUnit string) {
	rec, isNew, err := e.store.UpsertAlert(ruleKey, severity, nodeID, source, title, detail)
	if err != nil || rec == nil {
		return
	}
	if isNew && (severity == "critical" || severity == "warning" || source == "ssh-watchdog") {
		if silenced, _ := e.store.IsUnderMaintenance(nodeID); silenced {
			return
		}
		if e.tgEnabled {
			card := telegram.FormatAlertCard(*rec, "", "")
			kb := telegram.AlertKeyboard(rec.ID, false, restartUnit)
			if msgID, err := e.sendTelegramHTMLWithID(card, kb); err == nil {
				_ = e.store.MarkAlertNotified(rec.ID, msgID)
			}
		}
		e.mu.Lock()
		pushFn := e.onPushAlert
		hookFn := e.onWebhookEvent
		e.mu.Unlock()
		if pushFn != nil {
			go pushFn(title, detail, severity, nodeID)
		}
		if hookFn != nil {
			go hookFn("alert", severity, nodeID, source, title, detail, 0)
		}
	}
}

func (e *Engine) resolve(ruleKey, title, nodeID string) {
	resolved, startedTS, origMsgID, rec, err := e.store.ResolveAlertByRule(ruleKey)
	if err == nil && resolved {
		if silenced, _ := e.store.IsUnderMaintenance(nodeID); silenced {
			return
		}
		if e.tgEnabled {
			// Auto-clean the original red alert message in place so no stale action buttons remain
			if origMsgID > 0 && rec != nil {
				go func(mid int64, r protocol.AlertRecord) {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					_ = e.tg.EditRichMessage(ctx, "", mid, telegram.FormatAlertCard(r, "", ""), nil, telegram.AlertKeyboard(0, true, ""))
				}(origMsgID, *rec)
			}
			card := telegram.FormatResolvedCard(title, nodeID, ruleKey, startedTS)
			kb := telegram.AlertKeyboard(0, true, "")
			_ = e.SendTelegramHTML(card, kb)
		}
		e.mu.Lock()
		hookFn := e.onWebhookEvent
		e.mu.Unlock()
		if hookFn != nil {
			dur := time.Now().Unix() - startedTS
			if dur < 1 {
				dur = 1
			}
			src := "system"
			if rec != nil && rec.Source != "" {
				src = rec.Source
			}
			go hookFn("resolved", "info", nodeID, src, title, telegram.L("Recovered and operating normally.", "Sudah pulih dan berjalan normal."), dur)
		}
	}
}

// resolveQuiet marks an informational alert (such as an ended SSH session) as resolved
// in SQLite and updates the original Telegram message in-place without sending a second
// noisy "resolved" notification message.
func (e *Engine) resolveQuiet(ruleKey, nodeID string) {
	resolved, _, origMsgID, rec, err := e.store.ResolveAlertByRule(ruleKey)
	if err != nil || !resolved {
		return
	}
	if silenced, _ := e.store.IsUnderMaintenance(nodeID); silenced {
		return
	}
	if e.tgEnabled && origMsgID > 0 && rec != nil {
		go func(mid int64, r protocol.AlertRecord) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = e.tg.EditRichMessage(ctx, "", mid, telegram.FormatAlertCard(r, "", ""), nil, telegram.AlertKeyboard(0, true, ""))
		}(origMsgID, *rec)
	}
}

func (e *Engine) EvaluateTelemetry(nodeID string, m protocol.MetricSample, services []protocol.ServiceInfo) {
	e.resolve("node_offline:"+nodeID, telegram.L("Node offline: ", "Server terputus: ")+nodeID, nodeID)

	th := e.Thresholds()
	if m.RAMPct >= th.RAMCrit {
		e.trigger("ram_high:"+nodeID, "critical", nodeID, "memory",
			fmt.Sprintf(telegram.L("Critical RAM usage on %s (%.1f%%)", "Penggunaan RAM kritis pada %s (%.1f%%)"), nodeID, m.RAMPct),
			fmt.Sprintf(telegram.L("Memory at %.1f%% (available %.1f GiB)", "Memori terpakai %.1f%% (tersedia %.1f GiB)"), m.RAMPct, float64(m.RAMAvail)/1073741824.0))
	} else if m.RAMPct >= th.RAMWarn {
		e.trigger("ram_high:"+nodeID, "warning", nodeID, "memory",
			fmt.Sprintf(telegram.L("High RAM usage on %s (%.1f%%)", "Penggunaan RAM tinggi pada %s (%.1f%%)"), nodeID, m.RAMPct),
			fmt.Sprintf(telegram.L("Memory at %.1f%% (available %.1f GiB)", "Memori terpakai %.1f%% (tersedia %.1f GiB)"), m.RAMPct, float64(m.RAMAvail)/1073741824.0))
	} else if m.RAMPct < th.RAMWarn-5 {
		e.resolve("ram_high:"+nodeID, telegram.L("High RAM usage on ", "Penggunaan RAM tinggi pada ")+nodeID, nodeID)
	}

	if m.DiskUsedPct >= th.DiskCrit {
		e.trigger("disk_high:"+nodeID, "critical", nodeID, "storage",
			fmt.Sprintf(telegram.L("Critical disk usage on %s (%.1f%%)", "Kapasitas disk kritis pada %s (%.1f%%)"), nodeID, m.DiskUsedPct),
			fmt.Sprintf(telegram.L("Root filesystem / is %.1f%% full", "Kapasitas partisi utama / telah mencapai %.1f%%"), m.DiskUsedPct))
	} else if m.DiskUsedPct >= th.DiskWarn {
		e.trigger("disk_high:"+nodeID, "warning", nodeID, "storage",
			fmt.Sprintf(telegram.L("High disk usage on %s (%.1f%%)", "Kapasitas disk hampir penuh pada %s (%.1f%%)"), nodeID, m.DiskUsedPct),
			fmt.Sprintf(telegram.L("Root filesystem / is %.1f%% full", "Kapasitas partisi utama / telah mencapai %.1f%%"), m.DiskUsedPct))
	} else if m.DiskUsedPct < th.DiskWarn-3 {
		e.resolve("disk_high:"+nodeID, telegram.L("High disk usage on ", "Kapasitas disk hampir penuh pada ")+nodeID, nodeID)
	}

	now := time.Now()
	presentRules := make(map[string]bool, len(services))

	for _, svc := range services {
		key := fmt.Sprintf("svc_down:%s:%s", nodeID, svc.Unit)
		presentRules[key] = true

		// Ignore healthy or normal transient states during graceful reloads/restarts
		if svc.ActiveState == "active" {
			e.mu.Lock()
			delete(e.svcDownSince, key)
			e.mu.Unlock()
			e.resolve(key, fmt.Sprintf(telegram.L("Service %s on %s", "Layanan %s pada %s"), svc.Unit, nodeID), nodeID)
			continue
		}
		if svc.ActiveState == "activating" || svc.ActiveState == "reloading" {
			continue
		}

		isDown := svc.ActiveState == "failed" || (svc.CanControl && svc.ActiveState != "active")
		if !isDown {
			continue
		}

		// Anti-flap grace period: require 10s for 'failed', 15s for 'deactivating'/'inactive'
		// so normal `systemctl restart` transitions never spam false-positive alerts.
		grace := 15 * time.Second
		if svc.ActiveState == "failed" {
			grace = 10 * time.Second
		}

		e.mu.Lock()
		firstSeen, seen := e.svcDownSince[key]
		if !seen {
			e.svcDownSince[key] = now
			e.mu.Unlock()
			continue
		}
		elapsed := now.Sub(firstSeen)
		e.mu.Unlock()

		if elapsed < grace {
			continue
		}

		restartUnit := ""
		if svc.CanControl {
			restartUnit = svc.Unit
		}
		e.triggerWithAction(key, "critical", nodeID, "systemd",
			fmt.Sprintf(telegram.L("Service stopped: %s on %s", "Layanan berhenti: %s pada %s"), svc.Unit, nodeID),
			fmt.Sprintf(telegram.L("Unit %s detected as %s (%s)", "Unit %s terdeteksi %s (%s)"), svc.Unit, svc.ActiveState, svc.SubState),
			restartUnit)
	}

	// Auto-resolve stale svc_down alerts if a unit was uninstalled/disabled and disappeared from discovery
	if activeKeys, err := e.store.ListActiveServiceAlertRules(nodeID); err == nil {
		for _, k := range activeKeys {
			if !presentRules[k] {
				unit := strings.TrimPrefix(k, "svc_down:"+nodeID+":")
				e.mu.Lock()
				delete(e.svcDownSince, k)
				e.mu.Unlock()
				e.resolve(k, fmt.Sprintf(telegram.L("Service %s on %s", "Layanan %s pada %s"), unit, nodeID), nodeID)
			}
		}
	}
}

// EvaluateContainers raises Telegram/Web alerts when a running Docker container crashes, enters restart loop, or becomes unhealthy,
// and automatically resolves stale docker_down alerts if a container is removed (docker rm / docker compose down).
func (e *Engine) EvaluateContainers(nodeID string, containers []protocol.ContainerInfo) {
	now := time.Now()
	presentRules := make(map[string]bool, len(containers))

	for _, ct := range containers {
		key := fmt.Sprintf("docker_down:%s:%s", nodeID, ct.Name)
		presentRules[key] = true
		healthyRunning := ct.State == "running" && ct.Health != "unhealthy"
		if healthyRunning {
			e.mu.Lock()
			e.dockerWasRunning[key] = true
			delete(e.dockerDownSince, key)
			e.mu.Unlock()
			e.resolve(key, fmt.Sprintf(telegram.L("Container %s on %s", "Container %s pada %s"), ct.Name, nodeID), nodeID)
			continue
		}

		e.mu.Lock()
		wasRunning := e.dockerWasRunning[key]
		e.mu.Unlock()

		problem := ct.State == "restarting" || ct.State == "dead" || ct.Health == "unhealthy" || (ct.State == "exited" && wasRunning)
		if !problem {
			continue
		}

		e.mu.Lock()
		firstSeen, seen := e.dockerDownSince[key]
		if !seen {
			e.dockerDownSince[key] = now
			e.mu.Unlock()
			continue
		}
		elapsed := now.Sub(firstSeen)
		e.mu.Unlock()

		if elapsed < 15*time.Second {
			continue
		}

		sev := "critical"
		if ct.Health == "unhealthy" {
			sev = "warning"
		}
		e.trigger(key, sev, nodeID, "docker",
			fmt.Sprintf(telegram.L("Container issue: %s on %s", "Masalah container: %s pada %s"), ct.Name, nodeID),
			fmt.Sprintf(telegram.L("Container %s (%s) state=%s (%s)", "Container %s (%s) status=%s (%s)"), ct.Name, ct.Image, ct.State, ct.Status))
	}

	// Auto-resolve stale docker_down alerts if a container was removed
	if e.store != nil {
		if activeKeys, err := e.store.ListActiveDockerAlertRules(nodeID); err == nil {
			for _, k := range activeKeys {
				if !presentRules[k] {
					name := strings.TrimPrefix(k, "docker_down:"+nodeID+":")
					e.mu.Lock()
					delete(e.dockerWasRunning, k)
					delete(e.dockerDownSince, k)
					e.mu.Unlock()
					e.resolve(k, fmt.Sprintf(telegram.L("Container %s on %s", "Container %s pada %s"), name, nodeID), nodeID)
				}
			}
		}
	}
}

func (e *Engine) EvaluateFinOps(snap protocol.FinOpsSnapshot) {
	nodeID := snap.NodeID
	if snap.Status != "ok" {
		return
	}
	costKey := "oci_cost:" + nodeID
	if snap.CostMTD > 0.009 || snap.CostYesterday > 0.009 {
		e.trigger(costKey, "critical", nodeID, "oci-finops",
			fmt.Sprintf(telegram.L("OCI spend detected on %s (%s %.2f MTD)", "Tagihan OCI terdeteksi pada %s (%s %.2f MTD)"), nodeID, snap.Currency, snap.CostMTD),
			fmt.Sprintf(telegram.L("Yesterday: %s %.2f | MTD: %s %.2f — check Always Free limits immediately.", "Kemarin: %s %.2f | Bulan Berjalan: %s %.2f — segera periksa batas Always Free."), snap.Currency, snap.CostYesterday, snap.Currency, snap.CostMTD))
	} else {
		e.resolve(costKey, telegram.L("OCI spend detected on ", "Tagihan OCI terdeteksi pada ")+nodeID, nodeID)
	}

	idleKey := "oci_idle:" + nodeID
	if snap.IdleCPUP95 != nil && snap.IdleRAMP95 != nil && !snap.IdleSafe {
		e.trigger(idleKey, "warning", nodeID, "oci-finops",
			fmt.Sprintf(telegram.L("OCI Idle Warning (<20%%) on %s", "Peringatan Idle OCI (<20%%) pada %s"), nodeID),
			fmt.Sprintf(telegram.L("7d p95 CPU (%.1f%%) and RAM (%.1f%%) are both below the 20%% threshold", "CPU p95 (%.1f%%) dan RAM p95 (%.1f%%) dalam 7 hari terakhir keduanya di bawah batas 20%%"), *snap.IdleCPUP95, *snap.IdleRAMP95))
	} else if snap.IdleSafe {
		e.resolve(idleKey, telegram.L("OCI Idle Warning (<20%) on ", "Peringatan Idle OCI (<20%) pada ")+nodeID, nodeID)
	}
}

// EvaluateSSH monitors active SSH sessions per node and alerts immediately on newly established remote logins.
// First frame establishes a silent baseline so restarts never trigger false-positive notifications.
func (e *Engine) EvaluateSSH(nodeID string, sessions []protocol.SSHSession) {
	if !e.SSHAlertEnabled() {
		return
	}
	cur := make(map[string]protocol.SSHSession, len(sessions))
	for _, s := range sessions {
		from := strings.TrimSpace(s.From)
		tty := strings.TrimSpace(s.TTY)
		user := strings.TrimSpace(s.User)
		if user == "" || from == "" || from == "-" || strings.EqualFold(from, "local") || from == "127.0.0.1" || from == "::1" {
			continue
		}
		// Defense-in-depth: ignore legacy unauthenticated pre-auth fallback entries (tty="ssh" or [priv]/[net])
		// and malformed clock strings mistakenly parsed as IPs (e.g. "23:38").
		if tty == "" || strings.EqualFold(tty, "ssh") || strings.Contains(tty, "[") {
			continue
		}
		if strings.Contains(from, ":") && net.ParseIP(from) == nil {
			continue
		}
		key := fmt.Sprintf("%s|%s", user, from)
		cur[key] = s
	}

	e.mu.Lock()
	initialized := e.sshInitialized[nodeID]
	prev := e.sshActiveKeys[nodeID]
	if !initialized {
		e.sshInitialized[nodeID] = true
		e.sshActiveKeys[nodeID] = cur
		e.mu.Unlock()
		// Cleanly resolve any stale active ssh_login alerts left over in SQLite from before a Hub restart
		// whose SSH session is no longer open on this node.
		if e.store != nil {
			if existing, err := e.store.ListAlerts(100); err == nil {
				prefix := "ssh_login:" + nodeID + ":"
				for _, a := range existing {
					if a.Status == "resolved" || !strings.HasPrefix(a.RuleKey, prefix) {
						continue
					}
					rest := strings.TrimPrefix(a.RuleKey, prefix)
					parts := strings.SplitN(rest, ":", 2)
					if len(parts) == 2 {
						k := parts[0] + "|" + parts[1]
						if _, stillOpen := cur[k]; stillOpen {
							continue
						}
					}
					e.resolveQuiet(a.RuleKey, nodeID)
				}
			}
		}
		return
	}
	var newSessions []protocol.SSHSession
	now := time.Now()
	if len(e.sshLastNotified) > 200 {
		for k, ts := range e.sshLastNotified {
			if now.Sub(ts) >= sshNotifyCooldown {
				delete(e.sshLastNotified, k)
			}
		}
	}
	for k, s := range cur {
		if _, existed := prev[k]; !existed {
			coolKey := nodeID + "|" + k
			if last, ok := e.sshLastNotified[coolKey]; ok && now.Sub(last) < sshNotifyCooldown {
				continue
			}
			e.sshLastNotified[coolKey] = now
			newSessions = append(newSessions, s)
		}
	}
	var endedSessions []protocol.SSHSession
	for k, s := range prev {
		if _, stillOpen := cur[k]; !stillOpen {
			endedSessions = append(endedSessions, s)
		}
	}
	e.sshActiveKeys[nodeID] = cur
	e.mu.Unlock()

	for _, s := range newSessions {
		ruleKey := fmt.Sprintf("ssh_login:%s:%s:%s", nodeID, s.User, s.From)
		loc := ""
		if s.City != "" && s.CountryCode != "" {
			loc = fmt.Sprintf(" (%s, %s)", s.City, s.CountryCode)
		} else if s.Country != "" {
			loc = fmt.Sprintf(" (%s)", s.Country)
		}
		isp := ""
		if s.ISP != "" {
			isp = " · " + s.ISP
		}
		e.trigger(ruleKey, "info", nodeID, "ssh-watchdog",
			fmt.Sprintf(telegram.L("SSH login detected: %s@%s", "Login SSH baru terdeteksi: %s@%s"), s.User, nodeID),
			fmt.Sprintf(telegram.L("Remote IP %s%s%s on %s", "IP asal %s%s%s pada %s"), s.From, loc, isp, s.TTY))
	}
	for _, s := range endedSessions {
		ruleKey := fmt.Sprintf("ssh_login:%s:%s:%s", nodeID, s.User, s.From)
		e.resolveQuiet(ruleKey, nodeID)
	}
}

func (e *Engine) EvaluateProbes(views []protocol.ProbeView) {
	for _, v := range views {
		if v.Latest == nil {
			continue
		}
		downKey := fmt.Sprintf("probe_down:%d", v.ID)
		if !v.Latest.OK {
			consecFail := true
			if len(v.History) >= 2 && v.History[len(v.History)-2].OK {
				consecFail = false
			}
			if consecFail {
				e.trigger(downKey, "critical", v.NodeHint, "prober",
					fmt.Sprintf(telegram.L("Endpoint unreachable: %s", "Endpoint tidak dapat dijangkau: %s"), v.Name),
					fmt.Sprintf(telegram.L("%s failed: %s (TTFB %dms)", "%s gagal diakses: %s (TTFB %dms)"), v.URL, v.Latest.Error, v.Latest.TTFBMs))
			}
		} else {
			e.resolve(downKey, "Endpoint "+v.Name, v.NodeHint)
		}

		sslKey := fmt.Sprintf("ssl_exp:%d", v.ID)
		if v.Latest.SSLDaysLeft != nil {
			th := e.Thresholds()
			sslWarnDays := th.SSLDays
			sslCritDays := 5
			if sslWarnDays <= 5 {
				sslCritDays = sslWarnDays
			}
			days := *v.Latest.SSLDaysLeft
			if days <= sslCritDays {
				e.trigger(sslKey, "critical", v.NodeHint, "tls",
					fmt.Sprintf(telegram.L("TLS certificate expires in %d days: %s", "Sertifikat TLS berakhir dalam %d hari: %s"), days, v.Name),
					fmt.Sprintf(telegram.L("Certificate for %s (issuer: %s) expires in %d days", "Sertifikat %s (penerbit: %s) berakhir dalam %d hari"), v.URL, v.Latest.SSLIssuer, days))
			} else if days <= sslWarnDays {
				e.trigger(sslKey, "warning", v.NodeHint, "tls",
					fmt.Sprintf(telegram.L("TLS certificate renewing soon (%d days): %s", "Sertifikat TLS perlu diperbarui (%d hari): %s"), days, v.Name),
					fmt.Sprintf(telegram.L("Certificate for %s (issuer: %s) expires in %d days", "Sertifikat %s (penerbit: %s) berakhir dalam %d hari"), v.URL, v.Latest.SSLIssuer, days))
			} else {
				e.resolve(sslKey, telegram.L("TLS certificate ", "Sertifikat TLS ")+v.Name, v.NodeHint)
			}
		}
	}
}

func (e *Engine) EvaluateOfflineNodes(nodes []store.StoredNode) {
	now := time.Now().Unix()
	for _, n := range nodes {
		if n.LastSeen > 0 && now-n.LastSeen > 60 {
			e.trigger("node_offline:"+n.ID, "critical", n.ID, "heartbeat",
				fmt.Sprintf(telegram.L("Node offline: %s", "Server terputus: %s"), n.ID),
				fmt.Sprintf(telegram.L("No telemetry received from %s for %ds", "Tidak ada telemetri diterima dari %s selama %d detik"), n.ID, now-n.LastSeen))
		}
	}
}
