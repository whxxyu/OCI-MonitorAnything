import React, { useEffect, useState } from 'react'
import { AlertCircle, ArrowLeft, ArrowRight, Eye, EyeOff, KeyRound, Lock, ShieldCheck, User } from 'lucide-react'
import { api } from '../lib/api'
import { useI18n } from '../lib/i18n'
import { BrandMark } from './BrandMark'

export const LoginView: React.FC<{
  appName?: string
  appVersion?: string
  demoMode?: boolean
  onSuccess: (username: string) => void
}> = ({ appName = 'OCI-MonitorAnything', appVersion = '', demoMode = false, onSuccess }) => {
  const { L } = useI18n()
  const [username, setUsername] = useState(demoMode ? 'admin' : '')
  const [password, setPassword] = useState(demoMode ? 'demo' : '')
  const [totpCode, setTotpCode] = useState('')
  const [step, setStep] = useState<'creds' | 'totp'>('creds')
  const [showPass, setShowPass] = useState(false)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (demoMode && !username && !password) {
      setUsername('admin')
      setPassword('demo')
    }
  }, [demoMode])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const res = await api.login(username.trim(), password, step === 'totp' ? totpCode.trim() : '')
      if (res.requires_2fa) {
        setStep('totp')
        setTotpCode('')
        return
      }
      if (res.authenticated) {
        onSuccess(res.username || username.trim())
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : L('Authentication failed', 'Autentikasi gagal'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="min-h-screen aurora-canvas flex items-center justify-center px-5 py-10 relative overflow-hidden">
      {/* Subtle studio radial halo behind the centerpiece */}
      <div
        className="pointer-events-none absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 w-[560px] h-[560px] rounded-full opacity-55"
        style={{
          background:
            'radial-gradient(circle, rgba(56,189,248,0.11) 0%, rgba(226,232,240,0.04) 36%, transparent 70%)',
        }}
      />

      <div className="relative z-10 w-full max-w-[396px] space-y-6">
        <div className="flex flex-col items-center text-center space-y-3">
          <div className="p-1.5 rounded-2xl aurora-elevated shadow-[0_12px_32px_-12px_rgba(56,189,248,0.35)]">
            <BrandMark size={48} />
          </div>
          <div className="space-y-1">
            <div className="text-[10px] font-mono uppercase tracking-[0.22em] text-sky-400 font-semibold">
              {L('Oracle Cloud Control Plane', 'Panel Kontrol Oracle Cloud')}
            </div>
            <h1 className="text-xl font-bold tracking-tight text-[var(--text-primary)] leading-tight">
              {appName}
            </h1>
            <p className="text-xs text-[var(--text-muted)]">
              {L('Always Free FinOps · Telemetry · Fleet Operations', 'FinOps Always Free · Telemetri · Operasi Server')}
            </p>
          </div>
        </div>

        <form onSubmit={handleSubmit} className="luxury-hero rounded-2xl p-6 sm:p-7 space-y-4">
          {demoMode && step === 'creds' && (
            <div className="rounded-xl px-3 py-2 text-xs font-mono bg-sky-500/10 border border-sky-400/25 text-sky-300">
              {L('Live Demo — credentials pre-filled (admin / demo)', 'Demo Langsung — akun sudah terisi (admin / demo)')}
            </div>
          )}

          {step === 'creds' ? (
            <>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-[var(--text-secondary)] block">
                  {L('Username', 'Nama Pengguna')}
                </label>
                <div className="relative">
                  <User className="h-4 w-4 text-[var(--text-muted)] absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type="text"
                    autoFocus
                    autoComplete="username"
                    autoCapitalize="none"
                    spellCheck={false}
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    placeholder={L('Enter username', 'Masukkan nama pengguna')}
                    className="w-full pl-10 pr-3.5 py-2.5 rounded-xl text-sm font-mono aurora-elevated text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:outline-none focus:border-cyan-500"
                    required
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <label className="text-xs font-medium text-[var(--text-secondary)] block">
                  {L('Password', 'Kata Sandi')}
                </label>
                <div className="relative">
                  <Lock className="h-4 w-4 text-[var(--text-muted)] absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type={showPass ? 'text' : 'password'}
                    autoComplete="current-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={L('Enter password', 'Masukkan kata sandi')}
                    className="w-full pl-10 pr-10 py-2.5 rounded-xl text-sm font-mono aurora-elevated text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:outline-none focus:border-cyan-500"
                    required
                  />
                  <button
                    type="button"
                    tabIndex={-1}
                    onClick={() => setShowPass((v) => !v)}
                    aria-label={showPass ? L('Hide password', 'Sembunyikan kata sandi') : L('Show password', 'Tampilkan kata sandi')}
                    className="absolute right-3 top-1/2 -translate-y-1/2 text-[var(--text-muted)] hover:text-[var(--text-primary)] cursor-pointer"
                  >
                    {showPass ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                  </button>
                </div>
              </div>
            </>
          ) : (
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-sky-300 inline-flex items-center gap-1.5">
                  <KeyRound className="h-3.5 w-3.5" />
                  {L('Two-Factor Verification', 'Verifikasi Dua Faktor (2FA)')}
                </span>
                <button
                  type="button"
                  onClick={() => {
                    setStep('creds')
                    setError('')
                    setTotpCode('')
                  }}
                  className="text-[11px] font-mono text-[var(--text-muted)] hover:text-[var(--text-primary)] inline-flex items-center gap-1 cursor-pointer"
                >
                  <ArrowLeft className="h-3 w-3" />
                  {L('Back', 'Kembali')}
                </button>
              </div>
              <p className="text-xs text-[var(--text-muted)]">
                {L(
                  'Enter the 6-digit code from your authenticator app.',
                  'Masukkan kode 6 digit dari aplikasi autentikator Anda.'
                )}
              </p>
              <input
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                autoFocus
                maxLength={7}
                value={totpCode}
                onChange={(e) => setTotpCode(e.target.value.replace(/[^0-9]/g, '').slice(0, 6))}
                placeholder="000000"
                className="w-full px-4 py-3 rounded-xl text-center text-xl tracking-[0.45em] font-mono font-bold aurora-elevated text-[var(--text-primary)] placeholder:text-[var(--text-muted)]/40 focus:outline-none focus:border-cyan-500"
                required
              />
            </div>
          )}

          {error && (
            <div className="flex items-center gap-2 p-3 rounded-xl bg-rose-500/10 border border-rose-500/30 text-xs text-rose-400">
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          <button
            type="submit"
            disabled={loading || (step === 'totp' && totpCode.length < 6)}
            className="w-full py-2.5 px-4 rounded-xl aurora-btn-primary text-sm flex items-center justify-center gap-2 disabled:opacity-50 cursor-pointer mt-1"
          >
            {loading
              ? L('Verifying...', 'Memverifikasi...')
              : step === 'totp'
              ? L('Verify & Sign In', 'Verifikasi & Masuk')
              : demoMode
              ? L('Enter Live Demo', 'Masuk Demo Langsung')
              : L('Sign In', 'Masuk')}
            {!loading && <ArrowRight className="h-4 w-4" />}
          </button>
        </form>

        <div className="space-y-1.5 text-center">
          <div className="flex items-center justify-center gap-1.5 px-1 text-[11px] font-mono text-[var(--text-muted)]">
            <ShieldCheck className="h-3.5 w-3.5 text-sky-400 shrink-0" />
            <span>{L('Encrypted Session · Rate-Limited', 'Sesi Terenkripsi · Pembatasan Akses Aktif')}</span>
          </div>
          <div className="text-[10.5px] font-mono text-[var(--text-muted)]/80 space-x-1.5">
            {appVersion && (
              <>
                <a
                  href="https://github.com/whxxyu/OCI-MonitorAnything/releases"
                  target="_blank"
                  rel="noreferrer"
                  className="text-sky-400/90 hover:text-sky-300 transition-colors"
                >
                  {appVersion}
                </a>
                <span>·</span>
              </>
            )}
            <span>
              Powered by{' '}
              <a
                href="https://github.com/whxxyu/OCI-MonitorAnything"
                target="_blank"
                rel="noreferrer"
                className="text-[var(--text-secondary)] hover:text-sky-400 transition-colors"
              >
                whxxyu
              </a>
            </span>
          </div>
        </div>
      </div>
    </div>
  )
}
