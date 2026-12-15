package telegram

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"oci-monitor-anything/internal/protocol"
)

/* ===========================
   Formatting Helpers
   =========================== */

func fmtBytesShort(b uint64) string {
	const (
		KB = 1024.0
		MB = KB * 1024
		GB = MB * 1024
	)
	v := float64(b)
	switch {
	case v >= GB:
		return fmt.Sprintf("%.1f GiB", v/GB)
	case v >= MB:
		return fmt.Sprintf("%.0f MiB", v/MB)
	case v >= KB:
		return fmt.Sprintf("%.0f KiB", v/KB)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func fmtBytesTight(b uint64) string {
	const (
		KB = 1024.0
		MB = KB * 1024
		GB = MB * 1024
	)
	v := float64(b)
	switch {
	case v >= GB:
		return fmt.Sprintf("%.1fG", v/GB)
	case v >= MB:
		return fmt.Sprintf("%.0fM", v/MB)
	case v >= KB:
		return fmt.Sprintf("%.0fK", v/KB)
	default:
		return fmt.Sprintf("%dB", b)
	}
}

func fmtBitrateShort(bps float64) string {
	bits := bps * 8.0
	switch {
	case bits >= 1_000_000:
		return fmt.Sprintf("%.2f Mbps", bits/1_000_000)
	case bits >= 1_000:
		return fmt.Sprintf("%.0f Kbps", bits/1_000)
	default:
		return fmt.Sprintf("%.0f bps", bits)
	}
}

func fmtDiskRateShort(bps float64) string {
	switch {
	case bps >= 1024*1024:
		return fmt.Sprintf("%.1f MB/s", bps/(1024*1024))
	case bps >= 1024:
		return fmt.Sprintf("%.0f KB/s", bps/1024)
	default:
		return fmt.Sprintf("%.0f B/s", bps)
	}
}

func fmtUptimeShort(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	if IsID() {
		if d > 0 {
			return fmt.Sprintf("%dh %dj", d, h)
		}
		if h > 0 {
			return fmt.Sprintf("%dj %dm", h, m)
		}
		return fmt.Sprintf("%dm", m)
	}
	if d > 0 {
		return fmt.Sprintf("%dd %dh", d, h)
	}
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func fmtDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d%s", int(d.Seconds()), L("s", " dtk"))
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	if h > 0 {
		return fmt.Sprintf("%d%s %dm", h, L("h", "j"), m)
	}
	return fmt.Sprintf("%dm %d%s", m, s, L("s", " dtk"))
}

func sparkline(vals []float64) string {
	if len(vals) == 0 {
		return "—"
	}
	blocks := []rune("▁▂▃▄▅▆▇█")
	mn, mx := vals[0], vals[0]
	for _, v := range vals {
		if v < mn {
			mn = v
		}
		if v > mx {
			mx = v
		}
	}
	span := mx - mn
	var sb strings.Builder
	for _, v := range vals {
		idx := 3
		if span > 0.01 {
			idx = int(math.Round((v - mn) / span * float64(len(blocks)-1)))
			if idx < 0 {
				idx = 0
			}
			if idx >= len(blocks) {
				idx = len(blocks) - 1
			}
		}
		sb.WriteRune(blocks[idx])
	}
	return sb.String()
}

func minSSLDays(probes []protocol.ProbeView) int {
	min := -1
	for _, p := range probes {
		if p.Latest != nil && p.Latest.SSLDaysLeft != nil {
			if min < 0 || *p.Latest.SSLDaysLeft < min {
				min = *p.Latest.SSLDaysLeft
			}
		}
	}
	return min
}

func richTimeFooter() string {
	now := NowLocal()
	return fmt.Sprintf(`<footer>Powered by <a href="https://github.com/whxxyu/OCI-MonitorAnything">whxxyu</a> · <tg-time unix="%d" format="wDT">%s</tg-time></footer>`,
		now.Unix(), FormatDateTime(now, ", "))
}

func copyIPButtonsHTML(nodes []NodeState) string {
	var btns []string
	for i, n := range nodes {
		if i >= 4 {
			break
		}
		if strings.TrimSpace(n.Meta.PublicIP) != "" {
			btns = append(btns, fmt.Sprintf(`<tg-button type="copy_text" text="%s">📋 %s %s</tg-button>`,
				EscapeHTML(n.Meta.PublicIP), L("Copy IP", "Salin IP"), EscapeHTML(n.Meta.ID)))
		}
	}
	if len(btns) == 0 {
		return ""
	}
	return `<tg-button-row align="left">` + strings.Join(btns, "") + `</tg-button-row>`
}

func miniAppButton(label string, primary bool) *InlineKeyboardButton {
	u := GetConfig().PortalURL
	if !strings.HasPrefix(u, "https://") {
		return nil
	}
	b := InlineKeyboardButton{Text: label, WebApp: &WebAppInfo{URL: u}}
	if primary {
		b.Style = "primary"
	}
	return &b
}

func countBudgetGuards(nodes []NodeState) int {
	cnt := 0
	for _, n := range nodes {
		if n.FinOps == nil {
			continue
		}
		for _, b := range n.FinOps.Budgets {
			if (b.State == "" || b.State == "ACTIVE") && (len(b.AlertRules) > 0 || b.AlertRuleCount > 0) {
				cnt++
				break
			}
		}
	}
	return cnt
}

/* ===========================
   Dynamic 1-to-N Styled Inline Keyboards (Bot API 10.x)
   =========================== */

func MainMenuKeyboard(active string) *InlineKeyboardMarkup {
	btn := func(key, en, id string) InlineKeyboardButton {
		b := InlineKeyboardButton{Text: L(en, id), CallbackData: "v:" + key}
		if key == active {
			b.Style = "primary"
		}
		return b
	}
	row4 := []InlineKeyboardButton{
		{Text: L("📊 Digest", "📊 Laporan"), CallbackData: "chart:send:1h"},
		{Text: L("🔄 Refresh", "🔄 Segarkan"), CallbackData: "r:" + active},
	}
	if ma := miniAppButton("📱 Mini App", true); ma != nil {
		row4 = append(row4, *ma)
	}
	return &InlineKeyboardMarkup{
		InlineKeyboard: [][]InlineKeyboardButton{
			{btn("overview", "Overview", "Ringkasan"), btn("compute", "Compute", "Komputasi"), btn("storage", "Storage", "Penyimpanan")},
			{btn("finops", "FinOps", "Tagihan"), btn("ssl", "Endpoints", "Endpoint"), btn("network", "Network", "Jaringan")},
			{btn("services", "Services", "Layanan"), btn("security", "Security", "Keamanan"), btn("ops", "Controls", "Kontrol")},
			row4,
		},
	}
}

func DigestKeyboard(activeRange string) *InlineKeyboardMarkup {
	rngBtn := func(r, en, id string) InlineKeyboardButton {
		b := InlineKeyboardButton{Text: L(en, id), CallbackData: "chart:edit:" + r}
		if r == activeRange {
			b.Style = "primary"
		}
		return b
	}
	row2 := []InlineKeyboardButton{
		{Text: L("📋 Overview", "📋 Panel Utama"), CallbackData: "deck:new"},
		{Text: L("🎛 Controls", "🎛 Kontrol"), CallbackData: "deck:ops"},
	}
	if ma := miniAppButton("📱 Mini App", true); ma != nil {
		row2 = append(row2, *ma)
	}
	return &InlineKeyboardMarkup{
		InlineKeyboard: [][]InlineKeyboardButton{
			{rngBtn("1h", "1 Hour", "1 Jam"), rngBtn("6h", "6 Hours", "6 Jam"), rngBtn("24h", "24 Hours", "24 Jam"), {Text: "🔄", CallbackData: "chart:force:" + activeRange}},
			row2,
		},
	}
}

func DailyReportKeyboard() *InlineKeyboardMarkup {
	row2 := []InlineKeyboardButton{
		{Text: L("📋 Overview", "📋 Panel Utama"), CallbackData: "deck:new"},
	}
	if ma := miniAppButton(L("📱 Open Mini App", "📱 Buka Mini App"), true); ma != nil {
		row2 = append(row2, *ma)
	}
	return &InlineKeyboardMarkup{
		InlineKeyboard: [][]InlineKeyboardButton{
			{
				{Text: L("💰 Check Billing", "💰 Cek Tagihan"), CallbackData: "deck:finops"},
				{Text: L("📈 24h Chart", "📈 Grafik 24 Jam"), CallbackData: "chart:send:24h"},
			},
			row2,
		},
	}
}

func FinOpsKeyboard() *InlineKeyboardMarkup {
	rows := [][]InlineKeyboardButton{
		{
			{Text: L("🔄 Sync OCI", "🔄 Sinkronkan OCI"), Style: "success", CallbackData: "op:sync_finops"},
			{Text: L("☀️ Daily Report", "☀️ Laporan Harian"), CallbackData: "op:daily_report"},
		},
		{
			{Text: L("◀️ Overview", "◀️ Ringkasan"), CallbackData: "v:overview"},
			{Text: L("Compute", "Komputasi"), CallbackData: "v:compute"},
			{Text: L("Endpoints", "Endpoint"), CallbackData: "v:ssl"},
		},
	}
	if ma := miniAppButton(L("📱 Open Billing Panel", "📱 Buka Panel Tagihan"), true); ma != nil {
		rows = append(rows, []InlineKeyboardButton{*ma})
	}
	return &InlineKeyboardMarkup{InlineKeyboard: rows}
}

func SSLKeyboard() *InlineKeyboardMarkup {
	return &InlineKeyboardMarkup{
		InlineKeyboard: [][]InlineKeyboardButton{
			{
				{Text: L("🌐 Check Endpoints", "🌐 Uji Endpoint"), Style: "success", CallbackData: "op:sweep_ssl"},
				{Text: L("📊 1h Digest", "📊 Laporan 1 Jam"), CallbackData: "chart:send:1h"},
			},
			{
				{Text: L("◀️ Overview", "◀️ Ringkasan"), CallbackData: "v:overview"},
				{Text: L("Network", "Jaringan"), CallbackData: "v:network"},
				{Text: L("Services", "Layanan"), CallbackData: "v:services"},
			},
		},
	}
}

func RunbooksKeyboard(nodes []NodeState) *InlineKeyboardMarkup {
	rows := [][]InlineKeyboardButton{
		{
			{Text: L("📊 1h Digest", "📊 Laporan 1 Jam"), Style: "primary", CallbackData: "chart:send:1h"},
			{Text: L("☀️ Daily Report", "☀️ Laporan Harian"), Style: "primary", CallbackData: "op:daily_report"},
		},
		{
			{Text: L("🔄 Sync OCI", "🔄 Sinkronkan OCI"), Style: "success", CallbackData: "op:sync_finops"},
			{Text: L("🌐 Check SSL", "🌐 Uji Web & SSL"), Style: "success", CallbackData: "op:sweep_ssl"},
		},
	}

	// Dynamic per-node maintenance buttons (works cleanly for 1 node or N nodes!)
	if len(nodes) == 1 {
		id := nodes[0].Meta.ID
		rows = append(rows, []InlineKeyboardButton{
			{Text: L("🔁 Reload Nginx", "🔁 Muat Ulang Nginx"), CallbackData: "ask:nginx:" + id},
			{Text: L("🧹 Clean Logs", "🧹 Bersihkan Log"), CallbackData: "ask:vacuum:" + id},
		})
	} else if len(nodes) > 1 {
		limit := len(nodes)
		if limit > 4 {
			limit = 4
		}
		var nginxRow, vacRow []InlineKeyboardButton
		for i := 0; i < limit; i++ {
			id := nodes[i].Meta.ID
			short := truncateStr(id, 12)
			nginxRow = append(nginxRow, InlineKeyboardButton{Text: "🔁 Nginx " + short, CallbackData: "ask:nginx:" + id})
			vacRow = append(vacRow, InlineKeyboardButton{Text: L("🧹 Logs ", "🧹 Log ") + short, CallbackData: "ask:vacuum:" + id})
			if len(nginxRow) == 2 {
				rows = append(rows, nginxRow)
				nginxRow = nil
			}
			if len(vacRow) == 2 {
				rows = append(rows, vacRow)
				vacRow = nil
			}
		}
		if len(nginxRow) > 0 {
			rows = append(rows, nginxRow)
		}
		if len(vacRow) > 0 {
			rows = append(rows, vacRow)
		}
	}

	rows = append(rows, []InlineKeyboardButton{
		{Text: L("◀️ Overview", "◀️ Ringkasan"), CallbackData: "v:overview"},
		{Text: L("⚙️ Settings", "⚙️ Pengaturan"), CallbackData: "v:settings"},
	})
	if ma := miniAppButton(L("📱 Open Mini App", "📱 Buka Mini App"), true); ma != nil {
		rows = append(rows, []InlineKeyboardButton{*ma})
	}
	return &InlineKeyboardMarkup{InlineKeyboard: rows}
}

func SettingsKeyboard() *InlineKeyboardMarkup {
	c := GetConfig()
	enBtn := InlineKeyboardButton{Text: "🇬🇧 English", CallbackData: "lang:en:settings"}
	idBtn := InlineKeyboardButton{Text: "🇮🇩 Indonesia", CallbackData: "lang:id:settings"}
	if c.Lang == "id" {
		idBtn.Style = "primary"
	} else {
		enBtn.Style = "primary"
	}

	dailyBtn := InlineKeyboardButton{
		Text:         L("🔕 Daily Report: Off", "🔕 Laporan Harian: Nonaktif"),
		CallbackData: "set:daily_toggle",
	}
	if c.DailyEnabled {
		dailyBtn.Text = L("🔔 Daily Report: Active", "🔔 Laporan Harian: Aktif")
		dailyBtn.Style = "success"
	}

	hourSlots := []int{7, 8, 9, 21}
	hourRow := make([]InlineKeyboardButton, 0, len(hourSlots))
	for _, h := range hourSlots {
		b := InlineKeyboardButton{
			Text:         fmt.Sprintf("%02d:00", h),
			CallbackData: fmt.Sprintf("set:hour:%d", h),
		}
		if c.DailyEnabled && c.DailyHour == h {
			b.Style = "primary"
		}
		hourRow = append(hourRow, b)
	}

	return &InlineKeyboardMarkup{
		InlineKeyboard: [][]InlineKeyboardButton{
			{enBtn, idBtn},
			{dailyBtn},
			hourRow,
			{
				{Text: L("◀️ Controls", "◀️ Kontrol"), CallbackData: "v:ops"},
				{Text: L("📋 Overview", "📋 Panel Utama"), CallbackData: "v:overview"},
			},
		},
	}
}

func ConfirmOpKeyboard(op, nodeID string) *InlineKeyboardMarkup {
	return &InlineKeyboardMarkup{
		InlineKeyboard: [][]InlineKeyboardButton{
			{
				{Text: L("✅ Yes, Execute", "✅ Ya, Lanjutkan"), Style: "danger", CallbackData: fmt.Sprintf("do:%s:%s", op, nodeID)},
				{Text: L("✖️ Cancel", "✖️ Batal"), CallbackData: "v:ops"},
			},
		},
	}
}

func AlertKeyboard(alertID int64, acked bool, restartUnit string) *InlineKeyboardMarkup {
	if !acked && alertID > 0 {
		if restartUnit != "" {
			shortUnit := truncateStr(strings.TrimSuffix(restartUnit, ".service"), 14)
			row1 := []InlineKeyboardButton{
				{
					Text:         fmt.Sprintf("🔄 %s %s", L("Restart", "Restart"), shortUnit),
					Style:        "primary",
					CallbackData: fmt.Sprintf("asvc:%d", alertID),
				},
				{
					Text:         L("✓ Mark Handled", "✓ Tandai Ditangani"),
					Style:        "success",
					CallbackData: fmt.Sprintf("ack:%d", alertID),
				},
			}
			row2 := []InlineKeyboardButton{{Text: L("📋 Overview", "📋 Panel Utama"), CallbackData: "deck:new"}}
			if ma := miniAppButton(L("📱 Open Mini App", "📱 Buka Mini App"), false); ma != nil {
				row2 = append(row2, *ma)
			}
			return &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{row1, row2}}
		}
		row1 := []InlineKeyboardButton{
			{
				Text:         L("✓ Mark Handled", "✓ Tandai Ditangani"),
				Style:        "success",
				CallbackData: fmt.Sprintf("ack:%d", alertID),
			},
			{Text: L("📋 Overview", "📋 Panel Utama"), CallbackData: "deck:new"},
		}
		row2 := []InlineKeyboardButton{{Text: L("📊 Visual Digest", "📊 Laporan Visual"), CallbackData: "chart:send:1h"}}
		if ma := miniAppButton(L("📱 Open Mini App", "📱 Buka Mini App"), true); ma != nil {
			row2 = append(row2, *ma)
		}
		return &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{row1, row2}}
	}

	row1 := []InlineKeyboardButton{{Text: L("📋 Overview", "📋 Panel Utama"), CallbackData: "deck:new"}}
	row2 := []InlineKeyboardButton{{Text: L("📊 Visual Digest", "📊 Laporan Visual"), CallbackData: "chart:send:1h"}}
	if ma := miniAppButton(L("📱 Open Mini App", "📱 Buka Mini App"), true); ma != nil {
		row2 = append(row2, *ma)
	}
	return &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{row1, row2}}
}

