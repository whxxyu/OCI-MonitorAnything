# Changelog

All notable changes to **OCI-MonitorAnything** are documented in this file.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/).

## [1.1.0] - 2026-12-15

### Added
- **Live Interactive Network Topology & Redesigned Links List:**
  - Pure-network interactive SVG topology map (Hub, peer instances, Cloudflare Edge, and OCI Regional API) with live RX/TX, TCP sessions, public port counts, RTT pills, and node inspector bar.
  - Lightweight 2-layer CSS traffic flow animation (`stroke-dashoffset` on an isolated wire-only SVG layer with `IntersectionObserver` + `visibilitychange` auto-pause and zero SMIL overhead).
  - Adaptive multi-scale layouts: dedicated symmetric **Dual-Region Hero Backbone** for 2-instance fleets, symmetric Y-branching for 3 instances, and a zero-crossing **Left-Trunk Tree Bus** on mobile for 4–10+ instances.
  - Redesigned **Links List** with a single origin Hub banner and compact per-peer RTT/throughput rows.
- **Centralized Settings Hub & Self-Service Operations:**
  - Dedicated **Settings** module for panel branding, language (`EN`/`ID`), timezone, daily Telegram digest schedule, PBKDF2-SHA256 panel password override (with CLI `--reset-password` recovery), customizable RAM/Disk/TLS alert rules, hot SQLite database backup download (`.db`), JSON configuration export/import, and sanitized diagnostic bundle generator.
  - Guided **Onboarding Checklist** banner on Overview for quick first-run setup (OCI IAM, Telegram/Webhooks, Endpoints, 2FA, Web Push).
  - Non-intrusive **GitHub Release & Patch Update Checker** with 1-click upgrade command dialog — detects both newer semver releases and same-version commit patches (`ahead`-only via GitHub Compare API, zero false positives for local/dev builds) with direct patch diff links.
- **Installable PWA & Pure-Go VAPID Web Push:**
  - Offline-ready Progressive Web App (`manifest.webmanifest`, upgraded service worker, adaptive SVG favicon/badge, dynamic alert count in document title).
  - Native pure-Go RFC 8291 (`aes128gcm`) VAPID Web Push notifications with unique per-alert push tags and click-to-open deep links (`/?tab=security`), delivered with zero external dependencies.
- **Multi-Channel Alert Webhooks:**
  - Native integrations for **Discord**, **Slack**, **ntfy**, and **Generic JSON** webhooks with SSRF protection (blocking private/loopback/metadata targets), per-channel test button, and automatic incident/recovery delivery alongside Telegram & Web Push.
- **Incident Timeline, 30-Day MTTR & Maintenance Silence Windows:**
  - Dedicated incident timeline with 30-day Mean Time To Recovery (MTTR) metrics and per-alert acknowledge/resolve history.
  - Timed **Maintenance Silence Windows** (global or per-server, 5m–7d) that suppress outbound Telegram, Webhook, and Web Push noise during planned server work while still recording audit history.
- **Calm SSH Login Watchdog & Lightweight GeoIP:**
  - Real-time authenticated SSH login notices (`info` severity) with city/country/ASN GeoIP enrichment (`ip-api` cached + bounded in-memory LRU) that keep Overview hero status and MTTR metrics calm while still alerting Telegram, Webhooks, and Web Push.
  - Strict post-auth `sshd` process parsing (`user@pts/N`, `user@notty`, `user@internal-sftp`) and Ubuntu 24.04 `procps-ng 4` blank-TTY `w -h` support so unauthenticated port-22 brute-force probes never trigger false alerts.
  - 10-minute per-`(node, user, ip)` anti-burst cooldown, direct ack-to-resolve (`Mark Safe` / `✓ Tandai Aman`) synced live via SSE across devices, quiet logout card updates in Telegram, and Privacy Mode IP masking in alert details.
