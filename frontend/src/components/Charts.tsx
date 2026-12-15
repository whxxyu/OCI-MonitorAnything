import React, { useId, useMemo, useState } from 'react'
import { fmtTime } from '../lib/format'
import { useI18n } from '../lib/i18n'

/* Monotone cubic spline path builder — silky smooth curves with zero overshoot */
function buildSmoothPath(pts: { x: number; y: number }[], minY: number, maxY: number): string {
  if (pts.length === 0) return ''
  if (pts.length === 1) return `M${pts[0].x.toFixed(1)},${pts[0].y.toFixed(1)}`
  if (pts.length === 2) {
    return `M${pts[0].x.toFixed(1)},${pts[0].y.toFixed(1)} L${pts[1].x.toFixed(1)},${pts[1].y.toFixed(1)}`
  }
  let d = `M${pts[0].x.toFixed(1)},${pts[0].y.toFixed(1)}`
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[Math.max(0, i - 1)]
    const p1 = pts[i]
    const p2 = pts[i + 1]
    const p3 = pts[Math.min(pts.length - 1, i + 2)]
    const clamp = (v: number) => Math.max(minY, Math.min(maxY, v))
    const cp1x = p1.x + (p2.x - p0.x) / 6
    const cp1y = clamp(p1.y + (p2.y - p0.y) / 6)
    const cp2x = p2.x - (p3.x - p1.x) / 6
    const cp2y = clamp(p2.y - (p3.y - p1.y) / 6)
    d += ` C${cp1x.toFixed(1)},${cp1y.toFixed(1)} ${cp2x.toFixed(1)},${cp2y.toFixed(1)} ${p2.x.toFixed(1)},${p2.y.toFixed(1)}`
  }
  return d
}

/* ==========================================================================
   Aurora Wave Sparkline (Smooth Cubic Spline Gradient Stroke + Area)
   ========================================================================== */
