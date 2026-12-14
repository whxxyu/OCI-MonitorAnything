# Telegram Bot & Mini App Setup

`OCI-MonitorAnything` ships with a full interactive **Telegram Control Plane** featuring:
- Zero-delay instant navigation (10+ views with inline keyboard switching)
- Native Telegram HTML tables, collapsible blockquotes, and 1-tap `Copy IP` buttons
- High-resolution **1080×840 mobile-first PNG telemetry & FinOps charts** rendered natively in Go
- **Daily Free-Tier Report** confirming `$0.00` spend, A1 quotas, idle safety, and email budget guards
- **Zero-Trust Telegram Mini App Auto-Login** — opens the full Web Dashboard inside Telegram without typing a password

---

## Step 1: Create Your Bot via `@BotFather`

1. Message [@BotFather](https://t.me/BotFather) on Telegram and send `/newbot`.
2. Choose a display name (e.g. `OCI-MonitorAnything`) and a username (e.g. `my_oci_ma_bot`).
3. Copy the **HTTP API Token** (`123456789:AAH...`).

## Step 2: Get Your Numeric Telegram User ID

1. Message [@userinfobot](https://t.me/userinfobot) (or [@RawDataBot](https://t.me/RawDataBot)).
2. Copy your numeric **Id** (e.g. `123456789`).
3. Start a conversation with your new bot by tapping **Start** (`/start`) so it can send proactive alerts.

## Step 3: Configure `hub.env`

Edit `/etc/oci-monitor-anything/hub.env`:

```env
PORTAL_URL=https://monitor.example.com
TG_BOT_TOKEN=123456789:AAH_YOUR_BOT_TOKEN_HERE
TG_BOT_USERNAME=my_oci_ma_bot
TG_CHAT_ID=123456789
TG_ALERTS_ENABLED=1
TG_DAILY_DIGEST=1
TG_DAILY_DIGEST_HOUR=8
```

Restart the Hub:
```bash
sudo systemctl restart oci-monitor-anything-hub
```

On startup, the Hub automatically registers the bot's slash command menu (`setMyCommands`) and the **Mini App Menu Button** (`setChatMenuButton`) pointing to `PORTAL_URL`.

---

## Zero-Trust Mini App Auto-Login

When you open your dashboard from the bot's **Mini App** button (requires HTTPS `PORTAL_URL`):
1. Telegram supplies a cryptographically signed `window.Telegram.WebApp.initData` payload.
2. The frontend posts it to `POST /api/auth/telegram`.
3. The Hub verifies the HMAC-SHA256 signature using `TG_BOT_TOKEN`, checks `auth_date` freshness (anti-replay), and verifies `user.id === TG_CHAT_ID`.
4. Only the whitelisted owner receives an authenticated session cookie automatically. Anyone else is rejected with `403`.

---

## Interactive Bot Commands

| Command | Description |
|---|---|
| `/start` / `/status` | Live Command Deck overview (Health Score, MTD spend, SSL, RTT, fleet matrix) |
| `/compute` | Per-node CPU, RAM, load average, uptime, and top processes |
| `/storage` | Boot volume utilization, Disk I/O, and 1-tap `journalctl --vacuum-size=200M` |
| `/finops` | OCI Usage API spend, A1 hourly burn rate, Always Free quotas, and budget guards |
| `/daily` | Send today's **Daily Free-Tier Report** on demand |
| `/budget <node> <amount> [email]` | Create or update an OCI Budget Guard right from Telegram |
| `/ssl` | HTTPS endpoint TTFB leaderboard and TLS certificate expiry timeline |
| `/network` | Inter-region RTT mesh, Cloudflare/OCI API reachability, and VNIC throughput |
| `/services` | Monitored systemd unit states across all servers |
| `/security` | Active alerts, SSH sessions, 24h failed SSH attempts, and Fail2ban bans |
| `/ops` / `/controls` | Server controls: `nginx -t && reload`, journal vacuum, OCI sync, and SSL sweep |
| `/settings` / `/lang [en\|id]` | Bot settings: live EN/ID switcher & daily report on/off + hour schedule |
| `/digest [1h\|6h\|24h]` | Send the `1080×840` mobile-first PNG telemetry chart + fleet matrix |
