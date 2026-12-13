# Changelog

All notable changes to **OCI-MonitorAnything** are documented in this file.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/).

## [1.0.0] - 2026-12-13

### Added
- **Universal 1-to-N Architecture:** Single-instance All-in-One mode and multi-region / multi-tenancy Fleet mode (`2..N` OCI servers) backed by a unified WebSocket RPC control plane.
- **100% Native Go OCI FinOps (`oci-go-sdk/v65`):** Instance Principal (`IMDSv2`) authentication with zero API keys, zero Python, and zero OCI CLI dependencies.
  - 30-day OCI Usage API billing history & month-to-date spend tracking.
  - Automatic **Free Tier (`2 OCPU / 12 GB` · `1,500 OCPU-h / 9,000 GB-h`) vs PAYG (`4 OCPU / 24 GB` · `3,000 OCPU-h / 18,000 GB-h`)** detection via OCI Limits API with per-server manual override.
  - Always Free capacity quotas (OCPU, RAM, Boot/Block Storage, 10 TB Egress MTD).
  - Official 7-day `p95` CPU/RAM Idle Reclaim Guardrail (`20%` OCI threshold).
  - **Idempotent Auto-Budget (`$0.01`) + Manual Edit:** Auto-detects OCI Console owner email via IAM and manages `oci-monitor-anything-free-guard` + email alert rule from Web UI, Telegram (`/budget`), and CLI (`--setup-budget`).
  - **CLI Preflight:** `oci-ma-agent --check-oci` validates IMDSv2, Instance Principal, Usage, Monitoring, Budgets, IAM Email, and Account Tier in 8 structured checks.
- **Single-Binary Distribution (`//go:embed`):** React + TypeScript NOC dashboard embedded directly inside `oci-ma-hub` (`~10 MB`) alongside the static `oci-ma-agent` (`~9 MB`).
- **Bilingual Web Dashboard (`EN` default + `ID`):**
  - Adaptive 1-node & multi-node layouts across Overview, Endpoints & SSL, Network Mesh, Compute, Services & Live `journalctl` Logs, Storage & Disk Breakdown, FinOps, Runbooks, and Security & Audit Trail.
  - **Plug-and-Play Onboarding:** Auto-Fill OCI IAM Policy card (pre-filled with real `instance.id` from IMDSv2 + 1-click Copy), `+ Add Server` 1-line command modal, and Web UI Daily Telegram Report scheduler.
- **Interactive Telegram Control Plane & Zero-Trust Mini App:**
  - Instant zero-delay inline navigation across 13 commands, native HTML tables, collapsible sections, and 1-tap `Copy IP`.
  - Native Go **1080×840 PNG visual telemetry & FinOps digest** renderer.
  - Automated **Daily Free-Tier Report** (`$0/mo` verification).
  - Cryptographic HMAC-SHA256 Telegram Mini App auto-login strictly bound to `TG_CHAT_ID`.
- **Standalone `--demo` Mode:** Try 1..3 simulated anonymized OCI nodes locally (`oci-ma-hub --demo`) with zero Oracle Cloud account required.
- **Universal Installer, Docker, CI/CD & `AGENTS.md`:**
  - `scripts/install.sh` supporting `--mode all-in-one | hub | agent`, `--upgrade` (SQLite WAL backup + SHA256 verify), and 3 network exposure modes (`proxy`, `caddy`, `local`).
  - Pre-built multi-arch Docker image (`ghcr.io/whxxyu/oci-monitor-anything:latest`, `linux/arm64` & `linux/amd64`), `docker-compose.yml` (All-in-One Hub + Agent), `docker-compose.agent.yml` (secondary nodes), and GitHub Actions CI/Release pipelines.
  - Dedicated `AGENTS.md` playbook for AI coding and infrastructure agents.
