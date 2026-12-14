export interface MetricSample {
  node_id: string;
  ts: number;
  cpu_pct: number;
  cpu_cores_pct?: number[];
  load1: number;
  load5: number;
  load15: number;
  ram_used: number;
  ram_avail: number;
  ram_total: number;
  ram_pct: number;
  swap_used: number;
  swap_total: number;
  disk_used: number;
  disk_total: number;
  disk_used_pct: number;
  disk_read_bps: number;
  disk_write_bps: number;
  net_rx_bps: number;
  net_tx_bps: number;
  tcp_estab: number;
  tcp_listen: number;
  uptime_sec: number;
  procs_total: number;
  procs_running: number;
}

export interface ProcessInfo {
  pid: number;
  name: string;
  user: string;
  unit: string;
  cpu_pct: number;
  mem_pct: number;
  rss_bytes: number;
  state: string;
}

export interface ServiceInfo {
  unit: string;
  display_name: string;
  active_state: string;
  sub_state: string;
  load_state: string;
  memory_bytes: number;
  main_pid: number;
  uptime_sec: number;
  can_control: boolean;
}

export interface ContainerInfo {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  health?: string;
  cpu_pct: number;
  mem_bytes: number;
  mem_limit: number;
  created_ts: number;
  can_control: boolean;
}

export interface SSHSession {
  user: string;
  tty: string;
  login_time: string;
  from: string;
  country?: string;
  country_code?: string;
  city?: string;
  isp?: string;
}

export interface PortInfo {
  proto: string;
  address: string;
  port: string;
  process: string;
}

export interface SecuritySnapshot {
  ts: number;
  active_ssh: SSHSession[];
  listening_ports: PortInfo[];
  failed_ssh_24h: number;
  fail2ban_status: string;
  fail2ban_banned: number;
  reboot_required: boolean;
}

export interface NodeLiveCache {
  metric?: MetricSample;
  spark_cpu: number[];
  spark_ram: number[];
  spark_net_mbps: number[];
  processes: ProcessInfo[];
  services: ServiceInfo[];
  containers?: ContainerInfo[];
  security?: SecuritySnapshot;
  connected: boolean;
}

export interface DailyCost {
  date: string;
  cost: number;
}

export interface BudgetAlertRule {
  name: string;
  type: string;
  threshold: number;
  threshold_type: string;
  recipients: string;
  state: string;
}

export interface BudgetItem {
  name: string;
  amount: number | null;
  actual: number | null;
  forecast: number | null;
  currency: string;
  state?: string;
  reset_period?: string;
  alert_rule_count?: number;
  alert_rules?: BudgetAlertRule[];
}

export interface FinOpsSectionRow {
  cells: string[];
  status: string;
  values: Record<string, unknown>;
}

export interface FinOpsSection {
  id: string;
  title: string;
  columns: string[];
  rows: FinOpsSectionRow[];
  note: string;
}

export interface CompartmentInfo {
  id: string;
  name: string;
  instances: number;
  volumes: number;
}

export interface OrphanVolume {
  id: string;
  name: string;
  type: 'block' | 'boot' | string;
  size_gb: number;
  availability_domain?: string;
  compartment_name?: string;
  created_at?: string;
}

export interface OCILimitItem {
  service: string;
  name: string;
  limit_name: string;
  used: number;
  limit: number;
  available: number;
  unit: string;
}

export interface FinOpsSnapshot {
  node_id: string;
  ts: number;
  region: string;
  account: string;
  account_source?: string;
  currency: string;
  cost_yesterday: number;
  cost_mtd: number;
  cost_series: DailyCost[];
  budgets: BudgetItem[];
  sections: FinOpsSection[];
  compartments?: CompartmentInfo[];
  orphan_volumes?: OrphanVolume[];
  service_limits?: OCILimitItem[];
  idle_cpu_p95: number | null;
  idle_ram_p95: number | null;
  idle_safe: boolean;
  ocpu_used: number;
  ocpu_limit: number;
  ram_gb_used: number;
  ram_gb_limit: number;
  storage_used_gb: number;
  storage_limit_gb: number;
  egress_used_gb: number;
  egress_limit_gb: number;
  alerts: string[];
  errors: string[];
  status: string;
  error_msg?: string;
  iam_configured?: boolean;
  budget_writable?: boolean;
  source?: string;
}

