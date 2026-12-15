import React, { useEffect, useMemo, useState } from 'react'
import {
  ArrowRight,
  ArrowUpDown,
  Check,
  Clock,
  Columns2,
  Copy,
  Cpu,
  Globe,
  HardDrive,
  MemoryStick,
  Network,
  RefreshCw,
  Search,
  Terminal,
} from 'lucide-react'
import type { MetricSample, OverviewNode } from '../types'
import { api } from '../lib/api'
import { fmtBitrate, fmtBytes, fmtDiskRate, fmtUptime } from '../lib/format'
import { shortCity, useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'
import { EnterpriseChart, ProgressBar } from './Charts'
import { InfraTabs } from './InfraTabs'

interface ComputeViewProps {
  nodes: OverviewNode[]
  activeTab: string // 'compare' | nodeId
  onChangeTab: (tabId: string) => void
  onOpenUnitLogs: (nodeId: string, unit: string) => void
}

const RANGES = ['15m', '1h', '6h', '24h', '7d', '30d'] as const
const CPU_COLORS = ['#38bdf8', '#cbd5e1', '#22d3ee', '#f59e0b', '#34d399', '#a78bfa', '#fb7185', '#60a5fa', '#facc15', '#2dd4bf']
const RAM_COLORS = ['#38bdf8', '#94a3b8', '#22d3ee', '#f59e0b', '#34d399', '#a78bfa', '#fb7185', '#60a5fa', '#facc15', '#2dd4bf']

function alignNearest(
  baseTs: number[],
  other: MetricSample[],
  pick: (s: MetricSample) => number
): number[] {
  if (!other.length) return baseTs.map(() => 0)
  let j = 0
  return baseTs.map((t) => {
    while (j + 1 < other.length && Math.abs(other[j + 1].ts - t) <= Math.abs(other[j].ts - t)) {
      j++
    }
    return pick(other[j])
  })
}

export const ComputeView: React.FC<ComputeViewProps> = ({
  nodes,
  activeTab,
  onChangeTab,
  onOpenUnitLogs,
}) => {
  const { lang, L } = useI18n()
  const { masked, maskIP } = usePrivacy()
  const canCompare = nodes.length >= 2
  const effectiveTab = !canCompare && activeTab === 'compare' ? nodes[0]?.id || '' : activeTab
  const isCompare = canCompare && effectiveTab === 'compare'
  const activeNode = !isCompare ? nodes.find((n) => n.id === effectiveTab) || nodes[0] : undefined

  const [range, setRange] = useState<string>('1h')
  const [seriesMap, setSeriesMap] = useState<Record<string, MetricSample[]>>({})
  const [loading, setLoading] = useState(false)
  const [copiedIP, setCopiedIP] = useState('')

  const [procSearch, setProcSearch] = useState('')
  const [procSort, setProcSort] = useState<'cpu' | 'ram' | 'pid'>('cpu')

  const nodeIdsKey = nodes.map((n) => n.id).join(',')

  const loadMetrics = async () => {
    const targets = isCompare
      ? nodes.slice(0, 12).map((n) => n.id)
      : activeNode
      ? [activeNode.id]
      : []
    if (!targets.length) return
    setLoading(true)
    try {
      const results = await Promise.all(
        targets.map(async (id) => {
          try {
            const res = await api.nodeMetrics(id, range)
            return [id, res.series || []] as const
          } catch {
            return [id, [] as MetricSample[]] as const
          }
        })
      )
      setSeriesMap((prev) => {
        const next = { ...prev }
        for (const [id, ser] of results) next[id] = ser
        return next
      })
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    loadMetrics()
    const id = window.setInterval(loadMetrics, range === '15m' ? 8000 : 25000)
    return () => window.clearInterval(id)
  }, [effectiveTab, range, nodeIdsKey])

  const copyIP = (ip: string) => {
    navigator.clipboard?.writeText(ip)
    setCopiedIP(ip)
    setTimeout(() => setCopiedIP((cur) => (cur === ip ? '' : cur)), 1400)
  }

  // Compare mode multi-node aligned time-series (up to 12 nodes; keyed on nodeIdsKey so SSE ticks don't repaint charts)
  const compareChart = useMemo(() => {
    const chartedIds = nodeIdsKey ? nodeIdsKey.split(',').slice(0, 12) : []
    let base: MetricSample[] = []
    for (const id of chartedIds) {
      const s = seriesMap[id] || []
      if (s.length > base.length) base = s
    }
    const ts = base.map((s) => s.ts)
    const cpuSeries = chartedIds.map((id, idx) => ({
      key: `c-${id}`,
      label: id,
      color: CPU_COLORS[idx % CPU_COLORS.length],
      values: alignNearest(ts, seriesMap[id] || [], (s) => s.cpu_pct),
      format: (v: number) => `${v.toFixed(1)}%`,
    }))
    const ramSeries = chartedIds.map((id, idx) => ({
      key: `r-${id}`,
      label: id,
      color: RAM_COLORS[idx % RAM_COLORS.length],
      values: alignNearest(ts, seriesMap[id] || [], (s) => s.ram_pct),
      format: (v: number) => `${v.toFixed(1)}%`,
    }))
    const subLabel =
      chartedIds.length > 4
        ? `${chartedIds.length} ${L('servers', 'server')} (${range})`
        : `${chartedIds.join(' vs ')} (${range})`
    return {
      ts,
      subtitle: subLabel,
      cpuSeries,
      ramSeries,
    }
  }, [nodeIdsKey, seriesMap, range, L])

  // Compare mode merged top fleet processes
  const fleetProcs = useMemo(() => {
    const q = procSearch.trim().toLowerCase()
    const merged = nodes.flatMap((n) =>
      (n.live?.processes ?? []).map((p) => ({ ...p, nodeId: n.id }))
    )
    const filtered = merged.filter(
      (p) =>
        !q ||
        p.name.toLowerCase().includes(q) ||
        p.nodeId.toLowerCase().includes(q) ||
        (p.unit || '').toLowerCase().includes(q) ||
        String(p.pid).includes(q)
    )
    return filtered
      .sort((a, b) => (procSort === 'ram' ? b.rss_bytes - a.rss_bytes : b.cpu_pct - a.cpu_pct))
      .slice(0, 10)
  }, [nodes, procSearch, procSort])

  // Single-node time-series & processes
  const singleSeries = activeNode ? seriesMap[activeNode.id] || [] : []
  const singleChart = useMemo(
    () => ({
      ts: singleSeries.map((s) => s.ts),
      cpu: singleSeries.map((s) => s.cpu_pct),
      ram: singleSeries.map((s) => s.ram_pct),
      load1: singleSeries.map((s) => s.load1),
      load5: singleSeries.map((s) => s.load5),
    }),
    [singleSeries]
  )

  const singleProcs = useMemo(() => {
    const q = procSearch.trim().toLowerCase()
    const list = (activeNode?.live?.processes ?? []).filter(
      (p) =>
        !q ||
        p.name.toLowerCase().includes(q) ||
        (p.unit || '').toLowerCase().includes(q) ||
        String(p.pid).includes(q)
    )
    return [...list]
      .sort((a, b) => {
        if (procSort === 'ram') return b.rss_bytes - a.rss_bytes
        if (procSort === 'pid') return a.pid - b.pid
        return b.cpu_pct - a.cpu_pct
      })
      .slice(0, 16)
  }, [activeNode?.live?.processes, procSearch, procSort])

  const tabOptions = [
    ...(canCompare
      ? [
          {
            id: 'compare',
            label: L('Compare Fleet', 'Bandingkan Server'),
            icon: <Columns2 className="h-3.5 w-3.5" />,
          },
        ]
      : []),
    ...nodes.map((n) => ({
      id: n.id,
      label: n.id,
      statusDot: n.status as 'online' | 'offline',
      meta: n.live?.metric ? `${n.live.metric.cpu_pct.toFixed(0)}%` : undefined,
    })),
  ]

  const rangeControls = (
    <div className="flex items-center gap-1.5">
      <div className="inline-flex p-0.5 rounded-lg aurora-elevated">
        {RANGES.map((r) => (
          <button
            key={r}
            onClick={() => setRange(r)}
            className={`px-2 py-1 rounded-md text-[11px] font-mono cursor-pointer transition-colors ${
              range === r
                ? 'seg-active'
                : 'border border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]'
            }`}
          >
            {r}
          </button>
        ))}
      </div>
      <button
        onClick={loadMetrics}
        title={L('Reload charts', 'Muat ulang grafik')}
        className="p-1.5 rounded-lg aurora-elevated text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
      >
        <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin text-cyan-400' : ''}`} />
      </button>
    </div>
  )

  if (!nodes.length) {
    return (
      <div className="aurora-card rounded-2xl p-10 text-center text-xs font-mono text-[var(--text-muted)]">
        {L('Waiting for OCI agent connection...', 'Menunggu koneksi agen OCI...')}
      </div>
    )
  }

  const m = activeNode?.live?.metric
  const cores = m?.cpu_cores_pct ?? []
  const swapPct = m && m.swap_total > 0 ? Math.min(100, (m.swap_used / m.swap_total) * 100) : 0

  return (
    <div className="space-y-5">
      <InfraTabs
        tabs={tabOptions}
        activeId={effectiveTab}
        onChange={onChangeTab}
        rightSlot={rangeControls}
      />

      {isCompare ? (
        <>
          {/* 1. Side-by-Side Fleet Cards */}
          <section className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {nodes.map((n) => {
              const nm = n.live?.metric
              const loadPct = nm
                ? Math.min(100, (nm.load1 / Math.max(1, n.cpu_cores)) * 100)
                : 0
              return (
                <div
                  key={n.id}
                  onClick={() => onChangeTab(n.id)}
                  className="aurora-card-interactive rounded-2xl p-5 space-y-5 cursor-pointer"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <span
                        className={`h-2 w-2 rounded-full shrink-0 ${
                          n.status === 'online' ? 'dot-live' : 'bg-rose-500'
                        }`}
                      />
                      <h3 className="text-base font-bold font-mono text-[var(--text-primary)]">
                        {n.id}
                      </h3>
                      <span className="text-xs text-[var(--text-muted)] truncate">
                        · {shortCity(n.region, lang) || 'OCI'}
                      </span>
                    </div>

                    <span className="text-xs font-mono text-cyan-400 inline-flex items-center gap-1 shrink-0">
                      {L('Inspect', 'Detail')} <ArrowRight className="h-3.5 w-3.5" />
                    </span>
                  </div>

                  <div className="aurora-elevated rounded-xl p-3.5 grid grid-cols-3 gap-4">
                    <div className="space-y-2">
                      <div>
                        <div className="text-xl sm:text-2xl font-bold font-mono text-sky-400 leading-none tabular">
                          {nm ? `${nm.cpu_pct.toFixed(1)}%` : '—'}
                        </div>
                        <div className="text-[11px] text-[var(--text-muted)] mt-1.5">
                          CPU · {n.cpu_cores} {L('Cores', 'Core')}
                        </div>
                      </div>
                      <ProgressBar value={nm?.cpu_pct ?? 0} tone="aurora" height={4} />
                    </div>

                    <div className="space-y-2">
                      <div>
                        <div className="text-xl sm:text-2xl font-bold font-mono text-[var(--text-primary)] leading-none tabular">
                          {nm ? `${nm.ram_pct.toFixed(1)}%` : '—'}
                        </div>
                        <div className="text-[11px] text-[var(--text-muted)] mt-1.5 truncate">
                          {nm ? `${fmtBytes(nm.ram_used, 0)} / ${fmtBytes(nm.ram_total, 0)}` : 'RAM'}
                        </div>
                      </div>
                      <ProgressBar value={nm?.ram_pct ?? 0} tone="cyan" height={4} />
                    </div>

                    <div className="space-y-2">
                      <div>
                        <div className="text-xl sm:text-2xl font-bold font-mono text-[var(--text-secondary)] leading-none tabular">
                          {nm ? nm.load1.toFixed(2) : '—'}
                        </div>
                        <div className="text-[11px] text-[var(--text-muted)] mt-1.5 truncate">
                          {L('Load · Up', 'Load · Aktif')} {fmtUptime(nm?.uptime_sec)}
                        </div>
                      </div>
                      <ProgressBar value={loadPct} tone="platinum" height={4} />
                    </div>
                  </div>
                </div>
              )
            })}
          </section>

          {/* 2. Multi-Node Overlay Comparison Charts */}
          <section className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <EnterpriseChart
              title={L('Fleet CPU Comparison', 'Perbandingan CPU Server')}
              subtitle={compareChart.subtitle}
              timestamps={compareChart.ts}
              fixedMax={100}
              series={compareChart.cpuSeries}
            />
            <EnterpriseChart
              title={L('Fleet Memory Comparison', 'Perbandingan Memori Server')}
              subtitle={compareChart.subtitle}
              timestamps={compareChart.ts}
              fixedMax={100}
              series={compareChart.ramSeries}
            />
          </section>

          {/* 3. Cross-Fleet Heaviest Processes */}
          <section className="aurora-card rounded-2xl p-5 space-y-3.5">
            <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
              <div>
                <span className="text-xs font-semibold text-[var(--text-primary)]">
                  {L(`Top Processes Across Fleet (${nodes.length} Servers)`, `Proses Terberat (${nodes.length} Server)`)}
                </span>
                <span className="ml-2 text-[11px] font-mono text-[var(--text-muted)]">
                  {L('sorted by', 'urut berdasarkan')} {procSort === 'ram' ? 'RAM RSS' : 'CPU %'}
                </span>
              </div>

              <div className="flex items-center gap-2">
                <div className="inline-flex p-0.5 rounded-lg aurora-elevated text-[11px] font-mono">
                  {(
                    [
                      ['cpu', 'CPU'],
                      ['ram', 'RAM'],
                    ] as const
                  ).map(([k, lbl]) => (
                    <button
                      key={k}
                      onClick={() => setProcSort(k)}
                      className={`px-2 py-0.5 rounded-md cursor-pointer inline-flex items-center gap-1 ${
                        procSort === k ? 'subtab-active' : 'text-[var(--text-muted)]'
                      }`}
                    >
                      <ArrowUpDown className="h-2.5 w-2.5" />
                      {lbl}
                    </button>
                  ))}
                </div>
                <div className="relative flex-1 sm:w-44">
                  <Search className="h-3.5 w-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
                  <input
                    value={procSearch}
                    onChange={(e) => setProcSearch(e.target.value)}
                    placeholder={L('Filter processes...', 'Saring proses...')}
                    className="w-full pl-8 pr-2.5 py-1 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
                  />
                </div>
              </div>
            </div>

            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs font-mono">
                <thead>
                  <tr className="border-b border-[var(--border-subtle)] text-[11px] text-[var(--text-muted)]">
                    <th className="py-1.5 pr-3 font-medium">Server</th>
                    <th className="py-1.5 pr-3 font-medium">PID</th>
                    <th className="py-1.5 pr-3 font-medium">{L('Process', 'Proses')}</th>
                    <th className="py-1.5 pr-3 font-medium hidden sm:table-cell">
                      {L('Service / User', 'Layanan / Pengguna')}
                    </th>
                    <th className="py-1.5 pr-3 font-medium text-right">CPU</th>
                    <th className="py-1.5 font-medium text-right">RAM</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border-subtle)]">
                  {fleetProcs.map((p) => (
                    <tr key={`${p.nodeId}-${p.pid}`} className="hover-row">
                      <td className="py-1.5 pr-3 whitespace-nowrap">
                        <button
                          onClick={() => onChangeTab(p.nodeId)}
                          className="text-[11px] text-[var(--text-secondary)] hover:text-cyan-400 cursor-pointer"
                        >
                          {p.nodeId}
                        </button>
                      </td>
                      <td className="py-1.5 pr-3 text-[var(--text-muted)]">{p.pid}</td>
                      <td className="py-1.5 pr-3 text-[var(--text-primary)] font-medium max-w-[150px] truncate">
                        {p.name}
                      </td>
                      <td className="py-1.5 pr-3 hidden sm:table-cell max-w-[180px] truncate">
                        {p.unit && p.unit.endsWith('.service') ? (
                          <button
                            onClick={() => onOpenUnitLogs(p.nodeId, p.unit)}
                            className="text-cyan-400 hover:underline inline-flex items-center gap-1 cursor-pointer"
                          >
                            <Terminal className="h-3 w-3 shrink-0" />
                            <span className="truncate">{p.unit.replace('.service', '')}</span>
                          </button>
                        ) : (
                          <span className="text-[var(--text-muted)]">{p.user || '—'}</span>
                        )}
                      </td>
                      <td className="py-1.5 pr-3 text-right text-cyan-400">{p.cpu_pct.toFixed(1)}%</td>
                      <td className="py-1.5 text-right text-[var(--text-secondary)] whitespace-nowrap">
                        {fmtBytes(p.rss_bytes)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      ) : (
        activeNode && (
          <>
            {/* Dedicated Node Detail View */}
            <section className="aurora-card rounded-2xl p-4 sm:p-5 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2 pb-3 border-b border-[var(--border-subtle)]">
                <div className="flex flex-wrap items-center gap-2 min-w-0">
                  <span className="px-2 py-0.5 rounded-md text-[11px] font-mono bg-cyan-500/12 border border-cyan-500/25 text-cyan-300 whitespace-nowrap">
                    {activeNode.region || 'OCI'}
                  </span>
                  {activeNode.public_ip && (
                    <button
                      onClick={() => {
                        if (!masked) copyIP(activeNode.public_ip)
                      }}
                      title={masked ? L('Hidden in Privacy Mode', 'Disembunyikan di Mode Privasi') : L('Copy Public IP', 'Salin IP Publik')}
                      className="px-2 py-0.5 rounded-md text-[11px] font-mono aurora-elevated text-[var(--text-secondary)] hover:text-[var(--text-primary)] inline-flex items-center gap-1 cursor-pointer whitespace-nowrap"
                    >
                      {maskIP(activeNode.public_ip)}
                      {!masked && (
                        copiedIP === activeNode.public_ip ? (
                          <Check className="h-3 w-3 text-sky-400" />
                        ) : (
                          <Copy className="h-3 w-3 opacity-70" />
                        )
                      )}
                    </button>
                  )}
                  <span className="text-[11px] font-mono text-[var(--text-muted)] hidden sm:inline">
                    {activeNode.cpu_cores} OCPU ·{' '}
                    {activeNode.shape || activeNode.cpu_model || activeNode.arch}
                  </span>
                </div>
                <span className="text-[11px] font-mono text-[var(--text-muted)]">
                  {L('Agent', 'Agen')} v{activeNode.agent_version || '1.0'}
                </span>
              </div>

              <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-2.5 sm:gap-3">
                <TelemetryTile
                  icon={<Cpu className="h-3.5 w-3.5 text-cyan-400" />}
                  label="OS & Kernel"
                  value={activeNode.os.replace(' LTS', '') || 'Linux'}
                  sub={`${activeNode.kernel || 'linux'} · ${activeNode.arch}`}
                />
                <TelemetryTile
                  icon={<Clock className="h-3.5 w-3.5 text-sky-400" />}
                  label={L('Uptime', 'Waktu Aktif')}
                  value={fmtUptime(m?.uptime_sec)}
                  sub={
                    m
                      ? `${L('Load', 'Load')} ${m.load1.toFixed(2)} · ${m.load5.toFixed(2)}`
                      : `${activeNode.cpu_cores} OCPU`
                  }
                />
                <TelemetryTile
                  icon={<MemoryStick className="h-3.5 w-3.5 text-sky-400" />}
                  label={L('Memory', 'Memori')}
                  value={
                    m
                      ? `${fmtBytes(m.ram_used)} / ${fmtBytes(m.ram_total, 0)}`
                      : fmtBytes(activeNode.ram_total_bytes, 0)
                  }
                  sub={`Swap ${fmtBytes(m?.swap_used)} / ${fmtBytes(activeNode.swap_total_bytes, 0)}`}
                />
                <TelemetryTile
                  icon={<HardDrive className="h-3.5 w-3.5 text-sky-400" />}
                  label="Disk I/O"
                  value={m ? fmtDiskRate(m.disk_read_bps + m.disk_write_bps) : '—'}
                  sub={
                    m
                      ? `${L('R', 'Baca')} ${fmtDiskRate(m.disk_read_bps)} · ${L('W', 'Tulis')} ${fmtDiskRate(m.disk_write_bps)}`
                      : 'Block Volume'
                  }
                />
                <TelemetryTile
                  icon={<Network className="h-3.5 w-3.5 text-sky-400" />}
                  label={L('Network', 'Jaringan')}
                  value={m ? fmtBitrate(m.net_rx_bps + m.net_tx_bps) : '—'}
                  sub={m ? `↓ ${fmtBitrate(m.net_rx_bps)} · ↑ ${fmtBitrate(m.net_tx_bps)}` : 'VNIC'}
                />
                <TelemetryTile
                  icon={<Globe className="h-3.5 w-3.5 text-cyan-400" />}
                  label={L('Processes', 'Proses')}
                  value={m ? `${m.procs_running} ${L('active', 'aktif')}` : '—'}
                  sub={m ? `${m.procs_total} total · ${m.tcp_estab} TCP` : `${activeNode.cpu_cores} OCPU`}
                />
              </div>
            </section>

            {/* Charts */}
            <section className="grid grid-cols-1 lg:grid-cols-2 gap-4">
              <EnterpriseChart
                title={L('CPU & Memory Usage', 'Penggunaan CPU & Memori')}
                subtitle={`${L('Load', 'Load')} ${m ? `${m.load1.toFixed(2)} · ${m.load5.toFixed(2)} · ${m.load15.toFixed(2)}` : '—'} · Swap ${fmtBytes(m?.swap_used)}`}
                timestamps={singleChart.ts}
                fixedMax={100}
                series={[
                  { key: 'cpu', label: 'CPU', color: '#06b6d4', values: singleChart.cpu, format: (v) => `${v.toFixed(1)}%` },
                  { key: 'ram', label: 'RAM', color: '#cbd5e1', values: singleChart.ram, format: (v) => `${v.toFixed(1)}%` },
                ]}
              />
              <EnterpriseChart
                title={L('System Load Average', 'Load Rata-Rata Sistem')}
                subtitle={`${activeNode.cpu_cores} OCPU (${activeNode.cpu_model || activeNode.arch})`}
                timestamps={singleChart.ts}
                series={[
                  { key: 'load1', label: '1m', color: '#cbd5e1', values: singleChart.load1, format: (v) => v.toFixed(2) },
                  { key: 'load5', label: '5m', color: '#38bdf8', values: singleChart.load5, format: (v) => v.toFixed(2) },
                ]}
              />
            </section>

            {/* Per-Core + Top Processes */}
            <section className="grid grid-cols-1 lg:grid-cols-12 gap-4">
              <div className="lg:col-span-4 aurora-card rounded-2xl p-5 space-y-4">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-semibold text-[var(--text-primary)]">
                    {L('Per-Core CPU Load', 'CPU Per-Core')}
                  </span>
                  <span className="font-mono text-[var(--text-muted)]">{activeNode.cpu_cores} OCPU</span>
                </div>

                <div className="space-y-3">
                  {cores.map((pct, i) => (
                    <div key={i} className="space-y-1 text-xs font-mono">
                      <div className="flex justify-between">
                        <span className="text-[var(--text-muted)]">Core {i}</span>
                        <span className="text-[var(--text-primary)]">{pct.toFixed(1)}%</span>
                      </div>
                      <ProgressBar value={pct} tone="aurora" height={5} />
                    </div>
                  ))}
                </div>

                <div className="pt-3.5 border-t border-[var(--border-subtle)] space-y-2.5 text-xs font-mono">
                  <div className="flex justify-between">
                    <span className="text-[var(--text-muted)]">
                      {L('Available RAM', 'RAM Tersedia')}
                    </span>
                    <span className="text-[var(--text-primary)]">{m ? fmtBytes(m.ram_avail) : '—'}</span>
                  </div>
                  <div className="space-y-1">
                    <div className="flex justify-between">
                      <span className="text-[var(--text-muted)]">
                        {L('Swap Used', 'Swap Terpakai')}
                      </span>
                      <span className="text-[var(--text-secondary)]">
                        {m ? `${fmtBytes(m.swap_used)} / ${fmtBytes(m.swap_total, 0)}` : '—'}
                      </span>
                    </div>
                    <ProgressBar value={swapPct} tone="cyan" height={4} />
                  </div>
                </div>
              </div>

              <div className="lg:col-span-8 aurora-card rounded-2xl p-5 space-y-3.5">
                <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
                  <div>
                    <span className="text-xs font-semibold text-[var(--text-primary)]">
                      {L('Top Active Processes', 'Proses Aktif Teratas')} ·{' '}
                      <span className="font-mono text-cyan-400">{activeNode.id}</span>
                    </span>
                    <span className="ml-2 text-[11px] font-mono text-[var(--text-muted)]">
                      {m ? `${m.procs_running} ${L('active', 'aktif')} / ${m.procs_total} total` : ''}
                    </span>
                  </div>

                  <div className="flex items-center gap-2">
                    <div className="inline-flex p-0.5 rounded-lg aurora-elevated text-[11px] font-mono">
                      {(
                        [
                          ['cpu', 'CPU'],
                          ['ram', 'RAM'],
                          ['pid', 'PID'],
                        ] as const
                      ).map(([k, lbl]) => (
                        <button
                          key={k}
                          onClick={() => setProcSort(k)}
                          className={`px-2 py-0.5 rounded-md cursor-pointer inline-flex items-center gap-1 ${
                            procSort === k ? 'subtab-active' : 'text-[var(--text-muted)]'
                          }`}
                        >
                          <ArrowUpDown className="h-2.5 w-2.5" />
                          {lbl}
                        </button>
                      ))}
                    </div>

                    <div className="relative flex-1 sm:w-40">
                      <Search className="h-3.5 w-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
                      <input
                        value={procSearch}
                        onChange={(e) => setProcSearch(e.target.value)}
                        placeholder={L('Filter processes...', 'Saring proses...')}
                        className="w-full pl-8 pr-2.5 py-1 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
                      />
                    </div>
                  </div>
                </div>

                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs font-mono">
                    <thead>
                      <tr className="border-b border-[var(--border-subtle)] text-[11px] text-[var(--text-muted)]">
                        <th className="py-1.5 pr-3 font-medium">PID</th>
                        <th className="py-1.5 pr-3 font-medium">{L('Process', 'Proses')}</th>
                        <th className="py-1.5 pr-3 font-medium hidden sm:table-cell">
                          {L('Service / User', 'Layanan / Pengguna')}
                        </th>
                        <th className="py-1.5 pr-3 font-medium text-right">CPU</th>
                        <th className="py-1.5 font-medium text-right">RAM</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--border-subtle)]">
                      {singleProcs.map((p) => (
                        <tr key={p.pid} className="hover-row">
                          <td className="py-1.5 pr-3 text-[var(--text-muted)]">{p.pid}</td>
                          <td className="py-1.5 pr-3 text-[var(--text-primary)] font-medium max-w-[150px] truncate">
                            {p.name}
                          </td>
                          <td className="py-1.5 pr-3 hidden sm:table-cell max-w-[180px] truncate">
                            {p.unit && p.unit.endsWith('.service') ? (
                              <button
                                onClick={() => onOpenUnitLogs(activeNode.id, p.unit)}
                                title={L(`Open live logs for ${p.unit}`, `Buka log langsung ${p.unit}`)}
                                className="text-cyan-400 hover:underline inline-flex items-center gap-1 cursor-pointer"
                              >
                                <Terminal className="h-3 w-3 shrink-0" />
                                <span className="truncate">{p.unit.replace('.service', '')}</span>
                              </button>
                            ) : (
                              <span className="text-[var(--text-muted)]">{p.user || '—'}</span>
                            )}
                          </td>
                          <td className="py-1.5 pr-3 text-right text-cyan-400">{p.cpu_pct.toFixed(1)}%</td>
                          <td className="py-1.5 text-right text-[var(--text-secondary)] whitespace-nowrap">
                            {fmtBytes(p.rss_bytes)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            </section>
          </>
        )
      )}
    </div>
  )
}

const TelemetryTile: React.FC<{
  icon: React.ReactNode
  label: string
  value: string
  sub: string
}> = ({ icon, label, value, sub }) => (
  <div className="aurora-elevated rounded-xl px-3 py-2.5 space-y-1 min-w-0">
    <div className="flex items-center gap-1.5 text-[10.5px] font-medium uppercase tracking-wider text-[var(--text-muted)]">
      {icon}
      <span className="truncate">{label}</span>
    </div>
    <div className="text-xs sm:text-[13px] font-semibold font-mono text-[var(--text-primary)] truncate">
      {value}
    </div>
    <div className="text-[10.5px] font-mono text-[var(--text-muted)] truncate">{sub}</div>
  </div>
)
