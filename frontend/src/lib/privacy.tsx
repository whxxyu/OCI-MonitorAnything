import React, { createContext, useContext, useEffect, useMemo, useState } from 'react'

const STORAGE_KEY = 'oci-ma-privacy-mode'

export interface PrivacyContextValue {
  masked: boolean
  toggle: () => void
  maskIP: (val?: string | null) => string
  maskEmail: (val?: string | null) => string
  maskURL: (val?: string | null) => string
  maskDomain: (val?: string | null) => string
  maskOCID: (val?: string | null) => string
  maskCommand: (val: string) => string
  maskTarget: (val?: string | null) => string
}

const PrivacyContext = createContext<PrivacyContextValue | null>(null)

export const PrivacyProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [masked, setMasked] = useState<boolean>(() => localStorage.getItem(STORAGE_KEY) === '1')

  useEffect(() => {
    localStorage.setItem(STORAGE_KEY, masked ? '1' : '0')
  }, [masked])

  const value = useMemo<PrivacyContextValue>(
    () => ({
      masked,
      toggle: () => setMasked((v) => !v),

      maskIP: (val) => {
        const s = (val || '').trim()
        if (!s || s === '—' || s === 'local' || s === '127.0.0.1' || s === '::1') return s || '—'
        return masked ? '•••.•••.•••.•••' : s
      },

      maskEmail: (val) => {
        const s = (val || '').trim()
        if (!s || s === '—') return s || '—'
        if (!masked) return s
        return s
          .split(',')
          .map((part) => (part.includes('@') ? '•••@••••••' : '••••••'))
          .join(', ')
      },

      maskURL: (val) => {
        const s = (val || '').trim()
        if (!s || s === '—') return s || '—'
        if (!masked) return s
        const m = s.match(/^(https?|wss?):\/\//i)
        return m ? `${m[1].toLowerCase()}://••••••••••••` : '••••••••••••'
      },

      maskDomain: (val) => {
        const s = (val || '').trim()
        if (!s) return '—'
        const host = s.replace(/^https?:\/\//i, '').split('/')[0]
        return masked ? '••••••••••••' : host
      },

      maskOCID: (val) => {
        const s = (val || '').trim()
        if (!s) return ''
        if (!masked) return s
        const parts = s.split('.')
        if (parts.length >= 2 && parts[0] === 'ocid1') {
          return `ocid1.${parts[1]}.••••••••••••`
        }
        return 'ocid1.••••••••••••'
      },

      maskCommand: (val) => {
        if (!masked || !val) return val
        return val
          .replace(/(--hub-ws\s+)"[^"]+"/g, '$1"wss://••••••••••••/api/agent/ws"')
          .replace(/(--token\s+)"[^"]+"/g, '$1"••••••••••••••••"')
          .replace(/(HUB_WS_URL=)"[^"]+"/g, '$1"wss://••••••••••••/api/agent/ws"')
          .replace(/(AGENT_TOKEN=)"[^"]+"/g, '$1"••••••••••••••••"')
      },

      maskTarget: (val) => {
        const s = (val || '').trim()
        if (!s || !masked) return s || '—'
        if (/^(https?|wss?):\/\//i.test(s)) {
          const m = s.match(/^(https?|wss?):\/\//i)
          return `${m ? m[1].toLowerCase() : 'https'}://••••••••••••`
        }
        if (/^\d{1,3}(\.\d{1,3}){3}(:\d+)?$/.test(s)) {
          return '•••.•••.•••.•••'
        }
        if (s.includes('@')) {
          return '•••@••••••'
        }
        return s
      },
    }),
    [masked]
  )

  return <PrivacyContext.Provider value={value}>{children}</PrivacyContext.Provider>
}

export function usePrivacy(): PrivacyContextValue {
  const ctx = useContext(PrivacyContext)
  if (!ctx) {
    throw new Error('usePrivacy must be used inside PrivacyProvider')
  }
  return ctx
}
