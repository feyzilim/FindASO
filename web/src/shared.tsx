import { readGuide } from './guidePreferences'
import { useI18n } from '@/i18n'
import { SearchSelect } from '@/components/ui/combobox'
import { createContext, useContext, useEffect, useRef, useState, useCallback, type ReactNode } from 'react'
import { AlertCircle, AppWindow, ChevronLeft, ChevronRight, Inbox, LoaderCircle, Search } from 'lucide-react'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'

export type Market = { country: string; locale: string }
export interface Store {
  country: string
  name: string
  default_locale: string
  additional_locales: string[]
}
export interface AppInfo {
  track_id: string
  name: string
  icon: string
  genre: string
  artist: string
  version: string
  updated_at: string
  tracked_keywords: number
  ranked_keywords: number
  top_10_keywords: number
  market_country: string | null
  market_locale: string | null
}
export type Run = Market & {
  term: string
  watch_id: number
  run_id: number
  result_count: number
  scheduled_at: string
}
export interface Overview {
  counts: { apps: number; keywords: number; ranks: number; searches: number; ads: number; countries: number }
  apps: AppInfo[]
  countries: { country: string; searches: number }[]
  recent: Run[]
  lookup_targets: (Market & { track_id: string; next_at: string })[]
}
export type AdsSessionState = {
  health: 'none' | 'active' | 'retry' | 'suspected' | 'expired'
  age_seconds: number
  failures: number
  html_503s: number
  measurement_minutes: number
  measurement_started_at: string | null
  history: {
    run_id: number
    started_at: string
    gap_seconds: number | null
    http_status: number
    terms: number
    row_count: number | null
    measurement_minutes: number | null
  }[]
  state: 'none' | 'active' | 'expired'
  storage: boolean
  app_id: number | string | null
  saved_at: string | null
  checked_at: string | null
  expired_at: string | null
  next_at: string | null
  last_run_id: number | null
  last_error: string
}

export type SearchPreset = Partial<Run> & { track?: boolean; onStopped?: () => void }
type PanelState = {
  overview?: Overview
  status: any
  adsSession: ReturnType<typeof useData<AdsSessionState>>
  locales: Store[]
  refresh: () => void
  notify: (message: string, kind?: 'error' | 'success') => void
  openResult: (id: number) => void
  openApp: (id: string, country?: string, locale?: string) => void
  newSearch: (preset?: SearchPreset) => void
  openAdd: () => void
}
export const Panel = createContext<PanelState>(null!)
export const usePanel = () => useContext(Panel)
export function go(page: string, params: Record<string, string | number> = {}) {
  const query = new URLSearchParams(Object.entries(params).map(([k, v]) => [k, String(v)])).toString()
  location.hash = page + (query ? '?' + query : '')
}
export function params() {
  return new URLSearchParams(location.hash.split('?')[1])
}
export function Flag({ code }: { code: string }) {
  return (
    <span className="flag" aria-hidden>
      {[...code.toUpperCase()].map((x) => String.fromCodePoint(127397 + x.charCodeAt(0))).join('')}
    </span>
  )
}
export function Country({ code }: { code: string }) {
  const { countryName } = useI18n()

  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap" title={countryName(code)}>
      <Flag code={code} />
      {code}
    </span>
  )
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message)
  }
}

// ID values are int64 in Go. Never use a rounded number as a request target.
function decodeField(key: string, value: unknown, context?: { source?: string }) {
  if (typeof value !== 'number') return value
  if (Number.isInteger(value) && !Number.isSafeInteger(value)) {
    if (!context?.source) throw Error('Bu kimlik için tarayıcınızı güncelleyin.')
    return context.source
  }
  return key === 'track_id' ? String(value) : value
}

export async function api<T = any>(path: string, options: RequestInit = {}): Promise<T> {
  const res = await fetch('/api/v1' + path, {
    ...options,
    headers: { 'Content-Type': 'application/json', 'X-FindASO': '1', ...options.headers },
    mode: 'same-origin',
    // With the panel's no-referrer policy WebKit otherwise sends Origin: null on writes.
    referrerPolicy: 'same-origin',
  })
  let data
  try {
    data = JSON.parse(await res.text(), decodeField)
  } catch (e) {
    if (e instanceof SyntaxError) throw Error('Sunucudan geçerli bir yanıt alınamadı.')
    throw e
  }
  if (!res.ok) throw new ApiError(data.error || 'İşlem tamamlanamadı.', res.status)
  return data
}
export function post<T = any>(path: string, body: unknown = {}) {
  return api<T>(path, { method: 'POST', body: JSON.stringify(body) })
}
export function useDebounced(value: string) {
  const [stable, setStable] = useState(value)
  useEffect(() => {
    const timer = window.setTimeout(() => setStable(value), 180)
    return () => window.clearTimeout(timer)
  }, [value])
  return stable
}

