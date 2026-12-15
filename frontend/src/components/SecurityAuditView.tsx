import React, { useEffect, useMemo, useState } from 'react'
import QRCode from 'qrcode'
import {
  ArrowRight,
  Bell,
  BellOff,
  Check,
  CheckCircle2,
  ClipboardList,
  Clock,
  Copy,
  Globe,
  KeyRound,
  RefreshCw,
  Search,
  Shield,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Users,
  X,
} from 'lucide-react'
import type { AlertRecord, AuditRecord, IncidentMetrics, MaintenanceWindow, OverviewNode } from '../types'
import { api } from '../lib/api'
import { fmtDateTime, fmtRelative } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'

interface SecurityAuditViewProps {
  nodes: OverviewNode[]
  alerts: AlertRecord[]
  maintenance?: MaintenanceWindow[]
  incidentMetrics?: IncidentMetrics
  selectedNodeId: string
  onSelectNode: (id: string) => void
  onUpdated: () => void
  onNotify?: (msg: string) => void
  onOpenNetwork: () => void
}

function isPublicBind(addr: string): boolean {
  const a = (addr || '').trim()
  return a === '0.0.0.0' || a === '*' || a === '::' || a === '[::]'
}

function fmtAlertDuration(startTs: number, resolvedTs: number | null | undefined, L: (en: string, id: string) => string): string {
  if (!resolvedTs || resolvedTs < startTs) return ''
  const sec = Math.max(1, resolvedTs - startTs)
  if (sec < 60) return `${sec} ${L('sec', 'dtk')}`
  const mins = Math.floor(sec / 60)
  const rem = sec % 60
  if (mins < 60) return rem > 0 ? `${mins} ${L('min', 'mnt')} ${rem} ${L('sec', 'dtk')}` : `${mins} ${L('min', 'mnt')}`
  const hrs = Math.floor(mins / 60)
  const rmins = mins % 60
  return rmins > 0 ? `${hrs} ${L('hr', 'jam')} ${rmins} ${L('min', 'mnt')}` : `${hrs} ${L('hr', 'jam')}`
}

function formatPastDetail(detail: string): string {
  return detail
    .replace(/\bsaat ini\b/gi, 'sempat')
    .replace(/\bstate is\b/gi, 'was')
}

function maskDetailIPs(detail: string, masked: boolean): string {
  if (!detail || !masked) return detail
  return detail
    .replace(/\b\d{1,3}(?:\.\d{1,3}){3}\b/g, '•••.•••.•••.•••')
    .replace(/\b(?:[0-9a-fA-F]{1,4}:){2,}[0-9a-fA-F:]+\b/g, '••••:••••:••••')
}

function fmtSecondsHuman(sec: number, L: (en: string, id: string) => string): string {
  if (!sec || sec <= 0) return '—'
  if (sec < 60) return `${sec}${L('s', 'd')}`
  const mins = Math.floor(sec / 60)
  const rem = sec % 60
  if (mins < 60) return rem > 0 ? `${mins}${L('m', 'm')} ${rem}${L('s', 'd')}` : `${mins}${L('m', 'm')}`
  const hrs = Math.floor(mins / 60)
  const rmins = mins % 60
  return rmins > 0 ? `${hrs}${L('h', 'j')} ${rmins}${L('m', 'm')}` : `${hrs}${L('h', 'j')}`
}