func StorageKeyboard(nodes []NodeState) *InlineKeyboardMarkup {
	rows := [][]InlineKeyboardButton{}
	if len(nodes) == 1 {
		rows = append(rows, []InlineKeyboardButton{
			{Text: L("🧹 Vacuum Logs (200M)", "🧹 Bersihkan Log (200M)"), CallbackData: "ask:vacuum:" + nodes[0].Meta.ID},
		})
	} else if len(nodes) > 1 {
		limit := len(nodes)
		if limit > 4 {
			limit = 4
		}
		var vacRow []InlineKeyboardButton
		for i := 0; i < limit; i++ {
			id := nodes[i].Meta.ID
			vacRow = append(vacRow, InlineKeyboardButton{
				Text:         L("🧹 Logs ", "🧹 Log ") + truncateStr(id, 12),
				CallbackData: "ask:vacuum:" + id,
			})
			if len(vacRow) == 2 {
				rows = append(rows, vacRow)
				vacRow = nil
			}
		}
		if len(vacRow) > 0 {
			rows = append(rows, vacRow)
		}
	}
	rows = append(rows, []InlineKeyboardButton{
		{Text: L("◀️ Overview", "◀️ Ringkasan"), CallbackData: "v:overview"},
		{Text: L("Compute", "Komputasi"), CallbackData: "v:compute"},
		{Text: L("🔄 Refresh", "🔄 Segarkan"), CallbackData: "r:storage"},
	})
	if ma := miniAppButton(L("📱 Open Storage Panel", "📱 Buka Panel Penyimpanan"), true); ma != nil {
		rows = append(rows, []InlineKeyboardButton{*ma})
	}
	return &InlineKeyboardMarkup{InlineKeyboard: rows}
}

/* ===========================
   Bot API 10.5 Rich HTML Views (Universal 1-to-N & Bilingual EN/ID)
   =========================== */

