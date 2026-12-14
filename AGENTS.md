# AGENTS.md — AI Agent Playbook for OCI-MonitorAnything

This guide enables AI coding and infrastructure agents (Claude Code, Codex, Gemini CLI, Cursor, Antigravity, OpenHands, etc.) to **deploy, configure, verify, upgrade, and develop** `OCI-MonitorAnything` cleanly and deterministically with zero guesswork.

---

## Part 1 — Deployment & Operations Playbook

### 1.1 Preflight Checks (Run First)

Before modifying any target Linux server, run these read-only checks:

```bash
uname -s -m                                         # Must be Linux arm64/aarch64 or x86_64/amd64
id -u                                               # Must be 0 (root) or sudo-capable
systemctl --version | head -n 1                     # systemd required for native install
curl -fsS -m 2 -H "Authorization: Bearer Oracle" \
  http://169.254.169.254/opc/v2/instance/region || echo "Not on OCI or IMDSv2 blocked"
ss -tlnp | grep -E ':80|:443|:9105' || true         # Detect existing Nginx/Caddy/port conflicts
```

### 1.2 Mandatory Questions to Ask the User Before Installing

Never assume personal values. Ask the user concisely for any missing item below before executing `install.sh`:

1. **Topology:**
   - **1-Instance (All-in-One):** Hub + Agent on the same OCI server (`--mode all-in-one`).
   - **Multi-Instance (2..N nodes):** Primary server runs `--mode all-in-one` (or `--mode hub`), secondary OCI servers run `--mode agent`.
