import React, { useEffect, useMemo, useState } from 'react'
import {
  Activity,
  Check,
  Copy,
  Globe,
  Network,
  Radio,
  RefreshCw,
  Search,
  Zap,
} from 'lucide-react'
import type { InterconnectSnapshot, MetricSample, OverviewNode, PortInfo } from '../types'
import { api } from '../lib/api'
import { fmtBitrate } from '../lib/format'
import { shortCity, useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'
import { AuroraWave, EnterpriseChart } from './Charts'
import { NetworkTopologyMap } from './NetworkTopologyMap'

interface NetworkMeshViewProps {
  nodes: OverviewNode[]
  interconnect?: InterconnectSnapshot
  selectedNodeId: string
  onSelectNode: (id: string) => void
  onAddNode?: () => void
}

const RANGES = ['15m', '1h', '6h', '24h', '7d', '30d'] as const

function isPublicBind(addr: string): boolean {
  const a = (addr || '').trim()
  return a === '0.0.0.0' || a === '*' || a === '::' || a === '[::]'
}

export const NetworkMeshView: React.FC<NetworkMeshViewProps> = React.memo(({
  nodes,
  interconnect,
  selectedNodeId,
  onSelectNode,
  onAddNode,
}) => {
  const { lang, L } = useI18n()
  const { masked, maskIP } = usePrivacy()
  const activeId = selectedNodeId || nodes[0]?.id || ''
  const activeNode = nodes.find((n) => n.id === activeId) || nodes[0]
  const hubNode = nodes.find((n) => n.id === interconnect?.hub_node_id) || nodes[0]
  const peers = interconnect?.peers ?? []

  const [meshViewMode, setMeshViewMode] = useState<'map' | 'cards'>('map')
  const [selectedPeerId, setSelectedPeerId] = useState<string>('')
  const [range, setRange] = useState<string>('1h')
  const [series, setSeries] = useState<MetricSample[]>([])
  const [loading, setLoading] = useState(false)
  const [copiedIp, setCopiedIp] = useState('')

  const [portNodeFilter, setPortNodeFilter] = useState<string>('ALL')
  const [portScopeFilter, setPortScopeFilter] = useState<'ALL' | 'PUBLIC' | 'LOCAL'>('ALL')
  const [portSearch, setPortSearch] = useState('')

  const activePeer = useMemo(() => {
    if (!peers.length) return undefined
    return peers.find((p) => p.node_id === selectedPeerId) || peers[0]
  }, [peers, selectedPeerId])

  const loadMetrics = async () => {
    if (!activeId) return
    setLoading(true)
    try {
      const res = await api.nodeMetrics(activeId, range)
      setSeries(res.series || [])
    } catch {
      // ignore transient
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    loadMetrics()
    const id = window.setInterval(loadMetrics, range === '15m' ? 8000 : 25000)
    return () => window.clearInterval(id)
  }, [activeId, range])

  const rttHistory = activePeer?.history_ms ?? []
  const rttStats = useMemo(() => {
    if (!rttHistory.length) return { min: 0, avg: 0, max: 0 }
    let mn = rttHistory[0]
    let mx = rttHistory[0]
    let sum = 0
    for (const v of rttHistory) {
      if (v < mn) mn = v
      if (v > mx) mx = v
      sum += v
    }
    return { min: mn, avg: sum / rttHistory.length, max: mx }
  }, [rttHistory])

  const chart = useMemo(
    () => ({
      ts: series.map((s) => s.ts),
      rx: series.map((s) => (s.net_rx_bps * 8) / 1_000_000),
      tx: series.map((s) => (s.net_tx_bps * 8) / 1_000_000),
      estab: series.map((s) => s.tcp_estab),
      listen: series.map((s) => s.tcp_listen),
    }),
    [series]
  )

  const allPorts = useMemo(() => {
    const rows: (PortInfo & { nodeId: string; isPublic: boolean })[] = []
    for (const n of nodes) {
      for (const p of n.live?.security?.listening_ports ?? []) {
        rows.push({ ...p, nodeId: n.id, isPublic: isPublicBind(p.address) })
      }
    }
    return rows.sort((a, b) => Number(a.port) - Number(b.port))
  }, [nodes])

  const filteredPorts = useMemo(() => {
    const q = portSearch.trim().toLowerCase()
    return allPorts.filter((p) => {
      if (portNodeFilter !== 'ALL' && p.nodeId !== portNodeFilter) return false
      if (portScopeFilter === 'PUBLIC' && !p.isPublic) return false
      if (portScopeFilter === 'LOCAL' && p.isPublic) return false
      if (!q) return true
      return (
        p.port.toLowerCase().includes(q) ||
        p.process.toLowerCase().includes(q) ||
        p.address.toLowerCase().includes(q) ||
        p.proto.toLowerCase().includes(q)
      )
    })
  }, [allPorts, portNodeFilter, portScopeFilter, portSearch])

  const publicCount = allPorts.filter((p) => p.isPublic).length

  const copyIP = (ip: string) => {
    navigator.clipboard?.writeText(ip)
    setCopiedIp(ip)
    setTimeout(() => setCopiedIp((cur) => (cur === ip ? '' : cur)), 1400)
  }

  const hubRegionLabel = (hubNode?.region || interconnect?.hub_region || 'OCI').toUpperCase()
  const hubCity = shortCity(hubNode?.region || interconnect?.hub_region, lang) || hubNode?.id || 'Hub'

  return (
    <div className="space-y-5 min-w-0">
      {/* 1. Adaptive Connectivity & RTT Backbone */}
      <section className="aurora-card rounded-2xl p-5 space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)]">
            <Zap className="h-3.5 w-3.5 text-cyan-400" />
            {peers.length > 0
              ? L('Inter-Region Backbone & Live RTT Mesh', 'Koneksi Antar Wilayah & Latensi Jaringan')
              : L('Edge Connectivity & Cloud Reachability', 'Konektivitas Edge & Latensi Jaringan')}
          </div>
          <div className="flex flex-wrap items-center gap-3 text-xs font-mono text-[var(--text-secondary)]">
            <div className="inline-flex p-0.5 rounded-lg aurora-elevated text-[11px]">
              <button
                type="button"
                onClick={() => setMeshViewMode('map')}
                className={`px-2.5 py-1 rounded-md cursor-pointer ${
                  meshViewMode === 'map' ? 'subtab-active' : 'text-[var(--text-muted)]'
                }`}
              >
                {L('Topology Map', 'Peta Topologi')}
              </button>
              <button
                type="button"
                onClick={() => setMeshViewMode('cards')}
                className={`px-2.5 py-1 rounded-md cursor-pointer ${
                  meshViewMode === 'cards' ? 'subtab-active' : 'text-[var(--text-muted)]'
                }`}
              >
                {L('Links List', 'Daftar Link')}
              </button>
            </div>
            <span className="hidden sm:inline">
              Cloudflare 1.1.1.1:{' '}
              <strong className="text-[var(--text-primary)]">
                {interconnect?.cloudflare_ms ? `${interconnect.cloudflare_ms.toFixed(1)} ms` : '—'}
              </strong>
            </span>
            <span className="hidden sm:inline text-[var(--text-muted)]">·</span>
            <span className="hidden sm:inline">
              OCI API:{' '}
              <strong className="text-[var(--text-primary)]">
                {interconnect?.oci_api_ms ? `${interconnect.oci_api_ms.toFixed(1)} ms` : '—'}
              </strong>
            </span>
          </div>
        </div>

        {meshViewMode === 'map' ? (
          <div className="space-y-4">
            <NetworkTopologyMap
              nodes={nodes}
              interconnect={interconnect}
              onSelectNode={onSelectNode}
              onSelectPeer={setSelectedPeerId}
              onAddNode={onAddNode}
            />
            {activePeer && (
              <div className="aurora-elevated rounded-xl p-4 space-y-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs font-mono">
                  <span className="text-[var(--text-secondary)] font-sans font-medium flex items-center gap-1.5">
                    <Activity className="h-3.5 w-3.5 text-cyan-400" />
                    {L(
                      `RTT Trend ${hubCity} ⇄ ${shortCity(activePeer.region, lang) || activePeer.node_id} (30s probe)`,
                      `Tren RTT ${hubCity} ⇄ ${shortCity(activePeer.region, lang) || activePeer.node_id} (uji tiap 30 dtk)`
                    )}
                  </span>
                  <div className="flex items-center gap-3 text-[11px] text-[var(--text-muted)]">
                    <span>
                      min <strong className="text-[var(--text-primary)]">{rttStats.min.toFixed(1)}ms</strong>
                    </span>
                    <span>
                      {L('avg', 'rerata')}{' '}
                      <strong className="text-cyan-400">{rttStats.avg.toFixed(1)}ms</strong>
                    </span>
                    <span>
                      {L('peak', 'puncak')}{' '}
                      <strong className="text-[var(--text-primary)]">{rttStats.max.toFixed(1)}ms</strong>
                    </span>
                  </div>
                </div>
                <AuroraWave data={rttHistory} fromColor="#cbd5e1" toColor="#38bdf8" height={54} />
              </div>
            )}
          </div>
        ) : (
          /* Clean, Zero-Ambiguity Links List (Origin Hub once + 1 crisp row per peer link) */
          <div className="space-y-3 min-w-0">
            {/* Origin Hub Banner (shown ONCE — never duplicated per peer) */}
            <div
              onClick={() => hubNode && onSelectNode(hubNode.id)}
              className="aurora-elevated rounded-xl px-4 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 cursor-pointer hover:border-sky-400/35 transition-colors"
            >
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-1.5 text-[10px] font-mono uppercase tracking-wider">
                  <span className="px-1.5 py-0.5 rounded bg-sky-500/15 text-sky-400 font-semibold">
                    {L('HUB ORIGIN', 'SUMBER PUSAT')}
                  </span>
                  <span className="text-[var(--text-muted)]">{hubRegionLabel}</span>
                  {hubNode?.public_ip && (
                    <>
                      <span className="text-[var(--text-muted)]">·</span>
                      <span className="text-[var(--text-muted)] normal-case">{maskIP(hubNode.public_ip)}</span>
                    </>
                  )}
                </div>
                <div className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5 mt-1 font-mono">
                  <span className="text-sm font-bold text-[var(--text-primary)]">
                    {hubNode?.id || interconnect?.hub_node_id || 'hub'}
                  </span>
                  <span className="text-xs text-cyan-400 font-semibold">
                    {hubNode?.live?.metric
                      ? fmtBitrate(hubNode.live.metric.net_rx_bps + hubNode.live.metric.net_tx_bps)
                      : '—'}
                  </span>
                  <span className="text-[11px] text-[var(--text-muted)]">
                    {hubNode?.live?.metric ? `${hubNode.live.metric.tcp_estab} TCP` : 'VNIC'}
                  </span>
                </div>
              </div>

              <div className="flex sm:hidden flex-wrap items-center gap-1.5 text-[11px] font-mono shrink-0">
                <span className="px-2 py-1 rounded-lg bg-slate-500/10 border border-[var(--border-subtle)] text-[var(--text-secondary)]">
                  Cloudflare{' '}
                  <strong className="text-[var(--text-primary)]">
                    {interconnect?.cloudflare_ms ? `${interconnect.cloudflare_ms.toFixed(1)} ms` : '—'}
                  </strong>
                </span>
                <span className="px-2 py-1 rounded-lg bg-slate-500/10 border border-[var(--border-subtle)] text-[var(--text-secondary)]">
                  OCI API{' '}
                  <strong className="text-[var(--text-primary)]">
                    {interconnect?.oci_api_ms ? `${interconnect.oci_api_ms.toFixed(1)} ms` : '—'}
                  </strong>
                </span>
              </div>
            </div>

            {peers.length === 0 ? (
              <div className="aurora-elevated rounded-xl px-4 py-3.5 flex flex-wrap items-center justify-between gap-2 text-xs font-mono text-[var(--text-muted)]">
                <span>
                  {L(
                    'Single-instance mode — no peer servers connected yet.',
                    'Mode satu server — belum ada server lain yang terhubung.'
                  )}
                </span>
                {onAddNode && (
                  <button
                    type="button"
                    onClick={onAddNode}
                    className="px-2.5 py-1 rounded-lg bg-sky-500/15 border border-sky-400/35 text-sky-300 hover:bg-sky-500/25 cursor-pointer"
                  >
                    {L('+ Add Server', '+ Tambah Server')}
                  </button>
                )}
              </div>
            ) : (
              <div className={`space-y-2 ${peers.length > 6 ? 'max-h-[420px] overflow-y-auto pr-1' : ''}`}>
                {peers.map((peer) => {
                  const peerNode = nodes.find((n) => n.id === peer.node_id)
                  const isSelected = activePeer?.node_id === peer.node_id
                  const wsAlive = Boolean(peerNode?.live?.connected)
                  const isOK = peer.reachable
                  const dotCls = isOK ? 'bg-sky-400' : wsAlive ? 'bg-amber-400' : 'bg-rose-500'
                  const pillCls = isOK
                    ? 'bg-cyan-500/12 border-cyan-500/30 text-cyan-300'
                    : wsAlive
                    ? 'bg-sky-500/12 border-sky-500/30 text-sky-300'
                    : 'bg-rose-500/12 border-rose-500/30 text-rose-400'
                  const pillText = isOK
                    ? `${peer.rtt_ms.toFixed(1)} ms`
                    : wsAlive
                    ? L('WSS Active', 'WSS Aktif')
                    : L('Offline', 'Offline')
                  const modeLabel = isOK
                    ? peer.probe_mode === 'wss'
                      ? L('WSS Tunnel', 'Tunnel WSS')
                      : L('Direct TCP', 'TCP Langsung')
                    : wsAlive
                    ? L('Measuring…', 'Mengukur…')
                    : L('Disconnected', 'Terputus')
                  const peerRegion = (peer.region || peerNode?.region || 'OCI').toUpperCase()
                  const peerCity = shortCity(peer.region || peerNode?.region, lang) || peerRegion
                  const bitrate = peerNode?.live?.metric
                    ? fmtBitrate(peerNode.live.metric.net_rx_bps + peerNode.live.metric.net_tx_bps)
                    : '—'
                  const tcpCount = peerNode?.live?.metric?.tcp_estab

                  return (
                    <button
                      type="button"
                      key={peer.node_id}
                      onClick={() => {
                        setSelectedPeerId(peer.node_id)
                        if (peerNode) onSelectNode(peerNode.id)
                      }}
                      className={`w-full text-left aurora-elevated rounded-xl px-3.5 py-3 flex items-center justify-between gap-3 cursor-pointer transition-colors ${
                        isSelected
                          ? 'border-sky-400/45 bg-sky-500/[0.05]'
                          : 'hover:border-sky-400/30'
                      }`}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2 min-w-0">
                          <span className={`h-2 w-2 rounded-full shrink-0 ${dotCls}`} />
                          <span className="text-xs sm:text-sm font-bold font-mono text-[var(--text-primary)] truncate">
                            {peer.node_id}
                          </span>
                          <span className="hidden sm:inline text-[10.5px] font-mono text-[var(--text-muted)] shrink-0">
                            {hubCity} ⇄ {peerCity}
                          </span>
                        </div>
                        <div className="mt-1 flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-y-0.5 sm:gap-x-2 text-[11px] font-mono text-[var(--text-muted)]">
                          <span className="truncate">
                            {peerRegion}
                            {peerNode?.public_ip ? ` · ${maskIP(peerNode.public_ip)}` : ''}
                          </span>
                          <span className="hidden sm:inline">·</span>
                          <span>
                            <span className="text-[var(--text-secondary)]">{bitrate}</span>
                            {tcpCount !== undefined ? ` · ${tcpCount} TCP` : ''}
                          </span>
                        </div>
                      </div>

                      <div className="shrink-0 text-right font-mono space-y-1">
                        <span
                          className={`inline-block px-2.5 py-0.5 rounded-full text-xs font-semibold whitespace-nowrap border ${pillCls}`}
                        >
                          {pillText}
                        </span>
                        <div className="text-[10px] text-[var(--text-muted)] whitespace-nowrap">
                          {modeLabel}
                        </div>
                      </div>
                    </button>
                  )
                })}
              </div>
            )}

            {/* Live RTT Trend for Active Peer */}
            {activePeer && (
              <div className="aurora-elevated rounded-xl p-4 space-y-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs font-mono">
                  <span className="text-[var(--text-secondary)] font-sans font-medium flex items-center gap-1.5">
                    <Activity className="h-3.5 w-3.5 text-cyan-400" />
                    {L(
                      `RTT Trend ${hubCity} ⇄ ${shortCity(activePeer.region, lang) || activePeer.node_id} (30s probe)`,
                      `Tren RTT ${hubCity} ⇄ ${shortCity(activePeer.region, lang) || activePeer.node_id} (uji tiap 30 dtk)`
                    )}
                  </span>
                  <div className="flex items-center gap-3 text-[11px] text-[var(--text-muted)]">
                    <span>
                      min <strong className="text-[var(--text-primary)]">{rttStats.min.toFixed(1)}ms</strong>
                    </span>
                    <span>
                      {L('avg', 'rerata')}{' '}
                      <strong className="text-cyan-400">{rttStats.avg.toFixed(1)}ms</strong>
                    </span>
                    <span>
                      {L('peak', 'puncak')}{' '}
                      <strong className="text-[var(--text-primary)]">{rttStats.max.toFixed(1)}ms</strong>
                    </span>
                  </div>
                </div>
                <AuroraWave data={rttHistory} fromColor="#cbd5e1" toColor="#38bdf8" height={54} />
              </div>
            )}
          </div>
        )}
      </section>

      {/* 2. Per-Node Live VNIC Cards */}
      <section className={`grid grid-cols-1 ${nodes.length > 1 ? 'md:grid-cols-2' : ''} gap-4`}>
        {nodes.map((n) => {
          const m = n.live?.metric
          const selected = n.id === activeId
          return (
            <div
              key={n.id}
              onClick={() => onSelectNode(n.id)}
              className={`aurora-card-interactive rounded-2xl p-5 space-y-3.5 cursor-pointer transition-colors ${
                nodes.length > 1 && selected
                  ? 'ring-1 ring-sky-400/45 shadow-[0_0_24px_-12px_rgba(56,189,248,0.45)]'
                  : ''
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <span
                    className={`h-2 w-2 rounded-full shrink-0 ${
                      n.status === 'online' ? 'dot-live' : 'bg-rose-500'
                    }`}
                  />
                  <span className="text-sm font-bold font-mono text-[var(--text-primary)]">{n.id}</span>
                  <span className="text-[11px] font-mono text-[var(--text-muted)] truncate">
                    {n.region}
                  </span>
                </div>
                {n.public_ip && (
                  <button
                    onClick={(e) => {
                      e.stopPropagation()
                      if (!masked) copyIP(n.public_ip)
                    }}
                    title={masked ? L('Hidden in Privacy Mode', 'Disembunyikan di Mode Privasi') : L('Copy Public IP', 'Salin IP Publik')}
                    className="px-2 py-0.5 rounded-md text-[11px] font-mono aurora-elevated text-[var(--text-secondary)] hover:text-[var(--text-primary)] inline-flex items-center gap-1 cursor-pointer"
                  >
                    {maskIP(n.public_ip)}
                    {!masked && (
                      copiedIp === n.public_ip ? (
                        <Check className="h-3 w-3 text-sky-400" />
                      ) : (
                        <Copy className="h-3 w-3 opacity-70" />
                      )
                    )}
                  </button>
                )}
              </div>

              <div className="grid grid-cols-3 gap-2.5 font-mono">
                <div className="aurora-elevated rounded-xl p-2.5">
                  <div className="text-[10px] text-[var(--text-muted)]">
                    {L('INBOUND (RX)', 'MASUK (RX)')}
                  </div>
                  <div className="text-xs sm:text-sm font-semibold text-[var(--text-primary)] mt-0.5 tabular">
                    {m ? fmtBitrate(m.net_rx_bps) : '—'}
                  </div>
                </div>
                <div className="aurora-elevated rounded-xl p-2.5">
                  <div className="text-[10px] text-[var(--text-muted)]">
                    {L('OUTBOUND (TX)', 'KELUAR (TX)')}
                  </div>
                  <div className="text-xs sm:text-sm font-semibold text-sky-400 mt-0.5">
                    {m ? fmtBitrate(m.net_tx_bps) : '—'}
                  </div>
                </div>
                <div className="aurora-elevated rounded-xl p-2.5">
                  <div className="text-[10px] text-[var(--text-muted)]">
                    {L('TCP SESSIONS', 'KONEKSI TCP')}
                  </div>
                  <div className="text-xs sm:text-sm font-semibold text-[var(--text-primary)] mt-0.5">
                    {m ? `${m.tcp_estab} ${L('estab', 'aktif')}` : '—'}
                  </div>
                </div>
              </div>
            </div>
          )
        })}
      </section>

      {/* 3. Time-Series Network & TCP Connections Charts */}
      <section className="space-y-3 min-w-0">
        <div className="flex flex-wrap items-center justify-between gap-3 min-w-0">
          <div className="flex flex-wrap items-center gap-2.5 min-w-0 max-w-full">
            <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-1.5">
              <Network className="h-3.5 w-3.5 text-cyan-400" />
              {L('Traffic Telemetry', 'Telemetri Trafik')}
              {nodes.length <= 1 && activeNode?.id && (
                <>
                  {' '}
                  · <span className="font-mono text-cyan-400">{activeNode.id}</span>
                </>
              )}
            </h3>
            {nodes.length > 1 && (
              <div className="max-w-full overflow-x-auto no-scrollbar">
                <div className="inline-flex w-max p-0.5 rounded-lg aurora-elevated">
                  {nodes.map((n) => (
                    <button
                      key={n.id}
                      onClick={() => onSelectNode(n.id)}
                      className={`px-2.5 py-1 rounded-md text-[11px] font-mono font-semibold whitespace-nowrap cursor-pointer transition-colors ${
                        n.id === activeId
                          ? 'seg-active'
                          : 'border border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                      }`}
                    >
                      {n.id}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2 min-w-0 max-w-full">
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
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          <EnterpriseChart
            title={`${L('Network Throughput', 'Lalu Lintas Jaringan')} · ${activeNode?.id || ''}`}
            subtitle={`${L('VNIC RX / TX Throughput', 'Kecepatan RX / TX VNIC')} (${range})`}
            timestamps={chart.ts}
            series={[
              { key: 'rx', label: 'RX', color: '#cbd5e1', values: chart.rx, format: (v) => `${v.toFixed(2)} Mbps` },
              { key: 'tx', label: 'TX', color: '#38bdf8', values: chart.tx, format: (v) => `${v.toFixed(2)} Mbps` },
            ]}
          />
          <EnterpriseChart
            title={`${L('TCP Socket Activity', 'Aktivitas Koneksi TCP')} · ${activeNode?.id || ''}`}
            subtitle={L(
              'Active connections (ESTABLISHED) & listening sockets (LISTEN)',
              'Koneksi aktif (ESTABLISHED) dan port terbuka (LISTEN)'
            )}
            timestamps={chart.ts}
            series={[
              { key: 'estab', label: L('Estab', 'Aktif'), color: '#cbd5e1', values: chart.estab, format: (v) => `${Math.round(v)}` },
              { key: 'listen', label: L('Listen', 'Terbuka'), color: '#06b6d4', values: chart.listen, format: (v) => `${Math.round(v)}` },
            ]}
          />
        </div>
      </section>

      {/* 4. Fleet Listening Ports Directory (ss) */}
      <section className="aurora-card rounded-2xl p-5 space-y-4 min-w-0">
        <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-3 min-w-0">
          <div className="min-w-0">
            <h3 className="text-sm font-semibold text-[var(--text-primary)] flex items-center gap-2">
              <Radio className="h-4 w-4 text-sky-400" />
              {L('Listening Ports & Network Exposure', 'Daftar Port Terbuka & Akses Jaringan')}
            </h3>
            <p className="text-xs font-mono text-[var(--text-muted)] mt-0.5">
              {allPorts.length} {L('total ports', 'total port')} · {publicCount}{' '}
              {L('public bind', 'akses publik')} · {allPorts.length - publicCount}{' '}
              {L('localhost only', 'lokal saja')}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2 min-w-0 max-w-full">
            {nodes.length > 1 && (
              <div className="max-w-full overflow-x-auto no-scrollbar">
                <div className="inline-flex w-max p-0.5 rounded-lg aurora-elevated text-[11px] font-mono">
                  {['ALL', ...nodes.map((n) => n.id)].map((id) => (
                    <button
                      key={id}
                      onClick={() => setPortNodeFilter(id)}
                      className={`px-2.5 py-1 rounded-md whitespace-nowrap cursor-pointer ${
                        portNodeFilter === id ? 'subtab-active' : 'text-[var(--text-secondary)]'
                      }`}
                    >
                      {id === 'ALL' ? L('All', 'Semua') : id}
                    </button>
                  ))}
                </div>
              </div>
            )}

            <div className="inline-flex p-0.5 rounded-lg aurora-elevated text-[11px] font-mono">
              {(['ALL', 'PUBLIC', 'LOCAL'] as const).map((sc) => (
                <button
                  key={sc}
                  onClick={() => setPortScopeFilter(sc)}
                  className={`px-2.5 py-1 rounded-md cursor-pointer ${
                    portScopeFilter === sc ? 'subtab-active' : 'text-[var(--text-secondary)]'
                  }`}
                >
                  {sc === 'ALL'
                    ? L('All', 'Semua')
                    : sc === 'PUBLIC'
                    ? L('Public', 'Publik')
                    : L('Local', 'Lokal')}
                </button>
              ))}
            </div>

            <div className="relative w-full sm:w-44">
              <Search className="h-3.5 w-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                value={portSearch}
                onChange={(e) => setPortSearch(e.target.value)}
                placeholder={L('Filter port or process...', 'Cari port atau proses...')}
                className="w-full pl-8 pr-2.5 py-1.5 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
              />
            </div>
          </div>
        </div>

        <div className="overflow-x-auto max-h-80">
          <table className="w-full text-left text-xs font-mono">
            <thead>
              <tr className="border-b border-[var(--border-subtle)] text-[11px] text-[var(--text-muted)]">
                <th className="py-2 pr-3">{L('Server', 'Server')}</th>
                <th className="py-2 pr-3">{L('Proto', 'Protokol')}</th>
                <th className="py-2 pr-3">{L('Address', 'Alamat')}</th>
                <th className="py-2 pr-3">Port</th>
                <th className="py-2 pr-3">{L('Scope', 'Akses')}</th>
                <th className="py-2">{L('Process', 'Proses')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--border-subtle)]">
              {filteredPorts.map((p, i) => (
                <tr key={`${p.nodeId}-${p.proto}-${p.address}-${p.port}-${i}`} className="hover-row">
                  <td className="py-2 pr-3 text-[var(--text-secondary)] whitespace-nowrap">{p.nodeId}</td>
                  <td className="py-2 pr-3 uppercase text-[var(--text-muted)]">{p.proto}</td>
                  <td className="py-2 pr-3 text-[var(--text-secondary)]">{p.address}</td>
                  <td className="py-2 pr-3 font-bold text-[var(--text-primary)]">{p.port}</td>
                  <td className="py-2 pr-3">
                    <span
                      className={`px-2 py-0.5 rounded text-[10px] font-semibold inline-flex items-center gap-1 ${
                        p.isPublic
                          ? 'bg-cyan-500/12 text-cyan-400 border border-cyan-500/25'
                          : 'aurora-elevated text-[var(--text-muted)]'
                      }`}
                    >
                      {p.isPublic && <Globe className="h-2.5 w-2.5" />}
                      {p.isPublic ? L('PUBLIC', 'PUBLIK') : L('LOCAL', 'LOKAL')}
                    </span>
                  </td>
                  <td className="py-2 text-cyan-400 truncate max-w-[180px]">{p.process || '—'}</td>
                </tr>
              ))}
              {filteredPorts.length === 0 && (
                <tr>
                  <td colSpan={6} className="py-6 text-center text-[var(--text-muted)]">
                    {L('No matching listening ports.', 'Tidak ada port yang sesuai dengan pencarian.')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  )
})