export const SecurityAuditView: React.FC<SecurityAuditViewProps> = ({
  nodes,
  alerts,
  maintenance = [],
  incidentMetrics,
  selectedNodeId,
  onSelectNode,
  onUpdated,
  onNotify,
  onOpenNetwork,
}) => {
  const { L } = useI18n()
  const { masked, maskIP, maskTarget } = usePrivacy()
  const activeId = selectedNodeId || nodes[0]?.id || ''
  const secNode = nodes.find((n) => n.id === activeId) || nodes[0]
  const sec = secNode?.live?.security

  const [alertFilter, setAlertFilter] = useState<'active' | 'resolved' | 'all'>('active')
  const [confirmClear, setConfirmClear] = useState(false)
  const [clearingResolved, setClearingResolved] = useState(false)
  const [maintOpen, setMaintOpen] = useState(false)
  const [maintScope, setMaintScope] = useState('all')
  const [maintMins, setMaintMins] = useState(60)
  const [maintReason, setMaintReason] = useState('')
  const [maintBusy, setMaintBusy] = useState(false)
  const [audit, setAudit] = useState<AuditRecord[]>([])
  const [auditLoading, setAuditLoading] = useState(false)
  const [auditSearch, setAuditSearch] = useState('')

  // 2FA (TOTP) state
  const [twoFAEnabled, setTwoFAEnabled] = useState(false)
  const [twoFADemo, setTwoFADemo] = useState(false)
  const [twoFAModal, setTwoFAModal] = useState<'none' | 'setup' | 'disable'>('none')
  const [twoFASecret, setTwoFASecret] = useState('')
  const [twoFAQR, setTwoFAQR] = useState('')
  const [twoFACode, setTwoFACode] = useState('')
  const [twoFAPass, setTwoFAPass] = useState('')
  const [twoFABusy, setTwoFABusy] = useState(false)
  const [twoFAErr, setTwoFAErr] = useState('')
  const [twoFAMsg, setTwoFAMsg] = useState('')
  const [copiedSecret, setCopiedSecret] = useState(false)

  const load2FA = async () => {
    try {
      const r = await api.twoFAStatus()
      setTwoFAEnabled(Boolean(r.enabled))
      setTwoFADemo(Boolean(r.demo_mode))
    } catch {
      // ignore
    }
  }

  const start2FASetup = async () => {
    setTwoFAErr('')
    setTwoFAMsg('')
    setTwoFACode('')
    setTwoFABusy(true)
    try {
      const res = await api.twoFASetup()
      setTwoFASecret(res.secret)
      const dataUrl = await QRCode.toDataURL(res.otpauth_uri, {
        width: 200,
        margin: 2,
        color: { dark: '#0b0f17', light: '#ffffff' },
      })
      setTwoFAQR(dataUrl)
      setTwoFAModal('setup')
    } catch (err) {
      setTwoFAErr(err instanceof Error ? err.message : L('Failed to start 2FA setup', 'Gagal memulai pengaturan 2FA'))
    } finally {
      setTwoFABusy(false)
    }
  }

  const confirm2FAEnable = async (e: React.FormEvent) => {
    e.preventDefault()
    setTwoFAErr('')
    setTwoFABusy(true)
    try {
      const res = await api.twoFAEnable(twoFACode.trim())
      setTwoFAEnabled(Boolean(res.enabled))
      setTwoFAMsg(res.message || L('2FA enabled successfully.', '2FA berhasil diaktifkan.'))
      setTwoFAModal('none')
      setTwoFACode('')
      loadAudit()
    } catch (err) {
      setTwoFAErr(err instanceof Error ? err.message : L('Verification failed', 'Verifikasi gagal'))
    } finally {
      setTwoFABusy(false)
    }
  }

  const confirm2FADisable = async (e: React.FormEvent) => {
    e.preventDefault()
    setTwoFAErr('')
    setTwoFABusy(true)
    try {
      const res = await api.twoFADisable(twoFAPass, twoFACode.trim())
      setTwoFAEnabled(Boolean(res.enabled))
      setTwoFAMsg(res.message || L('2FA disabled.', '2FA berhasil dinonaktifkan.'))
      setTwoFAModal('none')
      setTwoFAPass('')
      setTwoFACode('')
      loadAudit()
    } catch (err) {
      setTwoFAErr(err instanceof Error ? err.message : L('Failed to disable 2FA', 'Gagal menonaktifkan 2FA'))
    } finally {
      setTwoFABusy(false)
    }
  }

  const copySecret = () => {
    if (!twoFASecret) return
    navigator.clipboard?.writeText(twoFASecret)
    setCopiedSecret(true)
    setTimeout(() => setCopiedSecret(false), 1600)
  }

  const loadAudit = async () => {
    setAuditLoading(true)
    try {
      const r = await api.audit()
      setAudit(r.audit || [])
    } catch {
      // ignore
    } finally {
      setAuditLoading(false)
    }
  }

  useEffect(() => {
    loadAudit()
    load2FA()
  }, [])

  const totalActiveSSH = nodes.reduce((acc, n) => acc + (n.live?.security?.active_ssh.length ?? 0), 0)
  const totalFailedSSH = nodes.reduce((acc, n) => acc + (n.live?.security?.failed_ssh_24h ?? 0), 0)
  const totalBanned = nodes.reduce((acc, n) => acc + (n.live?.security?.fail2ban_banned ?? 0), 0)
  const activeIncidents = alerts.filter((a) => a.status !== 'resolved').length
  const realActiveAlerts = alerts.filter(
    (a) => a.status !== 'resolved' && a.severity !== 'info' && a.source !== 'ssh-watchdog'
  ).length
  const resolvedCount = alerts.length - activeIncidents
  const anyReboot = nodes.some((n) => n.live?.security?.reboot_required)

  const handleStartMaintenance = async (e: React.FormEvent) => {
    e.preventDefault()
    setMaintBusy(true)
    try {
      const res = await api.createMaintenance({
        scope: maintScope,
        duration_minutes: maintMins,
        reason: maintReason.trim(),
      })
      setMaintOpen(false)
      setMaintReason('')
      onNotify?.(res.message || L('Maintenance silence started.', 'Mode maintenance aktif.'))
      onUpdated()
      loadAudit()
    } catch (err) {
      onNotify?.(err instanceof Error ? err.message : L('Failed to start maintenance', 'Gagal memulai mode maintenance'))
    } finally {
      setMaintBusy(false)
    }
  }

  const handleEndMaintenance = async (id: number) => {
    try {
      const res = await api.deleteMaintenance(id)
      onNotify?.(res.message || L('Maintenance silence ended.', 'Mode maintenance diakhiri.'))
      onUpdated()
      loadAudit()
    } catch (err) {
      onNotify?.(err instanceof Error ? err.message : L('Failed to end maintenance', 'Gagal mengakhiri maintenance'))
    }
  }

  const handleClearResolved = async () => {
    setClearingResolved(true)
    try {
      await api.clearResolvedAlerts()
      setConfirmClear(false)
      onUpdated()
      loadAudit()
    } finally {
      setClearingResolved(false)
    }
  }

  const filteredAlerts = useMemo(
    () =>
      alerts.filter((a) => {
        if (alertFilter === 'active') return a.status !== 'resolved'
        if (alertFilter === 'resolved') return a.status === 'resolved'
        return true
      }),
    [alerts, alertFilter]
  )

  const filteredAudit = useMemo(() => {
    const q = auditSearch.trim().toLowerCase()
    return audit.filter(
      (a) =>
        !q ||
        a.action.toLowerCase().includes(q) ||
        a.actor.toLowerCase().includes(q) ||
        a.target.toLowerCase().includes(q) ||
        (a.ip || '').toLowerCase().includes(q)
    )
  }, [audit, auditSearch])

  const publicPorts = (sec?.listening_ports ?? []).filter((p) => isPublicBind(p.address))

  return (
    <div className="space-y-6">
      {/* 1. Fleet Security Posture Machined KPI Rail */}
      <section className="aurora-card rounded-2xl grid grid-cols-2 lg:grid-cols-5 overflow-hidden">
        <div className="p-4 border-b border-r lg:border-b-0 border-[var(--border-subtle)]">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Active Alerts', 'Peringatan Aktif')}
          </div>
          <div
            className={`text-xl font-bold font-mono mt-1 tabular ${
              realActiveAlerts > 0 ? 'text-amber-400' : 'text-[var(--text-primary)]'
            }`}
          >
            {realActiveAlerts}
          </div>
        </div>
        <div className="p-4 border-b lg:border-b-0 lg:border-r border-[var(--border-subtle)]">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Active SSH Sessions', 'Sesi SSH Aktif')}
          </div>
          <div className="text-xl font-bold font-mono text-[var(--text-primary)] mt-1 tabular">
            {totalActiveSSH}
          </div>
        </div>
        <div className="p-4 border-b border-r lg:border-b-0 border-[var(--border-subtle)]">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Failed SSH (24h)', 'SSH Gagal 24 Jam')}
          </div>
          <div
            className={`text-xl font-bold font-mono mt-1 tabular ${
              totalFailedSSH > 50 ? 'text-amber-400' : 'text-sky-400'
            }`}
          >
            {totalFailedSSH}
          </div>
        </div>
        <div className="p-4 border-b lg:border-b-0 lg:border-r border-[var(--border-subtle)]">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Fail2ban Banned', 'Blokir Fail2ban')}
          </div>
          <div className="text-xl font-bold font-mono text-sky-300 mt-1 tabular">{totalBanned}</div>
        </div>
        <div className="p-4 col-span-2 lg:col-span-1">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Reboot Status', 'Status Reboot')}
          </div>
          <div
            className={`text-sm font-bold font-mono mt-2 ${
              anyReboot ? 'text-amber-400' : 'text-sky-300'
            }`}
          >
            {anyReboot ? L('REQUIRED', 'DIPERLUKAN') : L('CLEAN', 'AMAN')}
          </div>
        </div>
      </section>

      {/* 1b. Two-Factor Authentication (TOTP 2FA) */}
      <section className="aurora-card rounded-2xl p-5 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-semibold text-[var(--text-primary)] flex items-center gap-2">
              <KeyRound className="h-4 w-4 text-sky-400" />
              {L('Two-Factor Authentication (2FA)', 'Autentikasi Dua Faktor (2FA)')}
            </h3>
            <span
              className={`px-2 py-0.5 rounded-full text-[10.5px] font-mono border ${
                twoFAEnabled
                  ? 'bg-sky-400/12 border-sky-400/30 text-sky-300'
                  : 'bg-slate-500/10 border-slate-500/25 text-[var(--text-muted)]'
              }`}
            >
              {twoFAEnabled ? L('ENABLED', 'AKTIF') : L('NOT ENABLED', 'BELUM AKTIF')}
            </span>
          </div>
          <p className="text-xs text-[var(--text-muted)] leading-relaxed">
            {L(
              'Protect web logins with a 6-digit TOTP code (Google Authenticator, Authy, Bitwarden, Apple Passwords). Lost your phone? Recover via CLI:',
              'Lindungi login web dengan kode 6 digit TOTP (Google Authenticator, Authy, Bitwarden, Apple Passwords). HP hilang? Pulihkan via CLI:'
            )}{' '}
            <code className="font-mono text-[11px] text-[var(--text-secondary)]">oci-ma-hub --reset-2fa</code>
          </p>
          {twoFAMsg && (
            <div className="text-xs font-mono text-sky-300 pt-1">{twoFAMsg}</div>
          )}
        </div>

        <div className="shrink-0">
          {twoFAEnabled ? (
            <button
              onClick={() => {
                setTwoFAErr('')
                setTwoFAPass('')
                setTwoFACode('')
                setTwoFAModal('disable')
              }}
              className="w-full sm:w-auto px-3.5 py-2 rounded-xl text-xs font-mono bg-rose-500/12 border border-rose-500/30 text-rose-300 hover:bg-rose-500/20 inline-flex items-center justify-center gap-1.5 cursor-pointer transition-colors"
            >
              <ShieldAlert className="h-3.5 w-3.5" />
              {L('Disable 2FA', 'Nonaktifkan 2FA')}
            </button>
          ) : (
            <button
              onClick={start2FASetup}
              disabled={twoFABusy}
              className="w-full sm:w-auto px-4 py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50"
            >
              <ShieldCheck className="h-3.5 w-3.5" />
              {twoFABusy ? L('Generating...', 'Menyiapkan...') : L('Enable 2FA', 'Aktifkan 2FA')}
            </button>
          )}
        </div>
      </section>

      {/* 2. Alert Engine, MTTR Analytics & Maintenance Silence */}
      <section className="aurora-card rounded-2xl p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-sm font-semibold text-[var(--text-primary)] flex items-center gap-2">
              <Bell className="h-4 w-4 text-sky-400" />
              {L('Incident Timeline & Alerts', 'Riwayat Insiden & Alert')}
            </h3>
            <p className="text-xs font-mono text-[var(--text-muted)] mt-0.5">
              {L(
                'Monitored: Spend >$0 · Offline · RAM/Disk · Service/Docker · SSL · Idle · SSH',
                'Dipantau: Biaya >$0 · Offline · RAM/Disk · Layanan/Docker · SSL · Idle · SSH'
              )}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setMaintOpen((v) => !v)}
              className={`px-2.5 py-1.5 rounded-lg text-[11px] font-mono inline-flex items-center gap-1.5 border cursor-pointer transition-colors ${
                maintenance.length > 0 || maintOpen
                  ? 'bg-amber-500/15 border-amber-500/35 text-amber-300'
                  : 'aurora-elevated border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-sky-300'
              }`}
            >
              <BellOff className="h-3 w-3" />
              {L('Silence / Maintenance', 'Mode Senyap')}
            </button>

            <div className="inline-flex p-0.5 rounded-lg aurora-elevated text-[11px] font-mono">
              {(
                [
                  ['active', `${L('Active', 'Aktif')} (${activeIncidents})`],
                  ['resolved', `${L('Resolved', 'Teratasi')} (${resolvedCount})`],
                  ['all', `${L('All', 'Semua')} (${alerts.length})`],
                ] as const
              ).map(([k, lbl]) => (
                <button
                  key={k}
                  onClick={() => setAlertFilter(k)}
                  className={`px-2.5 py-1 rounded-md cursor-pointer whitespace-nowrap ${
                    alertFilter === k ? 'subtab-active' : 'text-[var(--text-secondary)]'
                  }`}
                >
                  {lbl}
                </button>
              ))}
            </div>

            {resolvedCount > 0 && alertFilter !== 'active' && (
              <button
                onClick={() => setConfirmClear(true)}
                disabled={clearingResolved}
                title={L('Clear resolved alert history', 'Bersihkan riwayat peringatan yang sudah teratasi')}
                className="px-2.5 py-1.5 rounded-lg text-[11px] font-mono font-medium bg-rose-500/12 border border-rose-500/30 text-rose-300 hover:bg-rose-500/20 hover:border-rose-400/45 inline-flex items-center gap-1.5 cursor-pointer disabled:opacity-50 transition-colors"
              >
                <Trash2 className="h-3 w-3" />
                {L('Clear', 'Bersihkan')}
              </button>
            )}
          </div>
        </div>

        {/* MTTR & Incident Reliability Rail */}
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5 font-mono">
          <div className="aurora-elevated rounded-xl px-3 py-2.5">
            <div className="text-[10px] uppercase text-[var(--text-muted)]">{L('Active Now', 'Aktif')}</div>
            <div
              className={`text-sm font-bold mt-0.5 tabular ${
                realActiveAlerts > 0
                  ? 'text-amber-400'
                  : activeIncidents > 0
                  ? 'text-sky-400'
                  : 'text-[var(--text-primary)]'
              }`}
            >
              {activeIncidents}
            </div>
          </div>
          <div className="aurora-elevated rounded-xl px-3 py-2.5">
            <div className="text-[10px] uppercase text-[var(--text-muted)]">{L('Resolved (30d)', 'Teratasi (30h)')}</div>
            <div className="text-sm font-bold text-sky-300 mt-0.5 tabular">
              {incidentMetrics?.resolved_30d_count ?? resolvedCount}
            </div>
          </div>
          <div className="aurora-elevated rounded-xl px-3 py-2.5">
            <div className="text-[10px] uppercase text-[var(--text-muted)]">{L('Avg MTTR', 'Rata-rata MTTR')}</div>
            <div className="text-sm font-bold text-cyan-400 mt-0.5 tabular">
              {fmtSecondsHuman(incidentMetrics?.avg_mttr_sec ?? 0, L)}
            </div>
          </div>
          <div className="aurora-elevated rounded-xl px-3 py-2.5">
            <div className="text-[10px] uppercase text-[var(--text-muted)]">{L('Silence Windows', 'Mode Senyap')}</div>
            <div className={`text-sm font-bold mt-0.5 tabular ${maintenance.length > 0 ? 'text-amber-300' : 'text-[var(--text-secondary)]'}`}>
              {maintenance.length > 0 ? `${maintenance.length} ${L('Active', 'Aktif')}` : L('Off', 'Mati')}
            </div>
          </div>
        </div>

        {/* Active Maintenance Silence Banners */}
        {maintenance.length > 0 && (
          <div className="space-y-2">
            {maintenance.map((m) => {
              const remMin = Math.max(1, Math.ceil((m.ends_at - Math.floor(Date.now() / 1000)) / 60))
              return (
                <div
                  key={m.id}
                  className="rounded-xl px-3.5 py-2.5 bg-amber-500/10 border border-amber-500/30 flex flex-wrap items-center justify-between gap-2 text-xs font-mono"
                >
                  <div className="flex items-center gap-2 min-w-0">
                    <Clock className="h-3.5 w-3.5 text-amber-400 shrink-0" />
                    <span className="text-amber-200 font-semibold">
                      {m.scope === 'all' ? L('All Servers', 'Semua Server') : m.scope}
                    </span>
                    <span className="text-[var(--text-secondary)] truncate">· {m.reason}</span>
                    <span className="text-amber-300 shrink-0">
                      ({remMin} {L('min left', 'mnt lagi')})
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => handleEndMaintenance(m.id)}
                    className="px-2.5 py-1 rounded-lg bg-amber-500/20 hover:bg-amber-500/30 text-amber-200 text-[11px] cursor-pointer shrink-0"
                  >
                    {L('End Now', 'Akhiri')}
                  </button>
                </div>
              )
            })}
          </div>
        )}

        {/* Quick Maintenance Silence Creator */}
        {maintOpen && (
          <form
            onSubmit={handleStartMaintenance}
            className="aurora-elevated rounded-xl p-3.5 border border-amber-500/25 space-y-3"
          >
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
              <span className="font-semibold text-[var(--text-primary)]">
                {L('Silence Outbound Alerts During Maintenance', 'Jeda Notifikasi Alert Saat Maintenance')}
              </span>
              <span className="text-[11px] text-[var(--text-muted)]">
                {L('Incidents still appear here, but Telegram / Push / Webhooks stay quiet.', 'Insiden tetap tercatat di sini, tapi Telegram / Push / Webhook dijeda.')}
              </span>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5">
              <select
                value={maintScope}
                onChange={(e) => setMaintScope(e.target.value)}
                className="sm:col-span-3 px-2.5 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)]"
              >
                <option value="all">{L('All Servers', 'Semua Server')}</option>
                {nodes.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.id}
                  </option>
                ))}
              </select>
              <div className="sm:col-span-4 flex items-center gap-1">
                {[
                  [30, '30m'],
                  [60, '1h'],
                  [120, '2h'],
                  [360, '6h'],
                  [1440, '24h'],
                ].map(([m, lbl]) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setMaintMins(m as number)}
                    className={`flex-1 py-1.5 rounded-lg text-[11px] font-mono border cursor-pointer ${
                      maintMins === m
                        ? 'bg-amber-500/18 border-amber-400/40 text-amber-200'
                        : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-muted)]'
                    }`}
                  >
                    {lbl}
                  </button>
                ))}
              </div>
              <input
                type="text"
                value={maintReason}
                onChange={(e) => setMaintReason(e.target.value)}
                placeholder={L('Reason (e.g. apt upgrade & reboot)', 'Alasan (mis. update kernel & reboot)')}
                className="sm:col-span-3 px-2.5 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-amber-400"
              />
              <button
                type="submit"
                disabled={maintBusy}
                className="sm:col-span-2 px-3 py-1.5 rounded-lg text-xs font-semibold bg-amber-500 hover:bg-amber-400 text-slate-950 cursor-pointer disabled:opacity-50"
              >
                {maintBusy ? '...' : L('Silence', 'Aktifkan')}
              </button>
            </div>
          </form>
        )}

        {filteredAlerts.length === 0 ? (
          <div className="rounded-xl p-4 aurora-elevated flex items-center gap-3 text-xs text-[var(--text-secondary)]">
            <CheckCircle2 className="h-5 w-5 text-sky-400 shrink-0" />
            <span>
              {alertFilter === 'resolved'
                ? L(
                    'No resolved alert history yet.',
                    'Belum ada riwayat peringatan yang teratasi.'
                  )
                : L(
                    'No active alerts. All servers and services are operating normally.',
                    'Tidak ada peringatan aktif. Semua server dan layanan berjalan normal.'
                  )}
            </span>
          </div>
        ) : (
          <div className="divide-y divide-[var(--border-subtle)]">
            {filteredAlerts.slice(0, 15).map((a) => {
              const isResolved = a.status === 'resolved'
              const isAcked = a.status === 'acknowledged'
              const isSSH = a.source === 'ssh-watchdog'
              const isInfo = a.severity === 'info' || isSSH
              const durLabel = isResolved && !isSSH ? fmtAlertDuration(a.ts, a.resolved_at, L) : ''
              const safeDetail = maskDetailIPs(a.detail, masked)
              const safePastDetail = maskDetailIPs(formatPastDetail(a.detail), masked)
              const showAckBtn = a.status === 'active' || (isSSH && !isResolved)
              return (
                <div key={a.id} className="py-3 flex flex-wrap items-center justify-between gap-3">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2 text-[11px] font-mono">
                      <span
                        className={`px-2 py-0.5 rounded font-bold uppercase ${
                          isResolved || isAcked || isInfo
                            ? 'bg-sky-400/12 text-sky-300'
                            : a.severity === 'critical'
                            ? 'bg-rose-500/15 text-rose-400'
                            : 'bg-amber-500/15 text-amber-400'
                        }`}
                      >
                        {isResolved
                          ? isSSH
                            ? L('verified', 'terverifikasi')
                            : L('resolved', 'teratasi')
                          : isAcked
                          ? L('acknowledged', 'ditandai')
                          : isSSH
                          ? L('ssh notice', 'info ssh')
                          : a.severity === 'critical'
                          ? L('critical', 'kritis')
                          : L('warning', 'peringatan')}
                      </span>
                      <span className="text-cyan-400">{a.node_id || L('system', 'sistem')}</span>
                      <span className="text-[var(--text-muted)]">· {fmtRelative(a.updated_ts)}</span>
                      {durLabel && (
                        <span className="text-[var(--text-muted)]">
                          · {L('Duration', 'Durasi')} {durLabel}
                        </span>
                      )}
                    </div>
                    <div
                      className={`text-xs sm:text-sm font-semibold flex items-center gap-1.5 ${
                        isResolved ? 'text-[var(--text-secondary)]' : 'text-[var(--text-primary)]'
                      }`}
                    >
                      {isResolved ? (
                        <CheckCircle2 className="h-3.5 w-3.5 text-sky-400 shrink-0" />
                      ) : isInfo || isAcked ? (
                        <Shield className="h-3.5 w-3.5 text-sky-400 shrink-0" />
                      ) : (
                        <ShieldAlert className="h-3.5 w-3.5 text-amber-400 shrink-0" />
                      )}
                      {a.title}
                    </div>
                    {isResolved ? (
                      <div className="text-xs space-y-0.5">
                        <div className="text-sky-300/90 font-medium">
                          {isSSH
                            ? L('SSH login verified / session ended.', 'Login SSH terverifikasi / sesi selesai.')
                            : L('Recovered and operating normally.', 'Sudah pulih dan berjalan normal.')}
                        </div>
                        <div className="text-[11px] text-[var(--text-muted)]">
                          {L('Initial event:', 'Riwayat awal:')} {safePastDetail}
                        </div>
                      </div>
                    ) : (
                      <div className="text-xs text-[var(--text-muted)]">{safeDetail}</div>
                    )}
                  </div>
                  {showAckBtn && (
                    <button
                      onClick={async () => {
                        try {
                          const res = await api.ackAlert(a.id)
                          onNotify?.(
                            res.message ||
                              (isSSH
                                ? L('SSH login marked as verified.', 'Login SSH ditandai aman.')
                                : L('Alert acknowledged.', 'Peringatan ditandai sudah dibaca.'))
                          )
                          onUpdated()
                        } catch (err) {
                          onNotify?.(
                            err instanceof Error
                              ? err.message
                              : L('Failed to acknowledge alert.', 'Gagal menandai peringatan.')
                          )
                        }
                      }}
                      className="px-3 py-1.5 rounded-lg text-xs font-mono aurora-elevated hover:border-sky-400/40 inline-flex items-center gap-1 cursor-pointer"
                    >
                      <Check className="h-3.5 w-3.5 text-sky-400" />{' '}
                      {isSSH ? L('Mark Safe', 'Tandai Aman') : L('Acknowledge', 'Tandai')}
                    </button>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </section>

      {/* 3. Per-Node Host Security Inspector */}
      <section className="space-y-3.5 min-w-0">
        <div className="flex flex-wrap items-center justify-between gap-3 min-w-0 max-w-full">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-2">
            <Shield className="h-3.5 w-3.5 text-sky-400" />
            {L('Host Security Inspector', 'Detail Keamanan Server')}
          </h3>

          {nodes.length > 1 && (
            <div className="max-w-full overflow-x-auto no-scrollbar">
              <div className="inline-flex w-max p-1 rounded-xl aurora-elevated">
                {nodes.map((n) => (
                  <button
                    key={n.id}
                    onClick={() => onSelectNode(n.id)}
                    className={`px-3 py-1 rounded-lg text-xs font-mono font-semibold whitespace-nowrap cursor-pointer transition-colors ${
                      n.id === secNode?.id ? 'seg-active' : 'border border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    {n.id}
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          {/* Active SSH + Fail2ban */}
          <div className="lg:col-span-6 aurora-card rounded-2xl p-5 space-y-4">
            <div className="grid grid-cols-3 gap-2.5 text-xs font-mono">
              <div className="aurora-elevated rounded-xl p-3">
                <div className="text-[10px] text-[var(--text-muted)]">FAIL2BAN</div>
                <div className="text-xs sm:text-sm font-bold text-sky-300 mt-1">
                  {sec?.fail2ban_status || '—'} ({sec?.fail2ban_banned ?? 0})
                </div>
              </div>
              <div className="aurora-elevated rounded-xl p-3">
                <div className="text-[10px] text-[var(--text-muted)]">
                  {L('FAILED 24H', 'GAGAL 24 JAM')}
                </div>
                <div className="text-sm font-bold text-[var(--text-primary)] mt-1">
                  {sec?.failed_ssh_24h ?? 0}
                </div>
              </div>
              <div className="aurora-elevated rounded-xl p-3">
                <div className="text-[10px] text-[var(--text-muted)]">REBOOT</div>
                <div
                  className={`text-xs sm:text-sm font-bold mt-1 ${
                    sec?.reboot_required ? 'text-amber-400' : 'text-sky-300'
                  }`}
                >
                  {sec?.reboot_required ? L('NEEDED', 'PERLU') : L('CLEAN', 'AMAN')}
                </div>
              </div>
            </div>

            <div className="space-y-2">
              <div className="text-xs font-semibold text-[var(--text-primary)] flex items-center gap-1.5">
                <Users className="h-3.5 w-3.5 text-cyan-400" />{' '}
                {L('Active SSH Sessions', 'Sesi SSH Aktif')} · {secNode?.id}
              </div>
              {!sec || sec.active_ssh.length === 0 ? (
                <div className="aurora-elevated rounded-xl px-3.5 py-3 text-xs font-mono text-[var(--text-muted)]">
                  {L('No active SSH sessions right now.', 'Tidak ada sesi SSH aktif saat ini.')}
                </div>
              ) : (
                sec.active_ssh.map((s, i) => {
                  const geoLabel = s.city && s.country_code
                    ? `${s.city}, ${s.country_code}`
                    : s.country || s.country_code || ''
                  return (
                    <div
                      key={i}
                      className="aurora-elevated rounded-xl px-3.5 py-2.5 text-xs font-mono flex flex-wrap items-center justify-between gap-2"
                    >
                      <div className="min-w-0 space-y-0.5">
                        <div className="truncate">
                          <strong className="text-cyan-400">{s.user}</strong> · {s.tty} · {maskIP(s.from || 'local')}
                        </div>
                        {geoLabel && (
                          <div className="text-[10.5px] text-sky-300/90 flex items-center gap-1 truncate">
                            <Globe className="h-3 w-3 shrink-0" />
                            <span>
                              {masked ? '•••, ••' : `${geoLabel}${s.isp ? ` · ${s.isp}` : ''}`}
                            </span>
                          </div>
                        )}
                      </div>
                      <span className="text-[var(--text-muted)] shrink-0">{s.login_time}</span>
                    </div>
                  )
                })
              )}
            </div>
          </div>

          {/* Public-Exposed Surface Summary */}
          <div className="lg:col-span-6 aurora-card rounded-2xl p-5 space-y-3.5">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-xs font-semibold text-[var(--text-primary)]">
                {L('Public Listening Ports', 'Port Terbuka Publik')} ·{' '}
                <span className="font-mono text-cyan-400">{secNode?.id}</span>
              </h4>
              <button
                onClick={onOpenNetwork}
                className="text-xs font-mono text-cyan-400 hover:text-cyan-300 inline-flex items-center gap-1 cursor-pointer"
              >
                {L('All Ports', 'Semua Port')} <ArrowRight className="h-3 w-3" />
              </button>
            </div>

            {publicPorts.length === 0 ? (
              <div className="aurora-elevated rounded-xl p-4 text-xs font-mono text-[var(--text-muted)]">
                {L('No public-facing ports detected.', 'Tidak ada port publik terdeteksi.')}
              </div>
            ) : (
              <div className="max-h-52 overflow-auto">
                <table className="w-full text-left text-xs font-mono">
                  <thead>
                    <tr className="border-b border-[var(--border-subtle)] text-[11px] text-[var(--text-muted)]">
                      <th className="py-1.5 pr-3">{L('Proto', 'Protokol')}</th>
                      <th className="py-1.5 pr-3">{L('Address', 'Alamat')}</th>
                      <th className="py-1.5 pr-3">Port</th>
                      <th className="py-1.5">{L('Process', 'Proses')}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--border-subtle)]">
                    {publicPorts.map((p, i) => (
                      <tr key={i} className="hover-row">
                        <td className="py-1.5 pr-3 uppercase text-[var(--text-muted)]">{p.proto}</td>
                        <td className="py-1.5 pr-3 text-[var(--text-secondary)]">{p.address}</td>
                        <td className="py-1.5 pr-3 font-bold text-[var(--text-primary)]">{p.port}</td>
                        <td className="py-1.5 text-cyan-400 truncate max-w-[160px]">{p.process || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
      </section>

      {/* 4. Searchable Immutable Operator Audit Log */}
      <section className="aurora-card rounded-2xl p-5 space-y-3.5">
        <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
          <h4 className="text-sm font-semibold text-[var(--text-primary)] flex items-center gap-2">
            <ClipboardList className="h-4 w-4 text-sky-400" />
            {L('Operator Audit Trail', 'Riwayat Audit Operator')}
          </h4>

          <div className="flex items-center gap-2">
            <div className="relative flex-1 sm:w-56">
              <Search className="h-3.5 w-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                value={auditSearch}
                onChange={(e) => setAuditSearch(e.target.value)}
                placeholder={L('Search action, actor, target...', 'Cari aksi, operator, target...')}
                className="w-full pl-8 pr-3 py-1.5 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
              />
            </div>
            <button
              onClick={loadAudit}
              title={L('Reload audit log', 'Muat ulang riwayat audit')}
              className="p-2 rounded-xl aurora-elevated text-[var(--text-secondary)] hover:text-cyan-400 cursor-pointer"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${auditLoading ? 'animate-spin text-cyan-400' : ''}`} />
            </button>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs font-mono">
            <thead>
              <tr className="border-b border-[var(--border-subtle)] text-[11px] text-[var(--text-muted)]">
                <th className="py-2 pr-3">{L('Time', 'Waktu')}</th>
                <th className="py-2 pr-3">{L('Actor', 'Operator')}</th>
                <th className="py-2 pr-3">{L('Action', 'Aksi')}</th>
                <th className="py-2 pr-3">Target</th>
                <th className="py-2 pr-3 hidden md:table-cell">IP</th>
                <th className="py-2">{L('Result', 'Hasil')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--border-subtle)]">
              {filteredAudit.slice(0, 40).map((a) => (
                <tr key={a.id} className="hover-row">
                  <td className="py-2 pr-3 text-[var(--text-muted)] whitespace-nowrap">{fmtDateTime(a.ts)}</td>
                  <td className="py-2 pr-3 text-[var(--text-primary)]">{a.actor}</td>
                  <td className="py-2 pr-3 text-cyan-400">{a.action}</td>
                  <td className="py-2 pr-3 text-[var(--text-secondary)]">{maskTarget(a.target)}</td>
                  <td className="py-2 pr-3 text-[var(--text-muted)] hidden md:table-cell">{maskIP(a.ip)}</td>
                  <td className="py-2">
                    <span className={a.result === 'ok' ? 'text-sky-300' : 'text-rose-400'}>
                      {a.result}
                    </span>
                  </td>
                </tr>
              ))}
              {filteredAudit.length === 0 && (
                <tr>
                  <td colSpan={6} className="py-6 text-center text-[var(--text-muted)]">
                    {L('No matching audit events.', 'Tidak ada log audit yang cocok.')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </section>
      {/* 2FA Setup Modal */}
      {twoFAModal === 'setup' && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => !twoFABusy && setTwoFAModal('none')}
        >
          <form
            onSubmit={confirm2FAEnable}
            className="aurora-overlay rounded-2xl w-full max-w-md max-h-[90vh] overflow-y-auto p-5 sm:p-6 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-3">
              <div>
                <h4 className="text-sm font-bold text-[var(--text-primary)] flex items-center gap-2">
                  <KeyRound className="h-4 w-4 text-sky-400" />
                  {L('Set Up Authenticator 2FA', 'Atur Autentikator 2FA')}
                </h4>
                <p className="text-xs text-[var(--text-muted)] mt-0.5">
                  {L(
                    'Scan the QR code with your authenticator app, then enter the 6-digit code to activate.',
                    'Pindai kode QR dengan aplikasi autentikator, lalu masukkan kode 6 digit untuk mengaktifkan.'
                  )}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setTwoFAModal('none')}
                className="p-1.5 rounded-lg aurora-elevated text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {twoFAQR && (
              <div className="flex justify-center py-1">
                <div className="p-3 rounded-2xl bg-white shadow-lg">
                  <img src={twoFAQR} alt="2FA QR Code" className="w-44 h-44 block" />
                </div>
              </div>
            )}

            <div className="space-y-1">
              <div className="text-[11px] font-mono text-[var(--text-muted)]">
                {L('Or enter setup key manually:', 'Atau masukkan kunci setup manual:')}
              </div>
              <div className="flex items-center justify-between gap-2 aurora-elevated rounded-xl px-3 py-2">
                <code className="text-xs font-mono text-sky-300 break-all select-all">{twoFASecret}</code>
                <button
                  type="button"
                  onClick={copySecret}
                  className="px-2 py-1 rounded-lg text-[11px] font-mono aurora-card text-[var(--text-secondary)] hover:text-[var(--text-primary)] inline-flex items-center gap-1 shrink-0 cursor-pointer"
                >
                  {copiedSecret ? <Check className="h-3 w-3 text-sky-400" /> : <Copy className="h-3 w-3" />}
                  {copiedSecret ? L('Copied', 'Disalin') : L('Copy', 'Salin')}
                </button>
              </div>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-medium text-[var(--text-secondary)] block">
                {L('6-Digit Verification Code', 'Kode Verifikasi 6 Digit')}
              </label>
              <input
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={6}
                value={twoFACode}
                onChange={(e) => setTwoFACode(e.target.value.replace(/[^0-9]/g, '').slice(0, 6))}
                placeholder="000000"
                className="w-full px-4 py-2.5 rounded-xl text-center text-lg tracking-[0.4em] font-mono font-bold aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
                required
              />
            </div>

            {twoFADemo && (
              <div className="text-[11px] font-mono text-sky-300/90 bg-sky-500/10 border border-sky-400/25 rounded-xl px-3 py-2">
                {L('Demo mode: enter any 6 digits to test the verification flow (not persisted).', 'Mode demo: masukkan 6 angka bebas untuk menguji alur verifikasi (tidak dikunci).')}
              </div>
            )}

            {twoFAErr && (
              <div className="text-xs text-rose-400 bg-rose-500/10 border border-rose-500/30 rounded-xl px-3 py-2">
                {twoFAErr}
              </div>
            )}

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setTwoFAModal('none')}
                disabled={twoFABusy}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                type="submit"
                disabled={twoFABusy || twoFACode.length < 6}
                className="px-4 py-2 rounded-xl text-xs aurora-btn-primary cursor-pointer disabled:opacity-50"
              >
                {twoFABusy ? L('Verifying...', 'Memverifikasi...') : L('Verify & Enable', 'Verifikasi & Aktifkan')}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* 2FA Disable Modal */}
      {twoFAModal === 'disable' && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => !twoFABusy && setTwoFAModal('none')}
        >
          <form
            onSubmit={confirm2FADisable}
            className="aurora-overlay rounded-2xl w-full max-w-sm p-5 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div>
              <h4 className="text-sm font-bold text-[var(--text-primary)]">
                {L('Disable Two-Factor Authentication?', 'Nonaktifkan Autentikasi 2FA?')}
              </h4>
              <p className="text-xs text-[var(--text-secondary)] mt-1">
                {L(
                  'Confirm your current password and 6-digit authenticator code.',
                  'Konfirmasi kata sandi saat ini dan kode autentikator 6 digit.'
                )}
              </p>
            </div>
            <div className="space-y-2.5">
              <input
                type="password"
                value={twoFAPass}
                onChange={(e) => setTwoFAPass(e.target.value)}
                placeholder={L('Current password', 'Kata sandi saat ini')}
                className="w-full px-3.5 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
                required
              />
              <input
                type="text"
                inputMode="numeric"
                maxLength={6}
                value={twoFACode}
                onChange={(e) => setTwoFACode(e.target.value.replace(/[^0-9]/g, '').slice(0, 6))}
                placeholder={L('6-digit authenticator code', 'Kode autentikator 6 digit')}
                className="w-full px-3.5 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
                required
              />
            </div>
            {twoFAErr && (
              <div className="text-xs text-rose-400 bg-rose-500/10 border border-rose-500/30 rounded-xl px-3 py-2">
                {twoFAErr}
              </div>
            )}
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setTwoFAModal('none')}
                disabled={twoFABusy}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                type="submit"
                disabled={twoFABusy || !twoFAPass || twoFACode.length < 6}
                className="px-4 py-2 rounded-xl text-xs font-semibold bg-rose-500 hover:bg-rose-400 text-white cursor-pointer disabled:opacity-50"
              >
                {twoFABusy ? L('Disabling...', 'Menonaktifkan...') : L('Disable 2FA', 'Nonaktifkan')}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Clear Resolved Alerts Confirmation Modal */}
      {confirmClear && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => !clearingResolved && setConfirmClear(false)}
        >
          <div
            className="aurora-overlay rounded-2xl w-full max-w-sm p-5 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div>
              <h4 className="text-sm font-bold text-[var(--text-primary)]">
                {L('Clear Resolved Alert History?', 'Bersihkan Riwayat Peringatan?')}
              </h4>
              <p className="text-xs text-[var(--text-secondary)] mt-1 leading-relaxed">
                {L(
                  `This will permanently delete ${resolvedCount} resolved alert record${resolvedCount > 1 ? 's' : ''}. Active alerts are not affected.`,
                  `Tindakan ini akan menghapus permanen ${resolvedCount} riwayat peringatan yang sudah teratasi. Peringatan aktif tidak terpengaruh.`
                )}
              </p>
            </div>
            <div className="flex justify-end gap-2">
              <button
                onClick={() => setConfirmClear(false)}
                disabled={clearingResolved}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer disabled:opacity-50"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                onClick={handleClearResolved}
                disabled={clearingResolved}
                className="px-4 py-2 rounded-xl text-xs font-semibold bg-rose-500 hover:bg-rose-400 text-white cursor-pointer disabled:opacity-50"
              >
                {clearingResolved ? L('Clearing...', 'Menghapus...') : L('Clear History', 'Hapus Riwayat')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