export function useData<T = any>(
  path: string | null,
  refreshMs: number | ((data: T) => number) = 0,
  { keepDataOnError = false } = {},
) {
  const { errorText } = useI18n()

  const [v, set] = useState<{ path: string; data?: T; error: string; status?: number; reading?: boolean }>({
    path: '',
    error: '',
  })
  const dynamic = typeof refreshMs === 'function'
  const read = useRef<(automatic?: boolean) => void>(() => {})
  const reload = useCallback(() => read.current(), [])
  useEffect(() => {
    if (!path) return
    const ac = new AbortController()
    let busy = false
    let requested = false
    const run = async (automatic = false) => {
      // A manual refresh (e.g. after a mutation) must see the new data, even mid-read.
      if (busy) {
        if (!automatic) requested = true
        return
      }
      busy = true
      set((old) => (old.path === path ? { ...old, reading: true } : { path: '', error: '' }))
      do {
        requested = false
        try {
          const data = await api<T>(path, { signal: ac.signal })
          if (!ac.signal.aborted && !requested) set({ path, data, error: '' })
        } catch (e) {
          if (!ac.signal.aborted && !requested)
            set((old) => ({
              path,
              data:
                old.path === path &&
                (keepDataOnError || (dynamic && (!(e instanceof ApiError) || e.status >= 500)))
                  ? old.data
                  : undefined,
              error: message(e),
              status: e instanceof ApiError ? e.status : undefined,
            }))
        }
      } while (requested && !ac.signal.aborted)
      busy = false
    }
    read.current = run
    window.addEventListener('panel-reload', reload)
    run()
    return () => {
      read.current = () => {}
      window.removeEventListener('panel-reload', reload)
      ac.abort()
    }
  }, [path, keepDataOnError, dynamic, reload])
  // Schedule from each completed response, including consecutive identical states.
  const delay = typeof refreshMs === 'number' ? refreshMs : v.data === undefined ? 0 : refreshMs(v.data)
  useEffect(() => {
    if (!path || v.path !== path || v.reading || !delay) return
    // Only polling GETs can become due. Focus and visibility often change together.
    const due = Date.now() + delay
    let timer: number
    let fired = false
    const schedule = () => {
      window.clearTimeout(timer)
      if (document.hidden || fired) return
      const remaining = due - Date.now()
      if (remaining > 0) {
        timer = window.setTimeout(schedule, remaining)
      } else {
        fired = true
        read.current(true)
      }
    }
    schedule()
    window.addEventListener('focus', schedule)
    document.addEventListener('visibilitychange', schedule)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener('focus', schedule)
      document.removeEventListener('visibilitychange', schedule)
    }
  }, [v, path, delay])
  return {
    data: v.path === path ? v.data : undefined,
    error: v.path === path ? errorText(v.error) : '',
    status: v.path === path ? v.status : undefined,
    loading: Boolean(path && v.path !== path),
    reload,
  }
}
export function message(e: unknown) {
  return e instanceof Error && !(e instanceof TypeError) ? e.message : 'Sunucu bağlantısı kurulamadı.'
}
export function useAction() {
  const { errorText } = useI18n()

  const { notify, refresh } = usePanel()
  const [busy, setBusy] = useState(false)
  async function act(fn: () => Promise<unknown>, success = '') {
    if (busy) return
    setBusy(true)
    try {
      await fn()
      refresh()
      if (success) notify(success)
    } catch (e) {
      notify(errorText(message(e)), 'error')
    } finally {
      setBusy(false)
    }
  }
  return { act, busy }
}
export function PageTitle({
  title,
  description,
  children,
}: {
  title: string
  description?: string
  children?: ReactNode
}) {
  return (
    <div className="page-title">
      <div>
        <h1>{title}</h1>
        {description && <p className="subtle mt-1.5">{description}</p>}
      </div>
      <div className="toolbar">{children}</div>
    </div>
  )
}

