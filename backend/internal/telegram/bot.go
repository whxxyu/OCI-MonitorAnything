package telegram

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"oci-monitor-anything/internal/protocol"
)

type cachedChart struct {
	png  []byte
	snap FleetSnapshot
	ts   time.Time
}

// Bot runs the ultra-low-latency 2-way Telegram Bot API 10.5 NOC engine.
type Bot struct {
	client  *Client
	backend Backend
	ownerID int64

	schedMu      sync.RWMutex
	dailyHour    int // 0..23 in configured Location
	dailyEnabled bool

	// Zero-query hot caches for instant (<1ms server-side) tab transitions
	snapMu    sync.RWMutex
	snapCache FleetSnapshot
	snapTS    time.Time

	diskMu    sync.RWMutex
	diskCache map[string][]protocol.DiskDirEntry
	diskTS    time.Time

	chartMu    sync.RWMutex
	chartCache map[string]cachedChart
}

func NewBot(client *Client, backend Backend, dailyHour int, dailyEnabled bool) *Bot {
	ownerID, _ := strconv.ParseInt(strings.TrimSpace(client.ChatID()), 10, 64)
	if dailyHour < 0 || dailyHour > 23 {
		dailyEnabled = false
	}
	return &Bot{
		client:       client,
		backend:      backend,
		ownerID:      ownerID,
		dailyHour:    dailyHour,
		dailyEnabled: dailyEnabled,
		diskCache:    make(map[string][]protocol.DiskDirEntry),
		chartCache:   make(map[string]cachedChart),
	}
}

func (b *Bot) Client() *Client {
	return b.client
}

// UpdateSchedule updates daily briefing hour & enabled flag dynamically at runtime.
func (b *Bot) UpdateSchedule(hour int, enabled bool) {
	b.schedMu.Lock()
	if hour >= 0 && hour <= 23 {
		b.dailyHour = hour
	}
	b.dailyEnabled = enabled
	b.schedMu.Unlock()
	SetDailySchedule(hour, enabled)
}

func (b *Bot) Schedule() (int, bool) {
	b.schedMu.RLock()
	defer b.schedMu.RUnlock()
	return b.dailyHour, b.dailyEnabled
}

// registerCommands syncs native Telegram `/` command descriptions in the active language.
func (b *Bot) registerCommands(ctx context.Context) {
	if b == nil || !b.client.Configured() {
		return
	}
	cmds := []BotCommand{
		{Command: "start", Description: L("Open OCI monitoring command deck", "Buka Panel Utama pemantauan Oracle Cloud")},
		{Command: "daily", Description: L("Daily Always Free cost & 24h usage report", "Kirim laporan biaya harian Always Free & pemakaian 24 jam")},
		{Command: "digest", Description: L("Visual PNG telemetry chart & server summary", "Kirim grafik telemetri PNG dan ringkasan server")},
		{Command: "chart", Description: L("Render PNG telemetry chart (1h / 6h / 24h)", "Tampilkan grafik telemetri PNG (1 Jam / 6 Jam / 24 Jam)")},
		{Command: "nodes", Description: L("Compute, per-core CPU & top processes", "Lihat komputasi, CPU per-core, dan proses terberat")},
		{Command: "storage", Description: L("Boot volumes & directory breakdown", "Lihat kapasitas volume boot dan rincian direktori")},
		{Command: "finops", Description: L("OCI billing, Always Free quotas & email guards", "Lihat tagihan OCI, kuota Always Free, dan batas biaya email")},
		{Command: "ssl", Description: L("HTTPS endpoints latency & TLS certificate expiry", "Lihat latensi endpoint HTTPS dan masa berlaku sertifikat TLS")},
		{Command: "network", Description: L("Interconnect RTT, VNIC throughput & open ports", "Lihat latensi koneksi, VNIC, dan port terbuka")},
		{Command: "services", Description: L("Systemd services status across all nodes", "Lihat status layanan Systemd pada seluruh server")},
		{Command: "security", Description: L("Alerts, SSH, Fail2ban & operator audit log", "Lihat peringatan aktif, keamanan SSH, Fail2ban, dan riwayat audit")},
		{Command: "ops", Description: L("Server controls & quick actions (OCI, Nginx, logs)", "Kontrol server & aksi cepat (OCI, Nginx, log)")},
		{Command: "settings", Description: L("Bot settings (EN/ID language & daily report schedule)", "Pengaturan bot (bahasa EN/ID & jadwal laporan harian)")},
	}
	if err := b.client.SetMyCommands(ctx, cmds); err != nil {
		log.Printf("[tg-bot] setMyCommands warning: %v", err)
	} else {
		log.Printf("[tg-bot] registered %d slash commands on Telegram (lang=%s)", len(cmds), GetConfig().Lang)
	}
}

// InvalidateCharts clears cached PNG charts so subsequent renders reflect updated language/branding.
func (b *Bot) InvalidateCharts() {
	b.chartMu.Lock()
	b.chartCache = make(map[string]cachedChart)
	b.chartMu.Unlock()
}