func FormatRichVisualDigest(snap FleetSnapshot, rangeLabel, title string) string {
	s := snap.Summary
	c := GetConfig()
	curr := s.Currency
	if curr == "" {
		curr = "USD"
	}
	if title == "" {
		title = c.AppName
	}
	statusIcon := "🟢"
	statusTxt := L("All Systems Operational", "Semua Normal")
	if s.AlertsCritical > 0 || s.NodesOnline < s.NodesTotal {
		statusIcon = "🚨"
		statusTxt = fmt.Sprintf(L("%d Active Alerts", "%d Peringatan Aktif"), s.AlertsActive)
	} else if s.AlertsActive > 0 {
		statusIcon = "⚠️"
		statusTxt = fmt.Sprintf(L("%d System Warnings", "%d Peringatan"), s.AlertsActive)
	}
	minSSL := minSSLDays(snap.Probes)
	sslVal := fmt.Sprintf("%d/%d %s", s.ProbesHealthy, s.ProbesTotal, L("OK", "Normal"))
	sslNote := L("HTTPS/TLS check", "Pantau HTTPS/TLS")
	if s.ProbesTotal == 0 {
		sslVal = "—"
		sslNote = L("None configured", "Belum ada")
	} else if minSSL >= 0 {
		sslNote = fmt.Sprintf("SSL min %d%s", minSSL, L("d", " hr"))
	}
	costPill := L("$0/mo", "$0/bln")
	if s.CostMTDTotal > 0.009 {
		costPill = fmt.Sprintf("%s %.2f", curr, s.CostMTDTotal)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("<h3>📊 %s</h3>", EscapeHTML(title)))
	sb.WriteString(fmt.Sprintf(
		"<p>%s <b>%s</b> · <code>%d/%d %s</code> · <code>%s</code></p>",
		statusIcon, EscapeHTML(statusTxt), s.NodesOnline, s.NodesTotal, L("Nodes Online", "Server Aktif"), EscapeHTML(costPill)))

	sb.WriteString(`<figure><img src="tg://photo?id=chart"/></figure>`)

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Fleet Status", "Status Server")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">CPU</th><th align="right">RAM</th><th align="right">Disk</th><th align="right">%s</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("Idle 7d", "Idle 7h"), L("Cost", "Biaya")))
	for _, n := range snap.Nodes {
		var cpu, ram, disk float64
		if n.Live != nil && n.Live.Metric != nil {
			cpu = n.Live.Metric.CPUPct
			ram = n.Live.Metric.RAMPct
			disk = n.Live.Metric.DiskUsedPct
		}
		idleStr := L("Safe", "Aman")
		costStr := curr + " 0.00"
		if n.FinOps != nil {
			c2 := n.FinOps.Currency
			if c2 == "" {
				c2 = curr
			}
			costStr = fmt.Sprintf("%s %.2f", c2, n.FinOps.CostMTD)
			if n.FinOps.IdleCPUP95 != nil && n.FinOps.IdleRAMP95 != nil {
				idleStr = fmt.Sprintf("%.0f%%/%.0f%%", *n.FinOps.IdleCPUP95, *n.FinOps.IdleRAMP95)
			}
		}
		dot := "🟢"
		if n.Meta.Status != "online" {
			dot = "🔴"
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td>%s <b>%s</b></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%s</code></td><td align="right"><b>%s</b></td></tr>`,
			dot, EscapeHTML(n.Meta.ID), cpu, ram, disk, EscapeHTML(idleStr), EscapeHTML(costStr)))
	}
	sb.WriteString(`</table>`)

	guardActive := countBudgetGuards(snap.Nodes)
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th>%s</th></tr>`,
		L("Summary", "Ringkasan"), L("Status", "Status"), L("Detail", "Keterangan")))
	sb.WriteString(fmt.Sprintf(`<tr><td>🛡️ Always Free</td><td align="right"><b>%s</b></td><td>%s %d/%d ($0.01)</td></tr>`,
		EscapeHTML(costPill), L("Budget Guard", "Batas Biaya"), guardActive, len(snap.Nodes)))
	sb.WriteString(fmt.Sprintf(`<tr><td>🌐 %s</td><td align="right"><b>%s</b></td><td>%s</td></tr>`,
		L("Endpoints", "Endpoint"), EscapeHTML(sslVal), EscapeHTML(sslNote)))
	sb.WriteString(formatInterconnectTableRow(snap.Interconnect))
	sb.WriteString(`</table>`)

	if len(snap.Probes) > 0 {
		sb.WriteString(fmt.Sprintf(`<details><summary>🌐 %s (%d)</summary>`, L("All Endpoints & TLS Expiry", "Seluruh Endpoint & Masa Berlaku TLS"), len(snap.Probes)))
		sb.WriteString(buildProbesRichTable(snap.Probes))
		sb.WriteString(`</details>`)
	}

	sb.WriteString(richTimeFooter())
	return sb.String()
}

func formatInterconnectTableRow(ic protocol.InterconnectSnapshot) string {
	if len(ic.Peers) > 0 {
		p0 := ic.Peers[0]
		hCity := shortCityCompact(ic.HubRegion)
		pCity := shortCityCompact(p0.Region)
		if hCity == "" {
			hCity = "Hub"
		}
		if pCity == "" {
			pCity = p0.NodeID
		}
		val := L("measuring...", "mengukur...")
		if p0.Reachable {
			val = fmt.Sprintf("%.1f ms", p0.RTTMs)
		}
		return fmt.Sprintf(`<tr><td>⚡ %s ⇄ %s</td><td align="right"><b>%s</b></td><td>CF %.1fms · OCI %.1fms</td></tr>`,
			EscapeHTML(hCity), EscapeHTML(pCity), EscapeHTML(val), ic.CloudflareMs, ic.OCIAPIMs)
	}
	return fmt.Sprintf(`<tr><td>⚡ %s</td><td align="right"><b>CF %.1f ms</b></td><td>OCI API %.1f ms</td></tr>`,
		L("Edge Latency", "Latensi Edge"), ic.CloudflareMs, ic.OCIAPIMs)
}

func shortCityCompact(region string) string {
	c := shortCity(region)
	if c == "Singapura" || c == "Singapore" {
		return "SG"
	}
	return c
}