export function StateBadge({ state }: { state: string }) {
  const { t } = useI18n()

  const labels: Record<string, string> = {
    running: t('Çalışıyor'),
    done: t('Tamamlandı'),
    processing: t('İşleniyor'),
    queued: t('Bekliyor'),
    failed: t('Başarısız'),
    invalid: t('Geçersiz'),
    cancelled: t('İptal edildi'),
    interrupted: t('Kesildi'),
    fetching: t('Alınıyor'),
    daily: t('Günlük'),
    once: t('Tek sefer'),
    off: t('Kapalı'),
    active: t('Aktif'),
    paused: t('Duraklatıldı'),
    suspected: t('Oturumu kontrol edin'),
    retry: t('Yeniden denenecek'),
    expired: t('Süresi doldu'),
  }

  const tone = ['done', 'active', 'daily'].includes(state)
    ? 'good'
    : ['failed', 'invalid', 'interrupted', 'expired'].includes(state)
      ? 'bad'
      : ['cancelled', 'off', 'paused'].includes(state)
        ? 'neutral'
        : 'waiting'
  return (
    <Badge className={'state ' + tone}>
      <i />
      {labels[state] || state || '—'}
    </Badge>
  )
}
export function DataState({
  loading,
  error,
  empty,
  emptyText,
}: {
  loading?: boolean
  error?: string
  empty?: boolean
  emptyText?: string
}) {
  const { t } = useI18n()

  if (!(loading || error || empty)) return null
  return (
    <div role={error ? 'alert' : 'status'} className={'empty ' + (error ? 'text-red-600' : 'text-slate-500')}>
      {loading ? <LoaderCircle className="animate-spin" /> : error ? <AlertCircle /> : <Inbox />}
      {loading ? t('Yükleniyor…') : error || emptyText || t('Henüz kayıt yok.')}
    </div>
  )
}
export function Modal({
  open,
  onClose,
  title,
  children,
  wide = false,
}: {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
  wide?: boolean
}) {
  return (
    <Dialog open={open} onOpenChange={(v) => !v && onClose()}>
      <DialogContent
        aria-describedby={undefined}
        onEscapeKeyDown={(event) => {
          // Radix observes Escape in capture, before the combobox handles it.
          if (
            event.target instanceof Element &&
            event.target
              .closest('[data-slot="dialog-content"]')
              ?.querySelector('[data-slot="combobox-trigger"][aria-expanded="true"]')
          )
            event.preventDefault()
        }}
        className={'modal ' + (wide ? 'sm:max-w-4xl' : 'sm:max-w-lg')}
      >
        <DialogTitle className="mr-8">{title}</DialogTitle>
        {children}
      </DialogContent>
    </Dialog>
  )
}
export const defaultMarket = { country: 'US', locale: 'en-US' }

// Only fill a missing locale. A saved secondary locale must survive navigation and batch resume.
export function marketWithDefault(stores: Store[], country?: string | null, locale?: string | null): Market {
  if (!country && !locale) {
    const preferred = readGuide(stores).market
    if (preferred) return preferred
  }
  const code = country || defaultMarket.country
  const primary = stores.find(sf => sf.country === code)?.default_locale
  return { country: code, locale: locale || primary || defaultMarket.locale }
}

// Use the storefront's language, not the language of the admin panel.
export function lowerKeyword(text: string, locale?: string) {
  const value = text.normalize('NFC')
  return (locale === 'tr' ? value.toLocaleLowerCase('tr') : value.toLowerCase()).normalize('NFC')
}

// Match apple.HasMinKeywordLength without counting marks or punctuation.
export function hasMinKeywordLength(term: string) {
  return /[\p{L}\p{Nd}].*?[\p{L}\p{Nd}]/su.test(term.normalize('NFC'))
}

// A list can contain both Turkish and English terms, even in one country.
export function keywordFilter(text: string) {
  const needle = lowerKeyword(text.trim())
  const turkish = lowerKeyword(text.trim(), 'tr')
  return (term: string, locale?: string) => term.includes(locale === 'tr' ? turkish : needle)
}

