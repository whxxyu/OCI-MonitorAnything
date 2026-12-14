import React, { useEffect, useState } from 'react'
import {
  Activity,
  Cloud,
  Command,
  Cpu,
  Globe,
  HardDrive,
  Network,
  RefreshCw,
  Search,
  Send,
  Settings,
  Shield,
  Terminal,
  Wrench,
  X,
} from 'lucide-react'
import type { NavTab, OverviewNode } from '../types'
import { shortCity, useI18n } from '../lib/i18n'

interface CommandItem {
  id: string
  group: string
  label: string
  hint: string
  icon: React.ReactNode
  run: () => void
}

interface CommandPaletteProps {
  open: boolean
  nodes: OverviewNode[]
  botUsername?: string
  onClose: () => void
  onNavigate: (tab: NavTab) => void
  onOpenNode: (target: 'compute' | 'services' | 'storage', nodeId: string) => void
  onRunAction: (action: 'digest' | 'sync_all' | 'probe_all') => void
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({
  open,
  nodes,
  botUsername,
  onClose,
  onNavigate,
  onOpenNode,
  onRunAction,
}) => {
  const { lang, L } = useI18n()
  const [query, setQuery] = useState('')

  useEffect(() => {
    if (!open) setQuery('')
  }, [open])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && open) onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  const items: CommandItem[] = [
    {
      id: 'nav-pulse',
      group: L('Observe', 'Pemantauan'),
      label: L('Overview — Health Score & Fleet Status', 'Ringkasan — Skor Kesehatan & Status Server'),
      hint: L('Observe', 'Pemantauan'),
      icon: <Activity className="h-4 w-4 text-cyan-400" />,
      run: () => onNavigate('pulse'),
    },
    {
      id: 'nav-endpoints',
      group: L('Observe', 'Pemantauan'),
      label: L('Endpoints & SSL — Latency & TLS Certificates', 'Endpoint & SSL — Latensi & Sertifikat TLS'),
      hint: L('Observe', 'Pemantauan'),
      icon: <Globe className="h-4 w-4 text-sky-400" />,
      run: () => onNavigate('endpoints'),
    },
    {
      id: 'nav-network',
      group: L('Observe', 'Pemantauan'),
      label: L('Network & Mesh — RTT Latency & Open Ports', 'Jaringan & Koneksi — Latensi RTT & Daftar Port'),
      hint: L('Observe', 'Pemantauan'),
      icon: <Network className="h-4 w-4 text-cyan-400" />,
      run: () => onNavigate('network'),
    },
    {
      id: 'nav-compute',
      group: L('Infrastructure', 'Infrastruktur'),
      label: L('Compute & Processes — CPU, RAM, Cores & Processes', 'Komputasi & Proses — CPU, RAM, Core & Proses Aktif'),
      hint: L('Infrastructure', 'Infrastruktur'),
      icon: <Cpu className="h-4 w-4 text-sky-400" />,
      run: () => onNavigate('compute'),
    },
    {
      id: 'nav-services',
      group: L('Infrastructure', 'Infrastruktur'),
      label: L('Services & Logs — Systemd Units & Journalctl', 'Layanan & Log — Unit Systemd & Log Journalctl'),
      hint: L('Infrastructure', 'Infrastruktur'),
      icon: <Terminal className="h-4 w-4 text-cyan-400" />,
      run: () => onNavigate('services'),
    },
    {
      id: 'nav-storage',
      group: L('Infrastructure', 'Infrastruktur'),
      label: L('Storage & Disk — Volumes, Disk I/O & Folders', 'Penyimpanan & Disk — Volume, Disk I/O & Direktori'),
      hint: L('Infrastructure', 'Infrastruktur'),
      icon: <HardDrive className="h-4 w-4 text-slate-300" />,
      run: () => onNavigate('storage'),
    },
    {
      id: 'nav-finops',
      group: L('Billing & Quotas', 'Biaya & Kuota'),
      label: L('FinOps & Always Free — 30d Billing, Quotas & Budget Guard', 'Tagihan & Always Free — Riwayat 30 Hari, Kuota & Batas Biaya'),
      hint: L('Billing', 'Biaya'),
      icon: <Cloud className="h-4 w-4 text-sky-400" />,
      run: () => onNavigate('finops'),
    },
    {
      id: 'nav-runbooks',
      group: L('Operations', 'Operasional'),
      label: L('Server Controls — One-Click Actions & Daemons', 'Kontrol Server — Aksi Satu Klik & Layanan Inti'),
      hint: L('Operations', 'Operasional'),
      icon: <Wrench className="h-4 w-4 text-cyan-400" />,
      run: () => onNavigate('runbooks'),
    },
    {
      id: 'nav-security',
      group: L('Operations', 'Operasional'),
      label: L('Security & Audit — Alerts, SSH, Fail2ban & Audit Log', 'Keamanan & Audit — Peringatan, SSH, Fail2ban & Riwayat Audit'),
      hint: L('Operations', 'Operasional'),
      icon: <Shield className="h-4 w-4 text-amber-400" />,
      run: () => onNavigate('security'),
    },
    {
      id: 'nav-settings',
      group: L('Operations', 'Operasional'),
      label: L('Settings — Password, Alert Rules, Webhooks, Web Push & Backup', 'Pengaturan — Kata Sandi, Batas Alert, Webhook, Web Push & Backup'),
      hint: L('Operations', 'Operasional'),
      icon: <Settings className="h-4 w-4 text-sky-400" />,
      run: () => onNavigate('settings'),
    },
    // Dynamic shortcuts for all connected nodes (1..N)
    ...nodes.flatMap((n) => {
      const city = shortCity(n.region, lang)
      const locTag = city ? ` (${city})` : ''
      return [
        {
          id: `node-logs-${n.id}`,
          group: L('Node Shortcuts', 'Pintasan Server'),
          label: L(`Open Live Logs — ${n.id}${locTag}`, `Buka Log Langsung — ${n.id}${locTag}`),
          hint: 'journalctl',
          icon: <Terminal className="h-4 w-4 text-cyan-400" />,
          run: () => onOpenNode('services', n.id),
        },
        {
          id: `node-disk-${n.id}`,
          group: L('Node Shortcuts', 'Pintasan Server'),
          label: L(`Disk Breakdown — ${n.id}${locTag}`, `Rincian Penyimpanan — ${n.id}${locTag}`),
          hint: 'disk',
          icon: <HardDrive className="h-4 w-4 text-slate-300" />,
          run: () => onOpenNode('storage', n.id),
        },
      ]
    }),
    {
      id: 'act-digest',
      group: L('Quick Actions', 'Aksi Cepat'),
      label: L('Send Fleet Digest to Telegram', 'Kirim Laporan Ringkasan ke Telegram'),
      hint: botUsername ? `@${botUsername}` : 'Telegram',
      icon: <Send className="h-4 w-4 text-cyan-400" />,
      run: () => onRunAction('digest'),
    },
    {
      id: 'act-sync',
      group: L('Quick Actions', 'Aksi Cepat'),
      label: L('Sync OCI Billing & Quotas (All Nodes)', 'Sinkronkan Tagihan & Kuota OCI (Semua Server)'),
      hint: 'OCI Usage API',
      icon: <RefreshCw className="h-4 w-4 text-sky-400" />,
      run: () => onRunAction('sync_all'),
    },
    {
      id: 'act-probe',
      group: L('Quick Actions', 'Aksi Cepat'),
      label: L('Run All Endpoint & SSL Checks Now', 'Periksa Semua Endpoint & SSL Sekarang'),
      hint: 'HTTPS + TLS',
      icon: <Globe className="h-4 w-4 text-sky-400" />,
      run: () => onRunAction('probe_all'),
    },
  ]