- **Real-Time Custom Systemd & Docker Auto-Discovery:**
  - Agents dynamically discover newly installed or removed custom `/etc/systemd/system/*.service` units in real time and clear the last removed Docker container cleanly (`ContainersSynced`), auto-resolving stale `docker_down:*` alerts.
- **Upgraded Notification Center, Semantic Toasts, Log Viewer Pro & HD Share Card:**
  - Filterable topbar **Notification Center** (`Active` / `All`) with bulk `Mark all read`, deep-link navigation, calm sky-blue styling for SSH info notices, and semantic auto-dismissing floating toasts with progress bar.
  - Auto-reconnecting deleted server detection with inline stop/uninstall commands (`Stop` / `Uninstall` / `Docker`) inside both the online Delete Server modal and an automatic dismissible reconnect banner.
  - Upgraded **Services & Logs** viewer with live search, severity filtering, line wrap toggle, line numbers, 1-click copy, and `.log` download.
  - Client-side **HD PNG Share Card** (`1200×630`) generator with Privacy Mode support for sharing clean fleet snapshots.
- **Multi-Instance Scaling (`1..10+` Servers) & Expanded Demo Mode:**
  - Fleet comparison charts in **Compute** and **Storage** now plot up to 12 servers simultaneously with a 10-color palette.
  - `--demo-nodes` expanded from `1..3` to `1..10` global OCI regions (live demo at `ocima-demo.whxxyu.pl` running 5 simulated servers).

### Changed & Improved
- **Mobile 60/120fps Performance Optimization:** Removed all SVG SMIL `<animateMotion>`, SVG `<pattern>`/`<radialGradient>` raster passes, `animate-pulse`, and mobile `backdrop-filter` readbacks; added single-SVG viewport mounting, `React.memo` on charts/views, `contain: layout paint style`, and automatic SSE pause while background tabs are hidden.
- **Multi-Instance Mobile & Desktop Polish:** Hardened horizontal scroll containers (`min-w-0 max-w-full`) across Network, Security, Compute, Storage, and Endpoints so 5–10+ server fleets never widen mobile viewports or hide the bottom navigation dock; added `max-h-[90vh] overflow-y-auto` and backdrop-click dismissal across modals.
- **Zero-Bloat Guarantee Preserved:** Shipped all `v1.1.0` features with **0 new Go dependencies** and **0 new npm packages**.

