import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Cloud, Network, Radio, Server } from 'lucide-react'
import type { InterconnectSnapshot, OverviewNode } from '../types'
import { fmtBitrate } from '../lib/format'
import { shortCity, useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'

interface NetworkTopologyMapProps {
  nodes: OverviewNode[]
  interconnect?: InterconnectSnapshot
  onSelectNode: (nodeId: string) => void
  onSelectPeer: (peerId: string) => void
  onAddNode?: () => void
}

type SelectedItem =
  | { kind: 'hub' }
  | { kind: 'peer'; nodeId: string }
  | { kind: 'edge'; target: 'cf' | 'oci' }

function isPublicBind(addr: string): boolean {
  const a = (addr || '').trim()
  return a === '0.0.0.0' || a === '*' || a === '::' || a === '[::]'
}

function hCurve(x1: number, y1: number, x2: number, y2: number): string {
  const dx = Math.abs(x2 - x1) * 0.48
  const c1x = x2 >= x1 ? x1 + dx : x1 - dx
  const c2x = x2 >= x1 ? x2 - dx : x2 + dx
  return `M ${x1} ${y1} C ${c1x} ${y1}, ${c2x} ${y2}, ${x2} ${y2}`
}

function hCurvePoint(x1: number, y1: number, x2: number, y2: number, t: number): { x: number; y: number } {
  const dx = Math.abs(x2 - x1) * 0.48
  const c1x = x2 >= x1 ? x1 + dx : x1 - dx
  const c2x = x2 >= x1 ? x2 - dx : x2 + dx
  const u = 1 - t
  const x = u * u * u * x1 + 3 * u * u * t * c1x + 3 * u * t * t * c2x + t * t * t * x2
  const y = u * u * u * y1 + 3 * u * u * t * y1 + 3 * u * t * t * y2 + t * t * t * y2
  return { x, y }
}

function vCurve(x1: number, y1: number, x2: number, y2: number): string {
  const dy = Math.abs(y2 - y1) * 0.55
  return `M ${x1} ${y1} C ${x1} ${y1 + dy}, ${x2} ${y2 - dy}, ${x2} ${y2}`
}

function trunkBranchPath(trunkX: number, startY: number, targetX: number, targetY: number): string {
  const r = 14
  const bendY = Math.max(startY, targetY - r)
  return `M ${trunkX} ${startY} L ${trunkX} ${bendY} Q ${trunkX} ${targetY}, ${trunkX + r} ${targetY} L ${targetX} ${targetY}`
}

function countNodePorts(n?: OverviewNode): { total: number; pub: number } {
  const list = n?.live?.security?.listening_ports ?? []
  let pub = 0
  for (const p of list) {
    if (isPublicBind(p.address)) pub++
  }
  return { total: list.length, pub }
}

function useMediaQuery(query: string, fallback = false): boolean {
  const [matches, setMatches] = useState<boolean>(() =>
    typeof window !== 'undefined' && window.matchMedia ? window.matchMedia(query).matches : fallback
  )
  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return
    const mq = window.matchMedia(query)
    const onChange = () => setMatches(mq.matches)
    onChange()
    mq.addEventListener?.('change', onChange)
    return () => mq.removeEventListener?.('change', onChange)
  }, [query])
  return matches
}

