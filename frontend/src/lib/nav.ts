import type { NavTab } from '../types'
import type { Lang } from './i18n'

export type NavGroupId = 'observe' | 'infrastructure' | 'finops' | 'operations'

export interface NavItemDef {
  id: NavTab
  group: NavGroupId
  groupLabel: string
  label: string
  shortLabel: string
  subtitle: string
}

export interface NavGroupDef {
  id: NavGroupId
  label: string
  items: NavItemDef[]
}

export function getNavGroups(lang: Lang): NavGroupDef[] {
  const L = (en: string, id: string) => (lang === 'id' ? id : en)
  return [
    {
      id: 'observe',
      label: L('OBSERVE', 'PEMANTAUAN'),
      items: [
        {
          id: 'pulse',
          group: 'observe',
          groupLabel: L('Observe', 'Pemantauan'),
          label: L('Overview', 'Ringkasan'),
          shortLabel: L('Overview', 'Ringkasan'),
          subtitle: L(
            'Fleet health score, server status, and recent activity',
            'Skor kesehatan, status server, dan aktivitas terkini'
          ),
        },
        {
          id: 'endpoints',
          group: 'observe',
          groupLabel: L('Observe', 'Pemantauan'),
          label: L('Endpoints & SSL', 'Endpoint & SSL'),
          shortLabel: L('Endpoints', 'Endpoint'),
          subtitle: L(
            'HTTPS endpoint latency (TTFB), uptime history, and TLS certificate expiry',
            'Latensi endpoint HTTPS (TTFB), uptime 24 jam, dan masa berlaku sertifikat TLS'
          ),
        },
        {
          id: 'network',
          group: 'observe',
          groupLabel: L('Observe', 'Pemantauan'),
          label: L('Network & Mesh', 'Jaringan & Koneksi'),
          shortLabel: L('Network', 'Jaringan'),
          subtitle: L(
            'Cross-region & edge RTT latency, VNIC traffic, and listening ports',
            'Latensi koneksi antar wilayah & edge, trafik VNIC, dan daftar port terbuka'
          ),
        },
      ],
    },
    {
      id: 'infrastructure',
      label: L('INFRASTRUCTURE', 'INFRASTRUKTUR'),
      items: [
        {
          id: 'compute',
          group: 'infrastructure',
          groupLabel: L('Infrastructure', 'Infrastruktur'),
          label: L('Compute & Processes', 'Komputasi & Proses'),
          shortLabel: L('Compute', 'Komputasi'),
          subtitle: L(
            'CPU & memory telemetry, per-core load, and active processes',
            'Telemetri CPU & memori, load per-core, dan daftar proses aktif'
          ),
        },
        {
          id: 'services',
          group: 'infrastructure',
          groupLabel: L('Infrastructure', 'Infrastruktur'),
          label: L('Services & Logs', 'Layanan & Log'),
          shortLabel: L('Services', 'Layanan'),
          subtitle: L(
            'Systemd service management and live journalctl log inspection',
            'Pengelolaan layanan systemd dan pemantauan log journalctl secara langsung'
          ),
        },
        {
          id: 'storage',
          group: 'infrastructure',
          groupLabel: L('Infrastructure', 'Infrastruktur'),
          label: L('Storage & Disk', 'Penyimpanan & Disk'),
          shortLabel: L('Storage', 'Disk'),
          subtitle: L(
            'Boot volume capacity, Disk I/O throughput, and directory breakdown',
            'Kapasitas volume boot, kecepatan I/O disk, dan rincian penggunaan direktori'
          ),
        },
      ],
    },
    {
      id: 'finops',
      label: L('BILLING & QUOTAS', 'BIAYA & KUOTA'),
      items: [
        {
          id: 'finops',
          group: 'finops',
          groupLabel: L('Billing & Quotas', 'Biaya & Kuota'),
          label: L('FinOps & Always Free', 'Tagihan & Always Free'),
          shortLabel: L('FinOps', 'Tagihan'),
          subtitle: L(
            '30-day OCI billing history, monthly free quotas, 7d idle protection, and email budget guards',
            'Riwayat tagihan OCI 30 hari, kuota bulanan, proteksi idle 7 hari, dan batas biaya email'
          ),
        },
      ],
    },
    {
      id: 'operations',
      label: L('OPERATIONS', 'OPERASIONAL'),
      items: [
        {
          id: 'runbooks',
          group: 'operations',
          groupLabel: L('Operations', 'Operasional'),
          label: L('Server Controls', 'Kontrol Server'),
          shortLabel: L('Controls', 'Kontrol'),
          subtitle: L(
            'One-click server controls, live execution console, and core daemon status',
            'Kontrol server satu klik, konsol eksekusi, dan status layanan inti'
          ),
        },
        {
          id: 'security',
          group: 'operations',
          groupLabel: L('Operations', 'Operasional'),
          label: L('Security & Audit', 'Keamanan & Audit'),
          shortLabel: L('Security', 'Keamanan'),
          subtitle: L(
            'Automated alerting rules, SSH & Fail2ban posture, and operator audit log',
            'Peringatan sistem, keamanan SSH & Fail2ban, serta riwayat audit operator'
          ),
        },
        {
          id: 'settings',
          group: 'operations',
          groupLabel: L('Operations', 'Operasional'),
          label: L('Settings', 'Pengaturan'),
          shortLabel: L('Settings', 'Pengaturan'),
          subtitle: L(
            'Branding, password, alert thresholds, PWA push notifications, backups & diagnostics',
            'Branding, kata sandi, ambang peringatan, notifikasi push PWA, backup & diagnostik'
          ),
        },
      ],
    },
  ]
}

export function getNavMeta(tab: NavTab, lang: Lang): NavItemDef {
  const all = getNavGroups(lang).flatMap((g) => g.items)
  return all.find((i) => i.id === tab) ?? all[0]
}