func FormatOverview(snap FleetSnapshot) string {
	s := snap.Summary
	c := GetConfig()
	statusIcon := "🟢"
	statusText := L("ALL SYSTEMS OPERATIONAL", "SEMUA SISTEM NORMAL")
	if s.AlertsCritical > 0 || s.NodesOnline < s.NodesTotal {
		statusIcon = "🔴"
		statusText = fmt.Sprintf(L("ATTENTION · %d ALERTS", "PERHATIAN · %d PERINGATAN"), s.AlertsActive)
	} else if s.AlertsActive > 0 {
		statusIcon = "🟡"
		statusText = fmt.Sprintf(L("%d SYSTEM WARNINGS", "%d PERINGATAN SISTEM"), s.AlertsActive)
	}
	curr := s.Currency
	if curr == "" {
		curr = "USD"
	}
	minSSL := minSSLDays(snap.Probes)
	sslTxt := fmt.Sprintf("%d/%d %s", s.ProbesHealthy, s.ProbesTotal, L("OK", "Normal"))
	if s.ProbesTotal == 0 {
		sslTxt = "—"
	} else if minSSL >= 0 {
		sslTxt += fmt.Sprintf(" · %d%s+", minSSL, L("d", " hr"))
	}
	spendNote := L("Always Free · $0/mo", "Always Free · $0/bln")
	if s.CostMTDTotal > 0.009 {
		spendNote = L("Inspect billing immediately", "Periksa tagihan segera")
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>🛰️ %s · %s</h3>`, EscapeHTML(c.AppName), L("Command Deck", "Panel Utama")))
	sb.WriteString(fmt.Sprintf(`<p>%s <mark>%s</mark></p>`, statusIcon, EscapeHTML(statusText)))

	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th>%s</th></tr>`, L("Metric", "Metrik"), L("Current", "Nilai Terkini"), L("Detail", "Keterangan")))
	healthLabel := L("Normal", "Normal")
	if s.HealthScore < 70 {
		healthLabel = L("Critical", "Gangguan")
	} else if s.HealthScore < 90 {
		healthLabel = L("Attention", "Perhatian")
	}
	sb.WriteString(fmt.Sprintf(`<tr><td>🛡️ %s</td><td align="right"><b>%s (%d%%)</b></td><td>%d/%d %s</td></tr>`,
		L("System Health", "Kesehatan"), healthLabel, s.HealthScore, s.NodesOnline, s.NodesTotal, L("Nodes Online", "Server Aktif")))
	sb.WriteString(fmt.Sprintf(`<tr><td>💰 %s</td><td align="right"><b>%s %.2f</b></td><td>%s</td></tr>`,
		L("OCI Spend (MTD)", "Biaya OCI (MTD)"), EscapeHTML(curr), s.CostMTDTotal, EscapeHTML(spendNote)))
	sb.WriteString(fmt.Sprintf(`<tr><td>🌐 %s</td><td align="right"><b>%s</b></td><td>%s</td></tr>`,
		L("Endpoints & TLS", "Endpoint & TLS"), EscapeHTML(sslTxt), L("HTTPS/TLS 60s probe", "Uji HTTPS/TLS tiap 60 dtk")))
	if len(snap.Interconnect.Peers) > 0 {
		p0 := snap.Interconnect.Peers[0]
		hCity := shortCity(snap.Interconnect.HubRegion)
		pCity := shortCity(p0.Region)
		if hCity == "" {
			hCity = "Hub"
		}
		if pCity == "" {
			pCity = p0.NodeID
		}
		rttTxt := L("measuring...", "mengukur...")
		if p0.Reachable {
			rttTxt = fmt.Sprintf("%.1f ms", p0.RTTMs)
		}
		sb.WriteString(fmt.Sprintf(`<tr><td>⚡ %s ⇄ %s</td><td align="right"><b>%s</b></td><td>CF %.1fms · OCI %.1fms</td></tr>`,
			EscapeHTML(hCity), EscapeHTML(pCity), EscapeHTML(rttTxt), snap.Interconnect.CloudflareMs, snap.Interconnect.OCIAPIMs))
	} else {
		sb.WriteString(fmt.Sprintf(`<tr><td>⚡ %s</td><td align="right"><b>%.1f ms</b></td><td>Cloudflare · OCI %.1fms</td></tr>`,
			L("Edge Latency", "Latensi Edge"), snap.Interconnect.CloudflareMs, snap.Interconnect.OCIAPIMs))
	}
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Oracle Cloud Servers", "Server Oracle Cloud")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">CPU</th><th align="right">RAM</th><th align="right">Disk</th><th align="right">%s</th></tr>`, L("Node", "Server"), L("Uptime", "Aktif")))
	for _, n := range snap.Nodes {
		var cpu, ram, disk float64
		var up int64
		if n.Live != nil && n.Live.Metric != nil {
			cpu = n.Live.Metric.CPUPct
			ram = n.Live.Metric.RAMPct
			disk = n.Live.Metric.DiskUsedPct
			up = n.Live.Metric.UptimeSec
		}
		dot := "🟢"
		if n.Meta.Status != "online" {
			dot = "🔴"
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td>%s <b>%s</b></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%s</code></td></tr>`,
			dot, EscapeHTML(n.Meta.ID), cpu, ram, disk, EscapeHTML(fmtUptimeShort(up))))
	}
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<details><summary>📋 %s</summary>`, L("Services, Public IP & Idle Protection", "Layanan, IP Publik & Proteksi Idle")))
	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>%s</th><th>%s</th><th align="center">%s</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("Region", "Wilayah"), L("Public IP", "IP Publik"), L("Svcs", "Layanan"), L("Idle 7d", "Idle 7h")))
	for _, n := range snap.Nodes {
		svcsUp, svcsTot := 0, 0
		if n.Live != nil {
			svcsTot = len(n.Live.Services)
			for _, sv := range n.Live.Services {
				if sv.ActiveState == "active" {
					svcsUp++
				}
			}
		}
		idleStr := L("Safe", "Aman")
		if n.FinOps != nil && n.FinOps.IdleCPUP95 != nil && n.FinOps.IdleRAMP95 != nil {
			idleStr = fmt.Sprintf("%.0f%%/%.0f%%", *n.FinOps.IdleCPUP95, *n.FinOps.IdleRAMP95)
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td>%s</td><td><code>%s</code></td><td align="center">%d/%d</td><td align="right"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), EscapeHTML(shortCity(n.Meta.Region)), EscapeHTML(n.Meta.PublicIP), svcsUp, svcsTot, EscapeHTML(idleStr)))
	}
	sb.WriteString(`</table></details>`)

	sb.WriteString(copyIPButtonsHTML(snap.Nodes))
	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatCompute(snap FleetSnapshot) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>🖥 %s</h3>`, L("Compute & Processes", "Komputasi & Proses")))

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Server Compute Overview", "Ringkasan Komputasi Server")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">CPU</th><th align="right">RAM</th><th align="right">Disk</th><th align="right">%s</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("Load 1m", "Load 1m"), L("Uptime", "Aktif")))
	for _, n := range snap.Nodes {
		m := &protocol.MetricSample{}
		if n.Live != nil && n.Live.Metric != nil {
			m = n.Live.Metric
		}
		dot := "🟢"
		if n.Meta.Status != "online" {
			dot = "🔴"
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td>%s <b>%s</b></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%.1f%%</code> (%s)</td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%.2f</code></td><td align="right"><code>%s</code></td></tr>`,
			dot, EscapeHTML(n.Meta.ID), m.CPUPct, m.RAMPct, fmtBytesTight(m.RAMUsed), m.DiskUsedPct, m.Load1, fmtUptimeShort(m.UptimeSec)))
	}
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<details open><summary>🧬 %s</summary>`, L("Per-Core Load & Disk I/O", "CPU Per-Core & Disk I/O")))
	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th align="right">C0</th><th align="right">C1</th><th align="right">C2</th><th align="right">C3</th><th align="right">Swap</th><th align="right">Disk I/O</th></tr>`, L("Node", "Server")))
	for _, n := range snap.Nodes {
		m := &protocol.MetricSample{}
		if n.Live != nil && n.Live.Metric != nil {
			m = n.Live.Metric
		}
		c := [4]string{"—", "—", "—", "—"}
		for i := 0; i < 4 && i < len(m.CPUCoresPct); i++ {
			c[i] = fmt.Sprintf("%.0f%%", m.CPUCoresPct[i])
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), c[0], c[1], c[2], c[3], fmtBytesTight(m.SwapUsed), fmtDiskRateShort(m.DiskReadBPS+m.DiskWriteBPS)))
	}
	sb.WriteString(`</table></details>`)

	type fleetProc struct {
		node string
		p    protocol.ProcessInfo
	}
	var all []fleetProc
	for _, n := range snap.Nodes {
		if n.Live != nil {
			for _, p := range n.Live.Processes {
				all = append(all, fleetProc{node: n.Meta.ID, p: p})
			}
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].p.CPUPct > all[j].p.CPUPct })
	if len(all) > 10 {
		all = all[:10]
	}
	if len(all) > 0 {
		sb.WriteString(fmt.Sprintf(`<details><summary>🔥 %s</summary>`, L("Top 10 Processes (by CPU)", "10 Proses Terberat (berdasarkan CPU)")))
		sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>%s</th><th align="right">PID</th><th align="right">CPU</th><th align="right">RAM</th></tr>`, L("Node", "Server"), L("Process", "Proses")))
		for _, item := range all {
			sb.WriteString(fmt.Sprintf(
				`<tr><td><code>%s</code></td><td><b>%s</b></td><td align="right"><code>%d</code></td><td align="right"><code>%.1f%%</code></td><td align="right"><code>%s</code></td></tr>`,
				EscapeHTML(item.node), EscapeHTML(truncateStr(item.p.Name, 18)), item.p.PID, item.p.CPUPct, fmtBytesShort(item.p.RSSBytes)))
		}
		sb.WriteString(`</table></details>`)
	}

	sb.WriteString(fmt.Sprintf(`<details><summary>🧾 %s</summary>`, L("OS, Kernel & Network Spec", "Spesifikasi OS, Kernel & Jaringan")))
	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>OS</th><th>Kernel</th><th>%s</th></tr>`, L("Node", "Server"), L("Public IP", "IP Publik")))
	for _, n := range snap.Nodes {
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td>%s</td><td><code>%s</code></td><td><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), EscapeHTML(strings.TrimSuffix(n.Meta.OS, " LTS")), EscapeHTML(n.Meta.Kernel), EscapeHTML(n.Meta.PublicIP)))
	}
	sb.WriteString(`</table></details>`)

	sb.WriteString(copyIPButtonsHTML(snap.Nodes))
	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatFinOps(snap FleetSnapshot) string {
	s := snap.Summary
	c := GetConfig()
	curr := s.Currency
	if curr == "" {
		curr = "USD"
	}
	statusBadge := L("Zero Spend", "Nol Tagihan")
	if s.CostMTDTotal > 0.009 {
		statusBadge = L("Check billing immediately", "Periksa tagihan segera")
	}
	guardActive := countBudgetGuards(snap.Nodes)
	dailyStr := L("Off", "Nonaktif")
	if c.DailyEnabled && c.DailyHour >= 0 {
		dailyStr = fmt.Sprintf("%02d:00 %s", c.DailyHour, TZAbbr())
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>💰 %s</h3>`, L("OCI Billing & Always Free Protection", "Tagihan OCI & Proteksi Always Free")))
	freeStatus := L("$0/mo", "$0/bln")
	freeDetail := fmt.Sprintf(L("%d Account(s) · Zero Spend", "%d Akun · Nol Tagihan"), len(snap.Nodes))
	if s.CostMTDTotal > 0.009 {
		freeStatus = L("Billed", "Berbayar")
		freeDetail = statusBadge
	}
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th>%s</th></tr>`,
		L("Summary", "Ringkasan"), L("Status", "Status"), L("Detail", "Keterangan")))
	sb.WriteString(fmt.Sprintf(`<tr><td>🛡️ Always Free</td><td align="right"><b>%s</b></td><td>%s</td></tr>`,
		EscapeHTML(freeStatus), EscapeHTML(freeDetail)))
	sb.WriteString(fmt.Sprintf(`<tr><td>💳 %s</td><td align="right"><b>%s %.2f</b></td><td>%s %d/%d %s</td></tr>`,
		L("Spend (MTD)", "Tagihan MTD"), EscapeHTML(curr), s.CostMTDTotal,
		L("Budget Guard", "Batas Biaya"), guardActive, len(snap.Nodes), L("Active", "Aktif")))
	sb.WriteString(fmt.Sprintf(`<tr><td>🔔 %s</td><td align="right"><b>%s</b></td><td>%s</td></tr>`,
		L("Daily Report", "Laporan Harian"), EscapeHTML(dailyStr), L("Auto Telegram", "Otomatis Telegram")))
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Tenancy Billing & Quotas", "Tagihan & Kuota Always Free")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">MTD</th><th align="right">A1</th><th align="right">Egress</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("Idle 7d", "Idle 7h")))
	for _, n := range snap.Nodes {
		fo := n.FinOps
		if fo == nil {
			sb.WriteString(fmt.Sprintf(`<tr><td><b>%s</b></td><td colspan="4"><i>%s</i></td></tr>`, EscapeHTML(n.Meta.ID), L("awaiting OCI sync...", "menunggu sinkronisasi OCI...")))
			continue
		}
		if fo.Status == "no_iam" && !fo.IAMConfigured {
			sb.WriteString(fmt.Sprintf(`<tr><td><b>%s</b></td><td colspan="4"><i>%s</i></td></tr>`, EscapeHTML(n.Meta.ID), L("OCI IAM Policy not configured yet", "IAM Policy OCI belum dikonfigurasi")))
			continue
		}
		idleStr := "—"
		if fo.IdleCPUP95 != nil && fo.IdleRAMP95 != nil {
			mark := "✅"
			if !fo.IdleSafe {
				mark = "⚠️"
			}
			idleStr = fmt.Sprintf("%.0f%%/%.0f%% %s", *fo.IdleCPUP95, *fo.IdleRAMP95, mark)
		}
		fc := fo.Currency
		if fc == "" {
			fc = curr
		}
		acctLabel := "PAYG"
		if strings.EqualFold(fo.Account, "free") {
			acctLabel = "Free Tier"
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b><br/><i>%s</i></td><td align="right"><b>%s %.2f</b></td><td align="right"><code>%.0fC/%.0fG</code></td><td align="right"><code>%.1fG</code></td><td align="right"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), EscapeHTML(acctLabel),
			EscapeHTML(fc), fo.CostMTD,
			fo.OCPUUsed, fo.RAMGBUsed, fo.EgressUsedGB, EscapeHTML(idleStr)))
	}
	sb.WriteString(`</table>`)

	hasHours := false
	var hrs strings.Builder
	hrs.WriteString(fmt.Sprintf(`<details open><summary>⏱ %s</summary>`, L("Monthly Free Hours Quota (Resets 1st)", "Kuota Jam Gratis Bulanan (Reset Tiap Tgl 1)")))
	hrs.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>%s</th><th align="right">%s</th><th align="right">%s</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("Metric", "Metrik"), L("Used", "Terpakai"), L("Projected", "Est. Akhir Bln"), L("Limit", "Batas Gratis")))
	for _, n := range snap.Nodes {
		if n.FinOps == nil {
			continue
		}
		for _, sec := range n.FinOps.Sections {
			if sec.ID == "a1_hours" && len(sec.Rows) > 0 {
				hasHours = true
				for _, r := range sec.Rows {
					if len(r.Cells) >= 4 {
						hrs.WriteString(fmt.Sprintf(
							`<tr><td><b>%s</b></td><td>%s</td><td align="right"><code>%s</code></td><td align="right"><b>~%s</b></td><td align="right"><code>%s</code></td></tr>`,
							EscapeHTML(n.Meta.ID), EscapeHTML(r.Cells[0]), EscapeHTML(r.Cells[1]), EscapeHTML(r.Cells[2]), EscapeHTML(r.Cells[3])))
					}
				}
			}
		}
	}
	hrs.WriteString(`</table></details>`)
	if hasHours {
		sb.WriteString(hrs.String())
	}

	sb.WriteString(fmt.Sprintf(`<details open><summary>📧 %s</summary>`, L("OCI Budget Guard ($0.01 · Email Alerts)", "Batas Biaya OCI ($0.01 · Notifikasi Email)")))
	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>%s</th><th>%s</th></tr>`,
		L("Node", "Server"), L("Budget Rule", "Aturan Biaya"), L("Recipient Email", "Email Tujuan")))
	for _, n := range snap.Nodes {
		if n.FinOps == nil {
			sb.WriteString(fmt.Sprintf(`<tr><td><b>%s</b></td><td colspan="2"><i>%s</i></td></tr>`, EscapeHTML(n.Meta.ID), L("awaiting sync...", "menunggu sinkronisasi...")))
			continue
		}
		if len(n.FinOps.Budgets) == 0 {
			sb.WriteString(fmt.Sprintf(`<tr><td>⚠️ <b>%s</b></td><td colspan="2"><i>%s</i></td></tr>`, EscapeHTML(n.Meta.ID), L("Not configured", "Belum terpasang")))
			continue
		}
		for _, b := range n.FinOps.Budgets {
			bCurr := b.Currency
			if bCurr == "" {
				bCurr = n.FinOps.Currency
			}
			if bCurr == "" {
				bCurr = curr
			}
			ruleDesc := L("Active", "Aktif")
			recip := "—"
			if len(b.AlertRules) > 0 {
				r := b.AlertRules[0]
				if r.ThresholdType == "PERCENTAGE" {
					ruleDesc = fmt.Sprintf("≥ %.0f%%", r.Threshold)
				} else {
					ruleDesc = fmt.Sprintf("≥ %s %.2f", bCurr, r.Threshold)
				}
				if strings.TrimSpace(r.Recipients) != "" {
					recip = r.Recipients
				}
			} else if b.Amount != nil {
				ruleDesc = fmt.Sprintf("≥ %s %.2f", bCurr, *b.Amount)
				if b.AlertRuleCount > 0 {
					recip = fmt.Sprintf("%d %s", b.AlertRuleCount, L("email rule(s)", "aturan email"))
				}
			}
			sb.WriteString(fmt.Sprintf(
				`<tr><td>✅ <b>%s</b></td><td align="right"><code>%s</code></td><td>%s</td></tr>`,
				EscapeHTML(n.Meta.ID), EscapeHTML(ruleDesc), EscapeHTML(recip)))
		}
	}
	sb.WriteString(`</table></details>`)

	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatEndpoints(snap FleetSnapshot) string {
	s := snap.Summary
	minSSL := minSSLDays(snap.Probes)
	var avgTTFB, avgUp float64
	for _, p := range snap.Probes {
		if p.Latest != nil {
			avgTTFB += float64(p.Latest.TTFBMs)
		}
		avgUp += p.Uptime24hPct
	}
	if len(snap.Probes) > 0 {
		avgTTFB /= float64(len(snap.Probes))
		avgUp /= float64(len(snap.Probes))
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>🌐 %s</h3>`, L("Endpoints & TLS Certificates", "Endpoint & Sertifikat TLS")))
	if len(snap.Probes) == 0 {
		sb.WriteString(fmt.Sprintf(`<blockquote>ℹ️ %s</blockquote>`, L("No HTTPS endpoints configured yet. Add probes from the Web UI.", "Belum ada endpoint HTTPS yang dipantau. Tambahkan endpoint melalui Web UI.")))
		sb.WriteString(richTimeFooter())
		return sb.String()
	}
	sslDetail := L("No TLS cert", "Tanpa sertifikat TLS")
	if minSSL >= 0 {
		sslDetail = fmt.Sprintf("SSL min %d %s", minSSL, L("days", "hari"))
	}
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th>%s</th></tr>`,
		L("Summary", "Ringkasan"), L("Value", "Nilai"), L("Detail", "Keterangan")))
	sb.WriteString(fmt.Sprintf(`<tr><td>✅ %s</td><td align="right"><b>%d/%d</b></td><td>%s %.2f%%</td></tr>`,
		L("Healthy", "Normal"), s.ProbesHealthy, s.ProbesTotal, L("24h Uptime", "Aktif 24j"), avgUp))
	sb.WriteString(fmt.Sprintf(`<tr><td>⚡ %s</td><td align="right"><b>%.0f ms</b></td><td>%s</td></tr>`,
		L("Avg TTFB", "Rerata TTFB"), avgTTFB, EscapeHTML(sslDetail)))
	sb.WriteString(`</table>`)

	sb.WriteString(buildProbesRichTable(snap.Probes))
	sb.WriteString(richTimeFooter())
	return sb.String()
}

