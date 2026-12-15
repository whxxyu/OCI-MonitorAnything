import React, { Suspense, lazy, useEffect, useRef, useState } from 'react'
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  Bell,
  Check,
  CheckCircle2,
  ChevronRight,
  Cloud,
  Command,
  Copy,
  Cpu,
  ExternalLink,
  Eye,
  EyeOff,
  Globe,
  HardDrive,
  Info,
  Languages,
  LayoutGrid,
  LogOut,
  Menu,
  Moon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  PlusCircle,
  Settings,
  Shield,
  Sparkles,
  Sun,
  Terminal,
  Wrench,
  X,
} from 'lucide-react'
import type { AppConfigPublic, NavTab, OverviewPayload } from './types'
import { api } from './lib/api'
import { fmtMoney } from './lib/format'
import { I18nProvider, shortCity, useI18n } from './lib/i18n'
import { PrivacyProvider, usePrivacy } from './lib/privacy'
import { getNavGroups, getNavMeta } from './lib/nav'
import { LoginView } from './components/LoginView'
import { BrandMark } from './components/BrandMark'
import { PulseView } from './components/PulseView'
import { NotificationCenter } from './components/NotificationCenter'

const CommandPalette = lazy(() => import('./components/CommandPalette').then((m) => ({ default: m.CommandPalette })))
const AddNodeModal = lazy(() => import('./components/AddNodeModal').then((m) => ({ default: m.AddNodeModal })))
const ShareCardModal = lazy(() => import('./components/ShareCardModal').then((m) => ({ default: m.ShareCardModal })))
const AppsEdgeView = lazy(() => import('./components/AppsEdgeView').then((m) => ({ default: m.AppsEdgeView })))
const NetworkMeshView = lazy(() => import('./components/NetworkMeshView').then((m) => ({ default: m.NetworkMeshView })))
const ComputeView = lazy(() => import('./components/ComputeView').then((m) => ({ default: m.ComputeView })))
const ServicesView = lazy(() => import('./components/ServicesView').then((m) => ({ default: m.ServicesView })))
const StorageView = lazy(() => import('./components/StorageView').then((m) => ({ default: m.StorageView })))
const FinOpsView = lazy(() => import('./components/FinOpsView').then((m) => ({ default: m.FinOpsView })))
const RunbooksView = lazy(() => import('./components/RunbooksView').then((m) => ({ default: m.RunbooksView })))
const SecurityAuditView = lazy(() => import('./components/SecurityAuditView').then((m) => ({ default: m.SecurityAuditView })))
const SettingsView = lazy(() => import('./components/SettingsView').then((m) => ({ default: m.SettingsView })))

function navIcon(id: NavTab, size = 'h-4 w-4'): React.ReactNode {
  switch (id) {
    case 'pulse':
      return <Activity className={size} />
    case 'endpoints':
      return <Globe className={size} />
    case 'network':
      return <Network className={size} />
    case 'compute':
      return <Cpu className={size} />
    case 'services':
      return <Terminal className={size} />
    case 'storage':
      return <HardDrive className={size} />
    case 'finops':
      return <Cloud className={size} />
    case 'runbooks':
      return <Wrench className={size} />
    case 'security':
      return <Shield className={size} />
    case 'settings':
      return <Settings className={size} />
  }
}

const ALERT_FAVICON_URI =
  'data:image/svg+xml,' +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">' +
      '<rect x="1" y="1" width="62" height="62" rx="15" fill="#080A0F" stroke="#FFFFFF" stroke-opacity="0.18" stroke-width="1.5"/>' +
      '<circle cx="31.2" cy="32.8" r="17" stroke="#E2E8F0" stroke-width="6" stroke-dasharray="84 30"/>' +
      '<circle cx="48" cy="16" r="11" fill="#F43F5E" stroke="#080A0F" stroke-width="3"/>' +
    '</svg>'
  )

interface TelegramWebApp {
  initData?: string
  ready?: () => void
  expand?: () => void
  setHeaderColor?: (color: string) => void
  setBackgroundColor?: (color: string) => void
}

function getTgWebApp(): TelegramWebApp | undefined {
  return (window as unknown as { Telegram?: { WebApp?: TelegramWebApp } }).Telegram?.WebApp
}

type ToastTone = 'success' | 'error' | 'warning' | 'info'

interface ToastState {
  id: number
  msg: string
  tone: ToastTone
  durationMs: number
}

function inferToastTone(msg: string): ToastTone {
  const m = msg.toLowerCase()
  if (/(gagal|failed|error|invalid|tidak valid|ditolak|unauthorized|expired|not found|tidak ditemukan|denied)/.test(m)) {
    return 'error'
  }
  if (/(simulat|disimulasikan|peringatan|warning|senyap|silenced|demo mode|mode demo|muncul lagi|reconnected|masih aktif|still running)/.test(m)) {
    return 'warning'
  }
  if (/(berhasil|success|saved|disimpan|tersalin|copied|connected|terhubung|cleared|dibersihkan|terkirim|sent|diaktifkan|enabled|dihapus|deleted|ditandai|acknowledged|diperbarui|updated|synced|selesai|marked|sudah rapi|already under|freed|bebas|reloaded|dimuat ulang)/.test(m)) {
    return 'success'
  }
  return 'info'
}

const VALID_NAV_TABS: NavTab[] = [
  'pulse',
  'endpoints',
  'network',
  'compute',
  'services',
  'storage',
  'finops',
  'runbooks',
  'security',
  'settings',
]

function initialTabFromURL(): NavTab {
  try {
    const raw = new URLSearchParams(window.location.search).get('tab') as NavTab | null
    if (raw && VALID_NAV_TABS.includes(raw)) return raw
  } catch {
    // ignore URL parse issues
  }
  return 'pulse'
}

const MOBILE_PRIMARY_TABS: NavTab[] = ['pulse', 'endpoints', 'compute', 'finops']

export default function App() {
  const [appConfig, setAppConfig] = useState<AppConfigPublic | null>(null)

  const refreshConfig = async () => {
    try {
      const cfg = await api.config()
      setAppConfig(cfg)
      if (cfg.app_name) {
        document.title = cfg.app_name
      }
    } catch {
      // ignore initial transient error
    }
  }

  useEffect(() => {
    refreshConfig()
  }, [])

  return (
    <I18nProvider defaultLang={appConfig?.default_lang ?? 'en'}>
      <PrivacyProvider>
        <AppShell appConfig={appConfig} onRefreshConfig={refreshConfig} />
      </PrivacyProvider>
    </I18nProvider>
  )
}

