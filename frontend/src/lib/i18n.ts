import React, { createContext, useContext, useEffect, useState } from 'react'

export type Lang = 'en' | 'id'

let activeLang: Lang = 'en'

export function getActiveLang(): Lang {
  return activeLang
}

interface I18nCtx {
  lang: Lang
  setLang: (l: Lang) => void
  L: (en: string, id: string) => string
}

const I18nContext = createContext<I18nCtx>({
  lang: 'en',
  setLang: () => {},
  L: (en) => en,
})

export const I18nProvider: React.FC<{
  defaultLang?: Lang
  children: React.ReactNode
}> = ({ defaultLang = 'en', children }) => {
  const [lang, setLangState] = useState<Lang>(() => {
    const saved = localStorage.getItem('oci-ma-lang') ?? localStorage.getItem('oci-noc-lang')
    if (saved === 'en' || saved === 'id') return saved
    return defaultLang
  })

  // Apply server default_lang if user has never manually toggled
  useEffect(() => {
    const saved = localStorage.getItem('oci-ma-lang') ?? localStorage.getItem('oci-noc-lang')
    if (!saved && (defaultLang === 'en' || defaultLang === 'id')) {
      setLangState(defaultLang)
    }
  }, [defaultLang])

  useEffect(() => {
    activeLang = lang
    document.documentElement.lang = lang
  }, [lang])

  const setLang = (l: Lang) => {
    activeLang = l
    localStorage.setItem('oci-ma-lang', l)
    setLangState(l)
  }

  activeLang = lang

  const L = (en: string, id: string) => (lang === 'id' ? id : en)

  return React.createElement(I18nContext.Provider, { value: { lang, setLang, L } }, children)
}

export function useI18n(): I18nCtx {
  return useContext(I18nContext)
}

export function shortCity(region: string | undefined | null, lang: Lang = activeLang): string {
  const r = (region || '').trim().toLowerCase()
  if (!r) return ''
  const parts = r.split('-')
  if (parts.length >= 3) {
    const city = parts[1]
    if (city === 'singapore' && lang === 'id') return 'Singapura'
    return city.charAt(0).toUpperCase() + city.slice(1)
  }
  return region || ''
}