export const AuroraWave: React.FC<{
  data: number[]
  fromColor?: string
  toColor?: string
  height?: number
  max?: number
}> = React.memo(({ data, fromColor = '#cbd5e1', toColor = '#38bdf8', height = 56, max }) => {
  const id = useId()
  const W = 320
  const H = height
  const pad = 4
  const vals = data.length >= 2 ? data : [0, ...(data.length ? data : [0])]
  const hi = max !== undefined ? max : Math.max(1, ...vals) * 1.24

  const pts = vals.map((v, i) => ({
    x: pad + (i / (vals.length - 1)) * (W - pad * 2),
    y: H - pad - (Math.max(0, Math.min(hi, v)) / hi) * (H - pad * 2),
  }))

  const line = buildSmoothPath(pts, pad, H - pad)
  const area = `${line} L${pts[pts.length - 1].x.toFixed(1)},${H} L${pts[0].x.toFixed(1)},${H} Z`
  const last = pts[pts.length - 1]

  return (
    <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="w-full block overflow-visible" style={{ height }}>
      <defs>
        <linearGradient id={`stroke-${id}`} x1="0" y1="0" x2="1" y2="0">
          <stop offset="0%" stopColor={fromColor} />
          <stop offset="100%" stopColor={toColor} />
        </linearGradient>
        <linearGradient id={`fill-${id}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={toColor} stopOpacity="0.20" />
          <stop offset="100%" stopColor={fromColor} stopOpacity="0.0" />
        </linearGradient>
      </defs>
      <path d={area} fill={`url(#fill-${id})`} />
      <path d={line} fill="none" stroke={`url(#stroke-${id})`} strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx={last.x} cy={last.y} r="3.4" fill={toColor} stroke="var(--bg-surface)" strokeWidth="1.5" />
    </svg>
  )
})

/* ==========================================================================
   Precision Meter Bar (with optional threshold marker for 20% Idle Guardrail)
   ========================================================================== */
export const ProgressBar: React.FC<{
  value: number
  tone?: 'aurora' | 'emerald' | 'platinum' | 'amber' | 'rose' | 'cyan'
  threshold?: number
  height?: number
}> = ({ value, tone = 'aurora', threshold, height = 7 }) => {
  const { L } = useI18n()
  const pct = Math.max(0, Math.min(100, value))
  const fillStyle =
    tone === 'rose'
      ? { background: '#f43f5e' }
      : tone === 'amber'
      ? { background: '#f59e0b' }
      : tone === 'platinum' || tone === 'emerald'
      ? { background: 'linear-gradient(90deg, #94a3b8, #e2e8f0)' }
      : tone === 'cyan'
      ? { background: 'linear-gradient(90deg, #0284c7, #38bdf8)' }
      : { background: 'linear-gradient(90deg, #cbd5e1, #38bdf8)' }

  return (
    <div
      className="relative w-full rounded-full bg-slate-500/15 overflow-hidden"
      style={{ height }}
    >
      <div
        className="h-full rounded-full transition-all duration-500"
        style={{ width: `${pct}%`, ...fillStyle }}
      />
      {threshold !== undefined && (
        <div
          className="absolute top-0 bottom-0 w-[2px] bg-rose-400"
          style={{ left: `${threshold}%` }}
          title={L(`Threshold ${threshold}%`, `Ambang batas ${threshold}%`)}
        />
      )}
    </div>
  )
}

/* ==========================================================================
   Enterprise Interactive Multi-Series Time-Series Chart
   ========================================================================== */
export interface SeriesDef {
  key: string
  label: string
  color: string
  values: number[]
  format?: (v: number) => string
}

export const EnterpriseChart: React.FC<{
  title: string
  subtitle?: string
  timestamps: number[]
  series: SeriesDef[]
  fixedMax?: number
  height?: number
}> = React.memo(({ title, subtitle, timestamps, series, fixedMax, height = 196 }) => {
  const { L } = useI18n()
  const baseId = useId()
  const [hoverIdx, setHoverIdx] = useState<number | null>(null)
  const W = 520
  const H = height
  const padL = 40
  const padR = 10
  const padT = 12
  const padB = 26
  const plotW = W - padL - padR
  const plotH = H - padT - padB
  const count = timestamps.length

  const yMax = useMemo(() => {
    let m = 0
    for (const s of series) for (const v of s.values) if (v > m) m = v
    if (fixedMax === 100) {
      // Smart auto-scale for percentage charts so 20-30% workloads stay legible instead of flattened
      const target = m * 1.35
      if (target <= 40) return 40
      if (target <= 60) return 60
      if (target <= 80) return 80
      return 100
    }
    if (fixedMax !== undefined) return fixedMax
    return m <= 0 ? 10 : m * 1.18
  }, [series, fixedMax])

  const stats = useMemo(
    () =>
      series.map((s) => {
        if (!s.values.length) return { now: 0, avg: 0, max: 0 }
        let sum = 0
        let mx = s.values[0]
        for (const v of s.values) {
          sum += v
          if (v > mx) mx = v
        }
        return { now: s.values[s.values.length - 1], avg: sum / s.values.length, max: mx }
      }),
    [series]
  )

  const getX = (i: number) => (count <= 1 ? padL : padL + (i / (count - 1)) * plotW)
  const getY = (v: number) => padT + plotH - (Math.max(0, Math.min(yMax, v)) / yMax) * plotH
  const fmt = (s: SeriesDef, v: number) => (s.format ? s.format(v) : v.toFixed(1))

  const handleMove = (e: React.MouseEvent<SVGSVGElement> | React.TouchEvent<SVGSVGElement>) => {
    if (count < 2) return
    const rect = e.currentTarget.getBoundingClientRect()
    const cx = 'touches' in e ? e.touches[0].clientX : e.clientX
    const relX = ((cx - rect.left) / rect.width) * W
    const ratio = Math.max(0, Math.min(1, (relX - padL) / plotW))
    setHoverIdx(Math.round(ratio * (count - 1)))
  }

  const xTicks =
    count >= 4
      ? [0, Math.floor((count - 1) * 0.33), Math.floor((count - 1) * 0.66), count - 1]
      : count > 1
      ? [0, count - 1]
      : []

  return (
    <div className="aurora-card rounded-2xl p-4 sm:p-5 flex flex-col gap-3.5">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-sm font-semibold text-[var(--text-primary)]">{title}</h3>
          {subtitle && <p className="text-xs text-[var(--text-muted)] mt-0.5">{subtitle}</p>}
        </div>
        <div className="flex flex-wrap items-center gap-3.5 text-xs font-mono">
          {series.map((s, i) => {
            const val = hoverIdx !== null && s.values[hoverIdx] !== undefined ? s.values[hoverIdx] : stats[i].now
            return (
              <div key={s.key} className="flex items-center gap-1.5 whitespace-nowrap">
                <span className="h-2 w-2 rounded-full shrink-0" style={{ backgroundColor: s.color }} />
                <span className="text-[var(--text-muted)]">{s.label}</span>
                <span className="font-semibold text-[var(--text-primary)]">{fmt(s, val)}</span>
              </div>
            )
          })}
        </div>
      </div>

      {count < 2 ? (
        <div className="h-[185px] flex items-center justify-center text-xs font-mono text-[var(--text-muted)] rounded-xl border border-dashed border-[var(--border-subtle)]">
          {L('Collecting chart samples...', 'Mengumpulkan sampel data grafik...')}
        </div>
      ) : (
        <div className="relative select-none">
          <svg
            viewBox={`0 0 ${W} ${H}`}
            className="w-full h-auto block cursor-crosshair"
            onMouseMove={handleMove}
            onMouseLeave={() => setHoverIdx(null)}
            onTouchMove={handleMove}
            onTouchEnd={() => setHoverIdx(null)}
          >
            <defs>
              {series.map((s) => (
                <linearGradient key={s.key} id={`${baseId}-${s.key}`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor={s.color} stopOpacity="0.24" />
                  <stop offset="100%" stopColor={s.color} stopOpacity="0.01" />
                </linearGradient>
              ))}
            </defs>

            {[0, 0.25, 0.5, 0.75, 1].map((t) => {
              const y = padT + plotH * (1 - t)
              const val = yMax * t
              const lbl = val >= 10 ? val.toFixed(0) : val.toFixed(1)
              return (
                <g key={t}>
                  <line
                    x1={padL}
                    x2={W - padR}
                    y1={y}
                    y2={y}
                    stroke="currentColor"
                    className="text-slate-500/15"
                    strokeDasharray={t === 0 ? undefined : '3 4'}
                  />
                  <text x={padL - 7} y={y + 3.5} textAnchor="end" className="fill-slate-400 text-[11px] font-mono">
                    {lbl}
                  </text>
                </g>
              )
            })}

            {xTicks.map((idx, k) => (
              <text
                key={k}
                x={getX(idx)}
                y={H - 5}
                textAnchor={k === 0 ? 'start' : k === xTicks.length - 1 ? 'end' : 'middle'}
                className="fill-slate-400 text-[11px] font-mono"
              >
                {fmtTime(timestamps[idx])}
              </text>
            ))}

            {fixedMax === 100 && yMax >= 40 && (
              <g>
                <line
                  x1={padL}
                  x2={W - padR}
                  y1={getY(20)}
                  y2={getY(20)}
                  stroke="#38bdf8"
                  strokeOpacity="0.28"
                  strokeDasharray="4 4"
                />
              </g>
            )}

            {series.map((s) => {
              const pts = s.values.map((v, i) => ({ x: getX(i), y: getY(v) }))
              const line = buildSmoothPath(pts, padT, padT + plotH)
              const area = `${line} L${getX(count - 1).toFixed(1)},${(padT + plotH).toFixed(1)} L${getX(0).toFixed(1)},${(padT + plotH).toFixed(1)} Z`
              return (
                <g key={s.key}>
                  <path d={area} fill={`url(#${baseId}-${s.key})`} />
                  <path d={line} fill="none" stroke={s.color} strokeWidth="2.1" strokeLinejoin="round" strokeLinecap="round" />
                </g>
              )
            })}

            {hoverIdx !== null && (
              <g>
                <line
                  x1={getX(hoverIdx)}
                  x2={getX(hoverIdx)}
                  y1={padT}
                  y2={padT + plotH}
                  stroke="#94a3b8"
                  strokeOpacity="0.55"
                  strokeDasharray="3 3"
                />
                {series.map((s) => (
                  <circle
                    key={s.key}
                    cx={getX(hoverIdx)}
                    cy={getY(s.values[hoverIdx] ?? 0)}
                    r="4"
                    fill={s.color}
                    stroke="var(--bg-surface)"
                    strokeWidth="2"
                  />
                ))}
              </g>
            )}
          </svg>

          {hoverIdx !== null && (
            <div
              className="pointer-events-none absolute top-1 aurora-overlay rounded-xl px-3 py-2 text-[11px] font-mono z-20"
              style={{
                left: hoverIdx > count * 0.65 ? undefined : '52px',
                right: hoverIdx > count * 0.65 ? '14px' : undefined,
              }}
            >
              <div className="text-[var(--text-muted)] mb-1">{fmtTime(timestamps[hoverIdx])}</div>
              {series.map((s) => (
                <div key={s.key} className="flex items-center justify-between gap-4">
                  <span className="text-[var(--text-secondary)]">{s.label}</span>
                  <span className="font-semibold text-[var(--text-primary)]">{fmt(s, s.values[hoverIdx] ?? 0)}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 pt-2.5 border-t border-[var(--border-subtle)] text-[11px] font-mono text-[var(--text-muted)]">
        <div className="flex flex-wrap items-center gap-4">
          {series.map((s, i) => (
            <span key={s.key}>
              {s.label}: {L('avg', 'rerata')} <strong className="text-[var(--text-secondary)]">{fmt(s, stats[i].avg)}</strong> · {L('peak', 'puncak')}{' '}
              <strong className="text-[var(--text-secondary)]">{fmt(s, stats[i].max)}</strong>
            </span>
          ))}
        </div>
        <span>{count} {L('samples', 'sampel')}</span>
      </div>
    </div>
  )
})

/* ==========================================================================
   Enterprise 30-Day Billing Bar Chart (Clean Axes, Real Dates, Zero Confusion)
   ========================================================================== */
export const BillingHistoryChart: React.FC<{
  series: { date: string; cost: number }[]
  currency: string
}> = React.memo(({ series, currency }) => {
  const { lang, L } = useI18n()
  const [hover, setHover] = useState<number | null>(null)
  const total30d = series.reduce((acc, d) => acc + d.cost, 0)
  const maxVal = Math.max(1.0, ...series.map((d) => d.cost))
  const allZero = total30d <= 0.001

  if (!series.length) {
    return (
      <div className="h-36 flex items-center justify-center text-xs font-mono text-[var(--text-muted)] rounded-xl border border-dashed border-[var(--border-subtle)]">
        {L('Waiting for 30-day OCI Usage API data...', 'Menunggu data OCI Usage API 30 hari...')}
      </div>
    )
  }

  const activePoint = hover !== null ? series[hover] : series[series.length - 1]
  const fmtDateShort = (iso: string) => {
    const parts = iso.split('-')
    if (parts.length !== 3) return iso
    const months =
      lang === 'id'
        ? ['Jan', 'Feb', 'Mar', 'Apr', 'Mei', 'Jun', 'Jul', 'Agu', 'Sep', 'Okt', 'Nov', 'Des']
        : ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
    return `${Number(parts[2])} ${months[Math.max(0, Number(parts[1]) - 1)]}`
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-xs font-semibold text-[var(--text-primary)]">
            {L('Daily Billing History (30 Days)', 'Riwayat Tagihan Harian (30 Hari)')}
          </span>
          {allZero && (
            <span className="text-[10.5px] font-mono px-2 py-0.5 rounded-full bg-sky-400/10 border border-sky-400/25 text-sky-300 whitespace-nowrap">
              {L('Zero Billed Charges', 'Nol Biaya Tagihan')}
            </span>
          )}
        </div>
        <span className="text-xs font-mono text-[var(--text-secondary)] whitespace-nowrap">
          {fmtDateShort(activePoint.date)}: <strong className={activePoint.cost > 0.001 ? 'text-rose-400' : 'text-[var(--text-primary)]'}>{currency} {activePoint.cost.toFixed(2)}</strong>
        </span>
      </div>

      <div className="aurora-elevated rounded-xl p-3.5 space-y-2">
        <div className="flex items-end gap-2.5">
          {/* Right-aligned Y-axis scale */}
          <div className="w-14 h-24 flex flex-col justify-between text-right text-[10px] font-mono text-[var(--text-muted)] pr-1 select-none shrink-0 whitespace-nowrap">
            <span>{currency} {maxVal.toFixed(1)}</span>
            <span>{currency} {(maxVal / 2).toFixed(1)}</span>
            <span>{currency} 0.0</span>
          </div>

          {/* Plot canvas */}
          <div className="relative flex-1 h-24 border-l border-b border-[var(--border-subtle)] px-1 flex items-end gap-[3px]">
            {/* Mid dashed guide */}
            <div className="pointer-events-none absolute inset-x-0 top-1/2 border-t border-dashed border-slate-500/15" />

            {series.map((d, i) => {
              const hasCost = d.cost > 0.001
              const barPct = hasCost ? Math.max(8, (d.cost / maxVal) * 100) : 5
              const isSelected = hover === i
              return (
                <div
                  key={d.date}
                  onMouseEnter={() => setHover(i)}
                  onMouseLeave={() => setHover(null)}
                  className="flex-1 h-full flex items-end cursor-pointer"
                  title={`${d.date}: ${currency} ${d.cost.toFixed(4)}`}
                >
                  <div
                    className={`w-full rounded-t-sm transition-all ${
                      hasCost
                        ? isSelected
                          ? 'bg-rose-400'
                          : 'bg-rose-500'
                        : isSelected
                        ? 'bg-sky-300'
                        : 'bg-sky-400/45'
                    }`}
                    style={{ height: `${barPct}%` }}
                  />
                </div>
              )
            })}
          </div>
        </div>

        {/* Pixel-Aligned Date X-Axis */}
        <div className="pl-[66px] flex justify-between text-[10px] font-mono text-[var(--text-muted)]">
          <span>{fmtDateShort(series[0].date)}</span>
          <span>{fmtDateShort(series[Math.floor(series.length / 2)].date)}</span>
          <span>{fmtDateShort(series[series.length - 1].date)}</span>
        </div>
      </div>
    </div>
  )
})