// SwitchLanguage switches bot/alert/chart localization live, persists via Hub, and refreshes command menu.
func (b *Bot) SwitchLanguage(lang, actor string) string {
	norm := b.backend.SetLanguage(lang, actor)
	b.InvalidateCharts()
	go func() {
		rctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		b.registerCommands(rctx)
	}()
	go func() {
		_, _, _ = b.BuildChartCached("1h", true)
	}()
	return norm
}

// Start registers native slash commands, starts HTTP/2 keep-alive, warms caches, and launches polling.
func (b *Bot) Start(ctx context.Context) {
	if b == nil || !b.client.Configured() || b.ownerID == 0 {
		return
	}

	b.client.StartKeepAlive(ctx)

	go func() {
		regCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		b.registerCommands(regCtx)
	}()

	go b.cacheWarmLoop(ctx)
	go b.pollLoop(ctx)
	go b.dailyBriefingLoop(ctx)
}

func (b *Bot) cacheWarmLoop(ctx context.Context) {
	if fb, err := getFonts(); err == nil {
		_ = getBaseCanvas(fb)
	}
	b.refreshSnapshot()

	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(12 * time.Second):
			wctx, cancel := context.WithTimeout(ctx, 25*time.Second)
			b.refreshDiskCache(wctx, b.fastSnapshot())
			cancel()
		}
	}()

	snapTick := time.NewTicker(3 * time.Second)
	diskTick := time.NewTicker(5 * time.Minute)
	defer snapTick.Stop()
	defer diskTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-snapTick.C:
			b.refreshSnapshot()
		case <-diskTick.C:
			go func() {
				dctx, cancel := context.WithTimeout(ctx, 25*time.Second)
				b.refreshDiskCache(dctx, b.fastSnapshot())
				cancel()
			}()
		}
	}
}

func (b *Bot) refreshSnapshot() FleetSnapshot {
	snap := b.backend.Snapshot()
	b.snapMu.Lock()
	b.snapCache = snap
	b.snapTS = time.Now()
	b.snapMu.Unlock()
	return snap
}

func (b *Bot) fastSnapshot() FleetSnapshot {
	b.snapMu.RLock()
	ts := b.snapTS
	snap := b.snapCache
	b.snapMu.RUnlock()
	if !ts.IsZero() && time.Since(ts) < 10*time.Second && snap.Summary.NodesOnline > 0 {
		allHaveMetrics := true
		for _, n := range snap.Nodes {
			if n.Meta.Status == "online" && (n.Live == nil || n.Live.Metric == nil) {
				allHaveMetrics = false
				break
			}
		}
		if allHaveMetrics {
			return snap
		}
	}
	return b.refreshSnapshot()
}

func (b *Bot) refreshDiskCache(ctx context.Context, snap FleetSnapshot) map[string][]protocol.DiskDirEntry {
	out := make(map[string][]protocol.DiskDirEntry, len(snap.Nodes))
	type pair struct {
		id   string
		dirs []protocol.DiskDirEntry
	}
	ch := make(chan pair, len(snap.Nodes))
	for _, n := range snap.Nodes {
		go func(nodeID string) {
			dirs, _ := b.backend.DiskBreakdown(ctx, nodeID)
			ch <- pair{id: nodeID, dirs: dirs}
		}(n.Meta.ID)
	}
	for range snap.Nodes {
		p := <-ch
		if len(p.dirs) > 0 {
			out[p.id] = p.dirs
		}
	}
	if len(out) > 0 {
		b.diskMu.Lock()
		for k, v := range out {
			b.diskCache[k] = v
		}
		b.diskTS = time.Now()
		b.diskMu.Unlock()
	}
	return b.getCachedDisks()
}

func (b *Bot) getCachedDisks() map[string][]protocol.DiskDirEntry {
	b.diskMu.RLock()
	defer b.diskMu.RUnlock()
	cp := make(map[string][]protocol.DiskDirEntry, len(b.diskCache))
	for k, v := range b.diskCache {
		cp[k] = v
	}
	return cp
}

func (b *Bot) fastDiskBreakdowns(ctx context.Context, snap FleetSnapshot, bgRefresh bool) map[string][]protocol.DiskDirEntry {
	cached := b.getCachedDisks()
	if len(cached) > 0 {
		if bgRefresh {
			go func() {
				dctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()
				b.refreshDiskCache(dctx, snap)
			}()
		}
		return cached
	}
	return b.refreshDiskCache(ctx, snap)
}

func (b *Bot) pollLoop(ctx context.Context) {
	hr, en := b.Schedule()
	log.Printf("[tg-bot] Bot API 10.5 polling started (owner=%d, daily_enabled=%v, daily_hour=%02d:00 %s)", b.ownerID, en, hr, TZAbbr())
	var offset int64
	backoff := 2 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		updates, err := b.client.GetUpdates(ctx, offset, 25)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[tg-bot] getUpdates err: %v (retry %s)", err, backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = 2 * time.Second
		for _, u := range updates {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			go b.handleUpdate(ctx, u)
		}
	}
}