export const NetworkTopologyMap: React.FC<NetworkTopologyMapProps> = React.memo(({
  nodes,
  interconnect,
  onSelectNode,
  onSelectPeer,
  onAddNode,
}) => {
  const { lang, L } = useI18n()
  const { maskIP } = usePrivacy()
  const isDesktop = useMediaQuery('(min-width: 640px)', true)
  const stageRef = useRef<HTMLDivElement | null>(null)
  const [inView, setInView] = useState(true)
  const [pageVisible, setPageVisible] = useState(() =>
    typeof document !== 'undefined' ? !document.hidden : true
  )

  useEffect(() => {
    const onVis = () => setPageVisible(!document.hidden)
    document.addEventListener('visibilitychange', onVis)
    return () => document.removeEventListener('visibilitychange', onVis)
  }, [])

  useEffect(() => {
    const el = stageRef.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const obs = new IntersectionObserver(
      (entries) => {
        setInView(Boolean(entries[0]?.isIntersecting))
      },
      { rootMargin: '60px' }
    )
    obs.observe(el)
    return () => obs.disconnect()
  }, [])

  const flowRunning = inView && pageVisible

  const hubNode = nodes.find((n) => n.id === interconnect?.hub_node_id) || nodes[0]
  const peers = interconnect?.peers ?? []
  const [selected, setSelected] = useState<SelectedItem>({ kind: 'hub' })

  // Pure instance-focused peer list (no synthetic HTTPS endpoints clutter)
  const targets = useMemo(
    () =>
      peers.map((p) => {
        const pn = nodes.find((n) => n.id === p.node_id)
        const wsUp = Boolean(pn?.live?.connected)
        const ok = p.reachable || wsUp
        const city = shortCity(p.region || pn?.region, lang) || p.region || 'OCI'
        const bitrate = pn?.live?.metric
          ? fmtBitrate(pn.live.metric.net_rx_bps + pn.live.metric.net_tx_bps)
          : '—'
        return {
          id: p.node_id,
          label: p.node_id,
          city,
          rx: pn?.live?.metric ? fmtBitrate(pn.live.metric.net_rx_bps) : '—',
          tx: pn?.live?.metric ? fmtBitrate(pn.live.metric.net_tx_bps) : '—',
          tcp: pn?.live?.metric?.tcp_estab ?? 0,
          ports: countNodePorts(pn),
          sub: `${city} · ${bitrate}`,
          shortSub: `${city} · ${bitrate}`,
          rttText: p.reachable ? `${p.rtt_ms.toFixed(1)} ms` : wsUp ? 'WSS' : 'Offline',
          mode: p.probe_mode === 'wss' ? 'WSS' : p.reachable ? 'TCP' : 'OFF',
          online: ok,
          node: pn,
        }
      }),
    [peers, nodes, lang]
  )

  const upstream = [
    {
      id: 'cf' as const,
      title: 'Cloudflare Edge',
      shortTitle: 'Cloudflare',
      sub: '1.1.1.1 · Anycast',
      rtt: interconnect?.cloudflare_ms ? `${interconnect.cloudflare_ms.toFixed(1)} ms` : '—',
      ok: Boolean(interconnect?.cloudflare_ms && interconnect.cloudflare_ms > 0),
    },
    {
      id: 'oci' as const,
      title: 'OCI Regional API',
      shortTitle: 'OCI API',
      sub: (interconnect?.oci_api_region || hubNode?.region || 'oci').toUpperCase(),
      rtt: interconnect?.oci_api_ms ? `${interconnect.oci_api_ms.toFixed(1)} ms` : '—',
      ok: Boolean(interconnect?.oci_api_ms && interconnect.oci_api_ms > 0),
    },
  ]

  const hubOnline = hubNode?.status === 'online'
  const hubRX = hubNode?.live?.metric ? fmtBitrate(hubNode.live.metric.net_rx_bps) : '—'
  const hubTX = hubNode?.live?.metric ? fmtBitrate(hubNode.live.metric.net_tx_bps) : '—'
  const hubTCP = hubNode?.live?.metric?.tcp_estab ?? 0
  const hubPorts = countNodePorts(hubNode)
  const hubCity = shortCity(hubNode?.region || interconnect?.hub_region, lang) || hubNode?.region || 'OCI'

  const inspectedPeer =
    selected.kind === 'peer' ? nodes.find((n) => n.id === selected.nodeId) : undefined
  const inspectedPeerMeta =
    selected.kind === 'peer' ? peers.find((p) => p.node_id === selected.nodeId) : undefined
  const peerPorts = countNodePorts(inspectedPeer)

  const handleSelectHub = () => {
    setSelected({ kind: 'hub' })
    if (hubNode) onSelectNode(hubNode.id)
  }

  const handleSelectPeer = (peerId: string) => {
    setSelected({ kind: 'peer', nodeId: peerId })
    onSelectPeer(peerId)
    onSelectNode(peerId)
  }

  // Desktop SVG geometry (horizontal 3-column graph; dedicated symmetric dual-hero for 2-instance fleets)
  const DW = 960
  const isDualHero = targets.length === 1
  const dCompact = targets.length >= 4
  const dRowStep = targets.length > 6 ? 72 : 84
  const dCardH = isDualHero ? 108 : targets.length > 6 ? 54 : 62
  const dRightHalfW = isDualHero ? 114 : 104
  const DH = isDualHero ? 304 : Math.max(304, 92 + Math.max(2, targets.length) * dRowStep)
  const dHubX = isDualHero ? 434 : 436
  const dHubY = DH / 2
  const dLeftX = 118
  const dRightX = isDualHero ? 830 : 836
  const dLeftSpread = Math.min(110, DH * 0.22)
  const dLeftY = [dHubY - dLeftSpread, dHubY + dLeftSpread]
  const dRightY = targets.map((_, idx) => {
    if (targets.length === 1) return dHubY
    const pad = dCompact ? 52 : 64
    return pad + ((DH - pad * 2) * idx) / (targets.length - 1)
  })

  // Mobile SVG geometry:
  // - 1 peer (2-instance fleet): symmetric Dual-Region Hero Backbone (matching 264x98 cards)
  // - 2 peers (3-instance fleet): symmetric Y-branching vertical graph
  // - 3+ peers (4-10+ server fleet): clean Left-Trunk Tree Bus (zero crossing wires)
  const MW = 360
  const mTopY = 46
  const mHubY = 198
  const mHubHalfH = 49
  const mUseTreeBus = targets.length >= 3
  const mBotY = isDualHero ? 386 : 362
  const mTreeStartY = 284
  const mTreeStep = 66
  const MH = mUseTreeBus
    ? mTreeStartY + targets.length * mTreeStep + 22
    : isDualHero
    ? mBotY + 75
    : mBotY + 56
  const mLeftUpX = 92
  const mRightUpX = 268
  const mTrunkX = 28

  return (
    <div className="space-y-3">
      {/* Static GPU-cached radar backdrop — ZERO SVG SMIL animations / patterns / blur filters */}
      <div className="rounded-xl topo-stage border border-white/10 overflow-hidden relative">
        <div className="px-3.5 py-2 border-b border-white/10 flex flex-wrap items-center justify-between gap-2 text-[10.5px] font-mono text-[#94a3b8]">
          <span className="inline-flex items-center gap-1.5 text-[#7dd3fc]">
            <Radio className="h-3 w-3 shrink-0" />
            <span>
              {L('LIVE NETWORK TOPOLOGY', 'TOPOLOGI JARINGAN LANGSUNG')}
              {nodes.length > 1 ? ` · ${nodes.length} ${L('INSTANCES', 'SERVER')}` : ''}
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

        {/* 2-Layer Split: z-0 isolated wires + CSS flow dashes | z-10 100% static cards, pills & text */}
        <div ref={stageRef} className={`relative ${flowRunning ? '' : 'topo-flow-paused'}`}>
        {!isDesktop ? (
          <>
          {/* Layer 1 (z-0): Isolated Wires + Lightweight CSS Flow Pulses (ZERO text/cards/SMIL) */}
          <svg
            viewBox={`0 0 ${MW} ${MH}`}
            aria-hidden="true"
            className="topo-flow-layer pointer-events-none absolute inset-0 w-full h-full block z-0"
          >
            <defs>
              <linearGradient id="m-wire-ok" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="0" y2={MH}>
                <stop offset="0%" stopColor="#94a3b8" stopOpacity="0.45" />
                <stop offset="50%" stopColor="#38bdf8" stopOpacity="0.72" />
                <stop offset="100%" stopColor="#22d3ee" stopOpacity="0.65" />
              </linearGradient>
            </defs>

            {upstream.map((up, idx) => {
              const ux = idx === 0 ? mLeftUpX : mRightUpX
              const hx = idx === 0 ? 142 : 218
              const d = vCurve(ux, mTopY + 26, hx, mHubY - mHubHalfH)
              const active = selected.kind === 'edge' && selected.target === up.id
              return (
                <g key={`m-w-u-${up.id}`}>
                  <path
                    d={d}
                    fill="none"
                    stroke={active ? '#38bdf8' : 'url(#m-wire-ok)'}
                    strokeWidth={active ? 2.2 : 1.6}
                    strokeDasharray={up.ok ? undefined : '4 4'}
                    opacity={active ? 0.95 : 0.72}
                  />
                  {up.ok && (
                    <path
                      d={d}
                      fill="none"
                      stroke="#bae6fd"
                      strokeWidth="2.1"
                      strokeLinecap="round"
                      strokeDasharray="8 40"
                      className="topo-flow-path"
                      style={{ animationDuration: `${2.2 + idx * 0.35}s`, animationDelay: `${idx * -0.7}s` }}
                    />
                  )}
                </g>
              )
            })}

            {!mUseTreeBus &&
              targets.map((rt, idx) => {
                const x = isDualHero ? 180 : idx === 0 ? 92 : 268
                const hx = isDualHero ? 180 : idx === 0 ? 142 : 218
                const targetTopY = isDualHero ? mBotY - mHubHalfH : mBotY - 31
                const d = vCurve(hx, mHubY + mHubHalfH, x, targetTopY)
                const isSel = selected.kind === 'peer' && selected.nodeId === rt.id
                const stroke = !rt.online ? '#f43f5e' : isSel ? '#38bdf8' : 'url(#m-wire-ok)'
                return (
                  <g key={`m-w-y-${rt.id}`}>
                    {isDualHero && rt.online && (
                      <path d={d} fill="none" stroke="#38bdf8" strokeWidth="7" opacity="0.12" />
                    )}
                    <path
                      d={d}
                      fill="none"
                      stroke={stroke}
                      strokeWidth={isDualHero ? 2.2 : isSel ? 2.4 : 1.7}
                      strokeDasharray={rt.online ? undefined : '5 4'}
                      opacity={isSel || isDualHero ? 0.85 : 0.72}
                    />
                    {rt.online && (
                      <path
                        d={d}
                        fill="none"
                        stroke="#7dd3fc"
                        strokeWidth={isDualHero ? 2.6 : 2.1}
                        strokeLinecap="round"
                        strokeDasharray={isDualHero ? '12 36' : '8 40'}
                        className="topo-flow-path"
                        style={{ animationDuration: `${isDualHero ? 1.7 : 2 + idx * 0.3}s`, animationDelay: `${idx * -0.5}s` }}
                      />
                    )}
                  </g>
                )
              })}

            {mUseTreeBus && (
              <g>
                <path
                  d={`M 92 ${mHubY + mHubHalfH} C 92 ${mHubY + mHubHalfH + 16}, ${mTrunkX} ${mHubY + mHubHalfH + 6}, ${mTrunkX} ${mTreeStartY + 12}`}
                  fill="none"
                  stroke="#38bdf8"
                  strokeWidth="1.9"
                  opacity="0.68"
                />
                <path
                  d={`M 92 ${mHubY + mHubHalfH} C 92 ${mHubY + mHubHalfH + 16}, ${mTrunkX} ${mHubY + mHubHalfH + 6}, ${mTrunkX} ${mTreeStartY + 12}`}
                  fill="none"
                  stroke="#bae6fd"
                  strokeWidth="2.2"
                  strokeLinecap="round"
                  strokeDasharray="10 38"
                  className="topo-flow-path"
                  style={{ animationDuration: '1.8s' }}
                />
                {targets.map((rt, idx) => {
                  const cy = mTreeStartY + idx * mTreeStep + 27
                  const startY = idx === 0 ? mTreeStartY + 10 : mTreeStartY + (idx - 1) * mTreeStep + 27
                  const d = trunkBranchPath(mTrunkX, startY, 54, cy)
                  const isSel = selected.kind === 'peer' && selected.nodeId === rt.id
                  const stroke = !rt.online ? '#f43f5e' : isSel ? '#38bdf8' : '#22d3ee'
                  return (
                    <g key={`m-bus-w-${rt.id}`}>
                      <path
                        d={d}
                        fill="none"
                        stroke={stroke}
                        strokeWidth={isSel ? 2.2 : 1.6}
                        strokeDasharray={rt.online ? undefined : '4 4'}
                        opacity={isSel ? 0.9 : 0.62}
                      />
                      {rt.online && (
                        <path
                          d={d}
                          fill="none"
                          stroke="#a5f3fc"
                          strokeWidth="2.1"
                          strokeLinecap="round"
                          strokeDasharray="8 40"
                          className="topo-flow-path"
                          style={{ animationDuration: '1.9s', animationDelay: `${idx * -0.35}s` }}
                        />
                      )}
                    </g>
                  )
                })}
              </g>
            )}

            {targets.length === 0 && (
              <path
                d={vCurve(180, mHubY + mHubHalfH, 180, mBotY - 30)}
                fill="none"
                stroke="rgba(148,163,184,0.32)"
                strokeWidth="1.5"
                strokeDasharray="5 5"
              />
            )}
          </svg>

          {/* Layer 2 (z-10): 100% STATIC Cards, Pills, Anchor Dots & Text (NEVER repainted by flow animation) */}
          <svg
            viewBox={`0 0 ${MW} ${MH}`}
            className="relative z-10 w-full h-auto block select-none"
            role="img"
            aria-label={L('Live OCI Network Topology Map', 'Peta Topologi Jaringan OCI Langsung')}
          >
            {/* Upstream Anchor Dots + RTT Pills */}
            {upstream.map((up, idx) => {
              const ux = idx === 0 ? mLeftUpX : mRightUpX
              const hx = idx === 0 ? 142 : 218
              const pillX = (ux + hx) / 2
              const pillY = (mTopY + 26 + mHubY - mHubHalfH) / 2
              return (
                <g key={`m-edge-u-${up.id}`}>
                  <circle cx={ux} cy={mTopY + 26} r="2.4" fill={up.ok ? '#38bdf8' : '#f59e0b'} />
                  <circle cx={hx} cy={mHubY - mHubHalfH} r="2.4" fill="#38bdf8" />
                  <g transform={`translate(${pillX}, ${pillY})`}>
                    <rect x="-28" y="-10" width="56" height="20" rx="10" fill="#09101d" stroke="rgba(56,189,248,0.42)" strokeWidth="1" />
                    <text x="0" y="3.5" textAnchor="middle" fill="#7dd3fc" fontSize="9.5" fontFamily="JetBrains Mono, monospace" fontWeight="600">
                      {up.rtt}
                    </text>
                  </g>
                </g>
              )
            })}

            {/* Mobile Mode A Anchor Dots + RTT Pills */}
            {!mUseTreeBus &&
              targets.map((rt, idx) => {
                const x = isDualHero ? 180 : idx === 0 ? 92 : 268
                const hx = isDualHero ? 180 : idx === 0 ? 142 : 218
                const targetTopY = isDualHero ? mBotY - mHubHalfH : mBotY - 31
                const pillX = (hx + x) / 2
                const pillY = (mHubY + mHubHalfH + targetTopY) / 2
                const pillLabel = isDualHero && rt.online ? `⇄ ${rt.rttText} · ${rt.mode}` : rt.rttText
                const pillW = isDualHero ? 116 : 62
                return (
                  <g key={`m-edge-y-${rt.id}`}>
                    <circle cx={hx} cy={mHubY + mHubHalfH} r={isDualHero ? 3 : 2.5} fill={rt.online ? '#38bdf8' : '#f43f5e'} />
                    <circle cx={x} cy={targetTopY} r={isDualHero ? 3 : 2.5} fill={rt.online ? '#22d3ee' : '#f43f5e'} />
                    <g transform={`translate(${pillX}, ${pillY})`}>
                      <rect
                        x={-pillW / 2}
                        y="-11"
                        width={pillW}
                        height="22"
                        rx="11"
                        fill="#09101d"
                        stroke={rt.online ? 'rgba(56,189,248,0.52)' : 'rgba(244,63,94,0.5)'}
                        strokeWidth="1.1"
                      />
                      <text
                        x="0"
                        y="3.5"
                        textAnchor="middle"
                        fill={rt.online ? '#7dd3fc' : '#fda4af'}
                        fontSize="9.5"
                        fontFamily="JetBrains Mono, monospace"
                        fontWeight="600"
                      >
                        {pillLabel}
                      </text>
                    </g>
                  </g>
                )
              })}

            {/* Mobile Mode B Junction Anchor Dots */}
            {mUseTreeBus && (
              <g>
                <circle cx="92" cy={mHubY + mHubHalfH} r="2.5" fill="#38bdf8" />
                {targets.map((rt, idx) => {
                  const cy = mTreeStartY + idx * mTreeStep + 27
                  const startY = idx === 0 ? mTreeStartY + 10 : mTreeStartY + (idx - 1) * mTreeStep + 27
                  return (
                    <g key={`m-bus-d-${rt.id}`}>
                      <circle cx={mTrunkX} cy={startY} r="2.2" fill="#38bdf8" opacity="0.7" />
                      <circle cx="54" cy={cy} r="2.4" fill={rt.online ? '#22d3ee' : '#f43f5e'} />
                    </g>
                  )
                })}
              </g>
            )}

            {/* Empty single-node target placeholder on Mobile */}
            {targets.length === 0 && (
              <g
                transform={`translate(180, ${mBotY})`}
                onClick={() => onAddNode?.()}
                className={onAddNode ? 'cursor-pointer' : undefined}
              >
                <rect x="-118" y="-28" width="236" height="56" rx="13" fill="#0b101b" stroke="rgba(148,163,184,0.28)" strokeDasharray="4 4" strokeWidth="1.2" />
                <text x="0" y="-3" textAnchor="middle" fill="#cbd5e1" fontSize="11" fontWeight="600" fontFamily="Inter, system-ui, sans-serif">
                  {L('+ Add Peer Server', '+ Tambah Server Lain')}
                </text>
                <text x="0" y="14" textAnchor="middle" fill="#78869b" fontSize="9.5" fontFamily="JetBrains Mono, monospace">
                  {L('Single-instance direct mode', 'Mode satu server aktif')}
                </text>
              </g>
            )}

            {/* Mobile Upstream Nodes */}
            {upstream.map((up, idx) => {
              const ux = idx === 0 ? mLeftUpX : mRightUpX
              const active = selected.kind === 'edge' && selected.target === up.id
              return (
                <g
                  key={`m-up-${up.id}`}
                  transform={`translate(${ux}, ${mTopY})`}
                  onClick={() => setSelected({ kind: 'edge', target: up.id })}
                  role="button"
                  tabIndex={0}
                  className="cursor-pointer focus:outline-none"
                >
                  <rect
                    x="-76"
                    y="-26"
                    width="152"
                    height="52"
                    rx="13"
                    fill="#0b101b"
                    stroke={active ? '#38bdf8' : 'rgba(226,232,240,0.14)'}
                    strokeWidth={active ? 2 : 1.1}
                  />
                  <circle cx="-59" cy="-7" r="3.8" fill={up.ok ? '#38bdf8' : '#f59e0b'} />
                  <text x="-49" y="-3" fill="#f8fafc" fontSize="11.5" fontWeight="700" fontFamily="Inter, system-ui, sans-serif">
                    {up.shortTitle}
                  </text>
                  <text x="-63" y="14" fill="#78869b" fontSize="9.5" fontFamily="JetBrains Mono, monospace">
                    {up.sub}
                  </text>
                </g>
              )
            })}

            {/* Mobile Focal Hub Node (100% Pure Network Telemetry) */}
            <g
              transform={`translate(180, ${mHubY})`}
              onClick={handleSelectHub}
              role="button"
              tabIndex={0}
              className="cursor-pointer focus:outline-none"
            >
              <rect
                x="-132"
                y={-mHubHalfH}
                width="264"
                height={mHubHalfH * 2}
                rx="16"
                fill="#0d1424"
                stroke={selected.kind === 'hub' ? '#38bdf8' : 'rgba(56,189,248,0.45)'}
                strokeWidth={selected.kind === 'hub' ? 2.2 : 1.4}
              />
              <rect x="-116" y="-37" width="48" height="15" rx="7.5" fill="rgba(56,189,248,0.18)" />
              <text x="-92" y="-26.5" textAnchor="middle" fill="#7dd3fc" fontSize="9" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                {L('HUB', 'PUSAT')}
              </text>
              <text x="-60" y="-26.5" fill="#94a3b8" fontSize="9.5" fontFamily="JetBrains Mono, monospace">
                {hubCity}
              </text>
              <circle cx="112" cy="-29" r="4.5" fill={hubOnline ? '#38bdf8' : '#f43f5e'} />
              <text x="-116" y="-1" fill="#f8fafc" fontSize="14.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                {(hubNode?.id || 'hub').slice(0, 22)}
              </text>
              <text x="-116" y="19" fill="#7dd3fc" fontSize="10" fontFamily="JetBrains Mono, monospace">
                ↓ {hubRX} · ↑ {hubTX}
              </text>
              <text x="-116" y="36" fill="#94a3b8" fontSize="9.5" fontFamily="JetBrains Mono, monospace">
                {hubTCP} TCP · {hubPorts.total} {L('ports', 'port')} ({hubPorts.pub} {L('pub', 'publik')})
              </text>
            </g>

            {/* Mobile Mode A Peer Cards (1 peer: symmetric 264x98 Hero Card | 2 peers: 152x62 twin cards) */}
            {!mUseTreeBus &&
              targets.map((rt, idx) => {
                const isSel = selected.kind === 'peer' && selected.nodeId === rt.id
                const dotColor = rt.online ? '#22d3ee' : '#f43f5e'
                if (isDualHero) {
                  return (
                    <g
                      key={`m-dn-hero-${rt.id}`}
                      transform={`translate(180, ${mBotY})`}
                      onClick={() => handleSelectPeer(rt.id)}
                      role="button"
                      tabIndex={0}
                      className="cursor-pointer focus:outline-none"
                    >
                      <rect
                        x="-132"
                        y={-mHubHalfH}
                        width="264"
                        height={mHubHalfH * 2}
                        rx="16"
                        fill="#0c1322"
                        stroke={isSel ? '#38bdf8' : rt.online ? 'rgba(34,211,238,0.42)' : 'rgba(244,63,94,0.5)'}
                        strokeWidth={isSel ? 2.2 : 1.4}
                      />
                      <rect x="-116" y="-37" width="48" height="15" rx="7.5" fill="rgba(34,211,238,0.16)" />
                      <text x="-92" y="-26.5" textAnchor="middle" fill="#67e8f9" fontSize="9" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                        {L('PEER', 'AGEN')}
                      </text>
                      <text x="-60" y="-26.5" fill="#94a3b8" fontSize="9.5" fontFamily="JetBrains Mono, monospace">
                        {rt.city}
                      </text>
                      <circle cx="112" cy="-29" r="4.5" fill={dotColor} />
                      <text x="-116" y="-1" fill="#f8fafc" fontSize="14.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                        {rt.label.slice(0, 22)}
                      </text>
                      <text x="-116" y="19" fill="#67e8f9" fontSize="10" fontFamily="JetBrains Mono, monospace">
                        ↓ {rt.rx} · ↑ {rt.tx}
                      </text>
                      <text x="-116" y="36" fill="#94a3b8" fontSize="9.5" fontFamily="JetBrains Mono, monospace">
                        {rt.tcp} TCP · {rt.ports.total} {L('ports', 'port')} ({rt.ports.pub} {L('pub', 'publik')})
                      </text>
                    </g>
                  )
                }
                const x = idx === 0 ? 92 : 268
                return (
                  <g
                    key={`m-dn-y-${rt.id}`}
                    transform={`translate(${x}, ${mBotY})`}
                    onClick={() => handleSelectPeer(rt.id)}
                    role="button"
                    tabIndex={0}
                    className="cursor-pointer focus:outline-none"
                  >
                    <rect
                      x="-76"
                      y="-31"
                      width="152"
                      height="62"
                      rx="13"
                      fill="#0b101b"
                      stroke={isSel ? '#38bdf8' : rt.online ? 'rgba(226,232,240,0.15)' : 'rgba(244,63,94,0.45)'}
                      strokeWidth={isSel ? 2 : 1.1}
                    />
                    <circle cx="-62" cy="-10" r="3.6" fill={rt.online ? '#38bdf8' : '#f43f5e'} />
                    <text x="-52" y="-6.5" fill="#f8fafc" fontSize="10.8" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                      {rt.label.length > 16 ? rt.label.slice(0, 15) + '…' : rt.label}
                    </text>
                    <text x="-64" y="14" fill="#94a3b8" fontSize="8.6" fontFamily="JetBrains Mono, monospace">
                      {rt.shortSub.length > 18 ? rt.shortSub.slice(0, 17) + '…' : rt.shortSub}
                    </text>
                    <rect x="40" y="4" width="26" height="14" rx="5" fill="rgba(56,189,248,0.14)" />
                    <text x="53" y="13.5" textAnchor="middle" fill="#7dd3fc" fontSize="8" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                      {rt.mode}
                    </text>
                  </g>
                )
              })}

            {/* Mobile Mode B Peer Rows (3+ peer instances): Full-Width Tree Bus Cards with inline RTT */}
            {mUseTreeBus &&
              targets.map((rt, idx) => {
                const cy = mTreeStartY + idx * mTreeStep + 27
                const isSel = selected.kind === 'peer' && selected.nodeId === rt.id
                const dotColor = rt.online ? '#38bdf8' : '#f43f5e'
                return (
                  <g
                    key={`m-bus-n-${rt.id}`}
                    transform={`translate(54, ${cy - 27})`}
                    onClick={() => handleSelectPeer(rt.id)}
                    role="button"
                    tabIndex={0}
                    className="cursor-pointer focus:outline-none"
                  >
                    <rect
                      x="0"
                      y="0"
                      width="292"
                      height="54"
                      rx="13"
                      fill="#0b101b"
                      stroke={isSel ? '#38bdf8' : rt.online ? 'rgba(226,232,240,0.15)' : 'rgba(244,63,94,0.45)'}
                      strokeWidth={isSel ? 2 : 1.1}
                    />
                    <circle cx="15" cy="19" r="3.8" fill={dotColor} />
                    <text x="26" y="23" fill="#f8fafc" fontSize="11.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                      {rt.label.length > 20 ? rt.label.slice(0, 19) + '…' : rt.label}
                    </text>
                    <text x="14" y="41" fill="#94a3b8" fontSize="9.3" fontFamily="JetBrains Mono, monospace">
                      {rt.sub.length > 28 ? rt.sub.slice(0, 27) + '…' : rt.sub}
                    </text>
                    <rect
                      x="212"
                      y="15"
                      width="68"
                      height="24"
                      rx="12"
                      fill="#09101d"
                      stroke={rt.online ? 'rgba(34,211,238,0.45)' : 'rgba(244,63,94,0.5)'}
                      strokeWidth="1"
                    />
                    <text
                      x="246"
                      y="30.5"
                      textAnchor="middle"
                      fill={rt.online ? '#67e8f9' : '#fda4af'}
                      fontSize="9.5"
                      fontFamily="JetBrains Mono, monospace"
                      fontWeight="600"
                    >
                      {rt.rttText}
                    </text>
                  </g>
                )
              })}
          </svg>
          </>
        ) : (
          <>
          {/* Layer 1 (z-0): Desktop Isolated Wires + Lightweight CSS Flow Pulses (ZERO text/cards/SMIL) */}
          <svg
            viewBox={`0 0 ${DW} ${DH}`}
            aria-hidden="true"
            className="topo-flow-layer pointer-events-none absolute inset-0 w-full h-full block z-0"
          >
            <defs>
              <linearGradient id="d-wire-ok" gradientUnits="userSpaceOnUse" x1={dLeftX} y1="0" x2={dRightX} y2="0">
                <stop offset="0%" stopColor="#94a3b8" stopOpacity="0.45" />
                <stop offset="50%" stopColor="#38bdf8" stopOpacity="0.72" />
                <stop offset="100%" stopColor="#22d3ee" stopOpacity="0.65" />
              </linearGradient>
            </defs>

            {upstream.map((up, idx) => {
              const ly = dLeftY[idx]
              const d = hCurve(dLeftX + 98, ly, dHubX - 114, dHubY)
              const active = selected.kind === 'edge' && selected.target === up.id
              return (
                <g key={`d-w-l-${up.id}`}>
                  <path
                    d={d}
                    fill="none"
                    stroke={active ? '#38bdf8' : 'url(#d-wire-ok)'}
                    strokeWidth={active ? 2.4 : 1.7}
                    strokeDasharray={up.ok ? undefined : '5 5'}
                    opacity={active ? 0.95 : 0.72}
                  />
                  {up.ok && (
                    <path
                      d={d}
                      fill="none"
                      stroke="#bae6fd"
                      strokeWidth="2.2"
                      strokeLinecap="round"
                      strokeDasharray="8 40"
                      className="topo-flow-path"
                      style={{ animationDuration: `${2.2 + idx * 0.4}s`, animationDelay: `${idx * -0.8}s` }}
                    />
                  )}
                </g>
              )
            })}

            {targets.map((rt, idx) => {
              const ry = dRightY[idx]
              const targetLeftX = dRightX - dRightHalfW
              const d = hCurve(dHubX + 114, dHubY, targetLeftX, ry)
              const isSel = selected.kind === 'peer' && selected.nodeId === rt.id
              const stroke = !rt.online ? '#f43f5e' : isSel ? '#38bdf8' : 'url(#d-wire-ok)'
              return (
                <g key={`d-w-r-${rt.id}`}>
                  {isDualHero && rt.online && (
                    <path d={d} fill="none" stroke="#38bdf8" strokeWidth="8" opacity="0.12" />
                  )}
                  <path
                    d={d}
                    fill="none"
                    stroke={stroke}
                    strokeWidth={isDualHero ? 2.2 : isSel ? 2.5 : 1.8}
                    strokeDasharray={rt.online ? undefined : '6 5'}
                    opacity={isSel || isDualHero ? 0.85 : 0.72}
                  />
                  {rt.online && (
                    <path
                      d={d}
                      fill="none"
                      stroke="#7dd3fc"
                      strokeWidth={isDualHero ? 2.8 : 2.2}
                      strokeLinecap="round"
                      strokeDasharray={isDualHero ? '12 36' : '8 40'}
                      className="topo-flow-path"
                      style={{ animationDuration: `${isDualHero ? 1.7 : 2 + (idx % 4) * 0.25}s`, animationDelay: `${idx * -0.4}s` }}
                    />
                  )}
                </g>
              )
            })}

            {targets.length === 0 && (
              <path
                d={hCurve(dHubX + 114, dHubY, dRightX - 104, dHubY)}
                fill="none"
                stroke="rgba(148,163,184,0.32)"
                strokeWidth="1.5"
                strokeDasharray="6 6"
              />
            )}
          </svg>

          {/* Layer 2 (z-10): Desktop 100% STATIC Cards, Pills, Anchor Dots & Text */}
          <svg
            viewBox={`0 0 ${DW} ${DH}`}
            className="relative z-10 w-full h-auto block select-none"
            role="img"
            aria-label={L('Live OCI Network Topology Map', 'Peta Topologi Jaringan OCI Langsung')}
          >
            {/* Left Upstream Anchor Dots + RTT Pills */}
            {upstream.map((up, idx) => {
              const ly = dLeftY[idx]
              const midX = (dLeftX + 98 + dHubX - 114) / 2
              const midY = (ly + dHubY) / 2
              return (
                <g key={`d-edge-l-${up.id}`}>
                  <circle cx={dLeftX + 98} cy={ly} r="2.8" fill={up.ok ? '#38bdf8' : '#f59e0b'} />
                  <circle cx={dHubX - 114} cy={dHubY} r="2.8" fill="#38bdf8" />
                  <g transform={`translate(${midX}, ${midY})`}>
                    <rect x="-34" y="-11" width="68" height="22" rx="11" fill="#09101d" stroke="rgba(56,189,248,0.38)" strokeWidth="1" />
                    <text x="0" y="4" textAnchor="middle" fill="#7dd3fc" fontSize="10.5" fontFamily="JetBrains Mono, monospace" fontWeight="600">
                      {up.rtt}
                    </text>
                  </g>
                </g>
              )
            })}

            {/* Right Peer Anchor Dots + RTT Pills */}
            {targets.map((rt, idx) => {
              const ry = dRightY[idx]
              const targetLeftX = dRightX - dRightHalfW
              const pt = hCurvePoint(dHubX + 114, dHubY, targetLeftX, ry, dCompact ? 0.56 : 0.5)
              const pillLabel = isDualHero && rt.online ? `⇄ ${rt.rttText} · ${rt.mode}` : rt.rttText
              const pillW = isDualHero ? 120 : 72
              return (
                <g key={`d-edge-r-${rt.id}`}>
                  <circle cx={dHubX + 114} cy={dHubY} r={isDualHero ? 3.2 : 2.8} fill="#38bdf8" />
                  <circle cx={targetLeftX} cy={ry} r={isDualHero ? 3.2 : 2.8} fill={rt.online ? '#22d3ee' : '#f43f5e'} />
                  <g transform={`translate(${pt.x}, ${pt.y})`}>
                    <rect
                      x={-pillW / 2}
                      y="-11.5"
                      width={pillW}
                      height="23"
                      rx="11.5"
                      fill="#09101d"
                      stroke={rt.online ? 'rgba(56,189,248,0.52)' : 'rgba(244,63,94,0.5)'}
                      strokeWidth="1.1"
                    />
                    <text
                      x="0"
                      y="3.5"
                      textAnchor="middle"
                      fill={rt.online ? '#7dd3fc' : '#fda4af'}
                      fontSize="10"
                      fontFamily="JetBrains Mono, monospace"
                      fontWeight="600"
                    >
                      {pillLabel}
                    </text>
                  </g>
                </g>
              )
            })}

            {/* Empty Right Target Placeholder */}
            {targets.length === 0 && (
              <g
                transform={`translate(${dRightX}, ${dHubY})`}
                onClick={() => onAddNode?.()}
                className={onAddNode ? 'cursor-pointer' : undefined}
              >
                <rect x="-104" y="-32" width="208" height="64" rx="14" fill="#0b101b" stroke="rgba(148,163,184,0.28)" strokeDasharray="5 4" strokeWidth="1.2" />
                <text x="0" y="-4" textAnchor="middle" fill="#cbd5e1" fontSize="11.5" fontWeight="600" fontFamily="Inter, system-ui, sans-serif">
                  {L('+ Add Peer Server', '+ Tambah Server Lain')}
                </text>
                <text x="0" y="14" textAnchor="middle" fill="#78869b" fontSize="10" fontFamily="JetBrains Mono, monospace">
                  {L('Single-instance mode active', 'Mode satu server aktif')}
                </text>
              </g>
            )}

            {/* Desktop Left Upstream Nodes */}
            {upstream.map((up, idx) => {
              const active = selected.kind === 'edge' && selected.target === up.id
              return (
                <g
                  key={up.id}
                  transform={`translate(${dLeftX}, ${dLeftY[idx]})`}
                  onClick={() => setSelected({ kind: 'edge', target: up.id })}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') setSelected({ kind: 'edge', target: up.id })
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
                  <circle cx="-78" cy="-8" r="4.5" fill={up.ok ? '#38bdf8' : '#f59e0b'} />
                  <text x="-66" y="-4" fill="#f8fafc" fontSize="12.5" fontWeight="700" fontFamily="Inter, system-ui, sans-serif">
                    {up.title}
                  </text>
                  <text x="-82" y="15" fill="#78869b" fontSize="10.5" fontFamily="JetBrains Mono, monospace">
                    {up.sub}
                  </text>
                </g>
              )
            })}

            {/* Desktop Center Focal Hub Node (100% Pure Network Telemetry) */}
            <g
              transform={`translate(${dHubX}, ${dHubY})`}
              onClick={handleSelectHub}
              role="button"
              tabIndex={0}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') handleSelectHub()
              }}
              className="cursor-pointer focus:outline-none"
            >
              <rect
                x="-114"
                y="-54"
                width="228"
                height="108"
                rx="18"
                fill="#0d1424"
                stroke={selected.kind === 'hub' ? '#38bdf8' : 'rgba(56,189,248,0.45)'}
                strokeWidth={selected.kind === 'hub' ? 2.4 : 1.5}
              />
              <rect x="-98" y="-42" width="54" height="16" rx="8" fill="rgba(56,189,248,0.16)" />
              <text x="-71" y="-31" textAnchor="middle" fill="#7dd3fc" fontSize="9.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                {L('HUB', 'PUSAT')}
              </text>
              <text x="-36" y="-31" fill="#94a3b8" fontSize="10" fontFamily="JetBrains Mono, monospace">
                {hubCity}
              </text>
              <circle cx="94" cy="-34" r="5" fill={hubOnline ? '#38bdf8' : '#f43f5e'} />
              <text x="-98" y="-4" fill="#f8fafc" fontSize="15.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                {(hubNode?.id || 'hub').slice(0, 18)}
              </text>
              <text x="-98" y="17" fill="#7dd3fc" fontSize="10.5" fontFamily="JetBrains Mono, monospace">
                ↓ {hubRX} · ↑ {hubTX}
              </text>
              <text x="-98" y="36" fill="#94a3b8" fontSize="10" fontFamily="JetBrains Mono, monospace">
                {hubTCP} TCP · {hubPorts.total} {L('ports', 'port')} ({hubPorts.pub} {L('pub', 'publik')})
              </text>
            </g>

            {/* Desktop Right Peer Instance Nodes */}
            {targets.map((rt, idx) => {
              const ry = dRightY[idx]
              const halfH = dCardH / 2
              const isSel = selected.kind === 'peer' && selected.nodeId === rt.id
              const dotColor = rt.online ? '#22d3ee' : '#f43f5e'
              if (isDualHero) {
                return (
                  <g
                    key={rt.id}
                    transform={`translate(${dRightX}, ${ry})`}
                    onClick={() => handleSelectPeer(rt.id)}
                    role="button"
                    tabIndex={0}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') handleSelectPeer(rt.id)
                    }}
                    className="cursor-pointer focus:outline-none"
                  >
                    <rect
                      x="-114"
                      y="-54"
                      width="228"
                      height="108"
                      rx="18"
                      fill="#0c1322"
                      stroke={isSel ? '#38bdf8' : rt.online ? 'rgba(34,211,238,0.42)' : 'rgba(244,63,94,0.5)'}
                      strokeWidth={isSel ? 2.4 : 1.5}
                    />
                    <rect x="-98" y="-42" width="54" height="16" rx="8" fill="rgba(34,211,238,0.16)" />
                    <text x="-71" y="-31" textAnchor="middle" fill="#67e8f9" fontSize="9.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                      {L('PEER', 'AGEN')}
                    </text>
                    <text x="-36" y="-31" fill="#94a3b8" fontSize="10" fontFamily="JetBrains Mono, monospace">
                      {rt.city}
                    </text>
                    <circle cx="94" cy="-34" r="5" fill={dotColor} />
                    <text x="-98" y="-4" fill="#f8fafc" fontSize="15.5" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                      {rt.label.slice(0, 18)}
                    </text>
                    <text x="-98" y="17" fill="#67e8f9" fontSize="10.5" fontFamily="JetBrains Mono, monospace">
                      ↓ {rt.rx} · ↑ {rt.tx}
                    </text>
                    <text x="-98" y="36" fill="#94a3b8" fontSize="10" fontFamily="JetBrains Mono, monospace">
                      {rt.tcp} TCP · {rt.ports.total} {L('ports', 'port')} ({rt.ports.pub} {L('pub', 'publik')})
                    </text>
                  </g>
                )
              }
              return (
                <g
                  key={rt.id}
                  transform={`translate(${dRightX}, ${ry})`}
                  onClick={() => handleSelectPeer(rt.id)}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') handleSelectPeer(rt.id)
                  }}
                  className="cursor-pointer focus:outline-none"
                >
                  <rect
                    x="-104"
                    y={-halfH}
                    width="208"
                    height={dCardH}
                    rx="13"
                    fill="#0b101b"
                    stroke={isSel ? '#38bdf8' : rt.online ? 'rgba(226,232,240,0.15)' : 'rgba(244,63,94,0.45)'}
                    strokeWidth={isSel ? 2 : 1.2}
                  />
                  <circle cx="-84" cy={dCompact ? -8 : -10} r="4.2" fill={rt.online ? '#38bdf8' : '#f43f5e'} />
                  <text x="-72" y={dCompact ? -4 : -6} fill="#f8fafc" fontSize={dCompact ? '12' : '13'} fontWeight="700" fontFamily="JetBrains Mono, monospace">
                    {rt.label.slice(0, 17)}
                  </text>
                  <rect x="64" y={dCompact ? -17 : -20} width="30" height="15" rx="6" fill="rgba(56,189,248,0.12)" />
                  <text x="79" y={dCompact ? -6.5 : -9.5} textAnchor="middle" fill="#7dd3fc" fontSize="9" fontWeight="700" fontFamily="JetBrains Mono, monospace">
                    {rt.mode}
                  </text>
                  <text x="-88" y={dCompact ? 13 : 15} fill="#78869b" fontSize="10" fontFamily="JetBrains Mono, monospace">
                    {rt.sub.slice(0, 28)}
                  </text>
                </g>
              )
            })}
          </svg>
          </>
        )}
        </div>
      </div>

      {/* Pure-Network Live Instance Inspector Bar */}
      <div className="aurora-elevated rounded-xl px-4 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs">
        {selected.kind === 'hub' && hubNode && (
          <div className="flex items-center gap-3 min-w-0">
            <div className="h-8 w-8 rounded-lg bg-sky-500/15 border border-sky-400/30 flex items-center justify-center text-sky-400 shrink-0">
              <Network className="h-4 w-4" />
            </div>
            <div className="min-w-0 font-mono">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-bold text-[var(--text-primary)]">{hubNode.id}</span>
                <span className="text-[10.5px] text-sky-400">{hubNode.region || 'OCI'}</span>
                <span className="text-[10.5px] text-[var(--text-muted)]">{maskIP(hubNode.public_ip)}</span>
              </div>
              <div className="text-[11px] text-[var(--text-secondary)] mt-0.5">
                RX {hubRX} · TX {hubTX} · {hubTCP} TCP · {hubPorts.pub}/{hubPorts.total} {L('public ports', 'port publik')}
              </div>
            </div>
          </div>
        )}

        {selected.kind === 'peer' && inspectedPeer && (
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
                · RX {inspectedPeer.live?.metric ? fmtBitrate(inspectedPeer.live.metric.net_rx_bps) : '—'} · TX{' '}
                {inspectedPeer.live?.metric ? fmtBitrate(inspectedPeer.live.metric.net_tx_bps) : '—'} ·{' '}
                {inspectedPeer.live?.metric?.tcp_estab ?? 0} TCP · {peerPorts.pub}/{peerPorts.total} {L('pub', 'publik')}
              </div>
            </div>
          </div>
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
                {L('Synthetic TCP :443 probe every 30s from Hub', 'Uji konektivitas TCP :443 tiap 30 dtk dari Hub')} ·{' '}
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
      </div>
    </div>
  )
})
