import type {
  AlertRecord,
  AppConfigPublic,
  AuditRecord,
  BudgetItem,
  DiskDirEntry,
  FinOpsSnapshot,
  MetricSample,
  OverviewPayload,
  ProbeView,
  ServiceInfo,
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

  updateSettings: (payload: { daily_digest_hour?: number; daily_digest_enabled?: boolean }) =>
    req<{ ok: boolean; daily_digest_hour: number; daily_digest_enabled: boolean; simulated?: boolean; message?: string }>('/api/settings', {
      method: 'POST',
      body: JSON.stringify(payload),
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
    req<{ alerts: AlertRecord[]; telegram_configured: boolean; telegram_enabled: boolean }>(
      '/api/alerts'
    ),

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