func (b *Bot) dailyBriefingLoop(ctx context.Context) {
	var lastSentDate string
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hr, enabled := b.Schedule()
			if !enabled || hr < 0 || hr > 23 {
				continue
			}
			now := NowLocal()
			today := now.Format("2006-01-02")
			if now.Hour() == hr && now.Minute() == 0 && lastSentDate != today {
				lastSentDate = today
				syncCtx, sCancel := context.WithTimeout(ctx, 90*time.Second)
				_ = b.backend.SyncAllFinOps(syncCtx, "scheduler")
				sCancel()

				sendCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
				err := b.SendDailyBriefing(sendCtx, false)
				cancel()
				if err != nil {
					log.Printf("[tg-bot] daily briefing failed: %v", err)
				} else {
					b.backend.LogAudit("scheduler", "local", "ops.daily_briefing", "telegram", "ok", fmt.Sprintf("%02d:00 %s daily report sent", hr, TZAbbr()))
				}
			}
		}
	}
}

func (b *Bot) isAuthorized(chatID, userID int64) bool {
	return chatID == b.ownerID && (userID == 0 || userID == b.ownerID)
}

func (b *Bot) handleUpdate(ctx context.Context, u Update) {
	opCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	if u.Message != nil {
		msg := u.Message
		uid := int64(0)
		if msg.From != nil {
			uid = msg.From.ID
		}
		if !b.isAuthorized(msg.Chat.ID, uid) {
			log.Printf("[tg-bot] rejected unauthorized message chat=%d user=%d", msg.Chat.ID, uid)
			return
		}
		b.handleCommand(opCtx, msg)
		return
	}

	if u.CallbackQuery != nil {
		cb := u.CallbackQuery
		chatID := int64(0)
		if cb.Message != nil {
			chatID = cb.Message.Chat.ID
		}
		if !b.isAuthorized(chatID, cb.From.ID) {
			go b.client.AnswerCallbackQuery(opCtx, cb.ID, L("Access denied", "Akses ditolak"), true)
			log.Printf("[tg-bot] rejected unauthorized callback chat=%d user=%d", chatID, cb.From.ID)
			return
		}
		b.handleCallback(opCtx, cb)
	}
}

func (b *Bot) sendRichSafe(ctx context.Context, chatID, richHTML string, kb *InlineKeyboardMarkup) error {
	_, err := b.client.SendRichMessage(ctx, chatID, richHTML, nil, kb, false)
	if err != nil {
		log.Printf("[tg-bot] sendRichMessage err: %v", err)
	}
	return err
}

func (b *Bot) editRichSafe(ctx context.Context, chatID string, msgID int64, richHTML string, kb *InlineKeyboardMarkup) {
	if err := b.client.EditRichMessage(ctx, chatID, msgID, richHTML, nil, kb); err != nil {
		log.Printf("[tg-bot] editRichMessage err: %v (sending fresh)", err)
		_, _ = b.client.SendRichMessage(ctx, chatID, richHTML, nil, kb, false)
	}
}

