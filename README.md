<p align="center">
  <img src="docs/assets/banner.png" alt="OCI-MonitorAnything" width="100%" />
</p>

<p align="center">
  <a href="https://ocima-demo.whxxyu.pl"><img src="https://img.shields.io/badge/Live%20Demo-ocima--demo.whxxyu.pl-0ea5e9?labelColor=0f172a" alt="Live Demo" /></a>
  <a href="https://github.com/whxxyu/OCI-MonitorAnything/releases/latest"><img src="https://img.shields.io/github/v/release/whxxyu/OCI-MonitorAnything?display_name=tag&labelColor=0f172a&color=0284c7" alt="Release" /></a>
  <a href="backend/go.mod"><img src="https://img.shields.io/badge/Go-1.27-38bdf8?labelColor=0f172a" alt="Go 1.27" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-64748b?labelColor=0f172a" alt="MIT License" /></a>
</p>

<p align="center">
  Self-hosted control plane, Always Free cost guard, and interactive Telegram bot for <strong>Oracle Cloud Infrastructure (OCI)</strong>.<br />
  Runs on <strong>1 server (All-in-One)</strong> or scales to <strong>2..N servers</strong> across regions and tenancies in under 25 MB RAM.<br />
  <a href="https://ocima-demo.whxxyu.pl"><strong>Try the Live Demo →</strong></a> <code>admin / demo</code>
</p>

<p align="center">
  <img src="docs/assets/dashboard-overview-demo.png" alt="Overview Dashboard" width="100%" />
</p>

---

## Highlights

- **1-Instance & Multi-Instance Universal (`1..N` Servers)** — Deploy All-in-One on a single Always Free VM or scale across multiple OCI regions and tenancies, with an adaptive **Live Network Topology Map** (Dual-Region Hero Backbone for 2 servers, Tree Bus for 4–10+ servers), redesigned **Links List**, and automatic WebSocket Ping/Pong RTT fallback for firewalled or tunneled agents.
- **100% Native Go OCI FinOps (`oci-go-sdk/v65`)** — Authenticates via Instance Principal (`IMDSv2`) with automatic **Free Tier (`2 OCPU / 12 GB`) vs PAYG (`4 OCPU / 24 GB`)** detection. No API keys on disk, no Python runtime, no OCI CLI.
- **Automatic `$0.01` Budget Guard + Manual Edit** — Auto-detects your OCI Console owner email and creates an idempotent `$0.01` budget alert (`oci-monitor-anything-free-guard`). Adjust anytime via Web UI, Telegram (`/budget`), or CLI (`--setup-budget`).
- **7-Day OCI Idle Reclaim Protection** — Monitors official OCI `p95` CPU & RAM metrics against Oracle's `20%` reclaim threshold.
- **Systemd, Docker & Log Viewer Pro** — Inspects Linux systemd units + auto-detected Docker containers (`/var/run/docker.sock`) with per-container CPU/RAM, crash-loop alerts, and a searchable/filterable **Log Viewer Pro** (`journalctl` & `docker logs`) with `.log` export.
- **Alerting, Webhooks, MTTR & Maintenance Windows** — Multi-channel alerts via **Telegram**, **Discord**, **Slack**, **ntfy**, **Generic Webhooks**, and pure-Go **PWA Web Push** (VAPID `aes128gcm`), paired with an **Incident Timeline**, 30-day **MTTR** stats, timed **Maintenance Silence Windows**, and a post-auth **SSH Login Watchdog** with GeoIP enrichment.
- **Centralized Settings, Security & Privacy First** — Manage panel branding, language (`EN`/`ID`), alert rules, PBKDF2-SHA256 passwords (`--reset-password`), SQLite backups (`.db`), JSON config export/import, sanitized diagnostic bundles, optional **TOTP 2FA** (`--reset-2fa`), 1-click **Privacy Mode** (`Eye` toggle), and client-side **HD PNG Share Cards** (`1200×630`).
- **Single-Binary & Multi-Arch Docker (`~10 MB`)** — Installable PWA React dashboard embedded inside `oci-ma-hub`, paired with a static `~9 MB` `oci-ma-agent` — available as native binaries or pre-built GHCR Docker images (`linux/arm64` & `linux/amd64`) with **zero external bloat**.
- **Telegram Bot & Zero-Trust Mini App** — Instant inline navigation across 13 commands, native HTML tables, Go-rendered `1080×840` PNG telemetry digests, Daily Free-Tier Reports, and HMAC-SHA256 Mini App auto-login.

---

## Quick Start

Choose how you want to run **OCI-MonitorAnything** on your OCI server:

| Method | Best For | What's Included |
|---|---|---|
| **Native (`install.sh`)** | Most OCI VMs *(Recommended)* | All metrics, OCI FinOps, Telegram, host systemd & Docker container controls |
| **Docker (`ghcr.io`)** | Docker / Portainer users | All metrics, OCI FinOps, Telegram & Docker container monitoring — zero host setup |

### Option 1 — Native (1-Line Install)

```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh | sudo bash
```

When finished, the installer prints your **Dashboard URL** and **generated login credentials**.

