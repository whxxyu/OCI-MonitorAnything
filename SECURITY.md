# Security Policy

## Architecture Security Model

`OCI-MonitorAnything` is designed for single-owner production Oracle Cloud deployments:

- **Zero OCI API Keys on Disk:** Authenticates to Oracle Cloud Infrastructure using OCI Instance Principal (`IMDSv2` at `169.254.169.254`), eliminating `~/.oci/config` and static private `.pem` keys.
- **Optional Two-Factor Authentication (TOTP 2FA):** Supports RFC 6238 6-digit authenticator codes (Google Authenticator, Authy, Bitwarden, Apple Passwords) with QR codes generated locally in the browser (never sent to external QR APIs) and local CLI recovery (`oci-ma-hub --reset-2fa`).
- **Session & Brute-Force Hardening:** Web dashboard sessions use `HttpOnly`, `SameSite=Lax`, and `Secure` (by default) cookies with **SHA-256 hashed session tokens** stored in SQLite. Per-IP login rate limiting ignores spoofed `X-Forwarded-For` / `CF-Connecting-IP` headers from untrusted public peers.
- **SSRF Protection on Synthetic Probes:** HTTP endpoint probes block loopback, RFC 1918 private networks, CGNAT, and cloud metadata endpoints (`169.254.169.254`) at validation, DNS resolution, dial, and redirect time (`PROBER_ALLOW_PRIVATE=0` by default).
- **Zero-Trust Telegram Mini App Auth:** Validates `window.Telegram.WebApp.initData` server-side using HMAC-SHA256 (`WebAppData` key), enforces timestamp freshness (`auth_date`), and restricts access strictly to the configured `TG_CHAT_ID`.
- **Authenticated Agent Tunnel:** Agents connect to `/api/agent/ws` using constant-time bearer token validation (`AGENT_TOKEN`).
- **Browser Hardening & Privacy Mode:** Enforces strict `Content-Security-Policy`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, and `Permissions-Policy`. Includes a 1-click **Privacy Mode** toggle to mask IPs, OCIDs, URLs, emails, and tokens during screen sharing or screenshots.
- **Read-Only Defaults for Sensitive Daemons & Docker:** Critical systemd units (`sshd.service`, Hub, Agent, `:ro` custom units) and self-containers (`oci-monitor-anything-*`) cannot be restarted remotely. Docker Compose mounts `/var/run/docker.sock` as `:ro` by default for read-only container telemetry and log inspection.

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.
Instead, use GitHub's **Private Vulnerability Reporting** feature on the repository (`Security` → `Advisories` → `Report a vulnerability`), or contact the maintainer directly.

Please include:
- A clear description of the issue and affected component (`hub`, `agent`, `telegram`, or `frontend`).
- Minimal reproduction steps or proof-of-concept.
- Potential impact assessment.

We aim to acknowledge reports within 48 hours and ship fixes promptly.