func (b *Bot) handleCommand(ctx context.Context, msg *Message) {
	raw := strings.TrimSpace(msg.Text)
	if raw == "" {
		return
	}
	parts := strings.Fields(raw)
	cmd := strings.ToLower(parts[0])
	if idx := strings.IndexByte(cmd, '@'); idx >= 0 {
		cmd = cmd[:idx]
	}
	arg := ""
	if len(parts) > 1 {
		arg = strings.ToLower(strings.TrimSpace(parts[1]))
	}
	chatStr := strconv.FormatInt(msg.Chat.ID, 10)
	actor := "telegram"
	if msg.From != nil && msg.From.Username != "" {
		actor = "tg:@" + msg.From.Username
	}

	switch cmd {
	case "/start", "/menu", "/status", "/overview":
		_ = b.sendRichSafe(ctx, chatStr, FormatOverview(b.fastSnapshot()), MainMenuKeyboard("overview"))

	case "/daily":
		if err := b.SendDailyBriefing(ctx, false); err != nil {
			_, _ = b.client.SendMessage(ctx, chatStr, fmt.Sprintf("❌ %s: <code>%s</code>", L("Failed to send daily report", "Gagal mengirim laporan harian"), EscapeHTML(err.Error())), nil, false)
		}

	case "/digest", "/chart":
		rng := "1h"
		if arg == "6h" || arg == "24h" || arg == "15m" {
			rng = arg
		}
		go b.client.SendChatAction(ctx, chatStr, "upload_photo")
		if err := b.SendVisualDigest(ctx, rng, "", false); err != nil {
			_, _ = b.client.SendMessage(ctx, chatStr, fmt.Sprintf("❌ %s: <code>%s</code>", L("Failed to render visual digest", "Gagal membuat laporan visual"), EscapeHTML(err.Error())), nil, false)
		}

	case "/nodes", "/compute":
		_ = b.sendRichSafe(ctx, chatStr, FormatCompute(b.fastSnapshot()), MainMenuKeyboard("compute"))

	case "/storage", "/disk":
		snap := b.fastSnapshot()
		dirs := b.fastDiskBreakdowns(ctx, snap, true)
		_ = b.sendRichSafe(ctx, chatStr, FormatStorage(snap, dirs), StorageKeyboard(snap.Nodes))

	case "/finops", "/cost", "/billing":
		_ = b.sendRichSafe(ctx, chatStr, FormatFinOps(b.fastSnapshot()), FinOpsKeyboard())

	case "/budget":
		// Usage: /budget <node> <amount> [email]
		if len(parts) < 3 {
			_, _ = b.client.SendMessage(ctx, chatStr, L(
				"Usage: <code>/budget &lt;node-id&gt; &lt;amount&gt; [email]</code>\nExample: <code>/budget node-1 0.01 ops@example.com</code>",
				"Format: <code>/budget &lt;nama-server&gt; &lt;nominal&gt; [email]</code>\nContoh: <code>/budget oci-node-1 0.01 user@example.com</code>",
			), nil, false)
			return
		}
		nodeID := parts[1]
		amt, err := strconv.ParseFloat(parts[2], 64)
		if err != nil || amt <= 0 {
			_, _ = b.client.SendMessage(ctx, chatStr, L("❌ Invalid budget amount.", "❌ Nominal budget tidak valid."), nil, false)
			return
		}
		email := ""
		if len(parts) >= 4 {
			email = parts[3]
		}
		res, err := b.backend.UpsertBudget(ctx, nodeID, protocol.RPCUpsertBudgetRequest{Amount: amt, Email: email, RuleType: "ACTUAL"}, actor)
		if err != nil {
			_, _ = b.client.SendMessage(ctx, chatStr, fmt.Sprintf("❌ %s: <code>%s</code>", L("Budget update failed", "Gagal memperbarui budget"), EscapeHTML(err.Error())), nil, false)
			return
		}
		_, _ = b.client.SendMessage(ctx, chatStr, fmt.Sprintf("✅ <b>%s</b>\n<code>%s</code>", L("OCI Budget Updated", "Budget OCI Diperbarui"), EscapeHTML(res.Message)), nil, false)

	case "/ssl", "/endpoints", "/probes":
		_ = b.sendRichSafe(ctx, chatStr, FormatEndpoints(b.fastSnapshot()), SSLKeyboard())

	case "/network", "/mesh", "/net":
		_ = b.sendRichSafe(ctx, chatStr, FormatNetwork(b.fastSnapshot()), MainMenuKeyboard("network"))

	case "/services", "/svc":
		_ = b.sendRichSafe(ctx, chatStr, FormatServices(b.fastSnapshot()), MainMenuKeyboard("services"))

	case "/security", "/alerts", "/audit":
		_ = b.sendRichSafe(ctx, chatStr, FormatSecurity(b.fastSnapshot()), MainMenuKeyboard("security"))

	case "/ops", "/controls", "/runbooks":
		snap := b.fastSnapshot()
		_ = b.sendRichSafe(ctx, chatStr, FormatRunbooks(snap, ""), RunbooksKeyboard(snap.Nodes))

	case "/settings", "/pengaturan":
		_ = b.sendRichSafe(ctx, chatStr, FormatSettings(b.fastSnapshot()), SettingsKeyboard())

	case "/lang", "/language", "/bahasa":
		switch arg {
		case "en", "eng", "english":
			b.SwitchLanguage("en", actor)
			_ = b.sendRichSafe(ctx, chatStr, FormatOverview(b.fastSnapshot()), MainMenuKeyboard("overview"))
		case "id", "indo", "indonesia", "indonesian":
			b.SwitchLanguage("id", actor)
			_ = b.sendRichSafe(ctx, chatStr, FormatOverview(b.fastSnapshot()), MainMenuKeyboard("overview"))
		default:
			_ = b.sendRichSafe(ctx, chatStr, FormatSettings(b.fastSnapshot()), SettingsKeyboard())
		}

	default:
		_ = b.sendRichSafe(ctx, chatStr, FormatOverview(b.fastSnapshot()), MainMenuKeyboard("overview"))
	}
}