2. **Network Exposure Mode (for the Hub):**
   - `proxy` — Behind an existing Nginx / Cloudflare Tunnel / Traefik (`HUB_BIND=127.0.0.1:9105`, needs `--domain`).
   - `caddy` — Fresh OCI VM with TCP 80/443 open (auto-installs Caddy + Let's Encrypt HTTPS, needs `--domain`).
   - `local` — Bound to `127.0.0.1:9105` (access via SSH tunnel or Tailscale; no public domain required).
3. **Language & Timezone:** `--lang en` (default) or `--lang id`, and IANA timezone (e.g. `UTC`, `Asia/Jakarta`, `America/New_York`).
4. **Optional Telegram Integration:** Bot token from `@BotFather` (`TG_BOT_TOKEN`), numeric owner Telegram user ID (`TG_CHAT_ID`), and bot username (`TG_BOT_USERNAME`).
5. **OCI Budget Guard (`$0.01` default):** Confirm whether to keep `AUTO_SETUP_BUDGET=1` (auto-creates a `$0.01` monthly budget + email alert using the OCI Console email automatically) or pass `--budget-amount` / `--budget-email`.

---

### 1.3 Non-Interactive Deployment Commands

#### Case A — 1-Instance (All-in-One)

```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- \
    --yes \
    --mode all-in-one \
    --network proxy \
    --domain monitor.example.com \
    --lang en \
    --tz UTC
```

*(If running from a local git clone with Go + Node.js installed and before a GitHub Release exists, append `--from-source`.)*

#### Case B — Adding Secondary OCI Instances (Multi-Instance)

1. Read the Hub's shared `AGENT_TOKEN` from `/etc/oci-monitor-anything/hub.env` (never echo it into public logs or commit it).
2. Run on each additional OCI server (can be in a completely different region or OCI tenancy):

```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- \
    --yes \
    --mode agent \
    --hub-ws wss://monitor.example.com/api/agent/ws \
    --token "<AGENT_TOKEN>" \
    --node-id oci-eu-frankfurt
```

#### Case C — Pre-Built Multi-Arch Docker Deployment (GHCR)

For Docker-first hosts (`linux/arm64` & `linux/amd64`, zero local build):

```bash
curl -fsSLO https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/docker-compose.yml
# Set PANEL_PASSWORD and AGENT_TOKEN in .env (or inside docker-compose.yml)
docker compose up -d
```

For secondary OCI nodes via Docker:
```bash
curl -fsSLO https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/docker-compose.agent.yml
HUB_WS_URL="wss://monitor.example.com/api/agent/ws" AGENT_TOKEN="<AGENT_TOKEN>" \
  docker compose -f docker-compose.agent.yml up -d
```

#### Case D — Safe Zero-Downtime Upgrade

**Native** (backs up SQLite DB automatically, verifies SHA256 checksums, swaps binaries atomically, restarts services):
```bash
curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh \
  | sudo bash -s -- --upgrade
```

**Docker:**
```bash
docker compose pull && docker compose up -d
```

---

### 1.4 OCI Instance Principal IAM Setup (Zero API Keys)

This project authenticates to OCI exclusively via **Instance Principal (`IMDSv2`)** using the native Go OCI SDK (`github.com/oracle/oci-go-sdk/v65`). **Do NOT install Python or OCI CLI.**

Guide the user to create these two resources once per OCI tenancy (exact details in [docs/oci-iam-setup.md](docs/oci-iam-setup.md)):

1. **Dynamic Group name:** `oci-monitor-anything-nodes`
   - Fetch the node's exact OCID directly from the server:
     ```bash
     curl -fsS -H "Authorization: Bearer Oracle" http://169.254.169.254/opc/v2/instance/id
     ```
   - Matching rule: `instance.id = '<INSTANCE_OCID>'` (or `instance.compartment.id = '<COMPARTMENT_OCID>'`).
2. **Root Compartment Policy name:** `oci-monitor-anything-policy`
   ```text
   Allow dynamic-group oci-monitor-anything-nodes to read usage-reports in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to manage usage-budgets in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read metrics in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read instance-family in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read volume-family in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read users in tenancy
   Allow dynamic-group oci-monitor-anything-nodes to read limits in tenancy
   ```
   *(The 7th statement `read limits in tenancy` enables authoritative **Free Tier (`2 OCPU / 12 GB`) vs PAYG (`4 OCPU / 24 GB`)** detection via OCI Limits API; if omitted, the agent automatically infers tier from A1 capacity & regions and users can also toggle per server in Web UI or via `OCI_ACCOUNT_TYPE=free|payg`.)*
3. **Verify IAM, Account Tier & Auto-Budget immediately from CLI:**
   ```bash
   oci-ma-agent --check-oci
   ```
   All 8 checks must report `[PASS]`.
4. **Manually create or update OCI Budget Guard from CLI (optional):**
   ```bash
   oci-ma-agent --setup-budget --amount 0.01                  # Auto-detects OCI Console email
   oci-ma-agent --setup-budget --amount 1.00 --email ops@example.com
   ```

---

### 1.5 Post-Install Verification Gates

Run every gate below before reporting completion to the user:

```bash
# 1. Systemd service health
systemctl is-active oci-monitor-anything-hub oci-monitor-anything-agent

# 2. Hub HTTP health & agent count
curl -fsS http://127.0.0.1:9105/api/healthz
# Expected: {"connected_agents":N,"status":"ok",...}

# 3. Runtime public config (verifies lang, timezone, telegram, version)
curl -fsS http://127.0.0.1:9105/api/config

# 4. OCI Native SDK Preflight (on every OCI node)
oci-ma-agent --check-oci
```

---

### 1.6 Troubleshooting Decision Tree

| Symptom | Root Cause | Fix |
|---|---|---|
| `oci-ma-agent --check-oci` fails `Instance Principal` or returns `404 NotAuthorizedOrNotFound` | Dynamic Group `oci-monitor-anything-nodes` missing the instance OCID, or policy `oci-monitor-anything-policy` not in Root Compartment, or still propagating (~30s). | Re-check `instance.id` via IMDSv2, ensure Policy is in **Root Compartment**, wait 30s, re-run `oci-ma-agent --check-oci`. |
| `connected_agents: 0` on Hub | `AGENT_TOKEN` mismatch, wrong `HUB_WS_URL`, or reverse proxy missing `Upgrade`/`Connection` WebSocket headers on `/api/agent/ws`. | Compare `AGENT_TOKEN` in `hub.env` and `agent.env`; inspect `journalctl -u oci-monitor-anything-agent -n 40`; verify Nginx `/api/agent/ws` matches `deploy/nginx/oci-monitor-anything.conf.example`. |
| Locked out of Web UI after enabling 2FA | Lost authenticator device or clock skew. | Reset 2FA locally via `sudo oci-ma-hub --reset-2fa` (or `docker exec oci-monitor-anything-hub oci-ma-hub --reset-2fa`). |
| Login succeeds (`200 OK`) but redirects back to Login screen | `COOKIE_SECURE=1` while accessing over plain `http://` (non-HTTPS). | Set `COOKIE_SECURE=0` in `/etc/oci-monitor-anything/hub.env` for plain HTTP testing, or serve behind HTTPS. |
| Browser SSE `LIVE` badge stays disconnected | Reverse proxy buffering `/api/stream`. | Add `proxy_buffering off; proxy_cache off;` (Nginx) or `flush_interval -1` (Caddy). |
| Custom app systemd unit not visible | Unit name not in default infrastructure auto-discovery list. | Add `WATCH_SERVICES="myapp.service:My App,worker.service:Worker:ro"` to `/etc/oci-monitor-anything/agent.env` and restart the agent. |
| Telegram Mini App shows `403` | `TG_CHAT_ID` does not match the Telegram user opening the Mini App, or `PORTAL_URL` is not HTTPS. | Set `TG_CHAT_ID` to the owner's numeric ID (`@userinfobot`) and ensure `PORTAL_URL=https://...`. |

---

### 1.7 Safety Guardrails for AI Agents

- **NEVER** modify, commit, or print secret values (`PANEL_PASSWORD`, `AGENT_TOKEN`, `TG_BOT_TOKEN`, private keys) into logs or git files.
- **NEVER** touch unrelated production services (Nginx vhosts of other apps, databases, VPN panels, etc.) when installing `OCI-MonitorAnything`.
- **NEVER** overwrite an existing `/etc/oci-monitor-anything/hub.env` or `agent.env` during upgrades — back up SQLite before binary replacement.
- **NEVER** run `oci-ma-agent` without verifying OCI IAM permissions first if the user requested read-only mode (`AUTO_SETUP_BUDGET=0`).

---

## Part 2 — Developer & Contributor Playbook

### 2.1 Repository Structure

```text
backend/
  cmd/hub/main.go               # Hub binary: HTTP API, SSE, Agent WS, Telegram Bot, --demo, go:embed UI
  cmd/agent/main.go             # Agent binary: telemetry streamer, RPC executor, --check-oci, --setup-budget
  internal/
    config/config.go            # All Hub env parsing (HUB_BIND, APP_LANG, TIMEZONE, etc.)
    protocol/types.go           # Shared Hub <-> Agent WebSocket & API JSON structs
    oci/finops.go               # 100% Native Go OCI SDK (Usage, Budgets, Monitoring, Compute, Limits, Identity)
    telemetry/collector.go      # Linux /proc, ss, systemd auto-discovery, IMDSv2 metadata
    telemetry/docker.go         # Pure Go stdlib /var/run/docker.sock container stats, logs & restart
    store/store.go              # SQLite WAL store (nodes, metrics, finops, probes, alerts, audit, settings)
    prober/prober.go            # SSRF-guarded synthetic HTTPS TTFB + TLS certificate expiry prober
    alert/engine.go             # Bilingual automated alert evaluator (host, systemd, docker, finops, probes)
    telegram/                   # Bot API client, bilingual HTML views, 1080x840 Go PNG chart renderer
    auth/                       # SHA-256 sessions, trusted-proxy IP, RFC 6238 TOTP 2FA & Telegram Mini App HMAC
    demo/demo.go                # Immutable rolling --demo simulator (1..3 anonymized OCI nodes + containers)
    webui/embed.go              # //go:embed all:dist single-binary React SPA mount
frontend/
  src/
    App.tsx                     # Adaptive 1-to-N NOC shell with React.lazy splitting, EN/ID & Privacy Mode
    lib/i18n.ts                 # React I18nProvider, useI18n(), L(en, id), shortCity()
    lib/privacy.tsx             # Global Privacy Mode context (masks IPs, OCIDs, URLs, emails, tokens)
    lib/api.ts                  # Typed REST client
    components/                 # PulseView, AppsEdgeView, NetworkMeshView, ComputeView, ServicesView,
                                # StorageView, FinOpsView (Auto-Fill IAM + Edit Budget + Schedule),
                                # RunbooksView, SecurityAuditView, AddNodeModal, CommandPalette
deploy/                         # Generic systemd units, Nginx & Caddy examples
docker-compose.yml              # All-in-One GHCR Docker Compose (Hub + Agent + Demo)
docker-compose.agent.yml        # Secondary OCI node Agent Compose (GHCR)
scripts/install.sh              # Universal installer, upgrader & uninstaller (all-in-one, hub, agent, --upgrade, --uninstall)
```

### 2.2 Build & Test Commands

```bash
# 1. Build frontend + embed into Go + compile both binaries
make all

# 2. Static checks (Go vet + tests + TypeScript strict check)
make test

# 3. Run standalone demo locally without an OCI account
HUB_BIND=127.0.0.1:9105 COOKIE_SECURE=0 ./bin/oci-ma-hub --demo --demo-nodes 2
# Open http://127.0.0.1:9105 (login: admin / demo)
```

### 2.3 Engineering Invariants

1. **1-to-N Adaptive UI:** Every view, Telegram keyboard, and PNG chart must work cleanly with **1 node** (hide fleet-compare tabs, show Edge RTT instead of peer RTT) and scale dynamically to **2..N nodes**.
2. **Bilingual (`EN` default + `ID`):** Wrap all UI strings in `L(en, id)` (`useI18n()` on frontend, `telegram.L()` on backend).
3. **Single Binary Distribution:** `backend/internal/webui/dist` must be populated from `frontend/dist` before `go build ./cmd/hub`, while keeping `backend/internal/webui/dist/.gitkeep` tracked in Git (compiled `dist/*` files stay gitignored).
4. **Zero Personal Data in Git:** Never hardcode real domains, IPs, OCIDs, bot usernames, emails, or personal app names in source code or docs.
