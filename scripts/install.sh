#!/usr/bin/env bash
set -euo pipefail

# ==============================================================================
# OCI-MonitorAnything Universal Installer & Upgrader
# Supports: 1-Instance (all-in-one), Multi-Instance (hub / agent), and --upgrade
# Repository: https://github.com/whxxyu/OCI-MonitorAnything
# ==============================================================================

REPO="whxxyu/OCI-MonitorAnything"
INSTALL_BIN="/usr/local/bin"
ETC_DIR="/etc/oci-monitor-anything"
DATA_DIR="/var/lib/oci-monitor-anything"
SYSTEMD_DIR="/etc/systemd/system"

MODE="all-in-one"
UPGRADE=0
UNINSTALL=0
KEEP_DATA=0
FROM_SOURCE=0
NON_INTERACTIVE=0
VERSION="latest"
NETWORK_MODE=""
DOMAIN=""
APP_LANG="en"
TIMEZONE=""
PANEL_USER="admin"
PANEL_PASSWORD=""
AGENT_TOKEN=""
HUB_WS_URL=""
NODE_ID=""
HUB_LISTEN="127.0.0.1:9105"
AUTO_SETUP_BUDGET="1"
BUDGET_AMOUNT="0.01"
BUDGET_EMAIL=""
TG_BOT_TOKEN=""
TG_CHAT_ID=""
TG_BOT_USERNAME=""

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; CYAN='\033[0;36m'; BOLD='\033[1m'; NC='\033[0m'

log()  { echo -e "${CYAN}[oci-ma]${NC} $*"; }
ok()   { echo -e "${GREEN}[  OK  ]${NC} $*"; }
warn() { echo -e "${YELLOW}[ WARN ]${NC} $*"; }
err()  { echo -e "${RED}[ FAIL ]${NC} $*" >&2; exit 1; }

usage() {
  cat <<'EOF'
OCI-MonitorAnything Installer

Usage:
  install.sh [OPTIONS]

Modes:
  --mode all-in-one       Install Hub + Agent on one OCI instance (default)
  --mode hub              Install Control Plane Hub only
  --mode agent            Install lightweight Telemetry/FinOps Agent only
  --upgrade               Upgrade existing binaries safely (backs up SQLite DB)
  --uninstall             Remove services, binaries, config & data cleanly (add --keep-data to keep DB/env)

Options:
  --domain <fqdn>         Public domain for dashboard (e.g. monitor.example.com)
  --network <mode>        proxy | caddy | local (default: proxy if --domain set, else local)
  --lang <en|id>          Default Web UI, Bot & Chart language (default: en)
  --tz <IANA-TZ>          Timezone for daily reports & charts (default: system TZ or UTC)
  --user <username>       Dashboard admin username (default: admin)
  --password <pass>       Dashboard password (auto-generated if omitted)
  --token <secret>        Shared AGENT_TOKEN (auto-generated on Hub; required for --mode agent)
  --hub-ws <url>          Hub WebSocket URL for --mode agent (e.g. wss://monitor.example.com/api/agent/ws)
  --node-id <name>        Server ID shown in dashboard (default: hostname)
  --budget-amount <num>   OCI Auto-Budget guard limit (default: 0.01)
  --budget-email <email>  OCI Budget alert email (default: auto-detected from OCI IAM)
  --no-auto-budget        Disable automatic $0.01 OCI budget guard setup
  --tg-token <token>      Optional Telegram Bot token from @BotFather
  --tg-chat-id <id>       Optional Telegram owner numeric chat/user ID
  --tg-bot-user <name>    Optional Telegram bot username (without @)
  --version <tag>         Release version tag (default: latest)
  --from-source           Build binaries from local source checkout instead of downloading release
  -y, --yes               Non-interactive mode (no prompts)
  -h, --help              Show this help message
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --mode) MODE="${2:?}"; shift 2 ;;
    --upgrade) UPGRADE=1; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --keep-data) KEEP_DATA=1; shift ;;
    --from-source) FROM_SOURCE=1; shift ;;
    -y|--yes) NON_INTERACTIVE=1; shift ;;
    --version) VERSION="${2:?}"; shift 2 ;;
    --domain) DOMAIN="${2:?}"; shift 2 ;;
    --network) NETWORK_MODE="${2:?}"; shift 2 ;;
    --lang) APP_LANG="${2:?}"; shift 2 ;;
    --tz) TIMEZONE="${2:?}"; shift 2 ;;
    --user) PANEL_USER="${2:?}"; shift 2 ;;
    --password) PANEL_PASSWORD="${2:?}"; shift 2 ;;
    --token) AGENT_TOKEN="${2:?}"; shift 2 ;;
    --hub-ws) HUB_WS_URL="${2:?}"; shift 2 ;;
    --node-id) NODE_ID="${2:?}"; shift 2 ;;
    --listen) HUB_LISTEN="${2:?}"; shift 2 ;;
    --budget-amount) BUDGET_AMOUNT="${2:?}"; shift 2 ;;
    --budget-email) BUDGET_EMAIL="${2:?}"; shift 2 ;;
    --no-auto-budget) AUTO_SETUP_BUDGET="0"; shift ;;
    --tg-token) TG_BOT_TOKEN="${2:?}"; shift 2 ;;
    --tg-chat-id) TG_CHAT_ID="${2:?}"; shift 2 ;;
    --tg-bot-user) TG_BOT_USERNAME="${2:?}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) err "Unknown argument: $1 (use --help)" ;;
  esac