func (b *Bot) handleCallback(ctx context.Context, cb *CallbackQuery) {
	if cb.Message == nil {
		return
	}
	chatStr := strconv.FormatInt(cb.Message.Chat.ID, 10)
	msgID := cb.Message.MessageID
	data := cb.Data
	actor := "telegram"
	if cb.From.Username != "" {
		actor = "tg:@" + cb.From.Username
	}

	ackAsync := func(toast string) {
		go func() {
			actx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_ = b.client.AnswerCallbackQuery(actx, cb.ID, toast, false)
		}()
	}

	switch {
	case data == "deck:new":
		ackAsync("")
		_ = b.sendRichSafe(ctx, chatStr, FormatOverview(b.fastSnapshot()), MainMenuKeyboard("overview"))

	case data == "deck:ops":
		ackAsync("")
		snap := b.fastSnapshot()
		_ = b.sendRichSafe(ctx, chatStr, FormatRunbooks(snap, ""), RunbooksKeyboard(snap.Nodes))

	case data == "deck:finops":
		ackAsync("")
		_ = b.sendRichSafe(ctx, chatStr, FormatFinOps(b.fastSnapshot()), FinOpsKeyboard())

	case data == "deck:settings":
		ackAsync("")
		_ = b.sendRichSafe(ctx, chatStr, FormatSettings(b.fastSnapshot()), SettingsKeyboard())

	case data == "op:daily_report":
		ackAsync(L("Sending daily report...", "Mengirim laporan harian..."))
		if err := b.SendDailyBriefing(ctx, false); err != nil {
			_, _ = b.client.SendMessage(ctx, chatStr, fmt.Sprintf("❌ %s: <code>%s</code>", L("Failed to send daily report", "Gagal mengirim laporan harian"), EscapeHTML(err.Error())), nil, false)
		}

	case data == "set:daily_toggle":
		hr, en := b.Schedule()
		newEn := !en
		b.backend.SetDailySchedule(hr, newEn, actor)
		if newEn {
			ackAsync(fmt.Sprintf(L("🔔 Daily report enabled (%02d:00)", "🔔 Laporan harian aktif (%02d:00)"), hr))
		} else {
			ackAsync(L("🔕 Daily report disabled", "🔕 Laporan harian dinonaktifkan"))
		}
		b.editRichSafe(ctx, chatStr, msgID, FormatSettings(b.fastSnapshot()), SettingsKeyboard())

	case strings.HasPrefix(data, "set:hour:"):
		hr, err := strconv.Atoi(strings.TrimPrefix(data, "set:hour:"))
		if err != nil || hr < 0 || hr > 23 {
			ackAsync(L("Invalid hour", "Jam tidak valid"))
			return
		}
		curHr, curEn := b.Schedule()
		if curEn && curHr == hr {
			ackAsync(fmt.Sprintf(L("Already scheduled at %02d:00", "Sudah dijadwalkan pukul %02d:00"), hr))
			return
		}
		b.backend.SetDailySchedule(hr, true, actor)
		ackAsync(fmt.Sprintf(L("🕒 Daily report set to %02d:00 ✓", "🕒 Jadwal laporan harian diubah ke %02d:00 ✓"), hr))
		b.editRichSafe(ctx, chatStr, msgID, FormatSettings(b.fastSnapshot()), SettingsKeyboard())

	case strings.HasPrefix(data, "lang:"):
		parts := strings.Split(strings.TrimPrefix(data, "lang:"), ":")
		target := parts[0]
		origin := "settings"
		if len(parts) >= 2 && parts[1] != "" {
			origin = parts[1]
		}
		if target == "toggle" {
			if IsID() {
				target = "en"
			} else {
				target = "id"
			}
		}
		cur := GetConfig().Lang
		if (target == "id" && cur == "id") || (target != "id" && cur == "en") {
			ackAsync(L("🇬🇧 Already using English", "🇮🇩 Sudah menggunakan Bahasa Indonesia"))
			return
		}
		norm := b.SwitchLanguage(target, actor)
		if norm == "id" {
			ackAsync("🇮🇩 Bahasa diubah ke Indonesia ✓")
		} else {
			ackAsync("🇬🇧 Language switched to English ✓")
		}
		switch origin {
		case "ops":
			snap := b.fastSnapshot()
			b.editRichSafe(ctx, chatStr, msgID, FormatRunbooks(snap, ""), RunbooksKeyboard(snap.Nodes))
		case "overview":
			b.editRichSafe(ctx, chatStr, msgID, FormatOverview(b.fastSnapshot()), MainMenuKeyboard("overview"))
		default:
			b.editRichSafe(ctx, chatStr, msgID, FormatSettings(b.fastSnapshot()), SettingsKeyboard())
		}

	case strings.HasPrefix(data, "v:") || strings.HasPrefix(data, "r:"):
		isRefresh := strings.HasPrefix(data, "r:")
		view := strings.TrimPrefix(strings.TrimPrefix(data, "v:"), "r:")
		if isRefresh {
			ackAsync(L("Refreshed ✓", "Data diperbarui ✓"))
		} else {
			ackAsync("")
		}
		var snap FleetSnapshot
		if isRefresh {
			snap = b.refreshSnapshot()
		} else {
			snap = b.fastSnapshot()
		}
		var html string
		var kb *InlineKeyboardMarkup
		switch view {
		case "compute":
			html, kb = FormatCompute(snap), MainMenuKeyboard("compute")
		case "storage":
			dirs := b.fastDiskBreakdowns(ctx, snap, isRefresh)
			html, kb = FormatStorage(snap, dirs), StorageKeyboard(snap.Nodes)
		case "finops":
			html, kb = FormatFinOps(snap), FinOpsKeyboard()
		case "ssl":
			html, kb = FormatEndpoints(snap), SSLKeyboard()
		case "network":
			html, kb = FormatNetwork(snap), MainMenuKeyboard("network")
		case "services":
			html, kb = FormatServices(snap), MainMenuKeyboard("services")
		case "security":
			html, kb = FormatSecurity(snap), MainMenuKeyboard("security")
		case "ops":
			html, kb = FormatRunbooks(snap, ""), RunbooksKeyboard(snap.Nodes)
		case "settings":
			html, kb = FormatSettings(snap), SettingsKeyboard()
		default:
			html, kb = FormatOverview(snap), MainMenuKeyboard("overview")
		}
		b.editRichSafe(ctx, chatStr, msgID, html, kb)

	case strings.HasPrefix(data, "chart:send:"):
		rng := strings.TrimPrefix(data, "chart:send:")
		ackAsync(fmt.Sprintf(L("Rendering %s chart...", "Menyiapkan laporan %s..."), RangeLabel(rng)))
		if err := b.SendVisualDigest(ctx, rng, "", false); err != nil {
			_, _ = b.client.SendMessage(ctx, chatStr, fmt.Sprintf("❌ %s: <code>%s</code>", L("Failed to render digest", "Gagal membuat laporan visual"), EscapeHTML(err.Error())), nil, false)
		}

	case strings.HasPrefix(data, "chart:edit:") || strings.HasPrefix(data, "chart:force:"):
		force := strings.HasPrefix(data, "chart:force:")
		rng := strings.TrimPrefix(strings.TrimPrefix(data, "chart:edit:"), "chart:force:")
		ackAsync("")
		pngBytes, snap, err := b.BuildChartCached(rng, force)
		if err != nil {
			return
		}
		richHTML := FormatRichVisualDigest(snap, rng, "")
		photos := []RichPhotoAttachment{{ID: "chart", Filename: "oci-fleet-" + rng + ".png", Data: pngBytes}}
		if err := b.client.EditRichMessage(ctx, chatStr, msgID, richHTML, photos, DigestKeyboard(rng)); err != nil {
			log.Printf("[tg-bot] editRichDigest err: %v", err)
		}
		b.prewarmSiblingCharts(rng)

	case strings.HasPrefix(data, "ack:"):
		idStr := strings.TrimPrefix(data, "ack:")
		alertID, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			_ = b.client.AnswerCallbackQuery(ctx, cb.ID, L("Invalid alert ID", "ID peringatan tidak valid"), true)
			return
		}
		rec, gerr := b.backend.GetAlert(alertID)
		if gerr != nil || rec == nil {
			ackAsync(L("Alert already cleared ✓", "Peringatan ini sudah selesai ✓"))
			_ = b.client.EditReplyMarkup(ctx, chatStr, msgID, AlertKeyboard(0, true, ""))
			return
		}
		if rec.Status == "resolved" {
			ackAsync(L("Incident already resolved ✅", "Gangguan ini sudah teratasi ✅"))
			b.editRichSafe(ctx, chatStr, msgID, FormatAlertCard(*rec, "", ""), AlertKeyboard(0, true, ""))
			return
		}
		if err := b.backend.AckAlert(alertID, actor); err != nil {
			_ = b.client.AnswerCallbackQuery(ctx, cb.ID, L("Failed: ", "Gagal: ")+err.Error(), true)
			return
		}
		if rec.Source == "ssh-watchdog" || strings.HasPrefix(rec.RuleKey, "ssh_login:") {
			ackAsync(L("SSH login verified ✓", "Login SSH terverifikasi ✓"))
			now := time.Now().Unix()
			rec.Status = "resolved"
			rec.ResolvedAt = &now
			b.editRichSafe(ctx, chatStr, msgID, FormatAlertCard(*rec, actor, ""), AlertKeyboard(0, true, ""))
		} else {
			ackAsync(L("Marked as handled ✓", "Ditandai sedang ditangani ✓"))
			rec.Status = "acknowledged"
			b.editRichSafe(ctx, chatStr, msgID, FormatAlertCard(*rec, actor, ""), AlertKeyboard(alertID, true, ""))
		}

	case strings.HasPrefix(data, "asvc:"):
		idStr := strings.TrimPrefix(data, "asvc:")
		alertID, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			_ = b.client.AnswerCallbackQuery(ctx, cb.ID, L("Invalid alert ID", "ID peringatan tidak valid"), true)
			return
		}
		rec, gerr := b.backend.GetAlert(alertID)
		if gerr != nil || rec == nil {
			ackAsync(L("Alert already cleared ✓", "Peringatan ini sudah selesai ✓"))
			_ = b.client.EditReplyMarkup(ctx, chatStr, msgID, AlertKeyboard(0, true, ""))
			return
		}
		if rec.Status == "resolved" {
			ackAsync(L("Service already recovered ✅", "Layanan sudah kembali aktif ✅"))
			b.editRichSafe(ctx, chatStr, msgID, FormatAlertCard(*rec, "", ""), AlertKeyboard(0, true, ""))
			return
		}
		// RuleKey format: svc_down:<nodeID>:<unit>
		parts := strings.SplitN(rec.RuleKey, ":", 3)
		if len(parts) != 3 || parts[0] != "svc_down" {
			ackAsync(L("Unsupported action", "Aksi tidak tersedia"))
			return
		}
		nodeID, unit := parts[1], parts[2]
		ackAsync(fmt.Sprintf("🔄 %s %s...", L("Restarting", "Memulai ulang"), unit))
		resOut, rerr := b.backend.RestartService(ctx, nodeID, unit, actor)
		if rerr != nil {
			note := fmt.Sprintf("❌ %s %s: %s", L("Restart failed for", "Gagal memulai ulang"), unit, rerr.Error())
			b.editRichSafe(ctx, chatStr, msgID, FormatAlertCard(*rec, "", note), AlertKeyboard(alertID, false, unit))
			return
		}
		_ = b.backend.AckAlert(alertID, actor)
		rec.Status = "acknowledged"
		note := fmt.Sprintf("🔄 %s", resOut)
		b.editRichSafe(ctx, chatStr, msgID, FormatAlertCard(*rec, actor, note), AlertKeyboard(alertID, true, ""))

	case data == "op:sync_finops":
		ackAsync(L("Syncing OCI billing...", "Menyinkronkan data tagihan OCI..."))
		res := b.backend.SyncAllFinOps(ctx, actor)
		parts := make([]string, 0, len(res))
		for k, v := range res {
			parts = append(parts, fmt.Sprintf("%s=%s", k, v))
		}
		snap := b.refreshSnapshot()
		b.editRichSafe(ctx, chatStr, msgID, FormatRunbooks(snap, L("OCI Sync completed: ", "Sinkronisasi OCI selesai: ")+strings.Join(parts, " · ")), RunbooksKeyboard(snap.Nodes))

	case data == "op:sweep_ssl":
		ackAsync(L("Checking endpoints & SSL...", "Menguji endpoint & sertifikat SSL..."))
		views, err := b.backend.RunProbes(ctx, actor)
		msg := L("Endpoint check complete.", "Pengujian endpoint selesai.")
		if err != nil {
			msg = L("Probe check failed: ", "Pengujian gagal: ") + err.Error()
		} else {
			ok := 0
			for _, v := range views {
				if v.Latest != nil && v.Latest.OK {
					ok++
				}
			}
			msg = fmt.Sprintf(L("Endpoint check complete: %d/%d healthy.", "Pengujian selesai: %d/%d endpoint normal."), ok, len(views))
		}
		snap := b.refreshSnapshot()
		b.editRichSafe(ctx, chatStr, msgID, FormatRunbooks(snap, msg), RunbooksKeyboard(snap.Nodes))

	case strings.HasPrefix(data, "ask:"):
		parts := strings.Split(data, ":")
		if len(parts) != 3 {
			return
		}
		op, nodeID := parts[1], parts[2]
		ackAsync("")
		label := L("Test & Reload Nginx", "Uji & Muat Ulang Nginx")
		impact := L("Tests Nginx config and reloads gracefully without dropping connections.", "Memeriksa konfigurasi Nginx lalu memuat ulang layanan tanpa memutus koneksi aktif.")
		if op == "vacuum" {
			label = L("Vacuum System Logs (>200 MB)", "Bersihkan Log Sistem (>200 MB)")
			impact = L("Removes archived systemd journal logs above 200 MB to free disk space.", "Menghapus arsip log sistem lama hingga batas 200 MB agar kapasitas disk tetap lega.")
		}
		confirmHTML := fmt.Sprintf(
			`<h3>⚠️ %s</h3><table bordered striped compact><tr><th>%s</th><td><b>%s</b></td></tr><tr><th>%s</th><td><code>%s</code></td></tr><tr><th>%s</th><td>%s</td></tr></table><p>%s</p>`,
			L("Confirm Server Action", "Konfirmasi Aksi Server"), L("Action", "Aksi"), label,
			L("Target Node", "Server Tujuan"), EscapeHTML(nodeID), L("Detail", "Keterangan"), impact,
			L("Proceed with execution?", "Lanjutkan eksekusi sekarang?"))
		b.editRichSafe(ctx, chatStr, msgID, confirmHTML, ConfirmOpKeyboard(op, nodeID))

	case strings.HasPrefix(data, "do:"):
		parts := strings.Split(data, ":")
		if len(parts) != 3 {
			return
		}
		op, nodeID := parts[1], parts[2]
		ackAsync(fmt.Sprintf(L("Running on %s...", "Menjalankan aksi di %s..."), nodeID))
		var out string
		var err error
		if op == "nginx" {
			out, err = b.backend.NginxReload(ctx, nodeID, actor)
		} else if op == "vacuum" {
			out, err = b.backend.JournalVacuum(ctx, nodeID, actor)
			if err == nil {
				go func() {
					dctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
					defer cancel()
					b.refreshDiskCache(dctx, b.fastSnapshot())
				}()
			}
		}
		resMsg := fmt.Sprintf("[%s] %s", nodeID, out)
		if err != nil {
			resMsg = fmt.Sprintf("[%s] %s: %s", nodeID, L("ERROR", "GAGAL"), err.Error())
		}
		snap := b.refreshSnapshot()
		b.editRichSafe(ctx, chatStr, msgID, FormatRunbooks(snap, resMsg), RunbooksKeyboard(snap.Nodes))
	}
}