export function useCountryChoice() {
  const { countryName } = useI18n()

  return (country: string, name?: string) => {
    return {
      value: country,
      label: countryName(country) + ' (' + country + ')',
      aliases: name,
      leading: <Flag code={country} />,
    }
  }
}
export function validAppId(id: string) {
  return /^[1-9]\d{0,18}$/.test(id) && BigInt(id) <= 9223372036854775807n
}
export function AppPicker({
  value,
  onChange,
  label,
  allowId = false,
  allowAll = false,
}: {
  value: string
  onChange: (value: string) => void
  label?: string
  allowId?: boolean
  allowAll?: boolean
}) {
  const { t } = useI18n()

  const { overview } = usePanel()
  const apps = overview?.apps ?? []
  const options = apps.map((a) => ({
    label: a.name || a.track_id,
    value: a.track_id,
    detail: a.name ? a.track_id : undefined,
    aliases: a.artist,
    leading: <AppIcon app={a} size={24} />,
  }))
  return (
    <SearchSelect
      full
      label={label ?? t('Uygulama')}
      createOption={(v) =>
        allowId && validAppId(v) ? { value: v, label: v, detail: t('Bu Apple kimliğini kullan') } : undefined
      }
      options={allowAll ? [{ value: '', label: t('Tüm uygulamalar') }, ...options] : options}
      value={value}
      onChange={onChange}
      searchHint={allowId ? t('Uygulama ara veya Apple ID gir') : t('Uygulama adı veya kimliği')}
      placeholder={allowId ? t('Apple ID girin veya seçin') : t('Uygulama seçin')}
    />
  )
}

export function FieldSearch({
  value,
  set,
  placeholder,
  keywordLocale,
}: {
  value: string
  set: (v: string) => void
  placeholder?: string
  keywordLocale?: string
}) {
  const { t } = useI18n()

  return (
    <div className="relative min-w-0">
      <Search className="absolute left-3 top-[10px] text-slate-400 size-4" />
      <Input
        type="search"
        aria-label={placeholder ?? t('Ara…')}
        placeholder={placeholder ?? t('Ara…')}
        className={keywordLocale ? 'pl-9 lowercase placeholder:normal-case' : 'pl-9'}
        lang={keywordLocale}
        autoCapitalize="none"
        value={value}
        onChange={(e) => set(e.target.value)}
      />
    </div>
  )
}

// Live lists request one overlapping row on later pages. Retain only the
// keys at visited edges, including both sides of a direct jump.
export function usePageShift(page: number, preceding?: string, last?: string) {
  const [edges, setEdges] = useState<Record<number, string>>({})
  const shifted = Boolean(
    page &&
    preceding &&
    ((edges[page] && edges[page] !== preceding) || (last && edges[page + 1] && edges[page + 1] !== last)),
  )
  useEffect(() => {
    if (!page) {
      setEdges(last ? { 1: last } : {})
    } else if (preceding && last && !shifted) {
      setEdges((old) => ({ ...old, [page]: preceding, [page + 1]: last }))
    }
  }, [page, preceding, last, shifted])
  return shifted
}

// Page indices stay zero-based for API offsets. Only render a bounded
// window, including the first and last pages even for very large archives.
function pageLinks(page: number, last: number) {
  const start = last < 7 || page < 4 ? 0 : page > last - 4 ? last - 4 : page - 1
  const end = last < 7 || page > last - 4 ? last : page < 4 ? 4 : page + 1
  const links: (number | string)[] = []
  if (start > 0) links.push(0, 'left')
  for (let i = start; i <= end; i++) links.push(i)
  if (end < last) links.push('right', last)
  return links
}

