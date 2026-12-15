import React, { useEffect, useRef, useState } from 'react'
import {
  Bell,
  BellOff,
  Check,
  CheckCircle2,
  ClipboardCopy,
  Database,
  Download,
  ExternalLink,
  FileJson,
  KeyRound,
  Plus,
  RefreshCw,
  Save,
  Send,
  Settings,
  Shield,
  Sliders,
  Sparkles,
  Trash2,
  Upload,
  Webhook,
} from 'lucide-react'
import type { AppConfigPublic, HubSettingsPayload, NavTab, WebhookConfig } from '../types'
import { api } from '../lib/api'
import { useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'

interface SettingsViewProps {
  appConfig: AppConfigPublic | null
  onRefreshConfig: () => Promise<void>
  onUpdated: () => Promise<void>
  onNavigate: (tab: NavTab) => void
  onNotify: (msg: string) => void
  onOpenUpgrade?: () => void
}

const PRESET_TIMEZONES = [
  'UTC',
  'Asia/Jakarta',
  'Asia/Makassar',
  'Asia/Jayapura',
  'Asia/Singapore',
  'Asia/Tokyo',
  'Asia/Seoul',
  'Europe/London',
  'Europe/Berlin',
  'America/New_York',
  'America/Los_Angeles',
]

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4)
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/')
  const rawData = window.atob(base64)
  const buffer = new ArrayBuffer(rawData.length)
  const outputArray = new Uint8Array(buffer)
  for (let i = 0; i < rawData.length; ++i) {
    outputArray[i] = rawData.charCodeAt(i)
  }
  return outputArray
}