done

[[ "$(id -u)" -eq 0 ]] || err "Please run as root (e.g. sudo bash install.sh ...)"
[[ "$(uname -s)" == "Linux" ]] || err "Linux is required (detected: $(uname -s))"

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  aarch64|arm64) ARCH="arm64" ;;
  x86_64|amd64)  ARCH="amd64" ;;
  *) err "Unsupported architecture: $ARCH_RAW (supported: arm64, amd64)" ;;
esac

case "$MODE" in
  all-in-one|hub|agent) ;;
  *) err "Invalid --mode '$MODE'. Use: all-in-one, hub, or agent." ;;
esac

rand_hex() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex "$1"
  else
    head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'
  fi
}

detect_timezone() {
  if [[ -n "$TIMEZONE" ]]; then echo "$TIMEZONE"; return; fi
  if command -v timedatectl >/dev/null 2>&1; then
    local tz
    tz="$(timedatectl show -p Timezone --value 2>/dev/null || true)"
    if [[ -n "$tz" ]]; then echo "$tz"; return; fi
  fi
  if [[ -f /etc/timezone ]]; then
    tr -d ' \r\n' < /etc/timezone && return
  fi
  echo "UTC"
}

resolve_release_tag() {
  if [[ "$VERSION" != "latest" ]]; then
    echo "$VERSION"
    return
  fi
  local tag
  tag="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1 || true)"
  echo "$tag"
}

download_binary() {
  local bin_name="$1"
  local tag="$2"
  local tmpdir="$3"
  local archive="${bin_name}_linux_${ARCH}.tar.gz"
  local base_url="https://github.com/${REPO}/releases/download/${tag}"

  log "Downloading ${archive} (${tag})..."
  curl -fsSL "${base_url}/${archive}" -o "${tmpdir}/${archive}"
  curl -fsSL "${base_url}/checksums.txt" -o "${tmpdir}/checksums.txt"

  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$tmpdir" && grep "  ${archive}\$" checksums.txt | sha256sum -c - >/dev/null) \
      || err "SHA256 checksum verification failed for ${archive}!"
    ok "SHA256 verified for ${archive}"
  else
    warn "sha256sum not available; skipping checksum check"
  fi

  tar -xzf "${tmpdir}/${archive}" -C "$tmpdir"
  [[ -f "${tmpdir}/${bin_name}" ]] || err "Binary ${bin_name} missing inside ${archive}"
  install -m 0755 "${tmpdir}/${bin_name}" "${INSTALL_BIN}/${bin_name}.new"
  mv -f "${INSTALL_BIN}/${bin_name}.new" "${INSTALL_BIN}/${bin_name}"
  ok "Installed ${INSTALL_BIN}/${bin_name}"
}