func buildProbesRichTable(probes []protocol.ProbeView) string {
	sorted := make([]protocol.ProbeView, len(probes))
	copy(sorted, probes)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := int64(99999), int64(99999)
		if sorted[i].Latest != nil {
			a = sorted[i].Latest.TTFBMs
		}
		if sorted[j].Latest != nil {
			b = sorted[j].Latest.TTFBMs
		}
		return a < b
	})

	var sb strings.Builder
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>Endpoint</th><th>%s</th><th align="center">HTTP</th><th align="right">TTFB</th><th align="right">SSL</th></tr>`, L("Node", "Server")))
	for _, p := range sorted {
		icon := "🟢"
		code := "—"
		var ms int64
		ssl := "—"
		if p.Latest == nil || !p.Latest.OK {
			icon = "🔴"
		}
		if p.Latest != nil {
			ms = p.Latest.TTFBMs
			if p.Latest.StatusCode > 0 {
				code = fmt.Sprintf("%d", p.Latest.StatusCode)
			}
			if p.Latest.SSLDaysLeft != nil {
				ssl = fmt.Sprintf("%d%s", *p.Latest.SSLDaysLeft, L("d", " hr"))
			}
		}
		hint := p.NodeHint
		if hint == "" {
			hint = "—"
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td>%s <b>%s</b></td><td><code>%s</code></td><td align="center"><code>%s</code></td><td align="right"><code>%dms</code></td><td align="right"><b>%s</b></td></tr>`,
			icon, EscapeHTML(p.Name), EscapeHTML(hint), code, ms, ssl))
	}
	sb.WriteString(`</table>`)
	return sb.String()
}