function arrayBufferToBase64Url(buf: ArrayBuffer | null): string {
  if (!buf) return ''
  const bytes = new Uint8Array(buf)
  let str = ''
  for (let i = 0; i < bytes.byteLength; i++) {
    str += String.fromCharCode(bytes[i])
  }
  return window.btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export const SettingsView: React.FC<SettingsViewProps> = ({
  appConfig,
  onRefreshConfig,
  onUpdated,
  onNavigate,
  onNotify,
  onOpenUpgrade,
}) => {
  const { setLang, L } = useI18n()
  const { maskURL } = usePrivacy()
  const [settings, setSettings] = useState<HubSettingsPayload | null>(null)
  const [loading, setLoading] = useState(true)

  // General form
  const [appName, setAppName] = useState('OCI-MonitorAnything')
  const [defaultLang, setDefaultLang] = useState<'en' | 'id'>('en')
  const [timezone, setTimezone] = useState('UTC')
  const [digestEnabled, setDigestEnabled] = useState(true)
  const [digestHour, setDigestHour] = useState(8)
  const [savingGeneral, setSavingGeneral] = useState(false)

  // Alert Rules form
  const [ramWarn, setRamWarn] = useState(90)
  const [ramCrit, setRamCrit] = useState(95)
  const [diskWarn, setDiskWarn] = useState(85)
  const [diskCrit, setDiskCrit] = useState(93)
  const [sslDays, setSslDays] = useState(14)
  const [sshAlert, setSshAlert] = useState(true)
  const [savingThresholds, setSavingThresholds] = useState(false)

  // Webhooks state
  const [webhooks, setWebhooks] = useState<WebhookConfig[]>([])
  const [showAddHook, setShowAddHook] = useState(false)
  const [hookName, setHookName] = useState('')
  const [hookProvider, setHookProvider] = useState<'discord' | 'slack' | 'ntfy' | 'generic'>('discord')
  const [hookURL, setHookURL] = useState('')
  const [hookSaving, setHookSaving] = useState(false)
  const [testingHookId, setTestingHookId] = useState<number | null>(null)

  // Password form
  const [curPass, setCurPass] = useState('')
  const [newPass, setNewPass] = useState('')
  const [confirmPass, setConfirmPass] = useState('')
  const [totpCode, setTotpCode] = useState('')
  const [savingPass, setSavingPass] = useState(false)

  // Notification channels
  const [tgBusy, setTgBusy] = useState(false)
  const [pushSupportedBrowser, setPushSupportedBrowser] = useState(false)
  const [pushSubscribed, setPushSubscribed] = useState(false)
  const [pushSubsCount, setPushSubsCount] = useState(0)
  const [pushBusy, setPushBusy] = useState(false)
  const [pushTestBusy, setPushTestBusy] = useState(false)

  // System / Update / Diagnostic
  const [checkingUpdate, setCheckingUpdate] = useState(false)
  const [updateState, setUpdateState] = useState<{
    latest?: string
    latestCommit?: string
    available?: boolean
    kind?: 'version' | 'patch' | ''
    patchCommits?: number
    releaseUrl?: string
    disabled?: boolean
  }>({})
  const [diagReport, setDiagReport] = useState('')
  const [diagCopied, setDiagCopied] = useState(false)
  const [diagBusy, setDiagBusy] = useState(false)
  const [importBusy, setImportBusy] = useState(false)
  const fileInputRef = useRef<HTMLInputElement | null>(null)

  const demoMode = Boolean(settings?.demo_mode ?? appConfig?.demo_mode)

  const loadSettings = async () => {
    setLoading(true)
    try {
      const s = await api.settings()
      setSettings(s)
      setAppName(s.app_name || 'OCI-MonitorAnything')
      setDefaultLang(s.default_lang === 'id' ? 'id' : 'en')
      setTimezone(s.timezone || 'UTC')
      setDigestEnabled(Boolean(s.daily_digest_enabled))
      setDigestHour(s.daily_digest_hour ?? 8)
      setRamWarn(Math.round(s.alert_ram_warn ?? 90))
      setRamCrit(Math.round(s.alert_ram_crit ?? 95))
      setDiskWarn(Math.round(s.alert_disk_warn ?? 85))
      setDiskCrit(Math.round(s.alert_disk_crit ?? 93))
      setSslDays(s.alert_ssl_days ?? 14)
      setSshAlert(s.alert_ssh_login !== false)
      setPushSubsCount(s.push_subscriptions ?? 0)
      try {
        const w = await api.webhooks()
        setWebhooks(w.webhooks || [])
      } catch {
        // ignore
      }
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to load settings', 'Gagal memuat pengaturan'))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    loadSettings()
    const supported =
      typeof window !== 'undefined' &&
      'serviceWorker' in navigator &&
      'PushManager' in window &&
      'Notification' in window &&
      window.isSecureContext
    setPushSupportedBrowser(supported)
    if (supported) {
      navigator.serviceWorker.ready
        .then((reg) => reg.pushManager.getSubscription())
        .then((sub) => setPushSubscribed(Boolean(sub)))
        .catch(() => {})
    }
  }, [])

  useEffect(() => {
    if (appConfig) {
      setUpdateState({
        latest: appConfig.latest_version,
        latestCommit: appConfig.latest_commit,
        available: appConfig.update_available,
        kind: appConfig.update_kind,
        patchCommits: appConfig.patch_commits,
        releaseUrl: appConfig.release_url,
      })
    }
  }, [appConfig])

  const saveGeneral = async (e: React.FormEvent) => {
    e.preventDefault()
    setSavingGeneral(true)
    try {
      const res = await api.updateSettings({
        app_name: appName.trim(),
        lang: defaultLang,
        timezone: timezone.trim(),
        daily_digest_enabled: digestEnabled,
        daily_digest_hour: digestHour,
      })
      if (!res.simulated) {
        setLang(defaultLang)
      }
      await onRefreshConfig()
      onNotify(res.message || L('General settings saved.', 'Pengaturan umum berhasil disimpan.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to save settings', 'Gagal menyimpan pengaturan'))
    } finally {
      setSavingGeneral(false)
    }
  }

  const saveThresholds = async (e: React.FormEvent) => {
    e.preventDefault()
    setSavingThresholds(true)
    try {
      const res = await api.updateSettings({
        alert_ram_warn: ramWarn,
        alert_ram_crit: ramCrit,
        alert_disk_warn: diskWarn,
        alert_disk_crit: diskCrit,
        alert_ssl_days: sslDays,
        alert_ssh_login: sshAlert,
      })
      setRamWarn(Math.round(res.alert_ram_warn ?? ramWarn))
      setRamCrit(Math.round(res.alert_ram_crit ?? ramCrit))
      setDiskWarn(Math.round(res.alert_disk_warn ?? diskWarn))
      setDiskCrit(Math.round(res.alert_disk_crit ?? diskCrit))
      setSslDays(res.alert_ssl_days ?? sslDays)
      if (typeof res.alert_ssh_login === 'boolean') setSshAlert(res.alert_ssh_login)
      onNotify(res.message || L('Alert rules updated.', 'Pengaturan alert berhasil disimpan.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to update alert rules', 'Gagal menyimpan batas alert'))
    } finally {
      setSavingThresholds(false)
    }
  }

  const addWebhook = async (e: React.FormEvent) => {
    e.preventDefault()
    setHookSaving(true)
    try {
      const res = await api.createWebhook({
        name: hookName.trim(),
        provider: hookProvider,
        url: hookURL.trim(),
      })
      setHookName('')
      setHookURL('')
      setShowAddHook(false)
      const w = await api.webhooks()
      setWebhooks(w.webhooks || [])
      onNotify(res.message || L('Webhook channel added.', 'Saluran webhook berhasil ditambahkan.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to add webhook', 'Gagal menambahkan webhook'))
    } finally {
      setHookSaving(false)
    }
  }

  const removeWebhook = async (id: number) => {
    try {
      const res = await api.deleteWebhook(id)
      const w = await api.webhooks()
      setWebhooks(w.webhooks || [])
      onNotify(res.message || L('Webhook removed.', 'Webhook berhasil dihapus.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to remove webhook', 'Gagal menghapus webhook'))
    }
  }

  const testWebhook = async (id: number) => {
    setTestingHookId(id)
    try {
      const res = await api.testWebhook(id)
      onNotify(res.message || L('Webhook test delivered.', 'Pesan uji webhook terkirim.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Webhook test failed', 'Uji webhook gagal'))
    } finally {
      setTestingHookId(null)
    }
  }

  const submitPassword = async (e: React.FormEvent) => {
    e.preventDefault()
    if (newPass.length < 8) {
      onNotify(L('New password must be at least 8 characters.', 'Kata sandi baru minimal 8 karakter.'))
      return
    }
    if (newPass !== confirmPass) {
      onNotify(L('New password and confirmation do not match.', 'Kata sandi baru dan konfirmasi tidak cocok.'))
      return
    }
    setSavingPass(true)
    try {
      const res = await api.changePassword({
        current_password: curPass,
        new_password: newPass,
        ...(totpCode.trim() ? { totp_code: totpCode.trim() } : {}),
      })
      setCurPass('')
      setNewPass('')
      setConfirmPass('')
      setTotpCode('')
      await loadSettings()
      onNotify(res.message || L('Password updated.', 'Kata sandi berhasil diperbarui.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Password update failed', 'Gagal memperbarui kata sandi'))
    } finally {
      setSavingPass(false)
    }
  }

  const handleToggleWebPush = async () => {
    setPushBusy(true)
    try {
      if (demoMode) {
        const res = pushSubscribed
          ? await api.pushUnsubscribe('https://demo.invalid/sub')
          : await api.pushSubscribe({ endpoint: 'https://demo.invalid/sub', keys: { p256dh: '', auth: '' } })
        setPushSubscribed(!pushSubscribed)
        onNotify(
          (res as { message?: string }).message ||
            L('Demo mode: browser push toggle simulated.', 'Mode demo: tombol push browser disimulasikan.')
        )
        return
      }
      if (!pushSupportedBrowser) {
        onNotify(
          L(
            'Web Push requires HTTPS and a browser with Service Worker + Push API support.',
            'Web Push memerlukan HTTPS dan browser yang mendukung Service Worker + Push API.'
          )
        )
        return
      }
      const reg = await navigator.serviceWorker.ready
      const existing = await reg.pushManager.getSubscription()
      if (existing) {
        await api.pushUnsubscribe(existing.endpoint).catch(() => {})
        await existing.unsubscribe()
        setPushSubscribed(false)
        setPushSubsCount((c) => Math.max(0, c - 1))
        onNotify(L('Browser push notifications disabled on this device.', 'Notifikasi push browser dinonaktifkan di perangkat ini.'))
        return
      }

      const perm = await Notification.requestPermission()
      if (perm !== 'granted') {
        onNotify(L('Browser notification permission was denied.', 'Izin notifikasi browser ditolak.'))
        return
      }

      const vapid = await api.pushVapidKey()
      if (!vapid.enabled || !vapid.public_key) {
        onNotify(L('VAPID key unavailable on Hub.', 'Kunci VAPID tidak tersedia di Hub.'))
        return
      }

      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(vapid.public_key),
      })
      const p256dh = arrayBufferToBase64Url(sub.getKey('p256dh'))
      const auth = arrayBufferToBase64Url(sub.getKey('auth'))
      const res = await api.pushSubscribe({
        endpoint: sub.endpoint,
        keys: { p256dh, auth },
      })
      setPushSubscribed(true)
      if (typeof res.subscriptions === 'number') setPushSubsCount(res.subscriptions)
      onNotify(res.message || L('Browser push notifications enabled!', 'Notifikasi push browser aktif!'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Web Push action failed', 'Gagal mengatur Web Push'))
    } finally {
      setPushBusy(false)
    }
  }

  const handleTestPush = async () => {
    setPushTestBusy(true)
    try {
      const res = await api.pushTest()
      onNotify(res.message || L('Test push sent.', 'Notifikasi uji terkirim.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Test push failed', 'Uji push gagal'))
    } finally {
      setPushTestBusy(false)
    }
  }

  const handleTestTelegram = async () => {
    setTgBusy(true)
    try {
      const res = await api.testTelegram()
      onNotify(res.message || L('Test alert sent to Telegram.', 'Pesan uji berhasil dikirim ke Telegram.'))
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Telegram test failed', 'Uji Telegram gagal'))
    } finally {
      setTgBusy(false)
    }
  }

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true)
    try {
      const res = await api.systemUpdate(true)
      setUpdateState({
        latest: res.latest_version,
        latestCommit: res.latest_commit,
        available: res.update_available,
        kind: res.update_kind,
        patchCommits: res.patch_commits,
        releaseUrl: res.release_url,
        disabled: res.check_disabled,
      })
      await onRefreshConfig()
      if (res.check_disabled) {
        onNotify(L('Update check is disabled in demo/offline mode.', 'Pemeriksaan pembaruan dinonaktifkan pada mode demo/offline.'))
      } else if (res.update_available && res.update_kind === 'patch' && res.latest_version) {
        const meta = [
          res.latest_commit,
          res.patch_commits ? L(`+${res.patch_commits} commits`, `+${res.patch_commits} perbaikan`) : '',
        ]
          .filter(Boolean)
          .join(' · ')
        onNotify(
          L(
            `Patch update for v${res.latest_version}${meta ? ` (${meta})` : ''} is available!`,
            `Pembaruan patch v${res.latest_version}${meta ? ` (${meta})` : ''} tersedia!`
          )
        )
      } else if (res.update_available && res.latest_version) {
        onNotify(L(`New version v${res.latest_version} is available!`, `Versi baru v${res.latest_version} tersedia!`))
      } else {
        const curLabel = `v${res.current_version}${res.commit ? ` (${res.commit})` : ''}`
        onNotify(L(`You are running the latest build (${curLabel}).`, `Anda sudah menggunakan versi terbaru (${curLabel}).`))
      }
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Update check failed', 'Gagal memeriksa pembaruan'))
    } finally {
      setCheckingUpdate(false)
    }
  }

  const handleCopyDiagnostic = async () => {
    setDiagBusy(true)
    try {
      const res = await api.systemDiagnostic()
      setDiagReport(res.report)
      await navigator.clipboard?.writeText(res.report)
      setDiagCopied(true)
      setTimeout(() => setDiagCopied(false), 2000)
      onNotify(
        L(
          'Sanitized diagnostic bundle copied (0 IPs, 0 OCIDs, 0 URLs). Safe for GitHub Issues.',
          'Laporan diagnostik bersih disalin (0 IP, 0 OCID, 0 URL). Aman ditempel di GitHub Issues.'
        )
      )
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Failed to generate diagnostic bundle', 'Gagal membuat laporan diagnostik'))
    } finally {
      setDiagBusy(false)
    }
  }

  const handleImportFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setImportBusy(true)
    try {
      const text = await file.text()
      const parsed = JSON.parse(text)
      const res = await api.systemImport(parsed)
      await loadSettings()
      await onRefreshConfig()
      await onUpdated()
      onNotify(
        res.message ||
          L(
            `Imported config (${res.imported_probes} new endpoints added).`,
            `Konfigurasi berhasil diimpor (${res.imported_probes} endpoint baru ditambahkan).`
          )
      )
    } catch (err) {
      onNotify(err instanceof Error ? err.message : L('Config import failed', 'Impor konfigurasi gagal'))
    } finally {
      setImportBusy(false)
    }
  }

  const versionLabel = appConfig?.version
    ? `v${appConfig.version.replace(/^v/, '')}${appConfig.commit ? ` (${appConfig.commit})` : ''}`
    : 'v1.0.0'

  const tzOptions = PRESET_TIMEZONES.includes(timezone) ? PRESET_TIMEZONES : [timezone, ...PRESET_TIMEZONES]

  if (loading && !settings) {
    return (
      <div className="py-16 text-center font-mono text-xs text-[var(--text-muted)]">
        {L('Loading control plane settings...', 'Memuat pengaturan panel kontrol...')}
      </div>
    )
  }

  return (
    <div className="space-y-5">
      {demoMode && (
        <div className="rounded-xl px-4 py-3 bg-amber-500/10 border border-amber-500/30 text-xs font-mono text-amber-300 flex items-center justify-between gap-3">
          <span>
            {L(
              'Public Demo Sandbox — Changes in Settings are simulated safely and never persisted.',
              'Sandbox Demo Publik — Perubahan di Pengaturan disimulasikan dengan aman dan tidak disimpan.'
            )}
          </span>
        </div>
      )}

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-5 items-start">
        {/* 1. General & Branding */}
        <form onSubmit={saveGeneral} className="aurora-card rounded-2xl p-4 sm:p-5 space-y-4">
          <div className="flex items-start gap-2.5">
            <div className="h-8 w-8 rounded-xl bg-sky-500/12 border border-sky-500/25 flex items-center justify-center text-sky-400 shrink-0 mt-0.5">
              <Settings className="h-4 w-4" />
            </div>
            <div className="min-w-0">
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                {L('General & Branding', 'Umum & Identitas Panel')}
              </h2>
              <p className="text-[11px] text-[var(--text-muted)] leading-snug mt-0.5">
                {L('Display name, timezone, default language, and daily Telegram digest', 'Nama panel, zona waktu, bahasa bawaan, dan jadwal laporan harian')}
              </p>
            </div>
          </div>

          <div className="space-y-3">
            <div>
              <label className="block text-[11px] font-mono text-[var(--text-muted)] mb-1">
                {L('Panel Name', 'Nama Panel')}
              </label>
              <input
                type="text"
                value={appName}
                onChange={(e) => setAppName(e.target.value)}
                minLength={2}
                maxLength={48}
                required
                className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-[11px] font-mono text-[var(--text-muted)] mb-1">
                  {L('Default Language', 'Bahasa Bawaan')}
                </label>
                <select
                  value={defaultLang}
                  onChange={(e) => setDefaultLang(e.target.value === 'id' ? 'id' : 'en')}
                  className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                >
                  <option value="en">English (EN)</option>
                  <option value="id">Bahasa Indonesia (ID)</option>
                </select>
              </div>

              <div>
                <label className="block text-[11px] font-mono text-[var(--text-muted)] mb-1">
                  {L('Timezone (IANA)', 'Zona Waktu (IANA)')}
                </label>
                <select
                  value={timezone}
                  onChange={(e) => setTimezone(e.target.value)}
                  className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                >
                  {tzOptions.map((tz) => (
                    <option key={tz} value={tz}>
                      {tz}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div className="aurora-elevated rounded-xl p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <div className="text-xs font-medium text-[var(--text-primary)]">
                  {L('Daily Telegram Briefing', 'Laporan Harian Telegram')}
                </div>
                <div className="text-[11px] text-[var(--text-muted)]">
                  {L('Automatic Always Free & health summary once a day', 'Ringkasan otomatis Always Free & status server sekali sehari')}
                </div>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <select
                  value={digestHour}
                  onChange={(e) => setDigestHour(Number(e.target.value))}
                  disabled={!digestEnabled}
                  className="px-2.5 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] disabled:opacity-45"
                >
                  {Array.from({ length: 24 }, (_, h) => (
                    <option key={h} value={h}>
                      {String(h).padStart(2, '0')}:00
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  onClick={() => setDigestEnabled((v) => !v)}
                  className={`px-3 py-1.5 rounded-lg text-xs font-mono cursor-pointer border transition-colors ${
                    digestEnabled
                      ? 'bg-sky-500/15 border-sky-400/35 text-sky-300'
                      : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-muted)]'
                  }`}
                >
                  {digestEnabled ? L('ON', 'AKTIF') : L('OFF', 'MATI')}
                </button>
              </div>
            </div>
          </div>

          <div className="flex justify-end pt-1">
            <button
              type="submit"
              disabled={savingGeneral}
              className="w-full sm:w-auto px-4 py-2.5 sm:py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50"
            >
              <Save className="h-3.5 w-3.5" />
              {savingGeneral ? L('Saving...', 'Menyimpan...') : L('Save General Settings', 'Simpan Pengaturan Umum')}
            </button>
          </div>
        </form>

        {/* 2. Access & Security */}
        <form onSubmit={submitPassword} className="aurora-card rounded-2xl p-4 sm:p-5 space-y-4">
          <div className="flex items-start justify-between gap-2">
            <div className="flex items-start gap-2.5 min-w-0">
              <div className="h-8 w-8 rounded-xl bg-amber-500/12 border border-amber-500/25 flex items-center justify-center text-amber-400 shrink-0 mt-0.5">
                <KeyRound className="h-4 w-4" />
              </div>
              <div className="min-w-0">
                <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                  {L('Access & Security', 'Akses & Keamanan Panel')}
                </h2>
                <p className="text-[11px] text-[var(--text-muted)] leading-snug mt-0.5">
                  {L('Change Web UI password (PBKDF2-SHA256) and manage 2FA', 'Ubah kata sandi panel (PBKDF2-SHA256) dan kelola 2FA')}
                </p>
              </div>
            </div>
            <span
              className={`px-2 py-0.5 rounded-md text-[10px] font-mono border shrink-0 whitespace-nowrap ${
                settings?.has_password_override
                  ? 'bg-sky-500/12 border-sky-500/25 text-sky-300'
                  : 'bg-[var(--bg-elevated)] border-[var(--border-subtle)] text-[var(--text-muted)]'
              }`}
            >
              {settings?.has_password_override ? 'SQLite PBKDF2' : '.env Default'}
            </span>
          </div>

          <div className="space-y-3">
            <div>
              <label className="block text-[11px] font-mono text-[var(--text-muted)] mb-1">
                {L('Current Password', 'Kata Sandi Saat Ini')}
              </label>
              <input
                type="password"
                value={curPass}
                onChange={(e) => setCurPass(e.target.value)}
                required
                autoComplete="current-password"
                className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-[11px] font-mono text-[var(--text-muted)] mb-1">
                  {L('New Password (min 8 chars)', 'Kata Sandi Baru (min 8 kar)')}
                </label>
                <input
                  type="password"
                  value={newPass}
                  onChange={(e) => setNewPass(e.target.value)}
                  required
                  minLength={8}
                  autoComplete="new-password"
                  className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                />
              </div>
              <div>
                <label className="block text-[11px] font-mono text-[var(--text-muted)] mb-1">
                  {L('Confirm New Password', 'Konfirmasi Sandi Baru')}
                </label>
                <input
                  type="password"
                  value={confirmPass}
                  onChange={(e) => setConfirmPass(e.target.value)}
                  required
                  minLength={8}
                  autoComplete="new-password"
                  className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                />
              </div>
            </div>

            {settings?.two_fa_enabled && (
              <div>
                <label className="block text-[11px] font-mono text-amber-300 mb-1">
                  {L('6-Digit 2FA Authenticator Code', 'Kode Autentikator 2FA (6 Digit)')}
                </label>
                <input
                  type="text"
                  inputMode="numeric"
                  maxLength={6}
                  value={totpCode}
                  onChange={(e) => setTotpCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
                  placeholder="123456"
                  required
                  className="w-full sm:w-44 px-3 py-2 rounded-xl text-xs font-mono tracking-widest aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-amber-400"
                />
              </div>
            )}

            <div className="aurora-elevated rounded-xl p-3 flex flex-wrap items-center justify-between gap-2 text-[11px]">
              <span className="text-[var(--text-muted)] font-mono">
                {L('Recovery:', 'Pemulihan:')} <code className="text-sky-400">oci-ma-hub --reset-password</code>
              </span>
              <button
                type="button"
                onClick={() => onNavigate('security')}
                className="text-sky-400 hover:text-sky-300 font-mono inline-flex items-center gap-1 cursor-pointer"
              >
                <Shield className="h-3.5 w-3.5" />
                {settings?.two_fa_enabled
                  ? L('2FA Enabled · Manage →', '2FA Aktif · Kelola →')
                  : L('Configure 2FA →', 'Atur 2FA →')}
              </button>
            </div>
          </div>

          <div className="flex justify-end pt-1">
            <button
              type="submit"
              disabled={savingPass}
              className="w-full sm:w-auto px-4 py-2.5 sm:py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50"
            >
              <KeyRound className="h-3.5 w-3.5" />
              {savingPass ? L('Updating...', 'Memperbarui...') : L('Update Password', 'Ubah Kata Sandi')}
            </button>
          </div>
        </form>

        {/* 3. Alert Thresholds & Push Notifications */}
        <div className="aurora-card rounded-2xl p-4 sm:p-5 space-y-5">
          <form onSubmit={saveThresholds} className="space-y-3.5">
            <div className="flex items-start gap-2.5">
              <div className="h-8 w-8 rounded-xl bg-cyan-500/12 border border-cyan-500/25 flex items-center justify-center text-cyan-400 shrink-0 mt-0.5">
                <Sliders className="h-4 w-4" />
              </div>
              <div className="min-w-0">
                <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                  {L('Alert Rules & Channels', 'Batas Alert & Notifikasi')}
                </h2>
                <p className="text-[11px] text-[var(--text-muted)] leading-snug mt-0.5">
                  {L('Customize RAM, Disk, TLS expiry, SSH watchdog, and alert channels', 'Atur batas RAM, Disk, sertifikat TLS, watchdog SSH, dan saluran notifikasi')}
                </p>
              </div>
            </div>

            {/* Semantically grouped threshold rows: RAM pair, Disk pair, SSL expiry */}
            <div className="space-y-2.5">
              {/* RAM Pair */}
              <div className="aurora-elevated rounded-xl p-3 space-y-2">
                <div className="flex items-center justify-between text-[11px] font-mono">
                  <span className="font-semibold text-[var(--text-primary)]">{L('Memory (RAM)', 'Memori (RAM)')}</span>
                  <span className="text-[10px] text-[var(--text-muted)]">50% – 99%</span>
                </div>
                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label className="block text-[10.5px] font-mono text-amber-300/90 mb-1">
                      {L('Warning (%)', 'Peringatan (%)')}
                    </label>
                    <input
                      type="number"
                      min={50}
                      max={95}
                      value={ramWarn}
                      onChange={(e) => setRamWarn(Number(e.target.value))}
                      className="w-full px-3 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                    />
                  </div>
                  <div>
                    <label className="block text-[10.5px] font-mono text-rose-400/90 mb-1">
                      {L('Critical (%)', 'Kritis (%)')}
                    </label>
                    <input
                      type="number"
                      min={55}
                      max={99}
                      value={ramCrit}
                      onChange={(e) => setRamCrit(Number(e.target.value))}
                      className="w-full px-3 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-rose-400"
                    />
                  </div>
                </div>
              </div>

              {/* Disk Pair */}
              <div className="aurora-elevated rounded-xl p-3 space-y-2">
                <div className="flex items-center justify-between text-[11px] font-mono">
                  <span className="font-semibold text-[var(--text-primary)]">{L('Storage (Root Disk)', 'Penyimpanan (Disk)')}</span>
                  <span className="text-[10px] text-[var(--text-muted)]">50% – 99%</span>
                </div>
                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label className="block text-[10.5px] font-mono text-amber-300/90 mb-1">
                      {L('Warning (%)', 'Peringatan (%)')}
                    </label>
                    <input
                      type="number"
                      min={50}
                      max={95}
                      value={diskWarn}
                      onChange={(e) => setDiskWarn(Number(e.target.value))}
                      className="w-full px-3 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                    />
                  </div>
                  <div>
                    <label className="block text-[10.5px] font-mono text-rose-400/90 mb-1">
                      {L('Critical (%)', 'Kritis (%)')}
                    </label>
                    <input
                      type="number"
                      min={55}
                      max={99}
                      value={diskCrit}
                      onChange={(e) => setDiskCrit(Number(e.target.value))}
                      className="w-full px-3 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-rose-400"
                    />
                  </div>
                </div>
              </div>

              {/* TLS / SSL Expiry */}
              <div className="aurora-elevated rounded-xl p-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <div className="min-w-0">
                  <div className="text-[11px] font-mono font-semibold text-[var(--text-primary)]">
                    {L('TLS / SSL Certificate Warning', 'Peringatan Sertifikat TLS / SSL')}
                  </div>
                  <div className="text-[10.5px] text-[var(--text-muted)]">
                    {L('Notify when remaining validity drops below days', 'Beri peringatan jika sisa masa berlaku kurang dari')}
                  </div>
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  {[7, 14, 30].map((d) => (
                    <button
                      key={d}
                      type="button"
                      onClick={() => setSslDays(d)}
                      className={`px-2 py-1.5 rounded-lg text-[11px] font-mono border cursor-pointer transition-colors ${
                        sslDays === d
                          ? 'bg-sky-500/15 border-sky-400/35 text-sky-300'
                          : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                      }`}
                    >
                      {d}{L('d', 'h')}
                    </button>
                  ))}
                  <input
                    type="number"
                    min={3}
                    max={60}
                    value={sslDays}
                    onChange={(e) => setSslDays(Number(e.target.value))}
                    aria-label={L('SSL warning days', 'Hari peringatan SSL')}
                    className="w-16 px-2.5 py-1.5 rounded-lg text-xs font-mono text-center bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                  />
                </div>
              </div>
              {/* SSH Login Watchdog Toggle */}
              <div className="aurora-elevated rounded-xl p-3 flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="text-[11px] font-mono font-semibold text-[var(--text-primary)]">
                    {L('SSH Login Watchdog (GeoIP)', 'Watchdog Login SSH (GeoIP)')}
                  </div>
                  <div className="text-[10.5px] text-[var(--text-muted)]">
                    {L('Alert immediately when a new remote SSH session connects', 'Kirim alert otomatis saat ada login SSH baru dari IP luar')}
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => setSshAlert((v) => !v)}
                  className={`px-3 py-1.5 rounded-lg text-xs font-mono cursor-pointer border shrink-0 transition-colors ${
                    sshAlert
                      ? 'bg-sky-500/15 border-sky-400/35 text-sky-300'
                      : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-muted)]'
                  }`}
                >
                  {sshAlert ? L('ON', 'AKTIF') : L('OFF', 'MATI')}
                </button>
              </div>
            </div>

            <div className="flex flex-col-reverse sm:flex-row sm:items-center justify-between gap-2 pt-0.5">
              <button
                type="button"
                onClick={() => {
                  setRamWarn(90)
                  setRamCrit(95)
                  setDiskWarn(85)
                  setDiskCrit(93)
                  setSslDays(14)
                  setSshAlert(true)
                }}
                className="text-[11px] font-mono text-[var(--text-muted)] hover:text-sky-400 cursor-pointer self-center sm:self-auto"
              >
                {L('Reset defaults (90/95 · 85/93 · 14d)', 'Reset default (90/95 · 85/93 · 14h)')}
              </button>
              <button
                type="submit"
                disabled={savingThresholds}
                className="w-full sm:w-auto px-4 py-2.5 sm:py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center justify-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                <Save className="h-3.5 w-3.5" />
                {savingThresholds ? L('Saving...', 'Menyimpan...') : L('Save Alert Rules', 'Simpan Batas Alert')}
              </button>
            </div>
          </form>

          <div className="border-t border-[var(--border-subtle)] pt-4 space-y-3">
            {/* Web Push PWA Channel */}
            <div className="aurora-elevated rounded-xl p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5">
                  <Bell className="h-3.5 w-3.5 text-sky-400 shrink-0" />
                  <span className="text-xs font-semibold text-[var(--text-primary)] whitespace-nowrap">
                    {L('Web Push (PWA)', 'Push Browser (PWA)')}
                  </span>
                  <span
                    className={`px-1.5 py-0.5 rounded text-[10px] font-mono whitespace-nowrap shrink-0 ${
                      pushSubscribed
                        ? 'bg-sky-500/15 text-sky-300'
                        : 'bg-[var(--bg-surface)] text-[var(--text-muted)]'
                    }`}
                  >
                    {pushSubscribed
                      ? L(`Active (${Math.max(1, pushSubsCount)})`, `Aktif (${Math.max(1, pushSubsCount)})`)
                      : `${pushSubsCount} ${L('devices', 'perangkat')}`}
                  </span>
                </div>
                <p className="text-[11px] text-[var(--text-muted)] mt-1 leading-snug">
                  {L(
                    'Native VAPID encrypted push alerts on desktop & mobile without Telegram.',
                    'Alert push terenkripsi VAPID langsung di HP & desktop tanpa perlu Telegram.'
                  )}
                </p>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={handleToggleWebPush}
                  disabled={pushBusy}
                  className={`flex-1 sm:flex-none px-3 py-1.5 rounded-lg text-xs font-mono inline-flex items-center justify-center gap-1.5 border cursor-pointer disabled:opacity-50 whitespace-nowrap ${
                    pushSubscribed
                      ? 'bg-rose-500/10 border-rose-500/30 text-rose-300 hover:bg-rose-500/15'
                      : 'bg-sky-500/15 border-sky-400/35 text-sky-300 hover:bg-sky-500/20'
                  }`}
                >
                  {pushSubscribed ? <BellOff className="h-3.5 w-3.5" /> : <Bell className="h-3.5 w-3.5" />}
                  {pushBusy
                    ? '...'
                    : pushSubscribed
                    ? L('Disable', 'Matikan')
                    : L('Enable Push', 'Aktifkan')}
                </button>
                <button
                  type="button"
                  onClick={handleTestPush}
                  disabled={pushTestBusy || (!demoMode && pushSubsCount === 0 && !pushSubscribed)}
                  className="px-3 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer disabled:opacity-40 whitespace-nowrap"
                >
                  {pushTestBusy ? '...' : L('Test', 'Uji')}
                </button>
              </div>
            </div>

            {/* Telegram Bot Channel */}
            <div className="aurora-elevated rounded-xl p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5">
                  <Send className="h-3.5 w-3.5 text-cyan-400 shrink-0" />
                  <span className="text-xs font-semibold text-[var(--text-primary)] whitespace-nowrap">
                    Telegram Bot
                  </span>
                  <span
                    className={`px-1.5 py-0.5 rounded text-[10px] font-mono whitespace-nowrap shrink-0 ${
                      settings?.telegram_configured
                        ? 'bg-sky-500/15 text-sky-300'
                        : 'bg-[var(--bg-surface)] text-[var(--text-muted)]'
                    }`}
                  >
                    {settings?.telegram_configured
                      ? L('Connected', 'Terhubung')
                      : L('Not Configured', 'Belum Diatur')}
                  </span>
                </div>
                <p className="text-[11px] text-[var(--text-muted)] mt-1 leading-snug">
                  {appConfig?.bot_username
                    ? `@${appConfig.bot_username} · ${L('Interactive NOC & alert channel', 'Saluran alert & kontrol NOC interaktif')}`
                    : L('Configure TG_BOT_TOKEN & TG_CHAT_ID in Hub env', 'Atur TG_BOT_TOKEN & TG_CHAT_ID di env Hub')}
                </p>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={handleTestTelegram}
                  disabled={tgBusy || (!demoMode && !settings?.telegram_configured)}
                  className="flex-1 sm:flex-none px-3 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-cyan-400 cursor-pointer disabled:opacity-40 whitespace-nowrap"
                >
                  {tgBusy ? '...' : L('Send Test', 'Kirim Uji')}
                </button>
              </div>
            </div>

            {/* Multi-Channel Webhooks (Discord / Slack / ntfy / Generic) */}
            <div className="aurora-elevated rounded-xl p-3.5 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5 min-w-0">
                  <Webhook className="h-3.5 w-3.5 text-sky-400 shrink-0" />
                  <span className="text-xs font-semibold text-[var(--text-primary)] truncate">
                    {L('Webhook Channels', 'Saluran Webhook')}
                  </span>
                  <span className="px-1.5 py-0.5 rounded text-[10px] font-mono bg-[var(--bg-surface)] text-[var(--text-muted)] shrink-0">
                    {webhooks.length}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setShowAddHook((v) => !v)}
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono bg-sky-500/15 border border-sky-400/35 text-sky-300 hover:bg-sky-500/25 inline-flex items-center gap-1 cursor-pointer shrink-0"
                >
                  <Plus className="h-3 w-3" /> {L('Add Webhook', 'Tambah')}
                </button>
              </div>

              {showAddHook && (
                <form onSubmit={addWebhook} className="rounded-xl p-3 bg-[var(--bg-surface)] border border-[var(--border-subtle)] space-y-2.5">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    <input
                      type="text"
                      value={hookName}
                      onChange={(e) => setHookName(e.target.value)}
                      placeholder={L('Label (e.g. Ops Discord)', 'Label (mis. Discord Ops)')}
                      required
                      minLength={2}
                      maxLength={48}
                      className="px-2.5 py-1.5 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                    />
                    <select
                      value={hookProvider}
                      onChange={(e) => setHookProvider(e.target.value as 'discord' | 'slack' | 'ntfy' | 'generic')}
                      className="px-2.5 py-1.5 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                    >
                      <option value="discord">Discord Webhook</option>
                      <option value="slack">Slack Incoming Webhook</option>
                      <option value="ntfy">ntfy.sh Topic URL</option>
                      <option value="generic">Generic JSON Webhook</option>
                    </select>
                  </div>
                  <input
                    type="url"
                    value={hookURL}
                    onChange={(e) => setHookURL(e.target.value)}
                    placeholder="https://discord.com/api/webhooks/... or https://ntfy.sh/topic"
                    required
                    className="w-full px-2.5 py-1.5 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] focus:outline-none focus:border-sky-400"
                  />
                  <div className="flex justify-end gap-2">
                    <button
                      type="button"
                      onClick={() => setShowAddHook(false)}
                      className="px-2.5 py-1 rounded-lg text-[11px] font-mono text-[var(--text-muted)] cursor-pointer"
                    >
                      {L('Cancel', 'Batal')}
                    </button>
                    <button
                      type="submit"
                      disabled={hookSaving}
                      className="px-3 py-1 rounded-lg text-[11px] font-semibold bg-sky-500 hover:bg-sky-400 text-slate-950 cursor-pointer disabled:opacity-50"
                    >
                      {hookSaving ? '...' : L('Save Channel', 'Simpan')}
                    </button>
                  </div>
                </form>
              )}

              {webhooks.length === 0 ? (
                <p className="text-[11px] text-[var(--text-muted)]">
                  {L(
                    'Connect Discord, Slack, ntfy.sh, or custom HTTP webhooks for redundant incident delivery.',
                    'Hubungkan Discord, Slack, ntfy.sh, atau webhook JSON untuk notifikasi cadangan.'
                  )}
                </p>
              ) : (
                <div className="space-y-2">
                  {webhooks.map((wh) => (
                    <div
                      key={wh.id}
                      className="rounded-lg px-3 py-2 bg-[var(--bg-surface)] border border-[var(--border-subtle)] flex flex-col sm:flex-row sm:items-center justify-between gap-2"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5">
                          <span className="px-1.5 py-0.2 rounded text-[9.5px] font-mono uppercase bg-sky-500/15 text-sky-300 shrink-0">
                            {wh.provider}
                          </span>
                          <span className="text-xs font-semibold text-[var(--text-primary)] truncate">
                            {wh.name}
                          </span>
                        </div>
                        <div className="text-[10.5px] font-mono text-[var(--text-muted)] truncate mt-0.5">
                          {maskURL(wh.url)}
                        </div>
                      </div>
                      <div className="flex items-center gap-1.5 shrink-0">
                        <button
                          type="button"
                          onClick={() => testWebhook(wh.id)}
                          disabled={testingHookId === wh.id}
                          className="px-2.5 py-1 rounded-md text-[11px] font-mono aurora-elevated text-[var(--text-secondary)] hover:text-sky-300 cursor-pointer disabled:opacity-50"
                        >
                          {testingHookId === wh.id ? '...' : L('Test', 'Uji')}
                        </button>
                        <button
                          type="button"
                          onClick={() => removeWebhook(wh.id)}
                          title={L('Remove webhook', 'Hapus webhook')}
                          className="p-1.5 rounded-md aurora-elevated text-[var(--text-muted)] hover:text-rose-400 cursor-pointer"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>

        {/* 4. System, Backup & Diagnostics */}
        <div className="aurora-card rounded-2xl p-4 sm:p-5 space-y-4">
          <div className="flex items-start gap-2.5">
            <div className="h-8 w-8 rounded-xl bg-sky-500/12 border border-sky-500/25 flex items-center justify-center text-sky-400 shrink-0 mt-0.5">
              <Database className="h-4 w-4" />
            </div>
            <div className="min-w-0">
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                {L('System, Backup & Diagnostics', 'Sistem, Backup & Diagnostik')}
              </h2>
              <p className="text-[11px] text-[var(--text-muted)] leading-snug mt-0.5">
                {L('Version status, SQLite snapshot, JSON config portability, and safe issue report', 'Versi terpasang, backup SQLite, ekspor/impor JSON, dan laporan debug aman')}
              </p>
            </div>
          </div>

          {/* Version & Update Check */}
          <div className="aurora-elevated rounded-xl p-3.5 flex flex-wrap items-center justify-between gap-3">
            <div className="space-y-0.5">
              <div className="flex flex-wrap items-center gap-2 font-mono text-xs">
                <span className="font-semibold text-[var(--text-primary)]">{versionLabel}</span>
                {updateState.available && updateState.latest ? (
                  <span className="px-1.5 py-0.5 rounded bg-sky-500/20 border border-sky-400/35 text-sky-300 text-[10px]">
                    {updateState.kind === 'patch'
                      ? `Patch ${updateState.latestCommit || ''}${updateState.patchCommits ? ` (+${updateState.patchCommits})` : ''}`
                      : L(`Update v${updateState.latest}`, `Tersedia v${updateState.latest}`)}
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 text-[10.5px] text-sky-400">
                    <CheckCircle2 className="h-3 w-3" /> {L('Up to date', 'Terbaru')}
                  </span>
                )}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {L(
                  'Checks GitHub Releases & same-version commit patches every 12h (disabled in demo/offline mode)',
                  'Cek GitHub Releases & patch commit tiap 12 jam (nonaktif di mode demo/offline)'
                )}
              </div>
            </div>
            <div className="flex items-center gap-2">
              {updateState.available && onOpenUpgrade && (
                <button
                  type="button"
                  onClick={onOpenUpgrade}
                  className="px-3 py-1.5 rounded-lg text-xs font-mono bg-sky-500/15 border border-sky-400/35 text-sky-300 hover:bg-sky-500/25 inline-flex items-center gap-1 cursor-pointer"
                >
                  <Sparkles className="h-3.5 w-3.5" />{' '}
                  {updateState.kind === 'patch' ? L('Update Patch', 'Perbarui Patch') : L('Upgrade', 'Perbarui')}
                </button>
              )}
              <button
                type="button"
                onClick={handleCheckUpdate}
                disabled={checkingUpdate}
                className="px-3 py-1.5 rounded-lg text-xs font-mono bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] inline-flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${checkingUpdate ? 'animate-spin text-sky-400' : ''}`} />
                {L('Check Now', 'Cek Versi')}
              </button>
            </div>
          </div>

          {/* Backup & Config Export/Import Grid */}
          <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5">
            {demoMode ? (
              <button
                type="button"
                onClick={() =>
                  onNotify(L('SQLite backup download is disabled in public demo mode.', 'Unduh backup SQLite dinonaktifkan pada mode demo publik.'))
                }
                className="col-span-2 sm:col-span-1 px-3 py-2.5 rounded-xl aurora-elevated text-xs font-mono text-[var(--text-muted)] flex items-center justify-center gap-1.5 cursor-pointer opacity-75"
              >
                <Download className="h-3.5 w-3.5" /> Backup .db
              </button>
            ) : (
              <a
                href="/api/system/backup.db"
                download
                className="col-span-2 sm:col-span-1 px-3 py-2.5 rounded-xl aurora-elevated hover:border-sky-400/35 text-xs font-mono text-[var(--text-primary)] flex items-center justify-center gap-1.5 transition-colors"
              >
                <Download className="h-3.5 w-3.5 text-sky-400" /> Backup .db
              </a>
            )}

            <a
              href="/api/system/export"
              download="oci-monitor-anything-config.json"
              className="px-3 py-2.5 rounded-xl aurora-elevated hover:border-sky-400/35 text-xs font-mono text-[var(--text-primary)] flex items-center justify-center gap-1.5 transition-colors"
            >
              <FileJson className="h-3.5 w-3.5 text-cyan-400" /> {L('Export JSON', 'Ekspor JSON')}
            </a>

            <button
              type="button"
              onClick={() => fileInputRef.current?.click()}
              disabled={importBusy}
              className="px-3 py-2.5 rounded-xl aurora-elevated hover:border-sky-400/35 text-xs font-mono text-[var(--text-primary)] flex items-center justify-center gap-1.5 cursor-pointer transition-colors disabled:opacity-50"
            >
              <Upload className="h-3.5 w-3.5 text-amber-400" />
              {importBusy ? '...' : L('Import JSON', 'Impor JSON')}
            </button>
            <input
              ref={fileInputRef}
              type="file"
              accept="application/json,.json"
              onChange={handleImportFile}
              className="hidden"
            />
          </div>

          {/* Sanitized Debug Bundle */}
          <div className="aurora-elevated rounded-xl p-3.5 space-y-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <div className="text-xs font-semibold text-[var(--text-primary)]">
                  {L('Sanitized Diagnostic Bundle', 'Laporan Diagnostik Bersih')}
                </div>
                <div className="text-[11px] text-[var(--text-muted)]">
                  {L('Zero IPs, zero hostnames, zero OCIDs, zero URLs — safe to paste in GitHub Issues', 'Tanpa IP, tanpa hostname, tanpa OCID, tanpa URL — aman untuk GitHub Issues')}
                </div>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={handleCopyDiagnostic}
                  disabled={diagBusy}
                  className="px-3 py-1.5 rounded-lg text-xs font-mono bg-sky-500/15 border border-sky-400/35 text-sky-300 hover:bg-sky-500/25 inline-flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
                >
                  {diagCopied ? <Check className="h-3.5 w-3.5" /> : <ClipboardCopy className="h-3.5 w-3.5" />}
                  {diagCopied ? L('Copied!', 'Tersalin!') : L('Copy Debug Info', 'Salin Info Debug')}
                </button>
                <a
                  href="https://github.com/whxxyu/OCI-MonitorAnything/issues/new"
                  target="_blank"
                  rel="noreferrer"
                  className="p-1.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-sky-400"
                  title={L('Open GitHub Issues', 'Buka GitHub Issues')}
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                </a>
              </div>
            </div>

            {diagReport && (
              <pre className="bg-[#050710] border border-[var(--border-subtle)] rounded-lg p-3 text-[10.5px] font-mono text-slate-300 overflow-x-auto max-h-48 whitespace-pre">
                {diagReport}
              </pre>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
