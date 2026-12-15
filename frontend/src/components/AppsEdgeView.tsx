import React, { useMemo, useState } from 'react'
import {
  CheckCircle2,
  ExternalLink,
  Gauge,
  Globe,
  Layers,
  Lock,
  Plus,
  RefreshCw,
  RotateCw,
  Terminal,
  Trash2,
  X,
  XCircle,
} from 'lucide-react'
import type { OverviewNode, ProbeView, ServiceInfo } from '../types'
import { api } from '../lib/api'
import { fmtBytes, fmtUptime } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'
import { ProgressBar } from './Charts'

interface AppsEdgeViewProps {
  nodes: OverviewNode[]
  probes: ProbeView[]
  onOpenLogs: (nodeId: string, unit: string) => void
  onUpdated: () => void
}

interface DiscoveredSvcRow {
  nodeId: string
  svc: ServiceInfo
}

export const AppsEdgeView: React.FC<AppsEdgeViewProps> = ({
  nodes,
  probes,
  onOpenLogs,
  onUpdated,
}) => {
  const { L } = useI18n()
  const { maskDomain, maskURL } = usePrivacy()
  const [nodeFilter, setNodeFilter] = useState<string>('ALL')
  const [sweeping, setSweeping] = useState(false)
  const [showAdd, setShowAdd] = useState(false)
  const [name, setName] = useState('')
  const [url, setUrl] = useState('https://')
  const [nodeHint, setNodeHint] = useState(nodes[0]?.id || 'external')
  const [category, setCategory] = useState('app')
  const [formErr, setFormErr] = useState('')
  const [confirmRestart, setConfirmRestart] = useState<{ nodeId: string; unit: string; name: string } | null>(null)
  const [confirmDelete, setConfirmDelete] = useState<ProbeView | null>(null)
  const [restarting, setRestarting] = useState(false)
  const [toast, setToast] = useState('')

  const healthyCount = probes.filter((p) => p.latest?.ok).length
  const avgTtfb = probes.length
    ? Math.round(probes.reduce((acc, p) => acc + (p.latest?.ttfb_ms ?? 0), 0) / probes.length)
    : 0
  const avgUptime = probes.length
    ? probes.reduce((acc, p) => acc + (p.uptime_24h_pct ?? 100), 0) / probes.length
    : 100
  const minSSL = (() => {
    const list = probes
      .map((p) => p.latest?.ssl_days_left)
      .filter((d): d is number => d !== null && d !== undefined)
    return list.length ? Math.min(...list) : null
  })()

  // Universal dynamic service catalog discovered automatically from connected agents
  const discoveredServices = useMemo<DiscoveredSvcRow[]>(() => {
    const rows: DiscoveredSvcRow[] = []
    for (const n of nodes) {
      if (nodeFilter !== 'ALL' && n.id !== nodeFilter) continue
      for (const s of n.live?.services ?? []) {
        rows.push({ nodeId: n.id, svc: s })
      }
    }
    return rows
  }, [nodes, nodeFilter])

  const filteredProbes = useMemo(
    () => probes.filter((p) => nodeFilter === 'ALL' || !p.node_hint || p.node_hint === nodeFilter),
    [probes, nodeFilter]
  )

  const sortedByLatency = [...filteredProbes].sort(
    (a, b) => (a.latest?.ttfb_ms ?? 9999) - (b.latest?.ttfb_ms ?? 9999)
  )
  const maxLatency = Math.max(100, ...sortedByLatency.map((p) => p.latest?.ttfb_ms ?? 0))

  const sortedBySSL = [...filteredProbes]
    .filter((p) => p.latest?.ssl_days_left !== null && p.latest?.ssl_days_left !== undefined)
    .sort((a, b) => (a.latest?.ssl_days_left ?? 999) - (b.latest?.ssl_days_left ?? 999))

  const runSweep = async () => {
    setSweeping(true)
    try {
      await api.runProbes()
      onUpdated()
    } finally {
      setSweeping(false)
    }
  }

  const doRestart = async () => {
    if (!confirmRestart) return
    setRestarting(true)
    setToast('')
    try {
      await api.serviceAction(confirmRestart.nodeId, confirmRestart.unit, 'restart')
      setToast(
        L(
          `${confirmRestart.name} (${confirmRestart.nodeId}) restarted.`,
          `${confirmRestart.name} (${confirmRestart.nodeId}) berhasil di-restart.`
        )
      )
      setConfirmRestart(null)
    } catch (err) {
      setToast(err instanceof Error ? err.message : L('Restart failed', 'Restart gagal'))
      setConfirmRestart(null)
    } finally {
      setRestarting(false)
    }
  }

  const createProbe = async (e: React.FormEvent) => {
    e.preventDefault()
    setFormErr('')
    try {
      const res = await api.createProbe({
        name,
        url,
        node_hint: nodeHint || nodes[0]?.id || 'external',
        category,
      })
      setName('')
      setUrl('https://')
      setShowAdd(false)
      if (res.message) setToast(res.message)
      onUpdated()
    } catch (err) {
      setFormErr(err instanceof Error ? err.message : L('Failed to add endpoint', 'Gagal menambah endpoint'))
    }
  }

  const openAddModal = () => {
    if (!nodeHint && nodes[0]) setNodeHint(nodes[0].id)
    setShowAdd(true)
  }

  return (
    <div className="space-y-6">
      {/* Executive Endpoint & TLS Machined KPI Rail */}
      <section className="aurora-card rounded-2xl grid grid-cols-2 lg:grid-cols-4 overflow-hidden">
        <div className="p-4 sm:p-5 border-b border-r lg:border-b-0 border-[var(--border-subtle)]">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Healthy Endpoints', 'Endpoint Normal')}
          </div>
          <div
            className={`text-xl font-bold font-mono mt-1 tabular ${
              healthyCount < probes.length ? 'text-amber-400' : 'text-[var(--text-primary)]'
            }`}
          >
            {healthyCount}/{probes.length}
          </div>
        </div>
        <div className="p-4 sm:p-5 border-b lg:border-b-0 lg:border-r border-[var(--border-subtle)]">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Average TTFB', 'Rata-Rata TTFB')}
          </div>
          <div className="text-xl font-bold font-mono text-sky-400 mt-1 tabular">{avgTtfb} ms</div>
        </div>
        <div className="p-4 sm:p-5 border-r border-[var(--border-subtle)]">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('24h Availability', 'Uptime 24 Jam')}
          </div>
          <div className="text-xl font-bold font-mono text-[var(--text-primary)] mt-1 tabular">
            {avgUptime.toFixed(2)}%
          </div>
        </div>
        <div className="p-4 sm:p-5">
          <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
            {L('Shortest SSL Left', 'SSL Terdekat')}
          </div>
          <div
            className={`text-xl font-bold font-mono mt-1 tabular ${
              minSSL !== null && minSSL <= 14 ? 'text-amber-400' : 'text-[var(--text-primary)]'
            }`}
          >
            {minSSL !== null ? `${minSSL} ${L('days', 'hari')}` : '—'}
          </div>
        </div>
      </section>

      {/* Filter Pills + Actions */}
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 min-w-0">
        <div className="min-w-0 max-w-full overflow-x-auto no-scrollbar -mx-1 px-1">
          {nodes.length > 1 ? (
            <div className="inline-flex items-center gap-1 p-1 rounded-xl aurora-elevated w-max">
              {['ALL', ...nodes.map((n) => n.id)].map((id) => (
                <button
                  key={id}
                  onClick={() => setNodeFilter(id)}
                  className={`px-3 py-1 rounded-lg text-xs font-mono cursor-pointer whitespace-nowrap transition-colors ${
                    nodeFilter === id
                      ? 'seg-active'
                      : 'border border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  {id === 'ALL' ? L(`All Servers (${nodes.length})`, `Semua Server (${nodes.length})`) : id}
                </button>
              ))}
            </div>
          ) : (
            <div className="text-xs font-mono text-[var(--text-muted)]">
              {L('HTTPS Synthetic Probes & Auto-Discovered Services', 'Pemantauan HTTPS & Layanan Terdeteksi Otomatis')}
            </div>
          )}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            onClick={runSweep}
            disabled={sweeping}
            className="px-3 py-1.5 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] inline-flex items-center gap-1.5 cursor-pointer"
          >
            <RefreshCw className={`h-3.5 w-3.5 text-cyan-400 ${sweeping ? 'animate-spin' : ''}`} />
            {sweeping ? L('Checking...', 'Memeriksa...') : L('Check SSL', 'Cek SSL')}
          </button>
          <button
            onClick={openAddModal}
            className="px-3 py-1.5 rounded-xl text-xs aurora-btn-primary inline-flex items-center gap-1.5 cursor-pointer"
          >
            <Plus className="h-3.5 w-3.5" /> {L('Endpoint', 'Endpoint')}
          </button>
        </div>
      </div>

      {toast && (
        <div className="rounded-xl px-4 py-2.5 text-xs font-mono aurora-card text-sky-300 flex items-center justify-between">
          <span>{toast}</span>
          <button onClick={() => setToast('')} className="cursor-pointer opacity-70">
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* 1. Latency Leaderboard + TLS Expiry Timeline */}
      {probes.length === 0 ? (
        <section className="aurora-card rounded-2xl p-8 text-center space-y-3">
          <Globe className="h-8 w-8 text-cyan-400 mx-auto opacity-80" />
          <h3 className="text-sm font-bold text-[var(--text-primary)]">
            {L('No Monitored HTTPS Endpoints', 'Belum Ada Endpoint HTTPS Dipantau')}
          </h3>
          <p className="text-xs text-[var(--text-muted)] max-w-md mx-auto">
            {L(
              'Add any website, API, webhook, or panel URL to continuously track TTFB latency, HTTP status, 24h uptime, and TLS certificate expiration.',
              'Tambahkan URL website, API, webhook, atau panel untuk memantau latensi TTFB, status HTTP, uptime 24 jam, dan masa berlaku sertifikat TLS secara otomatis.'
            )}
          </p>
          <button
            onClick={openAddModal}
            className="px-4 py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center gap-1.5 cursor-pointer"
          >
            <Plus className="h-3.5 w-3.5" />
            {L('Add First Endpoint', 'Tambah Endpoint Pertama')}
          </button>
        </section>
      ) : (
        <section className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          {/* Latency Leaderboard */}
          <div className="lg:col-span-6 aurora-card rounded-2xl p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-2">
                <Gauge className="h-4 w-4 text-cyan-400" />
                {L('Endpoint Latency Leaderboard (TTFB)', 'Latensi Endpoint (TTFB)')}
              </h3>
              <span className="text-[11px] font-mono text-[var(--text-muted)]">
                {sortedByLatency.length} {L('endpoints', 'endpoint')}
              </span>
            </div>

            <div className="space-y-3">
              {sortedByLatency.map((p) => {
                const ms = p.latest?.ttfb_ms ?? 0
                const pct = Math.max(5, Math.min(100, (ms / maxLatency) * 100))
                const hist = (p.history ?? []).slice(-12)
                return (
                  <div key={p.id} className="space-y-1.5">
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <div className="flex items-center gap-2 min-w-0">
                        <span
                          className={`h-1.5 w-1.5 rounded-full shrink-0 ${
                            p.latest?.ok ? 'dot-live' : 'bg-rose-500'
                          }`}
                        />
                        <a
                          href={p.url}
                          target="_blank"
                          rel="noreferrer"
                          className="font-medium text-[var(--text-primary)] hover:text-cyan-400 truncate inline-flex items-center gap-1"
                        >
                          <span className="truncate">{p.name}</span>
                          <ExternalLink className="h-2.5 w-2.5 opacity-55 shrink-0" />
                        </a>
                        {p.node_hint && (
                          <span className="font-mono text-[10.5px] text-[var(--text-muted)] shrink-0">
                            {p.node_hint}
                          </span>
                        )}
                      </div>
                      <div className="flex items-center gap-2.5 font-mono shrink-0 whitespace-nowrap">
                        {hist.length > 0 && (
                          <div
                            className="hidden sm:flex items-center gap-[2px]"
                            title={`${L('24h Uptime', 'Uptime 24 Jam')}: ${p.uptime_24h_pct.toFixed(1)}%`}
                          >
                            {hist.map((h, idx) => (
                              <span
                                key={idx}
                                className={`w-1 h-3 rounded-full ${
                                  h.ok ? 'bg-sky-400/75' : 'bg-rose-500'
                                }`}
                              />
                            ))}
                          </div>
                        )}
                        <span className="text-[10.5px] text-[var(--text-muted)]">
                          {p.latest?.status_code || '—'}
                        </span>
                        <span className="text-cyan-400 font-semibold w-12 text-right">{ms}ms</span>
                        <button
                          onClick={() => setConfirmDelete(p)}
                          title={L('Delete endpoint', 'Hapus endpoint')}
                          className="text-[var(--text-muted)] hover:text-rose-400 cursor-pointer"
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      </div>
                    </div>
                    <ProgressBar value={pct} tone={ms > 220 ? 'amber' : 'aurora'} height={4} />
                  </div>
                )
              })}
            </div>
          </div>

          {/* SSL Certificate Expiry Timeline */}
          <div className="lg:col-span-6 aurora-card rounded-2xl p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-2">
                <Lock className="h-4 w-4 text-sky-400" />
                {L('TLS Certificate Expiry', 'Masa Berlaku Sertifikat TLS')}
              </h3>
              <span className="text-[11px] font-mono text-[var(--text-muted)]">
                {L('90-Day Scale', 'Skala 90 Hari')}
              </span>
            </div>

            {sortedBySSL.length === 0 ? (
              <div className="py-8 text-center text-xs font-mono text-[var(--text-muted)]">
                {L('No HTTPS certificates detected yet.', 'Belum ada sertifikat HTTPS terdeteksi.')}
              </div>
            ) : (
              <div className="space-y-3">
                {sortedBySSL.map((p) => {
                  const days = p.latest?.ssl_days_left ?? 0
                  const pct = Math.min(100, (days / 90) * 100)
                  return (
                    <div key={p.id} className="space-y-1">
                      <div className="flex items-center justify-between gap-2 text-xs">
                        <span className="font-medium text-[var(--text-primary)] truncate">
                          {maskDomain(p.url)}
                        </span>
                        <span
                          className={`font-mono font-semibold whitespace-nowrap ${
                            days <= 14 ? 'text-amber-400' : 'text-[var(--text-secondary)]'
                          }`}
                        >
                          <span className={days <= 14 ? 'text-amber-400' : 'text-[var(--text-primary)]'}>
                            {days} {L('days', 'hari')}
                          </span>{' '}
                          · {p.latest?.ssl_issuer || 'TLS'}
                        </span>
                      </div>
                      <ProgressBar value={pct} tone={days <= 14 ? 'amber' : 'platinum'} height={4} />
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </section>
      )}

      {/* 2. Universal Auto-Discovered Systemd Services Catalog */}
      {discoveredServices.length > 0 && (
        <section className="space-y-3">
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-2">
              <Layers className="h-4 w-4 text-sky-400" />
              {L('Discovered Services Across Fleet', 'Layanan Terdeteksi di Server')}
            </h3>
            <span className="text-[11px] font-mono text-[var(--text-muted)]">
              {discoveredServices.length} {L('services', 'layanan')}
            </span>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
            {discoveredServices.map(({ nodeId, svc }) => {
              const isUp = svc.active_state === 'active'
              return (
                <div
                  key={`${nodeId}-${svc.unit}`}
                  className="aurora-card-interactive rounded-2xl p-4 flex flex-col justify-between gap-4"
                >
                  <div className="space-y-2">
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex items-center gap-2 min-w-0">
                        {isUp ? (
                          <CheckCircle2 className="h-4 w-4 text-sky-400 shrink-0" />
                        ) : (
                          <XCircle className="h-4 w-4 text-rose-400 shrink-0" />
                        )}
                        <h4 className="text-sm font-semibold text-[var(--text-primary)] truncate">
                          {svc.display_name || svc.unit}
                        </h4>
                      </div>
                      <span className="text-[10.5px] font-mono px-2 py-0.5 rounded-md aurora-elevated text-[var(--text-secondary)] shrink-0">
                        {nodeId}
                      </span>
                    </div>

                    <p className="text-[11px] font-mono text-[var(--text-muted)] truncate">
                      {svc.unit} · {svc.active_state}/{svc.sub_state}
                    </p>

                    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 pt-1 text-[11px] font-mono text-[var(--text-secondary)]">
                      <span>RAM {svc.memory_bytes > 0 ? fmtBytes(svc.memory_bytes) : '—'}</span>
                      <span>·</span>
                      <span>
                        {L('Up', 'Aktif')} {fmtUptime(svc.uptime_sec)}
                      </span>
                      {svc.main_pid > 0 && (
                        <>
                          <span>·</span>
                          <span>PID {svc.main_pid}</span>
                        </>
                      )}
                    </div>
                  </div>

                  <div className="pt-3 border-t border-[var(--border-subtle)] flex items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <button
                        onClick={() => onOpenLogs(nodeId, svc.unit)}
                        className="px-2.5 py-1 rounded-lg text-[11px] font-mono aurora-elevated text-[var(--text-secondary)] hover:text-[var(--text-primary)] inline-flex items-center gap-1 cursor-pointer"
                      >
                        <Terminal className="h-3 w-3 text-cyan-400" /> {L('Logs', 'Log')}
                      </button>
                      {svc.can_control && (
                        <button
                          onClick={() =>
                            setConfirmRestart({
                              nodeId,
                              unit: svc.unit,
                              name: svc.display_name || svc.unit,
                            })
                          }
                          className="px-2.5 py-1 rounded-lg text-[11px] font-mono aurora-elevated text-[var(--text-secondary)] hover:text-amber-400 inline-flex items-center gap-1 cursor-pointer"
                        >
                          <RotateCw className="h-3 w-3" /> {L('Restart', 'Restart')}
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
        </section>
      )}

      {/* Restart Confirmation Modal */}
      {confirmRestart && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => !restarting && setConfirmRestart(null)}
        >
          <div
            className="aurora-overlay rounded-2xl w-full max-w-sm max-h-[90vh] overflow-y-auto p-5 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div>
              <h4 className="text-sm font-bold text-[var(--text-primary)]">
                {L(`Restart ${confirmRestart.name}?`, `Restart ${confirmRestart.name}?`)}
              </h4>
              <p className="text-xs text-[var(--text-secondary)] mt-1">
                {L('Restarting', 'Me-restart')}{' '}
                <span className="font-mono text-cyan-400">{confirmRestart.unit}</span>{' '}
                {L('on', 'di')} <span className="font-mono">{confirmRestart.nodeId}</span>.
              </p>
            </div>
            <div className="flex justify-end gap-2">
              <button
                onClick={() => setConfirmRestart(null)}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                onClick={doRestart}
                disabled={restarting}
                className="px-4 py-2 rounded-xl text-xs font-semibold bg-amber-500 hover:bg-amber-400 text-slate-950 cursor-pointer"
              >
                {restarting ? L('Restarting...', 'Memproses...') : L('Restart', 'Restart')}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Delete Probe Confirmation Modal */}
      {confirmDelete && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => setConfirmDelete(null)}
        >
          <div
            className="aurora-overlay rounded-2xl w-full max-w-sm max-h-[90vh] overflow-y-auto p-5 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div>
              <h4 className="text-sm font-bold text-[var(--text-primary)]">
                {L(`Delete Endpoint ${confirmDelete.name}?`, `Hapus Endpoint ${confirmDelete.name}?`)}
              </h4>
              <p className="text-xs font-mono text-[var(--text-muted)] mt-1 break-all">
                {maskURL(confirmDelete.url)}
              </p>
            </div>
            <div className="flex justify-end gap-2">
              <button
                onClick={() => setConfirmDelete(null)}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                onClick={async () => {
                  try {
                    const res = await api.deleteProbe(confirmDelete.id)
                    if (res.message) setToast(res.message)
                    setConfirmDelete(null)
                    onUpdated()
                  } catch (err) {
                    setToast(err instanceof Error ? err.message : L('Delete failed', 'Gagal menghapus'))
                    setConfirmDelete(null)
                  }
                }}
                className="px-4 py-2 rounded-xl text-xs font-semibold bg-rose-500 hover:bg-rose-400 text-white cursor-pointer"
              >
                {L('Delete', 'Hapus')}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Add Endpoint Modal */}
      {showAdd && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => setShowAdd(false)}
        >
          <form
            onSubmit={createProbe}
            className="aurora-overlay rounded-2xl w-full max-w-md max-h-[90vh] overflow-y-auto p-5 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-[var(--text-primary)]">
                {L('Add Monitored Endpoint', 'Tambah Endpoint Monitor')}
              </h3>
              <button type="button" onClick={() => setShowAdd(false)} className="text-[var(--text-muted)] cursor-pointer">
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="space-y-3">
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={L('Service name (e.g. Production API)', 'Nama layanan (mis. Production API)')}
                required
                className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
              />
              <input
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder="https://app.example.com/"
                required
                className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
              />
              <div className="grid grid-cols-2 gap-3">
                <select
                  value={nodeHint}
                  onChange={(e) => setNodeHint(e.target.value)}
                  className="px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
                >
                  {nodes.map((n) => (
                    <option key={n.id} value={n.id}>
                      {n.id}
                    </option>
                  ))}
                  <option value="external">{L('external', 'eksternal')}</option>
                </select>
                <select
                  value={category}
                  onChange={(e) => setCategory(e.target.value)}
                  className="px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
                >
                  <option value="app">{L('Web App', 'Aplikasi Web')}</option>
                  <option value="api">{L('API / Inference', 'API & Inferensi')}</option>
                  <option value="proxy">{L('Proxy / Tunnel', 'Proxy & Tunnel')}</option>
                  <option value="ops">{L('Operations', 'Operasional')}</option>
                  <option value="webhook">Webhook</option>
                </select>
              </div>
              {formErr && <p className="text-xs text-rose-400 font-mono">{formErr}</p>}
            </div>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setShowAdd(false)}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button type="submit" className="px-4 py-2 rounded-xl text-xs aurora-btn-primary cursor-pointer">
                {L('Save', 'Simpan')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
