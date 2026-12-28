import { type FilterRules, type FilterState, useKeywordFields, useTableFilters } from './TableFilters'
import { KeywordTrack } from './KeywordTrack'
import { MarketPicker } from './MarketPicker'
import { DifficultyCell } from './Difficulty'
import { useTableSort } from './tableSort'
import { useI18n } from '@/i18n'
import { SearchSelect } from '@/components/ui/combobox'
import { lazy, Suspense, useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from 'react'
import { ArrowLeft, Plus, Download, ArrowUpRight, Radio, Telescope, LoaderCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  api,
  post,
  params,
  go,
  AppIcon,
  validAppId,
  FieldSearch,
  Pager,
  Country,
  DataState,
  Modal,
  Popularity,
  StateBadge,
  marketWithDefault,
  keywordFilter,
  message,
  useData,
  useDebounced,
  usePanel,
  useAction,
  type Market,
} from './shared'

import './store.css'

const StoreListing = lazy(() => import('./StoreListing'))

export function addApps(ids: string[]) {
  if (!ids.length || !ids.every(validAppId)) throw Error('Geçerli bir Apple ID girin.')
  // The API expects numeric tokens. Only validated decimal digits are emitted.
  return api('/apps', { method: 'POST', body: '{"ids":[' + ids.join(',') + ']}' })
}

export function AddApp({ close }: { close: () => void }) {
  const { t } = useI18n()

  const { act, busy } = useAction()
  const { openApp } = usePanel()
  return (
    <Modal open title={t('Uygulama ekle')} onClose={close}>
      <form
        className="form"
        onSubmit={(e) => {
          e.preventDefault()
          const ids = String(new FormData(e.currentTarget).get('ids'))
            .split(',')
            .map((s) => s.trim())
          act(async () => {
            await addApps(ids)
            close()
            if (ids.length === 1) openApp(ids[0])
            else go('apps')
          }, t('Uygulama listesi güncellendi.'))
        }}
      >
        <label>
          {t('App Store uygulama ID’si')}
          <Input placeholder={t('Örn. 1110145109')} required name="ids" pattern="[0-9 ,]+" autoFocus />
        </label>
        <p className="subtle">
          {t(
            'Birden fazla kimliği virgülle ayırabilirsiniz. Ekleme işlemi yalnızca yerel listeyi günceller.',
          )}
        </p>
        <div className="actions">
          <Button type="button" variant="outline" onClick={close}>
            {t('Vazgeç')}
          </Button>
          <Button disabled={busy}>
            <Plus />
            {t('Listeye ekle')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

type RankingsProps = {
  id: string
  market: Market
  history: boolean
  filterState?: FilterState
}

function Rankings({ id, market, history, filterState }: RankingsProps) {
  const { t, date } = useI18n()

  const { openResult } = usePanel()
  const [q, set] = useState(''),
    [page, change] = useState(0)
  const { country, locale } = market
  useEffect(() => change(0), [country, locale])
  const matches = keywordFilter(q)
  const text = useDebounced(q.trim())
  const sort = useTableSort(() => change(0))
  const filters = useTableFilters(useKeywordFields(), () => change(0), undefined, filterState)
  const params = new URLSearchParams({ limit: '1000' })
  if (country) params.set('country', country)
  if (locale) params.set('locale', locale)
  if (text) params.set('q', text)
  const { data, loading, error, reload } = useData<any[]>(
    '/apps/' + id + (history ? '/ranks?' + params + filters.query : '/rankings'),
  )
  // History is filtered on the server before the 1,000 appearance cap.
  // Current rankings have no cap, so changes here can stay local.
  const rows = sort.rows(
    history
      ? (data ?? [])
      : (data ?? []).filter(
          (a) =>
            filters.matches(a) &&
            (!country || country === a.country) &&
            (!locale || locale === a.locale) &&
            matches(a.term, a.locale),
        ),
  )
  return (
    <>
      <div className="card-head">
        <h2>
          {history ? t('Son 1.000 eşleşme') : country ? t('Sıralamalar') : t('Tüm ülkelerdeki sıralamalar')}
        </h2>
        <FieldSearch
          keywordLocale="und"
          value={q}
          set={(v) => {
            set(v)
            change(0)
          }}
          placeholder={t('Kelime ara')}
        />
      </div>
      <div className="toolbar px-5 pb-4">{filters.control}</div>
      <DataState
        loading={loading}
        error={error}
        empty={!rows.length}
        emptyText={t('Kayıtlı aramalarda eşleşme yok.')}
      />
      {!!rows.length && (
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t('Kelime')}</th>
                <th>{t('Ülke')}</th>
                <th>{t('Dil')}</th>
                {sort.header('position', history ? t('Sıra') : t('Son sıra'))}
                {sort.header('popularity_score', t('Popülerlik'))}
                {sort.header('difficulty_score', t('Zorluk'))}
                {sort.header('received_at', t('Ölçüm'))}
                <th />
              </tr>
            </thead>
            <tbody>
              {rows.slice(page * 20, page * 20 + 20).map((a) => (
                <tr key={a.run_id}>
                  <td>
                    <button className="link" onClick={() => openResult(a.run_id)}>
                      {a.term}
                    </button>
                  </td>
                  <td>
                    <Country code={a.country} />
                  </td>
                  <td>{a.locale}</td>
                  <td>
                    {a.position ? (
                      <span className="rank">#{a.position}</span>
                    ) : (
                      <span title={t('Son görüldüğü sıra #') + a.last_seen_position}>
                        {t('İlk {count} içinde yok', { count: a.result_count })}
                      </span>
                    )}
                  </td>
                  <td>
                    <Popularity row={a} />
                  </td>
                  <DifficultyCell row={a} />
                  <td>{date(a.received_at)}</td>
                  <td>
                    <KeywordTrack row={a} reload={reload} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Pager page={page} total={rows.length} set={change} />
    </>
  )
}
function Changes({ id, market, watch }: { id: string; market: Market; watch?: number }) {
  const { t, date } = useI18n()

  const [source, setSource] = useState(''),
    [field, setField] = useState('')
  const watches = useData<any[]>('/apps/' + id + '/ranks?limit=200')
  const { data, loading, error } = useData(
    '/apps/' + id + '/changes?' + new URLSearchParams({ ...market, ...(source ? { watch: source } : {}) }),
  )
  const rows = (data?.changes || []).filter((a: any) => a.field.toLowerCase().includes(field.toLowerCase()))
  const choices = new Map<string, string>()
  if (watch) choices.set(String(watch), t('Arama #') + watch)
  for (const w of watches.data || [])
    if (w.country === market.country && w.locale === market.locale) choices.set(String(w.watch_id), w.term)
  return (
    <>
      <div className="card-head">
        <h2>{t('Alan değişiklikleri')}</h2>
        <div className="toolbar">
          <SearchSelect
            label={t('Değişiklik kaynağı')}
            value={source}
            onChange={setSource}
            options={[
              { value: '', label: 'Lookup' },
              ...[...choices].map(([value, label]) => ({ value, label })),
            ]}
          />
          <FieldSearch placeholder={t('Alan ara')} value={field} set={setField} />
        </div>
      </div>
      <DataState
        loading={loading}
        error={error}
        empty={!rows.length}
        emptyText={t('Bu kaynakta değişiklik yok. Gözlem sayısı {count}', { count: data?.observations ?? 0 })}
      />
      {rows.map((v: any, i: number) => (
        <details key={i} className="border-t p-4">
          <summary>
            <b>{v.field}</b> · {date(v.observed_at)}
          </summary>
          <div className="grid sm:grid-cols-2 gap-3 my-3">
            {['before', 'after'].map((k, j) => (
              <div key={k} className="min-w-0">
                <p className="subtle">{j ? t('Yeni') : t('Önceki')}</p>
                <pre>{v[k].present ? JSON.stringify(v[k].value, null, 2) : t('Alan yok')}</pre>
              </div>
            ))}
          </div>
        </details>
      ))}
    </>
  )
}
function useLookup(id: string, market: Market) {
  const { notify, refresh } = usePanel()
  const { errorText } = useI18n()
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const sequence = useRef(0)
  // A → B → A is a new selection even though the app and market match again.
  useLayoutEffect(() => {
    setBusy(false)
    setFailed(false)
    return () => {
      sequence.current++
    }
  }, [id, market.country, market.locale])

  async function send(action: string, success: string, onTicket: (ticket: string) => void) {
    if (busy) return
    const request = ++sequence.current
    const hash = location.hash
    const current = () => sequence.current === request && hash === location.hash
    setBusy(true)
    setFailed(false)
    try {
      const result = await post('/apps/' + id + '/lookup/' + action, market)
      if (!current()) return
      if (result.track_id && result.track_id !== id) throw Error('Sunucudan geçerli bir yanıt alınamadı.')
      if (action !== 'pause' && !validAppId(String(result.lookup_run_id))) {
        throw Error('Sunucudan geçerli bir yanıt alınamadı.')
      }
      if (result.lookup_run_id) onTicket(String(result.lookup_run_id))
      if (success) {
        refresh()
        notify(success)
      }
    } catch (e) {
      if (current()) {
        setFailed(action === 'once')
        notify(errorText(message(e)), 'error')
      }
    } finally {
      if (current()) setBusy(false)
    }
  }
  return { busy, send, failed }
}
export function AppPage() {
  const { t } = useI18n()

  const rawId = params().get('id') || ''
  if (!validAppId(rawId)) return <DataState error={t('Uygulama kimliği geçersiz.')} />
  return <AppDetails id={rawId} />
}
function AppDetails({ id }: { id: string }) {
  const { t, date } = useI18n()

  const { overview, locales } = usePanel()
  const app = overview?.apps.find((a) => a.track_id === id)
  const [market, setMarket] = useState(() =>
    marketWithDefault(locales, params().get('country'), params().get('locale')),
  )
  const [tab, choose] = useState(() => (app && params().get('top10') === '1' ? 'Sıralamalar' : 'Ayrıntılar'))
  const [ticket, ticketSet] = useState<string | undefined>(() => {
    const t = params().get('ticket') || ''
    return validAppId(t) ? t : undefined
  })
  const primary = locales.find((s) => s.country === market.country)?.default_locale
  const storeLanguage = market.locale === primary ? '' : '?l=' + encodeURIComponent(market.locale)
  const ranksTab = tab === 'Sıralamalar' || tab === 'Görünüm geçmişi'
  // Keep the shortcut editable through the normal rank filter across tab changes.
  const rankingFilters = useState<FilterRules>(tab === 'Sıralamalar' ? { position: { max: '10' } } : {})
  // Only the two tables can show multiple storefronts. Keep a concrete market
  // for app details, changes and actions even while a table is showing All.
  const [allFilter, setAllFilter] = useState<Market | undefined>(() =>
    tab === 'Sıralamalar' ? { country: '', locale: '' } : undefined,
  )
  const selection = ranksTab && allFilter ? allFilter : market
  const path = '/apps/' + id
  const jobs = useData(ticket ? '/lookups/' + ticket : null)
  const { data, loading, error, status, reload } = useData(path + '/detail?' + new URLSearchParams(market))
  const { act, busy: editing } = useAction()
  const request = useLookup(id, market)
  const [automatic, setAutomatic] = useState(false)
  const fetchDetails = useEffectEvent(() => {
    setAutomatic(false)
    request.send('once', '', ticketSet)
  })
  function selectMarket(next: Market) {
    if (!next.country || !next.locale) {
      setAllFilter(next)
      return
    }
    setAllFilter(undefined)
    if (next.country === market.country && next.locale === market.locale) return
    setMarket(next)
    setAutomatic(true)
    ticketSet(undefined)
    const query = new URLSearchParams({ id, ...next })
    window.history.replaceState(window.history.state, '', '#app?' + query)
  }
  // Browsing rankings uses local records only. Fetch the final selection
  // when the user needs the listing, never for an aggregate filter.
  const needsLookup = automatic && !ranksTab
  useEffect(() => {
    if (!needsLookup) return
    const timer = window.setTimeout(fetchDetails, 250)
    return () => window.clearTimeout(timer)
  }, [needsLookup, id, market])
  const busy = editing || request.busy || needsLookup
  const tracked = overview?.lookup_targets.some(
    (t) => t.track_id === id && t.country === market.country && t.locale === market.locale,
  )
  const m = data?.metadata
    ? (Object.fromEntries(
        Object.entries(data.metadata).filter(([, v]) => typeof v === 'string' || typeof v === 'number'),
      ) as Record<string, any>)
    : null
  const job = jobs.data
  const mismatch = Boolean(
    (job?.country && job.country !== market.country) ||
    (job?.locale && job.locale !== market.locale) ||
    (job?.apps && !job.apps.some((a: { track_id: string }) => a.track_id === id)),
  )
  const pending = Boolean(
    ticket && !mismatch && !jobs.error && (!job || ['queued', 'processing'].includes(job.state)),
  )
  const canRetry = request.failed || (ticket && !mismatch && !jobs.error && job?.state === 'failed')
  function lookup(action: 'track' | 'pause') {
    if (action !== 'pause') ticketSet(undefined)
    request.send(
      action,
      action === 'track' ? t('Günlük takip açıldı.') : t('Günlük takip duraklatıldı.'),
      (next) => {
        ticketSet(next)
        choose('Ayrıntılar')
      },
    )
  }
  useEffect(() => {
    if (mismatch) {
      ticketSet(undefined)
    } else if (jobs.data?.state === 'done') {
      reload()
      ticketSet(undefined)
    } else if (pending && jobs.data) {
      const timer = window.setTimeout(jobs.reload, 3000)
      return () => window.clearTimeout(timer)
    }
  }, [jobs.data, jobs.reload, pending, reload, mismatch])
  return (
    <>
      <div className="app-actions mb-4 flex items-center justify-between gap-2">
        <button className="link" onClick={() => go('apps')}>
          <ArrowLeft size={15} /> {t('Uygulamalarım')}
        </button>
        <div className="toolbar justify-end">
          {app ? (
            <>
              <Button
                variant="ghost"
                className="text-slate-500"
                disabled={busy}
                onClick={() => {
                  if (confirm(t('Listeden çıkarılsın mı? Keşif durur, geçmiş veriler korunur.')))
                    act(async () => {
                      await api(path, { method: 'DELETE' })
                      go('apps')
                    }, t('Listeden çıkarıldı.'))
                }}
              >
                {t('Listeden çıkar')}
              </Button>
              <Button onClick={() => go('discover', { id, ...market })}>
                <Telescope />
                {t('Kelime keşfet')}
              </Button>
            </>
          ) : (
            <Button disabled={busy} onClick={() => act(() => addApps([id]), t('Uygulama listeye eklendi.'))}>
              <Plus />
              {t('Listeye ekle')}
            </Button>
          )}
        </div>
      </div>
      <div className="card store-page">
        <header className="store-header">
          <div className="flex items-center min-w-0 gap-4 sm:gap-6">
            <AppIcon app={{ icon: m?.artworkUrl512 || m?.artworkUrl100 || app?.icon }} size={116} />
            <div className="min-w-0 [overflow-wrap:anywhere]">
              <h1 dir="auto">{m?.trackName || app?.name || t('Uygulama')}</h1>
              <p className="text-[15px] text-slate-500 mt-1" dir="auto">
                {m?.artistName || app?.artist || 'ID ' + id}
              </p>
              <div className="mt-3 flex flex-wrap gap-x-3 gap-y-1 items-center">
                <a
                  className="link rounded-full bg-accent py-1.5 px-3"
                  href={`https://apps.apple.com/${encodeURIComponent(market.country.toLowerCase())}/app/id${id}${storeLanguage}`}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  {t('App Store’da aç')} <ArrowUpRight size={15} />
                </a>
                {m && (
                  <span className="text-sm font-semibold text-slate-600">
                    {m.price === 0 ? t('Ücretsiz') : m.formattedPrice}
                  </span>
                )}
              </div>
            </div>
          </div>
          <div className="store-market">
            <MarketPicker market={selection} allowAll={ranksTab} commitOnClose set={selectMarket} />
            {!ranksTab && (
              <div className="toolbar justify-end">
                <Button variant="outline" disabled={busy} onClick={() => lookup(tracked ? 'pause' : 'track')}>
                  <Radio />
                  {tracked ? t('Günlük takibi durdur') : t('Günlük takip')}
                </Button>
              </div>
            )}
          </div>
        </header>
        {(needsLookup || request.busy || (pending && !job)) && (
          <div className="toolbar px-5 pb-3 subtle" role="status">
            <LoaderCircle className="size-4 animate-spin" />
            {t('Uygulama ayrıntıları alınıyor…')}
          </div>
        )}
        {!ranksTab && !busy && canRetry && (
          <div className="toolbar px-5 pb-3">
            <button
              className="link"
              onClick={() => {
                ticketSet(undefined)
                setAutomatic(true)
              }}
            >
              {t('Tekrar dene')}
            </button>
          </div>
        )}
        {ticket && !mismatch && (job || jobs.error) && (
          <div className="toolbar px-5 pb-3">
            Lookup #{ticket}{' '}
            {jobs.error ? (
              <span role="alert" className="text-red-600">
                {jobs.error}
              </span>
            ) : (
              <StateBadge state={jobs.data?.state || 'queued'} />
            )}
            {jobs.error && (
              <button className="link" onClick={jobs.reload}>
                {t('Tekrar dene')}
              </button>
            )}
            <button className="link" onClick={() => go('jobs')}>
              {t('İşleri aç')}
            </button>
          </div>
        )}
        <div className="tabs">
          {(
            [
              'Ayrıntılar',
              ...(app ? ['Sıralamalar' as const] : []),
              'Görünüm geçmişi',
              'Değişiklikler',
            ] as const
          ).map((label) => (
            <button
              key={label}
              onClick={() => choose(label)}
              aria-pressed={tab === label}
              className={tab === label ? 'selected' : ''}
            >
              {label === 'Görünüm geçmişi' ? (
                <>
                  <span className="hidden sm:inline">{t(label)}</span>
                  <span className="sm:hidden">{t('Geçmiş')}</span>
                </>
              ) : (
                t(label)
              )}
            </button>
          ))}
        </div>
        <section>
          {ranksTab ? (
            <Rankings
              key={tab}
              id={id}
              market={selection}
              history={tab === 'Görünüm geçmişi'}
              filterState={tab === 'Sıralamalar' ? rankingFilters : undefined}
            />
          ) : tab === 'Değişiklikler' ? (
            <Changes
              key={market.country + market.locale + '/' + data?.attempt_id}
              id={id}
              market={market}
              watch={data?.watch_id}
            />
          ) : (
            <>
              <DataState
                loading={loading || (!m && (pending || automatic || request.busy))}
                error={status === 404 ? '' : error}
                empty={!m}
                emptyText={
                  data?.latest_lookup?.returned === false
                    ? t('Son Lookup yanıtında uygulama bulunamadı.')
                    : t('Bu mağaza ve dil için arşivde kayıt yok.')
                }
              />
              {m && (
                <div className="store-body">
                  {data.latest_lookup?.returned === false && (
                    <p className="text-amber-700 pt-4" role="status">
                      {t('Son Lookup yanıtında bulunamadı. Arşivdeki kayıt gösteriliyor.')}
                    </p>
                  )}
                  <div className="toolbar border-t py-3 text-xs text-slate-600" role="status">
                    <span className="badge">{data.source === 'lookup' ? 'Lookup' : t('Arama')}</span>
                    <span>
                      {t('İstenen dil')} · <b>{market.locale}</b>
                    </span>
                    <span>
                      {t('Yanıt dili')} · {data.content_language || t('Apple belirtmedi')}
                    </span>
                  </div>
                  <Suspense fallback={<DataState loading />}>
                    <StoreListing key={data.attempt_id} metadata={data.metadata} />
                  </Suspense>
                  <footer className="py-5 border-t">
                    <div className="toolbar">
                      <span className="subtle">ID {id}</span>
                      <span className="subtle">{date(data.received_at)}</span>
                      <a download className="link ml-auto" href={'/api/v1/raw/' + data.attempt_id}>
                        <Download size={14} /> {t('Ham yanıt')}
                      </a>
                    </div>
                    <details className="mt-4">
                      <summary className="text-sm font-semibold">{t('Tüm alanları göster')}</summary>
                      <pre className="mt-2">{JSON.stringify(data.metadata, null, 2)}</pre>
                    </details>
                  </footer>
                </div>
              )}
            </>
          )}
        </section>
      </div>
    </>
  )
}
