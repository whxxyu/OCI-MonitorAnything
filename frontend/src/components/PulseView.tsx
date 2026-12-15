import React, { memo, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  Clock,
  Globe,
  Plus,
  Send,
  Server,
  Share2,
  ShieldCheck,
  Terminal,
  Trash2,
} from 'lucide-react'
import type { NavTab, OverviewNode, OverviewPayload } from '../types'
import { api } from '../lib/api'
import { calcFleetSpecs, fmtBitrate, fmtBytes, fmtMoney, fmtRelative, fmtUptime } from '../lib/format'
import { shortCity, useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'
import { AuroraWave, ProgressBar } from './Charts'
import { OnboardingCard } from './OnboardingCard'

interface PulseViewProps {
  data: OverviewPayload
  demoMode?: boolean
  telegramConfigured?: boolean
  onOpenNode: (target: 'compute' | 'services' | 'storage', nodeId: string) => void
  onNavigate: (tab: NavTab) => void
  onQuickDigest: () => void
  onShareCard?: () => void
  onAddNode?: () => void
  onUpdated?: () => void
  onNotify?: (msg: string, tone?: 'success' | 'error' | 'warning' | 'info', durationMs?: number) => void
  onServerDeleted?: (nodeId: string, wasOnline: boolean) => void
  digestBusy: boolean
}

const NODE_GRADIENTS: [string, string][] = [
  ['#e2e8f0', '#38bdf8'],
  ['#94a3b8', '#7dd3fc'],
  ['#cbd5e1', '#22d3ee'],
  ['#64748b', '#38bdf8'],
]

export const PulseView: React.FC<PulseViewProps> = memo(
  ({
    data,
    demoMode,
    telegramConfigured,
    onOpenNode,
    onNavigate,
    onQuickDigest,
    onShareCard,
    onAddNode,
    onUpdated,
    onNotify,
    onServerDeleted,
    digestBusy,
  }) => {
    const { lang, L } = useI18n()
    const { maskTarget } = usePrivacy()
    const [deleteTarget, setDeleteTarget] = useState<OverviewNode | null>(null)
    const [deleting, setDeleting] = useState(false)

    const confirmDeleteNode = async () => {
      if (!deleteTarget) return
      const target = deleteTarget
      const wasOnline = target.status === 'online'
      setDeleting(true)
      try {
        const res = await api.deleteNode(target.id)
        setDeleteTarget(null)
        if (res.simulated) {
          onNotify?.(
            res.message ||
              L(
                'Demo mode: server removal simulated (demo servers stay intact).',
                'Mode demo: penghapusan server disimulasikan (server demo tetap utuh).'
              ),
            'warning'
          )
          return
        }
        onServerDeleted?.(target.id, wasOnline)
        if (wasOnline) {
          onNotify?.(
            L(
              `Cleared ${target.id} history. Its agent is still running and will reconnect unless stopped.`,
              `Riwayat ${target.id} dihapus. Agen masih aktif dan akan muncul lagi jika belum dihentikan.`
            ),
            'warning',
            6000
          )
        } else {
          onNotify?.(
            res.message ||
              L(
                `Server ${target.id} and its history permanently removed.`,
                `Server ${target.id} beserta riwayatnya berhasil dihapus permanen.`
              ),
            'success'
          )
        }
        onUpdated?.()
      } catch (err) {
        onNotify?.(err instanceof Error ? err.message : L('Failed to remove server', 'Gagal menghapus server'), 'error')
      } finally {
        setDeleting(false)
      }
    }
    const { summary, nodes, probes, alerts, interconnect, recent_audit } = data
    const score = summary.health_score ?? 100
    // Only surface unacknowledged real system/endpoint/cost incidents on Overview;
    // SSH login notices stay in the Bell & Security log without turning the dashboard yellow.
    const activeAlerts = alerts.filter(
      (a) => a.status === 'active' && a.severity !== 'info' && a.source !== 'ssh-watchdog'
    )
    const sslList = probes
      .map((p) => p.latest?.ssl_days_left)
      .filter((d): d is number => d !== null && d !== undefined)
    const minSSL = sslList.length ? Math.min(...sslList) : null

    const ringR = 34
    const ringC = 2 * Math.PI * ringR
    const ringOff = ringC - (Math.max(0, Math.min(100, score)) / 100) * ringC
    const scoreStroke = score >= 90 ? 'url(#hero-score-grad)' : score >= 70 ? '#f59e0b' : '#f43f5e'
    const specs = calcFleetSpecs(nodes)

    // Distinct human-friendly active regions
    const regionCities = Array.from(
      new Set(
        nodes
          .map((n) => shortCity(n.region || n.finops?.region, lang))
          .filter((r) => Boolean(r))
      )
    )

    // Dynamic 3rd KPI: Inter-region peer RTT if multi-node, else Edge RTT (Cloudflare)
    const peers = interconnect?.peers ?? []
    const primaryPeer = peers[0]
    const reachablePeers = peers.filter((p) => p.reachable && p.rtt_ms > 0)
    const avgPeerRtt =
      reachablePeers.length > 0
        ? reachablePeers.reduce((acc, p) => acc + p.rtt_ms, 0) / reachablePeers.length
        : null
    const linkLabel =
      peers.length > 1
        ? L(`Mesh Avg (${peers.length})`, `Rerata Mesh (${peers.length})`)
        : primaryPeer
        ? `${shortCity(interconnect?.hub_region, lang) || 'Hub'} ⇄ ${shortCity(primaryPeer.region, lang) || primaryPeer.node_id}`
        : L('Edge RTT (CF)', 'RTT Edge (CF)')
    const primaryPeerNode = primaryPeer ? nodes.find((n) => n.id === primaryPeer.node_id) : undefined
    const linkValue =
      peers.length > 1
        ? avgPeerRtt !== null
          ? `${avgPeerRtt.toFixed(1)}ms`
          : 'WSS'
        : primaryPeer
        ? primaryPeer.reachable
          ? `${primaryPeer.rtt_ms.toFixed(1)}ms`
          : primaryPeerNode?.live?.connected
          ? 'WSS'
          : '—'
        : interconnect?.cloudflare_ms
        ? `${interconnect.cloudflare_ms.toFixed(1)}ms`
        : '—'

    return (
      <div className="space-y-6">
        {/* Guided Onboarding Checklist (only shown for incomplete non-demo setups) */}
        <OnboardingCard
          data={data}
          demoMode={demoMode}
          telegramConfigured={telegramConfigured}
          onNavigate={onNavigate}
          onAddNode={onAddNode}
        />

        {/* Alert Banner (only if active incidents exist) */}
        {activeAlerts.length > 0 && (
          <div
            onClick={() => onNavigate('security')}
            className="rounded-xl px-4 py-3 bg-amber-500/10 border border-amber-500/30 flex items-center justify-between gap-3 cursor-pointer"
          >
            <div className="flex items-center gap-2.5 min-w-0 text-xs">
              <AlertTriangle className="h-4 w-4 text-amber-400 shrink-0" />
              <span className="font-semibold text-[var(--text-primary)] truncate">
                {activeAlerts[0].title}
              </span>
              {activeAlerts.length > 1 && (
                <span className="font-mono text-amber-400 shrink-0">
                  +{activeAlerts.length - 1} {L('more', 'lainnya')}
                </span>
              )}
            </div>
            <span className="text-xs font-mono text-amber-400 shrink-0">
              {L('Review →', 'Lihat →')}
            </span>
          </div>
        )}

        {/* 1. Hero Banner: Health Score Ring + Core Pulse + Instant Action */}
        <section className="luxury-hero rounded-2xl p-5 sm:p-6">
          <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-6">
            <div className="flex items-center gap-5">
              {/* Circular Fleet Score Ring */}
              <div className="relative h-20 w-20 shrink-0">
                <svg viewBox="0 0 80 80" className="h-20 w-20 -rotate-90 overflow-visible">
                  <defs>
                    <linearGradient id="hero-score-grad" x1="0" y1="0" x2="1" y2="1">
                      <stop offset="0%" style={{ stopColor: 'var(--ring-start)' }} />
                      <stop offset="52%" style={{ stopColor: 'var(--ring-mid)' }} />
                      <stop offset="100%" style={{ stopColor: 'var(--ring-end)' }} />
                    </linearGradient>
                  </defs>
                  <circle
                    cx="40"
                    cy="40"
                    r={ringR}
                    fill="none"
                    stroke="var(--ring-track)"
                    strokeWidth="5.5"
                  />
                  <circle
                    cx="40"
                    cy="40"
                    r={ringR}
                    fill="none"
                    stroke={scoreStroke}
                    strokeWidth="5.5"
                    strokeLinecap="round"
                    strokeDasharray={ringC}
                    strokeDashoffset={ringOff}
                    style={
                      score >= 90
                        ? { filter: 'drop-shadow(0 0 7px rgba(56,189,248,0.45))' }
                        : undefined
                    }
                  />
                </svg>
                <div className="absolute inset-0 flex flex-col items-center justify-center font-mono">
                  <span className="text-xl font-bold text-[var(--text-primary)] leading-none tabular">
                    {score}
                  </span>
                  <span className="text-[9px] uppercase tracking-[0.14em] text-[var(--text-muted)] mt-1">
                    {L('SCORE', 'SKOR')}
                  </span>
                </div>
              </div>

              <div className="space-y-1.5 min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span
                    className={`inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[10.5px] font-mono border whitespace-nowrap ${
                      activeAlerts.length === 0
                        ? 'bg-sky-400/10 border-sky-400/25 text-sky-300'
                        : 'bg-amber-500/12 border-amber-500/30 text-amber-300'
                    }`}
                  >
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        activeAlerts.length === 0 ? 'dot-live' : 'bg-amber-400'
                      }`}
                    />
                    {activeAlerts.length === 0
                      ? L('ALL SYSTEMS OPERATIONAL', 'SEMUA SISTEM NORMAL')
                      : `${activeAlerts.length} ${L('ACTIVE ALERTS', 'PERINGATAN AKTIF')}`}
                  </span>
                  {nodes.length > 0 && (
                    <span className="text-xs font-mono text-[var(--text-muted)] hidden sm:inline">
                      {specs.cores} OCPU · {specs.ramGB} GiB RAM · {specs.storageGB} GB Disk
                    </span>
                  )}
                </div>
                <h1 className="text-lg sm:text-xl font-bold tracking-tight text-[var(--text-primary)]">
                  {L('Oracle Cloud Control Plane', 'Panel Kontrol Oracle Cloud')}
                </h1>
                <p className="text-xs sm:text-sm text-[var(--text-secondary)]">
                  {nodes.length === 0
                    ? L('Waiting for agent telemetry...', 'Menunggu koneksi agen server...')
                    : nodes.length === 1
                    ? (
                      <>
                        {L('1 active server', '1 server aktif')}
                        {regionCities.length > 0 && (
                          <>
                            {' '}
                            (<span className="font-mono text-[var(--text-primary)]">{regionCities[0]}</span>)
                          </>
                        )}
                      </>
                    )
                    : (
                      <>
                        {L(`${nodes.length} active servers`, `${nodes.length} server aktif`)}
                        {regionCities.length > 0 && (
                          <>
                            {' '}
                            (
                            <span className="font-mono text-[var(--text-primary)]">
                              {regionCities.length > 3
                                ? `${regionCities.slice(0, 3).join(' · ')} +${regionCities.length - 3}`
                                : regionCities.join(' · ')}
                            </span>
                            )
                          </>
                        )}
                      </>
                    )}
                  {' · '}
                  <span
                    className={`font-mono font-semibold whitespace-nowrap ${
                      summary.cost_mtd_total > 0.009 ? 'text-rose-400' : 'text-sky-300'
                    }`}
                  >
                    {summary.cost_mtd_total > 0.009
                      ? L('Active Spend Detected', 'Tagihan Aktif Terdeteksi')
                      : L('Always Free · $0/mo', 'Always Free · $0/bln')}
                  </span>
                </p>
              </div>
            </div>

            {/* 3 Hero Metrics + Digest CTA */}
            <div className="flex flex-col sm:flex-row sm:items-center gap-4 sm:gap-6 pt-4 lg:pt-0 border-t lg:border-t-0 border-[var(--border-subtle)]">
              <div className="grid grid-cols-3 sm:flex sm:items-center gap-3 sm:gap-5">
                <button onClick={() => onNavigate('finops')} className="text-left cursor-pointer group">
                  <div className="text-[11px] text-[var(--text-muted)] group-hover:text-[var(--text-secondary)] transition-colors">
                    {L('OCI Spend', 'Biaya OCI')}
                  </div>
                  <div
                    className={`text-base sm:text-xl font-bold font-mono whitespace-nowrap mt-0.5 tabular ${
                      summary.cost_mtd_total > 0.009 ? 'text-rose-400' : 'text-[var(--text-primary)]'
                    }`}
                  >
                    {fmtMoney(summary.cost_mtd_total, summary.currency)}
                  </div>
                </button>

                <div className="hidden sm:block h-9 w-px bg-[var(--border-subtle)]" />

                <button onClick={() => onNavigate('endpoints')} className="text-left cursor-pointer">
                  <div className="text-[11px] text-[var(--text-muted)]">Web &amp; SSL</div>
                  <div className="text-base sm:text-xl font-bold font-mono text-[var(--text-primary)] whitespace-nowrap mt-0.5">
                    {summary.probes_healthy}/{summary.probes_total}{' '}
                    <span className="text-[11px] sm:text-xs font-normal text-cyan-400">
                      {minSSL !== null ? `${minSSL}${L('d+', 'h+')}` : ''}
                    </span>
                  </div>
                </button>

                <div className="hidden sm:block h-9 w-px bg-[var(--border-subtle)]" />

                <button onClick={() => onNavigate('network')} className="text-left cursor-pointer">
                  <div className="text-[11px] text-[var(--text-muted)] truncate max-w-[110px]">
                    {linkLabel}
                  </div>
                  <div className="text-base sm:text-xl font-bold font-mono text-cyan-400 whitespace-nowrap mt-0.5">
                    {linkValue}
                  </div>
                </button>
              </div>

              <div className="flex items-center gap-2 w-full sm:w-auto">
                {onShareCard && (
                  <button
                    onClick={onShareCard}
                    title={L('Export Privacy-Safe HD Status Card (PNG)', 'Buat Kartu Status HD Bebas IP/OCID (PNG)')}
                    className="px-3 py-2.5 sm:py-2 rounded-xl text-xs font-mono aurora-elevated hover:border-sky-400/35 text-[var(--text-secondary)] hover:text-sky-300 inline-flex items-center justify-center gap-1.5 cursor-pointer whitespace-nowrap"
                  >
                    <Share2 className="h-3.5 w-3.5 text-sky-400" />
                    <span>{L('Share Card', 'Bagikan')}</span>
                  </button>
                )}
                <button
                  onClick={onQuickDigest}
                  disabled={digestBusy}
                  className="flex-1 sm:flex-none px-4 py-2.5 sm:py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50 whitespace-nowrap"
                >
                  <Send className="h-3.5 w-3.5" />
                  {digestBusy
                    ? L('Sending...', 'Mengirim...')
                    : L('Telegram Report', 'Laporan Telegram')}
                </button>
              </div>
            </div>
          </div>
        </section>

        {/* 2. Adaptive Compute Node Cards (1-Node Focused or N-Node Fleet Grid) */}
        {nodes.length === 0 ? (
          <section className="aurora-card rounded-2xl p-8 text-center space-y-3">
            <Server className="h-8 w-8 text-cyan-400 mx-auto opacity-80" />
            <h2 className="text-sm font-bold text-[var(--text-primary)]">
              {L('No OCI Servers Connected Yet', 'Belum Ada Server OCI Terhubung')}
            </h2>
            <p className="text-xs text-[var(--text-muted)] max-w-md mx-auto">
              {L(
                'Install the lightweight Go agent on your Oracle Cloud instance to stream real-time telemetry, FinOps quotas, and Always Free protection.',
                'Pasang agen Go ringan di server Oracle Cloud untuk memantau telemetri, kuota FinOps, dan proteksi Always Free secara langsung.'
              )}
            </p>
            {onAddNode && (
              <button
                onClick={onAddNode}
                className="px-4 py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center gap-1.5 cursor-pointer"
              >
                <Plus className="h-3.5 w-3.5" />
                {L('Add OCI Server', 'Tambah Server OCI')}
              </button>
            )}
          </section>
        ) : nodes.length === 1 ? (
          <section className="grid grid-cols-1 lg:grid-cols-12 gap-4">
            <div className="lg:col-span-8">
              <PulseNodeCard
                node={nodes[0]}
                idx={0}
                onTelemetry={() => onOpenNode('compute', nodes[0].id)}
                onLogs={(e) => {
                  e.stopPropagation()
                  onOpenNode('services', nodes[0].id)
                }}
                onRemove={(e) => {
                  e.stopPropagation()
                  setDeleteTarget(nodes[0])
                }}
              />
            </div>
            <div className="lg:col-span-4 aurora-card rounded-2xl p-5 flex flex-col justify-between gap-4">
              <div className="space-y-2.5">
                <div className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[10.5px] font-mono bg-cyan-500/12 border border-cyan-500/25 text-cyan-400">
                  {L('SINGLE-INSTANCE MODE', 'MODE SATU SERVER')}
                </div>
                <h3 className="text-sm font-bold text-[var(--text-primary)]">
                  {L('Multi-Region Ready', 'Siap Multi-Wilayah')}
                </h3>
                <p className="text-xs text-[var(--text-muted)] leading-relaxed">
                  {L(
                    'Running cleanly in All-in-One mode. Add more OCI instances from any region or tenancy anytime to unlock inter-region RTT mesh and side-by-side fleet comparisons.',
                    'Berjalan optimal dalam mode All-in-One. Tambahkan server OCI lain dari wilayah atau akun berbeda kapan saja untuk membuka peta latensi antar wilayah dan perbandingan server.'
                  )}
                </p>
              </div>
              {onAddNode && (
                <button
                  onClick={onAddNode}
                  className="w-full px-3.5 py-2.5 rounded-xl text-xs font-semibold aurora-elevated hover:border-cyan-500/40 text-cyan-400 inline-flex items-center justify-center gap-1.5 cursor-pointer transition-colors"
                >
                  <Plus className="h-3.5 w-3.5" />
                  {L('Connect Another OCI Server', 'Hubungkan Server OCI Lain')}
                </button>
              )}
            </div>
          </section>
        ) : (
          <section className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {nodes.map((node, idx) => (
              <PulseNodeCard
                key={node.id}
                node={node}
                idx={idx}
                onTelemetry={() => onOpenNode('compute', node.id)}
                onLogs={(e) => {
                  e.stopPropagation()
                  onOpenNode('services', node.id)
                }}
                onRemove={(e) => {
                  e.stopPropagation()
                  setDeleteTarget(node)
                }}
              />
            ))}
          </section>
        )}

        {/* 3. Bottom Row: Quick Endpoint Status Strip + Live Operations Feed */}
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          <div className="lg:col-span-6 aurora-card rounded-2xl p-5 space-y-3.5">
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-2">
                <Globe className="h-3.5 w-3.5 text-sky-400" />
                {L('Fastest Monitored Endpoints', 'Endpoint Produksi Tercepat')}
              </h3>
              <button
                onClick={() => onNavigate('endpoints')}
                className="text-xs font-mono text-cyan-400 hover:text-cyan-300 inline-flex items-center gap-1 cursor-pointer"
              >
                {L('All Endpoints', 'Semua Endpoint')} <ArrowRight className="h-3.5 w-3.5" />
              </button>
            </div>

            {probes.length === 0 ? (
              <div className="py-6 text-xs font-mono text-[var(--text-muted)] flex items-center justify-between gap-3">
                <span>{L('No HTTPS endpoints monitored yet.', 'Belum ada endpoint HTTPS yang dipantau.')}</span>
                <button
                  onClick={() => onNavigate('endpoints')}
                  className="text-cyan-400 hover:text-cyan-300 cursor-pointer shrink-0"
                >
                  + {L('Add', 'Tambah')}
                </button>
              </div>
            ) : (
              <div className="divide-y divide-[var(--border-subtle)]">
                {[...probes]
                  .sort((a, b) => (a.latest?.ttfb_ms ?? 9999) - (b.latest?.ttfb_ms ?? 9999))
                  .slice(0, 5)
                  .map((p) => (
                    <div
                      key={p.id}
                      onClick={() => onNavigate('endpoints')}
                      className="py-2.5 flex items-center justify-between gap-3 cursor-pointer hover:opacity-85"
                    >
                      <div className="flex items-center gap-2.5 min-w-0">
                        <span
                          className={`h-1.5 w-1.5 rounded-full shrink-0 ${
                            p.latest?.ok ? 'dot-live' : 'bg-rose-500'
                          }`}
                        />
                        <span className="text-xs sm:text-sm font-medium text-[var(--text-primary)] truncate">
                          {p.name}
                        </span>
                      </div>
                      <div className="flex items-center gap-3 font-mono text-xs shrink-0 whitespace-nowrap">
                        <span className="text-cyan-400 font-semibold">
                          {p.latest ? `${p.latest.ttfb_ms}ms` : '—'}
                        </span>
                        <span className="text-[var(--text-muted)] w-12 text-right">
                          {p.latest?.ssl_days_left != null
                            ? `${p.latest.ssl_days_left} ${L('d', 'hr')}`
                            : 'TLS'}
                        </span>
                      </div>
                    </div>
                  ))}
              </div>
            )}
          </div>

          <div className="lg:col-span-6 aurora-card rounded-2xl p-5 space-y-3.5">
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-2">
                <Clock className="h-3.5 w-3.5 text-cyan-400" />
                {L('Recent Operational Activity', 'Aktivitas Terkini')}
              </h3>
              <button
                onClick={() => onNavigate('security')}
                className="text-xs font-mono text-cyan-400 hover:text-cyan-300 inline-flex items-center gap-1 cursor-pointer"
              >
                {L('Audit Trail', 'Riwayat Audit')} <ArrowRight className="h-3.5 w-3.5" />
              </button>
            </div>

            {!recent_audit || recent_audit.length === 0 ? (
              <div className="py-6 text-xs font-mono text-[var(--text-muted)]">
                {L('No operator activity recorded yet.', 'Belum ada catatan aktivitas operator.')}
              </div>
            ) : (
              <div className="divide-y divide-[var(--border-subtle)] text-xs">
                {recent_audit.slice(0, 5).map((ev) => (
                  <div key={ev.id} className="py-2.5 flex items-center justify-between gap-3">
                    <div className="min-w-0">
                      <span className="font-mono text-cyan-400 font-medium">{ev.action}</span>
                      <span className="text-[var(--text-muted)] mx-1.5">·</span>
                      <span className="font-mono text-[var(--text-primary)]">{maskTarget(ev.target)}</span>
                    </div>
                    <span className="font-mono text-[11px] text-[var(--text-muted)] shrink-0 whitespace-nowrap">
                      {fmtRelative(ev.ts)}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>

        {/* Delete Offline Server Confirmation Modal */}
        {deleteTarget && (
          <div
            className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
            onClick={() => !deleting && setDeleteTarget(null)}
          >
            <div
              className="aurora-overlay rounded-2xl w-full max-w-sm max-h-[90vh] overflow-y-auto p-5 space-y-4"
              onClick={(e) => e.stopPropagation()}
            >
              <div>
                <h4 className="text-sm font-bold text-[var(--text-primary)]">
                  {L(`Remove server "${deleteTarget.id}"?`, `Hapus server "${deleteTarget.id}"?`)}
                </h4>
                <p className="text-xs text-[var(--text-secondary)] mt-1 leading-relaxed">
                  {L(
                    'This permanently removes the server and its stored metrics, FinOps snapshots, and alerts from the Hub.',
                    'Tindakan ini akan menghapus permanen server beserta riwayat metrik, FinOps, dan peringatannya dari Hub.'
                  )}
                </p>
              </div>
              <div className="flex justify-end gap-2">
                <button
                  onClick={() => setDeleteTarget(null)}
                  disabled={deleting}
                  className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer disabled:opacity-50"
                >
                  {L('Cancel', 'Batal')}
                </button>
                <button
                  onClick={confirmDeleteNode}
                  disabled={deleting}
                  className="px-4 py-2 rounded-xl text-xs font-semibold bg-rose-500 hover:bg-rose-400 text-white cursor-pointer disabled:opacity-50"
                >
                  {deleting ? L('Removing...', 'Menghapus...') : L('Remove Server', 'Hapus Server')}
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    )
  }
)

const PulseNodeCard: React.FC<{
  node: OverviewNode
  idx: number
  onTelemetry: () => void
  onLogs: (e: React.MouseEvent) => void
  onRemove?: (e: React.MouseEvent) => void
}> = ({ node, idx, onTelemetry, onLogs, onRemove }) => {
  const { lang, L } = useI18n()
  const m = node.live?.metric
  const fo = node.finops
  const online = node.status === 'online'
  const svcs = node.live?.services ?? []
  const svcsUp = svcs.filter((s) => s.active_state === 'active').length
  const [fromColor, toColor] = NODE_GRADIENTS[idx % NODE_GRADIENTS.length]
  const reg = node.region || fo?.region || ''
  const city = shortCity(reg, lang)
  const regionDisplay = reg && city && city.toLowerCase() !== reg.toLowerCase() ? `${city} · ${reg}` : reg || 'Oracle Cloud'

  const sparkVals = node.live?.spark_cpu ?? []
  const sparkPeak = sparkVals.length ? Math.max(...sparkVals) : 25
  const sparkMax = Math.max(50, Math.min(100, Math.ceil((sparkPeak * 1.45) / 10) * 10))

  return (
    <div
      onClick={onTelemetry}
      className="aurora-card-interactive rounded-2xl p-5 space-y-4 cursor-pointer h-full flex flex-col justify-between"
    >
      <div className="space-y-4">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2 min-w-0">
              <span className={`h-2 w-2 rounded-full shrink-0 ${online ? 'dot-live' : 'bg-rose-500'}`} />
              <h2 className="text-[15px] sm:text-base font-bold font-mono text-[var(--text-primary)] truncate">{node.id}</h2>
              <span className="hidden sm:inline text-[11px] font-mono text-[var(--text-muted)] whitespace-nowrap shrink-0">
                {L('Up', 'Aktif')} {fmtUptime(m?.uptime_sec)}
              </span>
            </div>
            <p className="text-xs text-[var(--text-muted)] mt-1 truncate">
              <span className="sm:hidden font-mono">{L('Up', 'Aktif')} {fmtUptime(m?.uptime_sec)} · </span>
              {regionDisplay} · {node.cpu_cores} OCPU · {fmtBytes(node.ram_total_bytes, 0)} RAM
            </p>
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            {!online && onRemove && (
              <button
                onClick={onRemove}
                title={L('Remove offline server', 'Hapus server offline')}
                className="px-2.5 py-1.5 rounded-lg text-xs font-mono bg-rose-500/12 border border-rose-500/30 text-rose-300 hover:bg-rose-500/20 inline-flex items-center gap-1 cursor-pointer transition-colors"
              >
                <Trash2 className="h-3.5 w-3.5" /> {L('Remove', 'Hapus')}
              </button>
            )}
            <button
              onClick={onLogs}
              className="px-2.5 py-1.5 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-secondary)] hover:text-[var(--text-primary)] inline-flex items-center gap-1.5 cursor-pointer transition-colors"
            >
              <Terminal className="h-3.5 w-3.5 text-sky-400" /> {L('Logs', 'Log')}
            </button>
          </div>
        </div>

        <AuroraWave
          data={sparkVals}
          fromColor={fromColor}
          toColor={toColor}
          max={sparkMax}
          height={46}
        />

        <div className="aurora-elevated rounded-xl px-3.5 py-3 grid grid-cols-3 gap-3.5">
          <div className="space-y-1.5">
            <div className="flex justify-between text-xs">
              <span className="text-[var(--text-muted)]">CPU</span>
              <span className="font-mono font-semibold text-[var(--text-primary)] tabular">
                {m ? `${m.cpu_pct.toFixed(1)}%` : '—'}
              </span>
            </div>
            <ProgressBar value={m?.cpu_pct ?? 0} tone="aurora" height={4} />
          </div>
          <div className="space-y-1.5">
            <div className="flex justify-between text-xs">
              <span className="text-[var(--text-muted)]">RAM</span>
              <span className="font-mono font-semibold text-[var(--text-primary)] tabular">
                {m ? `${m.ram_pct.toFixed(1)}%` : '—'}
              </span>
            </div>
            <ProgressBar value={m?.ram_pct ?? 0} tone="cyan" height={4} />
          </div>
          <div className="space-y-1.5">
            <div className="flex justify-between text-xs">
              <span className="text-[var(--text-muted)]">Disk</span>
              <span className="font-mono font-semibold text-[var(--text-primary)] tabular">
                {m ? `${m.disk_used_pct.toFixed(1)}%` : '—'}
              </span>
            </div>
            <ProgressBar value={m?.disk_used_pct ?? 0} tone="platinum" height={4} />
          </div>
        </div>
      </div>

      <div className="pt-3 border-t border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2 text-xs font-mono">
        <div className="flex items-center gap-3 text-[var(--text-muted)]">
          <span>
            {L('Net', 'Jaringan')} {m ? fmtBitrate(m.net_rx_bps + m.net_tx_bps) : '—'}
          </span>
          <span>·</span>
          <span>
            <Activity className="h-3 w-3 inline mr-1 text-sky-400" />
            {svcsUp}/{svcs.length} {L('services', 'layanan')}
          </span>
        </div>

        <span
          className={`inline-flex items-center gap-1.5 whitespace-nowrap ${
            fo && !fo.idle_safe ? 'text-amber-400' : 'text-sky-300'
          }`}
        >
          <ShieldCheck className="h-3.5 w-3.5" />
          Idle{' '}
          {fo?.idle_cpu_p95 != null
            ? `${fo.idle_cpu_p95.toFixed(0)}%/${(fo.idle_ram_p95 ?? 0).toFixed(0)}%`
            : L('Safe', 'Aman')}
        </span>
      </div>
    </div>
  )
}