func (b *Bot) BuildChart(rangeStr string) ([]byte, FleetSnapshot, error) {
	return b.BuildChartCached(rangeStr, true)
}

func (b *Bot) BuildChartCached(rangeStr string, forceRefresh bool) ([]byte, FleetSnapshot, error) {
	if rangeStr != "15m" && rangeStr != "1h" && rangeStr != "6h" && rangeStr != "24h" {
		rangeStr = "1h"
	}
	if !forceRefresh {
		b.chartMu.RLock()
		c, ok := b.chartCache[rangeStr]
		b.chartMu.RUnlock()
		if ok && time.Since(c.ts) < 25*time.Second && len(c.png) > 0 {
			return c.png, c.snap, nil
		}
	}
	snap := b.fastSnapshot()
	seriesMap := make(map[string][]protocol.MetricSample, len(snap.Nodes))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range snap.Nodes {
		wg.Add(1)
		go func(nodeID string) {
			defer wg.Done()
			if ser, err := b.backend.QueryMetrics(nodeID, rangeStr); err == nil {
				mu.Lock()
				seriesMap[nodeID] = ser
				mu.Unlock()
			}
		}(n.Meta.ID)
	}
	wg.Wait()

	pngBytes, err := RenderFleetChartPNG(snap, seriesMap, rangeStr)
	if err == nil {
		b.chartMu.Lock()
		b.chartCache[rangeStr] = cachedChart{png: pngBytes, snap: snap, ts: time.Now()}
		b.chartMu.Unlock()
	}
	return pngBytes, snap, err
}