build_from_source() {
  local want_hub="$1"
  local want_agent="$2"
  local script_dir repo_root
  script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
  repo_root="$(cd "${script_dir}/.." && pwd)"
  [[ -f "${repo_root}/backend/go.mod" ]] || err "--from-source requires running inside the repository checkout"
  command -v go >/dev/null 2>&1 || err "Go toolchain not found in PATH"

  if [[ "$want_hub" -eq 1 ]]; then
    command -v npm >/dev/null 2>&1 || err "Node.js/npm required to embed frontend into Hub"
    log "Building React frontend..."
    (cd "${repo_root}/frontend" && npm ci --no-audit --no-fund && npm run build)
    rm -rf "${repo_root}/backend/internal/webui/dist/"*
    cp -r "${repo_root}/frontend/dist/"* "${repo_root}/backend/internal/webui/dist/"
    touch "${repo_root}/backend/internal/webui/dist/.gitkeep"
    log "Compiling oci-ma-hub (CGO SQLite + embedded UI)..."
    (cd "${repo_root}/backend" && CGO_ENABLED=1 go build -ldflags="-s -w -X main.version=source" -o "${INSTALL_BIN}/oci-ma-hub.new" ./cmd/hub)
    mv -f "${INSTALL_BIN}/oci-ma-hub.new" "${INSTALL_BIN}/oci-ma-hub"
    chmod 0755 "${INSTALL_BIN}/oci-ma-hub"
    ok "Built & installed ${INSTALL_BIN}/oci-ma-hub"
  fi

  if [[ "$want_agent" -eq 1 ]]; then
    log "Compiling oci-ma-agent (static Go binary)..."
    (cd "${repo_root}/backend" && CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=source" -o "${INSTALL_BIN}/oci-ma-agent.new" ./cmd/agent)
    mv -f "${INSTALL_BIN}/oci-ma-agent.new" "${INSTALL_BIN}/oci-ma-agent"
    chmod 0755 "${INSTALL_BIN}/oci-ma-agent"
    ok "Built & installed ${INSTALL_BIN}/oci-ma-agent"
  fi
}

install_binaries() {
  local want_hub="$1"
  local want_agent="$2"

  if [[ "$FROM_SOURCE" -eq 1 ]]; then
    build_from_source "$want_hub" "$want_agent"
    return
  fi

  local tag
  tag="$(resolve_release_tag)"
  if [[ -z "$tag" ]]; then
    warn "No GitHub Release found yet for ${REPO}; attempting local source build..."
    build_from_source "$want_hub" "$want_agent"
    return
  fi

  local tmpdir
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' RETURN

  [[ "$want_hub" -eq 1 ]] && download_binary "oci-ma-hub" "$tag" "$tmpdir"
  [[ "$want_agent" -eq 1 ]] && download_binary "oci-ma-agent" "$tag" "$tmpdir"
}

write_systemd_hub() {
  cat > "${SYSTEMD_DIR}/oci-monitor-anything-hub.service" <<EOF
[Unit]
Description=OCI-MonitorAnything Control Plane Hub
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
StateDirectory=oci-monitor-anything
WorkingDirectory=${DATA_DIR}
EnvironmentFile=${ETC_DIR}/hub.env
ExecStart=${INSTALL_BIN}/oci-ma-hub
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
}

write_systemd_agent() {
  cat > "${SYSTEMD_DIR}/oci-monitor-anything-agent.service" <<EOF
[Unit]
Description=OCI-MonitorAnything Fleet Telemetry & FinOps Agent
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
EnvironmentFile=${ETC_DIR}/agent.env
ExecStart=${INSTALL_BIN}/oci-ma-agent
Restart=always
RestartSec=4
LimitNOFILE=16384

[Install]
WantedBy=multi-user.target
EOF
}

setup_caddy_https() {
  local dom="$1"
  [[ -n "$dom" ]] || err "--network caddy requires --domain <fqdn>"
  if ! command -v caddy >/dev/null 2>&1; then
    log "Installing Caddy for automatic HTTPS..."
    apt-get update -qq && apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https curl >/dev/null
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
    apt-get update -qq && apt-get install -y -qq caddy >/dev/null
  fi
  cat > /etc/caddy/Caddyfile <<EOF
${dom} {
    reverse_proxy 127.0.0.1:9105 {
        flush_interval -1
    }
}
EOF
  systemctl enable --now caddy
  systemctl reload caddy || systemctl restart caddy
  ok "Caddy Auto-HTTPS configured for https://${dom}"
}

# ==============================================================================
# UNINSTALL FLOW
# ==============================================================================
if [[ "$UNINSTALL" -eq 1 ]]; then
  log "Uninstalling OCI-MonitorAnything..."
  for svc in oci-monitor-anything-hub oci-monitor-anything-agent; do
    if systemctl list-unit-files "${svc}.service" >/dev/null 2>&1 || [[ -f "${SYSTEMD_DIR}/${svc}.service" ]]; then
      systemctl disable --now "${svc}.service" >/dev/null 2>&1 || true
      rm -f "${SYSTEMD_DIR}/${svc}.service"
      ok "Removed ${svc}.service"
    fi
  done
  rm -f "${INSTALL_BIN}/oci-ma-hub" "${INSTALL_BIN}/oci-ma-agent" "${INSTALL_BIN}/oci-noc-hub" "${INSTALL_BIN}/oci-noc-agent"
  systemctl daemon-reload
  if [[ "$KEEP_DATA" -eq 1 ]]; then
    warn "Preserved ${ETC_DIR} and ${DATA_DIR} (--keep-data)"
  else
    rm -rf "${ETC_DIR}" "${DATA_DIR}"
    ok "Removed ${ETC_DIR} and ${DATA_DIR}"
  fi
  ok "OCI-MonitorAnything uninstalled cleanly!"
  exit 0
fi

# ==============================================================================
# UPGRADE FLOW
# ==============================================================================
if [[ "$UPGRADE" -eq 1 ]]; then
  log "Upgrading OCI-MonitorAnything on linux/${ARCH}..."
  HAS_HUB=0; HAS_AGENT=0
  [[ -x "${INSTALL_BIN}/oci-ma-hub" || -x "${INSTALL_BIN}/oci-noc-hub" || -f "${SYSTEMD_DIR}/oci-monitor-anything-hub.service" ]] && HAS_HUB=1
  [[ -x "${INSTALL_BIN}/oci-ma-agent" || -x "${INSTALL_BIN}/oci-noc-agent" || -f "${SYSTEMD_DIR}/oci-monitor-anything-agent.service" ]] && HAS_AGENT=1
  [[ "$HAS_HUB" -eq 1 || "$HAS_AGENT" -eq 1 ]] || err "No existing installation detected in ${INSTALL_BIN} or systemd."

  if [[ "$HAS_HUB" -eq 1 ]]; then
    db_file="${DATA_DIR}/hub.db"
    if [[ -f "${ETC_DIR}/hub.env" ]]; then
      env_db="$(sed -n 's/^DB_PATH=//p' "${ETC_DIR}/hub.env" | head -n 1 | tr -d '"\r' | xargs || true)"
      [[ -n "$env_db" ]] && db_file="$env_db"
    fi
    if [[ -f "$db_file" ]]; then
      local_ts="$(date +%Y%m%d-%H%M%S)"
      backup_path="${db_file}.bak-${local_ts}"
      if command -v sqlite3 >/dev/null 2>&1; then
        sqlite3 "$db_file" ".backup '${backup_path}'"
      else
        cp -a "$db_file" "${backup_path}"
      fi
      ok "SQLite backup created at ${backup_path}"
    fi
  fi

  install_binaries "$HAS_HUB" "$HAS_AGENT"
  [[ "$HAS_HUB" -eq 1 ]] && write_systemd_hub && rm -f "${INSTALL_BIN}/oci-noc-hub"
  [[ "$HAS_AGENT" -eq 1 ]] && write_systemd_agent && rm -f "${INSTALL_BIN}/oci-noc-agent"
  systemctl daemon-reload
  [[ "$HAS_HUB" -eq 1 ]] && systemctl restart oci-monitor-anything-hub && ok "Restarted oci-monitor-anything-hub"
  [[ "$HAS_AGENT" -eq 1 ]] && systemctl restart oci-monitor-anything-agent && ok "Restarted oci-monitor-anything-agent"
  ok "Upgrade completed cleanly!"
  exit 0
fi

# ==============================================================================
# FRESH INSTALL FLOW
# ==============================================================================
mkdir -p "$ETC_DIR" "$DATA_DIR"
chmod 700 "$ETC_DIR"

WANT_HUB=0; WANT_AGENT=0
[[ "$MODE" == "all-in-one" || "$MODE" == "hub" ]] && WANT_HUB=1
[[ "$MODE" == "all-in-one" || "$MODE" == "agent" ]] && WANT_AGENT=1

if [[ "$MODE" == "agent" ]]; then
  [[ -n "$HUB_WS_URL" ]] || err "--mode agent requires --hub-ws <wss://your-hub/api/agent/ws>"
  [[ -n "$AGENT_TOKEN" ]] || err "--mode agent requires --token <AGENT_TOKEN>"
fi

if [[ "$WANT_HUB" -eq 1 ]]; then
  TIMEZONE="$(detect_timezone)"
  if [[ -z "$NETWORK_MODE" ]]; then
    if [[ -n "$DOMAIN" ]]; then
      NETWORK_MODE="proxy"
    elif [[ "$NON_INTERACTIVE" -eq 0 && -t 0 ]]; then
      echo ""
      echo -e "${BOLD}Select Network Exposure Mode:${NC}"
      echo "  1) Reverse Proxy (Existing Nginx / Cloudflare Tunnel) [Recommended if you have Nginx]"
      echo "  2) Automatic HTTPS via Caddy (Fresh OCI VM with ports 80/443 open)"
      echo "  3) Local / Direct Port (127.0.0.1:9105 or SSH tunnel / Tailscale)"
      read -rp "Choice [1/2/3] (default 3): " net_choice || net_choice="3"
      case "${net_choice:-3}" in
        1) NETWORK_MODE="proxy" ;;
        2) NETWORK_MODE="caddy" ;;
        *) NETWORK_MODE="local" ;;
      esac
      if [[ "$NETWORK_MODE" != "local" && -z "$DOMAIN" ]]; then
        read -rp "Public domain (e.g. monitor.example.com): " DOMAIN
      fi
    else
      NETWORK_MODE="local"
    fi
  fi

  [[ -n "$AGENT_TOKEN" ]] || AGENT_TOKEN="$(rand_hex 32)"
  [[ -n "$PANEL_PASSWORD" ]] || PANEL_PASSWORD="$(rand_hex 12)"

  PORTAL_URL="http://127.0.0.1:9105"
  COOKIE_SECURE="0"
  if [[ -n "$DOMAIN" ]]; then
    PORTAL_URL="https://${DOMAIN}"
    COOKIE_SECURE="1"
  fi
