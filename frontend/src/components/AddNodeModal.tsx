import React, { useEffect, useRef, useState } from 'react'
import { Check, CheckCircle2, Copy, PlusCircle, Radio, Server, Terminal, X } from 'lucide-react'
import type { OverviewNode } from '../types'
import { api } from '../lib/api'
import { useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'

interface AddNodeModalProps {
  open: boolean
  nodes?: OverviewNode[]
  onClose: () => void
  onServerConnected?: (node: OverviewNode) => void
}

export const AddNodeModal: React.FC<AddNodeModalProps> = ({
  open,
  nodes = [],
  onClose,
  onServerConnected,
}) => {
  const { L } = useI18n()
  const { maskCommand, maskURL } = usePrivacy()
  const [nodeId, setNodeId] = useState('')
  const [installMethod, setInstallMethod] = useState<'native' | 'docker'>('native')
  const [baseCmd, setBaseCmd] = useState('')
  const [hubWs, setHubWs] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)
  const [connectedNode, setConnectedNode] = useState<OverviewNode | null>(null)
  const initialIdsRef = useRef<Set<string>>(new Set())
  const notifiedIdsRef = useRef<Set<string>>(new Set())

  useEffect(() => {
    if (!open) {
      setConnectedNode(null)
      return
    }
    // Snapshot currently registered servers when modal opens so we can detect any newly connected server live via SSE
    initialIdsRef.current = new Set(nodes.map((n) => n.id))
    notifiedIdsRef.current = new Set()
    setConnectedNode(null)
    setLoading(true)
    setError('')
    api
      .agentCommand()
      .then((res) => {
        setBaseCmd(res.command)
        setHubWs(res.hub_ws_url)
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'Failed to load command'))
      .finally(() => setLoading(false))
  }, [open])

  // Watch live SSE node updates while modal is open and surface an immediate success banner when a new server joins
  useEffect(() => {
    if (!open) return
    const newlyJoined = nodes.find(
      (n) => !initialIdsRef.current.has(n.id) && (n.status === 'online' || n.live?.connected)
    )
    if (newlyJoined && !notifiedIdsRef.current.has(newlyJoined.id)) {
      notifiedIdsRef.current.add(newlyJoined.id)
      setConnectedNode(newlyJoined)
      onServerConnected?.(newlyJoined)
    }
  }, [open, nodes, onServerConnected])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  const customId = nodeId.trim().replace(/[^a-zA-Z0-9._-]/g, '-')
  const nativeBase = baseCmd.replace(/\s+--node-id\s+\S+/, '')
  const nativeCmd = customId ? `${nativeBase} --node-id ${customId}` : nativeBase
  const tokenMatch = baseCmd.match(/--token\s+"([^"]+)"/)
  const extractedToken = tokenMatch ? tokenMatch[1] : '<YOUR_AGENT_TOKEN>'
  const dockerNodeEnv = customId ? ` NODE_ID="${customId}"` : ''
  const dockerCmd = hubWs
    ? `curl -fsSLO https://raw.githubusercontent.com/whxxyu/OCI-MonitorAnything/main/docker-compose.agent.yml && HUB_WS_URL="${hubWs}" AGENT_TOKEN="${extractedToken}"${dockerNodeEnv} docker compose -f docker-compose.agent.yml up -d`
    : ''
  const finalCmd = installMethod === 'docker' ? dockerCmd : nativeCmd
  const isInsecureWS = hubWs.startsWith('ws://')

  const copyCmd = async () => {
    if (!finalCmd) return
    try {
      await navigator.clipboard.writeText(finalCmd)
      setCopied(true)
      setTimeout(() => setCopied(false), 1800)
    } catch {
      // ignore clipboard errors
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/70 backdrop-blur-sm"
      onClick={onClose}
    >
      <div
        className="aurora-overlay rounded-2xl w-full max-w-xl p-5 sm:p-6 space-y-4"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <div className="h-9 w-9 rounded-xl aurora-elevated flex items-center justify-center text-cyan-400">
              <PlusCircle className="h-5 w-5" />
            </div>
            <div>
              <h3 className="text-sm font-bold text-[var(--text-primary)]">
                {L('Add Another OCI Server', 'Tambah Server OCI Baru')}
              </h3>
              <p className="text-xs text-[var(--text-muted)]">
                {L(
                  'Connect a 2nd, 3rd, or Nth Oracle Cloud VPS to this Hub in 10 seconds.',
                  'Hubungkan VPS Oracle Cloud ke-2, ke-3, atau ke-N ke Hub ini dalam 10 detik.'
                )}
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 rounded-lg aurora-elevated text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Live connection detection banner */}
        {connectedNode ? (
          <div className="rounded-xl p-3.5 bg-emerald-500/12 border border-emerald-500/35 flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-start gap-2.5 min-w-0">
              <CheckCircle2 className="h-5 w-5 text-emerald-400 shrink-0 mt-0.5" />
              <div className="min-w-0">
                <div className="text-xs font-bold text-emerald-300">
                  {L(
                    `Server "${connectedNode.id}" connected successfully!`,
                    `Server "${connectedNode.id}" berhasil terhubung!`
                  )}
                </div>
                <div className="text-[11px] font-mono text-emerald-200/80 mt-0.5 truncate">
                  {connectedNode.region || 'OCI'} · {connectedNode.shape || connectedNode.arch || 'online'}
                </div>
              </div>
            </div>
            <button
              onClick={onClose}
              className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-emerald-500 hover:bg-emerald-400 text-slate-950 cursor-pointer shrink-0"
            >
              {L('Done', 'Selesai')}
            </button>
          </div>
        ) : (
          <div className="rounded-xl px-3.5 py-2 aurora-elevated flex items-center gap-2 text-[11px] font-mono text-[var(--text-muted)]">
            <Radio className="h-3.5 w-3.5 text-cyan-400 animate-pulse shrink-0" />
            <span>
              {L(
                'Listening live — this dialog will notify you as soon as the new server connects.',
                'Memantau langsung — notifikasi akan muncul otomatis begitu server baru terhubung.'
              )}
            </span>
          </div>
        )}

        <div className="space-y-2">
          <label className="text-xs font-medium text-[var(--text-secondary)] flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5">
              <Server className="h-3.5 w-3.5 text-cyan-400" />
              {L('Server Name (Optional)', 'Nama Server (Opsional)')}
            </span>
            <span className="text-[10.5px] font-mono text-[var(--text-muted)]">
              {customId ? L('Custom override', 'Nama khusus') : L('Auto · Hostname', 'Otomatis · Hostname')}
            </span>
          </label>
          <input
            value={nodeId}
            onChange={(e) => setNodeId(e.target.value)}
            placeholder={L('Leave empty to auto-detect server hostname', 'Kosongkan agar otomatis pakai hostname server')}
            className="w-full px-3.5 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-cyan-500"
          />
        </div>

        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <span className="text-xs font-medium text-[var(--text-secondary)] inline-flex items-center gap-1.5">
                <Terminal className="h-3.5 w-3.5 text-sky-400" />
                {L('Install Method', 'Metode Pasang')}
              </span>
              <div className="inline-flex p-0.5 rounded-lg aurora-elevated">
                <button
                  type="button"
                  onClick={() => setInstallMethod('native')}
                  className={`px-2 py-0.5 rounded-md text-[11px] font-mono cursor-pointer transition-colors ${
                    installMethod === 'native' ? 'seg-active' : 'border border-transparent text-[var(--text-muted)]'
                  }`}
                >
                  Native
                </button>
                <button
                  type="button"
                  onClick={() => setInstallMethod('docker')}
                  className={`px-2 py-0.5 rounded-md text-[11px] font-mono cursor-pointer transition-colors ${
                    installMethod === 'docker' ? 'seg-active' : 'border border-transparent text-[var(--text-muted)]'
                  }`}
                >
                  Docker
                </button>
              </div>
            </div>
            <button
              onClick={copyCmd}
              disabled={!finalCmd}
              className="px-2.5 py-1 rounded-lg text-[11px] font-mono aurora-btn-primary inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
            >
              {copied ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
              {copied ? L('Copied!', 'Tersalin!') : L('Copy Command', 'Salin Perintah')}
            </button>
          </div>

          <div className="aurora-elevated rounded-xl p-3.5 font-mono text-[11px] leading-relaxed text-cyan-300 break-all select-all">
            {loading
              ? L('Generating agent install command...', 'Menyiapkan perintah instalasi agen...')
              : error
              ? error
              : maskCommand(finalCmd)}
          </div>

          {isInsecureWS && (
            <div className="rounded-xl px-3 py-2 text-[11px] bg-amber-500/10 border border-amber-500/25 text-amber-300 leading-relaxed">
              {L(
                'Security tip: Hub is currently using unencrypted ws://. Set PORTAL_URL=https://your-domain on the Hub so remote servers connect over encrypted wss://.',
                'Tips keamanan: Hub saat ini masih memakai ws:// tanpa enkripsi. Isi PORTAL_URL=https://domain-anda di Hub agar server remote terhubung lewat wss:// terenkripsi.'
              )}
            </div>
          )}
        </div>

        <div className="text-[11px] text-[var(--text-muted)] space-y-1 pt-2 border-t border-[var(--border-subtle)]">
          <p>
            • {L('Hub WebSocket endpoint:', 'Endpoint WebSocket Hub:')}{' '}
            <code className="text-[var(--text-secondary)]">{maskURL(hubWs)}</code>
          </p>
          <p>
            •{' '}
            {L(
              'Once started, the new server automatically appears across Overview, Compute, Storage, Network, FinOps, and Telegram Bot.',
              'Setelah berjalan, server baru otomatis muncul di Ringkasan, Komputasi, Penyimpanan, Jaringan, Tagihan, dan Bot Telegram.'
            )}
          </p>
        </div>
      </div>
    </div>
  )
}