func (b *Bot) prewarmSiblingCharts(activeRange string) {
	for _, r := range []string{"1h", "6h", "24h"} {
		if r == activeRange {
			continue
		}
		go func(rng string) {
			_, _, _ = b.BuildChartCached(rng, false)
		}(r)
	}
}

func (b *Bot) SendVisualDigest(ctx context.Context, rangeStr, title string, silent bool) error {
	pngBytes, snap, err := b.BuildChartCached(rangeStr, false)
	if err != nil {
		_, ferr := b.client.SendRichMessage(ctx, "", FormatOverview(snap), nil, MainMenuKeyboard("overview"), silent)
		return ferr
	}
	richHTML := FormatRichVisualDigest(snap, rangeStr, title)
	photos := []RichPhotoAttachment{{ID: "chart", Filename: "oci-fleet-" + rangeStr + ".png", Data: pngBytes}}
	if _, err := b.client.SendRichMessage(ctx, "", richHTML, photos, DigestKeyboard(rangeStr), silent); err != nil {
		log.Printf("[tg-bot] sendRichMessage(digest) err: %v — falling back to sendPhoto", err)
		t := title
		if t == "" {
			t = GetConfig().AppName
		}
		_, ferr := b.client.SendPhoto(ctx, "", pngBytes, "oci-fleet-"+rangeStr+".png",
			fmt.Sprintf("📊 <b>%s</b> [%s] · %s %d/100", EscapeHTML(t), EscapeHTML(RangeLabel(rangeStr)), L("Score", "Skor"), snap.Summary.HealthScore),
			DigestKeyboard(rangeStr), silent)
		return ferr
	}
	b.prewarmSiblingCharts(rangeStr)
	return nil
}

