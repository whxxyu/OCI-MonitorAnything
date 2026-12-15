import React, { useEffect, useMemo, useState } from 'react'
import {
  Bell,
  Check,
  CheckCheck,
  CheckCircle2,
  ChevronRight,
  Cloud,
  Cpu,
  Globe,
  HardDrive,
  ShieldAlert,
  Terminal,
  Trash2,
  X,
} from 'lucide-react'
import type { AlertRecord, NavTab } from '../types'
import { api } from '../lib/api'
import { fmtRelative } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'

interface NotificationCenterProps {
  open: boolean
  alerts: AlertRecord[]
  activeCount: number
  maintenanceCount: number
  onClose: () => void
  onNavigate: (tab: NavTab) => void
  onOpenNode: (target: 'compute' | 'services' | 'storage', nodeId: string, unit?: string) => void
  onUpdated: () => Promise<void>
  onNotify: (msg: string, tone?: 'success' | 'error' | 'warning' | 'info') => void
}

function sourceIcon(source: string) {
  const s = (source || '').toLowerCase()
  if (s === 'prober' || s.includes('ssl') || s.includes('probe')) return Globe
  if (s === 'systemd' || s === 'docker') return Terminal
  if (s === 'memory' || s === 'cpu' || s === 'compute') return Cpu
  if (s === 'storage' || s === 'disk') return HardDrive
  if (s === 'oci-finops' || s.includes('finops') || s.includes('cost')) return Cloud
  if (s.includes('ssh') || s.includes('security') || s.includes('fail2ban')) return ShieldAlert
  return Bell
}

function sourceBadgeLabel(source: string, L: (en: string, id: string) => string): string {
  const s = (source || '').toLowerCase()
  if (s === 'prober') return 'Endpoint'
  if (s === 'systemd') return L('Service', 'Layanan')
  if (s === 'docker') return 'Docker'
  if (s === 'memory') return 'RAM'
  if (s === 'storage') return 'Disk'
  if (s === 'oci-finops') return 'FinOps'
  if (s === 'ssh-watchdog') return 'SSH'
  return source || 'System'
}