export interface OverviewNode {
  id: string;
  name: string;
  region: string;
  tenancy_ocid: string;
  compartment_ocid?: string;
  instance_ocid: string;
  shape?: string;
  public_ip: string;
  os: string;
  kernel: string;
  arch: string;
  cpu_model: string;
  cpu_cores: number;
  ram_total_bytes: number;
  swap_total_bytes: number;
  disk_total_bytes: number;
  agent_version: string;
  last_seen: number;
  status: 'online' | 'offline';
  live?: NodeLiveCache;
  finops?: FinOpsSnapshot;
}

export interface ProbeResult {
  probe_id: number;
  ts: number;
  status_code: number;
  ok: boolean;
  ttfb_ms: number;
  ssl_days_left: number | null;
  ssl_issuer: string;
  tls_version: string;
  error?: string;
}

export interface ProbeView {
  id: number;
  name: string;
  url: string;
  node_hint: string;
  category: string;
  enabled: boolean;
  latest?: ProbeResult;
  uptime_24h_pct: number;
  avg_ttfb_ms: number;
  history: ProbeResult[];
}

export interface AlertRecord {
  id: number;
  rule_key: string;
  ts: number;
  updated_ts: number;
  severity: 'info' | 'warning' | 'critical';
  node_id: string;
  source: string;
  title: string;
  detail: string;
  status: 'active' | 'acknowledged' | 'resolved';
  resolved_at?: number | null;
  notified: boolean;
}

export interface AuditRecord {
  id: number;
  ts: number;
  actor: string;
  ip: string;
  action: string;
  target: string;
  result: string;
  detail?: string;
}

export interface DiskDirEntry {
  path: string;
  bytes: number;
}

export interface PeerLatency {
  node_id: string;
  region: string;
  address: string;
  rtt_ms: number;
  reachable: boolean;
  probe_mode?: 'tcp' | 'wss' | 'offline';
  history_ms: number[];
}

export interface InterconnectSnapshot {
  ts: number;
  hub_node_id?: string;
  hub_region?: string;
  oci_api_region?: string;
  id_to_sg_ms: number;
  cloudflare_ms: number;
  oci_api_ms: number;
  sg_reachable: boolean;
  history_sg_ms: number[];
  peers?: PeerLatency[];
}

export interface AppConfigPublic {
  app_name: string;
  portal_url: string;
  bot_username: string;
  default_lang: 'en' | 'id';
  timezone: string;
  daily_digest_hour: number;
  daily_digest_enabled: boolean;
  telegram_configured: boolean;
  telegram_enabled: boolean;
  demo_mode: boolean;
  version: string;
  commit?: string;
  latest_version?: string;
  update_available?: boolean;
  release_url?: string;
}

export interface HubSettingsPayload {
  app_name: string;
  default_lang: 'en' | 'id';
  timezone: string;
  daily_digest_hour: number;
  daily_digest_enabled: boolean;
  alert_ram_warn: number;
  alert_ram_crit: number;
  alert_disk_warn: number;
  alert_disk_crit: number;
  alert_ssl_days: number;
  alert_ssh_login?: boolean;
  has_password_override?: boolean;
  two_fa_enabled?: boolean;
  telegram_configured?: boolean;
  telegram_enabled?: boolean;
  push_supported?: boolean;
  push_subscriptions?: number;
  demo_mode?: boolean;
}

export interface WebhookConfig {
  id: number;
  name: string;
  provider: 'discord' | 'slack' | 'ntfy' | 'generic' | string;
  url: string;
  enabled: boolean;
  created_ts: number;
}

export interface MaintenanceWindow {
  id: number;
  scope: string;
  reason: string;
  starts_at: number;
  ends_at: number;
  created_by: string;
}

export interface IncidentMetrics {
  active_count: number;
  resolved_30d_count: number;
  avg_mttr_sec: number;
  longest_sec: number;
  active_silences: number;
}

export interface OverviewPayload {
  ts: number;
  summary: {
    nodes_total: number;
    nodes_online: number;
    fleet_avg_cpu: number;
    fleet_ram_used: number;
    fleet_ram_total: number;
    cost_mtd_total: number;
    currency: string;
    probes_total: number;
    probes_healthy: number;
    alerts_active: number;
    alerts_critical: number;
    health_score?: number;
  };
  interconnect?: InterconnectSnapshot;
  nodes: OverviewNode[];
  probes: ProbeView[];
  alerts: AlertRecord[];
  maintenance?: MaintenanceWindow[];
  incident_metrics?: IncidentMetrics;
  recent_audit?: AuditRecord[];
}

export type NavTab =
  | 'pulse'
  | 'endpoints'
  | 'network'
  | 'compute'
  | 'services'
  | 'storage'
  | 'finops'
  | 'runbooks'
  | 'security'
  | 'settings';