// SendDailyBriefing builds and sends the dedicated Daily Always Free & 24h Usage Report.
func (b *Bot) SendDailyBriefing(ctx context.Context, silent bool) error {
	snap := b.refreshSnapshot()
	usage := make(map[string]DailyNodeUsage, len(snap.Nodes))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range snap.Nodes {
		wg.Add(1)
		go func(nodeID string) {
			defer wg.Done()
			ser, err := b.backend.QueryMetrics(nodeID, "24h")
			if err != nil || len(ser) == 0 {
				return
			}
			var u DailyNodeUsage
			u.Samples = len(ser)
			if len(ser) >= 2 {
				u.SpanHours = float64(ser[len(ser)-1].TS-ser[0].TS) / 3600.0
			}
			var sumCPU, sumRAM float64
			for i, pt := range ser {
				sumCPU += pt.CPUPct
				sumRAM += pt.RAMPct
				if pt.CPUPct > u.CPUPeak {
					u.CPUPeak = pt.CPUPct
				}
				if pt.RAMPct > u.RAMPeak {
					u.RAMPeak = pt.RAMPct
				}
				dt := 300.0
				if i > 0 {
					gap := float64(pt.TS - ser[i-1].TS)
					if gap > 0 && gap <= 600 {
						dt = gap
					}
				}
				u.NetRxBytes += pt.NetRxBPS * dt
				u.NetTxBytes += pt.NetTxBPS * dt
			}
			u.CPUAvg = sumCPU / float64(len(ser))
			u.RAMAvg = sumRAM / float64(len(ser))
			mu.Lock()
			usage[nodeID] = u
			mu.Unlock()
		}(n.Meta.ID)
	}
	wg.Wait()

	richHTML := FormatDailyReport(snap, usage)
	_, err := b.client.SendRichMessage(ctx, "", richHTML, nil, DailyReportKeyboard(), silent)
	return err
}