fi

[[ -n "$NODE_ID" ]] || NODE_ID="$(hostname -s 2>/dev/null || echo oci-node-1)"

log "Installing OCI-MonitorAnything (mode=${MODE}, arch=linux/${ARCH})..."
install_binaries "$WANT_HUB" "$WANT_AGENT"

if [[ "$WANT_HUB" -eq 1 ]]; then
  if [[ -f "${ETC_DIR}/hub.env" ]]; then
    warn "${ETC_DIR}/hub.env already exists; keeping existing config (remove to regenerate)"
  else
    cat > "${ETC_DIR}/hub.env" <<EOF
HUB_BIND=${HUB_LISTEN}
PORTAL_URL=${PORTAL_URL}
APP_NAME=OCI-MonitorAnything
APP_LANG=${APP_LANG}
TIMEZONE=${TIMEZONE}
HUB_NODE_ID=${NODE_ID}
DB_PATH=${DATA_DIR}/hub.db
PANEL_USER=${PANEL_USER}
PANEL_PASSWORD=${PANEL_PASSWORD}
AGENT_TOKEN=${AGENT_TOKEN}
COOKIE_SECURE=${COOKIE_SECURE}
TG_BOT_TOKEN=${TG_BOT_TOKEN}
TG_BOT_USERNAME=${TG_BOT_USERNAME}
TG_CHAT_ID=${TG_CHAT_ID}
TG_ALERTS_ENABLED=1
TG_DAILY_DIGEST=1
TG_DAILY_DIGEST_HOUR=8
EOF
    chmod 600 "${ETC_DIR}/hub.env"
    ok "Wrote ${ETC_DIR}/hub.env"
  fi
  write_systemd_hub
