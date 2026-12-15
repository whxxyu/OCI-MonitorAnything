import React, { useEffect, useRef, useState } from 'react'
import { Check, Copy, Download, EyeOff, Share2, ShieldCheck, X } from 'lucide-react'
import type { OverviewPayload } from '../types'
import { calcFleetSpecs, fmtMoney, fmtUptime } from '../lib/format'
import { shortCity, useI18n } from '../lib/i18n'

interface ShareCardModalProps {
  open: boolean
  data: OverviewPayload
  appName: string
  appVersion: string
  onClose: () => void
  onNotify?: (msg: string) => void
}

function drawRoundedRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number
) {
  ctx.beginPath()
  ctx.moveTo(x + r, y)
  ctx.arcTo(x + w, y, x + w, y + h, r)
  ctx.arcTo(x + w, y + h, x, y + h, r)
  ctx.arcTo(x, y + h, x, y, r)
  ctx.arcTo(x, y, x + w, y, r)
  ctx.closePath()
}

export const ShareCardModal: React.FC<ShareCardModalProps> = ({
  open,
  data,
  appName,
  appVersion,
  onClose,
  onNotify,
}) => {
  const { lang, L } = useI18n()
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const [maskHostnames, setMaskHostnames] = useState(true)
  const [copiedImg, setCopiedImg] = useState(false)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  useEffect(() => {
    if (!open || !canvasRef.current) return
    const canvas = canvasRef.current
    const ctx = canvas.getContext('2d')
    if (!ctx) return

    const W = 1200
    const H = 675
    canvas.width = W
    canvas.height = H

    const { summary, nodes, probes } = data
    const score = summary.health_score ?? 100
    const specs = calcFleetSpecs(nodes)
    const isFree = summary.cost_mtd_total <= 0.009
    const sslList = probes
      .map((p) => p.latest?.ssl_days_left)
      .filter((d): d is number => d !== null && d !== undefined)
    const minSSL = sslList.length ? Math.min(...sslList) : null
    const maxUptime = nodes.reduce((mx, n) => Math.max(mx, n.live?.metric?.uptime_sec ?? 0), 0)
    const regions = Array.from(
      new Set(
        nodes
          .map((n) => shortCity(n.region || n.finops?.region, lang) || n.region)
          .filter(Boolean)
      )
    )

    // 1. Background obsidian gradient + subtle aurora glow
    const bgGrad = ctx.createLinearGradient(0, 0, W, H)
    bgGrad.addColorStop(0, '#05080f')
    bgGrad.addColorStop(0.55, '#080c16')
    bgGrad.addColorStop(1, '#04060b')
    ctx.fillStyle = bgGrad
    ctx.fillRect(0, 0, W, H)

    const glow1 = ctx.createRadialGradient(260, 40, 10, 260, 40, 480)
    glow1.addColorStop(0, 'rgba(56, 189, 248, 0.16)')
    glow1.addColorStop(1, 'rgba(56, 189, 248, 0)')
    ctx.fillStyle = glow1
    ctx.fillRect(0, 0, W, H)

    const glow2 = ctx.createRadialGradient(980, 110, 10, 980, 110, 420)
    glow2.addColorStop(0, 'rgba(34, 211, 238, 0.12)')
    glow2.addColorStop(1, 'rgba(34, 211, 238, 0)')
    ctx.fillStyle = glow2
    ctx.fillRect(0, 0, W, H)

    // Subtle micro dot grid
    ctx.fillStyle = 'rgba(226, 232, 240, 0.05)'
    for (let x = 28; x < W; x += 28) {
      for (let y = 28; y < H; y += 28) {
        ctx.fillRect(x, y, 1.5, 1.5)
      }
    }

    // Outer frame card
    drawRoundedRect(ctx, 28, 28, W - 56, H - 56, 28)
    ctx.fillStyle = 'rgba(11, 14, 22, 0.84)'
    ctx.fill()
    ctx.strokeStyle = 'rgba(226, 232, 240, 0.12)'
    ctx.lineWidth = 1.5
    ctx.stroke()

    // Top specular line
    const rimGrad = ctx.createLinearGradient(160, 28, W - 160, 28)
    rimGrad.addColorStop(0, 'rgba(255,255,255,0)')
    rimGrad.addColorStop(0.5, 'rgba(125,211,252,0.55)')
    rimGrad.addColorStop(1, 'rgba(255,255,255,0)')
    ctx.strokeStyle = rimGrad
    ctx.lineWidth = 2
    ctx.beginPath()
    ctx.moveTo(160, 28)
    ctx.lineTo(W - 160, 28)
    ctx.stroke()

    // 2. Top Brand Header
    // Mini brand badge
    drawRoundedRect(ctx, 64, 62, 54, 54, 14)
    ctx.fillStyle = '#0e131f'
    ctx.fill()
    ctx.strokeStyle = 'rgba(255,255,255,0.18)'
    ctx.lineWidth = 1.5
    ctx.stroke()
    // Crescent ring + cyan dot
    ctx.beginPath()
    ctx.arc(90, 90, 16, 0.35 * Math.PI, 1.75 * Math.PI)
    ctx.strokeStyle = '#e2e8f0'
    ctx.lineWidth = 4.5
    ctx.lineCap = 'round'
    ctx.stroke()
    ctx.beginPath()
    ctx.arc(101, 79, 4, 0, Math.PI * 2)
    ctx.fillStyle = '#38bdf8'
    ctx.fill()

    ctx.fillStyle = '#f8fafc'
    ctx.font = '700 28px Inter, system-ui, sans-serif'
    ctx.fillText(appName || 'OCI-MonitorAnything', 134, 88)

    ctx.fillStyle = '#78869b'
    ctx.font = '500 14px "JetBrains Mono", monospace'
    ctx.fillText('ORACLE CLOUD ALWAYS FREE · FLEET STATUS SNAPSHOT', 134, 112)

    // Right status pills
    const costLabel = isFree
      ? `ALWAYS FREE · ${fmtMoney(0, summary.currency)}/MO`
      : `MTD SPEND · ${fmtMoney(summary.cost_mtd_total, summary.currency)}`
    ctx.font = '700 14px "JetBrains Mono", monospace'
    const costW = ctx.measureText(costLabel).width + 32
    drawRoundedRect(ctx, W - 64 - costW, 68, costW, 38, 19)
    ctx.fillStyle = isFree ? 'rgba(56, 189, 248, 0.14)' : 'rgba(244, 63, 94, 0.16)'
    ctx.fill()
    ctx.strokeStyle = isFree ? 'rgba(56, 189, 248, 0.45)' : 'rgba(244, 63, 94, 0.5)'
    ctx.lineWidth = 1.2
    ctx.stroke()
    ctx.fillStyle = isFree ? '#7dd3fc' : '#fda4af'
    ctx.fillText(costLabel, W - 64 - costW + 16, 92)

    // 3. Center Left: Health Score Ring Card
    drawRoundedRect(ctx, 64, 146, 320, 290, 22)
    ctx.fillStyle = 'rgba(7, 10, 18, 0.82)'
    ctx.fill()
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.08)'
    ctx.lineWidth = 1
    ctx.stroke()

    const cx = 224
    const cy = 264
    const r = 74
    ctx.beginPath()
    ctx.arc(cx, cy, r, 0, Math.PI * 2)
    ctx.strokeStyle = 'rgba(226, 232, 240, 0.1)'
    ctx.lineWidth = 12
    ctx.stroke()

    const ringGrad = ctx.createLinearGradient(cx - r, cy - r, cx + r, cy + r)
    if (score >= 90) {
      ringGrad.addColorStop(0, '#f8fafc')
      ringGrad.addColorStop(0.55, '#7dd3fc')
      ringGrad.addColorStop(1, '#38bdf8')
    } else if (score >= 70) {
      ringGrad.addColorStop(0, '#fde68a')
      ringGrad.addColorStop(1, '#f59e0b')
    } else {
      ringGrad.addColorStop(0, '#fda4af')
      ringGrad.addColorStop(1, '#f43f5e')
    }
    const startAngle = -Math.PI / 2
    const endAngle = startAngle + (Math.max(0, Math.min(100, score)) / 100) * Math.PI * 2
    ctx.beginPath()
    ctx.arc(cx, cy, r, startAngle, endAngle)
    ctx.strokeStyle = ringGrad
    ctx.lineWidth = 12
    ctx.lineCap = 'round'
    ctx.stroke()

    ctx.textAlign = 'center'
    ctx.fillStyle = '#f8fafc'
    ctx.font = '700 48px "JetBrains Mono", monospace'
    ctx.fillText(String(score), cx, cy + 12)
    ctx.fillStyle = '#78869b'
    ctx.font = '600 12px "JetBrains Mono", monospace'
    ctx.fillText('HEALTH SCORE', cx, cy + 36)

    const incidentAlertCount = (data.alerts ?? []).filter(
      (a) => a.status === 'active' && a.severity !== 'info' && a.source !== 'ssh-watchdog'
    ).length
    const statusBadge =
      incidentAlertCount === 0
        ? 'ALL SYSTEMS OPERATIONAL'
        : `${incidentAlertCount} ACTIVE ALERT${incidentAlertCount > 1 ? 'S' : ''}`
    ctx.fillStyle = incidentAlertCount === 0 ? '#38bdf8' : '#fbbf24'
    ctx.font = '600 13px "JetBrains Mono", monospace'
    ctx.fillText(statusBadge, cx, 398)
    ctx.textAlign = 'left'

    // 4. Center Right: 2x2 Executive KPI Grid
    const kpis = [
      {
        label: 'FLEET SERVERS',
        value: `${summary.nodes_online}/${summary.nodes_total} Online`,
        sub:
          regions.length > 3
            ? `${regions.slice(0, 3).join(' · ')} +${regions.length - 3}`
            : regions.length
            ? regions.join(' · ')
            : 'Oracle Cloud Infrastructure',
        accent: '#38bdf8',
      },
      {
        label: 'ALLOCATED CAPACITY',
        value: `${specs.cores} OCPU · ${specs.ramGB} GiB`,
        sub: `${specs.storageGB} GB Boot Storage`,
        accent: '#e2e8f0',
      },
      {
        label: 'ENDPOINTS & TLS',
        value: `${summary.probes_healthy}/${summary.probes_total} Healthy`,
        sub: minSSL !== null ? `Min SSL cert valid ${minSSL}d+` : 'HTTPS + TLS Monitor',
        accent: '#22d3ee',
      },
      {
        label: 'FLEET LOAD & UPTIME',
        value: `${summary.fleet_avg_cpu.toFixed(1)}% Avg CPU`,
        sub: maxUptime > 0 ? `Longest uptime ${fmtUptime(maxUptime)}` : 'Live WSS Telemetry',
        accent: '#7dd3fc',
      },
    ]

    const gridX = 408
    const gridY = 146
    const cardW = 352
    const cardH = 136
    const gap = 18

    kpis.forEach((k, idx) => {
      const col = idx % 2
      const row = Math.floor(idx / 2)
      const x = gridX + col * (cardW + gap)
      const y = gridY + row * (cardH + gap)
      drawRoundedRect(ctx, x, y, cardW, cardH, 20)
      ctx.fillStyle = 'rgba(13, 18, 28, 0.86)'
      ctx.fill()
      ctx.strokeStyle = 'rgba(255, 255, 255, 0.075)'
      ctx.lineWidth = 1
      ctx.stroke()

      ctx.fillStyle = '#78869b'
      ctx.font = '600 12px "JetBrains Mono", monospace'
      ctx.fillText(k.label, x + 22, y + 36)

      ctx.fillStyle = k.accent
      ctx.font = '700 26px "JetBrains Mono", monospace'
      ctx.fillText(k.value, x + 22, y + 78)

      ctx.fillStyle = '#94a3b8'
      ctx.font = '500 13px Inter, system-ui, sans-serif'
      ctx.fillText(k.sub.slice(0, 42), x + 22, y + 108)
    })

    // 5. Bottom Node Strip (up to 3 nodes directly; for 4+ servers show 2 + aggregate "+N More Servers" summary)
    const hasOverflow = nodes.length > 3
    const shownNodes = hasOverflow ? nodes.slice(0, 2) : nodes
    const restNodes = hasOverflow ? nodes.slice(2) : []
    const cardSlots = shownNodes.length + (hasOverflow ? 1 : 0)
    const stripY = 458
    const stripH = 114
    const totalW = W - 128
    const nodeGap = 16
    const nodeW = cardSlots > 0 ? (totalW - nodeGap * (cardSlots - 1)) / cardSlots : totalW

    shownNodes.forEach((n, i) => {
      const x = 64 + i * (nodeW + nodeGap)
      drawRoundedRect(ctx, x, stripY, nodeW, stripH, 18)
      ctx.fillStyle = 'rgba(13, 18, 28, 0.78)'
      ctx.fill()
      ctx.strokeStyle = 'rgba(255, 255, 255, 0.07)'
      ctx.lineWidth = 1
      ctx.stroke()

      const displayLabel = maskHostnames ? `OCI Server #${i + 1}` : n.id
      const regionStr = n.region || n.finops?.region || 'oci'
      const cpu = n.live?.metric?.cpu_pct ?? 0
      const ram = n.live?.metric?.ram_pct ?? 0
      const disk = n.live?.metric?.disk_used_pct ?? 0

      // Status dot
      ctx.beginPath()
      ctx.arc(x + 22, stripY + 30, 5, 0, Math.PI * 2)
      ctx.fillStyle = n.status === 'online' ? '#38bdf8' : '#f43f5e'
      ctx.fill()

      ctx.fillStyle = '#f8fafc'
      ctx.font = '700 16px "JetBrains Mono", monospace'
      ctx.fillText(displayLabel.slice(0, 22), x + 36, stripY + 35)

      ctx.fillStyle = '#78869b'
      ctx.font = '500 12px "JetBrains Mono", monospace'
      ctx.fillText(`${regionStr} · ${n.cpu_cores}C / ${Math.round(n.ram_total_bytes / 1073741824)}G`, x + 22, stripY + 58)

      // CPU / RAM / Disk summary
      ctx.fillStyle = '#cbd5e1'
      ctx.font = '600 13px "JetBrains Mono", monospace'
      ctx.fillText(`CPU ${cpu.toFixed(1)}%   RAM ${ram.toFixed(1)}%   DISK ${disk.toFixed(0)}%`, x + 22, stripY + 86)

      // Mini progress bar for RAM
      const barW = nodeW - 44
      drawRoundedRect(ctx, x + 22, stripY + 96, barW, 5, 2.5)
      ctx.fillStyle = 'rgba(255,255,255,0.08)'
      ctx.fill()
      drawRoundedRect(ctx, x + 22, stripY + 96, Math.max(8, (Math.min(100, ram) / 100) * barW), 5, 2.5)
      ctx.fillStyle = '#38bdf8'
      ctx.fill()
    })

    if (hasOverflow) {
      const x = 64 + 2 * (nodeW + nodeGap)
      drawRoundedRect(ctx, x, stripY, nodeW, stripH, 18)
      ctx.fillStyle = 'rgba(13, 18, 28, 0.78)'
      ctx.fill()
      ctx.strokeStyle = 'rgba(56, 189, 248, 0.24)'
      ctx.lineWidth = 1
      ctx.stroke()

      const restOnline = restNodes.filter((n) => n.status === 'online').length
      const avgCpu = restNodes.reduce((a, n) => a + (n.live?.metric?.cpu_pct ?? 0), 0) / restNodes.length
      const avgRam = restNodes.reduce((a, n) => a + (n.live?.metric?.ram_pct ?? 0), 0) / restNodes.length
      const avgDisk = restNodes.reduce((a, n) => a + (n.live?.metric?.disk_used_pct ?? 0), 0) / restNodes.length
      const restRegions = new Set(restNodes.map((n) => n.region || n.finops?.region).filter(Boolean)).size

      ctx.beginPath()
      ctx.arc(x + 22, stripY + 30, 5, 0, Math.PI * 2)
      ctx.fillStyle = restOnline === restNodes.length ? '#38bdf8' : '#f59e0b'
      ctx.fill()

      ctx.fillStyle = '#f8fafc'
      ctx.font = '700 16px "JetBrains Mono", monospace'
      ctx.fillText(`+${restNodes.length} More Servers`, x + 36, stripY + 35)

      ctx.fillStyle = '#78869b'
      ctx.font = '500 12px "JetBrains Mono", monospace'
      ctx.fillText(`${restOnline}/${restNodes.length} online · ${Math.max(1, restRegions)} regions`, x + 22, stripY + 58)

      ctx.fillStyle = '#cbd5e1'
      ctx.font = '600 13px "JetBrains Mono", monospace'
      ctx.fillText(`CPU ${avgCpu.toFixed(1)}%   RAM ${avgRam.toFixed(1)}%   DISK ${avgDisk.toFixed(0)}%`, x + 22, stripY + 86)

      const barW = nodeW - 44
      drawRoundedRect(ctx, x + 22, stripY + 96, barW, 5, 2.5)
      ctx.fillStyle = 'rgba(255,255,255,0.08)'
      ctx.fill()
      drawRoundedRect(ctx, x + 22, stripY + 96, Math.max(8, (Math.min(100, avgRam) / 100) * barW), 5, 2.5)
      ctx.fillStyle = '#22d3ee'
      ctx.fill()
    }

    // 6. Footer Bar (Attribution + Auto-Privacy Guarantee)
    ctx.fillStyle = '#64748b'
    ctx.font = '500 13px "JetBrains Mono", monospace'
    const ts = new Date().toISOString().slice(0, 16).replace('T', ' ') + ' UTC'
    ctx.fillText(`PRIVACY SAFE · ZERO IP / OCID / URL EXPOSED · ${ts}`, 64, H - 54)

    ctx.textAlign = 'right'
    ctx.fillStyle = '#94a3b8'
    ctx.fillText(
      `github.com/whxxyu/OCI-MonitorAnything${appVersion ? ` · ${appVersion}` : ''}`,
      W - 64,
      H - 54
    )
    ctx.textAlign = 'left'
  }, [open, data, appName, appVersion, maskHostnames, lang])

  if (!open) return null

  const handleDownload = () => {
    const canvas = canvasRef.current
    if (!canvas) return
    const link = document.createElement('a')
    link.download = `oci-status-card-${new Date().toISOString().slice(0, 10)}.png`
    link.href = canvas.toDataURL('image/png')
    link.click()
    onNotify?.(L('HD Status Card (1200×675 PNG) downloaded.', 'Kartu Status HD (1200×675 PNG) berhasil diunduh.'))
  }

  const handleCopyImage = async () => {
    const canvas = canvasRef.current
    if (!canvas) return
    try {
      const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'))
      if (!blob || typeof ClipboardItem === 'undefined' || !navigator.clipboard?.write) {
        handleDownload()
        return
      }
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })])
      setCopiedImg(true)
      setTimeout(() => setCopiedImg(false), 1800)
      onNotify?.(L('Status Card image copied to clipboard!', 'Gambar Kartu Status disalin ke clipboard!'))
    } catch {
      handleDownload()
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-3 sm:p-5"
      onClick={onClose}
    >
      <div
        className="aurora-overlay rounded-2xl w-full max-w-3xl p-4 sm:p-5 space-y-4 max-h-[92vh] overflow-y-auto"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="h-8 w-8 rounded-xl bg-sky-500/15 border border-sky-400/30 flex items-center justify-center text-sky-400 shrink-0">
              <Share2 className="h-4 w-4" />
            </div>
            <div className="min-w-0">
              <h3 className="text-sm sm:text-base font-bold text-[var(--text-primary)]">
                {L('Shareable Fleet Status Card', 'Kartu Status Server Siap Bagikan')}
              </h3>
              <p className="text-[11px] text-[var(--text-muted)]">
                {L(
                  '1200×675 HD PNG rendered locally in your browser — zero IPs, OCIDs, or URLs.',
                  'PNG HD 1200×675 dirender lokal di browser — tanpa IP, OCID, maupun URL.'
                )}
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            aria-label={L('Close', 'Tutup')}
            className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer shrink-0"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="rounded-xl overflow-hidden border border-[var(--border-subtle)] bg-[#04060b]">
          <canvas ref={canvasRef} className="w-full h-auto block" />
        </div>

        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <label className="inline-flex items-center gap-2 text-xs font-mono text-[var(--text-secondary)] cursor-pointer select-none">
            <input
              type="checkbox"
              checked={maskHostnames}
              onChange={(e) => setMaskHostnames(e.target.checked)}
              className="accent-sky-400 rounded cursor-pointer shrink-0"
            />
            <EyeOff className="h-3.5 w-3.5 text-sky-400 shrink-0" />
            <span>{L('Anonymize server names', 'Samarkan nama server')}</span>
          </label>

          <div className="grid grid-cols-2 sm:flex items-center gap-2">
            <span className="hidden md:inline-flex items-center gap-1 text-[10.5px] font-mono text-sky-400/90 mr-1">
              <ShieldCheck className="h-3.5 w-3.5" /> {L('Auto-Privacy', 'Privasi Otomatis')}
            </span>
            <button
              type="button"
              onClick={handleCopyImage}
              className="px-3.5 py-2.5 sm:py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] hover:border-sky-400/35 inline-flex items-center justify-center gap-1.5 cursor-pointer"
            >
              {copiedImg ? <Check className="h-3.5 w-3.5 text-sky-400" /> : <Copy className="h-3.5 w-3.5" />}
              {copiedImg ? L('Copied!', 'Tersalin!') : L('Copy PNG', 'Salin PNG')}
            </button>
            <button
              type="button"
              onClick={handleDownload}
              className="px-4 py-2.5 sm:py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center justify-center gap-1.5 cursor-pointer"
            >
              <Download className="h-3.5 w-3.5" />
              {L('Download HD', 'Unduh HD')}
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}
