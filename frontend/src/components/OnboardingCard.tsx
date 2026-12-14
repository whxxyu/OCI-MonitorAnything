import React, { useState } from 'react'
import { ArrowRight, CheckCircle2, Circle, Rocket, X } from 'lucide-react'
import type { NavTab, OverviewPayload } from '../types'
import { useI18n } from '../lib/i18n'

const DISMISS_KEY = 'oci-ma-onboarding-dismissed'

interface OnboardingCardProps {
  data: OverviewPayload
  demoMode?: boolean
  telegramConfigured?: boolean
  onNavigate: (tab: NavTab) => void
  onAddNode?: () => void
}

export const OnboardingCard: React.FC<OnboardingCardProps> = ({
  data,
  demoMode = false,
  telegramConfigured = false,
  onNavigate,
  onAddNode,
}) => {
  const { L } = useI18n()
  const [dismissed, setDismissed] = useState<boolean>(
    () => typeof window !== 'undefined' && localStorage.getItem(DISMISS_KEY) === '1'
  )

  const hasAgent = data.nodes.length > 0
  const hasIAM = data.nodes.some((n) => Boolean(n.finops?.iam_configured))
  const hasProbes = data.probes.length > 0
  const hasChannel = Boolean(telegramConfigured)

  const steps = [
    {
      id: 'agent',
      done: hasAgent,
      title: L('Connect an OCI Server Agent', 'Hubungkan Agen Server OCI'),
      desc: L('Install the lightweight Go agent on your first VPS', 'Pasang agen Go ringan di VPS Oracle pertama Anda'),
      actionLabel: L('Add Server', 'Tambah Server'),
      onClick: () => (onAddNode ? onAddNode() : onNavigate('pulse')),
    },
    {
      id: 'iam',
      done: hasIAM,
      title: L('Enable Read-Only OCI FinOps IAM', 'Aktifkan IAM FinOps OCI Read-Only'),
      desc: L('Track Always Free $0 billing, quotas & idle guard', 'Pantau tagihan $0 Always Free, kuota & proteksi idle'),
      actionLabel: L('Setup IAM', 'Atur IAM'),
      onClick: () => onNavigate('finops'),
    },
    {
      id: 'probes',
      done: hasProbes,
      title: L('Monitor an HTTPS Endpoint & SSL', 'Pantau Endpoint HTTPS & SSL'),
      desc: L('Watch TTFB uptime and TLS expiry alerts automatically', 'Pantau latensi TTFB dan peringatan sertifikat TLS'),
      actionLabel: L('Add Endpoint', 'Tambah Endpoint'),
      onClick: () => onNavigate('endpoints'),
    },
    {
      id: 'alerts',
      done: hasChannel,
      title: L('Configure Telegram or Web Push Alerts', 'Aktifkan Alert Telegram atau Web Push'),
      desc: L('Receive instant alerts and enable optional 2FA', 'Terima notifikasi instan dan aktifkan 2FA opsional'),
      actionLabel: L('Open Settings', 'Buka Pengaturan'),
      onClick: () => onNavigate('settings'),
    },
  ]

  const completed = steps.filter((s) => s.done).length

  if (demoMode || dismissed || completed === steps.length) {
    return null
  }

  const pct = Math.round((completed / steps.length) * 100)

  const handleDismiss = () => {
    setDismissed(true)
    try {
      localStorage.setItem(DISMISS_KEY, '1')
    } catch {
      // ignore storage quota errors
    }
  }

  return (
    <section className="aurora-card rounded-2xl p-4 sm:p-5 space-y-3.5 border-sky-500/25">
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-center gap-2.5 min-w-0">
          <div className="h-8 w-8 rounded-xl bg-sky-500/15 border border-sky-400/30 flex items-center justify-center text-sky-400 shrink-0">
            <Rocket className="h-4 w-4" />
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h2 className="text-xs sm:text-sm font-bold text-[var(--text-primary)] truncate">
                {L('Quick Setup Checklist', 'Panduan Setup Awal')}
              </h2>
              <span className="px-1.5 py-0.5 rounded-md text-[10px] font-mono bg-sky-500/15 text-sky-300 shrink-0">
                {completed}/{steps.length}
              </span>
            </div>
            <p className="text-[11px] text-[var(--text-muted)]">
              {L(
                'Complete these steps to unlock full OCI Always Free protection.',
                'Lengkapi langkah berikut untuk memaksimalkan proteksi OCI Always Free.'
              )}
            </p>
          </div>
        </div>
        <button
          onClick={handleDismiss}
          title={L('Dismiss checklist', 'Sembunyikan panduan')}
          className="p-1 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer shrink-0"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <div className="h-1.5 rounded-full bg-[var(--ring-track)] overflow-hidden">
        <div
          className="h-full rounded-full transition-all duration-300"
          style={{
            width: `${pct}%`,
            background: 'linear-gradient(90deg, #e2e8f0, #38bdf8)',
          }}
        />
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-2.5">
        {steps.map((step) => (
          <div
            key={step.id}
            className={`rounded-xl p-3 border flex flex-col justify-between gap-2.5 transition-colors ${
              step.done
                ? 'bg-sky-500/5 border-sky-500/20 opacity-75'
                : 'aurora-elevated border-[var(--border-subtle)] hover:border-sky-400/35'
            }`}
          >
            <div className="flex items-start gap-2">
              {step.done ? (
                <CheckCircle2 className="h-4 w-4 text-sky-400 shrink-0 mt-0.5" />
              ) : (
                <Circle className="h-4 w-4 text-[var(--text-muted)] shrink-0 mt-0.5" />
              )}
              <div className="min-w-0">
                <div className={`text-xs font-semibold ${step.done ? 'line-through text-[var(--text-muted)]' : 'text-[var(--text-primary)]'}`}>
                  {step.title}
                </div>
                <div className="text-[10.5px] text-[var(--text-muted)] mt-0.5 leading-snug">
                  {step.desc}
                </div>
              </div>
            </div>
            {!step.done && (
              <button
                onClick={step.onClick}
                className="self-start text-[11px] font-mono text-sky-400 hover:text-sky-300 inline-flex items-center gap-1 cursor-pointer"
              >
                {step.actionLabel} <ArrowRight className="h-3 w-3" />
              </button>
            )}
          </div>
        ))}
      </div>
    </section>
  )
}
