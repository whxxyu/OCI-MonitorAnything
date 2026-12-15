import React, { useEffect, useMemo, useState } from 'react'
import { ArrowRight, Columns2, FolderOpen, HardDrive, RefreshCw, Trash2 } from 'lucide-react'
import type { DiskDirEntry, MetricSample, OverviewNode } from '../types'
import { api } from '../lib/api'
import { fmtBytes, fmtDiskRate } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { EnterpriseChart, ProgressBar } from './Charts'
import { InfraTabs } from './InfraTabs'

interface StorageViewProps {
  nodes: OverviewNode[]
  activeTab: string // 'compare' | nodeId
  onChangeTab: (tabId: string) => void
}

const RANGES = ['15m', '1h', '6h', '24h', '7d', '30d'] as const
const IO_COLORS = ['#38bdf8', '#cbd5e1', '#22d3ee', '#f59e0b', '#34d399', '#a78bfa', '#fb7185', '#60a5fa', '#facc15', '#2dd4bf']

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

export const StorageView: React.FC<StorageViewProps> = ({
  nodes,
  activeTab,
  onChangeTab,
}) => {
  const { L } = useI18n()
  const canCompare = nodes.length >= 2
  const effectiveTab = !canCompare && activeTab === 'compare' ? nodes[0]?.id || '' : activeTab
  const isCompare = canCompare && effectiveTab === 'compare'
  const activeNode = !isCompare ? nodes.find((n) => n.id === effectiveTab) || nodes[0] : undefined
  const m = activeNode?.live?.metric

  const [range, setRange] = useState<string>('1h')
  const [seriesMap, setSeriesMap] = useState<Record<string, MetricSample[]>>({})
  const [metricsLoading, setMetricsLoading] = useState(false)

  const [diskDirs, setDiskDirs] = useState<DiskDirEntry[]>([])
  const [diskLoading, setDiskLoading] = useState(false)
  const [vacuumMsg, setVacuumMsg] = useState('')
  const [vacuuming, setVacuuming] = useState(false)

  const nodeIdsKey = nodes.map((n) => n.id).join(',')

  const loadMetrics = async () => {
    const targets = isCompare
      ? nodes.slice(0, 12).map((n) => n.id)
      : activeNode
      ? [activeNode.id]
      : []
    if (!targets.length) return
    setMetricsLoading(true)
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
      setMetricsLoading(false)
    }
  }

  const loadDisk = async (targetId = activeNode?.id) => {
    if (!targetId) return
    setDiskLoading(true)
    try {
      const res = await api.diskBreakdown(targetId)
      setDiskDirs(res.dirs || [])
    } catch {
      setDiskDirs([])
    } finally {
      setDiskLoading(false)
    }
  }

  useEffect(() => {
    setVacuumMsg('')
    if (!isCompare && activeNode) loadDisk(activeNode.id)
  }, [effectiveTab])

  useEffect(() => {
    loadMetrics()
  }, [effectiveTab, range, nodeIdsKey])

  const compareChart = useMemo(() => {
    const chartedIds = nodeIdsKey ? nodeIdsKey.split(',').slice(0, 12) : []
    let base: MetricSample[] = []
    for (const id of chartedIds) {
      const s = seriesMap[id] || []
      if (s.length > base.length) base = s
    }
    const ts = base.map((s) => s.ts)
    const ioSeries = chartedIds.map((id, idx) => ({
      key: `io-${id}`,
      label: id,
      color: IO_COLORS[idx % IO_COLORS.length],
      values: alignNearest(ts, seriesMap[id] || [], (s) => (s.disk_read_bps + s.disk_write_bps) / 1024),
      format: (v: number) => `${v.toFixed(0)} KB/s`,
    }))
    return {
      ts,
      names: chartedIds.length > 4 ? `${chartedIds.length} ${L('servers', 'server')}` : chartedIds.join(' vs '),
      ioSeries,
    }
  }, [nodeIdsKey, seriesMap, L])

  const singleSeries = activeNode ? seriesMap[activeNode.id] || [] : []
  const singleChart = useMemo(
    () => ({
      ts: singleSeries.map((s) => s.ts),
      rd: singleSeries.map((s) => s.disk_read_bps / 1024),
      wr: singleSeries.map((s) => s.disk_write_bps / 1024),
    }),
    [singleSeries]
  )

  useEffect(() => {
    setVacuumMsg('')
  }, [activeNode?.id])

  const runVacuum = async () => {
    if (!activeNode) return
    setVacuuming(true)
    setVacuumMsg('')
    try {
      const res = await api.journalVacuum(activeNode.id)
      const raw = (res.output || '').trim()
      if (/^demo:/i.test(raw)) {
        setVacuumMsg(raw)
      } else {
        const freedMatch = raw.match(/freed\s+([0-9]+(?:\.[0-9]+)?\s*[KMGT]?B?)/i)
        const sizeMatch = raw.match(/current size:\s*([0-9]+(?:\.[0-9]+)?\s*[KMGT]?B?)/i)
        const freed = freedMatch ? freedMatch[1].replace(/\s+/g, '') : ''
        const size = sizeMatch ? sizeMatch[1].replace(/\s+/g, '') : ''
        const isZero = !freed || /^0(?:\.0+)?B?$/i.test(freed)
        setVacuumMsg(
          isZero
            ? size
              ? L(
                  `Logs already under 200 MB limit (current ${size}).`,
                  `Log sudah rapi di bawah batas 200 MB (saat ini ${size}).`
                )
              : L('Logs already under 200 MB limit.', 'Log sudah rapi di bawah batas 200 MB.')
            : size
            ? L(
                `Freed ${freed} of old logs (current ${size}).`,
                `Log dibersihkan (bebas ${freed} · sisa ${size}).`
              )
            : L(`Freed ${freed} of archived logs.`, `Log berhasil dibersihkan (bebas ${freed}).`)
        )
      }
      loadDisk(activeNode.id)
    } catch (err) {
      setVacuumMsg(err instanceof Error ? err.message : L('Journal vacuum failed', 'Gagal membersihkan journal'))
    } finally {
      setVacuuming(false)
    }
  }

  const tabOptions = [
    ...(canCompare
      ? [
          {
            id: 'compare',
            label: L('Compare Storage', 'Bandingkan Penyimpanan'),
            icon: <Columns2 className="h-3.5 w-3.5" />,
          },
        ]
      : []),
    ...nodes.map((n) => ({
      id: n.id,
      label: n.id,
      statusDot: n.status as 'online' | 'offline',
      meta: n.live?.metric ? `${n.live.metric.disk_used_pct.toFixed(0)}%` : undefined,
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
        <RefreshCw className={`h-3.5 w-3.5 ${metricsLoading ? 'animate-spin text-cyan-400' : ''}`} />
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

  const fleetUsed = nodes.reduce((acc, n) => acc + (n.live?.metric?.disk_used ?? 0), 0)
  const fleetTotal = nodes.reduce(
    (acc, n) => acc + (n.live?.metric?.disk_total || n.disk_total_bytes || 0),
    0
  )
  const fleetFree = Math.max(0, fleetTotal - fleetUsed)
  const fleetPct = fleetTotal > 0 ? (fleetUsed / fleetTotal) * 100 : 0
  const fleetIO = nodes.reduce(
    (acc, n) => acc + ((n.live?.metric?.disk_read_bps ?? 0) + (n.live?.metric?.disk_write_bps ?? 0)),
    0
  )

  const maxDirBytes = Math.max(1, ...diskDirs.map((d) => d.bytes))
  const diskTotal = m?.disk_total || activeNode?.disk_total_bytes || 1
  const diskUsed = m?.disk_used ?? 0
  const diskFree = Math.max(0, diskTotal - diskUsed)
  const diskPct = m?.disk_used_pct ?? 0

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
          <section className="aurora-card rounded-2xl grid grid-cols-2 lg:grid-cols-4 overflow-hidden">
            <div className="p-4 sm:p-5 border-b border-r lg:border-b-0 border-[var(--border-subtle)]">
              <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
                {L('Total Capacity', 'Total Kapasitas')}
              </div>
              <div className="text-xl font-bold font-mono text-[var(--text-primary)] mt-1 tabular">
                {fmtBytes(fleetTotal, 0)}
              </div>
            </div>
            <div className="p-4 sm:p-5 border-b lg:border-b-0 lg:border-r border-[var(--border-subtle)]">
              <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
                {L('Used Space', 'Terpakai')}
              </div>
              <div className="text-xl font-bold font-mono text-sky-400 mt-1 tabular">
                {fmtBytes(fleetUsed)}{' '}
                <span className="text-xs font-normal text-[var(--text-muted)]">
                  ({fleetPct.toFixed(1)}%)
                </span>
              </div>
            </div>
            <div className="p-4 sm:p-5 border-r border-[var(--border-subtle)]">
              <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
                {L('Available Space', 'Ruang Tersedia')}
              </div>
              <div className="text-xl font-bold font-mono text-[var(--text-primary)] mt-1 tabular">
                {fmtBytes(fleetFree, 0)}
              </div>
            </div>
            <div className="p-4 sm:p-5">
              <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
                {L('Total Disk I/O', 'Total Disk I/O')}
              </div>
              <div className="text-xl font-bold font-mono text-sky-300 mt-1 tabular">
                {fmtDiskRate(fleetIO)}
              </div>
            </div>
          </section>

          <section className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {nodes.map((n) => {
              const nm = n.live?.metric
              const used = nm?.disk_used ?? 0
              const total = nm?.disk_total || n.disk_total_bytes || 1
              const free = Math.max(0, total - used)
              const pct = nm?.disk_used_pct ?? 0
              return (
                <div key={n.id} className="aurora-card rounded-2xl p-5 space-y-4">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <HardDrive className="h-4 w-4 text-cyan-400 shrink-0" />
                      <span className="text-sm font-bold font-mono text-[var(--text-primary)]">
                        {n.id}
                      </span>
                      <span className="text-[11px] font-mono text-[var(--text-muted)] truncate">
                        {L('Boot Volume', 'Volume Boot')} · {fmtBytes(total, 0)}
                      </span>
                    </div>
                    <button
                      onClick={() => onChangeTab(n.id)}
                      className="text-xs font-mono text-cyan-400 hover:text-cyan-300 inline-flex items-center gap-1 cursor-pointer shrink-0"
                    >
                      {L('Breakdown', 'Rincian')} <ArrowRight className="h-3.5 w-3.5" />
                    </button>
                  </div>

                  <div className="space-y-1.5">
                    <div className="flex items-baseline justify-between text-xs font-mono">
                      <span className="text-[var(--text-primary)] font-semibold">
                        {fmtBytes(used)}{' '}
                        <span className="text-[var(--text-muted)] font-normal">
                          / {fmtBytes(total, 0)}
                        </span>
                      </span>
                      <span
                        className={
                          pct > 80 ? 'text-amber-400 font-semibold' : 'text-sky-300 font-semibold'
                        }
                      >
                        {pct.toFixed(1)}% {L('used', 'terpakai')}
                      </span>
                    </div>
                    <ProgressBar
                      value={pct}
                      tone={pct > 85 ? 'rose' : pct > 75 ? 'amber' : 'aurora'}
                      height={5}
                    />
                  </div>

                  <div className="grid grid-cols-3 gap-2.5 pt-2 border-t border-[var(--border-subtle)] text-[11px] font-mono">
                    <div>
                      <div className="text-[10px] text-[var(--text-muted)]">
                        {L('AVAILABLE', 'TERSEDIA')}
                      </div>
                      <div className="text-[var(--text-primary)] font-semibold mt-0.5">
                        {fmtBytes(free)}
                      </div>
                    </div>
                    <div>
                      <div className="text-[10px] text-[var(--text-muted)]">DISK I/O</div>
                      <div className="text-cyan-400 font-semibold mt-0.5">
                        {nm ? fmtDiskRate(nm.disk_read_bps + nm.disk_write_bps) : '—'}
                      </div>
                    </div>
                    <div>
                      <div className="text-[10px] text-[var(--text-muted)]">SWAP</div>
                      <div className="text-[var(--text-secondary)] font-semibold mt-0.5">
                        {fmtBytes(nm?.swap_used)} / {fmtBytes(n.swap_total_bytes, 0)}
                      </div>
                    </div>
                  </div>
                </div>
              )
            })}
          </section>

          <EnterpriseChart
            title={L('Fleet Disk I/O Comparison', 'Perbandingan Disk I/O Server')}
            subtitle={`${L('Combined Read + Write Throughput', 'Total Kecepatan Baca + Tulis')} · ${compareChart.names} (${range})`}
            timestamps={compareChart.ts}
            series={compareChart.ioSeries}
          />
        </>
      ) : (
        activeNode && (
          <>
            <section className="aurora-card rounded-2xl p-5 space-y-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <HardDrive className="h-4 w-4 text-cyan-400" />
                  <span className="text-sm font-semibold text-[var(--text-primary)]">
                    {L('Boot Volume', 'Volume Boot')} ({fmtBytes(diskTotal, 0)})
                  </span>
                  <span className="px-2 py-0.5 rounded-md text-[10.5px] font-mono bg-cyan-500/12 border border-cyan-500/25 text-cyan-300">
                    {activeNode.region || 'OCI'}
                  </span>
                </div>
                <span
                  className={`text-xs font-mono font-semibold ${
                    diskPct > 80 ? 'text-amber-400' : 'text-sky-300'
                  }`}
                >
                  {fmtBytes(diskUsed)} / {fmtBytes(diskTotal, 0)} ({diskPct.toFixed(1)}%)
                </span>
              </div>

              <ProgressBar
                value={diskPct}
                tone={diskPct > 85 ? 'rose' : diskPct > 75 ? 'amber' : 'aurora'}
                height={6}
              />

              <div className="grid grid-cols-3 gap-3 text-xs font-mono pt-1">
                <div>
                  <span className="text-[var(--text-muted)]">{L('Available:', 'Tersedia:')} </span>
                  <strong className="text-[var(--text-primary)]">{fmtBytes(diskFree)}</strong>
                </div>
                <div>
                  <span className="text-[var(--text-muted)]">I/O: </span>
                  <strong className="text-cyan-400">
                    {m ? `R ${fmtDiskRate(m.disk_read_bps)} · W ${fmtDiskRate(m.disk_write_bps)}` : '—'}
                  </strong>
                </div>
                <div className="text-right">
                  <span className="text-[var(--text-muted)]">Swap: </span>
                  <strong className="text-[var(--text-secondary)]">
                    {fmtBytes(m?.swap_used)} / {fmtBytes(activeNode.swap_total_bytes, 0)}
                  </strong>
                </div>
              </div>
            </section>

            <section className="aurora-card rounded-2xl p-5 space-y-5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h3 className="text-sm font-semibold text-[var(--text-primary)] flex items-center gap-2">
                    <FolderOpen className="h-4 w-4 text-cyan-400" />
                    {L('Directory Usage Breakdown', 'Rincian Penggunaan Direktori')} ·{' '}
                    <span className="font-mono text-cyan-400">{activeNode.id}</span>
                  </h3>
                  <p className="text-xs font-mono text-[var(--text-muted)] mt-0.5">
                    {L('Parallel scan on root partition /', 'Analisis penggunaan ruang pada partisi utama /')}
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <button
                    onClick={() => loadDisk(activeNode.id)}
                    disabled={diskLoading}
                    className="px-3 py-1.5 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] inline-flex items-center gap-1.5 cursor-pointer"
                  >
                    <RefreshCw className={`h-3.5 w-3.5 text-cyan-400 ${diskLoading ? 'animate-spin' : ''}`} />
                    {L('Rescan', 'Pindai Ulang')}
                  </button>
                  <button
                    onClick={runVacuum}
                    disabled={vacuuming}
                    className="px-3 py-1.5 rounded-xl text-xs font-mono bg-amber-500/12 border border-amber-500/30 text-amber-400 hover:bg-amber-500/20 inline-flex items-center gap-1.5 cursor-pointer"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    {vacuuming
                      ? L('Cleaning...', 'Membersihkan...')
                      : L('Vacuum Logs (200M)', 'Bersihkan Log (200M)')}
                  </button>
                </div>
              </div>

              {vacuumMsg && (
                <div className="rounded-xl p-3 text-xs font-mono aurora-elevated text-sky-300 whitespace-pre-wrap">
                  {vacuumMsg}
                </div>
              )}

              {diskLoading && diskDirs.length === 0 ? (
                <div className="py-10 text-center text-xs font-mono text-[var(--text-muted)]">
                  {L(
                    'Measuring directories in parallel via agent RPC...',
                    'Mengukur direktori secara paralel melalui agen RPC...'
                  )}
                </div>
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-x-6 gap-y-3.5">
                  {diskDirs.map((d) => {
                    const diskShare = (d.bytes / diskTotal) * 100
                    return (
                      <div key={d.path} className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2 text-xs font-mono">
                          <span className="text-[var(--text-primary)] font-medium">{d.path}</span>
                          <span className="text-cyan-400 font-semibold whitespace-nowrap">
                            {fmtBytes(d.bytes)}{' '}
                            <span className="text-[var(--text-muted)] font-normal">
                              ({diskShare.toFixed(1)}%)
                            </span>
                          </span>
                        </div>
                        <ProgressBar value={(d.bytes / maxDirBytes) * 100} tone="aurora" height={6} />
                      </div>
                    )
                  })}
                </div>
              )}
            </section>

            <EnterpriseChart
              title={`${L('Disk Read / Write Throughput', 'Kecepatan Baca / Tulis Disk')} · ${activeNode.id}`}
              subtitle={`${L('OCI Block Volume', 'Volume Blok OCI')} (${range})`}
              timestamps={singleChart.ts}
              series={[
                { key: 'rd', label: L('Read', 'Baca'), color: '#06b6d4', values: singleChart.rd, format: (v) => `${v.toFixed(0)} KB/s` },
                { key: 'wr', label: L('Write', 'Tulis'), color: '#cbd5e1', values: singleChart.wr, format: (v) => `${v.toFixed(0)} KB/s` },
              ]}
            />
          </>
        )
      )}
    </div>
  )
}