export const NotificationCenter: React.FC<NotificationCenterProps> = React.memo(({
  open,
  alerts,
  activeCount,
  maintenanceCount,
  onClose,
  onNavigate,
  onOpenNode,
  onUpdated,
  onNotify,
}) => {
  const { L } = useI18n()
  const { masked } = usePrivacy()

  const [filter, setFilter] = useState<'active' | 'all'>(() => (activeCount > 0 ? 'active' : 'all'))
  const [busyId, setBusyId] = useState<number | null>(null)
  const [bulkBusy, setBulkBusy] = useState(false)
  const [clearBusy, setClearBusy] = useState(false)

  // Reset default tab cleanly each time panel opens
  useEffect(() => {
    if (open) {
      setFilter(activeCount > 0 ? 'active' : 'all')
    }
  }, [open, activeCount])

  const activeList = useMemo(() => alerts.filter((a) => a.status === 'active'), [alerts])
  const hasRealIncident = useMemo(
    () => activeList.some((a) => a.severity !== 'info' && a.source !== 'ssh-watchdog'),
    [activeList]
  )
  const hasResolved = useMemo(() => alerts.some((a) => a.status === 'resolved'), [alerts])
  const visibleAlerts = useMemo(
    () => (filter === 'active' ? activeList : alerts).slice(0, 15),
    [filter, activeList, alerts]
  )

  if (!open) return null

  const openAlertTarget = (a: AlertRecord) => {
    onClose()
    const s = (a.source || '').toLowerCase()
    const node = a.node_id || ''
    if (s === 'prober') {
      onNavigate('endpoints')
      return
    }
    if ((s === 'systemd' || s === 'docker') && node) {
      onOpenNode('services', node)
      return
    }
    if ((s === 'memory' || s === 'cpu') && node) {
      onOpenNode('compute', node)
      return
    }
    if (s === 'storage' && node) {
      onOpenNode('storage', node)
      return
    }
    if (s === 'oci-finops') {
      onNavigate('finops')
      return
    }
    onNavigate('security')
  }

  const handleAckOne = async (e: React.MouseEvent, a: AlertRecord) => {
    e.stopPropagation()
    setBusyId(a.id)
    try {
      const res = await api.ackAlert(a.id)
      const isSSH = a.source === 'ssh-watchdog'
      onNotify(
        res.message ||
          (isSSH
            ? L('SSH login marked as verified.', 'Login SSH ditandai aman.')
            : L('Alert marked as read.', 'Notifikasi ditandai sudah dibaca.')),
        'success'
      )
      await onUpdated()
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to acknowledge alert.', 'Gagal menandai notifikasi.'), 'error')
    } finally {
      setBusyId(null)
    }
  }

  const handleAckAll = async () => {
    if (!activeList.length || bulkBusy) return
    setBulkBusy(true)
    try {
      await Promise.all(activeList.map((a) => api.ackAlert(a.id)))
      onNotify(
        L(
          `Marked ${activeList.length} alert(s) as read.`,
          `${activeList.length} notifikasi ditandai sudah dibaca.`
        ),
        'success'
      )
      await onUpdated()
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to mark all read.', 'Gagal menandai semua.'), 'error')
    } finally {
      setBulkBusy(false)
    }
  }

  const handleClearResolved = async () => {
    if (clearBusy) return
    setClearBusy(true)
    try {
      const res = await api.clearResolvedAlerts()
      onNotify(
        res.message ||
          L(`Cleared ${res.cleared} resolved alert(s).`, `${res.cleared} riwayat teratasi dibersihkan.`),
        'success'
      )
      await onUpdated()
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to clear resolved alerts.', 'Gagal membersihkan riwayat.'), 'error')
    } finally {
      setClearBusy(false)
    }
  }

  return (
    <>
      {/* Subtle mobile focus scrim (zero backdrop-blur for 120fps touch scrolling) */}
      <div
        className="fixed inset-0 z-40 bg-black/55 sm:hidden"
        onClick={onClose}
        aria-hidden="true"
      />

      <div
        role="dialog"
        aria-label={L('Notification Center', 'Pusat Notifikasi')}
        className="notif-enter fixed sm:absolute inset-x-3 sm:inset-x-auto sm:right-0 top-[60px] sm:top-10 sm:w-[390px] max-h-[78vh] sm:max-h-[520px] flex flex-col aurora-overlay rounded-2xl overflow-hidden z-50 shadow-2xl shadow-black/75 ring-1 ring-white/10"
      >
        {/* Top Header */}
        <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 shrink-0">
          <div className="flex items-center gap-2 min-w-0">
            <div className="h-6 w-6 rounded-lg bg-sky-500/15 border border-sky-400/30 flex items-center justify-center text-sky-400 shrink-0">
              <Bell className="h-3.5 w-3.5" />
            </div>
            <span className="text-[13px] font-semibold text-[var(--text-primary)]">
              {L('Notifications', 'Notifikasi')}
            </span>
            {activeCount > 0 && (
              <span
                className={`px-1.5 py-0.5 rounded-full text-[10px] font-mono font-bold border ${
                  hasRealIncident
                    ? 'bg-rose-500/18 text-rose-300 border-rose-500/30'
                    : 'bg-sky-500/15 text-sky-300 border-sky-400/30'
                }`}
              >
                {activeCount}
              </span>
            )}
            {maintenanceCount > 0 && (
              <span className="px-1.5 py-0.5 rounded-full text-[9.5px] font-mono font-semibold bg-amber-500/15 text-amber-300 border border-amber-500/30">
                {L('SILENCED', 'SENYAP')}
              </span>
            )}
          </div>

          <button
            type="button"
            onClick={onClose}
            aria-label={L('Close notifications', 'Tutup notifikasi')}
            className="h-7 w-7 rounded-lg ghost-pill flex items-center justify-center text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer shrink-0"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>

        {/* Filter Tabs + Quick Actions Bar */}
        <div className="px-3.5 py-2 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 shrink-0 bg-slate-500/[0.03]">
          <div className="inline-flex p-0.5 rounded-lg aurora-elevated text-[11px]">
            <button
              type="button"
              onClick={() => setFilter('active')}
              className={`px-2.5 py-1 rounded-md font-medium cursor-pointer transition-colors inline-flex items-center gap-1.5 ${
                filter === 'active' ? 'subtab-active' : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
              }`}
            >
              <span>{L('Active', 'Aktif')}</span>
              {activeCount > 0 && (
                <span className="text-[10px] font-mono opacity-85">({activeCount})</span>
              )}
            </button>
            <button
              type="button"
              onClick={() => setFilter('all')}
              className={`px-2.5 py-1 rounded-md font-medium cursor-pointer transition-colors inline-flex items-center gap-1.5 ${
                filter === 'all' ? 'subtab-active' : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
              }`}
            >
              <span>{L('All', 'Semua')}</span>
              <span className="text-[10px] font-mono opacity-75">({alerts.length})</span>
            </button>
          </div>

          <div className="flex items-center gap-2 text-[11px]">
            {activeCount > 1 && filter === 'active' && (
              <button
                type="button"
                disabled={bulkBusy}
                onClick={handleAckAll}
                className="inline-flex items-center gap-1 text-sky-400 hover:text-sky-300 font-medium cursor-pointer disabled:opacity-50"
              >
                <CheckCheck className="h-3.5 w-3.5" />
                <span>{L('Mark all', 'Tandai semua')}</span>
              </button>
            )}
            {hasResolved && (filter === 'all' || activeCount === 0) && (
              <button
                type="button"
                disabled={clearBusy}
                onClick={handleClearResolved}
                className="inline-flex items-center gap-1 text-[var(--text-muted)] hover:text-rose-400 font-medium cursor-pointer disabled:opacity-50"
              >
                <Trash2 className="h-3 w-3" />
                <span>{L('Clear resolved', 'Bersihkan')}</span>
              </button>
            )}
          </div>
        </div>

        {/* Scrollable Notification Feed */}
        <div className="flex-1 overflow-y-auto divide-y divide-[var(--border-subtle)]">
          {visibleAlerts.length === 0 ? (
            <div className="py-10 px-5 text-center space-y-2">
              <div className="h-10 w-10 mx-auto rounded-full bg-sky-500/12 border border-sky-400/25 flex items-center justify-center text-sky-400">
                <CheckCircle2 className="h-5 w-5" />
              </div>
              <div className="text-xs font-semibold text-[var(--text-primary)]">
                {filter === 'active'
                  ? L('All clear — no active alerts', 'Semua aman — tidak ada alert aktif')
                  : L('No notifications yet', 'Belum ada riwayat notifikasi')}
              </div>
              <p className="text-[11px] text-[var(--text-muted)]">
                {filter === 'active' && alerts.length > 0
                  ? L(
                      `${alerts.length} past event(s) available in history.`,
                      `${alerts.length} riwayat sebelumnya tersedia di tab Semua.`
                    )
                  : L(
                      'Incidents, SSH logins, and endpoint checks appear here.',
                      'Gangguan, login SSH, dan status endpoint akan tampil di sini.'
                    )}
              </p>
              {filter === 'active' && alerts.length > 0 && (
                <button
                  type="button"
                  onClick={() => setFilter('all')}
                  className="mt-1 px-3 py-1 rounded-lg text-[11px] font-medium aurora-elevated text-sky-400 hover:text-sky-300 cursor-pointer"
                >
                  {L('View history', 'Lihat riwayat')}
                </button>
              )}
            </div>
          ) : (
            visibleAlerts.map((a) => {
              const Icon = sourceIcon(a.source)
              const isResolved = a.status === 'resolved'
              const isActive = a.status === 'active'
              const isCrit = a.severity === 'critical'
              const isSSH = a.source === 'ssh-watchdog'
              const isInfo = a.severity === 'info' || isSSH
              const iconBoxCls = isResolved
                ? 'bg-slate-500/12 border-slate-500/20 text-[var(--text-muted)]'
                : isCrit
                ? 'bg-rose-500/14 border-rose-500/30 text-rose-400'
                : isInfo
                ? 'bg-sky-500/14 border-sky-400/30 text-sky-400'
                : 'bg-amber-500/14 border-amber-500/30 text-amber-400'
              const accentBarCls = isResolved
                ? 'bg-transparent'
                : isActive && isCrit
                ? 'bg-rose-500'
                : isActive && isInfo
                ? 'bg-sky-400'
                : isActive
                ? 'bg-amber-400'
                : 'bg-sky-400/45'
              const cleanDetail = a.detail
                ? masked
                  ? a.detail
                      .replace(/\b\d{1,3}(?:\.\d{1,3}){3}\b/g, '•••.•••.•••.•••')
                      .replace(/\b(?:[0-9a-fA-F]{1,4}:){2,}[0-9a-fA-F:]+\b/g, '••••:••••:••••')
                  : a.detail
                : ''

              return (
                <div
                  key={a.id}
                  onClick={() => openAlertTarget(a)}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      openAlertTarget(a)
                    }
                  }}
                  className={`relative px-3.5 py-3 flex items-start gap-3 hover-row cursor-pointer transition-colors ${
                    isResolved ? 'opacity-75' : ''
                  }`}
                >
                  <span className={`absolute left-0 top-2 bottom-2 w-[2.5px] rounded-r-full ${accentBarCls}`} />

                  <div className={`h-8 w-8 rounded-xl border flex items-center justify-center shrink-0 mt-0.5 ${iconBoxCls}`}>
                    <Icon className="h-3.5 w-3.5" />
                  </div>

                  <div className="min-w-0 flex-1">
                    <div className="flex items-start justify-between gap-2">
                      <div className="text-[12.5px] font-semibold text-[var(--text-primary)] leading-snug line-clamp-2">
                        {a.title}
                      </div>
                      {isActive ? (
                        <button
                          type="button"
                          disabled={busyId === a.id}
                          title={L('Mark as read', 'Tandai sudah dibaca')}
                          onClick={(e) => handleAckOne(e, a)}
                          className="px-2 py-0.5 rounded-md text-[10.5px] font-medium bg-sky-500/12 border border-sky-400/30 text-sky-400 hover:bg-sky-500/20 shrink-0 cursor-pointer inline-flex items-center gap-1 disabled:opacity-50"
                        >
                          <Check className="h-2.5 w-2.5" />
                          <span>{L('Ack', 'Tandai')}</span>
                        </button>
                      ) : (
                        <ChevronRight className="h-3.5 w-3.5 text-[var(--text-muted)] shrink-0 mt-0.5 opacity-60" />
                      )}
                    </div>

                    {cleanDetail && (
                      <p className="text-[11.5px] text-[var(--text-secondary)] leading-relaxed line-clamp-2 mt-0.5">
                        {cleanDetail}
                      </p>
                    )}

                    <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[10.5px] font-mono text-[var(--text-muted)]">
                      <span className="px-1.5 py-0.5 rounded bg-slate-500/10 text-[var(--text-secondary)]">
                        {sourceBadgeLabel(a.source, L)}
                      </span>
                      {a.node_id && <span>{a.node_id}</span>}
                      <span>·</span>
                      <span>{fmtRelative(a.updated_ts || a.ts)}</span>
                      <span>·</span>
                      <span
                        className={
                          isActive
                            ? isCrit
                              ? 'text-rose-400 font-semibold'
                              : isInfo
                              ? 'text-sky-400 font-semibold'
                              : 'text-amber-400 font-semibold'
                            : a.status === 'acknowledged'
                            ? 'text-sky-300'
                            : 'text-sky-400'
                        }
                      >
                        {isActive
                          ? isInfo
                            ? L('Info', 'Info')
                            : L('Active', 'Aktif')
                          : a.status === 'acknowledged'
                          ? L('Read', 'Ditandai')
                          : isSSH
                          ? L('Verified', 'Terverifikasi')
                          : L('Resolved', 'Teratasi')}
                      </span>
                    </div>
                  </div>
                </div>
              )
            })
          )}
        </div>

        {/* Clean Footer */}
        <div className="px-4 py-2.5 border-t border-[var(--border-subtle)] flex items-center justify-between text-[11.5px] shrink-0 bg-slate-500/[0.03]">
          <button
            type="button"
            onClick={() => {
              onClose()
              onNavigate('security')
            }}
            className="text-sky-400 hover:text-sky-300 font-medium cursor-pointer inline-flex items-center gap-1"
          >
            <span>{L('All Alerts & Audit', 'Semua Alert & Audit')}</span>
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={() => {
              onClose()
              onNavigate('settings')
            }}
            className="text-[var(--text-muted)] hover:text-[var(--text-primary)] font-medium cursor-pointer"
          >
            {L('Alert Rules', 'Atur Notifikasi')}
          </button>
        </div>
      </div>
    </>
  )
})
