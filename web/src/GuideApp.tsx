import { useEffect, useRef, useState } from 'react'
import { Check, LoaderCircle, Search, X } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { useI18n } from './i18n'
import { api, ApiError, AppIcon, Flag, hasMinKeywordLength, validAppId, type Market } from './shared'

export type AppChoice = { track_id: string; name: string; artist: string; icon?: string }

// URLs (even malformed ones) and IDs belong to the local parser only.
export function appName(input: string) {
  const name = input.trim()
  if (!hasMinKeywordLength(name) || /^(?:[\d ]+$|www\.|apps\.apple\.com\b)|:\/\/|[/\\?#@\p{Cc}]/iu.test(name))
    return ''
  return name
}

export function AppLabel({ app }: { app: AppChoice }) {
  return (
    <>
      <AppIcon app={app} size={36} lazy />
      <span className="min-w-0 flex-1">
        <strong className="block truncate text-[13px] font-semibold">{app.name || app.track_id}</strong>
        <span className="block truncate text-xs text-slate-500">
          {app.artist && app.artist + ' · '}ID {app.track_id}
        </span>
      </span>
    </>
  )
}

export function GuideApp({
  market,
  input,
  selected,
  edit,
  invalid,
}: {
  market: Market
  input: string
  selected?: AppChoice
  edit: (value: string, choice?: AppChoice) => void
  invalid: boolean
}) {
  const { t, countryName } = useI18n()
  const field = useRef<HTMLInputElement>(null)
  const [retry, setRetry] = useState(0)
  const [active, highlight] = useState(-1)
  const [composing, compose] = useState(false)
  const name = selected || composing ? '' : appName(input)
  const key = name && JSON.stringify({ name, country: market.country, locale: market.locale })
  const [reply, setReply] = useState<{ key: string; apps?: AppChoice[]; status?: number }>()
  const current = key && key === reply?.key ? reply : undefined
  const apps = current?.apps ?? []
  const busy = !!key && !current
  useEffect(() => {
    if (!key) return
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      try {
        const matches = await api<AppChoice[]>('/apps/find', {
          method: 'POST',
          body: key,
          signal: controller.signal,
        })
        if (!controller.signal.aborted)
          setReply({ key, apps: matches.filter((app) => validAppId(app.track_id)) })
      } catch (err) {
        if (!controller.signal.aborted) setReply({ key, status: err instanceof ApiError ? err.status : 500 })
      }
    }, 500)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [key, retry])
  useEffect(() => {
    if (active >= 0) document.getElementById('guide-match-' + active)?.scrollIntoView({ block: 'nearest' })
  }, [active])
  function choose(app: AppChoice) {
    edit(app.track_id, app)
    highlight(-1)
    field.current?.focus()
  }
  return (
    <>
      <div className="guide-label flex flex-wrap justify-between gap-2">
        <label htmlFor="guide-app">{t('Uygulama adı, bağlantısı veya ID’si')}</label>
        <span className="inline-flex items-center gap-1.5 font-medium text-slate-600">
          <Flag code={market.country} />
          {countryName(market.country)} · {market.locale}
        </span>
      </div>
      <div className="relative">
        <Search
          className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-slate-400"
          size={16}
        />
        <Input
          id="guide-app"
          ref={field}
          className="px-10!"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          value={selected?.name || input}
          placeholder={t('App Store’da ara…')}
          aria-invalid={invalid}
          aria-describedby="guide-help"
          role="combobox"
          aria-autocomplete="list"
          aria-expanded={!!apps.length}
          aria-controls={apps.length ? 'guide-matches' : undefined}
          aria-activedescendant={apps[active] ? 'guide-match-' + active : undefined}
          onCompositionStart={() => compose(true)}
          onCompositionEnd={() => compose(false)}
          onChange={(e) => {
            highlight(-1)
            edit(e.target.value)
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || !key) return
            if (e.key === 'Enter') {
              e.preventDefault()
              if (apps[active]) choose(apps[active])
            } else if (apps.length && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
              e.preventDefault()
              highlight(
                e.key === 'ArrowDown'
                  ? Math.min(apps.length - 1, active + 1)
                  : active <= 0
                    ? apps.length - 1
                    : active - 1,
              )
            }
          }}
        />
        {input && (
          <button
            type="button"
            className="absolute top-0 right-0 grid size-10 place-items-center text-slate-500 hover:text-slate-900"
            aria-label={t('Alanı temizle')}
            onClick={() => {
              edit('')
              highlight(-1)
              field.current?.focus()
            }}
          >
            <X size={16} />
          </button>
        )}
      </div>
      <div id="guide-help" role="status" className="mt-2 text-xs leading-5 text-slate-600">
        {selected ? (
          <div className="flex items-center gap-3 rounded-lg border border-indigo-200 bg-indigo-50/60 p-3 text-slate-900">
            <AppLabel app={selected} />
            <Check className="shrink-0 text-indigo-600" size={18} />
          </div>
        ) : busy ? (
          <span className="inline-flex items-center gap-2">
            <LoaderCircle className="animate-spin" size={14} />
            {t('App Store’da aranıyor…')}
          </span>
        ) : current?.status ? (
          <>
            {current.status === 429
              ? t('App Store istek sınırına ulaşıldı. Biraz bekleyin veya bağlantı kullanın.')
              : t('Arama tamamlanamadı. Bağlantı veya ID ile de devam edebilirsiniz.')}
            <button
              type="button"
              className="ml-2 font-semibold text-indigo-700 underline"
              onClick={() => {
                setReply(undefined)
                setRetry((v) => v + 1)
                field.current?.focus()
              }}
            >
              {t('Tekrar dene')}
            </button>
          </>
        ) : current ? (
          apps.length ? (
            t('Listeden uygulamanızı seçin.')
          ) : (
            t('Bu pazarda sonuç bulunamadı. Başka bir ad, bağlantı veya ID deneyin.')
          )
        ) : (
          t(
            'Aramak için en az iki harf veya rakam yazın. App Store bağlantısını veya uygulama ID’sini de yapıştırabilirsiniz.',
          )
        )}
      </div>
      {!!apps.length && (
        <div
          id="guide-matches"
          role="listbox"
          aria-label={t('App Store sonuçları')}
          className="mt-2 max-h-[218px] overflow-y-auto overscroll-contain rounded-lg border bg-white p-1"
        >
          {apps.map((app, i) => (
            <button
              key={app.track_id}
              id={'guide-match-' + i}
              type="button"
              tabIndex={-1}
              role="option"
              aria-selected={active === i}
              onClick={() => choose(app)}
              className="flex w-full items-center gap-3 rounded-md px-2 py-2 text-left hover:bg-slate-50 aria-selected:bg-indigo-50"
            >
              <AppLabel app={app} />
            </button>
          ))}
        </div>
      )}
    </>
  )
}