### Fixed
- Atomic in-memory cleanup (`ForgetNode` + `peerHistory`/`interconnect.Peers` pruning) when deleting a server via `DELETE /api/nodes/{id}` so removed servers never linger as ghost peers or leave stale alert state.
- Atomic transactional `DeleteProbe` cleanup so removing a monitored endpoint immediately clears associated alerts and updates all connected clients via SSE.
- `journal-vacuum` now runs `journalctl --rotate` before `--vacuum-size=200M` and strips local machine-IDs from output summaries.
- Fixed negative simulated disk usage and memory drop on demo nodes 4–10 (`BuildLiveSample` now derives live samples directly from each node's spec).
- Fixed W3C SVG degenerate horizontal/vertical `<linearGradient>` rendering by enforcing `gradientUnits="userSpaceOnUse"`.
- Auto-resolve stale `active` and `acknowledged` `ssh_login:*` SQLite rows on Hub restart baseline frame.

## [1.0.0] - 2026-12-14

### Added
- **Universal 1-to-N Architecture:** Single-instance All-in-One mode and multi-region / multi-tenancy Fleet mode (`2..N` OCI servers) backed by a unified WebSocket RPC control plane with automatic WebSocket Ping/Pong RTT fallback for firewalled or tunneled agents.
- **100% Native Go OCI FinOps (`oci-go-sdk/v65`):** Instance Principal (`IMDSv2`) authentication with zero API keys, zero Python, and zero OCI CLI dependencies.
  - 30-day OCI Usage API billing history & month-to-date spend tracking.
  - Automatic **Free Tier (`2 OCPU / 12 GB` · `1,500 OCPU-h / 9,000 GB-h`) vs PAYG (`4 OCPU / 24 GB` · `3,000 OCPU-h / 18,000 GB-h`)** detection via OCI Limits API with per-server manual override.
  - Exact monthly A1 compute-hour projection (`used + running capacity × remaining hours`), Always Free quotas (OCPU, RAM, Boot/Block Storage, 10 TB Egress MTD), and official 7-day `p95` CPU/RAM Idle Reclaim Guardrail (`20%` OCI threshold).
  - **Idempotent Auto-Budget (`$0.01`) + Manual Edit:** Auto-detects OCI Console owner email via IAM and manages `oci-monitor-anything-free-guard` + email alert rule from Web UI, Telegram (`/budget`), and CLI (`--setup-budget`).
  - **CLI Preflight:** `oci-ma-agent --check-oci` validates IMDSv2, Instance Principal, Usage, Monitoring, Budgets, IAM Email, and Account Tier in 8 structured checks.
- **Systemd & Optional Docker Container Monitoring:**
  - Auto-discovers Linux systemd units + live `journalctl` logs + safe restart controls.
  - Auto-detects Docker containers via `/var/run/docker.sock` (pure Go stdlib HTTP, zero external dependencies) with per-container CPU% & RAM stats, live `docker logs` streaming/filtering, container restart controls, and crash-loop/unhealthy Telegram alerts.
- **Security & Privacy Controls:**
  - Optional **TOTP 2FA** (RFC 6238) with local browser QR code generation and emergency CLI recovery (`oci-ma-hub --reset-2fa`).
  - 1-click **Privacy Mode** (`Eye` toggle in the topbar) that masks public IPs, OCIDs, endpoint domains/URLs, budget emails, audit/SSH IPs, and install tokens for safe screenshots.
  - SHA-256 hashed session tokens at rest, trusted-proxy IP check for login rate limiting, SSRF guard on HTTP endpoint probes (blocking private/loopback/OCI metadata `169.254.169.254` targets), and Strict Content-Security-Policy headers.
- **Server & Agent Lifecycle Management:**
  - Stable Docker agent node identity across container recreates (`NODE_ID` -> `/host/etc/hostname` -> OCI IMDSv2 `displayName`).
  - One-click server removal (`DELETE /api/nodes/{id}` + Web UI controls in Overview & Server Controls) and live Hub/Agent version & build commit display in the footer.
- **Single-Binary Distribution & Optimized Frontend (`//go:embed`):**
  - Bilingual (`EN` default + `ID`) React + TypeScript NOC dashboard with `React.lazy` code-splitting embedded inside `oci-ma-hub` (`~10 MB`) alongside the static `oci-ma-agent` (`~9 MB`).
- **Interactive Telegram Control Plane & Zero-Trust Mini App:**
  - Instant inline navigation across 13 commands, native HTML tables, Go-rendered `1080×840` PNG visual digests, automated Daily Free-Tier Reports, and HMAC-SHA256 Mini App auto-login strictly bound to `TG_CHAT_ID`.
- **Immutable Rolling `--demo` Sandbox:** Public live demo (`https://ocima-demo.whxxyu.pl`) and local `--demo` mode (`1..3` simulated OCI nodes + Docker containers) with read-only simulated actions, zero visitor IP logging, and continuous rolling time-series charts.
- **Universal Installer, Docker, CI/CD & `AGENTS.md`:**
  - `scripts/install.sh` supporting `--mode all-in-one | hub | agent`, `--upgrade` (SQLite backup + SHA256 verify), `--uninstall` (`--keep-data`), and 3 network modes (`proxy`, `caddy`, `local`).
  - Pre-built multi-arch Docker image (`ghcr.io/whxxyu/oci-monitor-anything:latest`, `linux/arm64` & `linux/amd64`), `docker-compose.yml`, `docker-compose.agent.yml`, and GitHub Actions CI/Release workflows.