fi

if [[ "$WANT_AGENT" -eq 1 ]]; then
  if [[ "$MODE" == "all-in-one" && -z "$HUB_WS_URL" ]]; then
    HUB_WS_URL="ws://127.0.0.1:9105/api/agent/ws"
  fi
  if [[ -f "${ETC_DIR}/agent.env" ]]; then
    warn "${ETC_DIR}/agent.env already exists; keeping existing config (remove to regenerate)"
  else
    cat > "${ETC_DIR}/agent.env" <<EOF
HUB_WS_URL=${HUB_WS_URL}
AGENT_TOKEN=${AGENT_TOKEN}
NODE_ID=${NODE_ID}
OCI_ACCOUNT_TYPE=auto
AUTO_SETUP_BUDGET=${AUTO_SETUP_BUDGET}
BUDGET_AMOUNT=${BUDGET_AMOUNT}
BUDGET_EMAIL=${BUDGET_EMAIL}
BUDGET_ALERT_TYPE=ACTUAL
FINOPS_INTERVAL_MIN=15
EOF
    chmod 600 "${ETC_DIR}/agent.env"
    ok "Wrote ${ETC_DIR}/agent.env"
  fi
  write_systemd_agent
fi

systemctl daemon-reload
if [[ "$WANT_HUB" -eq 1 ]]; then
  systemctl enable --now oci-monitor-anything-hub
  sleep 2
  if curl -fsS "http://${HUB_LISTEN}/api/healthz" >/dev/null 2>&1; then
    ok "Hub is online and healthy at http://${HUB_LISTEN}"
  else
    warn "Hub started; verify logs with: journalctl -u oci-monitor-anything-hub -n 30"
  fi
