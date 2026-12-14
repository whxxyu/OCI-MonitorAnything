import React, { useEffect, useRef, useState } from 'react'
import {
  AlertTriangle,
  Box,
  CheckCircle2,
  ChevronsDown,
  Clock,
  Copy,
  Download,
  FileText,
  Play,
  RefreshCw,
  RotateCw,
  Search,
  Server,
  Terminal,
  WrapText,
  X,
  XCircle,
} from 'lucide-react'
import type { ContainerInfo, OverviewNode, ServiceInfo } from '../types'
import { api } from '../lib/api'
import { fmtBytes, fmtUptime } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { InfraTabs } from './InfraTabs'

interface ServicesViewProps {
  nodes: OverviewNode[]
  selectedNodeId: string
  onSelectNode: (id: string) => void
  hideNodeSwitcher?: boolean
  initialUnit?: string
}

export const ServicesView: React.FC<ServicesViewProps> = ({
  nodes,
  selectedNodeId,
  onSelectNode,
  hideNodeSwitcher = false,
  initialUnit = '',
}) => {
  const { L } = useI18n()
  const activeId = selectedNodeId || nodes[0]?.id || ''
  const node = nodes.find((n) => n.id === activeId) || nodes[0]
  const services = node?.live?.services ?? []
  const containers = node?.live?.containers ?? []
  const hasContainers = containers.length > 0

  const [runtimeTab, setRuntimeTab] = useState<'systemd' | 'docker'>('systemd')
  const [filter, setFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState<'all' | 'active' | 'issues'>('all')
  const [selectedUnit, setSelectedUnit] = useState(initialUnit)
  const [selectedContainer, setSelectedContainer] = useState('')
  const [logLines, setLogLines] = useState<string[]>([])
  const [logCount, setLogCount] = useState(100)
  const [logSearch, setLogSearch] = useState('')
  const [logLevel, setLogLevel] = useState<'all' | 'error' | 'warn'>('all')
  const [logLoading, setLogLoading] = useState(false)
  const [logError, setLogError] = useState('')
  const [autoTail, setAutoTail] = useState(false)
  const [showTimestamps, setShowTimestamps] = useState(true)
  const [wrapLines, setWrapLines] = useState(true)
  const [autoScroll, setAutoScroll] = useState(true)
  const [copied, setCopied] = useState(false)
  const [confirmSvc, setConfirmSvc] = useState<ServiceInfo | null>(null)
  const [confirmContainer, setConfirmContainer] = useState<ContainerInfo | null>(null)
  const [busy, setBusy] = useState(false)
  const [toast, setToast] = useState<{ ok: boolean; msg: string } | null>(null)
  const logBoxRef = useRef<HTMLDivElement | null>(null)
  const logCardRef = useRef<HTMLDivElement | null>(null)

  const scrollToLogCardOnMobile = () => {
    if (typeof window !== 'undefined' && window.innerWidth < 1280) {
      window.setTimeout(() => {
        logCardRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })
      }, 60)
    }
  }

  useEffect(() => {
    if (initialUnit) {
      setRuntimeTab('systemd')
      setSelectedUnit(initialUnit)
    }
  }, [initialUnit, activeId])

  useEffect(() => {
    if (!hasContainers && runtimeTab === 'docker') {
      setRuntimeTab('systemd')
    }
  }, [hasContainers, runtimeTab])

  useEffect(() => {
    if (services.length > 0 && !services.some((s) => s.unit === selectedUnit)) {
      setSelectedUnit(services[0].unit)
    }
  }, [activeId, services.length])

  useEffect(() => {
    if (containers.length > 0 && !containers.some((c) => c.name === selectedContainer)) {
      setSelectedContainer(containers[0].name)
    }
  }, [activeId, containers.length])

  const fetchLogs = async (target?: string) => {
    if (!activeId) return
    const isDocker = runtimeTab === 'docker'
    const name = target ?? (isDocker ? selectedContainer : selectedUnit)
    if (!name) return
    setLogLoading(true)
    setLogError('')
    try {
      if (isDocker) {
        const res = await api.containerLogs(activeId, name, logCount, logSearch)
        setLogLines(res.lines || [])
      } else {
        const res = await api.nodeLogs(activeId, name, logCount, logSearch)
        setLogLines(res.lines || [])
      }
    } catch (err) {
      setLogError(
        err instanceof Error
          ? err.message
          : isDocker
          ? L('Failed to load Docker container logs', 'Gagal memuat log container Docker')
          : L('Failed to load journalctl logs', 'Gagal memuat log journalctl')
      )
      setLogLines([])
    } finally {
      setLogLoading(false)
    }
  }

  const activeTarget = runtimeTab === 'docker' ? selectedContainer : selectedUnit

  useEffect(() => {
    if (activeTarget) fetchLogs(activeTarget)
  }, [activeId, runtimeTab, activeTarget, logCount])

  useEffect(() => {
    if (!autoTail || !activeTarget) return
    const id = window.setInterval(() => fetchLogs(activeTarget), 4000)
    return () => window.clearInterval(id)
  }, [autoTail, activeId, runtimeTab, activeTarget, logCount, logSearch])

  const doRestartService = async () => {
    if (!confirmSvc || !activeId) return
    setBusy(true)
    setToast(null)
    try {
      const res = await api.serviceAction(activeId, confirmSvc.unit, 'restart')
      setToast({
        ok: true,
        msg:
          res.output ||
          L(
            `Restarted ${confirmSvc.unit} on ${activeId} (${res.service?.active_state ?? 'active'}).`,
            `Restart ${confirmSvc.unit} di ${activeId} berhasil (${res.service?.active_state ?? 'active'}).`
          ),
      })
      setConfirmSvc(null)
      if (runtimeTab === 'systemd' && selectedUnit === confirmSvc.unit) fetchLogs(confirmSvc.unit)
    } catch (err) {
      setToast({ ok: false, msg: err instanceof Error ? err.message : L('Restart failed', 'Restart gagal') })
      setConfirmSvc(null)
    } finally {
      setBusy(false)
    }
  }

  const doRestartContainer = async () => {
    if (!confirmContainer || !activeId) return
    setBusy(true)
    setToast(null)
    try {
      const res = await api.containerAction(activeId, confirmContainer.name, 'restart')
      setToast({
        ok: true,
        msg:
          res.output ||
          L(
            `Restarted container ${confirmContainer.name} on ${activeId}.`,
            `Restart container ${confirmContainer.name} di ${activeId} berhasil.`
          ),
      })
      setConfirmContainer(null)
      if (runtimeTab === 'docker' && selectedContainer === confirmContainer.name) fetchLogs(confirmContainer.name)
    } catch (err) {
      setToast({ ok: false, msg: err instanceof Error ? err.message : L('Container restart failed', 'Restart container gagal') })
      setConfirmContainer(null)
    } finally {
      setBusy(false)
    }
  }

  const activeCount = services.filter((s) => s.active_state === 'active').length
  const issueCount = services.length - activeCount
  const totalSvcRam = services.reduce((acc, s) => acc + (s.memory_bytes || 0), 0)

  const runningContainers = containers.filter((c) => c.state === 'running' && c.health !== 'unhealthy').length
  const containerIssues = containers.length - runningContainers
  const totalContainerRam = containers.reduce((acc, c) => acc + (c.mem_bytes || 0), 0)
  const totalContainerCPU = containers.reduce((acc, c) => acc + (c.cpu_pct || 0), 0)

  const filteredServices = services.filter((s) => {
    if (statusFilter === 'active' && s.active_state !== 'active') return false
    if (statusFilter === 'issues' && s.active_state === 'active') return false
    const q = filter.trim().toLowerCase()
    if (!q) return true
    return s.unit.toLowerCase().includes(q) || s.display_name.toLowerCase().includes(q)
  })

  const filteredContainers = containers.filter((c) => {
    const ok = c.state === 'running' && c.health !== 'unhealthy'
    if (statusFilter === 'active' && !ok) return false
    if (statusFilter === 'issues' && ok) return false
    const q = filter.trim().toLowerCase()
    if (!q) return true
    return (
      c.name.toLowerCase().includes(q) ||
      c.image.toLowerCase().includes(q) ||
      c.id.toLowerCase().includes(q)
    )
  })

  const visibleLogs = logLines.filter((line) => {
    if (logLevel === 'all') return true
    const l = line.toLowerCase()
    if (logLevel === 'error') return l.includes('error') || l.includes('failed') || l.includes('crit') || l.includes('fatal')
    return l.includes('warn') || l.includes('error') || l.includes('failed')
  })

  useEffect(() => {
    if (autoScroll && logBoxRef.current) {
      logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight
    }
  }, [visibleLogs.length, autoScroll, activeTarget])

  const stripTimestamp = (line: string): string => {
    if (showTimestamps) return line
    return line
      .replace(/^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?\s+/, '')
      .replace(/^[A-Z][a-z]{2}\s+\d{1,2}\s+\d{2}:\d{2}:\d{2}\s+/, '')
  }

  const renderHighlighted = (text: string): React.ReactNode => {
    const q = logSearch.trim()
    if (!q) return text
    const escaped = q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    const re = new RegExp(`(${escaped})`, 'gi')
    const parts = text.split(re)
    if (parts.length <= 1) return text
    return parts.map((part, idx) =>
      idx % 2 === 1 ? (
        <mark key={idx} className="bg-amber-400/30 text-amber-100 rounded px-0.5">
          {part}
        </mark>
      ) : (
        part
      )
    )
  }

  const downloadLogs = () => {
    const content = visibleLogs.map(stripTimestamp).join('\n')
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    const safeTarget = (activeTarget || 'logs').replace(/[^a-zA-Z0-9._-]+/g, '_')
    a.href = url
    a.download = `${activeId || 'node'}-${safeTarget}.log`
    a.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  const tabOptions = nodes.map((n) => ({
    id: n.id,
    label: n.id,
    statusDot: n.status as 'online' | 'offline',
    meta:
      (n.live?.containers?.length ?? 0) > 0
        ? `${n.live?.services?.length ?? 0}+${n.live?.containers?.length}`
        : String(n.live?.services?.length ?? 0),
  }))

  const isDocker = runtimeTab === 'docker'

  return (
    <div className="space-y-5">
      {!hideNodeSwitcher && (
        <InfraTabs
          tabs={tabOptions}
          activeId={activeId}
          onChange={onSelectNode}
          rightSlot={
            <div className="relative w-full sm:w-60">
              <Search className="h-3.5 w-3.5 text-[var(--text-muted)] absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder={
                  isDocker
                    ? L('Search Docker containers...', 'Cari container Docker...')
                    : L('Search systemd services...', 'Cari layanan systemd...')
                }
                className="w-full pl-8 pr-3 py-1.5 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
              />
            </div>
          }
        />
      )}

      {/* Runtime Switcher (only shown when Docker containers are detected on this host) */}
      {hasContainers && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex p-1 rounded-xl aurora-elevated text-xs font-mono">
            <button
              onClick={() => {
                setRuntimeTab('systemd')
                setStatusFilter('all')
              }}
              className={`px-3 py-1.5 rounded-lg inline-flex items-center gap-1.5 cursor-pointer transition-colors ${
                !isDocker ? 'subtab-active' : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
              }`}
            >
              <Server className="h-3.5 w-3.5" />
              Systemd ({services.length})
            </button>
            <button
              onClick={() => {
                setRuntimeTab('docker')
                setStatusFilter('all')
              }}
              className={`px-3 py-1.5 rounded-lg inline-flex items-center gap-1.5 cursor-pointer transition-colors ${
                isDocker ? 'subtab-active' : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
              }`}
            >
              <Box className="h-3.5 w-3.5 text-cyan-400" />
              {L('Containers', 'Container')} ({containers.length})
            </button>
          </div>
          {isDocker && (
            <span className="text-[11px] font-mono text-[var(--text-muted)]">
              {L('Auto-detected via Docker socket', 'Terdeteksi otomatis via Docker socket')} · {totalContainerCPU.toFixed(1)}% CPU
            </span>
          )}
        </div>
      )}

      {/* Service / Container Fleet Machined KPI Strip + Status Filter */}
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <div className="aurora-card rounded-2xl grid grid-cols-3 divide-x divide-[var(--border-subtle)] flex-1 overflow-hidden">
          <div className="p-3 sm:p-3.5">
            <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
              {isDocker ? L('Running Containers', 'Container Aktif') : L('Active Services', 'Layanan Aktif')}
            </div>
            <div className="text-base sm:text-lg font-bold font-mono text-[var(--text-primary)] mt-0.5 tabular">
              {isDocker ? `${runningContainers}/${containers.length}` : `${activeCount}/${services.length}`}
            </div>
          </div>
          <div className="p-3 sm:p-3.5">
            <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
              {isDocker ? L('Container Memory', 'Memori Container') : L('Service Memory', 'Memori Layanan')}
            </div>
            <div className="text-base sm:text-lg font-bold font-mono text-sky-400 mt-0.5 tabular">
              {fmtBytes(isDocker ? totalContainerRam : totalSvcRam)}
            </div>
          </div>
          <div className="p-3 sm:p-3.5">
            <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--text-muted)]">
              {L('Issues', 'Bermasalah')}
            </div>
            <div
              className={`text-base sm:text-lg font-bold font-mono mt-0.5 tabular ${
                (isDocker ? containerIssues : issueCount) > 0 ? 'text-rose-400' : 'text-[var(--text-primary)]'
              }`}
            >
              {isDocker ? containerIssues : issueCount}
            </div>
          </div>
        </div>

        <div className="inline-flex p-1 rounded-xl aurora-elevated text-xs font-mono self-start sm:self-center shrink-0">
          {(
            [
              ['all', `${L('All', 'Semua')} (${isDocker ? containers.length : services.length})`],
              ['active', `${L('Active', 'Aktif')} (${isDocker ? runningContainers : activeCount})`],
              ['issues', `${L('Issues', 'Gangguan')} (${isDocker ? containerIssues : issueCount})`],
            ] as const
          ).map(([k, lbl]) => (
            <button
              key={k}
              onClick={() => setStatusFilter(k)}
              className={`px-2.5 py-1.5 rounded-lg cursor-pointer whitespace-nowrap ${
                statusFilter === k ? 'subtab-active' : 'text-[var(--text-secondary)]'
              }`}
            >
              {lbl}
            </button>
          ))}
        </div>
      </div>

      {toast && (
        <div
          className={`rounded-xl px-4 py-2.5 text-xs font-mono flex items-center justify-between border ${
            toast.ok
              ? 'bg-sky-400/10 border-sky-400/25 text-sky-300'
              : 'bg-rose-500/10 border-rose-500/30 text-rose-300'
          }`}
        >
          <span>{toast.msg}</span>
          <button onClick={() => setToast(null)} className="cursor-pointer opacity-70 hover:opacity-100">
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Desktop 12-Col Split: List (Left 5) + Live Terminal (Right 7) */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-4 items-start">
        <div className="xl:col-span-5 aurora-card rounded-2xl overflow-hidden">
          <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between text-xs">
            <span className="font-semibold text-[var(--text-primary)]">
              {isDocker ? L('Docker Containers', 'Container Docker') : L('Services List', 'Daftar Layanan')} ·{' '}
              <span className="font-mono text-cyan-400">{activeId}</span>
            </span>
            <span className="font-mono text-[var(--text-muted)]">
              {isDocker
                ? `${filteredContainers.length} ${L('containers', 'container')}`
                : `${filteredServices.length} ${L('units', 'unit')}`}
            </span>
          </div>

          <div className="divide-y divide-[var(--border-subtle)] max-h-[520px] overflow-y-auto">
            {isDocker
              ? filteredContainers.map((ct) => {
                  const healthy = ct.state === 'running' && ct.health !== 'unhealthy'
                  const warn = ct.state === 'restarting' || ct.health === 'unhealthy' || ct.health === 'starting'
                  const active = ct.name === selectedContainer
                  return (
                    <div
                      key={ct.id}
                      onClick={() => setSelectedContainer(ct.name)}
                      className={`px-4 py-3 flex items-center justify-between gap-2.5 cursor-pointer transition-colors ${
                        active ? 'bg-sky-400/12' : 'hover-row'
                      }`}
                    >
                      <div className="flex items-start gap-2.5 min-w-0">
                        {healthy ? (
                          <CheckCircle2 className="h-4 w-4 text-sky-400 shrink-0 mt-0.5" />
                        ) : warn ? (
                          <AlertTriangle className="h-4 w-4 text-amber-400 shrink-0 mt-0.5" />
                        ) : (
                          <XCircle className="h-4 w-4 text-rose-400 shrink-0 mt-0.5" />
                        )}
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <span className="text-xs sm:text-sm font-semibold text-[var(--text-primary)] truncate">
                              {ct.name}
                            </span>
                            {ct.health && (
                              <span
                                className={`px-1.5 py-0.2 rounded text-[9.5px] font-mono shrink-0 ${
                                  ct.health === 'healthy'
                                    ? 'bg-sky-400/12 text-sky-300'
                                    : ct.health === 'unhealthy'
                                    ? 'bg-rose-500/15 text-rose-300'
                                    : 'bg-amber-500/15 text-amber-300'
                                }`}
                              >
                                {ct.health}
                              </span>
                            )}
                          </div>
                          <div className="text-[11px] font-mono text-[var(--text-muted)] truncate">
                            {ct.image}
                          </div>
                          <div className="text-[10.5px] font-mono text-[var(--text-muted)] truncate mt-0.5">
                            {ct.state === 'running' ? (
                              <>
                                <span className="text-cyan-400">{ct.cpu_pct.toFixed(1)}% CPU</span> ·{' '}
                                <span>{ct.mem_bytes > 0 ? fmtBytes(ct.mem_bytes) : '—'}</span> · {ct.status}
                              </>
                            ) : (
                              <span className="text-rose-400">{ct.status || ct.state}</span>
                            )}
                          </div>
                        </div>
                      </div>

                      <div className="flex items-center gap-1.5 shrink-0">
                        <button
                          onClick={(e) => {
                            e.stopPropagation()
                            setSelectedContainer(ct.name)
                            scrollToLogCardOnMobile()
                          }}
                          className={`px-2 py-1 rounded-lg text-[11px] font-mono border cursor-pointer inline-flex items-center gap-1 ${
                            active
                              ? 'bg-cyan-500/15 border-cyan-500/40 text-cyan-300'
                              : 'aurora-elevated text-[var(--text-secondary)]'
                          }`}
                        >
                          <FileText className="h-3 w-3" /> {L('Logs', 'Log')}
                        </button>
                        {ct.can_control && (
                          <button
                            onClick={(e) => {
                              e.stopPropagation()
                              setConfirmContainer(ct)
                            }}
                            title={L(`Restart ${ct.name}`, `Restart ${ct.name}`)}
                            className="p-1.5 rounded-lg bg-amber-500/10 hover:bg-amber-500/20 border border-amber-500/30 text-amber-400 cursor-pointer"
                          >
                            <RotateCw className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>
                    </div>
                  )
                })
              : filteredServices.map((svc) => {
                  const up = svc.active_state === 'active'
                  const active = svc.unit === selectedUnit
                  return (
                    <div
                      key={svc.unit}
                      onClick={() => setSelectedUnit(svc.unit)}
                      className={`px-4 py-3 flex items-center justify-between gap-2.5 cursor-pointer transition-colors ${
                        active ? 'bg-sky-400/12' : 'hover-row'
                      }`}
                    >
                      <div className="flex items-start gap-2.5 min-w-0">
                        {up ? (
                          <CheckCircle2 className="h-4 w-4 text-sky-400 shrink-0 mt-0.5" />
                        ) : (
                          <XCircle className="h-4 w-4 text-rose-400 shrink-0 mt-0.5" />
                        )}
                        <div className="min-w-0">
                          <div className="text-xs sm:text-sm font-semibold text-[var(--text-primary)] truncate">
                            {svc.display_name}
                          </div>
                          <div className="text-[11px] font-mono text-[var(--text-muted)] truncate">
                            {svc.unit} · {svc.memory_bytes > 0 ? fmtBytes(svc.memory_bytes) : '—'} ·{' '}
                            {L('Up', 'Aktif')} {fmtUptime(svc.uptime_sec)}
                          </div>
                        </div>
                      </div>

                      <div className="flex items-center gap-1.5 shrink-0">
                        <button
                          onClick={(e) => {
                            e.stopPropagation()
                            setSelectedUnit(svc.unit)
                            scrollToLogCardOnMobile()
                          }}
                          className={`px-2 py-1 rounded-lg text-[11px] font-mono border cursor-pointer inline-flex items-center gap-1 ${
                            active
                              ? 'bg-cyan-500/15 border-cyan-500/40 text-cyan-300'
                              : 'aurora-elevated text-[var(--text-secondary)]'
                          }`}
                        >
                          <FileText className="h-3 w-3" /> {L('Logs', 'Log')}
                        </button>
                        {svc.can_control && (
                          <button
                            onClick={(e) => {
                              e.stopPropagation()
                              setConfirmSvc(svc)
                            }}
                            title={L(`Restart ${svc.unit}`, `Restart ${svc.unit}`)}
                            className="p-1.5 rounded-lg bg-amber-500/10 hover:bg-amber-500/20 border border-amber-500/30 text-amber-400 cursor-pointer"
                          >
                            <RotateCw className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>
                    </div>
                  )
                })}
          </div>
        </div>

        {/* Live Logs Terminal (journalctl or docker logs) */}
        <div ref={logCardRef} className="xl:col-span-7 aurora-card rounded-2xl overflow-hidden scroll-mt-16">
          {/* Row 1: Unit Title + Core Actions (Tail, Reload, Download .log, Copy) */}
          <div className="px-3.5 sm:px-4 py-2.5 border-b border-[var(--border-subtle)] aurora-elevated space-y-2.5">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                {isDocker ? (
                  <Box className="h-4 w-4 text-cyan-400 shrink-0" />
                ) : (
                  <Terminal className="h-4 w-4 text-cyan-400 shrink-0" />
                )}
                <span className="text-xs font-mono font-semibold text-[var(--text-primary)] truncate">
                  {activeId} / {activeTarget || (isDocker ? L('select container', 'pilih container') : L('select unit', 'pilih unit'))}
                </span>
              </div>

              <div className="flex items-center gap-1.5 shrink-0">
                <button
                  onClick={() => setAutoTail((v) => !v)}
                  className={`px-2 py-1 rounded-lg text-[11px] font-mono inline-flex items-center gap-1 border cursor-pointer ${
                    autoTail
                      ? 'seg-active'
                      : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-secondary)]'
                  }`}
                >
                  <Play className="h-3 w-3" /> {autoTail ? L('Live', 'Live') : L('Tail', 'Tail')}
                </button>

                <button
                  onClick={() => fetchLogs()}
                  className="p-1.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-cyan-400 cursor-pointer"
                  title={L('Reload logs', 'Muat ulang log')}
                >
                  <RefreshCw className={`h-3.5 w-3.5 ${logLoading ? 'animate-spin text-cyan-400' : ''}`} />
                </button>

                <button
                  onClick={downloadLogs}
                  disabled={visibleLogs.length === 0}
                  title={L('Download .log file', 'Unduh file .log')}
                  className="px-2 py-1 rounded-lg text-[11px] font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-sky-400 disabled:opacity-40 inline-flex items-center gap-1 cursor-pointer"
                >
                  <Download className="h-3 w-3" /> <span className="hidden sm:inline">.log</span>
                </button>

                <button
                  onClick={() => {
                    navigator.clipboard?.writeText(visibleLogs.map(stripTimestamp).join('\n'))
                    setCopied(true)
                    setTimeout(() => setCopied(false), 1400)
                  }}
                  title={L('Copy logs', 'Salin log')}
                  className="px-2 py-1 rounded-lg text-[11px] font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] inline-flex items-center gap-1 cursor-pointer"
                >
                  <Copy className="h-3 w-3" /> <span className="hidden sm:inline">{copied ? L('Copied', 'Tersalin') : L('Copy', 'Salin')}</span>
                </button>
              </div>
            </div>

            {/* Row 2: Level Filter + Grep Search + Line Count + Display Toggles */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 flex-1 min-w-[200px]">
                <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[11px] font-mono shrink-0">
                  {(
                    [
                      ['all', L('All', 'Semua')],
                      ['warn', L('Warn+', 'Warn+')],
                      ['error', L('Error', 'Error')],
                    ] as const
                  ).map(([lv, lbl]) => (
                    <button
                      key={lv}
                      onClick={() => setLogLevel(lv)}
                      className={`px-2 py-0.5 rounded-md cursor-pointer ${
                        logLevel === lv ? 'subtab-active' : 'text-[var(--text-muted)]'
                      }`}
                    >
                      {lbl}
                    </button>
                  ))}
                </div>

                <form
                  className="flex-1 min-w-[100px]"
                  onSubmit={(e) => {
                    e.preventDefault()
                    fetchLogs()
                  }}
                >
                  <input
                    type="text"
                    value={logSearch}
                    onChange={(e) => setLogSearch(e.target.value)}
                    placeholder={L('grep logs...', 'cari teks log...')}
                    className="w-full px-2.5 py-1 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
                  />
                </form>
              </div>

              <div className="flex items-center gap-1.5 shrink-0">
                <select
                  value={logCount}
                  onChange={(e) => setLogCount(Number(e.target.value))}
                  aria-label={L('Line count', 'Jumlah baris')}
                  className="px-2 py-1 rounded-lg text-[11px] font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)]"
                >
                  <option value={50}>50</option>
                  <option value={100}>100</option>
                  <option value={250}>250</option>
                </select>

                <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)]">
                  <button
                    onClick={() => setShowTimestamps((v) => !v)}
                    title={showTimestamps ? L('Hide timestamps', 'Sembunyikan waktu') : L('Show timestamps', 'Tampilkan waktu')}
                    className={`p-1 rounded-md cursor-pointer transition-colors ${
                      showTimestamps ? 'bg-sky-500/15 text-sky-400' : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    <Clock className="h-3.5 w-3.5" />
                  </button>

                  <button
                    onClick={() => setWrapLines((v) => !v)}
                    title={wrapLines ? L('Disable line wrap', 'Matikan bungkus baris') : L('Wrap long lines', 'Bungkus baris panjang')}
                    className={`p-1 rounded-md cursor-pointer transition-colors ${
                      wrapLines ? 'bg-sky-500/15 text-sky-400' : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    <WrapText className="h-3.5 w-3.5" />
                  </button>

                  <button
                    onClick={() => setAutoScroll((v) => !v)}
                    title={autoScroll ? L('Auto-scroll ON', 'Gulir otomatis AKTIF') : L('Auto-scroll OFF', 'Gulir otomatis MATI')}
                    className={`p-1 rounded-md cursor-pointer transition-colors ${
                      autoScroll ? 'bg-sky-500/15 text-sky-400' : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    <ChevronsDown className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            </div>
          </div>

          <div
            ref={logBoxRef}
            className="bg-[#050710] text-slate-300 font-mono text-[11px] leading-relaxed p-3.5 sm:p-4 h-[440px] sm:h-[460px] overflow-auto"
          >
            {logError ? (
              <div className="text-rose-400">{logError}</div>
            ) : visibleLogs.length === 0 ? (
              <div className="text-slate-500">
                {logLoading
                  ? isDocker
                    ? L('Loading docker logs...', 'Memuat log docker...')
                    : L('Loading journalctl logs...', 'Memuat log journalctl...')
                  : logLevel !== 'all'
                  ? L(
                      `No ${logLevel.toUpperCase()} log lines in the last ${logLines.length} lines.`,
                      `Tidak ada baris log berlevel ${logLevel.toUpperCase()} dalam ${logLines.length} baris terakhir.`
                    )
                  : L('No log lines available.', 'Belum ada baris log.')}
              </div>
            ) : (
              visibleLogs.map((line, i) => {
                const l = line.toLowerCase()
                const tone =
                  l.includes('error') || l.includes('failed') || l.includes('crit')
                    ? 'text-rose-400'
                    : l.includes('warn')
                    ? 'text-amber-300'
                    : 'text-slate-300'
                const formatted = stripTimestamp(line)
                return (
                  <div
                    key={i}
                    className={`${wrapLines ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'} hover:bg-white/5 px-1 rounded ${tone}`}
                  >
                    {renderHighlighted(formatted)}
                  </div>
                )
              })
            )}
          </div>
        </div>
      </div>

      {/* Confirmation Modal (Systemd Service or Docker Container) */}
      {(confirmSvc || confirmContainer) && (
        <div className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4">
          <div className="aurora-overlay rounded-2xl w-full max-w-md p-5 space-y-4">
            <div className="flex items-start justify-between gap-2">
              <div>
                <h3 className="text-base font-bold text-[var(--text-primary)]">
                  {confirmContainer
                    ? L('Confirm Container Restart', 'Konfirmasi Restart Container')
                    : L('Confirm Service Restart', 'Konfirmasi Restart Layanan')}
                </h3>
                <p className="text-xs text-[var(--text-secondary)] mt-1">
                  {L(
                    'Executed safely via agent RPC and recorded in the Audit Trail.',
                    'Eksekusi dilakukan secara aman dan otomatis dicatat pada Riwayat Audit.'
                  )}
                </p>
              </div>
              <button
                onClick={() => {
                  setConfirmSvc(null)
                  setConfirmContainer(null)
                }}
                className="text-[var(--text-muted)] cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="aurora-elevated rounded-xl p-3.5 font-mono text-xs space-y-1">
              <div>
                <span className="text-[var(--text-muted)]">Server:</span>{' '}
                <span className="text-cyan-400 font-semibold">{activeId}</span>
              </div>
              <div>
                <span className="text-[var(--text-muted)]">
                  {confirmContainer ? 'Container:' : L('Service:', 'Layanan:')}
                </span>{' '}
                <span className="text-[var(--text-primary)] font-semibold">
                  {confirmContainer ? confirmContainer.name : confirmSvc?.unit}
                </span>
              </div>
              {confirmContainer && (
                <div>
                  <span className="text-[var(--text-muted)]">Image:</span>{' '}
                  <span className="text-[var(--text-secondary)]">{confirmContainer.image}</span>
                </div>
              )}
            </div>

            <div className="flex justify-end gap-2">
              <button
                onClick={() => {
                  setConfirmSvc(null)
                  setConfirmContainer(null)
                }}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                onClick={confirmContainer ? doRestartContainer : doRestartService}
                disabled={busy}
                className="px-4 py-2 rounded-xl text-xs font-semibold bg-amber-500 hover:bg-amber-400 text-slate-950 disabled:opacity-50 cursor-pointer"
              >
                {busy ? L('Restarting...', 'Memproses...') : L('Restart Now', 'Restart Sekarang')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
