import React, { useMemo, useState } from 'react'
import { ArrowRight, Cloud, Cpu, Globe, PlusCircle, Radio, Server, ShieldCheck } from 'lucide-react'
import type { InterconnectSnapshot, NavTab, OverviewNode, ProbeView } from '../types'
import { fmtBitrate } from '../lib/format'
import { shortCity, useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'

interface NetworkTopologyMapProps {
  nodes: OverviewNode[]
  interconnect?: InterconnectSnapshot
  probes: ProbeView[]
  onSelectNode: (nodeId: string) => void
  onSelectPeer: (peerId: string) => void
  onOpenCompute: (nodeId: string) => void
  onNavigate?: (tab: NavTab) => void
}

type SelectedItem =
  | { kind: 'hub' }
  | { kind: 'peer'; nodeId: string }
  | { kind: 'edge'; target: 'cf' | 'oci' }
  | { kind: 'probes' }

function curvePath(x1: number, y1: number, x2: number, y2: number): string {
  const dx = Math.abs(x2 - x1) * 0.48
  const c1x = x2 >= x1 ? x1 + dx : x1 - dx
  const c2x = x2 >= x1 ? x2 - dx : x2 + dx
  return `M ${x1} ${y1} C ${c1x} ${y1}, ${c2x} ${y2}, ${x2} ${y2}`
}

export const NetworkTopologyMap: React.FC<NetworkTopologyMapProps> = ({
  nodes,
  interconnect,
  probes,
  onSelectNode,
  onSelectPeer,
  onOpenCompute,
  onNavigate,
}) => {
  const { lang, L } = useI18n()
  const { maskIP } = usePrivacy()

  const hubNode = nodes.find((n) => n.id === interconnect?.hub_node_id) || nodes[0]
  const peers = interconnect?.peers ?? []
  const [selected, setSelected] = useState<SelectedItem>({ kind: 'hub' })

  const probesHealthy = probes.filter((p) => p.latest?.ok).length
  const avgTTFB = useMemo(() => {
    const ok = probes.filter((p) => p.latest?.ok && p.latest.ttfb_ms > 0)
    if (!ok.length) return 0
    return Math.round(ok.reduce((a, p) => a + (p.latest?.ttfb_ms ?? 0), 0) / ok.length)
  }, [probes])

  // Build right-column targets: up to 8 peer nodes + optional HTTPS Endpoints cluster
  const rightTargets = useMemo(() => {
    const list: Array<
      | {
          kind: 'peer'
          id: string
          label: string
          sub: string
          rttText: string
          mode: string
          online: boolean
          node?: OverviewNode
        }
      | {
          kind: 'probes'
          id: string
          label: string
          sub: string
          rttText: string
          mode: string
          online: boolean
        }
    > = peers.slice(0, 8).map((p) => {
      const pn = nodes.find((n) => n.id === p.node_id)
      const wsUp = Boolean(pn?.live?.connected)
      const ok = p.reachable || wsUp
      const city = shortCity(p.region || pn?.region, lang) || p.region || 'OCI'
      return {
        kind: 'peer' as const,
        id: p.node_id,
        label: p.node_id,
        sub: `${city} · ${pn?.live?.metric ? fmtBitrate(pn.live.metric.net_rx_bps + pn.live.metric.net_tx_bps) : p.region || 'OCI'}`,
        rttText: p.reachable ? `${p.rtt_ms.toFixed(1)} ms` : wsUp ? 'WSS' : L('Offline', 'Offline'),
        mode: p.probe_mode === 'wss' ? 'WSS' : p.reachable ? 'TCP' : 'OFF',
        online: ok,
        node: pn,
      }
    })

    if (probes.length > 0) {
      list.push({
        kind: 'probes',
        id: 'https-probes',
        label: L('HTTPS Endpoints', 'Endpoint HTTPS'),
        sub: `${probesHealthy}/${probes.length} ${L('Healthy', 'Normal')}${avgTTFB ? ` · ${avgTTFB}ms` : ''}`,
        rttText: avgTTFB ? `${avgTTFB} ms` : `${probesHealthy}/${probes.length}`,
        mode: 'TLS',
        online: probesHealthy === probes.length,
      })
    }
    return list
  }, [peers, nodes, probes, probesHealthy, avgTTFB, lang, L])

  const W = 920
  const H = Math.max(296, 96 + Math.max(2, rightTargets.length) * 84)
  const hubX = 460
  const hubY = H / 2

  const leftNodes = [
    {
      id: 'cf' as const,
      x: 132,
      y: H * 0.31,
      title: 'Cloudflare Edge',
      sub: '1.1.1.1 · Anycast',
      rtt: interconnect?.cloudflare_ms ? `${interconnect.cloudflare_ms.toFixed(1)} ms` : '—',
      ok: Boolean(interconnect?.cloudflare_ms && interconnect.cloudflare_ms > 0),
    },
    {
      id: 'oci' as const,
      x: 132,
      y: H * 0.69,
      title: 'OCI Regional API',
      sub: (interconnect?.oci_api_region || hubNode?.region || 'oci').toUpperCase(),
      rtt: interconnect?.oci_api_ms ? `${interconnect.oci_api_ms.toFixed(1)} ms` : '—',
      ok: Boolean(interconnect?.oci_api_ms && interconnect.oci_api_ms > 0),
    },
  ]

  const rightX = 788
  const rightPositions = rightTargets.map((_, idx) => {
    if (rightTargets.length === 1) return hubY
    const pad = 64
    const span = H - pad * 2
    return pad + (span * idx) / (rightTargets.length - 1)
  })

  const hubOnline = hubNode?.status === 'online'
  const hubCPU = hubNode?.live?.metric?.cpu_pct ?? 0
  const hubRAM = hubNode?.live?.metric?.ram_pct ?? 0
  const hubBitrate = hubNode?.live?.metric
    ? fmtBitrate(hubNode.live.metric.net_rx_bps + hubNode.live.metric.net_tx_bps)
    : '—'
  const hubCity = shortCity(hubNode?.region || interconnect?.hub_region, lang) || hubNode?.region || 'OCI'

  const inspectedPeer =
    selected.kind === 'peer' ? nodes.find((n) => n.id === selected.nodeId) : undefined
  const inspectedPeerMeta =
    selected.kind === 'peer' ? peers.find((p) => p.node_id === selected.nodeId) : undefined

  const handleSelectHub = () => {
    setSelected({ kind: 'hub' })
    if (hubNode) onSelectNode(hubNode.id)
  }

  const handleSelectRight = (rt: (typeof rightTargets)[number]) => {
    if (rt.kind === 'peer') {
      setSelected({ kind: 'peer', nodeId: rt.id })
      onSelectPeer(rt.id)
      onSelectNode(rt.id)
    } else {
      setSelected({ kind: 'probes' })
    }
  }

  return (
    <div className="space-y-3.5">
      {/* Topology Radar Container (always obsidian dark canvas for crisp contrast in both Light & Dark themes) */}
      <div className="rounded-xl bg-[#050811] border border-white/10 overflow-hidden relative">
        <div className="px-3.5 py-2 border-b border-white/10 flex flex-wrap items-center justify-between gap-2 text-[10.5px] font-mono text-[#94a3b8]">
          <span className="inline-flex items-center gap-1.5 text-[#7dd3fc]">
            <Radio className="h-3 w-3 animate-pulse shrink-0" />
            <span className="hidden sm:inline">
              {L('LIVE INTERACTIVE TOPOLOGY · CLICK ANY NODE TO INSPECT', 'TOPOLOGI JARINGAN LANGSUNG · KLIK NODE UNTUK INSPEKSI')}
            </span>
            <span className="sm:hidden">
              {L('LIVE TOPOLOGY · TAP NODE', 'TOPOLOGI LANGSUNG · KETUK NODE')}
            </span>
          </span>
          <div className="flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <span className="h-2 w-2 rounded-full bg-sky-400" /> {L('Healthy', 'Normal')}
            </span>
            <span className="inline-flex items-center gap-1">
              <span className="h-2 w-2 rounded-full bg-amber-400" /> {L('Degraded', 'Waspada')}
            </span>
            <span className="inline-flex items-center gap-1">
              <span className="h-2 w-2 rounded-full bg-rose-500" /> Offline
            </span>
          </div>
        </div>

        {/* Mobile (< 640px): Native Vertical Interactive Topology Flow — thumb-friendly, zero squinting */}
        <div className="sm:hidden p-3.5 space-y-2.5">
          {/* Upstream Edge Tier */}
          <div className="grid grid-cols-2 gap-2">
            {leftNodes.map((ln) => {
              const active = selected.kind === 'edge' && selected.target === ln.id
              return (
                <button
                  key={ln.id}
                  type="button"
                  onClick={() => setSelected({ kind: 'edge', target: ln.id })}
                  className={`text-left rounded-xl p-2.5 bg-[#0b101b] border transition-colors cursor-pointer ${
                    active ? 'border-sky-400' : 'border-white/10'
                  }`}
                >
                  <div className="flex items-center justify-between gap-1">
                    <span className="flex items-center gap-1.5 text-[11px] font-semibold text-[#f8fafc] truncate">
                      <span className={`h-2 w-2 rounded-full shrink-0 ${ln.ok ? 'bg-sky-400' : 'bg-amber-400'}`} />
                      {ln.id === 'cf' ? 'Cloudflare' : 'OCI API'}
                    </span>
                    <span className="text-[10.5px] font-mono font-semibold text-[#7dd3fc] shrink-0">
                      {ln.rtt}
                    </span>
                  </div>
                  <div className="text-[10px] font-mono text-[#78869b] truncate mt-1">{ln.sub}</div>
                </button>
              )
            })}
          </div>

          {/* Vertical Flow Connector */}
          <div className="flex justify-center">
            <div className="h-4 w-px bg-gradient-to-b from-slate-400/50 via-sky-400 to-sky-400/60" />
          </div>

          {/* Center Focal Hub Card */}
          <button
            type="button"
            onClick={handleSelectHub}
            className={`w-full text-left rounded-2xl p-3.5 bg-[#0d1424] border transition-colors cursor-pointer ${
              selected.kind === 'hub' ? 'border-sky-400 shadow-[0_0_20px_-8px_rgba(56,189,248,0.65)]' : 'border-sky-400/35'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <span className="px-2 py-0.5 rounded-full text-[9.5px] font-mono font-bold bg-sky-500/20 text-[#7dd3fc]">
                  {L('HUB', 'PUSAT')}
                </span>
                <span className="text-sm font-bold font-mono text-[#f8fafc] truncate">
                  {hubNode?.id || 'hub'}
                </span>
              </div>
              <span className={`h-2.5 w-2.5 rounded-full shrink-0 ${hubOnline ? 'bg-sky-400 shadow-[0_0_8px_#38bdf8]' : 'bg-rose-500'}`} />
            </div>
            <div className="text-[11px] font-mono text-[#94a3b8] mt-1">
              {hubCity} · {hubBitrate} · CPU {hubCPU.toFixed(0)}% · RAM {hubRAM.toFixed(0)}%
            </div>
            <div className="grid grid-cols-2 gap-2 mt-2">
              <div className="h-1 rounded-full bg-white/10 overflow-hidden">
                <div className="h-full bg-sky-400 rounded-full" style={{ width: `${Math.max(4, Math.min(100, hubCPU))}%` }} />
              </div>
              <div className="h-1 rounded-full bg-white/10 overflow-hidden">
                <div className="h-full bg-cyan-400 rounded-full" style={{ width: `${Math.max(4, Math.min(100, hubRAM))}%` }} />
              </div>
            </div>
          </button>

          {/* Vertical Flow Connector */}
          <div className="flex justify-center">
            <div className="h-4 w-px bg-gradient-to-b from-sky-400/80 to-cyan-400/60" />
          </div>

          {/* Downstream Peers & Endpoints */}
          {rightTargets.length > 0 ? (
            <div className="space-y-2">
              {rightTargets.map((rt) => {
                const isSel =
                  (selected.kind === 'peer' && rt.kind === 'peer' && selected.nodeId === rt.id) ||
                  (selected.kind === 'probes' && rt.kind === 'probes')
                return (
                  <button
                    key={rt.id}
                    type="button"
                    onClick={() => handleSelectRight(rt)}
                    className={`w-full text-left rounded-xl p-3 bg-[#0b101b] border transition-colors cursor-pointer flex items-center justify-between gap-2 ${
                      isSel
                        ? 'border-sky-400'
                        : rt.online
                        ? 'border-white/10'
                        : 'border-rose-500/40'
                    }`}
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span
                          className={`h-2 w-2 rounded-full shrink-0 ${
                            rt.online
                              ? rt.kind === 'probes'
                                ? 'bg-cyan-400'
                                : 'bg-sky-400'
                              : rt.kind === 'probes'
                              ? 'bg-amber-400'
                              : 'bg-rose-500'
                          }`}
                        />
                        <span className="text-xs font-bold font-mono text-[#f8fafc] truncate">{rt.label}</span>
                        <span className="px-1.5 py-0.5 rounded text-[9px] font-mono font-bold bg-sky-500/15 text-[#7dd3fc]">
                          {rt.mode}
                        </span>
                      </div>
                      <div className="text-[10.5px] font-mono text-[#78869b] truncate mt-1">{rt.sub}</div>
                    </div>
                    <span
                      className={`px-2 py-0.5 rounded-full text-[10.5px] font-mono font-semibold border shrink-0 ${
                        rt.online
                          ? 'bg-[#09101d] border-cyan-400/40 text-[#67e8f9]'
                          : 'bg-[#09101d] border-rose-500/45 text-[#fda4af]'
                      }`}
                    >
                      {rt.rttText}
                    </span>
                  </button>
                )
              })}
            </div>
          ) : (
            <button
              type="button"
              onClick={() => onNavigate?.('endpoints')}
              className="w-full rounded-xl p-3 border border-dashed border-white/15 text-xs font-mono text-[#94a3b8] flex items-center justify-center gap-2 cursor-pointer hover:border-sky-400/40"
            >
              <PlusCircle className="h-3.5 w-3.5 text-[#7dd3fc]" />
              {L('Add peer agent or HTTPS endpoint', 'Tambah agen server atau endpoint HTTPS')}
            </button>
          )}
        </div>

        {/* Tablet & Desktop (>= 640px): Full Wide Interactive Animated SVG Topology Map */}
        <svg
          viewBox={`0 0 ${W} ${H}`}
          className="hidden sm:block w-full h-auto select-none"
          role="img"
          aria-label={L('Live OCI Network Topology Map', 'Peta Topologi Jaringan OCI Langsung')}
        >
          <defs>
            <pattern id="topo-grid" width="28" height="28" patternUnits="userSpaceOnUse">
              <circle cx="2" cy="2" r="1" fill="rgba(148,163,184,0.12)" />
            </pattern>
            <radialGradient id="topo-hub-glow" cx="50%" cy="50%" r="50%">
              <stop offset="0%" stopColor="rgba(56,189,248,0.22)" />
              <stop offset="100%" stopColor="rgba(56,189,248,0)" />
            </radialGradient>
            <linearGradient id="topo-edge-ok" x1="0%" y1="0%" x2="100%" y2="0%">
              <stop offset="0%" stopColor="#94a3b8" stopOpacity="0.45" />
              <stop offset="50%" stopColor="#38bdf8" stopOpacity="0.95" />
              <stop offset="100%" stopColor="#22d3ee" stopOpacity="0.65" />
            </linearGradient>
          </defs>

          <rect width={W} height={H} fill="url(#topo-grid)" />
          <circle cx={hubX} cy={hubY} r="135" fill="url(#topo-hub-glow)" />

          {/* Edges: Left Cloud/Edge -> Hub */}
          {leftNodes.map((ln, idx) => {
            const d = curvePath(ln.x + 98, ln.y, hubX - 108, hubY)
            const active = selected.kind === 'edge' && selected.target === ln.id
            const midX = (ln.x + 98 + hubX - 108) / 2
            const midY = (ln.y + hubY) / 2
            return (
              <g key={`edge-l-${ln.id}`}>
                <path
                  d={d}
                  fill="none"
                  stroke={active ? '#38bdf8' : 'url(#topo-edge-ok)'}
                  strokeWidth={active ? 2.6 : 1.8}
                  strokeDasharray={ln.ok ? undefined : '5 5'}
                  opacity={active ? 1 : 0.78}
                />
                {ln.ok && (
                  <circle r="3.2" fill="#38bdf8">
                    <animateMotion dur={`${2.6 + idx * 0.7}s`} repeatCount="indefinite" path={d} />
                  </circle>
                )}
                <g transform={`translate(${midX}, ${midY})`}>
                  <rect x="-34" y="-11" width="68" height="22" rx="11" fill="#09101d" stroke="rgba(56,189,248,0.38)" strokeWidth="1" />
                  <text
                    x="0"
                    y="4"
                    textAnchor="middle"
                    fill="#7dd3fc"
                    fontSize="10.5"
                    fontFamily="JetBrains Mono, monospace"
                    fontWeight="600"
                  >
                    {ln.rtt}
                  </text>
                </g>
              </g>
            )
          })}

          {/* Edges: Hub -> Right Peers & HTTPS Endpoints */}
          {rightTargets.map((rt, idx) => {
            const ry = rightPositions[idx]
            const d = curvePath(hubX + 108, hubY, rightX - 104, ry)
            const isSel =
              (selected.kind === 'peer' && rt.kind === 'peer' && selected.nodeId === rt.id) ||
              (selected.kind === 'probes' && rt.kind === 'probes')
            const stroke = !rt.online
              ? rt.kind === 'probes'
                ? '#f59e0b'
                : '#f43f5e'
              : isSel
              ? '#38bdf8'
              : 'url(#topo-edge-ok)'
            const midX = (hubX + 108 + rightX - 104) / 2
            const midY = (hubY + ry) / 2
            return (
              <g key={`edge-r-${rt.id}`}>
                <path
                  d={d}
                  fill="none"
                  stroke={stroke}
                  strokeWidth={isSel ? 2.8 : 2}
                  strokeDasharray={rt.online ? undefined : '6 5'}
                  opacity={isSel ? 1 : 0.85}
                />
                {rt.online && (
                  <circle r="3.4" fill={rt.kind === 'probes' ? '#22d3ee' : '#38bdf8'}>
                    <animateMotion dur={`${2.2 + idx * 0.5}s`} repeatCount="indefinite" path={d} />
                  </circle>
                )}
                <g transform={`translate(${midX}, ${midY})`}>
                  <rect
                    x="-40"
                    y="-11"
                    width="80"
                    height="22"
                    rx="11"
                    fill="#09101d"
                    stroke={rt.online ? 'rgba(34,211,238,0.45)' : 'rgba(244,63,94,0.5)'}
                    strokeWidth="1"
                  />
                  <text
                    x="0"
                    y="4"
                    textAnchor="middle"
                    fill={rt.online ? '#67e8f9' : '#fda4af'}
                    fontSize="10.5"
                    fontFamily="JetBrains Mono, monospace"
                    fontWeight="600"
                  >
                    {rt.rttText}
                  </text>
                </g>
              </g>
            )
          })}

          {/* Empty Right Target Placeholder (single-node without endpoints) */}
          {rightTargets.length === 0 && (
            <g>
              <path
                d={curvePath(hubX + 108, hubY, rightX - 104, hubY)}
                fill="none"
                stroke="rgba(148,163,184,0.32)"
                strokeWidth="1.5"
                strokeDasharray="6 6"
              />
              <g
                transform={`translate(${rightX}, ${hubY})`}
                onClick={() => onNavigate?.('endpoints')}
                className="cursor-pointer"
              >
                <rect
                  x="-104"
                  y="-32"
                  width="208"
                  height="64"
                  rx="14"
                  fill="#0b101b"
                  stroke="rgba(148,163,184,0.28)"
                  strokeDasharray="5 4"
                  strokeWidth="1.2"
                />
                <text x="0" y="-4" textAnchor="middle" fill="#cbd5e1" fontSize="11.5" fontWeight="600" fontFamily="Inter, system-ui, sans-serif">
                  {L('+ Add Peer / Endpoint', '+ Tambah Server / Endpoint')}
                </text>
                <text x="0" y="14" textAnchor="middle" fill="#78869b" fontSize="10" fontFamily="JetBrains Mono, monospace">
                  {L('Single-node mode active', 'Mode satu server aktif')}
                </text>
              </g>
            </g>
          )}

          {/* Left External Nodes (Cloudflare + OCI API) */}
          {leftNodes.map((ln) => {
            const active = selected.kind === 'edge' && selected.target === ln.id
            return (
              <g
                key={ln.id}
                transform={`translate(${ln.x}, ${ln.y})`}
                onClick={() => setSelected({ kind: 'edge', target: ln.id })}
                role="button"
                tabIndex={0}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') setSelected({ kind: 'edge', target: ln.id })
                }}
                className="cursor-pointer focus:outline-none"
              >
                <rect
                  x="-98"
                  y="-30"
                  width="196"
                  height="60"
                  rx="14"
                  fill="#0b101b"
                  stroke={active ? '#38bdf8' : 'rgba(226,232,240,0.14)'}
                  strokeWidth={active ? 2 : 1.2}
                />
                <circle cx="-78" cy="-8" r="4.5" fill={ln.ok ? '#38bdf8' : '#f59e0b'} />
                <text x="-66" y="-4" fill="#f8fafc" fontSize="12.5" fontWeight="700" fontFamily="Inter, system-ui, sans-serif">
                  {ln.title}
                </text>
                <text x="-82" y="15" fill="#78869b" fontSize="10.5" fontFamily="JetBrains Mono, monospace">
                  {ln.sub}
                </text>
              </g>
            )
          })}

          {/* Center Focal Node: Primary Hub */}
          <g
            transform={`translate(${hubX}, ${hubY})`}
            onClick={handleSelectHub}
            role="button"
            tabIndex={0}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') handleSelectHub()
            }}
            className="cursor-pointer focus:outline-none"
          >
            <rect
              x="-108"
              y="-56"
              width="216"
              height="112"
              rx="18"
              fill="#0d1424"
              stroke={selected.kind === 'hub' ? '#38bdf8' : 'rgba(56,189,248,0.45)'}
              strokeWidth={selected.kind === 'hub' ? 2.4 : 1.5}
            />
            <rect x="-92" y="-44" width="54" height="16" rx="8" fill="rgba(56,189,248,0.16)" />
            <text x="-65" y="-33" textAnchor="middle" fill="#7dd3fc" fontSize="9.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
              {L('HUB', 'PUSAT')}
            </text>
            <circle cx="88" cy="-36" r="5" fill={hubOnline ? '#38bdf8' : '#f43f5e'} />
            <text x="-92" y="-8" fill="#f8fafc" fontSize="15" fontWeight="700" fontFamily="JetBrains Mono, monospace">
              {(hubNode?.id || 'hub').slice(0, 18)}
            </text>
            <text x="-92" y="10" fill="#94a3b8" fontSize="10.5" fontFamily="JetBrains Mono, monospace">
              {hubCity} · {hubBitrate}
            </text>
            <text x="-92" y="31" fill="#cbd5e1" fontSize="10" fontFamily="JetBrains Mono, monospace">
              CPU {hubCPU.toFixed(0)}% · RAM {hubRAM.toFixed(0)}%
            </text>
            {/* Dual mini bars: CPU (left) & RAM (right) */}
            <rect x="-92" y="39" width="88" height="4" rx="2" fill="rgba(255,255,255,0.08)" />
            <rect x="-92" y="39" width={Math.max(5, Math.min(88, (hubCPU / 100) * 88))} height="4" rx="2" fill="#38bdf8" />
            <rect x="4" y="39" width="88" height="4" rx="2" fill="rgba(255,255,255,0.08)" />
            <rect x="4" y="39" width={Math.max(5, Math.min(88, (hubRAM / 100) * 88))} height="4" rx="2" fill="#22d3ee" />
          </g>

          {/* Right Target Nodes (Peer Agents + HTTPS Endpoints Cluster) */}
          {rightTargets.map((rt, idx) => {
            const ry = rightPositions[idx]
            const isSel =
              (selected.kind === 'peer' && rt.kind === 'peer' && selected.nodeId === rt.id) ||
              (selected.kind === 'probes' && rt.kind === 'probes')
            const dotColor = rt.online
              ? rt.kind === 'probes'
                ? '#22d3ee'
                : '#38bdf8'
              : rt.kind === 'probes'
              ? '#f59e0b'
              : '#f43f5e'
            return (
              <g
                key={rt.id}
                transform={`translate(${rightX}, ${ry})`}
                onClick={() => handleSelectRight(rt)}
                role="button"
                tabIndex={0}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') handleSelectRight(rt)
                }}
                className="cursor-pointer focus:outline-none"
              >
                <rect
                  x="-104"
                  y="-32"
                  width="208"
                  height="64"
                  rx="14"
                  fill="#0b101b"
                  stroke={isSel ? '#38bdf8' : rt.online ? 'rgba(226,232,240,0.15)' : 'rgba(244,63,94,0.45)'}
                  strokeWidth={isSel ? 2 : 1.2}
                />
                <circle cx="-84" cy="-10" r="4.5" fill={dotColor} />
                <text x="-72" y="-6" fill="#f8fafc" fontSize="13" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                  {rt.label.slice(0, 17)}
                </text>
                <rect x="64" y="-20" width="30" height="15" rx="6" fill="rgba(56,189,248,0.12)" />
                <text x="79" y="-9.5" textAnchor="middle" fill="#7dd3fc" fontSize="9" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                  {rt.mode}
                </text>
                <text x="-88" y="15" fill="#78869b" fontSize="10.5" fontFamily="JetBrains Mono, monospace">
                  {rt.sub.slice(0, 26)}
                </text>
              </g>
            )
          })}
        </svg>
      </div>

      {/* Interactive Selected Node Inspector Bar */}
      <div className="aurora-elevated rounded-xl px-4 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs">
        {selected.kind === 'hub' && hubNode && (
          <>
            <div className="flex items-center gap-3 min-w-0">
              <div className="h-8 w-8 rounded-lg bg-sky-500/15 border border-sky-400/30 flex items-center justify-center text-sky-400 shrink-0">
                <Server className="h-4 w-4" />
              </div>
              <div className="min-w-0 font-mono">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-bold text-[var(--text-primary)]">{hubNode.id}</span>
                  <span className="text-[10.5px] text-sky-400">{hubNode.region || 'OCI'}</span>
                  <span className="text-[10.5px] text-[var(--text-muted)]">{maskIP(hubNode.public_ip)}</span>
                </div>
                <div className="text-[11px] text-[var(--text-secondary)] mt-0.5">
                  CPU {hubCPU.toFixed(1)}% · RAM {hubRAM.toFixed(1)}% · VNIC {hubBitrate} ·{' '}
                  {hubNode.live?.metric?.tcp_estab ?? 0} TCP
                </div>
              </div>
            </div>
            <button
              type="button"
              onClick={() => onOpenCompute(hubNode.id)}
              className="px-3 py-1.5 rounded-lg text-[11px] font-mono bg-sky-500/15 border border-sky-400/35 text-sky-300 hover:bg-sky-500/25 inline-flex items-center justify-center gap-1 cursor-pointer shrink-0"
            >
              <Cpu className="h-3.5 w-3.5" /> {L('Inspect Compute', 'Detail Komputasi')} <ArrowRight className="h-3 w-3" />
            </button>
          </>
        )}

        {selected.kind === 'peer' && inspectedPeer && (
          <>
            <div className="flex items-center gap-3 min-w-0">
              <div className="h-8 w-8 rounded-lg bg-cyan-500/15 border border-cyan-400/30 flex items-center justify-center text-cyan-400 shrink-0">
                <Server className="h-4 w-4" />
              </div>
              <div className="min-w-0 font-mono">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-bold text-[var(--text-primary)]">{inspectedPeer.id}</span>
                  <span className="text-[10.5px] text-cyan-400">{inspectedPeer.region || 'OCI'}</span>
                  <span className="text-[10.5px] text-[var(--text-muted)]">{maskIP(inspectedPeer.public_ip)}</span>
                </div>
                <div className="text-[11px] text-[var(--text-secondary)] mt-0.5">
                  RTT{' '}
                  {inspectedPeerMeta?.reachable
                    ? `${inspectedPeerMeta.rtt_ms.toFixed(1)} ms (${inspectedPeerMeta.probe_mode || 'tcp'})`
                    : '—'}{' '}
                  · CPU {(inspectedPeer.live?.metric?.cpu_pct ?? 0).toFixed(1)}% · RAM{' '}
                  {(inspectedPeer.live?.metric?.ram_pct ?? 0).toFixed(1)}% ·{' '}
                  {inspectedPeer.live?.metric?.tcp_estab ?? 0} TCP
                </div>
              </div>
            </div>
            <button
              type="button"
              onClick={() => onOpenCompute(inspectedPeer.id)}
              className="px-3 py-1.5 rounded-lg text-[11px] font-mono bg-cyan-500/15 border border-cyan-400/35 text-cyan-300 hover:bg-cyan-500/25 inline-flex items-center justify-center gap-1 cursor-pointer shrink-0"
            >
              <Cpu className="h-3.5 w-3.5" /> {L('Inspect Compute', 'Detail Komputasi')} <ArrowRight className="h-3 w-3" />
            </button>
          </>
        )}

        {selected.kind === 'edge' && (
          <div className="flex items-center gap-3 min-w-0">
            <div className="h-8 w-8 rounded-lg bg-sky-500/15 border border-sky-400/30 flex items-center justify-center text-sky-400 shrink-0">
              <Cloud className="h-4 w-4" />
            </div>
            <div className="min-w-0 font-mono">
              <div className="font-bold text-[var(--text-primary)]">
                {selected.target === 'cf'
                  ? 'Cloudflare Global Anycast (1.1.1.1:443)'
                  : `OCI Regional API (${(interconnect?.oci_api_region || hubNode?.region || 'OCI').toUpperCase()})`}
              </div>
              <div className="text-[11px] text-[var(--text-secondary)] mt-0.5">
                {L('Synthetic TCP :443 reachability check every 30s from Hub', 'Uji konektivitas TCP :443 otomatis tiap 30 detik dari Hub')} ·{' '}
                <strong className="text-sky-300">
                  {selected.target === 'cf'
                    ? interconnect?.cloudflare_ms
                      ? `${interconnect.cloudflare_ms.toFixed(1)} ms`
                      : '—'
                    : interconnect?.oci_api_ms
                    ? `${interconnect.oci_api_ms.toFixed(1)} ms`
                    : '—'}
                </strong>
              </div>
            </div>
          </div>
        )}

        {selected.kind === 'probes' && (
          <>
            <div className="flex items-center gap-3 min-w-0">
              <div className="h-8 w-8 rounded-lg bg-cyan-500/15 border border-cyan-400/30 flex items-center justify-center text-cyan-400 shrink-0">
                <Globe className="h-4 w-4" />
              </div>
              <div className="min-w-0 font-mono">
                <div className="font-bold text-[var(--text-primary)] flex items-center gap-1.5">
                  <ShieldCheck className="h-3.5 w-3.5 text-sky-400" />
                  {probesHealthy}/{probes.length} {L('HTTPS Endpoints Healthy', 'Endpoint HTTPS Normal')}
                </div>
                <div className="text-[11px] text-[var(--text-secondary)] mt-0.5">
                  {L('Average TTFB:', 'Rata-rata TTFB:')} <strong className="text-cyan-400">{avgTTFB} ms</strong> ·{' '}
                  {L('Probed every 60s with TLS expiry check', 'Dicek tiap 60 dtk lengkap masa berlaku TLS')}
                </div>
              </div>
            </div>
            {onNavigate && (
              <button
                type="button"
                onClick={() => onNavigate('endpoints')}
                className="px-3 py-1.5 rounded-lg text-[11px] font-mono bg-sky-500/15 border border-sky-400/35 text-sky-300 hover:bg-sky-500/25 inline-flex items-center justify-center gap-1 cursor-pointer shrink-0"
              >
                {L('Open Endpoints & SSL', 'Buka Endpoint & SSL')} <ArrowRight className="h-3 w-3" />
              </button>
            )}
          </>
        )}
      </div>
    </div>
  )
}