func FormatNetwork(snap FleetSnapshot) string {
	ic := snap.Interconnect
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>🔗 %s</h3>`, L("Network & Connectivity", "Jaringan & Latensi Koneksi")))

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Latency & Reachability", "Latensi & Keterjangkauan")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th>%s</th></tr>`,
		L("Target", "Koneksi"), L("Latency", "Latensi"), L("Detail", "Keterangan")))
	if len(ic.Peers) > 0 {
		hCity := shortCityCompact(ic.HubRegion)
		if hCity == "" {
			hCity = "Hub"
		}
		for _, peer := range ic.Peers {
			pCity := shortCityCompact(peer.Region)
			if pCity == "" {
				pCity = peer.NodeID
			}
			if peer.Reachable {
				mn, mx, sum := peer.RTTMs, peer.RTTMs, 0.0
				for _, v := range peer.HistoryMs {
					if v < mn {
						mn = v
					}
					if v > mx {
						mx = v
					}
					sum += v
				}
				avg := peer.RTTMs
				if len(peer.HistoryMs) > 0 {
					avg = sum / float64(len(peer.HistoryMs))
				}
				sb.WriteString(fmt.Sprintf(`<tr><td>⚡ %s ⇄ %s</td><td align="right"><b>%.1f ms</b></td><td>min %.1f · %s %.1f · %s %.1f</td></tr>`,
					EscapeHTML(hCity), EscapeHTML(pCity), peer.RTTMs, mn, L("avg", "avg"), avg, L("max", "max"), mx))
				if len(peer.HistoryMs) >= 2 {
					sb.WriteString(fmt.Sprintf(`<tr><td>📈 %s</td><td colspan="2"><code>%s</code></td></tr>`, L("RTT Trend", "Tren RTT"), sparkline(peer.HistoryMs)))
				}
			} else {
				sb.WriteString(fmt.Sprintf(`<tr><td>⚡ %s ⇄ %s</td><td align="right"><i>%s</i></td><td>—</td></tr>`, EscapeHTML(hCity), EscapeHTML(pCity), L("measuring...", "mengukur...")))
			}
		}
	}
	ociRegion := L("Control Plane", "API Regional")
	if ic.OCIAPIRegion != "" {
		ociRegion = shortCity(ic.OCIAPIRegion)
	}
	sb.WriteString(fmt.Sprintf(`<tr><td>☁️ Cloudflare</td><td align="right"><b>%.1f ms</b></td><td>1.1.1.1 TCP</td></tr>`, ic.CloudflareMs))
	sb.WriteString(fmt.Sprintf(`<tr><td>🏛️ OCI API</td><td align="right"><b>%.1f ms</b></td><td>%s</td></tr>`, ic.OCIAPIMs, EscapeHTML(ociRegion)))
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("VNIC Traffic & TCP Sockets", "Lalu Lintas VNIC & Koneksi TCP")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th align="right">%s</th><th align="right">%s</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("RX", "Masuk"), L("TX", "Keluar"), L("TCP Est", "TCP Aktif"), L("Listen", "Terbuka")))
	for _, n := range snap.Nodes {
		var rx, tx float64
		var est, lst int
		if n.Live != nil && n.Live.Metric != nil {
			rx = n.Live.Metric.NetRxBPS
			tx = n.Live.Metric.NetTxBPS
			est = n.Live.Metric.TCPEstab
			lst = n.Live.Metric.TCPListen
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><code>%d</code></td><td align="right"><code>%d</code></td></tr>`,
			EscapeHTML(n.Meta.ID), fmtBitrateShort(rx), fmtBitrateShort(tx), est, lst))
	}
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<details><summary>🔓 %s</summary>`, L("Public Listening Ports", "Port Terbuka Publik")))
	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>%s</th><th align="right">Port</th><th>%s</th><th>%s</th></tr>`,
		L("Node", "Server"), L("Proto", "Protokol"), L("Bind", "Alamat"), L("Process", "Proses")))
	cnt := 0
	for _, n := range snap.Nodes {
		if n.Live == nil || n.Live.Security == nil {
			continue
		}
		for _, p := range n.Live.Security.ListeningPorts {
			a := strings.TrimSpace(p.Address)
			if a == "0.0.0.0" || a == "*" || a == "::" || a == "[::]" {
				sb.WriteString(fmt.Sprintf(
					`<tr><td><code>%s</code></td><td>%s</td><td align="right"><b>%s</b></td><td><code>%s</code></td><td><code>%s</code></td></tr>`,
					EscapeHTML(n.Meta.ID), strings.ToUpper(EscapeHTML(p.Proto)), EscapeHTML(p.Port), EscapeHTML(p.Address), EscapeHTML(truncateStr(p.Process, 18))))
				cnt++
			}
		}
	}
	if cnt == 0 {
		sb.WriteString(fmt.Sprintf(`<tr><td colspan="5"><i>%s</i></td></tr>`, L("No public ports detected", "Tidak ada port publik terdeteksi")))
	}
	sb.WriteString(`</table></details>`)

	sb.WriteString(copyIPButtonsHTML(snap.Nodes))
	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatServices(snap FleetSnapshot) string {
	var totalUp, totalAll int
	var totalRAM uint64
	for _, n := range snap.Nodes {
		if n.Live == nil {
			continue
		}
		for _, sv := range n.Live.Services {
			totalAll++
			totalRAM += sv.MemoryBytes
			if sv.ActiveState == "active" {
				totalUp++
			}
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>⚙️ %s</h3>`, L("Systemd Services", "Layanan Systemd")))
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th></tr>`, L("Summary", "Ringkasan"), L("Value", "Nilai")))
	sb.WriteString(fmt.Sprintf(`<tr><td>✅ %s</td><td align="right"><b>%d/%d</b></td></tr>`, L("Active Units", "Layanan Aktif"), totalUp, totalAll))
	sb.WriteString(fmt.Sprintf(`<tr><td>🧠 %s</td><td align="right"><b>%s</b></td></tr>`, L("Total Memory", "Total Memori"), fmtBytesShort(totalRAM)))
	sb.WriteString(`</table>`)

	for idx, n := range snap.Nodes {
		if n.Live == nil {
			continue
		}
		up := 0
		for _, sv := range n.Live.Services {
			if sv.ActiveState == "active" {
				up++
			}
		}
		openAttr := ""
		if idx == 0 {
			openAttr = " open"
		}
		sb.WriteString(fmt.Sprintf(`<details%s><summary>🖥 %s (%d/%d %s)</summary>`, openAttr, EscapeHTML(n.Meta.ID), up, len(n.Live.Services), L("active", "aktif")))
		sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>Unit</th><th align="center">Status</th><th align="right">RAM</th><th align="right">%s</th></tr>`, L("Uptime", "Aktif")))
		for _, sv := range n.Live.Services {
			icon := "🟢"
			if sv.ActiveState != "active" {
				icon = "🔴"
			}
			unitShort := strings.TrimSuffix(sv.Unit, ".service")
			sb.WriteString(fmt.Sprintf(
				`<tr><td><b>%s</b></td><td align="center">%s</td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td></tr>`,
				EscapeHTML(unitShort), icon, fmtBytesShort(sv.MemoryBytes), fmtUptimeShort(sv.UptimeSec)))
		}
		sb.WriteString(`</table></details>`)
	}

	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatSecurity(snap FleetSnapshot) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>🛡 %s</h3>`, L("Security & Audit Log", "Keamanan Server & Riwayat Audit")))

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Host Security Posture", "Status Keamanan Server")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="center">SSH</th><th align="right">%s</th><th align="center">Fail2ban</th><th align="center">Reboot</th></tr>`,
		L("Node", "Server"), L("Fail 24h", "Gagal 24j")))
	for _, n := range snap.Nodes {
		var sshCnt, fail24, banned int
		f2b := "—"
		reb := L("CLEAN", "AMAN")
		if n.Live != nil && n.Live.Security != nil {
			sec := n.Live.Security
			sshCnt = len(sec.ActiveSSH)
			fail24 = sec.FailedSSH24h
			banned = sec.Fail2BanBanned
			f2bState := sec.Fail2BanStatus
			if IsID() {
				switch f2bState {
				case "active":
					f2bState = "aktif"
				case "inactive":
					f2bState = "nonaktif"
				}
			}
			f2b = fmt.Sprintf("%s (%d)", f2bState, banned)
			if sec.RebootRequired {
				reb = L("NEEDED ⚠️", "PERLU ⚠️")
			}
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td align="center"><code>%d</code></td><td align="right"><code>%d</code></td><td align="center"><code>%s</code></td><td align="center"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), sshCnt, fail24, EscapeHTML(f2b), reb))
	}
	sb.WriteString(`</table>`)

	var active []protocol.AlertRecord
	for _, a := range snap.Alerts {
		if a.Status != "resolved" {
			active = append(active, a)
		}
	}
	if len(active) == 0 {
		sb.WriteString(fmt.Sprintf(`<blockquote>✅ <b>%s</b> %s</blockquote>`,
			L("No active alerts.", "Tidak ada peringatan aktif."),
			L("All Oracle Cloud monitoring rules are healthy.", "Seluruh aturan pemantauan Oracle Cloud dalam kondisi normal.")))
	} else {
		sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption><tr><th>%s</th><th>%s</th><th>%s</th><th>Status</th></tr>`,
			L("Active Alerts", "Peringatan Aktif"), L("Sev", "Tingkat"), L("Node", "Server"), L("Alert", "Peringatan")))
		for _, a := range active {
			icon := "⚠️"
			if a.Severity == "critical" {
				icon = "🚨"
			}
			stLabel := a.Status
			if IsID() {
				switch stLabel {
				case "active":
					stLabel = "aktif"
				case "acknowledged":
					stLabel = "dikonfirmasi"
				}
			}
			sb.WriteString(fmt.Sprintf(
				`<tr><td>%s</td><td><code>%s</code></td><td><b>%s</b></td><td><code>%s</code></td></tr>`,
				icon, EscapeHTML(a.NodeID), EscapeHTML(a.Title), EscapeHTML(stLabel)))
		}
		sb.WriteString(`</table>`)
	}

	loc := GetConfig().Location
	if len(snap.RecentAudit) > 0 {
		sb.WriteString(fmt.Sprintf(`<details><summary>📜 %s</summary>`, L("Recent Operator Audit Trail", "Riwayat Audit Operator Terkini")))
		sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>%s</th><th>%s</th><th>Target</th><th align="center">%s</th></tr>`,
			L("Time", "Waktu"), L("Actor", "Operator"), L("Action", "Aksi"), L("Res", "Hasil")))
		limit := 10
		if len(snap.RecentAudit) < limit {
			limit = len(snap.RecentAudit)
		}
		for i := 0; i < limit; i++ {
			ev := snap.RecentAudit[i]
			t := time.Unix(ev.TS, 0).In(loc).Format("15:04")
			st := "✅"
			if ev.Result != "ok" {
				st = "❌"
			}
			sb.WriteString(fmt.Sprintf(
				`<tr><td><code>%s</code></td><td><code>%s</code></td><td><b>%s</b></td><td><code>%s</code></td><td align="center">%s</td></tr>`,
				t, EscapeHTML(ev.Actor), EscapeHTML(ev.Action), EscapeHTML(ev.Target), st))
		}
		sb.WriteString(`</table></details>`)
	}

	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatRunbooks(snap FleetSnapshot, lastOutput string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>🎛 %s</h3>`, L("Server Controls & Quick Actions", "Kontrol & Aksi Cepat Server")))
	sb.WriteString(fmt.Sprintf(`<p>%s</p>`, L(
		"Select an action below to run directly. All executions are recorded automatically in the audit log.",
		"Pilih tombol di bawah untuk menjalankan tugas secara langsung. Seluruh riwayat eksekusi tercatat otomatis pada log audit.")))

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Action Guide", "Panduan Tombol")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th>%s</th></tr>`, L("Button", "Tombol"), L("Function", "Fungsi")))
	sb.WriteString(fmt.Sprintf(`<tr><td><b>📊 %s</b></td><td>%s</td></tr>`, L("Digest / Daily", "Laporan / Harian"), L("Send telemetry chart or daily Always Free cost report", "Mengirim grafik telemetri atau laporan biaya harian Always Free")))
	sb.WriteString(fmt.Sprintf(`<tr><td><b>🔄 %s</b></td><td>%s</td></tr>`, L("Sync OCI", "Sinkronkan OCI"), L("Refresh OCI billing, quotas, budgets, and 7d Idle p95", "Memperbarui data tagihan, kuota, budget, dan Idle 7 hari")))
	sb.WriteString(fmt.Sprintf(`<tr><td><b>🌐 %s</b></td><td>%s</td></tr>`, L("Check SSL", "Uji Web & SSL"), L("Probe all HTTPS endpoints and TLS expiry immediately", "Menguji seluruh endpoint HTTPS dan masa berlaku SSL")))
	sb.WriteString(fmt.Sprintf(`<tr><td><b>🔁 %s</b></td><td>%s</td></tr>`, L("Reload Nginx", "Muat Ulang Nginx"), L("Validate Nginx config and reload without downtime", "Memeriksa konfigurasi dan memuat ulang Nginx tanpa jeda layanan")))
	sb.WriteString(fmt.Sprintf(`<tr><td><b>🧹 %s</b></td><td>%s</td></tr>`, L("Clean Logs", "Bersihkan Log"), L("Vacuum systemd journal logs to 200 MB to keep disk clean", "Memangkas log sistem melebihi 200 MB agar kapasitas disk tetap lega")))
	sb.WriteString(`</table>`)

	if lastOutput != "" {
		sb.WriteString(fmt.Sprintf(`<details open><summary>💻 %s</summary><pre>%s</pre></details>`, L("Last Execution Output", "Hasil Eksekusi Terakhir"), EscapeHTML(lastOutput)))
	}
	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatSettings(snap FleetSnapshot) string {
	c := GetConfig()
	langLabel := "🇬🇧 English"
	if c.Lang == "id" {
		langLabel = "🇮🇩 Bahasa Indonesia"
	}
	zone, _ := NowLocal().Zone()
	if zone == "" {
		zone = "UTC"
	}
	dailyLabel := L("⏸ Disabled", "⏸ Nonaktif")
	if c.DailyEnabled {
		dailyLabel = fmt.Sprintf(L("✅ Active · %02d:00 %s", "✅ Aktif · %02d:00 %s"), c.DailyHour, zone)
	}
	guardActive := countBudgetGuards(snap.Nodes)
	guardLabel := fmt.Sprintf(L("%d/%d Active (≥ $0.01)", "%d/%d Aktif (≥ $0.01)"), guardActive, len(snap.Nodes))
	if len(snap.Nodes) == 0 {
		guardLabel = "—"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>⚙️ %s</h3>`, L("Bot Settings & Preferences", "Pengaturan Bot & Notifikasi")))
	sb.WriteString(fmt.Sprintf(`<p>%s</p>`, L(
		"Changes apply immediately to all bot views, alerts, daily reports, PNG charts, and Telegram slash commands.",
		"Perubahan langsung berlaku untuk seluruh tampilan bot, peringatan, laporan harian, grafik PNG, dan daftar perintah.")))

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Active Configuration", "Konfigurasi Aktif")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th></tr>`, L("Setting", "Pengaturan"), L("Value", "Status")))
	sb.WriteString(fmt.Sprintf(`<tr><td>🌐 %s</td><td align="right"><b>%s</b></td></tr>`, L("Language", "Bahasa"), langLabel))
	sb.WriteString(fmt.Sprintf(`<tr><td>☀️ %s</td><td align="right"><b>%s</b></td></tr>`, L("Daily Report", "Laporan Harian"), EscapeHTML(dailyLabel)))
	sb.WriteString(fmt.Sprintf(`<tr><td>🕒 %s</td><td align="right"><code>%s</code></td></tr>`, L("Timezone", "Zona Waktu"), EscapeHTML(c.Location.String())))
	sb.WriteString(fmt.Sprintf(`<tr><td>🛡️ %s</td><td align="right"><code>%s</code></td></tr>`, L("OCI Cost Guard", "Batas Biaya OCI"), EscapeHTML(guardLabel)))
	sb.WriteString(`</table>`)

	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatAlertCard(rec protocol.AlertRecord, ackedBy, actionNote string) string {
	c := GetConfig()
	isSSH := rec.Source == "ssh-watchdog" || strings.HasPrefix(rec.RuleKey, "ssh_login:")
	icon := "⚠️"
	badge := L("SYSTEM WARNING", "PERINGATAN SISTEM")
	sevLbl := L("WARNING", "PERINGATAN")
	if isSSH {
		icon = "🔐"
		badge = L("SSH SECURITY NOTICE", "INFO LOGIN SSH")
		sevLbl = L("SSH", "SSH")
	} else if rec.Severity == "critical" {
		icon = "🚨"
		badge = L("CRITICAL ALERT", "PERINGATAN KRITIS")
		sevLbl = L("CRITICAL", "KRITIS")
	}
	if rec.Status == "resolved" {
		icon = "✅"
		if isSSH {
			badge = L("SSH VERIFIED", "LOGIN SSH TERVERIFIKASI")
		} else {
			badge = L("RESOLVED", "SUDAH TERATASI")
		}
	} else if ackedBy != "" {
		icon = "☑️"
		badge = L("HANDLED · ", "DITANGANI · ") + sevLbl
	}
	node := rec.NodeID
	if node == "" {
		node = L("system", "sistem")
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>%s %s · %s</h3>`, icon, EscapeHTML(c.AppName), EscapeHTML(badge)))
	sb.WriteString(fmt.Sprintf(`<p><mark>%s</mark></p>`, EscapeHTML(rec.Title)))
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td><code>%s</code></td><th>%s</th><td><code>%s</code></td></tr>`, L("Node", "Server"), EscapeHTML(node), L("Source", "Sumber"), EscapeHTML(rec.Source)))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td colspan="3"><code>%s</code></td></tr>`, L("Rule", "Aturan"), EscapeHTML(rec.RuleKey)))
	if rec.Status == "resolved" && rec.ResolvedAt != nil && rec.TS > 0 {
		dur := fmtDuration(time.Duration(*rec.ResolvedAt-rec.TS) * time.Second)
		resText := L("Recovered automatically", "Pulih normal")
		if isSSH {
			resText = L("Verified / session ended", "Terverifikasi / sesi selesai")
		}
		sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td colspan="3"><b>%s</b> (%s)</td></tr>`, L("Status", "Status"), resText, EscapeHTML(dur)))
	}
	if ackedBy != "" {
		sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td colspan="3"><b>%s</b></td></tr>`, L("Handled By", "Ditangani Oleh"), EscapeHTML(ackedBy)))
	}
	sb.WriteString(`</table>`)
	if actionNote != "" {
		sb.WriteString(fmt.Sprintf(`<blockquote>%s</blockquote>`, EscapeHTML(actionNote)))
	}
	sb.WriteString(fmt.Sprintf(`<details open><summary>🔍 %s</summary><p>%s</p></details>`, L("Diagnostic Detail", "Detail Diagnostik"), EscapeHTML(rec.Detail)))
	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatResolvedCard(title, nodeID, ruleKey string, startedTS int64) string {
	c := GetConfig()
	if nodeID == "" {
		nodeID = L("system", "sistem")
	}
	durStr := "—"
	if startedTS > 0 {
		durStr = fmtDuration(time.Since(time.Unix(startedTS, 0)))
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>✅ %s · %s</h3>`, EscapeHTML(c.AppName), L("INCIDENT RESOLVED", "GANGGUAN TERATASI")))
	sb.WriteString(fmt.Sprintf(`<p><mark>%s</mark></p>`, EscapeHTML(title)))
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td><code>%s</code></td><th>%s</th><td><b>%s</b></td></tr>`, L("Node", "Server"), EscapeHTML(nodeID), L("Duration", "Durasi"), EscapeHTML(durStr)))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td colspan="3"><code>%s</code></td></tr>`, L("Rule", "Aturan"), EscapeHTML(ruleKey)))
	sb.WriteString(`</table>`)
	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatStorage(snap FleetSnapshot, dirsByNode map[string][]protocol.DiskDirEntry) string {
	var fleetUsed, fleetTotal uint64
	var fleetIO float64
	for _, n := range snap.Nodes {
		if n.Live != nil && n.Live.Metric != nil {
			fleetUsed += n.Live.Metric.DiskUsed
			fleetTotal += n.Live.Metric.DiskTotal
			fleetIO += n.Live.Metric.DiskReadBPS + n.Live.Metric.DiskWriteBPS
		} else {
			fleetTotal += n.Meta.DiskTotalBytes
		}
	}
	fleetFree := uint64(0)
	if fleetTotal > fleetUsed {
		fleetFree = fleetTotal - fleetUsed
	}
	fleetPct := 0.0
	if fleetTotal > 0 {
		fleetPct = float64(fleetUsed) * 100.0 / float64(fleetTotal)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>💾 %s</h3>`, L("Storage & Boot Volumes", "Penyimpanan & Volume Boot")))
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th>%s</th></tr>`,
		L("Summary", "Ringkasan"), L("Used", "Terpakai"), L("Detail", "Keterangan")))
	sb.WriteString(fmt.Sprintf(`<tr><td>💿 %s</td><td align="right"><b>%s / %s</b></td><td>%.1f%% · %s %s</td></tr>`,
		L("Total Storage", "Kapasitas Total"), fmtBytesShort(fleetUsed), fmtBytesShort(fleetTotal), fleetPct, L("Free", "Sisa"), fmtBytesShort(fleetFree)))
	sb.WriteString(fmt.Sprintf(`<tr><td>⚡ %s</td><td align="right"><b>%s</b></td><td>%s</td></tr>`,
		L("Disk I/O", "Total Disk I/O"), fmtDiskRateShort(fleetIO), L("All servers", "Semua server")))
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Boot Volume Capacity", "Kapasitas Volume Boot")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th align="right">%s</th><th align="right">%s</th><th align="right">Disk I/O</th><th align="right">Swap</th></tr>`,
		L("Node", "Server"), L("Used", "Terpakai"), L("Free", "Tersedia"), L("Pct", "Persen")))
	for _, n := range snap.Nodes {
		var used, total, swap uint64
		var pct, io float64
		total = n.Meta.DiskTotalBytes
		if n.Live != nil && n.Live.Metric != nil {
			m := n.Live.Metric
			used = m.DiskUsed
			if m.DiskTotal > 0 {
				total = m.DiskTotal
			}
			pct = m.DiskUsedPct
			io = m.DiskReadBPS + m.DiskWriteBPS
			swap = m.SwapUsed
		}
		free := uint64(0)
		if total > used {
			free = total - used
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><b>%.1f%%</b></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), fmtBytesTight(used), fmtBytesTight(free), pct, fmtDiskRateShort(io), fmtBytesTight(swap)))
	}
	sb.WriteString(`</table>`)

	for idx, n := range snap.Nodes {
		dirs := dirsByNode[n.Meta.ID]
		if len(dirs) == 0 {
			continue
		}
		diskTot := float64(n.Meta.DiskTotalBytes)
		if n.Live != nil && n.Live.Metric != nil && n.Live.Metric.DiskTotal > 0 {
			diskTot = float64(n.Live.Metric.DiskTotal)
		}
		if diskTot <= 0 {
			diskTot = 1
		}
		openAttr := ""
		if idx == 0 {
			openAttr = " open"
		}
		sb.WriteString(fmt.Sprintf(`<details%s><summary>📂 %s · %s</summary>`, openAttr, L("Directory Breakdown", "Rincian Penggunaan Direktori"), EscapeHTML(n.Meta.ID)))
		sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th align="right">%s</th><th align="right">%s</th></tr>`, L("Directory", "Direktori"), L("Size", "Ukuran"), L("Share", "Persen")))
		for _, d := range dirs {
			share := float64(d.Bytes) * 100.0 / diskTot
			sb.WriteString(fmt.Sprintf(
				`<tr><td><code>%s</code></td><td align="right"><b>%s</b></td><td align="right"><code>%.1f%%</code></td></tr>`,
				EscapeHTML(d.Path), fmtBytesShort(d.Bytes), share))
		}
		sb.WriteString(`</table></details>`)
	}

	sb.WriteString(richTimeFooter())
	return sb.String()
}

// FormatDailyReport builds a clean, modern Daily Cost & 24h Usage Report (works seamlessly for 1 or N accounts).
func FormatDailyReport(snap FleetSnapshot, usageByNode map[string]DailyNodeUsage) string {
	s := snap.Summary
	curr := s.Currency
	if curr == "" {
		curr = "USD"
	}

	var totalYesterday float64
	allIdleSafe := true
	guardActive := 0
	type guardRow struct {
		node  string
		email string
	}
	var guardRows []guardRow
	yesterdayDate := ""

	for _, n := range snap.Nodes {
		if n.FinOps != nil {
			totalYesterday += n.FinOps.CostYesterday
			if !n.FinOps.IdleSafe {
				allIdleSafe = false
			}
			if yesterdayDate == "" && len(n.FinOps.CostSeries) > 0 {
				rawDate := n.FinOps.CostSeries[len(n.FinOps.CostSeries)-1].Date
				if parsed, err := time.Parse("2006-01-02", rawDate); err == nil {
					yesterdayDate = FormatDateShort(parsed)
				}
			}
			for _, b := range n.FinOps.Budgets {
				if (b.State == "" || b.State == "ACTIVE") && (len(b.AlertRules) > 0 || b.AlertRuleCount > 0) {
					guardActive++
					if len(b.AlertRules) > 0 && strings.TrimSpace(b.AlertRules[0].Recipients) != "" {
						guardRows = append(guardRows, guardRow{node: n.Meta.ID, email: strings.TrimSpace(b.AlertRules[0].Recipients)})
					}
					break
				}
			}
		}
	}
	if yesterdayDate == "" {
		yesterdayDate = FormatDateShort(NowLocal().AddDate(0, 0, -1))
	}

	acctTxt := fmt.Sprintf(L("%d Oracle Cloud account(s)", "%d akun Oracle Cloud"), len(snap.Nodes))
	if len(snap.Nodes) == 2 && IsID() {
		acctTxt = "kedua akun Oracle Cloud"
	}

	verdictIcon := "✅"
	verdictBadge := L("ALWAYS FREE SAFE · $0/MONTH", "ALWAYS FREE AMAN · $0/BULAN")
	summaryLead := fmt.Sprintf(L("Billing through <b>%s</b> remains <b>$0</b> across %s.", "Tagihan hingga <b>%s</b> tercatat <b>$0</b> di %s."), EscapeHTML(yesterdayDate), EscapeHTML(acctTxt))
	if totalYesterday > 0.009 || s.CostMTDTotal > 0.009 {
		verdictIcon = "🚨"
		verdictBadge = fmt.Sprintf(L("BILLING DETECTED · %s %.2f", "TAGIHAN TERDETEKSI · %s %.2f"), curr, s.CostMTDTotal)
		summaryLead = fmt.Sprintf(L("Charges were recorded through <b>%s</b>. Check OCI Console immediately.", "Ada biaya tercatat pada periode <b>%s</b>. Segera cek konsol Oracle Cloud."), EscapeHTML(yesterdayDate))
	} else if !allIdleSafe {
		verdictIcon = "⚠️"
		verdictBadge = L("CHECK IDLE STATUS (<20%)", "CEK STATUS IDLE (<20%)")
		summaryLead = fmt.Sprintf(L("Billing through <b>%s</b> remains <b>$0</b>, but 7-day utilization is below 20%%.", "Tagihan hingga <b>%s</b> tetap <b>$0</b>, tetapi pemakaian 7 hari di bawah ambang 20%%."), EscapeHTML(yesterdayDate))
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>📊 %s · Oracle Cloud</h3>`, L("Daily Report", "Laporan Harian")))
	sb.WriteString(fmt.Sprintf(`<p>%s <mark>%s</mark><br/>%s</p>`, verdictIcon, EscapeHTML(verdictBadge), summaryLead))

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("Billing & Always Free Status", "Biaya & Status Always Free")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">%s</th><th align="right">%s</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("Yesterday", "Kemarin"), L("This Month", "Bulan Ini"), L("Idle 7d", "Idle 7h")))
	for _, n := range snap.Nodes {
		fo := n.FinOps
		if fo == nil {
			sb.WriteString(fmt.Sprintf(`<tr><td><b>%s</b></td><td colspan="3"><i>%s</i></td></tr>`, EscapeHTML(n.Meta.ID), L("Awaiting sync...", "Menunggu sinkronisasi...")))
			continue
		}
		idleStr := L("Safe ✅", "Aman ✅")
		if fo.IdleCPUP95 != nil && fo.IdleRAMP95 != nil {
			mark := "✅"
			if !fo.IdleSafe {
				mark = "⚠️"
			}
			idleStr = fmt.Sprintf("%.0f%%/%.0f%% %s", *fo.IdleCPUP95, *fo.IdleRAMP95, mark)
		}
		fc := fo.Currency
		if fc == "" {
			fc = curr
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td align="right"><b>%s %.2f</b></td><td align="right"><code>%s %.2f</code></td><td align="right"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), EscapeHTML(fc), fo.CostYesterday, EscapeHTML(fc), fo.CostMTD, EscapeHTML(idleStr)))
	}
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>%s</caption>`, L("24h Resource Usage (Avg / Peak)", "Pemakaian 24 Jam (Rata-Rata / Puncak)")))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th align="right">CPU</th><th align="right">RAM</th><th align="right">%s</th><th align="right">Disk</th></tr>`,
		L("Node", "Server"), L("Traffic", "Trafik")))
	for _, n := range snap.Nodes {
		u := usageByNode[n.Meta.ID]
		cpuTxt, ramTxt, netTxt := "—", "—", "—"
		if u.Samples > 0 {
			cpuTxt = fmt.Sprintf("%.0f%%/%.0f%%", u.CPUAvg, u.CPUPeak)
			ramTxt = fmt.Sprintf("%.0f%%/%.0f%%", u.RAMAvg, u.RAMPeak)
			netTxt = fmtBytesShort(uint64(u.NetRxBytes + u.NetTxBytes))
		} else if n.Live != nil && n.Live.Metric != nil {
			cpuTxt = fmt.Sprintf("%.1f%%", n.Live.Metric.CPUPct)
			ramTxt = fmt.Sprintf("%.1f%%", n.Live.Metric.RAMPct)
		}
		diskTxt := "—"
		if n.Live != nil && n.Live.Metric != nil {
			diskTxt = fmt.Sprintf("%s (%.0f%%)", fmtBytesTight(n.Live.Metric.DiskUsed), n.Live.Metric.DiskUsedPct)
		}
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td><td align="right"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), EscapeHTML(cpuTxt), EscapeHTML(ramTxt), EscapeHTML(netTxt), EscapeHTML(diskTxt)))
	}
	sb.WriteString(`</table>`)

	sb.WriteString(fmt.Sprintf(`<details open><summary>📦 %s</summary>`, L("Monthly Always Free Quotas (Resets 1st)", "Kuota Bulanan Always Free (Reset Tiap Tgl 1)")))
	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><tr><th>%s</th><th>%s</th><th align="right">%s</th><th align="right">%s</th></tr>`,
		L("Node", "Server"), L("Quota", "Kuota"), L("Used", "Terpakai"), L("Limit", "Batas")))
	for _, n := range snap.Nodes {
		fo := n.FinOps
		if fo == nil {
			continue
		}
		egLim := fo.EgressLimitGB
		if egLim <= 0 {
			egLim = 10240
		}
		egPct := fo.EgressUsedGB / egLim * 100.0
		sb.WriteString(fmt.Sprintf(
			`<tr><td><b>%s</b></td><td>Egress</td><td align="right"><code>%.1f GB</code> (%.1f%%)</td><td align="right"><code>%s</code></td></tr>`,
			EscapeHTML(n.Meta.ID), fo.EgressUsedGB, egPct, L("10,240 GB", "10.240 GB")))
		for _, sec := range fo.Sections {
			if sec.ID == "a1_hours" {
				for _, r := range sec.Rows {
					if len(r.Cells) >= 4 {
						lbl := r.Cells[0]
						if lbl == "OCPU-h" {
							lbl = L("CPU (OCPU-h)", "CPU (OCPU-jam)")
						} else if lbl == "GB-h" {
							lbl = L("RAM (GB-h)", "RAM (GB-jam)")
						}
						sb.WriteString(fmt.Sprintf(
							`<tr><td><code>%s</code></td><td>%s</td><td align="right"><code>%s</code> (~%s)</td><td align="right"><code>%s</code></td></tr>`,
							EscapeHTML(n.Meta.ID), EscapeHTML(lbl), EscapeHTML(r.Cells[1]), EscapeHTML(r.Cells[2]), EscapeHTML(r.Cells[3])))
					}
				}
			}
		}
	}
	sb.WriteString(`</table></details>`)

	sb.WriteString(fmt.Sprintf(`<table bordered striped compact><caption>🛡️ %s (≥ $0.01) · %d/%d %s</caption>`,
		L("OCI Budget Guard", "Batas Biaya OCI"), guardActive, len(snap.Nodes), L("Active", "Aktif")))
	if len(guardRows) > 0 {
		sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><th>%s</th></tr>`, L("Node", "Server"), L("Alert Email", "Email Notifikasi")))
		for _, g := range guardRows {
			sb.WriteString(fmt.Sprintf(`<tr><td>✅ <b>%s</b></td><td>%s</td></tr>`, EscapeHTML(g.node), EscapeHTML(g.email)))
		}
	} else {
		sb.WriteString(fmt.Sprintf(`<tr><td>%s</td></tr>`, L("No email budget alerts configured yet", "Belum ada pengaman biaya email terpasang")))
	}
	sb.WriteString(`</table>`)

	sb.WriteString(richTimeFooter())
	return sb.String()
}

