import React, { useState } from 'react'
import {
  AlertTriangle,
  Bell,
  Check,
  CheckCircle2,
  Copy,
  FolderTree,
  Gauge,
  HardDrive,
  KeyRound,
  Mail,
  RefreshCw,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  X,
} from 'lucide-react'
import type { AppConfigPublic, BudgetItem, FinOpsSnapshot, OverviewNode } from '../types'
import { api } from '../lib/api'
import { calcFleetSpecs, fmtMoney, fmtRelative } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { usePrivacy } from '../lib/privacy'
import { BillingHistoryChart, ProgressBar } from './Charts'

interface FinOpsViewProps {
  nodes: OverviewNode[]
  appConfig: AppConfigPublic | null
  onRefreshed: () => void | Promise<void>
  onSyncAll: () => void
}

interface BudgetModalState {
  nodeId: string
  currency: string
  budgetName: string
  amount: string
  alertType: 'ACTUAL' | 'FORECAST'
  recipients: string
}

export const FinOpsView: React.FC<FinOpsViewProps> = ({
  nodes,
  appConfig,
  onRefreshed,
  onSyncAll,
}) => {
  const { L } = useI18n()
  const [syncingId, setSyncingId] = useState<string | null>(null)
  const [toast, setToast] = useState<{ ok: boolean; msg: string } | null>(null)

  // Daily report schedule editor modal
  const [schedOpen, setSchedOpen] = useState(false)
  const [schedEnabled, setSchedEnabled] = useState(appConfig?.daily_digest_enabled ?? true)
  const [schedHour, setSchedHour] = useState(appConfig?.daily_digest_hour ?? 8)
  const [schedSaving, setSchedSaving] = useState(false)

  // Budget edit/setup modal
  const [budgetModal, setBudgetModal] = useState<BudgetModalState | null>(null)
  const [budgetSaving, setBudgetSaving] = useState(false)
  const [budgetErr, setBudgetErr] = useState('')

  // Account tier modal (Free Tier 2/12 vs PAYG 4/24)
  const [tierModal, setTierModal] = useState<{
    nodeId: string
    account: string
    source?: string
  } | null>(null)
  const [tierSaving, setTierSaving] = useState(false)

  const totalMtd = nodes.reduce((acc, n) => acc + (n.finops?.cost_mtd ?? 0), 0)
  const currency = nodes.find((n) => n.finops?.currency)?.finops?.currency || 'USD'
  const specs = calcFleetSpecs(nodes)
  const isFree = totalMtd <= 0.009
  const emailGuardActive = nodes.filter((n) =>
    (n.finops?.budgets || []).some(
      (b) =>
        (b.state || 'ACTIVE') === 'ACTIVE' &&
        ((b.alert_rules?.length ?? 0) > 0 || (b.alert_rule_count ?? 0) > 0)
    )
  ).length

  const tenancyCount = Math.max(
    1,
    new Set(nodes.map((n) => n.tenancy_ocid || n.id)).size
  )

  const handleSync = async (nodeId: string) => {
    setSyncingId(nodeId)
    setToast(null)
    try {
      await api.refreshFinOps(nodeId)
      setToast({
        ok: true,
        msg: L(
          `OCI Usage API & Budgets synced for ${nodeId}.`,
          `OCI Usage API & Budgets ${nodeId} berhasil diperbarui.`
        ),
      })
      await onRefreshed()
    } catch (err) {
      setToast({
        ok: false,
        msg: `${L('Sync failed', 'Gagal sinkronisasi')} (${nodeId}): ${err instanceof Error ? err.message : 'error'}`,
      })
    } finally {
      setSyncingId(null)
    }
  }

  const openScheduleModal = () => {
    setSchedEnabled(appConfig?.daily_digest_enabled ?? true)
    setSchedHour(appConfig?.daily_digest_hour ?? 8)
    setSchedOpen(true)
  }

  const saveSchedule = async (e: React.FormEvent) => {
    e.preventDefault()
    setSchedSaving(true)
    try {
      const res = await api.updateSettings({
        daily_digest_enabled: schedEnabled,
        daily_digest_hour: schedHour,
      })
      setSchedOpen(false)
      setToast({
        ok: true,
        msg:
          res.message ||
          (schedEnabled
            ? L(
                `Daily Telegram report scheduled at ${String(schedHour).padStart(2, '0')}:00 (${appConfig?.timezone || 'UTC'}).`,
                `Laporan harian Telegram dijadwalkan pukul ${String(schedHour).padStart(2, '0')}:00 (${appConfig?.timezone || 'UTC'}).`
              )
            : L('Daily Telegram report disabled.', 'Laporan harian Telegram dinonaktifkan.')),
      })
      await onRefreshed()
    } catch (err) {
      setToast({
        ok: false,
        msg: err instanceof Error ? err.message : L('Failed to save schedule', 'Gagal menyimpan jadwal'),
      })
    } finally {
      setSchedSaving(false)
    }
  }

  const openBudgetModal = (node: OverviewNode) => {
    const fo = node.finops
    const active = (fo?.budgets || []).find((b) => (b.state || 'ACTIVE') === 'ACTIVE')
    const firstRule = active?.alert_rules?.[0]
    setBudgetErr('')
    setBudgetModal({
      nodeId: node.id,
      currency: active?.currency || fo?.currency || 'USD',
      budgetName: active?.name || 'oci-monitor-anything-free-guard',
      amount: active?.amount != null ? String(active.amount) : '0.01',
      alertType: firstRule?.type === 'FORECAST' ? 'FORECAST' : 'ACTUAL',
      recipients: firstRule?.recipients || '',
    })
  }

  const saveBudget = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!budgetModal) return
    const amt = parseFloat(budgetModal.amount)
    if (!Number.isFinite(amt) || amt <= 0) {
      setBudgetErr(L('Budget amount must be greater than 0.', 'Nilai batas biaya harus lebih dari 0.'))
      return
    }
    setBudgetSaving(true)
    setBudgetErr('')
    try {
      const res = await api.upsertBudget(budgetModal.nodeId, {
        amount: amt,
        email: budgetModal.recipients.trim(),
        rule_type: budgetModal.alertType,
        name: budgetModal.budgetName.trim() || undefined,
      })
      setBudgetModal(null)
      setToast({
        ok: true,
        msg:
          res.message ||
          L(
            `OCI Budget updated on ${budgetModal.nodeId}.`,
            `Batas Biaya OCI di ${budgetModal.nodeId} berhasil diperbarui.`
          ),
      })
      await onRefreshed()
    } catch (err) {
      setBudgetErr(err instanceof Error ? err.message : L('Failed to update OCI budget', 'Gagal memperbarui budget OCI'))
    } finally {
      setBudgetSaving(false)
    }
  }

  const saveAccountTier = async (tier: 'auto' | 'free' | 'payg') => {
    if (!tierModal) return
    setTierSaving(true)
    setToast(null)
    try {
      const res = await api.setNodeAccountTier(tierModal.nodeId, tier)
      setTierModal(null)
      const label =
        tier === 'auto'
          ? L('Auto-Detect', 'Deteksi Otomatis')
          : tier === 'free'
          ? 'Free Tier (2 OCPU / 12 GB)'
          : 'PAYG (4 OCPU / 24 GB)'
      setToast({
        ok: true,
        msg:
          res.message ||
          L(
            `Account tier for ${tierModal.nodeId} set to ${label}.`,
            `Tipe akun ${tierModal.nodeId} diatur ke ${label}.`
          ),
      })
      await onRefreshed()
    } catch (err) {
      setToast({
        ok: false,
        msg: err instanceof Error ? err.message : L('Failed to update account tier', 'Gagal mengubah tipe akun'),
      })
    } finally {
      setTierSaving(false)
    }
  }

  const dailyLabel = appConfig?.daily_digest_enabled
    ? `${String(appConfig.daily_digest_hour ?? 8).padStart(2, '0')}:00 ${appConfig.timezone || 'UTC'}`
    : L('Disabled', 'Nonaktif')

  return (
    <div className="space-y-5">
      {/* Always-Free Cost Protection Hero */}
      <section className="luxury-hero rounded-2xl p-5 sm:p-6 flex flex-col lg:flex-row lg:items-center lg:justify-between gap-5">
        <div className="space-y-1.5">
          <div className="inline-flex items-center gap-1.5 text-xs font-semibold text-sky-400">
            <Sparkles className="h-3.5 w-3.5" />
            {L('Always Free Cost Guard & Quota Monitor', 'Proteksi Biaya & Kuota Always Free')}
          </div>
          <h2 className="text-lg font-bold tracking-tight text-[var(--text-primary)]">
            {L('Always Free Status:', 'Paket Always Free:')}{' '}
            <span className={`font-mono ${isFree ? 'text-sky-300' : 'text-rose-400'}`}>
              {isFree
                ? L('$0/month', '$0/bulan')
                : L('Review Active Charges', 'Periksa Tagihan')}
            </span>
          </h2>
          <p className="text-xs text-[var(--text-secondary)]">
            {L(
              `Active fleet: ${specs.cores} OCPU · ${specs.ramGB} GiB RAM · ${specs.storageGB} GB Storage across ${tenancyCount} OCI ${tenancyCount > 1 ? 'tenancies' : 'tenancy'}.`,
              `Total kapasitas aktif: ${specs.cores} OCPU · ${specs.ramGB} GiB RAM · ${specs.storageGB} GB Disk pada ${tenancyCount} akun OCI.`
            )}
          </p>
          <div className="flex flex-wrap items-center gap-2 pt-1">
            <span
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-[11px] font-mono border ${
                emailGuardActive === nodes.length && nodes.length > 0
                  ? 'bg-sky-400/10 text-sky-300 border-sky-400/25'
                  : 'bg-amber-500/10 text-amber-400 border-amber-500/25'
              }`}
            >
              <Mail className="h-3 w-3" />
              {L('OCI Budget Guard', 'Batas Biaya OCI')}: {emailGuardActive}/{nodes.length}{' '}
              {L('Active', 'Aktif')}
            </span>
            <button
              onClick={openScheduleModal}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-[11px] font-mono aurora-elevated hover:border-sky-400/35 text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer transition-colors"
              title={L('Configure daily Telegram report schedule', 'Atur jadwal laporan harian Telegram')}
            >
              <Bell className="h-3 w-3 text-sky-400" />
              {L('Daily Report', 'Laporan Harian')}: {dailyLabel}
              <Settings2 className="h-3 w-3 opacity-75 ml-0.5" />
            </button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-5 shrink-0">
          <div>
            <div className="text-[11px] text-[var(--text-muted)]">
              {L('Month-to-Date Spend', 'Tagihan Bulan Berjalan (MTD)')}
            </div>
            <div
              className={`text-2xl font-bold font-mono whitespace-nowrap tabular ${
                totalMtd > 0.009 ? 'text-rose-400' : 'text-[var(--text-primary)]'
              }`}
            >
              {fmtMoney(totalMtd, currency)}
            </div>
          </div>

          <button
            onClick={onSyncAll}
            className="px-3.5 py-2 rounded-xl text-xs aurora-btn-primary inline-flex items-center gap-1.5 cursor-pointer whitespace-nowrap"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            {L('Sync All OCI', 'Sinkronkan Semua OCI')}
          </button>
        </div>
      </section>

      {toast && (
        <div
          className={`rounded-xl px-4 py-2.5 text-xs font-mono aurora-card flex items-center justify-between ${
            toast.ok ? 'text-cyan-300' : 'text-rose-400'
          }`}
        >
          <span>{toast.msg}</span>
          <button onClick={() => setToast(null)} className="cursor-pointer opacity-70">
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Adaptive 1-to-N Tenancy FinOps Cards */}
      <div className={`grid grid-cols-1 ${nodes.length > 1 ? 'xl:grid-cols-2' : ''} gap-5`}>
        {nodes.map((node) => (
          <TenancyPanel
            key={node.id}
            node={node}
            syncing={syncingId === node.id}
            onSync={() => handleSync(node.id)}
            onEditBudget={() => openBudgetModal(node)}
            onEditTier={() =>
              setTierModal({
                nodeId: node.id,
                account: node.finops?.account || 'payg',
                source: node.finops?.account_source,
              })
            }
          />
        ))}
      </div>

      {/* Daily Telegram Schedule Modal */}
      {schedOpen && (
        <div className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4">
          <form onSubmit={saveSchedule} className="aurora-overlay rounded-2xl w-full max-w-sm p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-[var(--text-primary)] flex items-center gap-2">
                <Bell className="h-4 w-4 text-cyan-400" />
                {L('Daily Telegram Report Schedule', 'Jadwal Laporan Harian Telegram')}
              </h3>
              <button type="button" onClick={() => setSchedOpen(false)} className="text-[var(--text-muted)] cursor-pointer">
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-3">
              <label className="flex items-center justify-between aurora-elevated rounded-xl px-3.5 py-2.5 cursor-pointer">
                <span className="text-xs font-medium text-[var(--text-primary)]">
                  {L('Enable Daily Free-Tier Report', 'Aktifkan Laporan Harian Gratis')}
                </span>
                <input
                  type="checkbox"
                  checked={schedEnabled}
                  onChange={(e) => setSchedEnabled(e.target.checked)}
                  className="h-4 w-4 accent-cyan-400"
                />
              </label>

              {schedEnabled && (
                <div className="space-y-1.5">
                  <label className="block text-[11px] font-mono text-[var(--text-muted)]">
                    {L('Send Hour', 'Jam Kirim')} ({appConfig?.timezone || 'UTC'})
                  </label>
                  <select
                    value={schedHour}
                    onChange={(e) => setSchedHour(Number(e.target.value))}
                    className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
                  >
                    {Array.from({ length: 24 }, (_, h) => (
                      <option key={h} value={h}>
                        {String(h).padStart(2, '0')}:00
                      </option>
                    ))}
                  </select>
                </div>
              )}
            </div>

            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setSchedOpen(false)}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                type="submit"
                disabled={schedSaving}
                className="px-4 py-2 rounded-xl text-xs aurora-btn-primary cursor-pointer disabled:opacity-50"
              >
                {schedSaving ? L('Saving...', 'Menyimpan...') : L('Save Schedule', 'Simpan Jadwal')}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Manual Edit / Setup OCI Budget Modal */}
      {budgetModal && (
        <div className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4">
          <form onSubmit={saveBudget} className="aurora-overlay rounded-2xl w-full max-w-md p-5 space-y-4">
            <div className="flex items-center justify-between">
              <div>
                <h3 className="text-sm font-bold text-[var(--text-primary)] flex items-center gap-2">
                  <SlidersHorizontal className="h-4 w-4 text-cyan-400" />
                  {L('Configure OCI Budget Guard', 'Atur Batas Biaya OCI')}
                </h3>
                <p className="text-[11px] font-mono text-[var(--text-muted)] mt-0.5">
                  {budgetModal.nodeId} · {budgetModal.currency}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setBudgetModal(null)}
                className="text-[var(--text-muted)] cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-3">
              <div className="grid grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="text-[11px] font-mono text-[var(--text-muted)]">
                    {L('Monthly Limit', 'Batas Bulanan')} ({budgetModal.currency})
                  </label>
                  <input
                    type="number"
                    step="0.01"
                    min="0.01"
                    required
                    value={budgetModal.amount}
                    onChange={(e) => setBudgetModal({ ...budgetModal, amount: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
                  />
                </div>
                <div className="space-y-1">
                  <label className="text-[11px] font-mono text-[var(--text-muted)]">
                    {L('Alert Trigger', 'Tipe Peringatan')}
                  </label>
                  <select
                    value={budgetModal.alertType}
                    onChange={(e) =>
                      setBudgetModal({
                        ...budgetModal,
                        alertType: e.target.value === 'FORECAST' ? 'FORECAST' : 'ACTUAL',
                      })
                    }
                    className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
                  >
                    <option value="ACTUAL">{L('Actual Spend (ACTUAL)', 'Biaya Aktual (ACTUAL)')}</option>
                    <option value="FORECAST">{L('Forecast Spend (FORECAST)', 'Proyeksi (FORECAST)')}</option>
                  </select>
                </div>
              </div>

              <div className="space-y-1">
                <label className="text-[11px] font-mono text-[var(--text-muted)]">
                  {L('Alert Email Recipient (leave blank for OCI Console email)', 'Email Penerima (kosongkan = email akun OCI otomatis)')}
                </label>
                <input
                  type="email"
                  value={budgetModal.recipients}
                  onChange={(e) => setBudgetModal({ ...budgetModal, recipients: e.target.value })}
                  placeholder={L('auto-detect from OCI IAM...', 'deteksi otomatis dari akun OCI...')}
                  className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
                />
              </div>

              <div className="space-y-1">
                <label className="text-[11px] font-mono text-[var(--text-muted)]">
                  {L('Budget Display Name', 'Nama Budget di OCI Console')}
                </label>
                <input
                  type="text"
                  value={budgetModal.budgetName}
                  onChange={(e) => setBudgetModal({ ...budgetModal, budgetName: e.target.value })}
                  className="w-full px-3 py-2 rounded-xl text-xs font-mono aurora-elevated text-[var(--text-primary)]"
                />
              </div>

              {budgetErr && (
                <div className="rounded-xl px-3 py-2 bg-rose-500/10 border border-rose-500/30 text-xs font-mono text-rose-400">
                  {budgetErr}
                </div>
              )}
            </div>

            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setBudgetModal(null)}
                className="px-3.5 py-2 rounded-xl text-xs aurora-elevated text-[var(--text-secondary)] cursor-pointer"
              >
                {L('Cancel', 'Batal')}
              </button>
              <button
                type="submit"
                disabled={budgetSaving}
                className="px-4 py-2 rounded-xl text-xs aurora-btn-primary cursor-pointer disabled:opacity-50"
              >
                {budgetSaving
                  ? L('Applying to OCI...', 'Menerapkan ke OCI...')
                  : L('Save to OCI Console', 'Simpan ke OCI Console')}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Account Tier Selector Modal (Free Tier 2/12 vs PAYG 4/24) */}
      {tierModal && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => !tierSaving && setTierModal(null)}
        >
          <div
            className="aurora-overlay rounded-2xl w-full max-w-md p-5 space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <div>
                <h3 className="text-sm font-bold text-[var(--text-primary)] flex items-center gap-2">
                  <ShieldCheck className="h-4 w-4 text-sky-400" />
                  {L('OCI Account Tier & Free Quota', 'Tipe Akun OCI & Kuota Gratis')}
                </h3>
                <p className="text-[11px] font-mono text-[var(--text-muted)] mt-0.5">
                  {tierModal.nodeId} ·{' '}
                  {tierModal.source === 'limits-api'
                    ? L('Verified via OCI Limits API', 'Terverifikasi via OCI Limits API')
                    : tierModal.source === 'manual'
                    ? L('Manual override active', 'Pengaturan manual aktif')
                    : L('Auto-detected from tenancy signals', 'Terdeteksi otomatis dari kapasitas akun')}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setTierModal(null)}
                className="text-[var(--text-muted)] cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-2">
              {(
                [
                  {
                    id: 'auto',
                    title: L('Auto-Detect (Recommended)', 'Deteksi Otomatis (Rekomendasi)'),
                    desc: L(
                      'Reads OCI Limits API (if `read limits` policy is enabled) or infers from A1 capacity & regions.',
                      'Membaca OCI Limits API (jika policy `read limits` aktif) atau mendeteksi dari kapasitas A1 & region.'
                    ),
                    active: tierModal.source !== 'manual',
                  },
                  {
                    id: 'free',
                    title: 'Free Tier · 2 OCPU / 12 GB',
                    desc: L(
                      'Always Free standard account: 2 OCPU, 12 GB RAM, 1,500 OCPU-h & 9,000 GB-h / month.',
                      'Akun Free Tier biasa: 2 OCPU, 12 GB RAM, batas 1,500 OCPU-jam & 9,000 GB-jam / bulan.'
                    ),
                    active: tierModal.source === 'manual' && tierModal.account === 'free',
                  },
                  {
                    id: 'payg',
                    title: 'PAYG · 4 OCPU / 24 GB',
                    desc: L(
                      'Pay As You Go upgraded account: 4 OCPU, 24 GB RAM, 3,000 OCPU-h & 18,000 GB-h / month.',
                      'Akun PAYG: 4 OCPU, 24 GB RAM, batas 3,000 OCPU-jam & 18,000 GB-jam / bulan.'
                    ),
                    active: tierModal.source === 'manual' && tierModal.account === 'payg',
                  },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  disabled={tierSaving}
                  onClick={() => saveAccountTier(opt.id)}
                  className={`w-full text-left rounded-xl p-3.5 transition-colors cursor-pointer disabled:opacity-50 ${
                    opt.active
                      ? 'seg-active'
                      : 'aurora-elevated hover:border-sky-400/35 text-[var(--text-primary)]'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2 text-xs font-semibold">
                    <span>{opt.title}</span>
                    {opt.active && <Check className="h-3.5 w-3.5 text-sky-400 shrink-0" />}
                  </div>
                  <p className="text-[11px] text-[var(--text-muted)] mt-1 leading-relaxed font-normal">
                    {opt.desc}
                  </p>
                </button>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

const TenancyPanel: React.FC<{
  node: OverviewNode
  syncing: boolean
  onSync: () => void
  onEditBudget: () => void
  onEditTier: () => void
}> = ({ node, syncing, onSync, onEditBudget, onEditTier }) => {
  const { L } = useI18n()
  const fo: FinOpsSnapshot | undefined = node.finops
  const curr = fo?.currency || 'USD'
  const a1Hours = fo?.sections?.find((s) => s.id === 'a1_hours')
  const [showIAMGuide, setShowIAMGuide] = useState(false)
  const needsIAM = fo ? !fo.iam_configured : false
  const isFreeTier = (fo?.account || 'payg').toLowerCase() === 'free'
  const tierBadge = isFreeTier ? 'FREE TIER · 2C/12G' : 'PAYG · 4C/24G'

  return (
    <div className="aurora-card rounded-2xl p-5 space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 pb-3.5 border-b border-[var(--border-subtle)]">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-base font-bold font-mono text-[var(--text-primary)]">{node.id}</h3>
            <span className="text-xs font-mono text-[var(--text-muted)]">
              {fo?.region || node.region}
            </span>
            <button
              type="button"
              onClick={onEditTier}
              title={L('Click to change account tier (Free Tier 2/12 vs PAYG 4/24)', 'Klik untuk ubah tipe akun (Free Tier 2/12 vs PAYG 4/24)')}
              className={`px-2 py-0.5 rounded-md text-[10px] font-mono font-semibold border cursor-pointer transition-colors ${
                isFreeTier
                  ? 'bg-slate-400/12 border-slate-400/25 text-[var(--text-secondary)] hover:border-sky-400/40'
                  : 'bg-sky-400/10 border-sky-400/25 text-sky-300 hover:border-sky-400/45'
              }`}
            >
              {tierBadge}
            </button>
          </div>
          <div className="text-[11px] font-mono text-[var(--text-muted)] mt-0.5">
            {fo
              ? `${L('Synced', 'Disinkronkan')} ${fmtRelative(fo.ts)}`
              : L('Syncing OCI...', 'Menyinkronkan OCI...')}
          </div>
        </div>

        <div className="flex items-center gap-2">
          <button
            onClick={() => setShowIAMGuide((v) => !v)}
            title={L('OCI IAM Policy Setup Guide', 'Panduan Policy IAM OCI')}
            className={`px-2.5 py-1.5 rounded-lg text-xs font-mono inline-flex items-center gap-1 cursor-pointer ${
              needsIAM
                ? 'bg-amber-500/15 border border-amber-500/30 text-amber-400'
                : 'aurora-elevated text-[var(--text-muted)] hover:text-[var(--text-primary)]'
            }`}
          >
            <KeyRound className="h-3.5 w-3.5" />
            IAM
          </button>
          <button
            onClick={onSync}
            disabled={syncing || node.status !== 'online'}
            className="px-3 py-1.5 rounded-lg text-xs font-mono aurora-elevated text-[var(--text-primary)] disabled:opacity-50 inline-flex items-center gap-1.5 cursor-pointer whitespace-nowrap"
          >
            <RefreshCw className={`h-3.5 w-3.5 text-cyan-400 ${syncing ? 'animate-spin' : ''}`} />
            {syncing ? L('Syncing...', 'Menyinkronkan...') : L('Sync OCI', 'Sinkronkan OCI')}
          </button>
        </div>
      </div>

      {/* Auto-Fill OCI IAM Policy Card (shown automatically if IAM isn't configured yet, or toggled via IAM button) */}
      {(needsIAM || showIAMGuide) && (
        <IAMAutoFillCard node={node} errors={fo?.errors} onVerify={onSync} verifying={syncing} />
      )}

      {!fo ? (
        <div className="py-10 text-center text-xs font-mono text-[var(--text-muted)]">
          {L(`Loading OCI Usage API report from ${node.id}...`, `Memuat laporan OCI Usage API dari ${node.id}...`)}
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-baseline gap-8">
            <div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {L('Month-to-Date (MTD)', 'Bulan Berjalan (MTD)')}
              </div>
              <div
                className={`text-2xl font-bold font-mono whitespace-nowrap mt-0.5 tabular ${
                  fo.cost_mtd > 0.009 ? 'text-rose-400' : 'text-[var(--text-primary)]'
                }`}
              >
                {fmtMoney(fo.cost_mtd, curr)}
              </div>
            </div>
            <div>
              <div className="text-[11px] text-[var(--text-muted)]">{L('Yesterday', 'Kemarin')}</div>
              <div className="text-lg font-semibold font-mono text-[var(--text-primary)] whitespace-nowrap mt-0.5">
                {fmtMoney(fo.cost_yesterday, curr)}
              </div>
            </div>
          </div>

          <BillingHistoryChart series={fo.cost_series || []} currency={curr} />

          {/* Monthly A1 Hours Burn-Rate Projection */}
          {a1Hours && a1Hours.rows.length > 0 && (
            <div className="aurora-elevated rounded-xl p-4 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
                  {L('Monthly Free Compute Hours (Resets 1st)', 'Kuota Jam Gratis Bulanan (Reset Tiap Tgl 1)')}
                </div>
                {(() => {
                  const safe = a1Hours.rows.every((r) => {
                    const proj = Number(r.values?.projected ?? 0)
                    const lim = Number(r.values?.limit ?? 1)
                    return proj <= lim
                  })
                  return (
                    <span
                      className={`text-[10px] font-mono font-bold px-2 py-0.5 rounded-md ${
                        safe
                          ? 'bg-sky-400/12 text-sky-300 border border-sky-400/25'
                          : 'bg-rose-500/15 text-rose-400 border border-rose-500/25'
                      }`}
                    >
                      {safe ? L('SAFE ($0)', 'AMAN ($0)') : L('OVER QUOTA', 'MELEBIHI KUOTA')}
                    </span>
                  )
                })()}
              </div>

              <div className="space-y-3.5">
                {a1Hours.rows.map((r, i) => {
                  const used = Number(r.values?.used ?? 0)
                  const proj = Number(r.values?.projected ?? 0)
                  const lim = Number(r.values?.limit ?? 1)
                  const usedPct = Math.min(100, (used / lim) * 100)
                  const projPct = Math.min(100, (proj / lim) * 100)
                  const isOver = proj > lim
                  const label =
                    r.cells[0] === 'OCPU-h'
                      ? L('CPU (OCPU-hours)', 'CPU (OCPU-jam)')
                      : r.cells[0] === 'GB-h'
                      ? L('RAM (GB-hours)', 'RAM (GB-jam)')
                      : r.cells[0]
                  return (
                    <div key={i} className="space-y-1.5">
                      <div className="flex items-baseline justify-between gap-2 text-xs">
                        <span className="font-medium text-[var(--text-primary)]">{label}</span>
                        <span className="font-mono text-[11px] text-[var(--text-muted)] whitespace-nowrap">
                          {L('Free limit:', 'Batas gratis:')}{' '}
                          <strong className="text-[var(--text-secondary)]">{r.cells[3]}</strong>
                        </span>
                      </div>

                      <div className="relative h-2 w-full rounded-full bg-slate-500/15 overflow-hidden">
                        <div
                          className={`absolute inset-y-0 left-0 rounded-full ${
                            isOver ? 'bg-rose-500/35' : 'bg-cyan-400/30'
                          }`}
                          style={{ width: `${projPct}%` }}
                          title={`${L('Month-end projection:', 'Estimasi akhir bulan:')} ${r.cells[2]}`}
                        />
                        <div
                          className="absolute inset-y-0 left-0 rounded-full"
                          style={{
                            width: `${usedPct}%`,
                            background: isOver
                              ? '#f43f5e'
                              : 'linear-gradient(90deg, #e2e8f0, #38bdf8)',
                          }}
                          title={`${L('Used:', 'Terpakai:')} ${r.cells[1]}`}
                        />
                      </div>

                      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] font-mono">
                        <span className="text-[var(--text-secondary)]">
                          {L('Used:', 'Terpakai:')}{' '}
                          <strong className="text-[var(--text-primary)]">{r.cells[1]}</strong>
                        </span>
                        <span className={isOver ? 'text-rose-400' : 'text-cyan-400'}>
                          {L('Month-end est:', 'Est. akhir bln:')}{' '}
                          <strong>~{r.cells[2]}</strong> ({Math.round((proj / lim) * 100)}%)
                        </span>
                      </div>
                    </div>
                  )
                })}
              </div>

              <p className="text-[11px] text-[var(--text-muted)] pt-1 border-t border-[var(--border-subtle)]">
                {L(
                  'Bright bar = used so far · Translucent bar = projected month-end total at 24/7 uptime.',
                  'Bar terang = sudah terpakai · Bar transparan = perkiraan akhir bulan jika VPS aktif 24/7.'
                )}
              </p>
            </div>
          )}

          {/* Always Free Capacity Quotas */}
          <div className="space-y-3">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
              {L('Always Free Capacity Quotas', 'Kuota Kapasitas Always Free')}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <QuotaItem label="A1 OCPU" used={fo.ocpu_used} limit={fo.ocpu_limit || (isFreeTier ? 2 : 4)} unit="OCPU" />
              <QuotaItem label="A1 RAM" used={fo.ram_gb_used} limit={fo.ram_gb_limit || (isFreeTier ? 12 : 24)} unit="GB" />
              <QuotaItem
                label={L('Boot Storage', 'Volume Boot')}
                used={fo.storage_used_gb}
                limit={fo.storage_limit_gb || 200}
                unit="GB"
              />
              <QuotaItem
                label="Egress MTD"
                used={fo.egress_used_gb}
                limit={fo.egress_limit_gb || 10240}
                unit="GB"
              />
            </div>
          </div>

          {/* 7d Idle Guardrail */}
          <div className="pt-4 border-t border-[var(--border-subtle)] space-y-3">
            <div className="flex items-center justify-between text-xs">
              <span className="font-medium text-[var(--text-primary)] inline-flex items-center gap-1.5">
                <ShieldCheck className="h-4 w-4 text-sky-400" />
                {L('7-Day Idle Guardrail (20% Reclaim Limit)', 'Proteksi Idle 7 Hari (Batas 20%)')}
              </span>
              <span className={`font-mono font-semibold ${fo.idle_safe ? 'text-sky-300' : 'text-amber-400'}`}>
                {fo.idle_safe ? L('SAFE', 'AMAN') : L('CHECK', 'PERLU CEK')}
              </span>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <IdleBar label={L('CPU 7d p95', 'CPU 7h p95')} value={fo.idle_cpu_p95} />
              <IdleBar label={L('RAM 7d p95', 'RAM 7h p95')} value={fo.idle_ram_p95} />
            </div>
          </div>

          {/* Orphan Block/Boot Volume Cost-Leak Detector ([22]) */}
          <div className="pt-4 border-t border-[var(--border-subtle)] space-y-2.5">
            <div className="flex items-center justify-between gap-2 text-xs">
              <span className="font-medium text-[var(--text-primary)] inline-flex items-center gap-1.5 min-w-0">
                <HardDrive className="h-4 w-4 text-sky-400 shrink-0" />
                <span className="truncate">{L('Unattached Volumes', 'Volume Tak Terpasang')}</span>
              </span>
              {fo.orphan_volumes && fo.orphan_volumes.length > 0 ? (
                <span className="px-2 py-0.5 rounded-full text-[10.5px] font-mono bg-amber-500/15 border border-amber-500/30 text-amber-300 whitespace-nowrap shrink-0">
                  {fo.orphan_volumes.length} {L('Unused', 'Idle')} ·{' '}
                  {fo.orphan_volumes.reduce((a, v) => a + v.size_gb, 0)} GB
                </span>
              ) : (
                <span className="inline-flex items-center gap-1 text-[11px] font-mono text-sky-300 whitespace-nowrap shrink-0">
                  <CheckCircle2 className="h-3.5 w-3.5 shrink-0" /> {L('0 Unused · Clean', '0 Idle · Bersih')}
                </span>
              )}
            </div>

            {fo.orphan_volumes && fo.orphan_volumes.length > 0 && (
              <div className="rounded-xl p-3 bg-amber-500/8 border border-amber-500/25 space-y-2">
                <div className="flex items-start gap-2 text-[11px] text-amber-200/90">
                  <AlertTriangle className="h-3.5 w-3.5 text-amber-400 shrink-0 mt-0.5" />
                  <span>
                    {L(
                      'Unattached volumes still consume your 200 GB Always Free storage quota. Delete unused volumes in OCI Console.',
                      'Volume yang tidak terpasang tetap memakan kuota penyimpanan Always Free 200 GB. Hapus yang tidak terpakai di OCI Console.'
                    )}
                  </span>
                </div>
                <div className="space-y-1.5">
                  {fo.orphan_volumes.map((ov) => (
                    <div
                      key={ov.id}
                      className="rounded-lg px-2.5 py-2 bg-[#050710]/70 border border-amber-500/20 flex flex-wrap items-center justify-between gap-2 text-[11px] font-mono"
                    >
                      <div className="min-w-0">
                        <span className="font-semibold text-[var(--text-primary)]">{ov.name || ov.id.slice(-10)}</span>
                        <span className="ml-1.5 px-1.5 py-0.2 rounded text-[9.5px] uppercase bg-amber-500/15 text-amber-300">
                          {ov.type}
                        </span>
                        <div className="text-[10px] text-[var(--text-muted)] mt-0.5">
                          {ov.compartment_name || 'root'}
                          {ov.availability_domain ? ` · ${ov.availability_domain}` : ''}
                          {ov.created_at ? ` · ${ov.created_at}` : ''}
                        </div>
                      </div>
                      <span className="font-bold text-amber-300 shrink-0">{ov.size_gb} GB</span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>

          {/* Auto-Discovered Compartments ([20]) & Live OCI Service Limits ([14]) */}
          {((fo.compartments && fo.compartments.length > 0) || (fo.service_limits && fo.service_limits.length > 0)) && (
            <div className="pt-4 border-t border-[var(--border-subtle)] space-y-3.5">
              {fo.compartments && fo.compartments.length > 0 && (
                <div className="space-y-2">
                  <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-1.5">
                    <FolderTree className="h-3.5 w-3.5 text-sky-400" />
                    {L(`Scanned Compartments (${fo.compartments.length})`, `Kompartemen Terdeteksi (${fo.compartments.length})`)}
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {fo.compartments.map((c) => (
                      <span
                        key={c.id}
                        className="px-2.5 py-1 rounded-lg text-[11px] font-mono aurora-elevated text-[var(--text-secondary)] inline-flex items-center gap-1.5"
                      >
                        <span className="text-[var(--text-primary)] font-semibold">{c.name}</span>
                        <span className="text-[10px] text-[var(--text-muted)]">
                          {c.instances} VM · {c.volumes} Vol
                        </span>
                      </span>
                    ))}
                  </div>
                </div>
              )}

              {fo.service_limits && fo.service_limits.length > 0 && (
                <div className="space-y-2.5">
                  <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)] flex items-center gap-1.5">
                    <Gauge className="h-3.5 w-3.5 text-cyan-400" />
                    {L('OCI Tenancy Service Limits', 'Kuota & Limit Layanan OCI')}
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    {fo.service_limits.map((sl) => {
                      const pct = sl.limit > 0 ? Math.min(100, (sl.used / sl.limit) * 100) : 0
                      return (
                        <div key={`${sl.service}:${sl.limit_name}`} className="aurora-elevated rounded-xl px-3 py-2.5 space-y-1.5">
                          <div className="flex items-center justify-between gap-2 text-[11px]">
                            <span className="font-medium text-[var(--text-secondary)] truncate">{sl.name}</span>
                            <span className="font-mono text-[var(--text-primary)] whitespace-nowrap">
                              {sl.used % 1 === 0 ? sl.used.toFixed(0) : sl.used.toFixed(1)} /{' '}
                              {sl.limit % 1 === 0 ? sl.limit.toFixed(0) : sl.limit.toFixed(1)} {sl.unit}
                            </span>
                          </div>
                          <ProgressBar value={pct} tone={pct >= 95 ? 'cyan' : 'aurora'} height={4} />
                        </div>
                      )
                    })}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* OCI Native Budget Guard ($0.01) & Email Alerts */}
          <BudgetGuardSection
            budgets={fo.budgets || []}
            currency={curr}
            online={node.status === 'online'}
            onEdit={onEditBudget}
          />
        </>
      )}
    </div>
  )
}

const IAMAutoFillCard: React.FC<{
  node: OverviewNode
  errors?: string[]
  onVerify: () => void
  verifying: boolean
}> = ({ node, errors, onVerify, verifying }) => {
  const { L } = useI18n()
  const { maskOCID } = usePrivacy()
  const [copiedKey, setCopiedKey] = useState('')
  const [ruleScope, setRuleScope] = useState<'compartment' | 'instance'>(
    node.compartment_ocid ? 'compartment' : 'instance'
  )

  const dgName = 'oci-monitor-anything-nodes'
  const policyName = 'oci-monitor-anything-policy'

  const matchingRule =
    ruleScope === 'compartment' && node.compartment_ocid
      ? `ANY {instance.compartment.id = '${node.compartment_ocid}'}`
      : node.instance_ocid
      ? `ANY {instance.id = '${node.instance_ocid}'}`
      : node.compartment_ocid
      ? `ANY {instance.compartment.id = '${node.compartment_ocid}'}`
      : `ANY {instance.compartment.id = '<your-compartment-or-tenancy-ocid>'}`

  const displayMatchingRule =
    ruleScope === 'compartment' && node.compartment_ocid
      ? `ANY {instance.compartment.id = '${maskOCID(node.compartment_ocid)}'}`
      : node.instance_ocid
      ? `ANY {instance.id = '${maskOCID(node.instance_ocid)}'}`
      : node.compartment_ocid
      ? `ANY {instance.compartment.id = '${maskOCID(node.compartment_ocid)}'}`
      : `ANY {instance.compartment.id = '<your-compartment-or-tenancy-ocid>'}`

  const policyStatements = [
    `Allow dynamic-group ${dgName} to read usage-reports in tenancy`,
    `Allow dynamic-group ${dgName} to manage usage-budgets in tenancy`,
    `Allow dynamic-group ${dgName} to read metrics in tenancy`,
    `Allow dynamic-group ${dgName} to read instance-family in tenancy`,
    `Allow dynamic-group ${dgName} to read volume-family in tenancy`,
    `Allow dynamic-group ${dgName} to read users in tenancy`,
    `Allow dynamic-group ${dgName} to read limits in tenancy`,
  ].join('\n')

  const copyText = (key: string, text: string) => {
    navigator.clipboard?.writeText(text)
    setCopiedKey(key)
    setTimeout(() => setCopiedKey((c) => (c === key ? '' : c)), 1500)
  }

  return (
    <div className="rounded-xl p-4 bg-amber-500/8 border border-amber-500/25 space-y-3.5 text-xs">
      <div className="flex items-start justify-between gap-2">
        <div>
          <div className="font-semibold text-amber-300 flex items-center gap-1.5">
            <KeyRound className="h-3.5 w-3.5" />
            {L('OCI Instance Principal IAM Setup (Zero API Keys)', 'Setup OCI Instance Principal IAM (Tanpa API Key)')}
          </div>
          <p className="text-[11px] text-[var(--text-secondary)] mt-0.5 leading-relaxed">
            {L(
              'Set up once in OCI Console → Identity & Security. Stay inside the Default Identity Domain (do not create a new domain).',
              'Pasang satu kali di OCI Console → Identity & Security. Tetap gunakan Domain bawaan Default (jangan buat Identity Domain baru).'
            )}
          </p>
        </div>
        <button
          onClick={onVerify}
          disabled={verifying}
          className="px-2.5 py-1 rounded-lg text-[11px] font-mono bg-amber-500/20 hover:bg-amber-500/30 text-amber-200 cursor-pointer shrink-0"
        >
          {verifying ? L('Checking...', 'Mengecek...') : L('Verify Now', 'Verifikasi')}
        </button>
      </div>

      {/* Step 1: Dynamic Group */}
      <div className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-[var(--text-muted)]">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="font-semibold text-[var(--text-secondary)]">
              1. Dynamic Group
            </span>
            <span className="text-[10.5px] font-mono">
              (Domains → Default → Dynamic groups)
            </span>
          </div>
          <button
            type="button"
            onClick={() => copyText('dg_name', dgName)}
            title={L('Click to copy Dynamic Group name', 'Klik untuk salin nama Dynamic Group')}
            className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#050710] border border-[var(--border-subtle)] hover:border-cyan-500/50 text-[var(--text-primary)] font-mono text-[11px] cursor-pointer transition-colors"
          >
            <span>{dgName}</span>
            {copiedKey === 'dg_name' ? (
              <Check className="h-3 w-3 text-sky-400 shrink-0" />
            ) : (
              <Copy className="h-3 w-3 text-cyan-400 shrink-0" />
            )}
          </button>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] font-mono text-[var(--text-muted)]">
          <div className="inline-flex items-center gap-1">
            <span>{L('Matching Rule:', 'Aturan (Matching Rule):')}</span>
            {node.compartment_ocid && node.instance_ocid && (
              <span className="inline-flex rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] p-0.5 ml-1">
                <button
                  type="button"
                  onClick={() => setRuleScope('compartment')}
                  className={`px-1.5 py-0.5 rounded text-[10px] cursor-pointer ${
                    ruleScope === 'compartment'
                      ? 'bg-cyan-500/20 text-cyan-300'
                      : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  Compartment
                </button>
                <button
                  type="button"
                  onClick={() => setRuleScope('instance')}
                  className={`px-1.5 py-0.5 rounded text-[10px] cursor-pointer ${
                    ruleScope === 'instance'
                      ? 'bg-cyan-500/20 text-cyan-300'
                      : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  Instance
                </button>
              </span>
            )}
          </div>
          <button
            type="button"
            onClick={() => copyText('dg', matchingRule)}
            className="inline-flex items-center gap-1 text-cyan-400 hover:text-cyan-300 cursor-pointer"
          >
            {copiedKey === 'dg' ? <Check className="h-3 w-3 text-sky-400" /> : <Copy className="h-3 w-3" />}
            {copiedKey === 'dg' ? L('Copied', 'Tersalin') : L('Copy Rule', 'Salin Rule')}
          </button>
        </div>
        <pre className="p-2.5 rounded-lg bg-[#050710] text-cyan-300 font-mono text-[11px] overflow-x-auto">
          {displayMatchingRule}
        </pre>
      </div>

      {/* Step 2: Policy Statements */}
      <div className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-[var(--text-muted)]">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="font-semibold text-[var(--text-secondary)]">
              2. {L('IAM Policy', 'Policy IAM')}
            </span>
            <span className="text-[10.5px] font-mono">
              (Policies → Root Compartment → Show manual editor)
            </span>
          </div>
          <button
            type="button"
            onClick={() => copyText('pol_name', policyName)}
            title={L('Click to copy Policy name', 'Klik untuk salin nama Policy')}
            className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#050710] border border-[var(--border-subtle)] hover:border-sky-400/50 text-[var(--text-primary)] font-mono text-[11px] cursor-pointer transition-colors"
          >
            <span>{policyName}</span>
            {copiedKey === 'pol_name' ? (
              <Check className="h-3 w-3 text-sky-400 shrink-0" />
            ) : (
              <Copy className="h-3 w-3 text-sky-400 shrink-0" />
            )}
          </button>
        </div>

        <div className="flex items-center justify-between text-[11px] font-mono text-[var(--text-muted)]">
          <span>{L('Policy Statements (7 lines):', 'Isi Policy (7 baris):')}</span>
          <button
            type="button"
            onClick={() => copyText('pol', policyStatements)}
            className="inline-flex items-center gap-1 text-cyan-400 hover:text-cyan-300 cursor-pointer"
          >
            {copiedKey === 'pol' ? <Check className="h-3 w-3 text-sky-400" /> : <Copy className="h-3 w-3" />}
            {copiedKey === 'pol' ? L('Copied', 'Tersalin') : L('Copy 7 Statements', 'Salin 7 Baris')}
          </button>
        </div>
        <pre className="p-2.5 rounded-lg bg-[#050710] text-slate-200 font-mono text-[10.5px] leading-relaxed overflow-x-auto">
          {policyStatements}
        </pre>
      </div>

      {errors && errors.length > 0 && (
        <div className="text-[10.5px] font-mono text-amber-300/90 pt-1 border-t border-amber-500/20 break-words">
          {errors.slice(0, 2).join(' · ')}
        </div>
      )}
    </div>
  )
}

const QuotaItem: React.FC<{ label: string; used: number; limit: number; unit: string }> = ({
  label,
  used,
  limit,
  unit,
}) => {
  const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0
  return (
    <div className="space-y-1.5 text-xs">
      <div className="flex justify-between gap-2">
        <span className="text-[var(--text-secondary)]">{label}</span>
        <span className="font-mono text-[var(--text-primary)] whitespace-nowrap">
          {used >= 100 ? used.toFixed(0) : used.toFixed(1)} / {limit >= 100 ? limit.toFixed(0) : limit} {unit}
        </span>
      </div>
      <ProgressBar value={pct} tone={pct >= 99 ? 'cyan' : 'aurora'} height={5} />
    </div>
  )
}

const IdleBar: React.FC<{ label: string; value: number | null }> = ({ label, value }) => {
  const v = value ?? 0
  const ok = v >= 20
  return (
    <div className="space-y-1.5 text-xs font-mono">
      <div className="flex justify-between">
        <span className="text-[var(--text-secondary)]">{label}</span>
        <span className={`inline-flex items-center gap-1 ${ok ? 'text-[var(--text-primary)]' : 'text-amber-400'}`}>
          {value !== null ? `${v.toFixed(1)}%` : '—'}
          {value !== null && ok && <CheckCircle2 className="h-3 w-3 text-sky-400" />}
        </span>
      </div>
      <ProgressBar value={v} tone={ok ? 'aurora' : 'amber'} threshold={20} height={5} />
    </div>
  )
}

const BudgetGuardSection: React.FC<{
  budgets: BudgetItem[]
  currency: string
  online: boolean
  onEdit: () => void
}> = ({ budgets, currency, online, onEdit }) => {
  const { L } = useI18n()
  const { maskEmail } = usePrivacy()
  const activeBudgets = budgets.filter((b) => (b.state || 'ACTIVE') === 'ACTIVE')
  const hasGuard = activeBudgets.some(
    (b) => (b.alert_rules?.length ?? 0) > 0 || (b.alert_rule_count ?? 0) > 0
  )

  return (
    <div className="pt-4 border-t border-[var(--border-subtle)] space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="font-medium text-[var(--text-primary)] inline-flex items-center gap-1.5">
          <Mail className="h-4 w-4 text-cyan-400" />
          {L('OCI Budget Guard & Email Alerts', 'Batas Biaya OCI & Notifikasi Email')}
        </span>
        <div className="flex items-center gap-2">
          <span className={`font-mono font-semibold ${hasGuard ? 'text-sky-300' : 'text-amber-400'}`}>
            {hasGuard ? L('ACTIVE', 'AKTIF') : L('NOT SET', 'BELUM TERPASANG')}
          </span>
          <button
            onClick={onEdit}
            disabled={!online}
            className="px-2 py-1 rounded-lg text-[11px] font-mono aurora-elevated hover:border-cyan-500/40 text-cyan-400 inline-flex items-center gap-1 cursor-pointer disabled:opacity-40"
          >
            <SlidersHorizontal className="h-3 w-3" />
            {hasGuard ? L('Edit Budget', 'Atur Budget') : L('Setup $0.01', 'Pasang $0.01')}
          </button>
        </div>
      </div>

      {activeBudgets.length === 0 ? (
        <div className="aurora-elevated rounded-xl px-3.5 py-2.5 text-xs text-[var(--text-muted)]">
          {L(
            'No active OCI budget guard found yet. Click "Setup $0.01" to create one automatically.',
            'Belum ada batas biaya OCI terpasang. Klik "Pasang $0.01" untuk membuatnya otomatis.'
          )}
        </div>
      ) : (
        <div className="space-y-2">
          {activeBudgets.map((b, idx) => {
            const curr = b.currency || currency || 'USD'
            const limitAmt = b.amount != null ? `${curr} ${b.amount.toFixed(2)}` : '—'
            const resetLabel =
              b.reset_period === 'MONTHLY'
                ? L('Monthly', 'Bulanan')
                : b.reset_period || L('Monthly', 'Bulanan')
            const rules = b.alert_rules || []

            return (
              <div key={`${b.name}-${idx}`} className="aurora-elevated rounded-xl p-3.5 space-y-2 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <CheckCircle2 className="h-3.5 w-3.5 text-sky-400 shrink-0" />
                    <span className="font-mono font-semibold text-[var(--text-primary)] truncate">
                      {b.name}
                    </span>
                    <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-slate-500/10 text-[var(--text-muted)]">
                      {resetLabel}
                    </span>
                  </div>
                  <span className="font-mono text-[11px] text-[var(--text-secondary)] whitespace-nowrap">
                    {L('Limit:', 'Batas:')} <strong className="text-[var(--text-primary)]">{limitAmt}</strong>
                  </span>
                </div>

                {rules.length > 0 ? (
                  <div className="space-y-1.5 pt-1 border-t border-[var(--border-subtle)]">
                    {rules.map((r, ri) => {
                      const typeLabel =
                        r.type === 'ACTUAL'
                          ? L('Actual Spend', 'Biaya Aktual')
                          : r.type === 'FORECAST'
                          ? L('Forecast', 'Proyeksi')
                          : r.type
                      const thrLabel =
                        r.threshold_type === 'PERCENTAGE'
                          ? `${r.threshold}%`
                          : `${curr} ${r.threshold.toFixed(2)}`
                      return (
                        <div
                          key={`${r.name}-${ri}`}
                          className="flex flex-wrap items-center justify-between gap-2 text-[11px] font-mono"
                        >
                          <span className="text-[var(--text-secondary)]">
                            {typeLabel} ≥ <strong className="text-[var(--text-primary)]">{thrLabel}</strong>
                          </span>
                          <span className="inline-flex items-center gap-1 text-cyan-400">
                            <Mail className="h-3 w-3 shrink-0" />
                            {maskEmail(r.recipients)}
                          </span>
                        </div>
                      )
                    })}
                  </div>
                ) : (
                  <div className="text-[11px] font-mono text-[var(--text-muted)] pt-1 border-t border-[var(--border-subtle)]">
                    {(b.alert_rule_count ?? 0) > 0
                      ? L(
                          `${b.alert_rule_count} email alert rule(s) active`,
                          `${b.alert_rule_count} aturan notifikasi email aktif`
                        )
                      : L('No email alert rules configured', 'Belum ada aturan peringatan email')}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