<details>
<summary>With a public domain (Caddy Auto-HTTPS or existing Nginx)</summary>

**Automatic HTTPS via Caddy** (ports 80/443 open):
```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- --network caddy --domain monitor.example.com
```

**Behind existing Nginx** ([config example](deploy/nginx/oci-monitor-anything.conf.example)):
```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- --network proxy --domain monitor.example.com
```

</details>

### Option 2 — Docker (Pre-Built Image)

1. Download [docker-compose.yml](docker-compose.yml):
   ```bash
   curl -fsSLO https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/docker-compose.yml
   ```
2. Set `PANEL_PASSWORD` and `AGENT_TOKEN` inside `docker-compose.yml` (or a `.env` file), then start:
   ```bash
   docker compose up -d
   ```
3. Open `http://127.0.0.1:9105` (or your reverse proxy domain) and sign in with your password.

> Pulls `ghcr.io/whxxyu/oci-monitor-anything:latest` (`linux/arm64` & `linux/amd64`) with both Hub and Agent included.

### Add More OCI Servers (Optional)

In the dashboard, click **`+ Add Server`** to copy your ready-to-run command — no inbound firewall port is needed on secondary servers.

<details>
<summary>Manual multi-server commands (Native & Docker)</summary>

**Native:**
```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- \
    --mode agent \
    --hub-ws wss://monitor.example.com/api/agent/ws \
    --token "<YOUR_AGENT_TOKEN>"
```

**Docker:**
```bash
curl -fsSLO https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/docker-compose.agent.yml
HUB_WS_URL="wss://monitor.example.com/api/agent/ws" \
AGENT_TOKEN="<YOUR_AGENT_TOKEN>" \
docker compose -f docker-compose.agent.yml up -d
```

</details>

### Just Want to Preview? (Demo Mode)

