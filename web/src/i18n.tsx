import { createContext, useContext, useLayoutEffect, useState, type ReactNode } from 'react'
import { english } from './en'

type Language = 'tr' | 'en'
type Message = keyof typeof english
const storageKey = 'findaso.language'

function readLanguage(): Language {
  try {
    return localStorage.getItem(storageKey) === 'tr' ? 'tr' : 'en'
  } catch {
    return 'en'
  }
}

function createLocale(language: Language) {
  const locale = language === 'en' ? 'en-US' : 'tr-TR'
  const numbers = new Intl.NumberFormat(locale)
  const dates = new Intl.DateTimeFormat(locale, {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
  const regions = new Intl.DisplayNames(language, { type: 'region' })
  const languages = new Intl.DisplayNames(language, { type: 'language' })
  const prices = new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 6 })
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })

  function t(key: Message, values?: Record<string, string | number>) {
    const message = language === 'tr' ? key : english[key]
    const template = typeof message === 'string' ? message : message[(values?.count ?? 1) === 1 ? 0 : 1]
    if (!values) return template
    return template.replace(/\{(\w+)\}/g, (placeholder, name) => {
      const value = values[name]
      if (value === undefined) return placeholder
      return typeof value === 'number' ? numbers.format(value) : value
    })
  }

  // API validation errors use Turkish messages. Keep unknown diagnostics intact.
  function errorText(message: string) {
    if (language === 'tr' || !message) return message
    if (Object.hasOwn(english, message)) return t(message as Message)
    const limit = /^Sınır 1 ile (\d+) arasında olmalı\.$/.exec(message)
    return limit ? t('Sınır 1 ile {max} arasında olmalı.', { max: limit[1] }) : message
  }

  return {
    language,
    locale,
    t,
    errorText,
    languages,
    prices,
    percent,
    fmt: (n: number) => (n == null ? '—' : numbers.format(n)),
    date(value?: string | null) {
      const time = value ? Date.parse(value) : NaN
      return Number.isFinite(time) ? dates.format(time) : '—'
    },
    countryName: (code: string) => (/^[A-Z]{2}$/.test(code) ? regions.of(code) || code : code),
  }
}

const locales = { tr: createLocale('tr'), en: createLocale('en') }
const LanguageContext = createContext<
  | (ReturnType<typeof createLocale> & {
      setLanguage: (value: string) => void
      storageFailed: boolean
    })
  | null
>(null)

export function LanguageProvider({ children }: { children: ReactNode }) {
  const [language, update] = useState(readLanguage)
  const [storageFailed, setFailed] = useState(false)
  useLayoutEffect(() => {
    document.documentElement.lang = language
  }, [language])

  function setLanguage(value: string) {
    if (value !== 'tr' && value !== 'en') return
    update(value)
    try {
      localStorage.setItem(storageKey, value)
      setFailed(false)
    } catch {
      setFailed(true)
    }
  }

  return (
    <LanguageContext.Provider value={{ ...locales[language], setLanguage, storageFailed }}>
      {children}
    </LanguageContext.Provider>
  )
}

export function useI18n() {
  const context = useContext(LanguageContext)
  if (!context) throw new Error('Missing LanguageProvider')
  return context
}