  const q = query.trim().toLowerCase()
  const filtered = items.filter(
    (it) =>
      !q ||
      it.label.toLowerCase().includes(q) ||
      it.group.toLowerCase().includes(q) ||
      it.hint.toLowerCase().includes(q)
  )

  return (
    <div
      className="fixed inset-0 z-50 bg-black/70 flex items-start justify-center pt-[12vh] px-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-lg aurora-overlay rounded-2xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center gap-3">
          <Search className="h-4 w-4 text-[var(--text-muted)] shrink-0" />
          <input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={L('Search modules, servers, logs, or actions...', 'Cari modul, server, log, atau aksi perawatan...')}
            className="flex-1 bg-transparent text-sm text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:outline-none"
          />
          <button
            onClick={onClose}
            className="p-1 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="max-h-80 overflow-y-auto p-2 space-y-1">
          {filtered.length === 0 ? (
            <div className="py-8 text-center text-xs font-mono text-[var(--text-muted)]">
              {L('No matching commands found.', 'Tidak ada perintah yang cocok.')}
            </div>
          ) : (
            filtered.map((item) => (
              <button
                key={item.id}
                onClick={() => {
                  item.run()
                  onClose()
                }}
                className="w-full px-3 py-2.5 rounded-xl flex items-center justify-between gap-3 text-left hover-row cursor-pointer"
              >
                <div className="flex items-center gap-3 min-w-0">
                  <span className="shrink-0">{item.icon}</span>
                  <div className="min-w-0">
                    <div className="text-xs sm:text-sm font-medium text-[var(--text-primary)] truncate">
                      {item.label}
                    </div>
                    <div className="text-[10.5px] font-mono text-[var(--text-muted)]">
                      {item.group}
                    </div>
                  </div>
                </div>
                <span className="text-[11px] font-mono text-[var(--text-muted)] shrink-0">
                  {item.hint}
                </span>
              </button>
            ))
          )}
        </div>

        <div className="px-4 py-2 border-t border-[var(--border-subtle)] flex items-center justify-between text-[10.5px] font-mono text-[var(--text-muted)]">
          <span className="inline-flex items-center gap-1">
            <Command className="h-3 w-3" /> {L('K to quick open', 'K untuk membuka cepat')}
          </span>
          <span>{L('ESC to close', 'ESC tutup')}</span>
        </div>
      </div>
    </div>
  )
}