Try the **[Live Demo](https://ocima-demo.whxxyu.pl)** directly in your browser (credentials pre-filled: `admin` / `demo`), or run locally with simulated OCI servers:

```bash
# With Docker (1..10 simulated OCI nodes via --demo-nodes):
docker run --rm -p 9105:9105 -e HUB_BIND=0.0.0.0:9105 -e COOKIE_SECURE=0 \
  ghcr.io/whxxyu/oci-monitor-anything:latest --demo --demo-nodes 5

# Or without Docker (download oci-ma-hub from Releases, or run `make demo`):
./oci-ma-hub --demo --demo-nodes 5
```

Open `http://127.0.0.1:9105` and sign in with `admin` / `demo`.

---

## OCI IAM Setup (2 Minutes, Zero API Keys)

This lets your OCI server read Always Free billing, quotas, idle metrics, and manage the `$0.01` email budget guard directly — **no API keys or `.pem` files needed**.

> **Easiest way:** Install first, open the **FinOps** tab in the Web UI, and click **🔑 IAM** — it auto-fills your server's exact `instance.id` with 1-click Copy buttons for every field below.

### Step 1 — Create a Dynamic Group

1. Open **OCI Console** → **Identity & Security** → **Domains** → **Default** → **Dynamic Groups** → **Create Dynamic Group**.
2. **Name:** `oci-monitor-anything-nodes`
3. **Matching Rule** (paste your instance OCID from Web UI **FinOps → IAM**, or from your server via `curl -H "Authorization: Bearer Oracle" http://169.254.169.254/opc/v2/instance/id`):
   ```text
   ANY {instance.id = 'ocid1.instance.oc1.<region>.<your-instance-id>'}
   ```

### Step 2 — Create a Policy (Root Compartment)

1. Go to **Identity & Security** → **Policies** → make sure your **Root Compartment** is selected → **Create Policy**.
2. **Name:** `oci-monitor-anything-policy`
3. Toggle **Show manual editor** and paste these 7 lines:
   ```text
   Allow dynamic-group oci-monitor-anything-nodes to read usage-reports in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to manage usage-budgets in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read metrics in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read instance-family in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read volume-family in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read users in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read limits in tenancy
   ```

### Step 3 — Verify

Wait ~30 seconds for OCI IAM to propagate, then run:

```bash
# Native install:
oci-ma-agent --check-oci

# Docker install:
docker exec oci-monitor-anything-agent oci-ma-agent --check-oci
```

All **8 checks** should print `[PASS]`. See **[docs/oci-iam-setup.md](docs/oci-iam-setup.md)** for what each statement does, multi-instance rules, and a strict read-only option.

---

## Screenshots

### FinOps & Always Free Cost Guard

30-day OCI Usage API billing chart, monthly A1 free-hour burn projection, 7-day Idle Guardrail, Auto-Fill IAM guide, and editable `$0.01` OCI Budget Guard.

<img src="docs/assets/dashboard-finops-demo.png" alt="FinOps & Always Free Cost Guard" width="100%" />

### Compute Telemetry & Fleet Comparison

Multi-range charts (`15m`–`30d`), adaptive 1-node or multi-node comparison, per-core load bars, and searchable top processes linked directly to live `journalctl` logs.

<img src="docs/assets/dashboard-compute-demo.png" alt="Compute Telemetry & Fleet Comparison" width="100%" />

### Telegram Native Go Visual Digest (`1080×840` PNG)

Rendered natively in Go inside `oci-ma-hub` with zero browser overhead. Trigger via `/digest` or schedule daily.

<img src="docs/assets/telemetry-digest-demo.png" alt="Telegram Native Go Visual Digest" width="100%" />

---

## Telegram Bot & Zero-Trust Mini App

Add `TG_BOT_TOKEN`, `TG_BOT_USERNAME`, and `TG_CHAT_ID` to `/etc/oci-monitor-anything/hub.env` to enable instant interactive commands, daily Always Free billing verification, and passwordless Mini App auto-login strictly restricted to your whitelisted Telegram ID.

<details>
<summary>View all 13 Telegram commands</summary>

| Command | Description |
|---|---|
| `/start` · `/status` | Live Command Deck overview (Health Score, MTD spend, SSL, RTT, fleet matrix) |
| `/compute` | CPU, RAM, load average, uptime, and top processes |
| `/storage` | Boot volume usage, Disk I/O, and 1-tap `journalctl` 200M vacuum |
| `/finops` | OCI Usage API spend, A1 burn rate, Always Free quotas, and budget guards |
| `/daily` | Deliver today's Daily Free-Tier Report on demand |
| `/budget <node> <amount> [email]` | Create or update an OCI Budget Guard right from Telegram |
| `/ssl` | HTTPS TTFB leaderboard and TLS certificate expiry timeline |
| `/network` | Inter-region RTT mesh, Cloudflare/OCI API reachability, and VNIC traffic |
| `/services` | Monitored systemd service states across all connected servers |
| `/security` | Active alerts, SSH sessions, failed SSH (24h), and Fail2ban bans |
| `/ops` · `/controls` | Server controls: `nginx -t && reload`, journal vacuum, OCI sync & SSL sweep |
| `/settings` · `/lang` | Bot settings: live EN/ID switcher & daily report schedule toggle/hour |
| `/digest [1h\|6h\|24h]` | Send the `1080×840` mobile-first PNG telemetry digest (embedded Inter + JetBrains Mono) |

</details>

---

## Architecture

```mermaid
flowchart LR
    subgraph OCI_1["OCI Instance #1 (All-in-One or Hub)"]
        HUB["oci-ma-hub (~10 MB)<br/>Embedded UI · SQLite WAL · SSE · Telegram Bot"]
        AG1["oci-ma-agent (~9 MB)<br/>/proc · systemd · Native Go OCI SDK"]
        AG1 -- "ws://127.0.0.1:9105/api/agent/ws" --> HUB
    end

    subgraph OCI_N["Optional OCI Instances #2..N"]
        AGN["oci-ma-agent (~9 MB)<br/>Outbound WSS · Instance Principal"]
        AGN -- "wss://monitor.example.com/api/agent/ws" --> HUB
    end

    AG1 -. "IMDSv2 Instance Principal" .-> OCIAPI["OCI Native APIs<br/>Usage · Budgets · Monitoring · Compute · Limits · IAM"]
    AGN -. "IMDSv2 Instance Principal" .-> OCIAPI
    HUB <--> USER["Web NOC Dashboard & Telegram Mini App"]
```

---

## Documentation

| Guide | Purpose |
|---|---|
| **[AGENTS.md](AGENTS.md)** | Deterministic install, verification, and ops playbook for AI agents |
| **[docs/oci-iam-setup.md](docs/oci-iam-setup.md)** | Step-by-step OCI Dynamic Group & Policy setup (zero API keys) |
| **[docs/telegram-bot-setup.md](docs/telegram-bot-setup.md)** | BotFather setup, commands, Daily Report & Mini App auto-login |
| **[docs/architecture.md](docs/architecture.md)** | Deep dive into Hub/Agent RPC, SQLite WAL, OCI SDK & security model |
| **[.env.hub.example](.env.hub.example)** · **[.env.agent.example](.env.agent.example)** | Complete configuration reference for Hub and Agent |
| **[CHANGELOG.md](CHANGELOG.md)** · **[SECURITY.md](SECURITY.md)** | Release history and vulnerability reporting policy |

---

## Upgrading

**Native:**
```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- --upgrade
```
Creates a SQLite backup, verifies SHA256 checksums, swaps binaries atomically, preserves `/etc/oci-monitor-anything/*.env`, and restarts services.

**Docker:**
```bash
docker compose pull && docker compose up -d
```
Pulls the latest `ghcr.io/whxxyu/oci-monitor-anything:latest` image and recreates the containers while keeping your SQLite database safe in the `hub_data` volume. *(For secondary Docker agents: `docker compose -f docker-compose.agent.yml pull && docker compose -f docker-compose.agent.yml up -d`.)*

---

## Uninstalling

**Native:**
```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- --uninstall
```
Stops and removes the systemd services, binaries, `/etc/oci-monitor-anything`, and `/var/lib/oci-monitor-anything`. *(Append `--keep-data` to preserve your config and SQLite database.)*

**Docker:**
```bash
docker compose down -v
```

---

## License

Released under the **[MIT License](LICENSE)** © 2026 [whxxyu](https://github.com/whxxyu).