func FormatTestCard(triggeredBy string, snap FleetSnapshot) string {
	c := GetConfig()
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<h3>🛰️ %s · %s</h3>`, EscapeHTML(c.AppName), L("Bot Ready", "Bot Siap Beroperasi")))
	sb.WriteString(fmt.Sprintf(`<p><mark>%s</mark></p>`, L("BOT CONNECTION VERIFIED", "KONEKSI BOT TERVERIFIKASI")))
	sb.WriteString(`<table bordered striped compact>`)
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td><code>%s</code></td></tr>`, L("Triggered By", "Dijalankan Oleh"), EscapeHTML(triggeredBy)))
	healthWord := L("Healthy", "Normal")
	if snap.Summary.HealthScore < 70 {
		healthWord = L("Critical", "Gangguan")
	} else if snap.Summary.HealthScore < 90 {
		healthWord = L("Attention", "Perhatian")
	}
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td><b>%d/%d %s · %s</b></td></tr>`,
		L("Server Status", "Status Server"), snap.Summary.NodesOnline, snap.Summary.NodesTotal, L("Nodes Online", "Server Aktif"), healthWord))
	sb.WriteString(fmt.Sprintf(`<tr><th>%s</th><td>%s</td></tr>`,
		L("Capabilities", "Fitur Aktif"), L("Native Tables · Retina PNG Charts · Daily Report · Mini App", "Tabel Interaktif · Grafik PNG · Laporan Harian · Mini App")))
	sb.WriteString(`</table>`)
	sb.WriteString(richTimeFooter())
	return sb.String()
}
