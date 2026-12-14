# Changelog

All notable changes to **OCI-MonitorAnything** are documented in this file.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/).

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