export function Pager({
  disableNext = false,
  page,
  total,
  set,
  size = 20,
}: {
  page: number
  total?: number
  set: (v: number) => void
  disableNext?: boolean
  size?: number
}) {
  const { t, fmt } = useI18n()
  const last = total == null ? page : Math.ceil(total / size) - 1
  if (last <= 0 && page === 0) return null
  const prev = t('Önceki')
  const next = t('Sonraki')
  return (
    <nav
      aria-label={t('Sayfalama')}
      className="@container/pager border-t border-slate-100 px-3 py-3 tabular-nums"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3 grow">
          <span className="subtle" aria-live="polite">
            {total != null && page <= last
              ? fmt(page * size + 1) + '–' + fmt(Math.min(total, (page + 1) * size)) + ' / ' + fmt(total)
              : t('Sayfa {number}', { number: page + 1 })}
          </span>
          {last >= 7 && total != null && (
            <form
              key={page}
              className="flex items-center gap-1.5"
              onSubmit={(event) => {
                event.preventDefault()
                const dest = Number(new FormData(event.currentTarget).get('page')) - 1
                if (
                  Number.isInteger(dest) &&
                  dest >= 0 &&
                  dest <= last &&
                  dest !== page &&
                  (!disableNext || dest < page)
                )
                  set(dest)
              }}
            >
              <Input
                aria-label={t('Sayfa numarası')}
                placeholder={t('Sayfa')}
                name="page"
                type="number"
                inputMode="numeric"
                required
                min={1}
                max={disableNext ? page : last + 1}
                className="h-8 w-20 px-2 text-sm"
              />
              <Button type="submit" size="sm" variant="outline">
                {t('Git')}
              </Button>
            </form>
          )}
        </div>
        <div className="mx-auto flex max-w-full flex-wrap items-center justify-center gap-1">
          <Button
            aria-label={prev}
            variant="outline"
            type="button"
            size="sm"
            className="px-2! @min-[560px]/pager:px-3!"
            disabled={page <= 0}
            onClick={() => set(page - 1)}
          >
            <ChevronLeft />
            <span className="hidden @min-[560px]/pager:inline">{prev}</span>
          </Button>
          {pageLinks(page, Math.max(page, last)).map((link) =>
            typeof link === 'string' ? (
              <span key={link} aria-hidden="true" className="px-0.5 text-slate-400">
                …
              </span>
            ) : (
              <Button
                key={link}
                type="button"
                size="sm"
                variant={link === page ? 'default' : 'ghost'}
                className="min-w-8 px-1.5"
                aria-label={t('Sayfa {number}', { number: link + 1 })}
                aria-current={link === page ? 'page' : undefined}
                disabled={disableNext && link > page}
                onClick={() => {
                  if (link !== page) set(link)
                }}
              >
                {link + 1}
              </Button>
            ),
          )}
          <Button
            aria-label={next}
            variant="outline"
            type="button"
            size="sm"
            className="px-2! @min-[560px]/pager:px-3!"
            disabled={disableNext || page >= last}
            onClick={() => set(page + 1)}
          >
            <span className="hidden @min-[560px]/pager:inline">{next}</span>
            <ChevronRight />
          </Button>
        </div>
      </div>
    </nav>
  )
}
export function AppIcon({
  app,
  size = 38,
  lazy,
}: {
  app: { icon?: string; name?: string }
  size?: number
  lazy?: boolean
}) {
  const [broken, set] = useState('')
  return app.icon && /^https:\/\/[\w.-]+\.mzstatic\.com\//i.test(app.icon) && broken !== app.icon ? (
    <img
      className="app-icon"
      loading={lazy ? 'lazy' : undefined}
      alt=""
      src={app.icon}
      width={size}
      height={size}
      onError={() => set(app.icon!)}
    />
  ) : (
    <span
      className="app-icon grid place-items-center bg-indigo-50 text-indigo-600"
      style={{ width: size, height: size }}
    >
      <AppWindow size={size / 2} />
    </span>
  )
}
export function Popularity({
  row,
}: {
  row: {
    popularity_status?: string
    popularity_coverage_month?: string | null
    popularity_month?: string | null
    popularity_score?: number | null
    popularity_source?: string | null
    popularity_observed_at?: string | null
    ads_month?: string
    score?: number | null
  }
}) {
  const { t, locale } = useI18n()

  // History retains the original discovery score in row.score.
  // Only previews use that field for the current Apple metric.
  const current = 'popularity_score' in row
  const score = current ? row.popularity_score : row.score
  const month = current ? row.popularity_month : row.ads_month
  // A direct answer for the term is dated by day. 5 is Apple's floor there.
  const direct = current && row.popularity_source === 'keyword'
  if (score != null)
    return (
      <div
        title={
          direct
            ? t('Apple Ads · kelimeye özel popülerlik (5–100). 5, Apple’ın ölçüm tabanıdır.')
            : 'Apple Ads · Search Term Popularity (1–100)'
        }
      >
        <Score score={score} />
        <small className="block text-slate-500">
          Apple Ads ·{' '}
          {direct && row.popularity_observed_at
            ? new Date(row.popularity_observed_at).toLocaleDateString(locale, {
                day: 'numeric',
                month: 'short',
                year: 'numeric',
              })
            : month}
        </small>
      </div>
    )
  return (
    <span title={row.popularity_coverage_month || undefined} className="text-xs text-slate-500">
      {row.popularity_status === 'not_listed'
        ? t('Aylık raporda yok')
        : row.popularity_status === 'unscored'
          ? t('Puan yok')
          : t('Veri yok')}
    </span>
  )
}

export function Score({ score }: { score: number | null }) {
  return score == null ? (
    <>—</>
  ) : (
    <span className="inline-flex items-center gap-2">
      <i className="relative bg-slate-100 w-12 h-1.5 rounded">
        <i className="absolute h-full bg-primary rounded" style={{ width: score + '%' }} />
      </i>
      {score}
    </span>
  )
}
