import type {
  AlertRecord,
  AppConfigPublic,
  AuditRecord,
  BudgetItem,
  DiskDirEntry,
  FinOpsSnapshot,
  HubSettingsPayload,
  IncidentMetrics,
  MaintenanceWindow,
  MetricSample,
  OverviewPayload,
  ProbeView,
  ServiceInfo,
  WebhookConfig,
} from '../types'

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  })
  const text = await res.text()
  let data: unknown = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    const trimmed = text.trim()
    const isHTML = trimmed.startsWith('<!') || trimmed.startsWith('<html') || trimmed.startsWith('<HTML')
    data = { error: isHTML ? `HTTP ${res.status}${res.statusText ? ` ${res.statusText}` : ''}` : trimmed || `HTTP ${res.status}` }
  }
  if (!res.ok) {
    if (res.status === 401 && !url.startsWith('/api/auth/')) {
      window.dispatchEvent(new Event('oci:unauthorized'))
    }
    const errMsg = (data as { error?: string })?.error || `HTTP ${res.status}`
    throw new Error(errMsg)
  }
  return data as T
}

export const api = {
  config: () => req<AppConfigPublic>('/api/config'),

  me: () =>
    req<{
      authenticated: boolean
      username?: string
      telegram_configured?: boolean
      telegram_enabled?: boolean
      demo_mode?: boolean
    }>('/api/auth/me'),

  login: (username: string, password: string, totpCode = '') =>
    req<{ authenticated: boolean; requires_2fa?: boolean; username?: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password, ...(totpCode ? { totp_code: totpCode } : {}) }),
    }),

  twoFAStatus: () => req<{ enabled: boolean; demo_mode?: boolean }>('/api/auth/2fa'),

  twoFASetup: () =>
    req<{ secret: string; otpauth_uri: string; issuer: string; account: string; demo_mode?: boolean }>(
      '/api/auth/2fa/setup',
      { method: 'POST' }
    ),

  twoFAEnable: (code: string) =>
    req<{ ok: boolean; enabled: boolean; message?: string }>('/api/auth/2fa/enable', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),

  twoFADisable: (password: string, code: string) =>
    req<{ ok: boolean; enabled: boolean; message?: string }>('/api/auth/2fa/disable', {
      method: 'POST',
      body: JSON.stringify({ password, code }),
    }),

  telegramAuth: (initData: string) =>
    req<{
      authenticated: boolean
      username: string
      telegram_configured?: boolean
      telegram_enabled?: boolean
    }>('/api/auth/telegram', {
      method: 'POST',
      body: JSON.stringify({ init_data: initData }),
    }),

  logout: () => req<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),

  overview: () => req<OverviewPayload>('/api/overview'),

  nodeMetrics: (nodeId: string, range: string) =>
    req<{ node_id: string; range: string; series: MetricSample[] }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/metrics?range=${encodeURIComponent(range)}`
    ),

  nodeLogs: (nodeId: string, unit: string, lines = 100, search = '') => {
    const qs = new URLSearchParams({ unit, lines: String(lines) })
    if (search.trim()) qs.set('search', search.trim())
    return req<{ unit: string; lines: string[] }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/logs?${qs.toString()}`
    )
  },

  serviceAction: (nodeId: string, unit: string, action: 'restart' | 'reload') =>
    req<{ unit: string; action: string; ok: boolean; output: string; service?: ServiceInfo }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/services/${encodeURIComponent(unit)}/action`,
      { method: 'POST', body: JSON.stringify({ action }) }
    ),

  containerLogs: (nodeId: string, container: string, lines = 100, search = '') => {
    const qs = new URLSearchParams({ container, lines: String(lines) })
    if (search.trim()) qs.set('search', search.trim())
    return req<{ container: string; lines: string[] }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/containers/logs?${qs.toString()}`
    )
  },

  containerAction: (nodeId: string, container: string, action: 'restart' | 'start' | 'stop') =>
    req<{ container: string; action: string; ok: boolean; output: string }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/containers/${encodeURIComponent(container)}/action`,
      { method: 'POST', body: JSON.stringify({ action }) }
    ),

  refreshFinOps: (nodeId: string) =>
    req<FinOpsSnapshot>(`/api/nodes/${encodeURIComponent(nodeId)}/finops/refresh`, {
      method: 'POST',
    }),

  upsertBudget: (
    nodeId: string,
    payload: { amount: number; email: string; rule_type?: 'ACTUAL' | 'FORECAST'; name?: string }
  ) =>
    req<{ ok: boolean; budget?: BudgetItem; message: string }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/finops/budget`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),

  deleteNode: (nodeId: string) =>
    req<{ ok: boolean; node_id: string; simulated?: boolean; message?: string }>(`/api/nodes/${encodeURIComponent(nodeId)}`, {
      method: 'DELETE',
    }),

  setNodeAccountTier: (nodeId: string, tier: 'auto' | 'free' | 'payg') =>
    req<{ ok: boolean; node_id: string; tier: string; simulated?: boolean; message?: string }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/finops/account-tier`,
      { method: 'POST', body: JSON.stringify({ tier }) }
    ),

  settings: () => req<HubSettingsPayload>('/api/settings'),

  updateSettings: (payload: {
    app_name?: string
    lang?: 'en' | 'id'
    timezone?: string
    daily_digest_hour?: number
    daily_digest_enabled?: boolean
    alert_ram_warn?: number
    alert_ram_crit?: number
    alert_disk_warn?: number
    alert_disk_crit?: number
    alert_ssl_days?: number
    alert_ssh_login?: boolean
  }) =>
    req<
      HubSettingsPayload & {
        ok: boolean
        simulated?: boolean
        message?: string
      }
    >('/api/settings', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  changePassword: (payload: { current_password: string; new_password: string; totp_code?: string }) =>
    req<{ ok: boolean; simulated?: boolean; message?: string }>('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  systemUpdate: (refresh = false) =>
    req<{
      current_version: string
      commit?: string
      latest_version?: string
      latest_commit?: string
      update_available?: boolean
      update_kind?: 'version' | 'patch' | ''
      patch_commits?: number
      release_url?: string
      check_disabled?: boolean
    }>(`/api/system/update${refresh ? '?refresh=1' : ''}`),

  systemDiagnostic: () =>
    req<{
      sanitized: boolean
      generated_at: string
      hub_version: string
      go_version: string
      os_arch: string
      uptime_sec: number
      report: string
    }>('/api/system/diagnostic'),

  systemImport: (payload: unknown) =>
    req<{
      ok: boolean
      simulated?: boolean
      imported_probes: number
      rejected_probes: number
      message?: string
    }>('/api/system/import', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  pushVapidKey: () =>
    req<{ enabled: boolean; demo_mode?: boolean; public_key: string; subscriptions: number }>(
      '/api/push/vapid-key'
    ),

  pushSubscribe: (payload: { endpoint: string; keys: { p256dh: string; auth: string } }) =>
    req<{ ok: boolean; simulated?: boolean; subscriptions?: number; message?: string }>(
      '/api/push/subscribe',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    ),

  pushUnsubscribe: (endpoint: string) =>
    req<{ ok: boolean; simulated?: boolean; subscriptions?: number }>('/api/push/unsubscribe', {
      method: 'POST',
      body: JSON.stringify({ endpoint }),
    }),

  pushTest: () =>
    req<{ ok: boolean; simulated?: boolean; sent?: number; failed?: number; message?: string }>(
      '/api/push/test',
      { method: 'POST' }
    ),

  webhooks: () => req<{ webhooks: WebhookConfig[]; demo_mode?: boolean }>('/api/webhooks'),

  createWebhook: (payload: { name: string; provider: string; url: string }) =>
    req<{ ok: boolean; id: number; simulated?: boolean; message?: string }>('/api/webhooks', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteWebhook: (id: number) =>
    req<{ ok: boolean; simulated?: boolean; message?: string }>(`/api/webhooks/${id}`, {
      method: 'DELETE',
    }),

  testWebhook: (id: number) =>
    req<{ ok: boolean; simulated?: boolean; message?: string }>(`/api/webhooks/${id}/test`, {
      method: 'POST',
    }),

  maintenance: () => req<{ windows: MaintenanceWindow[] }>('/api/maintenance'),

  createMaintenance: (payload: { scope: string; duration_minutes: number; reason?: string }) =>
    req<{ ok: boolean; id?: number; ends_at?: number; simulated?: boolean; message?: string }>(
      '/api/maintenance',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    ),

  deleteMaintenance: (id: number) =>
    req<{ ok: boolean; simulated?: boolean; message?: string }>(`/api/maintenance/${id}`, {
      method: 'DELETE',
    }),

  agentCommand: () =>
    req<{ hub_ws_url: string; command: string; demo_mode: boolean }>('/api/ops/agent-command'),

  probes: () => req<{ probes: ProbeView[] }>('/api/probes'),

  runProbes: () => req<{ probes: ProbeView[] }>('/api/probes/run', { method: 'POST' }),

  createProbe: (payload: { name: string; url: string; node_hint: string; category: string }) =>
    req<{ id: number; simulated?: boolean; message?: string }>('/api/probes', { method: 'POST', body: JSON.stringify(payload) }),

  deleteProbe: (id: number) =>
    req<{ ok: boolean; simulated?: boolean; message?: string }>(`/api/probes/${id}`, { method: 'DELETE' }),

  alerts: () =>
    req<{
      alerts: AlertRecord[]
      maintenance?: MaintenanceWindow[]
      incident_metrics?: IncidentMetrics
      telegram_configured: boolean
      telegram_enabled: boolean
    }>('/api/alerts'),

  ackAlert: (id: number) =>
    req<{ ok: boolean; simulated?: boolean; message?: string }>(`/api/alerts/${id}/ack`, { method: 'POST' }),

  clearResolvedAlerts: () =>
    req<{ ok: boolean; cleared: number; simulated?: boolean; message?: string }>('/api/alerts/clear-resolved', { method: 'POST' }),

  testTelegram: () => req<{ ok: boolean; message?: string }>('/api/alerts/test-telegram', { method: 'POST' }),

  audit: () => req<{ audit: AuditRecord[] }>('/api/audit'),

  sendTelegramDigest: (mode?: 'daily') =>
    req<{ ok: boolean; message: string }>(
      mode === 'daily' ? '/api/ops/telegram-digest?mode=daily' : '/api/ops/telegram-digest',
      { method: 'POST' }
    ),

  syncAllFinOps: () =>
    req<{ ok: boolean; results: Record<string, string> }>('/api/ops/sync-all-finops', {
      method: 'POST',
    }),

  diskBreakdown: (nodeId: string) =>
    req<{ node_id: string; ts: number; dirs: DiskDirEntry[] }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/ops/disk-breakdown`
    ),

  nginxReload: (nodeId: string) =>
    req<{ ok: boolean; action: string; output: string }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/ops/nginx-reload`,
      { method: 'POST' }
    ),

  journalVacuum: (nodeId: string) =>
    req<{ ok: boolean; action: string; output: string }>(
      `/api/nodes/${encodeURIComponent(nodeId)}/ops/journal-vacuum`,
      { method: 'POST' }
    ),
}