const AppShell: React.FC<{
  appConfig: AppConfigPublic | null
  onRefreshConfig: () => Promise<void>
}> = ({ appConfig, onRefreshConfig }) => {
  const { lang, setLang, L } = useI18n()
  const { masked, toggle: togglePrivacy } = usePrivacy()

  const [authState, setAuthState] = useState<'checking' | 'authed' | 'guest'>('checking')
  const [tgConfigured, setTgConfigured] = useState(false)
  const [tgEnabled, setTgEnabled] = useState(false)

  const [tab, setTab] = useState<NavTab>(initialTabFromURL)
  const [selectedNodeId, setSelectedNodeId] = useState('')
  const [computeTab, setComputeTab] = useState<string>('compare')
  const [storageTab, setStorageTab] = useState<string>('compare')
  const [selectedLogUnit, setSelectedLogUnit] = useState('')

  const [collapsed, setCollapsed] = useState<boolean>(
    () => (localStorage.getItem('oci-ma-sidebar-collapsed') ?? localStorage.getItem('oci-noc-sidebar-collapsed')) === '1'
  )
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [addNodeOpen, setAddNodeOpen] = useState(false)
  const [shareCardOpen, setShareCardOpen] = useState(false)
  const [bellOpen, setBellOpen] = useState(false)
  const [upgradeOpen, setUpgradeOpen] = useState(false)
  const [copiedUpgrade, setCopiedUpgrade] = useState<'native' | 'docker' | null>(null)

  const [overview, setOverview] = useState<OverviewPayload | null>(null)
  const [sseLive, setSseLive] = useState(false)
  const [cmdOpen, setCmdOpen] = useState(false)
  const [globalToast, setGlobalToast] = useState<ToastState | null>(null)
  const toastTimerRef = useRef<number | null>(null)
  const recentlyDeletedRef = useRef<Map<string, { deletedAt: number; wasOnline: boolean; sawAbsent: boolean }>>(new Map())
  const [reconnectedNotice, setReconnectedNotice] = useState<{ id: number; nodeId: string; ts: number } | null>(null)
  const [digestBusy, setDigestBusy] = useState(false)

  const [theme, setTheme] = useState<'dark' | 'light'>(() =>
    (localStorage.getItem('oci-ma-theme') ?? localStorage.getItem('oci-noc-theme')) === 'light' ? 'light' : 'dark'
  )

  const sseRef = useRef<EventSource | null>(null)
  const bellRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const root = document.documentElement
    root.classList.toggle('light', theme === 'light')
    root.classList.toggle('dark', theme !== 'light')
    localStorage.setItem('oci-ma-theme', theme)
    const wa = getTgWebApp()
    if (wa?.initData) {
      wa.setHeaderColor?.(theme === 'light' ? '#fbfcfd' : '#07090f')
      wa.setBackgroundColor?.(theme === 'light' ? '#f4f6f9' : '#05070b')
    }
  }, [theme])

  useEffect(() => {
    localStorage.setItem('oci-ma-sidebar-collapsed', collapsed ? '1' : '0')
  }, [collapsed])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setCmdOpen((v) => !v)
      } else if (e.key === 'Escape') {
        if (bellOpen) setBellOpen(false)
        if (upgradeOpen) setUpgradeOpen(false)
        if (drawerOpen) setDrawerOpen(false)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [drawerOpen, bellOpen, upgradeOpen])

  useEffect(() => {
    if (!bellOpen) return
    const onDown = (e: MouseEvent) => {
      if (bellRef.current && !bellRef.current.contains(e.target as Node)) {
        setBellOpen(false)
      }
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [bellOpen])

  // Dynamic Tab Title & Alert Favicon Badge (only alarm on real warning/critical incidents, not calm SSH info notices)
  const incidentAlertsCount = (overview?.alerts ?? []).filter(
    (a) => a.status === 'active' && a.severity !== 'info' && a.source !== 'ssh-watchdog'
  ).length
  const criticalAlertsCount = overview?.summary.alerts_critical ?? 0
  const resolvedAppName = appConfig?.app_name || 'OCI-MonitorAnything'
  useEffect(() => {
    if (incidentAlertsCount > 0) {
      document.title = `(${incidentAlertsCount}) ${criticalAlertsCount > 0 ? 'ALERT' : 'WARN'} · ${resolvedAppName}`
    } else {
      document.title = resolvedAppName
    }
    const svgIcon = document.querySelector<HTMLLinkElement>('link[rel="icon"][type="image/svg+xml"]')
    if (svgIcon) {
      svgIcon.href = incidentAlertsCount > 0 ? ALERT_FAVICON_URI : '/favicon.svg'
    }
  }, [incidentAlertsCount, criticalAlertsCount, resolvedAppName])

  const notify = (msg: string, tone?: ToastTone, durationMs?: number) => {
    if (!msg) return
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current)
    }
    const resolvedTone = tone || inferToastTone(msg)
    const resolvedDuration = durationMs ?? (resolvedTone === 'warning' || resolvedTone === 'error' ? 6000 : 4200)
    const id = Date.now() + Math.random()
    setGlobalToast({ id, msg, tone: resolvedTone, durationMs: resolvedDuration })
    toastTimerRef.current = window.setTimeout(() => {
      setGlobalToast((cur) => (cur?.id === id ? null : cur))
      toastTimerRef.current = null
    }, resolvedDuration)
  }

  const handleServerDeleted = (nodeId: string, wasOnline: boolean) => {
    recentlyDeletedRef.current.set(nodeId, {
      deletedAt: Date.now(),
      wasOnline,
      sawAbsent: false,
    })
    setReconnectedNotice((cur) => (cur?.nodeId === nodeId ? null : cur))
  }

  useEffect(() => {
    if (!overview) return
    const now = Date.now()
    const nodeMap = new Map(overview.nodes.map((n) => [n.id, n]))

    // Auto-clear reconnect guidance banner once the user actually stops/removes that agent
    setReconnectedNotice((cur) => {
      if (!cur) return null
      const current = nodeMap.get(cur.nodeId)
      if (!current || current.status !== 'online') return null
      return cur
    })

    if (recentlyDeletedRef.current.size === 0) return

    for (const [nodeId, watch] of Array.from(recentlyDeletedRef.current.entries())) {
      const elapsed = now - watch.deletedAt
      if (elapsed > 60_000) {
        recentlyDeletedRef.current.delete(nodeId)
        continue
      }
      const existing = nodeMap.get(nodeId)
      if (!existing) {
        watch.sawAbsent = true
        continue
      }
      if (existing.status === 'online' && (watch.sawAbsent || (watch.wasOnline && elapsed >= 1800))) {
        recentlyDeletedRef.current.delete(nodeId)
        setReconnectedNotice({ id: now + Math.random(), nodeId, ts: now })
        notify(
          L(
            `${nodeId} reconnected — its agent is still running. Stop or uninstall it on that host first.`,
            `${nodeId} muncul lagi karena agen masih aktif. Hentikan/uninstall agen di server dulu.`
          ),
          'warning',
          7500
        )
      }
    }
  }, [overview])

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current)
    }
  }, [])

  const navigate = (next: NavTab) => {
    setTab(next)
    setDrawerOpen(false)
    window.scrollTo({ top: 0, behavior: 'instant' as ScrollBehavior })
  }

  const openNodeModule = (target: 'compute' | 'services' | 'storage', nodeId: string, unit = '') => {
    setSelectedNodeId(nodeId)
    if (target === 'compute') setComputeTab(nodeId)
    if (target === 'storage') setStorageTab(nodeId)
    if (unit) setSelectedLogUnit(unit)
    navigate(target)
  }

  const checkAuth = async (allowTelegramAuto = true) => {
    const wa = getTgWebApp()
    if (wa?.initData) {
      wa.ready?.()
      wa.expand?.()
    }
    try {
      const me = await api.me()
      if (me.authenticated) {
        setTgConfigured(Boolean(me.telegram_configured))
        setTgEnabled(Boolean(me.telegram_enabled))
        setAuthState('authed')
        return
      }
    } catch {
      // not logged in via cookie yet
    }
    if (allowTelegramAuto && wa?.initData) {
      try {
        const res = await api.telegramAuth(wa.initData)
        if (res.authenticated) {
          setTgConfigured(Boolean(res.telegram_configured))
          setTgEnabled(Boolean(res.telegram_enabled))
          setAuthState('authed')
          return
        }
      } catch {
        // fallback to login screen
      }
    }
    setAuthState('guest')
  }

  useEffect(() => {
    checkAuth()
    const onUnauth = () => {
      sseRef.current?.close()
      setOverview(null)
      setAuthState('guest')
    }
    window.addEventListener('oci:unauthorized', onUnauth)
    return () => window.removeEventListener('oci:unauthorized', onUnauth)
  }, [])

  const fetchOverview = async () => {
    try {
      const data = await api.overview()
      setOverview(data)
      if (data.nodes.length > 0 && !data.nodes.some((n) => n.id === selectedNodeId)) {
        setSelectedNodeId(data.nodes[0].id)
      }
      if (data.nodes.length === 1) {
        if (computeTab === 'compare') setComputeTab(data.nodes[0].id)
        if (storageTab === 'compare') setStorageTab(data.nodes[0].id)
      }
    } catch {
      // ignore transient
    }
  }

  useEffect(() => {
    if (authState !== 'authed') return
    let disposed = false

    const connectSSE = () => {
      if (disposed || sseRef.current) return
      const es = new EventSource('/api/stream')
      sseRef.current = es
      es.addEventListener('overview', (evt) => {
        try {
          const payload = JSON.parse((evt as MessageEvent).data) as OverviewPayload
          setOverview(payload)
          setSseLive(true)
          if (payload.nodes.length > 0) {
            setSelectedNodeId((cur) => (cur && payload.nodes.some((n) => n.id === cur) ? cur : payload.nodes[0].id))
          }
        } catch {
          // ignore
        }
      })
      es.onopen = () => setSseLive(true)
      es.onerror = () => setSseLive(false)
    }

    const disconnectSSE = () => {
      if (sseRef.current) {
        sseRef.current.close()
        sseRef.current = null
      }
      setSseLive(false)
    }

    const onVisibility = () => {
      if (document.hidden) {
        disconnectSSE()
      } else {
        fetchOverview()
        connectSSE()
      }
    }

    fetchOverview()
    if (!document.hidden) connectSSE()
    document.addEventListener('visibilitychange', onVisibility)

    return () => {
      disposed = true
      document.removeEventListener('visibilitychange', onVisibility)
      disconnectSSE()
    }
  }, [authState])

  const handleLogout = async () => {
    sseRef.current?.close()
    await api.logout().catch(() => {})
    setOverview(null)
    setAuthState('guest')
  }

  const handleRunGlobalAction = async (action: 'digest' | 'sync_all' | 'probe_all') => {
    const botTag = appConfig?.bot_username ? ` (@${appConfig.bot_username})` : ''
    if (action === 'digest') {
      setDigestBusy(true)
      try {
        const res = await api.sendTelegramDigest()
        notify(
          res?.message ||
            L(
              `Server digest delivered to Telegram${botTag}.`,
              `Laporan ringkasan server berhasil dikirim ke Telegram${botTag}.`
            )
        )
      } catch (err) {
        notify(`${L('Delivery failed', 'Pengiriman laporan gagal')}: ${err instanceof Error ? err.message : 'error'}`)
      } finally {
        setDigestBusy(false)
      }
    } else if (action === 'sync_all') {
      notify(L('Syncing OCI billing & quotas across all nodes...', 'Menyinkronkan data tagihan & kuota OCI di seluruh server...'))
      try {
        await api.syncAllFinOps()
        await fetchOverview()
        notify(L('OCI billing sync completed.', 'Sinkronisasi tagihan OCI selesai.'))
      } catch (err) {
        notify(`${L('Sync failed', 'Sinkronisasi gagal')}: ${err instanceof Error ? err.message : 'error'}`)
      }
    } else if (action === 'probe_all') {
      notify(L('Checking all HTTPS endpoints & TLS certificates...', 'Memeriksa seluruh endpoint & sertifikat TLS...'))
      try {
        await api.runProbes()
        await fetchOverview()
        notify(L('Endpoint & SSL check completed.', 'Pemeriksaan seluruh endpoint & SSL selesai.'))
      } catch (err) {
        notify(`${L('Check failed', 'Pemeriksaan gagal')}: ${err instanceof Error ? err.message : 'error'}`)
      }
    }
  }

  const appName = appConfig?.app_name || 'OCI-MonitorAnything'
  const appVersion = appConfig?.version
    ? `v${appConfig.version.replace(/^v/, '')}${appConfig.commit ? ` (${appConfig.commit})` : ''}`
    : ''

  if (authState === 'checking') {
    return (
      <div className="min-h-screen aurora-canvas flex items-center justify-center font-mono text-xs text-[var(--text-muted)]">
        {L(`Connecting to ${appName}...`, `Menghubungkan ke ${appName}...`)}
      </div>
    )
  }

  if (authState === 'guest') {
    return (
      <LoginView
        appName={appName}
        appVersion={appVersion}
        demoMode={Boolean(appConfig?.demo_mode)}
        onSuccess={() => checkAuth(false)}
      />
    )
  }

  const navGroups = getNavGroups(lang)
  const meta = getNavMeta(tab, lang)
  const activeAlerts = overview?.summary.alerts_active ?? 0
  const nodesOnline = overview?.summary.nodes_online ?? 0
  const nodesTotal = overview?.summary.nodes_total ?? 0
  const probesHealthy = overview?.summary.probes_healthy ?? 0
  const probesTotal = overview?.summary.probes_total ?? 0
  const costMtd = overview?.summary.cost_mtd_total ?? 0
  const currency = overview?.summary.currency ?? 'USD'

  const peers = overview?.interconnect?.peers ?? []
  const firstPeer = peers[0]
  const reachablePeers = peers.filter((p) => p.reachable && p.rtt_ms > 0)
  const avgPeerMs =
    reachablePeers.length > 0
      ? reachablePeers.reduce((a, p) => a + p.rtt_ms, 0) / reachablePeers.length
      : null
  const sidebarLinkLabel =
    peers.length > 1
      ? L(`Mesh · ${peers.length} links`, `Mesh · ${peers.length} link`)
      : firstPeer
      ? `${shortCity(overview?.interconnect?.hub_region, lang) || 'Hub'} ⇄ ${shortCity(firstPeer.region, lang) || firstPeer.node_id}`
      : L('Edge RTT (CF)', 'RTT Edge (CF)')
  const sidebarLinkVal =
    peers.length > 1
      ? avgPeerMs !== null
        ? `${avgPeerMs.toFixed(1)} ms`
        : 'WSS'
      : firstPeer
      ? firstPeer.reachable
        ? `${firstPeer.rtt_ms.toFixed(1)} ms`
        : '—'
      : overview?.interconnect?.cloudflare_ms
      ? `${overview.interconnect.cloudflare_ms.toFixed(1)} ms`
      : '—'

  const isDrawerRouteActive = !MOBILE_PRIMARY_TABS.includes(tab)
  const isPatchUpdate = appConfig?.update_kind === 'patch'
  const updateShortLabel = isPatchUpdate ? '↑ Patch' : `↑ v${appConfig?.latest_version || ''}`
  const updateFullLabel = isPatchUpdate
    ? `Patch v${appConfig?.latest_version || ''}${appConfig?.latest_commit ? ` · ${appConfig.latest_commit}` : ''}`
    : L(`Update v${appConfig?.latest_version || ''}`, `Tersedia v${appConfig?.latest_version || ''}`)
  const updateTooltip = isPatchUpdate
    ? L(
        `Patch available for v${appConfig?.latest_version || ''}${appConfig?.latest_commit ? ` (${appConfig.latest_commit}` : ''}${appConfig?.patch_commits ? `, +${appConfig.patch_commits} commits)` : appConfig?.latest_commit ? ')' : ''}`,
        `Patch tersedia untuk v${appConfig?.latest_version || ''}${appConfig?.latest_commit ? ` (${appConfig.latest_commit}` : ''}${appConfig?.patch_commits ? `, +${appConfig.patch_commits} perbaikan)` : appConfig?.latest_commit ? ')' : ''}`
      )
    : L(`Update to v${appConfig?.latest_version || ''}`, `Perbarui ke v${appConfig?.latest_version || ''}`)
  const updateNotesURL =
    isPatchUpdate && appConfig?.commit && appConfig?.latest_commit
      ? `https://github.com/whxxyu/OCI-MonitorAnything/compare/${appConfig.commit}...${appConfig.latest_commit}`
      : appConfig?.release_url || 'https://github.com/whxxyu/OCI-MonitorAnything/releases'

  const renderBadge = (id: NavTab) => {
    if (id === 'security' && activeAlerts > 0) {
      return (
        <span
          className={`px-1.5 py-0.2 rounded-full text-[10px] font-mono font-bold text-white ${
            incidentAlertsCount > 0 ? 'bg-rose-500' : 'bg-sky-500'
          }`}
        >
          {activeAlerts}
        </span>
      )
    }
    if (id === 'pulse' && overview) {
      const ok = nodesOnline === nodesTotal && nodesTotal > 0
      return (
        <span className={`text-[10.5px] font-mono ${ok ? 'text-sky-400' : 'text-amber-400'}`}>
          {nodesOnline}/{nodesTotal}
        </span>
      )
    }
    if (id === 'endpoints' && probesTotal > 0) {
      const ok = probesHealthy === probesTotal
      return (
        <span className={`text-[10.5px] font-mono ${ok ? 'text-[var(--text-muted)]' : 'text-amber-400'}`}>
          {probesHealthy}/{probesTotal}
        </span>
      )
    }
    return null
  }

  const renderSidebarNav = (isCompact: boolean) => (
    <nav className="flex-1 overflow-y-auto px-2.5 py-4 space-y-5">
      {navGroups.map((group, gi) => (
        <div key={group.id} className="space-y-1">
          {isCompact ? (
            gi > 0 && <div className="mx-2 my-2 border-t border-[var(--border-subtle)]" />
          ) : (
            <div className="px-2.5 pb-1 text-[10px] font-mono font-semibold uppercase tracking-[0.14em] text-[var(--text-muted)]">
              {group.label}
            </div>
          )}

          {group.items.map((item) => {
            const active = tab === item.id
            const badge = renderBadge(item.id)
            return (
              <button
                key={item.id}
                onClick={() => navigate(item.id)}
                title={isCompact ? item.label : undefined}
                className={`w-full rounded-xl text-xs font-medium flex items-center cursor-pointer transition-colors ${
                  isCompact ? 'justify-center px-0 py-2.5' : 'justify-between gap-2.5 px-2.5 py-2'
                } ${
                  active
                    ? 'nav-active-pill font-semibold'
                    : 'border border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover-row'
                }`}
              >
                <span className="flex items-center gap-2.5 min-w-0">
                  <span className={active ? 'text-cyan-400 shrink-0' : 'text-[var(--text-muted)] shrink-0'}>
                    {navIcon(item.id, 'h-4 w-4')}
                  </span>
                  {!isCompact && <span className="truncate">{item.label}</span>}
                </span>

                {!isCompact && badge}
              </button>
            )
          })}
        </div>
      ))}
    </nav>
  )

  return (
    <div className="min-h-screen aurora-canvas flex">
      {/* 1. Desktop Collapsible Enterprise Sidebar */}
      <aside
        className={`hidden lg:flex flex-col shrink-0 aurora-sidebar sticky top-0 h-screen transition-[width] duration-150 ${
          collapsed ? 'w-[68px]' : 'w-[244px]'
        }`}
      >
        <div
          className={`h-14 border-b border-[var(--border-subtle)] flex items-center shrink-0 ${
            collapsed ? 'justify-center px-2' : 'justify-between px-4'
          }`}
        >
          <button
            onClick={() => navigate('pulse')}
            className="flex items-center gap-2.5 text-left min-w-0 cursor-pointer"
            title={appName}
          >
            <BrandMark size={30} />
            {!collapsed && (
              <div className="leading-tight min-w-0">
                <div className="text-[13.5px] font-bold tracking-tight text-[var(--text-primary)] truncate">
                  {appName}
                </div>
                <div className="text-[9.5px] font-mono text-sky-400 uppercase tracking-[0.12em] truncate">
                  {L('OCI Control Plane', 'Panel Kontrol OCI')}
                </div>
              </div>
            )}
          </button>

          {!collapsed && (
            <button
              onClick={() => setCollapsed(true)}
              title={L('Collapse Sidebar', 'Perkecil Sidebar')}
              className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-primary)] hover-row cursor-pointer shrink-0"
            >
              <PanelLeftClose className="h-4 w-4" />
            </button>
          )}
        </div>

        {renderSidebarNav(collapsed)}

        {/* Sidebar Footer: Add Server + Fleet Summary */}
        <div className="p-2.5 border-t border-[var(--border-subtle)] shrink-0 space-y-2">
          {collapsed ? (
            <>
              <button
                onClick={() => setAddNodeOpen(true)}
                title={L('Add Server', 'Tambah Server')}
                className="w-full py-2 rounded-xl aurora-elevated flex items-center justify-center text-cyan-400 hover:text-cyan-300 cursor-pointer"
              >
                <PlusCircle className="h-4 w-4" />
              </button>
              <button
                onClick={() => setCollapsed(false)}
                title={L('Expand Sidebar', 'Perluas Sidebar')}
                className="w-full py-2 rounded-xl aurora-elevated flex items-center justify-center text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <PanelLeftOpen className="h-4 w-4" />
              </button>
            </>
          ) : (
            <>
              <button
                onClick={() => setAddNodeOpen(true)}
                className="w-full py-2 px-3 rounded-xl aurora-elevated hover:border-sky-400/35 text-xs font-mono text-[var(--text-secondary)] hover:text-[var(--text-primary)] flex items-center justify-center gap-1.5 cursor-pointer transition-colors"
              >
                <PlusCircle className="h-3.5 w-3.5 text-sky-400" />
                {L('Add Server', 'Tambah Server')}
              </button>
              <div className="aurora-elevated rounded-xl px-3 py-2.5 space-y-1 font-mono text-[11px]">
                <div className="flex items-center justify-between">
                  <span className="inline-flex items-center gap-1.5 text-[var(--text-primary)] font-semibold">
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        nodesOnline === nodesTotal && nodesTotal > 0 ? 'dot-live' : 'bg-amber-400'
                      }`}
                    />
                    {L('Fleet', 'Server')} {nodesOnline}/{nodesTotal}
                  </span>
                  <span className={costMtd > 0.009 ? 'text-rose-400' : 'text-[var(--text-primary)]'}>
                    {fmtMoney(costMtd, currency)}
                  </span>
                </div>
                <div className="flex items-center justify-between text-[10px] text-[var(--text-muted)]">
                  <span className="truncate pr-2">{sidebarLinkLabel}</span>
                  <span className="text-sky-400 shrink-0">{sidebarLinkVal}</span>
                </div>
              </div>
              {appVersion && (
                <div className="px-1 pt-0.5 flex items-center justify-between gap-1 text-[10px] font-mono text-[var(--text-muted)]/85">
                  <div className="flex items-center gap-1.5 min-w-0">
                    <a
                      href="https://github.com/whxxyu/OCI-MonitorAnything/releases"
                      target="_blank"
                      rel="noreferrer"
                      className="hover:text-sky-400 transition-colors truncate"
                      title={L('Installed Hub version & build', 'Versi & build Hub terpasang')}
                    >
                      {appVersion}
                    </a>
                    {appConfig?.update_available && appConfig?.latest_version && (
                      <button
                        type="button"
                        onClick={() => setUpgradeOpen(true)}
                        className="px-1.5 py-0.2 rounded bg-sky-500/20 border border-sky-400/35 text-sky-300 hover:bg-sky-500/30 text-[9.5px] cursor-pointer shrink-0"
                        title={updateTooltip}
                      >
                        {updateShortLabel}
                      </button>
                    )}
                  </div>
                  <span className="opacity-70 shrink-0">whxxyu</span>
                </div>
              )}
            </>
          )}
        </div>
      </aside>

      {/* 2. Mobile Slide-Over Drawer */}
      {drawerOpen && (
        <div className="fixed inset-0 z-50 lg:hidden flex">
          <div className="fixed inset-0 bg-black/65" onClick={() => setDrawerOpen(false)} />
          <aside className="relative z-10 w-[276px] max-w-[85vw] h-full aurora-sidebar flex flex-col">
            <div className="h-14 px-4 border-b border-[var(--border-subtle)] flex items-center justify-between shrink-0">
              <div className="flex items-center gap-2.5 min-w-0">
                <BrandMark size={28} />
                <div className="leading-tight min-w-0">
                  <div className="text-sm font-bold tracking-tight text-[var(--text-primary)] truncate">
                    {appName}
                  </div>
                  <div className="text-[9.5px] font-mono text-cyan-400 uppercase tracking-wider">
                    {L('4 Groups · 10 Modules', '4 Grup · 10 Modul')}
                  </div>
                </div>
              </div>
              <button
                onClick={() => setDrawerOpen(false)}
                aria-label={L('Close menu', 'Tutup menu')}
                className="p-1.5 rounded-lg aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {renderSidebarNav(false)}

            <div className="p-3 border-t border-[var(--border-subtle)] shrink-0 space-y-2">
              <button
                onClick={() => {
                  setDrawerOpen(false)
                  setAddNodeOpen(true)
                }}
                className="w-full py-2 px-3 rounded-xl aurora-elevated text-xs font-mono text-[var(--text-primary)] flex items-center justify-center gap-1.5 cursor-pointer"
              >
                <PlusCircle className="h-3.5 w-3.5 text-sky-400" />
                {L('Add Server', 'Tambah Server')}
              </button>
              <div className="aurora-elevated rounded-xl px-3 py-2.5 flex items-center justify-between font-mono text-[11px]">
                <span className="inline-flex items-center gap-1.5 text-[var(--text-primary)] font-semibold">
                  <span className={`h-1.5 w-1.5 rounded-full ${nodesOnline === nodesTotal && nodesTotal > 0 ? 'dot-live' : 'bg-amber-400'}`} />
                  {L('Fleet', 'Server')} {nodesOnline}/{nodesTotal}
                </span>
                <span className={costMtd > 0.009 ? 'text-rose-400' : 'text-[var(--text-primary)]'}>
                  {fmtMoney(costMtd, currency)}
                </span>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <button
                  onClick={() => {
                    setDrawerOpen(false)
                    setCmdOpen(true)
                  }}
                  className="py-2 px-2.5 rounded-xl aurora-elevated text-[11px] font-mono text-[var(--text-secondary)] hover:text-[var(--text-primary)] flex items-center justify-center gap-1.5 cursor-pointer"
                >
                  <Command className="h-3.5 w-3.5 text-sky-400" />
                  {L('Search', 'Cari')}
                </button>
                <button
                  onClick={() => {
                    setDrawerOpen(false)
                    handleLogout()
                  }}
                  className="py-2 px-2.5 rounded-xl aurora-elevated text-[11px] font-mono text-[var(--text-secondary)] hover:text-rose-400 flex items-center justify-center gap-1.5 cursor-pointer"
                >
                  <LogOut className="h-3.5 w-3.5" />
                  {L('Sign Out', 'Keluar')}
                </button>
              </div>
              <div className="pt-1 text-center text-[10px] font-mono text-[var(--text-muted)]/80 space-x-1.5">
                {appVersion && (
                  <>
                    <a
                      href="https://github.com/whxxyu/OCI-MonitorAnything/releases"
                      target="_blank"
                      rel="noreferrer"
                      className="text-sky-400/90 hover:text-sky-300 transition-colors"
                    >
                      {appVersion}
                    </a>
                    {appConfig?.update_available && appConfig?.latest_version && (
                      <button
                        type="button"
                        onClick={() => {
                          setDrawerOpen(false)
                          setUpgradeOpen(true)
                        }}
                        className="px-1.5 py-0.2 rounded bg-sky-500/20 border border-sky-400/35 text-sky-300 text-[9.5px] cursor-pointer"
                        title={updateTooltip}
                      >
                        {updateShortLabel}
                      </button>
                    )}
                    <span>·</span>
                  </>
                )}
                <span>
                  Powered by{' '}
                  <a
                    href="https://github.com/whxxyu/OCI-MonitorAnything"
                    target="_blank"
                    rel="noreferrer"
                    className="text-[var(--text-secondary)] hover:text-sky-400 transition-colors"
                  >
                    whxxyu
                  </a>
                </span>
              </div>
            </div>
          </aside>
        </div>
      )}

      {/* 3. Right Content Column */}
      <div className="flex-1 min-w-0 flex flex-col min-h-screen">
        <header className="sticky top-0 z-20 h-14 glass-header border-b border-[var(--border-subtle)] px-2.5 sm:px-6 flex items-center justify-between gap-1.5 sm:gap-2.5">
          <div className="flex items-center gap-2 min-w-0">
            <button
              onClick={() => setDrawerOpen(true)}
              aria-label={L('Open navigation', 'Buka navigasi')}
              className="lg:hidden h-8 w-8 rounded-lg ghost-pill flex items-center justify-center text-[var(--text-primary)] shrink-0 cursor-pointer"
            >
              <Menu className="h-4 w-4" />
            </button>

            <span className="lg:hidden shrink-0">
              <BrandMark size={24} />
            </span>

            <div className="min-w-0">
              <div className="flex items-center gap-1.5 text-sm font-semibold text-[var(--text-primary)] min-w-0">
                <span className="hidden sm:inline text-xs font-mono uppercase tracking-wider text-[var(--text-muted)] shrink-0">
                  {meta.groupLabel}
                </span>
                <ChevronRight className="hidden sm:inline h-3.5 w-3.5 text-[var(--text-muted)] shrink-0" />
                <span className="sm:hidden truncate">{meta.shortLabel}</span>
                <span className="hidden sm:inline truncate">{meta.label}</span>
                {appConfig?.demo_mode && (
                  <span className="px-1.5 py-0.5 rounded-md text-[9.5px] sm:text-[10px] font-mono bg-amber-500/12 text-amber-400 border border-amber-500/25 shrink-0">
                    DEMO
                  </span>
                )}
              </div>
              <div className="hidden xl:block text-[11px] text-[var(--text-muted)] truncate">
                {meta.subtitle}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-0.5 sm:gap-1 shrink-0">
            <span
              className={`${appConfig?.demo_mode ? 'hidden sm:inline-flex' : 'inline-flex'} h-8 px-1.5 sm:px-2.5 rounded-lg font-mono text-[11px] text-[var(--text-secondary)] items-center gap-1.5 whitespace-nowrap`}
              title={sseLive ? L('Live SSE telemetry', 'Telemetri SSE langsung') : L('Syncing...', 'Sinkronisasi...')}
            >
              <span className={`h-1.5 w-1.5 rounded-full ${sseLive ? 'dot-live' : 'bg-amber-400'}`} />
              <span className="hidden sm:inline">{sseLive ? L('LIVE', 'AKTIF') : L('SYNC', 'SINKRON')}</span>
            </span>

            <div className="hidden sm:block h-4 w-px bg-[var(--border-subtle)] mx-1" />

            <button
              onClick={() => setCmdOpen(true)}
              className="hidden sm:inline-flex h-8 px-2.5 rounded-lg ghost-pill text-xs font-mono items-center gap-1.5 cursor-pointer"
              title={L('Quick Command (Ctrl+K)', 'Pintasan Cepat (Ctrl+K)')}
            >
              <Command className="h-3.5 w-3.5 text-sky-400" />
              <span>⌘K</span>
            </button>

            <div className="relative" ref={bellRef}>
              <button
                onClick={() => setBellOpen((v) => !v)}
                aria-label={L('Notifications', 'Notifikasi')}
                aria-expanded={bellOpen}
                title={
                  incidentAlertsCount > 0
                    ? L(`${incidentAlertsCount} active alert(s)`, `${incidentAlertsCount} peringatan aktif`)
                    : activeAlerts > 0
                    ? L(`${activeAlerts} unread notice(s)`, `${activeAlerts} notifikasi belum dibaca`)
                    : L('Notifications — all clear', 'Notifikasi — semua aman')
                }
                className={`relative h-8 w-8 rounded-lg flex items-center justify-center cursor-pointer transition-colors ${
                  incidentAlertsCount > 0
                    ? 'bg-rose-500/15 border border-rose-500/35 text-rose-300 hover:bg-rose-500/20'
                    : activeAlerts > 0 || bellOpen
                    ? 'bg-sky-500/15 border border-sky-400/35 text-sky-300 hover:bg-sky-500/20'
                    : 'ghost-pill text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                }`}
              >
                <Bell className="h-3.5 w-3.5" />
                {activeAlerts > 0 && (
                  <span
                    className={`absolute -top-1 -right-1 min-w-[16px] h-4 px-1 rounded-full text-white text-[9.5px] font-mono font-bold flex items-center justify-center ${
                      incidentAlertsCount > 0 ? 'bg-rose-500' : 'bg-sky-500'
                    }`}
                  >
                    {activeAlerts > 9 ? '9+' : activeAlerts}
                  </span>
                )}
              </button>

              <NotificationCenter
                open={bellOpen}
                alerts={overview?.alerts ?? []}
                activeCount={activeAlerts}
                maintenanceCount={overview?.maintenance?.length ?? 0}
                onClose={() => setBellOpen(false)}
                onNavigate={navigate}
                onOpenNode={openNodeModule}
                onUpdated={fetchOverview}
                onNotify={notify}
              />
            </div>

            <button
              onClick={togglePrivacy}
              aria-pressed={masked}
              title={
                masked
                  ? L('Privacy Mode ON — Click to show sensitive data', 'Mode Privasi AKTIF — Klik untuk tampilkan data sensitif')
                  : L('Hide sensitive data (IP, OCID, URL, Email)', 'Sembunyikan data sensitif (IP, OCID, URL, Email)')
              }
              className={`h-8 w-8 rounded-lg flex items-center justify-center cursor-pointer transition-colors ${
                masked
                  ? 'bg-amber-500/15 border border-amber-500/35 text-amber-300 hover:bg-amber-500/20'
                  : 'ghost-pill text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
              }`}
            >
              {masked ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
            </button>

            <button
              onClick={() => setLang(lang === 'en' ? 'id' : 'en')}
              title={L('Switch language (EN / ID)', 'Ganti bahasa (ID / EN)')}
              className="h-8 px-1.5 sm:px-2 rounded-lg ghost-pill text-[11px] font-mono font-semibold inline-flex items-center gap-1 cursor-pointer"
            >
              <Languages className="hidden sm:inline h-3.5 w-3.5 text-sky-400" />
              {lang.toUpperCase()}
            </button>

            <button
              onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
              title={L('Toggle theme', 'Ubah tema')}
              className="h-8 w-8 rounded-lg ghost-pill flex items-center justify-center cursor-pointer"
            >
              {theme === 'dark' ? <Sun className="h-3.5 w-3.5" /> : <Moon className="h-3.5 w-3.5" />}
            </button>

            <button
              onClick={handleLogout}
              title={L('Sign Out', 'Keluar')}
              className="hidden sm:flex h-8 w-8 rounded-lg ghost-pill items-center justify-center hover:text-rose-400 cursor-pointer"
            >
              <LogOut className="h-3.5 w-3.5" />
            </button>
          </div>
        </header>

        <main className="flex-1 w-full max-w-[1360px] mx-auto px-4 sm:px-6 py-5 sm:py-6 pb-24 lg:pb-6">
          {!overview ? (
            <div className="py-20 text-center font-mono text-xs text-[var(--text-muted)]">
              {L('Loading Oracle Cloud Control Plane...', 'Memuat Panel Kontrol Oracle Cloud...')}
            </div>
          ) : tab === 'pulse' ? (
            <PulseView
              data={overview}
              demoMode={Boolean(appConfig?.demo_mode)}
              telegramConfigured={tgConfigured}
              onOpenNode={(target, id) => openNodeModule(target, id)}
              onNavigate={navigate}
              onQuickDigest={() => handleRunGlobalAction('digest')}
              onShareCard={() => setShareCardOpen(true)}
              onAddNode={() => setAddNodeOpen(true)}
              onUpdated={fetchOverview}
              onNotify={notify}
              onServerDeleted={handleServerDeleted}
              digestBusy={digestBusy}
            />
          ) : (
            <Suspense
              fallback={
                <div className="py-16 text-center font-mono text-xs text-[var(--text-muted)]">
                  {L('Loading module...', 'Memuat modul...')}
                </div>
              }
            >
              {tab === 'endpoints' ? (
                <AppsEdgeView
                  nodes={overview.nodes}
                  probes={overview.probes}
                  onOpenLogs={(nodeId, unit) => openNodeModule('services', nodeId, unit)}
                  onUpdated={fetchOverview}
                />
              ) : tab === 'network' ? (
                <NetworkMeshView
                  nodes={overview.nodes}
                  interconnect={overview.interconnect}
                  selectedNodeId={selectedNodeId}
                  onSelectNode={setSelectedNodeId}
                  onAddNode={() => setAddNodeOpen(true)}
                />
              ) : tab === 'compute' ? (
                <ComputeView
                  nodes={overview.nodes}
                  activeTab={computeTab}
                  onChangeTab={(next) => {
                    setComputeTab(next)
                    if (next !== 'compare') setSelectedNodeId(next)
                  }}
                  onOpenUnitLogs={(nodeId, unit) => openNodeModule('services', nodeId, unit)}
                />
              ) : tab === 'services' ? (
                <ServicesView
                  nodes={overview.nodes}
                  selectedNodeId={selectedNodeId}
                  onSelectNode={setSelectedNodeId}
                  initialUnit={selectedLogUnit}
                />
              ) : tab === 'storage' ? (
                <StorageView
                  nodes={overview.nodes}
                  activeTab={storageTab}
                  onChangeTab={(next) => {
                    setStorageTab(next)
                    if (next !== 'compare') setSelectedNodeId(next)
                  }}
                />
              ) : tab === 'finops' ? (
                <FinOpsView
                  nodes={overview.nodes}
                  appConfig={appConfig}
                  onRefreshed={async () => {
                    await fetchOverview()
                    await onRefreshConfig()
                  }}
                  onSyncAll={() => handleRunGlobalAction('sync_all')}
                />
              ) : tab === 'runbooks' ? (
                <RunbooksView
                  nodes={overview.nodes}
                  botUsername={appConfig?.bot_username || ''}
                  telegramConfigured={tgConfigured}
                  telegramEnabled={tgEnabled}
                  onUpdated={fetchOverview}
                  onNotify={notify}
                  onServerDeleted={handleServerDeleted}
                  reconnectedNotice={reconnectedNotice}
                  onDismissReconnected={() => setReconnectedNotice(null)}
                  onOpenUnitLogs={(nodeId, unit) => openNodeModule('services', nodeId, unit)}
                />
              ) : tab === 'settings' ? (
                <SettingsView
                  appConfig={appConfig}
                  onRefreshConfig={onRefreshConfig}
                  onUpdated={fetchOverview}
                  onNavigate={navigate}
                  onNotify={notify}
                  onOpenUpgrade={() => setUpgradeOpen(true)}
                />
              ) : (
                <SecurityAuditView
                  nodes={overview.nodes}
                  alerts={overview.alerts}
                  maintenance={overview.maintenance}
                  incidentMetrics={overview.incident_metrics}
                  selectedNodeId={selectedNodeId}
                  onSelectNode={setSelectedNodeId}
                  onUpdated={fetchOverview}
                  onNotify={notify}
                  onOpenNetwork={() => navigate('network')}
                />
              )}
            </Suspense>
          )}
        </main>

        <footer className="hidden lg:flex max-w-[1360px] w-full mx-auto px-6 py-3.5 border-t border-[var(--border-subtle)] items-center justify-between gap-2 text-[11px] font-mono text-[var(--text-muted)]">
          <span className="flex items-center gap-1.5 flex-wrap">
            <span>{appName}</span>
            {appVersion && (
              <a
                href="https://github.com/whxxyu/OCI-MonitorAnything/releases"
                target="_blank"
                rel="noreferrer"
                className="px-1.5 py-0.5 rounded bg-sky-500/10 border border-sky-500/20 text-sky-400 hover:text-sky-300 text-[10px] transition-colors"
                title={L('View releases on GitHub', 'Lihat rilis di GitHub')}
              >
                {appVersion}
              </a>
            )}
            {appConfig?.update_available && appConfig?.latest_version && (
              <button
                type="button"
                onClick={() => setUpgradeOpen(true)}
                className="px-2 py-0.5 rounded bg-sky-500/18 border border-sky-400/35 text-sky-300 hover:bg-sky-500/28 text-[10px] inline-flex items-center gap-1 cursor-pointer transition-colors"
                title={updateTooltip}
              >
                <Sparkles className="h-3 w-3" />
                {updateFullLabel}
              </button>
            )}
            <span>·</span>
            <span>{L('Oracle Cloud Control Plane', 'Panel Kontrol Oracle Cloud')}</span>
            <span>·</span>
            <span>
              Powered by{' '}
              <a
                href="https://github.com/whxxyu/OCI-MonitorAnything"
                target="_blank"
                rel="noreferrer"
                className="text-[var(--text-secondary)] hover:text-sky-400 transition-colors"
              >
                whxxyu
              </a>
            </span>
          </span>
          <button
            onClick={() => setCmdOpen(true)}
            className="hover:text-[var(--text-primary)] cursor-pointer shrink-0"
          >
            {L('Press ⌘K for Quick Commands', 'Tekan ⌘K untuk Pintasan Cepat')}
          </button>
        </footer>
      </div>

      {/* 4. Mobile Thumb-Friendly Frosted Bottom Dock */}
      <nav className="fixed bottom-0 inset-x-0 z-30 lg:hidden glass-header border-t border-[var(--border-subtle)] px-2 pt-1.5 pb-safe">
        <div className="grid grid-cols-5 gap-1">
          {MOBILE_PRIMARY_TABS.map((id) => {
            const m = getNavMeta(id, lang)
            const active = tab === id
            return (
              <button
                key={id}
                onClick={() => navigate(id)}
                className={`relative py-1.5 rounded-xl flex flex-col items-center justify-center gap-0.5 text-[10px] font-medium cursor-pointer transition-colors ${
                  active ? 'text-sky-400 font-semibold' : 'text-[var(--text-muted)]'
                }`}
              >
                {active && (
                  <span
                    className="absolute -top-1.5 left-1/2 -translate-x-1/2 w-6 h-[2px] rounded-full"
                    style={{ background: 'linear-gradient(90deg, #e2e8f0, #38bdf8)' }}
                  />
                )}
                {navIcon(id, 'h-4 w-4')}
                <span className="truncate">{m.shortLabel}</span>
              </button>
            )
          })}

          <button
            onClick={() => setDrawerOpen(true)}
            className={`relative py-1.5 rounded-xl flex flex-col items-center justify-center gap-0.5 text-[10px] font-medium cursor-pointer transition-colors ${
              isDrawerRouteActive ? 'text-sky-400 font-semibold' : 'text-[var(--text-muted)]'
            }`}
          >
            {isDrawerRouteActive && (
              <span
                className="absolute -top-1.5 left-1/2 -translate-x-1/2 w-6 h-[2px] rounded-full"
                style={{ background: 'linear-gradient(90deg, #e2e8f0, #38bdf8)' }}
              />
            )}
            <LayoutGrid className="h-4 w-4" />
            <span>Menu</span>
            {activeAlerts > 0 && (
              <span
                className={`absolute top-0.5 right-3 h-2 w-2 rounded-full ${
                  incidentAlertsCount > 0 ? 'bg-rose-500' : 'bg-sky-400'
                }`}
              />
            )}
          </button>
        </div>
      </nav>

      {/* Semantic Floating Toast (top-right on desktop, above bottom dock on mobile) */}
      {globalToast && (() => {
        const tone = globalToast.tone
        const Icon =
          tone === 'error'
            ? AlertCircle
            : tone === 'warning'
            ? AlertTriangle
            : tone === 'success'
            ? CheckCircle2
            : Info
        const toneStyles =
          tone === 'error'
            ? {
                border: 'border-rose-500/40',
                iconWrap: 'bg-rose-500/15 text-rose-400',
                bar: 'bg-rose-500/80',
              }
            : tone === 'warning'
            ? {
                border: 'border-amber-500/40',
                iconWrap: 'bg-amber-500/15 text-amber-400',
                bar: 'bg-amber-400/80',
              }
            : tone === 'success'
            ? {
                border: 'border-emerald-500/35',
                iconWrap: 'bg-emerald-500/15 text-emerald-400',
                bar: 'bg-emerald-400/80',
              }
            : {
                border: 'border-sky-400/35',
                iconWrap: 'bg-sky-500/15 text-sky-400',
                bar: 'bg-sky-400/80',
              }
        return (
          <div
            key={globalToast.id}
            role={tone === 'error' ? 'alert' : 'status'}
            aria-live={tone === 'error' ? 'assertive' : 'polite'}
            className="toast-enter fixed bottom-[76px] lg:bottom-auto lg:top-[68px] inset-x-3 lg:inset-x-auto lg:right-5 mx-auto lg:mx-0 max-w-md lg:w-[360px] z-50 pointer-events-auto"
          >
            <div className={`aurora-overlay rounded-2xl overflow-hidden border ${toneStyles.border} shadow-2xl shadow-black/60`}>
              <div className="px-3.5 py-2.5 flex items-center gap-2.5">
                <div className={`h-7 w-7 rounded-lg flex items-center justify-center shrink-0 ${toneStyles.iconWrap}`}>
                  <Icon className="h-4 w-4" />
                </div>
                <span className="flex-1 min-w-0 text-[12.5px] font-medium text-[var(--text-primary)] leading-snug break-words line-clamp-3">
                  {globalToast.msg}
                </span>
                <button
                  type="button"
                  onClick={() => {
                    if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current)
                    setGlobalToast(null)
                  }}
                  aria-label={L('Dismiss notification', 'Tutup notifikasi')}
                  className="h-6 w-6 rounded-md ghost-pill flex items-center justify-center text-[var(--text-muted)] hover:text-[var(--text-primary)] shrink-0 cursor-pointer"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
              <div className="h-[2px] w-full bg-slate-500/10">
                <div
                  className={`h-full w-full toast-progress ${toneStyles.bar}`}
                  style={{ animationDuration: `${globalToast.durationMs}ms` }}
                />
              </div>
            </div>
          </div>
        )
      })()}

      {cmdOpen && (
        <Suspense fallback={null}>
          <CommandPalette
            open={cmdOpen}
            nodes={overview?.nodes ?? []}
            botUsername={appConfig?.bot_username || ''}
            onClose={() => setCmdOpen(false)}
            onNavigate={navigate}
            onOpenNode={(target, id) => openNodeModule(target, id)}
            onRunAction={handleRunGlobalAction}
          />
        </Suspense>
      )}

      {addNodeOpen && (
        <Suspense fallback={null}>
          <AddNodeModal
            open={addNodeOpen}
            nodes={overview?.nodes ?? []}
            onClose={() => setAddNodeOpen(false)}
            onServerConnected={(n) => {
              recentlyDeletedRef.current.delete(n.id)
              setReconnectedNotice((cur) => (cur?.nodeId === n.id ? null : cur))
              notify(
                L(
                  `New server "${n.id}" connected (${n.region || 'OCI'}).`,
                  `Server baru "${n.id}" berhasil terhubung (${n.region || 'OCI'}).`
                )
              )
            }}
          />
        </Suspense>
      )}
      {shareCardOpen && overview && (
        <Suspense fallback={null}>
          <ShareCardModal
            open={shareCardOpen}
            data={overview}
            appName={appName}
            appVersion={appVersion}
            onClose={() => setShareCardOpen(false)}
            onNotify={notify}
          />
        </Suspense>
      )}

      {upgradeOpen && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => setUpgradeOpen(false)}
        >
          <div
            className="aurora-overlay rounded-2xl w-full max-w-lg max-h-[90vh] overflow-y-auto p-5 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-2">
              <div className="flex items-center gap-2.5">
                <div className="h-8 w-8 rounded-xl bg-sky-500/15 border border-sky-400/30 flex items-center justify-center text-sky-400">
                  <Sparkles className="h-4 w-4" />
                </div>
                <div>
                  <h3 className="text-sm sm:text-base font-bold text-[var(--text-primary)]">
                    {isPatchUpdate
                      ? L(
                          `Patch Update Available: v${appConfig?.latest_version || ''}`,
                          `Pembaruan Patch Tersedia: v${appConfig?.latest_version || ''}`
                        )
                      : L(
                          `Update Available: v${appConfig?.latest_version || ''}`,
                          `Pembaruan Tersedia: v${appConfig?.latest_version || ''}`
                        )}
                  </h3>
                  <p className="text-[11px] font-mono text-[var(--text-muted)]">
                    {isPatchUpdate && appConfig?.latest_commit ? (
                      <>
                        {L('Installed:', 'Terpasang:')} {appVersion} → {`v${appConfig.latest_version} (${appConfig.latest_commit})`}
                        {appConfig.patch_commits
                          ? L(
                              ` · +${appConfig.patch_commits} ${appConfig.patch_commits === 1 ? 'commit' : 'commits'}`,
                              ` · +${appConfig.patch_commits} perbaikan`
                            )
                          : ''}
                      </>
                    ) : (
                      <>
                        {L('Installed:', 'Terpasang:')} {appVersion}
                      </>
                    )}
                  </p>
                </div>
              </div>
              <button
                onClick={() => setUpgradeOpen(false)}
                className="p-1 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-3">
              <div className="aurora-elevated rounded-xl p-3 space-y-1.5">
                <div className="flex items-center justify-between text-[11px] font-mono">
                  <span className="text-[var(--text-secondary)]">Native (systemd)</span>
                  <button
                    type="button"
                    onClick={() => {
                      navigator.clipboard?.writeText(
                        'curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh | sudo bash -s -- --upgrade'
                      )
                      setCopiedUpgrade('native')
                      setTimeout(() => setCopiedUpgrade(null), 1600)
                    }}
                    className="text-sky-400 hover:text-sky-300 inline-flex items-center gap-1 cursor-pointer"
                  >
                    {copiedUpgrade === 'native' ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                    {copiedUpgrade === 'native' ? L('Copied', 'Tersalin') : L('Copy', 'Salin')}
                  </button>
                </div>
                <pre className="text-[11px] font-mono text-slate-300 bg-[#050710] rounded-lg p-2.5 overflow-x-auto">
                  curl -fsSL https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/scripts/install.sh | sudo bash -s -- --upgrade
                </pre>
              </div>

              <div className="aurora-elevated rounded-xl p-3 space-y-1.5">
                <div className="flex items-center justify-between text-[11px] font-mono">
                  <span className="text-[var(--text-secondary)]">Docker Compose</span>
                  <button
                    type="button"
                    onClick={() => {
                      navigator.clipboard?.writeText('docker compose pull && docker compose up -d')
                      setCopiedUpgrade('docker')
                      setTimeout(() => setCopiedUpgrade(null), 1600)
                    }}
                    className="text-sky-400 hover:text-sky-300 inline-flex items-center gap-1 cursor-pointer"
                  >
                    {copiedUpgrade === 'docker' ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                    {copiedUpgrade === 'docker' ? L('Copied', 'Tersalin') : L('Copy', 'Salin')}
                  </button>
                </div>
                <pre className="text-[11px] font-mono text-slate-300 bg-[#050710] rounded-lg p-2.5 overflow-x-auto">
                  docker compose pull && docker compose up -d
                </pre>
              </div>
            </div>

            <div className="flex items-center justify-between gap-2 pt-1">
              <a
                href={updateNotesURL}
                target="_blank"
                rel="noreferrer"
                className="text-xs font-mono text-sky-400 hover:text-sky-300 inline-flex items-center gap-1"
              >
                {isPatchUpdate && appConfig?.commit && appConfig?.latest_commit
                  ? L('View Patch Changes', 'Lihat Perubahan Patch')
                  : L('View Release Notes', 'Lihat Catatan Rilis')}{' '}
                <ExternalLink className="h-3.5 w-3.5" />
              </a>
              <button
                type="button"
                onClick={() => setUpgradeOpen(false)}
                className="px-4 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-primary)] cursor-pointer"
              >
                {L('Close', 'Tutup')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