fi

if [[ "$WANT_AGENT" -eq 1 ]]; then
  systemctl enable --now oci-monitor-anything-agent
  ok "Agent service enabled and started (${NODE_ID})"
  if curl -fsS -m 2 -H "Authorization: Bearer Oracle" http://169.254.169.254/opc/v2/instance/id >/dev/null 2>&1; then
    log "Running OCI Instance Principal preflight check..."
    timeout 25 "${INSTALL_BIN}/oci-ma-agent" --check-oci || warn "OCI IAM policy not yet attached — follow the Auto-Fill guide in the FinOps tab or docs/oci-iam-setup.md"
  else
    warn "Non-OCI host detected (IMDSv2 unavailable) — skipping OCI IAM check; Linux host monitoring is active"
  fi
fi

if [[ "$WANT_HUB" -eq 1 && "$NETWORK_MODE" == "caddy" ]]; then
  setup_caddy_https "$DOMAIN"
fi

echo ""
echo -e "${BOLD}${GREEN}══════════════════════════════════════════════════════════════${NC}"
echo -e "${BOLD}  OCI-MonitorAnything Installed Successfully (${MODE})${NC}"
echo -e "${BOLD}${GREEN}══════════════════════════════════════════════════════════════${NC}"
if [[ "$WANT_HUB" -eq 1 ]]; then
  echo -e "  Dashboard URL  : ${CYAN}${PORTAL_URL}${NC}"
  echo -e "  Login User     : ${BOLD}${PANEL_USER}${NC}"
  echo -e "  Login Password : ${BOLD}${PANEL_PASSWORD}${NC}  (stored in ${ETC_DIR}/hub.env)"
  echo -e "  Hub Env File   : ${ETC_DIR}/hub.env"
  if [[ "$NETWORK_MODE" == "proxy" && -n "$DOMAIN" ]]; then
    echo -e "  Nginx Template : https://raw.githubusercontent.com/${REPO}/main/deploy/nginx/oci-monitor-anything.conf.example"
  fi
  echo ""
  echo -e "  ${BOLD}Add Another OCI Server (Multi-Instance):${NC}"
  WS_PUBLIC="${PORTAL_URL/#https:\/\//wss://}/api/agent/ws"
  WS_PUBLIC="${WS_PUBLIC/#http:\/\//ws://}"
  echo -e "  ${CYAN}curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh | sudo bash -s -- --mode agent --hub-ws ${WS_PUBLIC} --token ${AGENT_TOKEN}${NC}"
fi
if [[ "$WANT_AGENT" -eq 1 ]]; then
  echo ""
  echo -e "  Agent Env File : ${ETC_DIR}/agent.env"
  echo -e "  Check OCI IAM  : ${CYAN}oci-ma-agent --check-oci${NC}"
  echo -e "  Edit Budget    : ${CYAN}oci-ma-agent --setup-budget --amount 0.01${NC}"
fi
echo ""
