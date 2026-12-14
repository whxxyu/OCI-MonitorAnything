# Architecture Deep Dive

`OCI-MonitorAnything` is engineered to deliver enterprise-grade NOC observability and Oracle Cloud FinOps in **< 25 MB RAM** total, without heavy time-series databases or external runtime dependencies.

---

## 1. Two-Binary Topology

| Binary | Size | CGO | Responsibilities |
|---|---:|---|---|
| **`oci-ma-hub`** | ~10 MB | Yes (`mattn/go-sqlite3`) | Embedded React SPA (`//go:embed`), HTTP REST API, SSE live broadcaster, Agent WebSocket server, SQLite WAL time-series & state store, SSRF-guarded HTTPS/TLS prober, Alert Engine, Telegram Bot + 1080×840 PNG chart renderer, immutable `--demo` simulator. |
| **`oci-ma-agent`** | ~9 MB | No (static Go binary) | Linux `/proc` & `syscall.Statfs` collector, systemd auto-discovery & `WATCH_SERVICES`, `journalctl` log reader, optional Docker container telemetry/logs/restart via `/var/run/docker.sock`, `ss`/`who`/`fail2ban` security inspector, OCI IMDSv2 metadata + 100% Native Go OCI FinOps SDK (`oci-go-sdk/v65`), reverse-tunnel WebSocket RPC executor. |

Both binaries can run on the **same VM** (1-instance All-in-One via `ws://127.0.0.1:9105/api/agent/ws`) or span **multiple regions and separate OCI tenancies** (remote agents dial outbound over `wss://<hub-domain>/api/agent/ws` — no inbound firewall ports needed on secondary agents!).

---

## 2. Data & Control Plane Flows

### Telemetry & Streaming
1. Every **3 seconds**, each connected agent collects host metrics (`/proc/stat`, `/proc/meminfo`, `/proc/net/dev`, `/proc/diskstats`, `/proc/loadavg`, top processes) and pushes a compact JSON frame over its persistent WebSocket connection.
2. Systemd services (`systemctl show`) and Docker containers (`/var/run/docker.sock`, when present) refresh every **9 seconds**; Security (`who`, `ss -tulnp`, `fail2ban-client`, 24h failed SSH) refreshes every **30 seconds** to keep agent CPU < 0.3%.
3. Inter-region RTT probes direct TCP (`:443` / `:22`) every **30 seconds**, automatically falling back to live **WebSocket Ping/Pong RTT** over the agent tunnel when ports are firewalled or behind a tunnel.
4. The Hub persists samples into SQLite (WAL mode) with automatic retention rollups (`15m` / `1h` / `6h` / `24h` / `7d` / `30d`) and fans out a consolidated `OverviewPayload` every 5 seconds to connected browsers over Server-Sent Events (`/api/stream`).

### Bidirectional Agent RPC
When an operator requests logs (`journalctl` or `docker logs`), directory disk breakdown (`du`), service/container restart, `nginx -t && reload`, `journalctl --vacuum-size=200M`, FinOps refresh, or Budget update:
1. The Hub validates session auth (or whitelisted Telegram owner ID).
2. The Hub dispatches a correlated `rpc_req` frame over the target agent's live WebSocket and awaits `rpc_res` with a bounded timeout.
3. Every mutating action is written to the SQLite `audit_log` table with actor, action, target, IP, and result.

---

## 3. Native Go OCI FinOps Engine

`backend/internal/oci/finops.go` calls Oracle Cloud Infrastructure APIs directly from Go using `auth.InstancePrincipalConfigurationProvider()`:

1. **IMDSv2 (`169.254.169.254/opc/v2/instance/`):** Auto-discovers `canonicalRegionName`, `id` (instance OCID), `compartmentId`, `tenantId`, and `shape`.
2. **Usage API (`RequestSummarizedUsages`):**
   - `DAILY` / `COST` over last 30 days → MTD spend, yesterday's spend, billing currency, 30-day bar series.
   - `MONTHLY` / `USAGE` → Ampere A1 `OCPU-h` & `GB-h` exact projections (`used + running capacity × remaining hours`) scaled by detected account tier (**Free Tier**: `1,500 OCPU-h` / `9,000 GB-h`; **PAYG**: `3,000 OCPU-h` / `18,000 GB-h`).
3. **Compute, Limits & Blockstorage APIs:** Detects **Free Tier (`2 OCPU / 12 GB`) vs PAYG (`4 OCPU / 24 GB`)** via OCI Limits API (`standard-a1-core-count`) with fallback to A1 capacity/region heuristics and per-server manual override; sums running A1 OCPU/RAM and attached Boot/Block Volume gigabytes against Always Free quotas.
4. **Monitoring API (`SummarizeMetricsData`):**
   - `oci_vcn`: `VnicToNetworkBytes[1h].sum()` month-to-date against the 10 TB egress quota.
   - `oci_computeagent`: `CpuUtilization[1h].percentile(0.95)` & `MemoryUtilization[1h].percentile(0.95)` over 7 days against Oracle's 20% idle reclaim threshold.
5. **Budgets & Identity APIs:**
   - Lists active budgets & alert rules.
   - When `AUTO_SETUP_BUDGET=1` and no active budget exists, discovers the tenancy owner's email via `IdentityClient.ListUsers` (unless `BUDGET_EMAIL` is set) and idempotently creates `oci-monitor-anything-free-guard` (`0.01`) + `oci-monitor-anything-spend-alert` (`ACTUAL >= 0.01`).

---

## 4. Security Boundaries

- **Authentication:** Constant-time token verification on `/api/agent/ws`; constant-time credential check + optional **RFC 6238 TOTP 2FA** + trusted-proxy IP rate limiting on `/api/auth/login`; `HttpOnly` + `SameSite=Lax` + `Secure` cookies backed by **SHA-256 hashed session tokens** in SQLite.
- **SSRF Protection:** Synthetic HTTP probes validate URLs and resolved IPs at dial & redirect time, blocking loopback, private RFC 1918, CGNAT, and OCI IMDS (`169.254.169.254`) targets by default (`PROBER_ALLOW_PRIVATE=0`).
- **Zero-Trust Telegram Mini App:** Server verifies `HMAC-SHA256(key=HMAC-SHA256("WebAppData", TG_BOT_TOKEN), data_check_string)` per Telegram's official WebApp specification, validates `auth_date` anti-replay freshness, and enforces `user.id == TG_CHAT_ID`.
- **Service & Container Protection:** Agents only allow `restart`/`reload` on systemd units explicitly marked `can_control: true` and block remote actions on critical units (`sshd`, Hub, Agent, `:ro` custom units) and self-containers (`oci-monitor-anything-*`).
